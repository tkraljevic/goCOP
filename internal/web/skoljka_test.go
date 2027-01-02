package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func oznakaIzOdgovora(t *testing.T, s *Server) (string, *httptest.ResponseRecorder) {
	t.Helper()
	w := httptest.NewRecorder()
	s.ShowRazmjenaZnak(w, httptest.NewRequest("GET", "/razmjena/znak", nil))
	var d map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatalf("odgovor nije JSON: %v u %q", err, w.Body.String())
	}
	return d["stanje"], w
}

// Oznaka razmjene u gornjoj traci je jedna riječ iz istog računa kao
// pločica. Čvor koji razmjenu ne prati, nije u mreži ili je u njoj sam nema
// točke; upozorenje WEB synca traži pozornost i izvan mreže; malo mjesta na
// disku na usklađenost ne utječe, kao ni na pločici.
func TestOznakaRazmjeneUGornjojTraci(t *testing.T) {
	malo := time.Now().Add(-2 * time.Minute)
	online := []CvorRazmjene{{Naziv: "laptop", Dostupnost: "online", Zadnja: &malo}}
	for ime, slucaj := range map[string]struct {
		st   *RazmjenaStanje
		zeli string
	}{
		"ne prati":                {nil, "nema"},
		"izvan mreže":             {&RazmjenaStanje{}, "nema"},
		"izvan mreže, upozorenje": {&RazmjenaStanje{Upozorenja: []string{"WEB sync se ne javlja."}}, "ceka"},
		"sam u mreži":             {&RazmjenaStanje{UMrezi: true}, "nema"},
		"usklađeno":               {&RazmjenaStanje{UMrezi: true, Cvorovi: online}, "uskladjeno"},
		"malo mjesta ne smeta":    {&RazmjenaStanje{UMrezi: true, Cvorovi: online, Disk: []DiskRazmjene{{Poruka: "malo mjesta"}}}, "uskladjeno"},
		"čvor ne odgovara":        {&RazmjenaStanje{UMrezi: true, Cvorovi: []CvorRazmjene{{Naziv: "laptop", Dostupnost: "offline", Zadnja: &malo}}}, "ceka"},
		"arhiva čeka":             {&RazmjenaStanje{UMrezi: true, Cvorovi: online, Arhiva: ArhivaRazmjene{Ceka: 3}}, "ceka"},
		"paket zapeo":             {&RazmjenaStanje{UMrezi: true, Cvorovi: online, Arhiva: ArhivaRazmjene{UKazalu: 1, Zapele: []string{"Odbijeno: paket letve x."}}}, "ceka"},
		"upozorenje u mreži":      {&RazmjenaStanje{UMrezi: true, Cvorovi: online, Upozorenja: []string{"Sastajalište bez prijave."}}, "ceka"},
	} {
		s := &Server{}
		if slucaj.st != nil {
			st := *slucaj.st
			s.SetRazmjena(func(context.Context) RazmjenaStanje { return st })
		}
		stanje, w := oznakaIzOdgovora(t, s)
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Errorf("%s: odgovor %d, zaglavlja %v", ime, w.Code, w.Header())
		}
		if stanje != slucaj.zeli {
			t.Errorf("%s: oznaka %q, želi %q", ime, stanje, slucaj.zeli)
		}
	}
}

// Oznaku traži svaka otvorena stranica svake minute, pa se stanje pamti pola
// minute i čvorovi se ne pitaju za svaku; nakon isteka računa se iznova
func TestOznakaRazmjenePamtiStanje(t *testing.T) {
	poziva := 0
	s := &Server{}
	s.SetRazmjena(func(context.Context) RazmjenaStanje {
		poziva++
		return RazmjenaStanje{UMrezi: true, Cvorovi: []CvorRazmjene{{Naziv: "laptop", Dostupnost: "online"}}}
	})
	for i := 0; i < 3; i++ {
		if stanje, _ := oznakaIzOdgovora(t, s); stanje != "uskladjeno" {
			t.Errorf("%d. put: %q", i+1, stanje)
		}
	}
	if poziva != 1 {
		t.Errorf("stanje razmjene računato %d puta za tri upita, želi 1", poziva)
	}
	s.znak.do = time.Now().Add(-time.Second)
	oznakaIzOdgovora(t, s)
	if poziva != 2 {
		t.Errorf("nakon isteka stanje računato %d puta, želi 2", poziva)
	}
}

// pisacKojiPada je odgovor čiji upis ne uspijeva (veza prekinuta)
type pisacKojiPada struct {
	zaglavlja http.Header
	kod       int
}

func (p *pisacKojiPada) Header() http.Header        { return p.zaglavlja }
func (p *pisacKojiPada) Write([]byte) (int, error)  { return 0, errors.New("veza prekinuta") }
func (p *pisacKojiPada) WriteHeader(statusCode int) { p.kod = statusCode }

// Kad se pločica ne može poslati (veza je u međuvremenu prekinuta),
// poslužitelj javi grešku, a ne šuti
func TestPlocicaRazmjeneJaviGreskuUpisa(t *testing.T) {
	s := &Server{}
	s.SetRazmjena(func(context.Context) RazmjenaStanje { return RazmjenaStanje{UMrezi: true} })
	p := &pisacKojiPada{zaglavlja: http.Header{}}
	s.ShowRazmjena(p, httptest.NewRequest("GET", "/razmjena/plocica", nil))
	if p.kod != http.StatusInternalServerError {
		t.Errorf("odgovor %d, želi 500", p.kod)
	}
}

// Oznaku razmjene vidi samo prijavljena osoba, kao i pločicu
func TestOznakaRazmjeneTraziPrijavu(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	w := p.posalji("", "GET", "/razmjena/znak", nil, "")
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
		t.Errorf("bez prijave: %d %s", w.Code, w.Header().Get("Location"))
	}
	w = p.posalji("uprava", "GET", "/razmjena/znak", nil, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"stanje":"nema"`) {
		t.Errorf("prijavljen, bez razmjene: %d %s", w.Code, w.Body.String())
	}
}

// Kad osoba ode sa stranice dok se računa stanje razmjene, račun se ne smije
// prekinuti niti se prekid smije zapamtiti kao „ceka” za ostale stranice.
func TestOznakaRazmjeneOdlazakSaStraniceNeKvariStanje(t *testing.T) {
	malo := time.Now().Add(-time.Minute)
	uskladjeno := RazmjenaStanje{UMrezi: true, Cvorovi: []CvorRazmjene{{Naziv: "laptop", Dostupnost: "online", Zadnja: &malo}}}
	krenuo := make(chan struct{})
	pusti := make(chan struct{})
	var poziva atomic.Int32
	s := &Server{}
	s.SetRazmjena(func(ctx context.Context) RazmjenaStanje {
		if poziva.Add(1) == 1 {
			close(krenuo)
			select {
			case <-pusti:
			case <-ctx.Done():
				return RazmjenaStanje{Upozorenja: []string{"Stanje razmjene se ne da pročitati: " + ctx.Err().Error()}}
			}
		}
		return uskladjeno
	})

	reqCtx, otkazi := context.WithCancel(context.Background())
	odgovor1 := make(chan string, 1)
	go func() {
		odgovor1 <- s.oznakaRazmjene(reqCtx)
	}()
	select {
	case <-krenuo:
	case <-time.After(20 * time.Second):
		t.Fatal("račun stanja razmjene nije krenuo")
	}
	// osoba odlazi sa stranice prije završetka računa
	otkazi()
	select {
	case st1 := <-odgovor1:
		if st1 != "nema" {
			t.Errorf("prekinuti prvi zahtjev bez ranijeg stanja vratio je %q, očekivano \"nema\"", st1)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("prekinuti zahtjev nije se odmah vratio")
	}
	close(pusti)

	// sljedeći zahtjev vidi pravo usklađeno stanje, a račun je obavljen samo jednom
	if st2 := s.oznakaRazmjene(context.Background()); st2 != "uskladjeno" {
		t.Errorf("sljedeći zahtjev nakon odlaska dobio je %q, očekivano \"uskladjeno\"", st2)
	}
	if n := poziva.Load(); n != 1 {
		t.Errorf("račun je pokrenut %d puta, očekivano 1", n)
	}
}

// Istodobni zahtjevi dijele jedan račun: ne pokreću se usporedni računi, a
// zahtjev koji se prekine odmah se vraća bez zaustavljanja ostalih.
func TestOznakaRazmjeneIstodobniZahtjeviJedanRacun(t *testing.T) {
	malo := time.Now().Add(-time.Minute)
	uskladjeno := RazmjenaStanje{UMrezi: true, Cvorovi: []CvorRazmjene{{Naziv: "laptop", Dostupnost: "online", Zadnja: &malo}}}
	krenuo := make(chan struct{})
	pusti := make(chan struct{})
	var aktivnih, najvise, ukupno atomic.Int32
	s := &Server{}
	s.SetRazmjena(func(ctx context.Context) RazmjenaStanje {
		n := aktivnih.Add(1)
		defer aktivnih.Add(-1)
		for {
			st := najvise.Load()
			if n <= st || najvise.CompareAndSwap(st, n) {
				break
			}
		}
		if ukupno.Add(1) == 1 {
			close(krenuo)
			select {
			case <-pusti:
			case <-ctx.Done():
				return RazmjenaStanje{Upozorenja: []string{"prekinuto"}}
			}
		}
		return uskladjeno
	})

	var wg sync.WaitGroup
	rez := make([]string, 3)
	req2Ctx, otkazi2 := context.WithCancel(context.Background())

	wg.Add(1)
	go func() {
		defer wg.Done()
		rez[0] = s.oznakaRazmjene(context.Background())
	}()
	select {
	case <-krenuo:
	case <-time.After(20 * time.Second):
		t.Fatal("prvi račun nije krenuo")
	}

	gotov2 := make(chan string, 1)
	go func() {
		gotov2 <- s.oznakaRazmjene(req2Ctx)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		rez[2] = s.oznakaRazmjene(context.Background())
	}()

	// drugi zahtjev odlazi dok račun još traje — mora se vratiti odmah, bez čekanja
	otkazi2()
	select {
	case rez[1] = <-gotov2:
	case <-time.After(20 * time.Second):
		t.Fatal("drugi zahtjev ostao je blokiran nakon prekida")
	}
	close(pusti)
	wg.Wait()

	if rez[0] != "uskladjeno" || rez[2] != "uskladjeno" {
		t.Errorf("prvi i treći zahtjev: %q, %q; očekivano oba \"uskladjeno\"", rez[0], rez[2])
	}
	if rez[1] != "nema" {
		t.Errorf("prekinuti drugi zahtjev: %q, očekivano \"nema\"", rez[1])
	}
	if najvise.Load() != 1 || ukupno.Load() != 1 {
		t.Errorf("aktivnih najviše %d, ukupno %d; očekivano 1 i 1", najvise.Load(), ukupno.Load())
	}
}

// Neuspio račun (Neprocitano) i istek vlastitog roka ne pamte se kao stanje:
// bez ranijeg stanja vraća se „nema”, a uz ranije zapamćeno to zadnje poznato,
// dok sljedeći zahtjev odmah pokušava ponovno.
func TestOznakaRazmjeneNeuspioIIstekliRacunNePamtiSe(t *testing.T) {
	malo := time.Now().Add(-time.Minute)
	uskladjeno := RazmjenaStanje{UMrezi: true, Cvorovi: []CvorRazmjene{{Naziv: "laptop", Dostupnost: "online", Zadnja: &malo}}}
	ceka := RazmjenaStanje{UMrezi: true, Cvorovi: []CvorRazmjene{{Naziv: "laptop", Dostupnost: "offline", Zadnja: &malo}}}
	kvar := RazmjenaStanje{Neprocitano: true, Upozorenja: []string{"Stanje razmjene se ne da pročitati: baza zauzeta"}}

	ishodi := []RazmjenaStanje{kvar, uskladjeno, kvar, ceka}
	i := 0
	s := &Server{}
	s.SetRazmjena(func(context.Context) RazmjenaStanje {
		st := ishodi[i]
		i++
		return st
	})

	// 1. kvar bez ranijeg stanja -> „nema”, nije zapamćeno
	if got := s.oznakaRazmjene(context.Background()); got != "nema" {
		t.Fatalf("kvar bez ranijeg stanja: %q, očekivano \"nema\"", got)
	}
	// 2. sljedeći poziv odmah računa iznova i dobiva „uskladjeno”
	if got := s.oznakaRazmjene(context.Background()); got != "uskladjeno" {
		t.Fatalf("uspjeh nakon kvara: %q, očekivano \"uskladjeno\"", got)
	}
	// 3. nakon isteka roka predmemorije kvar vraća zadnje poznato „uskladjeno” i ne pamti se
	s.znak.do = time.Now().Add(-time.Second)
	if got := s.oznakaRazmjene(context.Background()); got != "uskladjeno" {
		t.Fatalf("kvar uz zadnje poznato: %q, očekivano \"uskladjeno\"", got)
	}
	// 4. sljedeći poziv odmah računa iznova i vidi stvarno „ceka”
	if got := s.oznakaRazmjene(context.Background()); got != "ceka" {
		t.Fatalf("sljedeći poziv nakon kvara: %q, očekivano \"ceka\"", got)
	}

	// istek vlastitog roka čekanja ne prepisuje zadnje poznato stanje
	s2 := &Server{}
	zapamceno := time.Now().Add(-time.Second)
	s2.znak.stanje, s2.znak.do = "uskladjeno", zapamceno
	s2.SetRazmjena(func(ctx context.Context) RazmjenaStanje {
		<-ctx.Done()
		return RazmjenaStanje{Upozorenja: []string{"istekao rok"}}
	})
	gotovo := make(chan struct{})
	s2.znak.radi = gotovo
	s2.izracunajZnak(gotovo, 15*time.Millisecond)
	if s2.zadnjaOznakaRazmjene() != "uskladjeno" || !s2.znak.do.Equal(zapamceno) {
		t.Errorf("istek roka promijenio je zapamćeno stanje: %q do=%v", s2.zadnjaOznakaRazmjene(), s2.znak.do)
	}

	// dok se stanje dulje ne da pročitati, stara zelena točka ne ostaje
	s2.znak.do = time.Now().Add(-najstarijiZnak - time.Second)
	if got := s2.zadnjaOznakaRazmjene(); got != "nema" {
		t.Errorf("prestaro stanje: %q, očekivano \"nema\"", got)
	}
}
