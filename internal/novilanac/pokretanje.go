package novilanac

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"gocop/internal/models"
	"gocop/internal/potrosnja"
	"gocop/internal/prognoza"
)

// rokRacuna je koliko račun i zapis jednog izdanja smiju trajati.
const rokRacuna = time.Minute

// errBezParametara je kad datoteka parametara nestane između provjere i računa.
var errBezParametara = errors.New("datoteka parametara više nema")

// racunalo daje izdanje za zadani sat, a nil kad se novi lanac ne računa.
type racunalo interface {
	Ukljucen() bool
	Izracunaj(ctx context.Context, sada int64, oborine *prognoza.OborinskiIzvor) (*Izdanje, error)
}

// Proba računa novi lanac u pozadini, poslije svakog pravog izdanja. Što god se u
// njoj dogodilo ostaje u dnevniku programa i u njezinoj bazi: pravo izdanje je
// tada već zapisano i poslano.
type Proba struct {
	program   context.Context // otkazan kad se program gasi
	racun     racunalo
	baza      string // staza baze probnih izdanja
	rok       time.Duration
	prognoze  *sql.DB // baza pravih prognoza, za usporedbu
	citac     Citac
	uRadu     atomic.Bool
	odradjeno string // dan zadnjih dnevnih poslova; čita ga samo račun u radu
}

// NovaProba je proba koja sprema u zadanu bazu i jednom na dan uspoređuje svoja
// izdanja s onima iz baze pravih prognoza. Baza probe nastane tek s prvim
// računom, pa je na računalu bez datoteka parametara nema. Kad se program gasi i
// kontekst mu je otkazan, račun u radu stane.
func NovaProba(program context.Context, r *Racun, baza string, prognoze *sql.DB) *Proba {
	return &Proba{program: program, racun: r, baza: baza, rok: rokRacuna, prognoze: prognoze, citac: r.citac}
}

// Pokreni pokrene račun za zadani sat i ne čeka ga. Kad prošli još radi, ovaj sat
// se preskoči. Prazna proba i proba bez datoteka parametara ne rade ništa i ne
// upisuju se među poslove u pozadini. Krug koji je račun pokrenuo može završiti
// prije njega, pa mu ne predaje svoj kontekst.
func (p *Proba) Pokreni(sat int64, oborine *prognoza.OborinskiIzvor) {
	if p == nil || !p.racun.Ukljucen() {
		return
	}
	if !p.uRadu.CompareAndSwap(false, true) {
		go p.preskoci(sat)
		return
	}
	ctx, otkazi := context.WithTimeout(p.program, p.rok)
	go func() {
		defer p.uRadu.Store(false)
		defer otkazi()
		potrosnja.Radi(ctx, potrosnja.NoviLanac, func(ctx context.Context) {
			if err := p.izdaj(ctx, sat, oborine); err != nil {
				log.Printf("novi lanac (proba), izdanje za %s: %v", naseVrijeme(sat), err)
			}
		})
	}()
}

// preskoci zapiše da izdanja nema jer prošlo još nije gotovo.
func (p *Proba) preskoci(sat int64) {
	err := p.uBazi(p.program, func(db *sql.DB) error { return zapisiRazlog(p.program, db, umjestoRacuna, sat, razlogZauzet) })
	log.Printf("novi lanac (proba): izdanje za %s preskočeno jer prošlo još nije gotovo", naseVrijeme(sat))
	if err != nil {
		log.Printf("novi lanac (proba), izdanje za %s: %v", naseVrijeme(sat), err)
	}
}

// uBazi otvori bazu probe samo za taj posao, pa je ni za računa ni između izdanja
// nitko ne drži.
func (p *Proba) uBazi(ctx context.Context, posao func(*sql.DB) error) error {
	db, err := OtvoriBazu(ctx, p.baza)
	if err != nil {
		return err
	}
	return errors.Join(posao(db), db.Close())
}

// izdaj izračuna i spremi jedno izdanje, a kad ne uspije, zapiše zašto.
func (p *Proba) izdaj(ctx context.Context, sat int64, oborine *prognoza.OborinskiIzvor) error {
	err := p.uBazi(ctx, func(db *sql.DB) error { return zapisiRazlog(ctx, db, prijeRacuna, sat, razlogUgasen) })
	if err != nil {
		return err
	}
	err = p.racunajISpremi(ctx, sat, oborine)
	if err == nil || p.program.Err() != nil {
		return err
	}
	razlog, _, _ := strings.Cut(err.Error(), "\n")
	if ctx.Err() != nil {
		razlog = razlogRok
		err = fmt.Errorf("%s: %w", razlogRok, err)
	}
	// Rok računa tada je možda prošao, a razlog svejedno treba zapisati.
	return errors.Join(err, p.uBazi(p.program, func(db *sql.DB) error { return zapisiRazlog(p.program, db, poslijeRacuna, sat, razlog) }))
}

// racunajISpremi vraća paniku u računu kao grešku.
func (p *Proba) racunajISpremi(ctx context.Context, sat int64, oborine *prognoza.OborinskiIzvor) (err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("greška u računu: %v\n%s", e, debug.Stack())
		}
	}()
	iz, err := p.racun.Izracunaj(ctx, sat, oborine)
	if err != nil {
		return err
	}
	if iz == nil {
		return errBezParametara
	}
	if err := p.uBazi(ctx, func(db *sql.DB) error { return p.spremi(ctx, db, iz) }); err != nil {
		return err
	}
	log.Printf("novi lanac (proba): %s", opisIzdanja(iz))
	return nil
}

func (p *Proba) spremi(ctx context.Context, db *sql.DB, iz *Izdanje) error {
	sada := time.Now()
	if err := Spremi(ctx, db, iz, sada); err != nil {
		return err
	}
	if err := p.dnevniPoslovi(ctx, db, sada); err != nil {
		return fmt.Errorf("izdanje je spremljeno, a dnevni poslovi nisu gotovi: %w", err)
	}
	return nil
}

// dnevniPoslovi jednom na dan obrišu stara izdanja i usporede protekle dane. Novi
// dan im počinje u 8 h, kad su i ručna jutarnja očitanja većinom upisana.
func (p *Proba) dnevniPoslovi(ctx context.Context, db *sql.DB, sada time.Time) error {
	danas := sada.Add(-8 * time.Hour).In(models.Zagreb)
	oznaka := danas.Format(time.DateOnly)
	if oznaka == p.odradjeno {
		return nil
	}
	if err := Prorijedi(ctx, db, sada); err != nil {
		return fmt.Errorf("brisanje starih izdanja: %w", err)
	}
	if err := usporediProtekle(ctx, db, p.prognoze, p.citac, danas); err != nil {
		return fmt.Errorf("usporedba sa starom prognozom: %w", err)
	}
	p.odradjeno = oznaka
	return nil
}

func opisIzdanja(iz *Izdanje) string {
	bez := 0
	for _, o := range iz.Ishodi {
		if o.Razlog != "" {
			bez++
		}
	}
	opis := fmt.Sprintf("izdanje za %s spremljeno, letava %d, nepotpunih %d, trajalo %.1f s",
		naseVrijeme(iz.Sat), len(iz.Ishodi), bez, iz.Trajanje.Seconds())
	if iz.Napomena != "" {
		opis += "; " + iz.Napomena
	}
	return opis
}

func naseVrijeme(sat int64) string {
	return time.Unix(sat*3600, 0).In(models.Zagreb).Format("2. 1. u 15:04")
}
