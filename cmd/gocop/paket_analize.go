package main

// Noćni paket za analizu modela (uloga Analitičar): računalo s postavkom
// paket_analize svaku noć složi paket podataka za analizu u tu mapu
// (analiza.SloziNocni). Slaganje kreće između 0:45 i 2:00 po našem
// vremenu, da završi prije noćnog sažimanja baza u 3:00 i sigurnosne kopije
// kućnog servera u 4:00, i ne dok traje proglašena obrana. Prije slaganja
// svježa arhiva napiše popis kvarova programa iznova, da u paket ne uđe
// ono što je operater u međuvremenu označio (Odluke (19. 12. 2026.)).

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gocop/internal/analiza"
	"gocop/internal/db"
	"gocop/internal/disk"
	"gocop/internal/models"
	"gocop/internal/potrosnja"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/svjeza"
)

// Prozor u kojem slaganje kreće, u minutama od ponoći po našem vremenu, i
// najmanje slobodnog mjesta koje slaganje traži.
const (
	pocetakPaketa  = 45
	krajPaketa     = 2 * 60
	najmanjeMjesta = 1 << 30
)

// Prvi pregled čeka da program nakon pokretanja odradi svoje, a poslije se
// svakih deset minuta gleda je li vrijeme za paket.
var (
	odgodaPaketa = 5 * time.Minute
	razmakPaketa = 10 * time.Minute
)

// errBezSvjeze javlja da ovo računalo ne piše popis kvarova programa, pa
// paket ne bi imao svježe oznake.
var errBezSvjeze = errors.New("ovo računalo ne preuzima vodostaje ili nema stabla izvornih datoteka, pa ne piše popis kvarova programa")

// paketAnalize je noćni posao slaganja; testovi zamjenjuju funkcije
type paketAnalize struct {
	mapa     string
	obrana   func(context.Context) (string, bool)
	slobodno func(put string) (uint64, error) // slobodno na disku mape
	radi     func(posao string) bool          // radi li posao upravo (potrosnja)
	osvjezi  func(time.Time) error            // svjež popis kvarova programa
	ulaz     func(context.Context) (analiza.Ulaz, func(), error)
	slozi    func(context.Context, analiza.Ulaz, string, analiza.Nocni) (analiza.Sazetak, error)
	nocni    analiza.Nocni // verzija programa i mapa R skripti; Sada je trenutak slaganja

	mu    sync.Mutex
	dan   string // dan zadnjeg završenog posla
	pamti *pamcenjeDana
}

// uProzoruPaketa: vrijeme u kojem slaganje smije krenuti, po našem vremenu
func uProzoruPaketa(sad time.Time) bool {
	l := sad.In(models.Zagreb)
	minuta := l.Hour()*60 + l.Minute()
	return minuta >= pocetakPaketa && minuta < krajPaketa
}

// jednomDnevno složi paket ako danas još nije, u prozoru, i ne dok radi
// tjedna priprema lanca. Kad traje obrana ili nema mjesta, danas se ne
// slaže; kad slaganje ne uspije, pokuša se idući otkucaj u prozoru.
func (p *paketAnalize) jednomDnevno(ctx context.Context, sad time.Time) {
	if !p.mu.TryLock() {
		return
	}
	defer p.mu.Unlock()
	dan := sad.In(models.Zagreb).Format(time.DateOnly)
	if p.dan == "" {
		p.dan = p.pamti.procitaj(ctx)
	}
	if p.dan == dan || !uProzoruPaketa(sad) || p.radi(potrosnja.TjednaPriprema) {
		return
	}
	if razlog := p.zapreka(ctx); razlog != "" {
		log.Printf("paket za analizu: %s, pa se danas ne slaže", razlog)
		p.zavrsi(ctx, dan)
		return
	}
	potrosnja.Radi(ctx, potrosnja.PaketAnalize, func(ctx context.Context) { p.sloziDanas(ctx, sad, dan) })
}

// zapreka je razlog da se danas ne slaže; prazna kad ga nema
func (p *paketAnalize) zapreka(ctx context.Context) string {
	if akti, traje := p.obrana(ctx); traje {
		return fmt.Sprintf("traje obrana (%s)", akti)
	}
	return p.premaloMjesta()
}

// premaloMjesta javlja kad na disku mape nema mjesta za novi paket uz
// stari: dvostruko od zadnjeg paketa, a barem najmanjeMjesta.
func (p *paketAnalize) premaloMjesta() string {
	treba := max(2*velicinaMape(filepath.Join(p.mapa, analiza.MapaNocnog)), najmanjeMjesta)
	ima, err := p.slobodno(postojeciRoditelj(p.mapa))
	if err != nil {
		return fmt.Sprintf("slobodno mjesto na disku mape %s ne da se izmjeriti (%v)", p.mapa, err)
	}
	if ima < uint64(treba) {
		return fmt.Sprintf("na disku mape %s slobodno je %d MB, a treba barem %d MB", p.mapa, ima>>20, treba>>20)
	}
	return ""
}

// sloziDanas osvježi popis kvarova programa i složi paket; dan zapamti
// samo kad je paket složen ili kad ga ovo računalo ne može složiti sa
// svježim popisom
func (p *paketAnalize) sloziDanas(ctx context.Context, sad time.Time, dan string) {
	if !p.popisSvjez(ctx, sad, dan) {
		return
	}
	u, zatvori, err := p.ulaz(ctx)
	if err != nil {
		log.Printf("paket za analizu, ponovit će se idući put: %v", err)
		return
	}
	defer zatvori()
	n := p.nocni
	n.Sada = sad
	pocetak := time.Now()
	sazetak, err := p.slozi(ctx, u, p.mapa, n)
	if err != nil {
		log.Printf("paket za analizu nije složen, ponovit će se idući put: %v", err)
		return
	}
	log.Printf("paket za analizu: složeno %d dijelova u %s (%s)", sazetak[analiza.KljucDijelova],
		filepath.Join(p.mapa, analiza.MapaNocnog), time.Since(pocetak).Round(time.Second))
	p.zavrsi(ctx, dan)
}

// popisSvjez napiše popis kvarova programa iznova i javlja smije li se
// slagati. Kad popis nije napisan, slaže se idući put; kad ga ovo računalo
// ne piše, danas se ne slaže. Ostale greške popisa (redak koji se ne da
// napisati, a letva zadrži stare retke) samo idu u dnevnik.
func (p *paketAnalize) popisSvjez(ctx context.Context, sad time.Time, dan string) bool {
	err := p.osvjezi(sad)
	switch {
	case errors.Is(err, errBezSvjeze):
		log.Printf("paket za analizu: %v, pa se danas ne slaže", err)
		p.zavrsi(ctx, dan)
		return false
	case errors.Is(err, svjeza.ErrPopisNijeNapisan):
		log.Printf("paket za analizu čeka, popis kvarova programa: %v", err)
		return false
	}
	javiGresku("paket za analizu, popis kvarova programa", err)
	return true
}

// zavrsi zapamti da je posao za dan gotov, i u bazi
func (p *paketAnalize) zavrsi(ctx context.Context, dan string) {
	p.dan = dan
	p.pamti.zapisi(ctx, dan)
}

// velicinaMape je zbroj veličina datoteka u mapi; 0 kad je nema
func velicinaMape(mapa string) int64 {
	stavke, _ := os.ReadDir(mapa) // mape nema prije prvog paketa
	var n int64
	for _, s := range stavke {
		if fi, err := s.Info(); err == nil && fi.Mode().IsRegular() {
			n += fi.Size()
		}
	}
	return n
}

// postojeciRoditelj je najbliža postojeća mapa na putu do zadane: mapa
// paketa nastaje tek pri prvom slaganju, a disk se mjeri prije.
func postojeciRoditelj(put string) string {
	for {
		if _, err := os.Stat(put); err == nil || put == filepath.Dir(put) {
			return put
		}
		put = filepath.Dir(put)
	}
}

// pokreniPaketAnalize vrti slaganje u pozadini dok se program ne ugasi:
// prvi pregled malo nakon pokretanja, pa svakih razmakPaketa. Gašenje
// prekida i slaganje koje traje (ctx).
func pokreniPaketAnalize(ctx context.Context, p *paketAnalize) {
	if p == nil {
		return
	}
	cekaj := time.NewTimer(odgodaPaketa)
	defer cekaj.Stop()
	select {
	case <-ctx.Done():
		return
	case <-cekaj.C:
	}
	t := time.NewTicker(razmakPaketa)
	defer t.Stop()
	for {
		p.jednomDnevno(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// izvoriPaketa su baze i stablo iz kojih se paket slaže
type izvoriPaketa struct {
	registar    *sql.DB // glavna baza: letve, kišomjeri i sektori
	arhivaPut   string
	prognozePut string
	stablo      string
}

// noviPaketAnalize slaže noćni posao iz postavke paket_analize; nil kad je
// postavka prazna ili mapa ne valja (to ide u dnevnik).
func noviPaketAnalize(mapa string, o ovisnostiPrognoze, svjezaArh *svjezaArhiva) *paketAnalize {
	if mapa == "" {
		return nil
	}
	if err := analiza.ProvjeriMapuNocnog(o.podaci, mapa); err != nil {
		log.Printf("paket za analizu se ne slaže, ispravi postavku paket_analize: %v", err)
		return nil
	}
	iz := izvoriPaketa{registar: o.baza, arhivaPut: o.arhivaPut, prognozePut: o.prognozePut, stablo: o.podaci}
	return &paketAnalize{
		mapa: mapa, obrana: o.obrana, radi: radiPosao, osvjezi: svjezaArh.osvjeziKvarove,
		slobodno: func(put string) (uint64, error) {
			m, err := disk.Sustav{}.Izmjeri(put)
			return m.Slobodno, err
		},
		ulaz: iz.ulaz, slozi: analiza.SloziNocni,
		nocni: analiza.Nocni{Verzija: punaVerzija(), RSkripte: filepath.Dir(o.dbPath)},
		pamti: novoPamcenjeDana(o.baza, posaoPaketAnalize),
	}
}

// ulaz otvori arhivu i bazu prognoza samo za čitanje i skupi letve i
// kišomjere iz registra; zatvori zatvara obje baze.
func (iz izvoriPaketa) ulaz(ctx context.Context) (analiza.Ulaz, func(), error) {
	arh, errA := otvoriZaCitanje(iz.arhivaPut)
	pb, errP := otvoriZaCitanje(iz.prognozePut)
	zatvori := func() {
		for _, b := range []*sql.DB{arh, pb} {
			if b != nil {
				_ = b.Close() // samo za čitanje
			}
		}
	}
	letve, errL := letvePaketa(ctx, iz.registar)
	tocke, errT := repository.NewKisomjerRepository(iz.registar, nil).ListKisomjeri(ctx)
	if err := errors.Join(errA, errP, errL, errT); err != nil {
		zatvori()
		return analiza.Ulaz{}, nil, err
	}
	snijeg := prognoza.PostavkeSnijegaURadu()
	return analiza.Ulaz{
		Arhiva: arh, Prognoze: pb, Stablo: iz.stablo, Letve: letve, Tocke: tocke, Snijeg: &snijeg,
		ImaSektor: func(letva string) bool { return prognoza.LetvaImaSektor(ctx, iz.registar, letva) },
		Dnevnik:   dnevnikPaketa{},
	}, zatvori, nil
}

// otvoriZaCitanje otvori bazu samo za čitanje; baze koje nema ne otvori,
// jer bi je veza samo za čitanje javila tek pri prvom upitu
func otvoriZaCitanje(put string) (*sql.DB, error) {
	if _, err := os.Stat(put); err != nil {
		return nil, err
	}
	return sql.Open("sqlite", db.SamoZaCitanje(put)+"&_pragma=busy_timeout(5000)")
}

// letvePaketa su letve registra kako ih paket opisuje
func letvePaketa(ctx context.Context, registar *sql.DB) ([]analiza.Letva, error) {
	postaje, err := repository.NewStationRepository(registar, nil).ListStations(ctx, "", "", "", false)
	letve := make([]analiza.Letva, 0, len(postaje))
	for _, s := range postaje {
		letve = append(letve, analiza.Letva{Sifra: s.Code, Naziv: s.Name, Rijeka: s.Watercourse,
			Stacionaza: s.Stationing, Drzava: oznakaDrzave(s.Zemlja())})
	}
	return letve, err
}

// oznakeDrzava su dvoslovne oznake država letava u paketu
var oznakeDrzava = map[string]string{
	"Hrvatska": "HR", "Mađarska": "HU", "Srbija": "RS", "Slovačka": "SK", "Slovenija": "SI",
	"Austrija": "AT", "Bosna i Hercegovina": "BA", "Crna Gora": "ME", "Njemačka": "DE",
}

// oznakaDrzave je dvoslovna oznaka države; naziv koji program ne zna ide
// kakav jest
func oznakaDrzave(naziv string) string {
	if o, ok := oznakeDrzava[naziv]; ok {
		return o
	}
	return naziv
}

// dnevnikPaketa prepisuje retke dnevnika slaganja u dnevnik programa
type dnevnikPaketa struct{}

func (dnevnikPaketa) Write(b []byte) (int, error) {
	for _, redak := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if redak != "" {
			log.Printf("paket za analizu: %s", redak)
		}
	}
	return len(b), nil
}
