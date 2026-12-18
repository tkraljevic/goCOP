package web

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// posluziZaTest pokrene web na slobodnom portu s rokovima po ruti; vraća
// adresu, klijenta bez dijeljenih veza i kanal s ishodom posluživanja
func posluziZaTest(t *testing.T, s *Server) (string, *http.Client, <-chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	sluzi := make(chan error, 1)
	go func() { sluzi <- s.posluzi(ln, s.rokovi(s.mux)) }()
	klijent := &http.Client{Transport: &http.Transport{}}
	t.Cleanup(klijent.CloseIdleConnections)
	return "http://" + ln.Addr().String(), klijent, sluzi
}

// Gašenje prekine tok događaja odmah, a zahtjev u tijeku pričeka: Ugasi se
// vrati tek kad on završi, a novi zahtjev poslije više ne prolazi.
func TestUgasiCekaZahtjevUTijekuIPrekidaTok(t *testing.T) {
	s := &Server{mux: http.NewServeMux(), slusa: make(chan struct{})}
	krenuo, pusti := make(chan struct{}), make(chan struct{})
	s.mux.HandleFunc("GET /sporo", func(w http.ResponseWriter, r *http.Request) {
		close(krenuo)
		<-pusti
		_, _ = io.WriteString(w, "gotovo")
	})
	tokKrenuo, tokGotov := make(chan struct{}), make(chan struct{})
	s.mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "event: connected\n\n")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("tok se ne da poslati: %v", err)
		}
		close(tokKrenuo)
		<-r.Context().Done()
		close(tokGotov)
	})
	adresa, klijent, sluzi := posluziZaTest(t, s)

	tok, err := klijent.Get(adresa + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer tok.Body.Close()
	<-tokKrenuo
	select {
	case <-s.Slusa():
	default:
		t.Fatal("Slusa nije javio da web sluša")
	}

	sporo := make(chan string, 1)
	go func() {
		odg, err := klijent.Get(adresa + "/sporo")
		if err != nil {
			sporo <- "greška: " + err.Error()
			return
		}
		defer odg.Body.Close()
		b, err := io.ReadAll(odg.Body)
		if err != nil {
			sporo <- "greška čitanja: " + err.Error()
			return
		}
		sporo <- string(b)
	}()
	<-krenuo

	ctx, otkazi := context.WithTimeout(context.Background(), 5*time.Second)
	defer otkazi()
	ugasen := make(chan error, 1)
	go func() { ugasen <- s.Ugasi(ctx) }()

	select {
	case <-tokGotov:
	case <-time.After(2 * time.Second):
		t.Fatal("gašenje nije prekinulo tok događaja")
	}
	select {
	case err := <-ugasen:
		t.Fatalf("Ugasi se vratio dok zahtjev još radi: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	close(pusti)
	if b := <-sporo; b != "gotovo" {
		t.Fatalf("zahtjev u tijeku nije završio: %q", b)
	}
	if err := <-ugasen; err != nil {
		t.Fatalf("Ugasi: %v", err)
	}
	if err := <-sluzi; !errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("posluživanje je završilo s %v", err)
	}
	if odg, err := klijent.Get(adresa + "/sporo"); err == nil {
		odg.Body.Close()
		t.Fatal("web prima nove zahtjeve nakon gašenja")
	}
}

// Zahtjev koji ne završi u roku ostaje bez veze. Rukovatelj koji ne prati
// kontekst radi i dalje, a Ugasi to javi nakon kratkog čekanja.
func TestUgasiPrekidaZahtjevPoslijeRoka(t *testing.T) {
	staro := CekanjeRukovatelja
	CekanjeRukovatelja = 100 * time.Millisecond
	t.Cleanup(func() { CekanjeRukovatelja = staro })
	s := &Server{mux: http.NewServeMux()}
	krenuo, pusti := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(pusti) })
	s.mux.HandleFunc("GET /zapelo", func(w http.ResponseWriter, r *http.Request) {
		close(krenuo)
		<-pusti
	})
	adresa, klijent, _ := posluziZaTest(t, s)

	odgovor := make(chan error, 1)
	go func() {
		odg, err := klijent.Get(adresa + "/zapelo")
		if err == nil {
			_, err = io.ReadAll(odg.Body)
			odg.Body.Close()
		}
		odgovor <- err
	}()
	<-krenuo

	ctx, otkazi := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer otkazi()
	pocetak := time.Now()
	err := s.Ugasi(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Ugasi nakon roka: %v", err)
	}
	var n *NedovrseniZahtjevi
	if !errors.As(err, &n) || n.Zatvoreno != 1 || n.JosRadi != 1 {
		t.Fatalf("Ugasi nakon roka javlja %#v, a jedan zahtjev još radi", err)
	}
	if d := time.Since(pocetak); d > 2*time.Second {
		t.Fatalf("Ugasi je čekao %s, a rok je 200 ms", d)
	}
	select {
	case err := <-odgovor:
		if err == nil {
			t.Fatal("zapeli zahtjev je dobio cijeli odgovor")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("veza zapelog zahtjeva nije prekinuta")
	}
}

// Rukovatelj koji prati kontekst izađe čim mu se veza zatvori, pa Ugasi
// javlja da nijedan više ne radi
func TestUgasiCekaRukovateljaKojiPratiKontekst(t *testing.T) {
	s := &Server{mux: http.NewServeMux()}
	krenuo := make(chan struct{})
	s.mux.HandleFunc("GET /dugo", func(w http.ResponseWriter, r *http.Request) {
		close(krenuo)
		<-r.Context().Done()
	})
	adresa, klijent, _ := posluziZaTest(t, s)
	go func() {
		if odg, err := klijent.Get(adresa + "/dugo"); err == nil {
			odg.Body.Close()
		}
	}()
	<-krenuo

	ctx, otkazi := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer otkazi()
	var n *NedovrseniZahtjevi
	if err := s.Ugasi(ctx); !errors.As(err, &n) || n.Zatvoreno != 1 || n.JosRadi != 0 {
		t.Fatalf("Ugasi javlja %v, a rukovatelj je stao čim je veza zatvorena", err)
	}
}

// Veza bez zahtjeva (preconnect preglednika) ne drži gašenje do kraja roka
// i ne javlja se kao prekinuti zahtjev
func TestUgasiNeCekaPraznuVezu(t *testing.T) {
	s := &Server{mux: http.NewServeMux()}
	adresa, _, _ := posluziZaTest(t, s)
	veza, err := net.Dial("tcp", strings.TrimPrefix(adresa, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer veza.Close()
	// pričekaj da je poslužitelj vezu primio
	for i := 0; ; i++ {
		s.gasenje.mu.Lock()
		n := len(s.gasenje.nove)
		s.gasenje.mu.Unlock()
		if n == 1 {
			break
		}
		if i > 200 {
			t.Fatal("poslužitelj nije primio vezu")
		}
		time.Sleep(10 * time.Millisecond)
	}

	ctx, otkazi := context.WithTimeout(context.Background(), 5*time.Second)
	defer otkazi()
	pocetak := time.Now()
	if err := s.Ugasi(ctx); err != nil {
		t.Fatalf("Ugasi uz praznu vezu: %v", err)
	}
	if d := time.Since(pocetak); d > time.Second {
		t.Fatalf("prazna veza je držala gašenje %s", d)
	}
}

// Web koji se ugasio prije nego što je počeo slušati ne sluša: slušalica
// se zatvori, a Slusa ostaje otvoren
func TestPosluziNakonGasenjaNeSlusa(t *testing.T) {
	s := &Server{mux: http.NewServeMux(), slusa: make(chan struct{})}
	if err := s.Ugasi(context.Background()); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.posluzi(ln, s.mux); !errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("posluzi nakon gašenja: %v", err)
	}
	if _, err := ln.Accept(); err == nil {
		t.Fatal("slušalica je ostala otvorena")
	}
	select {
	case <-s.Slusa():
		t.Fatal("Slusa javlja da web sluša")
	default:
	}
}

// Veza koja stigne kad je gašenje već počelo zatvara se odmah, a veza koja
// je poslala zahtjev više se ne pamti kao prazna
func TestStanjeVezeNakonGasenja(t *testing.T) {
	var g gasenjeWeba
	a, b := net.Pipe()
	defer b.Close()
	g.stanjeVeze(a, http.StateNew)
	g.stanjeVeze(a, http.StateActive)
	if len(g.nove) != 0 {
		t.Fatal("veza sa zahtjevom ostala je među praznima")
	}
	g.ugasen = true
	c, d := net.Pipe()
	defer d.Close()
	g.stanjeVeze(c, http.StateNew)
	if _, err := c.Write([]byte("x")); err == nil {
		t.Fatal("veza stigla nakon početka gašenja nije zatvorena")
	}
	a.Close()
}

// Poruka o nedovršenim zahtjevima kaže i radi li koji još
func TestNedovrseniZahtjeviPoruka(t *testing.T) {
	stali := (&NedovrseniZahtjevi{Zatvoreno: 2}).Error()
	if !strings.Contains(stali, "2") || !strings.Contains(stali, "stali") {
		t.Fatalf("poruka kad su svi stali: %q", stali)
	}
	rade := (&NedovrseniZahtjevi{Zatvoreno: 2, JosRadi: 1}).Error()
	if !strings.Contains(rade, "1 ih i dalje radi") {
		t.Fatalf("poruka kad jedan još radi: %q", rade)
	}
}
