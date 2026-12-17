package poslovi

import (
	"bytes"
	"context"
	"fmt"
	"runtime/pprof"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gocop/internal/potrosnja"
)

func cekajKraj(t *testing.T, p *Posao) Pogled {
	t.Helper()
	for i := 0; i < 200; i++ {
		if !p.Traje() {
			return p.Stanje()
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("posao se nije dovršio")
	return Pogled{}
}

// Gradnja svoj tijek piše u io.Writer i ne zna ništa o poslovima. Posao mora
// biti to odredište, inače bi se gradnja morala mijenjati zbog stranice.
func TestPosaoHvataRetkeIspisa(t *testing.T) {
	r := NoviRegistar()
	p := r.Pokreni("proba", "covjek", "", func(p *Posao) error {
		fmt.Fprintf(p, "prvi\ndru")
		fmt.Fprintf(p, "gi\n")
		fmt.Fprintf(p, "bez prijeloga na kraju")
		return nil
	})
	s := cekajKraj(t, p)
	if s.Stanje != Gotov {
		t.Fatalf("stanje %q, greška %q", s.Stanje, s.Greska)
	}
	if strings.Join(s.Redci, "|") != "prvi|drugi|bez prijeloga na kraju" {
		t.Errorf("retci %q", s.Redci)
	}
}

// Traka mora reći "ne znam" umjesto izmisliti postotak: gradnja dugo radi
// stvari kojima se broj koraka ne zna unaprijed.
func TestNepoznatUkupanBrojNeDajePostotak(t *testing.T) {
	r := NoviRegistar()
	gotovo := make(chan struct{})
	p := r.Pokreni("proba", "covjek", "", func(p *Posao) error {
		p.Korak("spajam", 0, 0)
		<-gotovo
		return nil
	})
	for i := 0; i < 200 && p.Stanje().Sto != "spajam"; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if got := p.Stanje().Postotak; got != -1 {
		t.Errorf("bez poznatog ukupnog broja postotak je %d, a mora biti -1", got)
	}
	p.Korak("upisujem", 3, 4)
	if got := p.Stanje().Postotak; got != 75 {
		t.Errorf("3 od 4 dalo %d %%", got)
	}
	close(gotovo)
	cekajKraj(t, p)
}

// Posao koji padne ne smije srušiti program, a čovjek mora vidjeti zašto.
func TestPosaoKojiPadneJavljaZasto(t *testing.T) {
	r := NoviRegistar()
	p := r.Pokreni("proba", "covjek", "", func(p *Posao) error {
		return fmt.Errorf("stablo nije nađeno")
	})
	s := cekajKraj(t, p)
	if s.Stanje != Pao || s.Greska != "stablo nije nađeno" {
		t.Errorf("stanje %q, greška %q", s.Stanje, s.Greska)
	}
	if s.Postotak != 100 {
		t.Errorf("pali posao ostavio traku na %d %%", s.Postotak)
	}
}

// Panika u poslu ruši dretvu, a s njom i cijeli program — osim ako je uhvaćena.
func TestPanikaUPosluNeRusiProgram(t *testing.T) {
	r := NoviRegistar()
	p := r.Pokreni("proba", "covjek", "", func(p *Posao) error {
		var m map[string]int
		m["pukni"] = 1
		return nil
	})
	s := cekajKraj(t, p)
	if s.Stanje != Pao {
		t.Fatalf("stanje %q", s.Stanje)
	}
	if !strings.Contains(s.Greska, "pukao") {
		t.Errorf("greška %q", s.Greska)
	}
}

// U dnevniku posla piše što je netko radio s arhivom; tuđi se ne pokazuje.
func TestTudiPosaoSeNePokazuje(t *testing.T) {
	r := NoviRegistar()
	p := r.Pokreni("proba", "ana", "", func(p *Posao) error { return nil })
	cekajKraj(t, p)
	if _, ima := r.Nadi(p.ID, "marko"); ima {
		t.Error("tuđi posao je pronađen")
	}
	if _, ima := r.Nadi(p.ID, "ana"); !ima {
		t.Error("vlastiti posao nije pronađen")
	}
}

// Odredište zna za broj posla tek kad ga posao dobije.
func TestOdredisteDobijeBrojPosla(t *testing.T) {
	r := NoviRegistar()
	p := r.Pokreni("proba", "ana", "/administracija/uvoz-niza?posao={id}", func(p *Posao) error { return nil })
	cekajKraj(t, p)
	if p.Odrediste != "/administracija/uvoz-niza?posao="+p.ID {
		t.Errorf("odredište %q", p.Odrediste)
	}
}

// Ono što posao izradi stranica mora dobiti natrag, da isto ne računa iznova.
func TestPlodStizeStranici(t *testing.T) {
	r := NoviRegistar()
	p := r.Pokreni("proba", "ana", "", func(p *Posao) error {
		p.Zavrsi("izdano 3 letve", map[string]int{"promijenjenih": 3})
		return nil
	})
	s := cekajKraj(t, p)
	if s.Sazetak != "izdano 3 letve" {
		t.Errorf("sažetak %q", s.Sazetak)
	}
	plod, ok := p.Plod().(map[string]int)
	if !ok || plod["promijenjenih"] != 3 {
		t.Errorf("plod %v", p.Plod())
	}
}

// Pricekaj se vraća tek kad posao završi
func TestPricekajCekaPosao(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := NoviRegistar()
		pusti := make(chan struct{})
		r.Pokreni("proba", "covjek", "", func(*Posao) error { <-pusti; return nil })
		var docekao atomic.Bool
		go func() {
			r.Pricekaj()
			docekao.Store(true)
		}()
		synctest.Wait()
		if docekao.Load() {
			t.Fatal("Pricekaj se vratio dok posao još radi")
		}
		close(pusti)
		synctest.Wait()
		if !docekao.Load() {
			t.Fatal("Pricekaj se nije vratio kad je posao završio")
		}
	})
}

// Posao pokrenut iz web zahtjeva se u snimci potrošnje vidi pod svojim
// nazivom, ne kao web zahtjev, i trajanje mu se bilježi.
func TestPosaoImaSvojuOznakuPotrosnje(t *testing.T) {
	// potrošnja poslova zajednička je cijelom procesu, pa se broji razlika
	// (go test -count=3 isti posao pokrene više puta)
	prije, _ := potrosnja.Posao("Proba oznake posla")
	r := NoviRegistar()
	stani := make(chan struct{})
	var p *Posao
	potrosnja.Web(context.Background(), "POST /proba/{id}", true, func(context.Context) {
		p = r.Pokreni("Proba oznake posla", "covjek", "", func(*Posao) error {
			<-stani
			return nil
		})
	})
	oznaka := `labels: {"posao":"Proba oznake posla"}`
	var snimka bytes.Buffer
	for range 200 {
		snimka.Reset()
		if err := pprof.Lookup("goroutine").WriteTo(&snimka, 1); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(snimka.String(), oznaka) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(snimka.String(), oznaka) {
		t.Fatalf("u snimci zadataka nema %s:\n%s", oznaka, snimka.String())
	}
	close(stani)
	cekajKraj(t, p)
	r.Pricekaj()
	if s, ok := potrosnja.Posao("Proba oznake posla"); !ok || s.Pokretanja != prije.Pokretanja+1 || s.RadiSada != 0 {
		t.Fatalf("trajanje posla nije zabilježeno: %+v", s)
	}
}
