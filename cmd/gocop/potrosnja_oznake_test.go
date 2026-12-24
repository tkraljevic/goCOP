package main

import (
	"bytes"
	"context"
	"errors"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/potrosnja"
	"gocop/internal/prognoza"
	"gocop/internal/svjeza"
	"gocop/internal/ulogecvora"
)

// oznakeStoga vraća oznake skupine gorutina u čijem je stogu funkcija; snimka
// zadataka u obliku debug=1 piše oznake uz svaku skupinu
func oznakeStoga(t *testing.T, funkcija string) string {
	t.Helper()
	var b bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&b, 1); err != nil {
		t.Fatal(err)
	}
	for _, skupina := range strings.Split(b.String(), "\n\n") {
		if !strings.Contains(skupina, funkcija) {
			continue
		}
		for _, redak := range strings.Split(skupina, "\n") {
			if oznake, ima := strings.CutPrefix(redak, "# labels: "); ima {
				return oznake
			}
		}
		return ""
	}
	t.Fatalf("u snimci zadataka nema %s", funkcija)
	return ""
}

// Svježa arhiva kreće iz satnog kruga, ali u snimci potrošnje nosi svoju
// oznaku, ne oznaku satnog kruga.
func TestSvjezaArhivaIzSatnogKrugaImaSvojuOznaku(t *testing.T) {
	var oznake string
	s := &svjezaArhiva{ulagac: &svjeza.Ulagac{}, uloge: func() ulogecvora.Uloge {
		oznake = oznakeStoga(t, "uloziIIzdaj")
		return ulogecvora.Uloge{}
	}}
	prije, _ := potrosnja.Posao(potrosnja.SvjezaArhiva)
	gotovo := make(chan struct{})
	potrosnja.Radi(context.Background(), potrosnja.SatniKrug, func(context.Context) {
		go func() {
			defer close(gotovo)
			s.jednomDnevno(time.Date(2026, 12, 2, 2, 10, 0, 0, time.UTC))
		}()
	})
	<-gotovo
	if oznake != `{"posao":"svježa arhiva"}` {
		t.Fatalf("svježa arhiva radi pod oznakama %s", oznake)
	}
	if s, _ := potrosnja.Posao(potrosnja.SvjezaArhiva); s.Pokretanja != prije.Pokretanja+1 {
		t.Fatalf("svježa arhiva nije zabilježena: %+v", s)
	}
}

// Petlje koje su bile bezimene u run() rade svoj posao pod svojim imenom i
// staju kad stane program.
func TestCiscenjeSesijaIFotografijaPodSvojimImenom(t *testing.T) {
	prijeS, _ := potrosnja.Posao(potrosnja.CiscenjeSesija)
	prijeF, _ := potrosnja.Posao(potrosnja.BrisanjeFotografija)
	ctx, stani := context.WithCancel(context.Background())
	ses, fot := &lazneSesije{ocisceno: make(chan struct{}, 1)}, &lazneFotografije{dani: make(chan int, 1)}
	gotovo := make(chan struct{}, 2)
	go func() { cistiSesije(ctx, ses, ses, time.Millisecond); gotovo <- struct{}{} }()
	go func() { brisiStareFotografije(ctx, fot, fot, time.Hour); gotovo <- struct{}{} }()
	if dani := <-fot.dani; dani != models.ZadanoCuvanjeSlikaDana {
		t.Errorf("fotografije starije od %d dana, želim %d", dani, models.ZadanoCuvanjeSlikaDana)
	}
	<-ses.ocisceno
	stani()
	<-gotovo
	<-gotovo
	if s, _ := potrosnja.Posao(potrosnja.CiscenjeSesija); s.Pokretanja <= prijeS.Pokretanja || s.RadiSada != 0 {
		t.Errorf("čišćenje sesija: prije %+v, poslije %+v", prijeS, s)
	}
	if f, _ := potrosnja.Posao(potrosnja.BrisanjeFotografija); f.Pokretanja != prijeF.Pokretanja+1 || f.RadiSada != 0 {
		t.Errorf("brisanje fotografija: prije %+v, poslije %+v", prijeF, f)
	}
}

type lazneSesije struct {
	ocisceno chan struct{}
	greska   error
}

func (*lazneSesije) CleanExpiredSessions() error { return nil }
func (s *lazneSesije) Ocisti(context.Context) (int, error) {
	select {
	case s.ocisceno <- struct{}{}:
	default:
	}
	return 0, s.greska
}

type lazneFotografije struct {
	dani     chan int
	obrisano int64
	greska   error
	opcije   error // greška čitanja opcija
}

func (f *lazneFotografije) ProcitajOpcije(context.Context) (models.Opcije, error) {
	return models.Opcije{}, f.opcije
}
func (f *lazneFotografije) ObrisiStareSlike(_ context.Context, dani int) (int64, error) {
	select {
	case f.dani <- dani:
	default:
	}
	return f.obrisano, f.greska
}

// Greške čišćenja i brisanja samo se zapišu; petlje rade dalje i staju s
// programom.
func TestCiscenjeIBrisanjeUzGreske(t *testing.T) {
	ctx, stani := context.WithCancel(context.Background())
	ses := &lazneSesije{ocisceno: make(chan struct{}, 1), greska: errors.New("baza zaključana")}
	gotovo := make(chan struct{})
	go func() { cistiSesije(ctx, ses, ses, time.Millisecond); close(gotovo) }()
	<-ses.ocisceno
	stani()
	<-gotovo

	for _, f := range []*lazneFotografije{
		{dani: make(chan int, 1), greska: errors.New("disk pun")},
		{dani: make(chan int, 1), obrisano: 3},
	} {
		ctx, stani := context.WithCancel(context.Background())
		stani() // poslije prvog prolaza ne čeka dan
		brisiStareFotografije(ctx, f, f, time.Hour)
		if len(f.dani) != 1 {
			t.Fatal("prvi prolaz nije pokrenut")
		}
	}
}

// Kad se rok čuvanja ne da pročitati, taj se prolaz ne briše ništa, a dnevnik
// kaže zašto. Zadani rok od 180 dana može biti kraći od postavljenog.
func TestBrisanjeFotografijaBezProcitanogRoka(t *testing.T) {
	dnevnik := zapisDnevnika(t)
	ctx, stani := context.WithCancel(context.Background())
	stani() // poslije prvog prolaza ne čeka dan
	f := &lazneFotografije{dani: make(chan int, 1), opcije: errors.New("baza zaključana")}
	brisiStareFotografije(ctx, f, f, time.Hour)
	if len(f.dani) != 0 {
		t.Errorf("rok nije pročitan, a brisalo se starije od %d dana", <-f.dani)
	}
	if !strings.Contains(dnevnik.String(), "rok čuvanja nije pročitan, pa se danas ne briše ništa: baza zaključana") {
		t.Errorf("dnevnik: %q", dnevnik)
	}
}

// Odgovaranje na probe iz lokalne mreže radi pod svojim imenom i vraća
// grešku glasnika.
func TestPronalazenjeNaLANPodSvojimImenom(t *testing.T) {
	g := &lazniGlasnik{greska: errors.New("vrata zauzeta")}
	if err := pronalazenjeNaLAN(context.Background(), g); !errors.Is(err, g.greska) {
		t.Fatalf("greška %v", err)
	}
	if g.oznake != `{"posao":"`+potrosnja.PronalazenjeLAN+`"}` {
		t.Fatalf("glasnik radi pod oznakama %s", g.oznake)
	}
}

type lazniGlasnik struct {
	greska error
	oznake string
}

func (g *lazniGlasnik) Announce(ctx context.Context) error {
	var dijelovi []string
	pprof.ForLabels(ctx, func(k, v string) bool { dijelovi = append(dijelovi, `"`+k+`":"`+v+`"`); return true })
	g.oznake = "{" + strings.Join(dijelovi, ",") + "}"
	return g.greska
}

// Izdanja primljena razmjenom upisuju se pod svojim imenom, ne pod
// oznakom razmjene; tuđe verzije se ne upisuju
func TestPrimljenaIzdanjaPodSvojimImenom(t *testing.T) {
	prije, _ := potrosnja.Posao(potrosnja.PrimanjeIzdanja)
	p := &primateljIzdanja{}
	p.primi([]ledger.Version{{Entity: "dionice"}})
	p.primi([]ledger.Version{{Entity: prognoza.EntitetIzdanja}, {Entity: "dionice"}})
	for range 1000 {
		if s, _ := potrosnja.Posao(potrosnja.PrimanjeIzdanja); s.Pokretanja == prije.Pokretanja+1 && s.RadiSada == 0 {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	s, _ := potrosnja.Posao(potrosnja.PrimanjeIzdanja)
	t.Fatalf("primanje izdanja: prije %+v, poslije %+v", prije, s)
}
