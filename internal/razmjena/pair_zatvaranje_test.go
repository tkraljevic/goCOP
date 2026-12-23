package razmjena

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// Iza potvrde smiju stići samo razmaci: uz njih je uparivanje završeno, a uz
// svaki drugi sadržaj nije
func TestSadrzajIzaPotvrde(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for visak, zelim := range map[string]bool{" \r\n": true, "x": false} {
		ceka, adresa := cekajUparivanje(t, ctx, newKey(t), Identity{Protocol: "proba", DeviceID: "A"})
		druga, err := Dial(ctx, newKey(t), Identity{Protocol: "proba", DeviceID: "B"}, adresa)
		if err != nil {
			t.Fatal(err)
		}
		prva := <-ceka
		if prva.err != nil {
			t.Fatal(prva.err)
		}
		if err := druga.posaljiPotvrdu(true, nil); err != nil {
			t.Fatal(err)
		}
		ok, _, err := prva.res.FinishNakonDruge(func(json.RawMessage) (any, error) {
			_, err := druga.conn.Write([]byte(visak))
			go func() { // pročita odgovor pa zatvori vezu
				_, _ = druga.conn.Read(make([]byte, 1024)) // sadržaj odgovora ovdje nije važan
				_ = druga.conn.Close()
			}()
			return "paket", err
		})
		if ok != zelim || !zelim && (err == nil || !strings.Contains(err.Error(), "unexpected data")) {
			t.Errorf("iza potvrde %q: %v, %v", visak, ok, err)
		}
	}
}

// Druga strana potvrdi pa zatvori vezu: prije slaganja se tada ništa ne
// složi, a nakon njega uparivanje nije završeno. Isto vrijedi kad vezu
// nikad ne zatvori.
func TestDrugaStranaPotvrdiPaOde(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, p := range []struct {
		opis               string
		prije, tijekom     bool
		slaganja, najmanje int
	}{
		{"ode prije slaganja", true, false, 0, 0},
		{"ode dok se slaže", false, true, 1, 0},
		{"ne zatvori vezu", false, false, 1, int(cekanjeZatvaranja / time.Second)},
	} {
		ceka, adresa := cekajUparivanje(t, ctx, newKey(t), Identity{Protocol: "proba", DeviceID: "A"})
		druga, err := Dial(ctx, newKey(t), Identity{Protocol: "proba", DeviceID: "B"}, adresa)
		if err != nil {
			t.Fatal(err)
		}
		prva := <-ceka
		if prva.err != nil {
			t.Fatal(prva.err)
		}
		if err := druga.posaljiPotvrdu(true, nil); err != nil {
			t.Fatal(err)
		}
		if p.prije {
			druga.conn.Close()
		}
		slaganja, pocetak := 0, time.Now()
		ok, _, err := prva.res.FinishNakonDruge(func(json.RawMessage) (any, error) {
			slaganja++
			if p.tijekom {
				druga.conn.Close()
			}
			return "paket", nil
		})
		if ok || err == nil || slaganja != p.slaganja || time.Since(pocetak) < time.Duration(p.najmanje)*time.Second {
			t.Errorf("%s: %v, %v, slaganja %d", p.opis, ok, err, slaganja)
		}
		druga.conn.Close()
	}
}

// Dok druga strana ne potvrdi, ništa se ne slaže; kad slaganje ne uspije,
// druga strana dobije odbijanje.
func TestBezPotvrdeSeNeSlaze(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	neuspjelo := errors.New("paket se ne da složiti")
	for _, p := range []struct {
		opis     string
		druga    func(*PairResult) error
		slaganja int
		greska   error
		odgovor  bool
	}{
		{"ode bez potvrde", func(r *PairResult) error { return r.conn.Close() }, 0, io.EOF, false},
		{"odbije", func(r *PairResult) error { return r.posaljiPotvrdu(false, nil) }, 0, nil, true},
		{"slaganje ne uspije", func(r *PairResult) error { return r.posaljiPotvrdu(true, nil) }, 1, neuspjelo, true},
	} {
		ceka, adresa := cekajUparivanje(t, ctx, newKey(t), Identity{Protocol: "proba", DeviceID: "A"})
		druga, err := Dial(ctx, newKey(t), Identity{Protocol: "proba", DeviceID: "B"}, adresa)
		if err != nil {
			t.Fatal(err)
		}
		prva := <-ceka
		if prva.err != nil {
			t.Fatal(prva.err)
		}
		if err := p.druga(druga); err != nil {
			t.Fatal(err)
		}
		slaganja := 0
		ok, _, err := prva.res.FinishNakonDruge(func(json.RawMessage) (any, error) { slaganja++; return nil, neuspjelo })
		if ok || slaganja != p.slaganja || !errors.Is(err, p.greska) {
			t.Errorf("%s: %v, %v, slaganja %d", p.opis, ok, err, slaganja)
		}
		if p.odgovor {
			if odgovor, err := druga.procitajPotvrdu(); err != nil || odgovor.Approved {
				t.Errorf("%s: odgovor %+v, %v", p.opis, odgovor, err)
			}
		}
		_ = druga.conn.Close() // neka je već zatvorena
	}
}

// Slaganje smije trajati dulje od roka za odluku: rok se nakon njega obnovi,
// pa druga strana dobije odgovor
func TestSlaganjeDuljeOdRoka(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ceka, adresa := cekajUparivanje(t, ctx, newKey(t), Identity{Protocol: "proba", DeviceID: "A"})
	druga, err := Dial(ctx, newKey(t), Identity{Protocol: "proba", DeviceID: "B"}, adresa)
	if err != nil {
		t.Fatal(err)
	}
	prva := <-ceka
	if prva.err != nil {
		t.Fatal(prva.err)
	}
	type ishod struct {
		ok    bool
		paket json.RawMessage
		err   error
	}
	kraj := make(chan ishod, 1)
	go func() {
		ok, paket, err := druga.Finish(true, nil)
		kraj <- ishod{ok, paket, err}
	}()
	ok, _, err := prva.res.FinishNakonDruge(func(json.RawMessage) (any, error) {
		return "paket", prva.res.conn.SetDeadline(time.Now())
	})
	if !ok || err != nil {
		t.Errorf("strana koja predaje: %v, %v", ok, err)
	}
	if d := <-kraj; !d.ok || d.err != nil || string(d.paket) != `"paket"` {
		t.Errorf("druga strana: %v, %s, %v", d.ok, d.paket, d.err)
	}
}

// Paket koji se ne da zapisati ne šalje se, a uparivanje nije završeno.
func TestPaketKojiSeNeDaZapisati(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ceka, adresa := cekajUparivanje(t, ctx, newKey(t), Identity{Protocol: "proba", DeviceID: "A"})
	druga, err := Dial(ctx, newKey(t), Identity{Protocol: "proba", DeviceID: "B"}, adresa)
	if err != nil {
		t.Fatal(err)
	}
	prva := <-ceka
	if prva.err != nil {
		t.Fatal(prva.err)
	}
	if err := druga.posaljiPotvrdu(true, nil); err != nil {
		t.Fatal(err)
	}
	ok, _, err := prva.res.FinishNakonDruge(func(json.RawMessage) (any, error) { return make(chan int), nil })
	var tip *json.UnsupportedTypeError
	if ok || !errors.As(err, &tip) {
		t.Errorf("paket koji se ne da zapisati: %v, %v", ok, err)
	}
	if _, err := druga.procitajPotvrdu(); err == nil {
		t.Error("druga strana dobila je potvrdu")
	}
}
