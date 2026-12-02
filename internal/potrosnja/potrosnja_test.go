package potrosnja

import (
	"bytes"
	"context"
	"runtime/pprof"
	"strings"
	"testing"
	"time"
)

// snimkaZadataka vraća snimku gorutina u čitljivom obliku (debug=1), koji
// uz svaku skupinu gorutina piše i oznake
func snimkaZadataka(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&b, 1); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// pricekajOznaku čeka da se gorutina s oznakama pojavi u snimci
func pricekajOznaku(t *testing.T, oznake string) string {
	t.Helper()
	for range 200 {
		s := snimkaZadataka(t)
		if strings.Contains(s, oznake) {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("u snimci zadataka nema %s:\n%s", oznake, snimkaZadataka(t))
	return ""
}

func TestPosaoSeVidiUSnimciZadatakaSOznakom(t *testing.T) {
	stani := make(chan struct{})
	gotovo := make(chan struct{})
	go func() {
		defer close(gotovo)
		Radi(context.Background(), "proba oznake", func(context.Context) { <-stani })
	}()
	pricekajOznaku(t, `labels: {"posao":"proba oznake"}`)
	close(stani)
	<-gotovo
}

func TestGorutinaNasljedujeOznakuAVlastitiPosaoImaSvoju(t *testing.T) {
	stani := make(chan struct{})
	gotovo := make(chan struct{})
	// roditelj je web zahtjev: dijete s vlastitim Radi ne smije ponijeti rutu
	go Web(context.Background(), "GET /proba/{id}", false, func(ctx context.Context) {
		Radi(ctx, "roditelj", func(ctx context.Context) {
			go func() { <-stani }() // nasljeđuje „roditelj”
			go Radi(ctx, "dijete", func(context.Context) { <-stani })
			<-stani
		})
		close(gotovo)
	})
	s := pricekajOznaku(t, `labels: {"posao":"dijete"}`)
	if !strings.Contains(s, `labels: {"posao":"roditelj"}`) {
		t.Fatalf("roditelj i gorutina koju je pokrenuo nemaju oznaku:\n%s", s)
	}
	if strings.Contains(s, `"posao":"dijete", "ruta"`) || strings.Contains(s, `"posao":"roditelj", "ruta"`) {
		t.Fatalf("posao je ponio rutu web zahtjeva:\n%s", s)
	}
	close(stani)
	<-gotovo
}

func TestKorakIOznakaDodajuSeOznaciPosla(t *testing.T) {
	stani := make(chan struct{})
	gotovo := make(chan struct{})
	go func() {
		defer close(gotovo)
		Radi(context.Background(), "krug za probu", func(ctx context.Context) {
			Korak(ctx, "uvoz", func(ctx context.Context) {
				Oznaci(ctx, func(context.Context) { <-stani }, KljucIzvora, "izmišljeni izvor")
			})
		})
	}()
	pricekajOznaku(t, `labels: {"izvor":"izmišljeni izvor", "korak":"uvoz", "posao":"krug za probu"}`)
	close(stani)
	<-gotovo
}

func TestPoslijePoslaGorutinaVracaOznakeRoditelja(t *testing.T) {
	stani := make(chan struct{})
	var unutra string
	pprof.Do(context.Background(), pprof.Labels(KljucPosla, "vanjski za probu"), func(ctx context.Context) {
		Radi(ctx, "unutarnji", func(ctx context.Context) {
			unutra, _ = pprof.Label(ctx, KljucPosla)
		})
		// gorutina pokrenuta poslije posla nasljeđuje vraćenu oznaku
		go func() { <-stani }()
	})
	if unutra != "unutarnji" {
		t.Fatalf("unutra %q", unutra)
	}
	pricekajOznaku(t, `labels: {"posao":"vanjski za probu"}`)
	close(stani)
}

func TestKontekstPoslaZadrzavaRokIVrijednosti(t *testing.T) {
	type kljuc struct{}
	roditelj, otkazi := context.WithCancel(context.WithValue(context.Background(), kljuc{}, "vrijednost"))
	Radi(roditelj, "kontekst", func(ctx context.Context) {
		if ctx.Value(kljuc{}) != "vrijednost" {
			t.Error("posao je izgubio vrijednost iz konteksta")
		}
		otkazi()
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Error("otkazivanje roditelja nije stiglo do posla")
		}
	})
}

func TestTrajanjeSeZbrajaTocno(t *testing.T) {
	sad := time.Date(2026, 12, 2, 14, 45, 0, 0, time.UTC)
	e := novaEvidencija(func() time.Time { return sad })
	bez := context.Background()

	e.pod(bez, bez, "satni krug", func(context.Context) { sad = sad.Add(3 * time.Minute) })
	e.pod(bez, bez, "satni krug", func(context.Context) { sad = sad.Add(5 * time.Minute) })
	pocetakTreceg := sad
	e.pod(bez, bez, "satni krug", func(context.Context) {
		sad = sad.Add(10 * time.Second)
		s := e.stanje()[0]
		if s.RadiSada != 1 || s.Pokretanja != 3 || !s.ZadnjiPocetak.Equal(pocetakTreceg) {
			t.Errorf("dok radi: %+v", s)
		}
		if s.ZadnjeTrajanje != 5*time.Minute || s.Prosjek != 4*time.Minute {
			t.Errorf("posao u tijeku ne smije ući u prosjek: %+v", s)
		}
		sad = sad.Add(50 * time.Second)
	})
	s := e.stanje()[0]
	want := StanjePosla{Ime: "satni krug", Pokretanja: 3, ZadnjiPocetak: pocetakTreceg,
		ZadnjeTrajanje: time.Minute, Prosjek: 3 * time.Minute}
	if s != want {
		t.Fatalf("stanje %+v, želim %+v", s, want)
	}
}

func TestTrajanjeSeBiljeziIKadPosaoPukne(t *testing.T) {
	sad := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	e := novaEvidencija(func() time.Time { return sad })
	func() {
		defer func() {
			if recover() == nil {
				t.Error("posao je trebao puknuti")
			}
		}()
		e.pod(context.Background(), context.Background(), "pukne", func(context.Context) {
			sad = sad.Add(2 * time.Second)
			panic("izmišljena greška")
		})
	}()
	s := e.stanje()[0]
	if s.RadiSada != 0 || s.ZadnjeTrajanje != 2*time.Second {
		t.Fatalf("posao koji je pukao: %+v", s)
	}
}

func TestPosloviPoImenu(t *testing.T) {
	e := novaEvidencija(time.Now)
	bez := context.Background()
	for _, ime := range []string{"razmjena", "nadzor diska", "satni krug"} {
		e.pod(bez, bez, ime, func(context.Context) {})
	}
	var imena []string
	for _, s := range e.stanje() {
		imena = append(imena, s.Ime)
	}
	if strings.Join(imena, ",") != "nadzor diska,razmjena,satni krug" {
		t.Fatalf("redoslijed %v", imena)
	}
}

func TestPosaoIzZadaneEvidencije(t *testing.T) {
	if _, ok := Posao("posao koji se nije pokrenuo"); ok {
		t.Fatal("nepokrenut posao ne smije imati stanje")
	}
	prije, _ := Posao("jednom za probu")
	Radi(context.Background(), "jednom za probu", func(context.Context) {})
	s, ok := Posao("jednom za probu")
	if !ok || s.Pokretanja != prije.Pokretanja+1 {
		t.Fatalf("stanje %+v", s)
	}
	nadeno := false
	for _, p := range Poslovi() {
		nadeno = nadeno || p.Ime == "jednom za probu"
	}
	if !nadeno {
		t.Fatal("Poslovi nema pokrenuti posao")
	}
}

func TestWebNosiRutuIBiljeziTrajanje(t *testing.T) {
	prije, _ := Posao(PosaoWeb)
	var posao, ruta string
	Web(context.Background(), "GET /stations/{id}", true, func(ctx context.Context) {
		posao, _ = pprof.Label(ctx, KljucPosla)
		ruta, _ = pprof.Label(ctx, KljucRute)
	})
	if posao != PosaoWeb || ruta != "GET /stations/{id}" {
		t.Fatalf("posao %q, ruta %q", posao, ruta)
	}
	poslije, _ := Posao(PosaoWeb)
	if poslije.Pokretanja != prije.Pokretanja+1 {
		t.Fatalf("web zahtjev nije zabilježen: prije %d, poslije %d", prije.Pokretanja, poslije.Pokretanja)
	}

	// tok događaja se označava, ali ne mjeri
	Web(context.Background(), "GET /api/events", false, func(context.Context) {})
	if s, _ := Posao(PosaoWeb); s.Pokretanja != poslije.Pokretanja {
		t.Fatalf("tok događaja je ušao u trajanje weba: %+v", s)
	}
}

func TestWebSeNeOznacavaDvaput(t *testing.T) {
	prije, _ := Posao(PosaoWeb)
	var ruta string
	Web(context.Background(), "GET /vanjska", true, func(ctx context.Context) {
		Web(ctx, "GET /unutarnja", true, func(ctx context.Context) {
			ruta, _ = pprof.Label(ctx, KljucRute)
		})
	})
	if ruta != "GET /vanjska" {
		t.Fatalf("unutarnji rukovatelj je promijenio rutu u %q", ruta)
	}
	if s, _ := Posao(PosaoWeb); s.Pokretanja != prije.Pokretanja+1 {
		t.Fatalf("jedan zahtjev zabilježen %d puta", s.Pokretanja-prije.Pokretanja)
	}
}

func TestStalniPosaoImaOznakuBezTrajanja(t *testing.T) {
	var posao string
	Stalno(context.Background(), "stalno za probu", func(ctx context.Context) {
		posao, _ = pprof.Label(ctx, KljucPosla)
	})
	if posao != "stalno za probu" {
		t.Fatalf("oznaka %q", posao)
	}
	if _, ok := Posao("stalno za probu"); ok {
		t.Fatal("stalnom poslu ne smije se bilježiti trajanje")
	}
}
