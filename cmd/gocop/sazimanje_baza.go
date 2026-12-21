package main

// Noćno sažimanje baza (plan optimizacije diska, korak 7): glavna baza i
// baza prognoza sažmu se same kad je u njima prazno barem četvrtina
// (db.TrebaSazeti), noću i izvan obrane. Dok traje sažimanje, upis u tu
// bazu čeka, pa se bira doba kad se najmanje radi: od 3:00 do 3:25, prije
// kopije na kućnom serveru u 4:00, i ne u subotu, kad noću radi tjedna
// priprema modela. Ne kreće ni kad satni krug uskoro počinje ili još traje,
// ni dok radi drugi veliki posao (Odluke (4. 12. 2026.)).

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gocop/internal/db"
	"gocop/internal/disk"
	"gocop/internal/models"
	"gocop/internal/potrosnja"
	"gocop/internal/prognoza"
)

// bazaZaSazimanje je jedna baza koju noćno sažimanje gleda
type bazaZaSazimanje struct {
	ime  string
	put  string
	baza *sql.DB
}

// nocnoSazimanje skuplja baze i provjere; testovi ih zamjenjuju
type nocnoSazimanje struct {
	baze        []bazaZaSazimanje
	trajeObrana func(time.Time) (bool, error)
	slobodno    func(put string) (uint64, error) // slobodno na disku mape
	treba       func(db.Zauzece) bool            // db.Zauzece.TrebaSazeti; testovi sažimaju i malu bazu
	minutaKruga int                              // minuta sata u kojoj počinje satni krug
	radi        func(posao string) bool          // radi li posao upravo (potrosnja)

	mu      sync.Mutex
	dan     string // dan zadnjeg pregleda
	cekanje string // dan kad je u dnevnik upisano da sažimanje čeka
}

// Noćni termin sažimanja, u minutama od ponoći po našem vremenu, i koliko
// prije satnog kruga sažimanje više ne kreće.
const (
	pocetakSazimanja = 3 * 60
	krajSazimanja    = 3*60 + 25
	predKrugom       = 20
)

// posloviBezSazimanja su poslovi uz koje sažimanje ne kreće: pišu u istu
// bazu i ne bi dočekali kraj sažimanja
var posloviBezSazimanja = []string{
	potrosnja.SatniKrug, potrosnja.SatniKrugRucno, potrosnja.SvjezaArhiva,
	potrosnja.BrisanjeJavnih, potrosnja.DaniDogadaja, potrosnja.ProrjedjivanjeIzdanja,
	potrosnja.TjednaPriprema, potrosnja.PaketAnalize,
}

// uProzoru: noćni termin sažimanja po našem vremenu, osim subote
func uProzoru(sad time.Time) bool {
	l := sad.In(models.Zagreb)
	minuta := l.Hour()*60 + l.Minute()
	return l.Weekday() != time.Saturday && minuta >= pocetakSazimanja && minuta < krajSazimanja
}

// blizuSazimanja: brisanje starih javnih očitanja i prorjeđivanje izdanja ne
// kreću u terminu sažimanja ni 10 minuta prije njega
func blizuSazimanja(sad time.Time) bool {
	return uProzoru(sad) || uProzoru(sad.Add(10*time.Minute))
}

// krugUskoro javlja da satni krug koji počinje u zadanoj minuti sata
// počinje u idućih predKrugom minuta
func krugUskoro(sad time.Time, minuta int) bool {
	return (minuta-sad.Minute()+60)%60 < predKrugom
}

// zapreka je razlog da sažimanje sad ne krene; prazna kad ga nema
func (n *nocnoSazimanje) zapreka(sad time.Time) string {
	if krugUskoro(sad, n.minutaKruga) {
		return fmt.Sprintf("satni krug počinje u :%02d", n.minutaKruga)
	}
	for _, p := range posloviBezSazimanja {
		if n.radi(p) {
			return "radi posao „" + p + "”"
		}
	}
	return ""
}

// radiPosao javlja radi li posao upravo, po evidenciji potrošnje
func radiPosao(ime string) bool {
	p, ok := potrosnja.Posao(ime)
	return ok && p.RadiSada > 0
}

// jednomNocu pregleda baze jednom u noćnom terminu, ako ne traje obrana;
// kad ga nešto priječi, pokuša idući otkucaj u terminu, a da čeka upiše u
// dnevnik samo prvi put te noći
func (n *nocnoSazimanje) jednomNocu(ctx context.Context, sad time.Time) {
	dan := sad.In(models.Zagreb).Format(time.DateOnly)
	n.mu.Lock()
	defer n.mu.Unlock()
	if !uProzoru(sad) || n.dan == dan {
		return
	}
	if razlog := n.zapreka(sad); razlog != "" {
		if n.cekanje != dan {
			n.cekanje = dan
			log.Printf("sažimanje baza: čeka, %s", razlog)
		}
		return
	}
	n.dan = dan
	traje, err := n.trajeObrana(sad)
	if err != nil || traje {
		if err != nil {
			log.Printf("sažimanje baza: %v", err)
		}
		return
	}
	potrosnja.Radi(ctx, potrosnja.SazimanjeBaza, func(ctx context.Context) {
		for _, b := range n.baze {
			n.sazmi(ctx, b)
		}
	})
}

// sazmi sažme bazu kad treba i kad na disku ima mjesta; ishod ide u
// dnevnik programa
func (n *nocnoSazimanje) sazmi(ctx context.Context, b bazaZaSazimanje) {
	z, err := db.ZauzeceBaze(ctx, b.baza)
	if err != nil || !n.treba(z) {
		if err != nil {
			log.Printf("sažimanje baza, %s: %v", b.ime, err)
		}
		return
	}
	slobodno, err := n.slobodno(filepath.Dir(b.put))
	if err != nil || slobodno < z.PotrebnoMjesta() {
		log.Printf("sažimanje baza, %s: na disku nema dovoljno mjesta (treba %d MB, slobodno %d MB, %v)",
			b.ime, z.PotrebnoMjesta()>>20, slobodno>>20, err)
		return
	}
	pocetak := time.Now()
	err = db.Sazmi(ctx, b.baza)
	if err != nil && !errors.Is(err, db.ErrDnevnikNijeSkracen) {
		log.Printf("sažimanje baza, %s: %v", b.ime, err)
		return
	}
	log.Printf("sažimanje baza, %s: %d MB → %d MB za %s%s", b.ime, z.Ukupno>>20, (z.Ukupno-z.Prazno)>>20,
		time.Since(pocetak).Round(time.Second), napomenaDnevnika(b.put, err))
}

// napomenaDnevnika dopuni redak o sažimanju kad dnevnik (-wal) nije
// skraćen, s njegovom veličinom: prostor koji je sažimanje oslobodilo tada
// drži dnevnik.
func napomenaDnevnika(put string, err error) string {
	if !errors.Is(err, db.ErrDnevnikNijeSkracen) {
		return ""
	}
	if fi, errS := os.Stat(put + "-wal"); errS == nil {
		return fmt.Sprintf("; %v, %s-wal ostaje %d MB", err, filepath.Base(put), fi.Size()>>20)
	}
	return fmt.Sprintf("; %v", err)
}

// novoNocnoSazimanje veže sažimanje na glavnu bazu i bazu prognoza; minuta
// je minuta satnog kruga ovog računala
func novoNocnoSazimanje(glavna *sql.DB, glavnaPut string, pb *sql.DB, prognozePut string, minuta int) *nocnoSazimanje {
	return &nocnoSazimanje{
		baze: []bazaZaSazimanje{{"glavna baza", glavnaPut, glavna}, {"baza prognoza", prognozePut, pb}},
		trajeObrana: func(sad time.Time) (bool, error) {
			return prognoza.TrajeObrana(pb, sad)
		},
		slobodno: func(put string) (uint64, error) {
			m, err := disk.Sustav{}.Izmjeri(put)
			return m.Slobodno, err
		},
		treba:       db.Zauzece.TrebaSazeti,
		minutaKruga: minuta,
		radi:        radiPosao,
	}
}

// razmakSazimanja: koliko se često gleda je li noćni termin. Satni krug od
// termina od 25 minuta ostavi tek nekoliko slobodnih, a krug koji počne u
// terminu oslobodi ga kad završi. Provjera svake minute sažimanje pokrene
// najkasnije minutu nakon toga, kad god je program pokrenut.
var razmakSazimanja = time.Minute

// pokreniNocnoSazimanje vrti sažimanje u pozadini dok se program ne ugasi
func pokreniNocnoSazimanje(ctx context.Context, n *nocnoSazimanje) {
	t := time.NewTicker(razmakSazimanja)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case sad := <-t.C:
			n.jednomNocu(ctx, sad)
		}
	}
}
