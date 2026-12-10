package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Slanje ovjerenog akta „na znanje” kad preglednik odustane usred slanja,
// kad isti akt netko već šalje i kad se zapisi dosadašnjih slanja ne daju
// pročitati. Osobe i adrese su izmišljene.

func porukaAkta() service.PorukaAkta {
	return service.PorukaAkta{Predmet: "Akt 7/2026", Tekst: "U privitku je akt.", ImeDatoteke: "akt-7-2026.pdf", PDF: []byte("%PDF-1.7 akt\n")}
}

// Preglednik odustane čim prvo pismo stigne na poslužitelj: ostala pisma
// ipak odlaze, a svako poslano pismo ima zapis slanja
func TestSlanjeAktaNeOvisiOPrekiduZahtjeva(t *testing.T) {
	o := novaOkolinaSanducica(t)
	a := o.aktNaZnanje(t, models.AktOvjeren)
	ctx, prekini := context.WithCancel(context.Background())
	defer prekini()
	o.srv.NakonPrimitka = prekini
	ishod, err := o.akti.PosaljiNaZnanje(ctx, o.anaOvl, o.ana, a.ID, []string{"opcina@probna.test", "dvd@probni.test"}, nil, true, porukaAkta())
	if err != nil || ishod.Poslano != 2 || !ishod.Kopija || len(ishod.Greske) != 0 {
		t.Fatalf("slanje nakon prekida zahtjeva: %+v %v", ishod, err)
	}
	if n := len(o.srv.Poruke()); n != 3 {
		t.Errorf("poslužitelj je primio %d pisma, a ne 3", n)
	}
	_, _, slanja, err := o.akti.AdresatiAkta(context.Background(), a)
	if err != nil || len(slanja) != 2 {
		t.Fatalf("zapisi slanja nakon prekida zahtjeva: %d %v", len(slanja), err)
	}
	for _, z := range slanja {
		if !z.Uspjelo {
			t.Errorf("zapis %s: nije uspjelo", z.Adresa)
		}
	}
}

// Dok jedno slanje akta traje, drugo slanje istog akta se odbija; kad prvo
// završi, akt se opet može poslati
func TestDrugoSlanjeIstogAktaDokPrvoTraje(t *testing.T) {
	o := novaOkolinaSanducica(t)
	a := o.aktNaZnanje(t, models.AktOvjeren)
	ctx := context.Background()
	stiglo, pusti := make(chan struct{}), make(chan struct{})
	var jednom sync.Once
	o.srv.NakonPrimitka = func() { jednom.Do(func() { close(stiglo); <-pusti }) }
	prvo := make(chan error, 1)
	go func() {
		_, err := o.akti.PosaljiNaZnanje(ctx, o.anaOvl, o.ana, a.ID, []string{"opcina@probna.test"}, nil, false, porukaAkta())
		prvo <- err
	}()
	<-stiglo
	if _, err := o.akti.PosaljiNaZnanje(ctx, o.anaOvl, o.ana, a.ID, []string{"dvd@probni.test"}, nil, false, porukaAkta()); !errors.Is(err, service.ErrSlanjeUTijeku) {
		t.Errorf("drugo slanje dok prvo traje: %v", err)
	}
	close(pusti)
	if err := <-prvo; err != nil {
		t.Fatal(err)
	}
	if ishod, err := o.akti.PosaljiNaZnanje(ctx, o.anaOvl, o.ana, a.ID, []string{"dvd@probni.test"}, nil, false, porukaAkta()); err != nil || ishod.Poslano != 1 {
		t.Errorf("slanje nakon prvoga: %+v %v", ishod, err)
	}
}

// Zapisi slanja se ne daju pročitati: adresa na koju je akt stigao ne smije
// se pokazati kao neposlana, a slanje se ne nudi ni ne izvodi
func TestSlanjeKadSeZapisiSlanjaNeCitaju(t *testing.T) {
	o := novaOkolinaSanducica(t)
	a := o.aktNaZnanje(t, models.AktOvjeren)
	ctx := context.Background()
	if _, err := o.akti.PosaljiNaZnanje(ctx, o.anaOvl, o.ana, a.ID, []string{"opcina@probna.test"}, nil, false, porukaAkta()); err != nil {
		t.Fatal(err)
	}
	if _, err := o.db.Exec(`ALTER TABLE akti_slanja RENAME COLUMN greska TO greska_pokvareno`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := o.akti.AdresatiAkta(ctx, a); !errors.Is(err, service.ErrZapisiSlanjaNeCitaju) {
		t.Errorf("adresati uz nečitljive zapise: %v", err)
	}
	prije := len(o.srv.Poruke())
	if _, err := o.akti.PosaljiNaZnanje(ctx, o.anaOvl, o.ana, a.ID, []string{"opcina@probna.test"}, nil, false, porukaAkta()); !errors.Is(err, service.ErrZapisiSlanjaNeCitaju) {
		t.Errorf("slanje uz nečitljive zapise: %v", err)
	}
	if n := len(o.srv.Poruke()); n != prije {
		t.Errorf("uz nečitljive zapise poslano je %d pisama", n-prije)
	}
}
