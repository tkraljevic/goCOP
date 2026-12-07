package service_test

import (
	"context"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Ishodi slanja akta „na znanje” kad nešto ne prođe: kopija pošiljatelju,
// zapis slanja i sam poslužitelj. Osobe i adrese su izmišljene.

// Poslužitelj ne primi kopiju pošiljatelju: akt je poslan, a ishod kaže da
// kopija nije stigla
func TestSlanjeAktaKopijaNijeStigla(t *testing.T) {
	o := novaOkolinaSanducica(t)
	a := o.aktNaZnanje(t, models.AktOvjeren)
	o.srv.Odbij = []string{"ana@voda.hr"}
	ishod, err := o.akti.PosaljiNaZnanje(context.Background(), o.anaOvl, o.ana, a.ID, []string{"opcina@probna.test"}, nil, true, porukaAkta())
	if err != nil || ishod.Poslano != 1 || ishod.Kopija {
		t.Fatalf("slanje bez kopije: %+v %v", ishod, err)
	}
}

// Zapis slanja se ne da spremiti: pismo je otišlo, a greška to i kaže
func TestSlanjeAktaZapisNijeSpremljen(t *testing.T) {
	o := novaOkolinaSanducica(t)
	a := o.aktNaZnanje(t, models.AktOvjeren)
	if _, err := o.db.Exec(`CREATE TRIGGER bez_zapisa BEFORE INSERT ON akti_slanja BEGIN SELECT RAISE(ABORT, 'disk je pun'); END`); err != nil {
		t.Fatal(err)
	}
	ishod, err := o.akti.PosaljiNaZnanje(context.Background(), o.anaOvl, o.ana, a.ID, []string{"opcina@probna.test", "dvd@probni.test"}, nil, false, porukaAkta())
	if err == nil || !strings.Contains(err.Error(), "zapis slanja nije spremljen") || ishod == nil || ishod.Poslano != 2 {
		t.Fatalf("slanje bez zapisa: %+v %v", ishod, err)
	}
	if n := len(o.srv.Poruke()); n != 2 {
		t.Errorf("poslužitelj je primio %d pisma, a ne 2", n)
	}
}

// Poslužitelj pošte ne radi: slanje vraća grešku i ništa nije poslano
func TestSlanjeAktaPosluziteljNeRadi(t *testing.T) {
	o := novaOkolinaSanducica(t)
	a := o.aktNaZnanje(t, models.AktOvjeren)
	o.srv.Zatvori()
	if ishod, err := o.akti.PosaljiNaZnanje(context.Background(), o.anaOvl, o.ana, a.ID, []string{"opcina@probna.test"}, nil, false, porukaAkta()); err == nil {
		t.Fatalf("slanje na ugašen poslužitelj: %+v", ishod)
	}
}
