package web

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/plato"
	"gocop/internal/service"
)

// Popis letava s pravim prepoznavanjem kvara (plato.Novi): računalo bez
// datoteke arhive kvar ne provjerava i to kaže jednom rečenicom, uz stadij
// bez dodatka. Arhiva koja se ne da čitati i letva koja još nije naučena
// daju „nije provjereno”, na popisu i na vrhu stranice letve, koja ne čeka
// učenje. Naučena letva je bez dodatka. Letva i brojevi su izmišljeni
// (novaPostavaStadija).
func TestStadijUzKvarPoNaucenosti(t *testing.T) {
	popisUz := func(t *testing.T, arhivaDB func(t *testing.T, put string) *sql.DB) (znacka string, recenica int) {
		t.Helper()
		p := novaPostavaStadija(t, &kvaroviZadani{})
		arh := arhivaDB(t, filepath.Join(t.TempDir(), "arhiva.db"))
		t.Cleanup(func() { arh.Close() })
		proc := plato.Novi(p.baza, arh, nil, nil)
		if _, err := proc.Svojstva(context.Background(), p.luka.Code); err != nil {
			t.Fatal(err)
		}
		prov := service.NovaProvjeraKvara(proc, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
		p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })
		popis := zoviKao(t, p.mux, "/readings")
		z := znackaPopisaRe.FindAllStringSubmatch(popis, -1)
		if len(z) != 1 {
			t.Fatalf("značaka stadija %d", len(z))
		}
		if strings.Count(popis, "data-bez-provjere") > 0 && !strings.Contains(popis, "Ovo računalo ne provjerava kvar mjernog uređaja.") {
			t.Error("rečenica ispod popisa nije o računalu")
		}
		stranica := zoviKao(t, p.mux, "/readings/station/"+p.luka.ID.String())
		if vrh := znackaRe.FindStringSubmatch(vrhStraniceRe.FindString(stranica)); vrh == nil || vrh[1] != z[0][1] {
			t.Errorf("vrh stranice letve %q, a popis %q", vrh, z[0][1])
		}
		return z[0][1], strings.Count(popis, "data-bez-provjere")
	}
	otvori := func(t *testing.T, put string) *sql.DB {
		t.Helper()
		a, err := sql.Open("sqlite", db.SamoZaCitanje(put))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	pripremi := func(t *testing.T, put string, sTablicama bool) {
		t.Helper()
		a, err := sql.Open("sqlite", put)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Close()
		if sTablicama {
			err = arhiva.PripremiPraznu(a)
		} else {
			_, err = a.Exec(`CREATE TABLE privremena (x); DROP TABLE privremena`)
		}
		if err != nil {
			t.Fatal(err)
		}
	}

	t.Run("bez datoteke arhive", func(t *testing.T) {
		z, r := popisUz(t, otvori)
		if z != "Izvanredna obrana" || r != 1 {
			t.Errorf("značka %q, rečenica %d", z, r)
		}
	})
	t.Run("arhiva bez tablica", func(t *testing.T) {
		z, r := popisUz(t, func(t *testing.T, put string) *sql.DB { pripremi(t, put, false); return otvori(t, put) })
		if z != "Izvanredna obrana · nije provjereno" || r != 0 {
			t.Errorf("značka %q, rečenica %d", z, r)
		}
	})
	t.Run("naučena letva", func(t *testing.T) {
		z, r := popisUz(t, func(t *testing.T, put string) *sql.DB { pripremi(t, put, true); return otvori(t, put) })
		if z != "Izvanredna obrana" || r != 0 {
			t.Errorf("značka %q, rečenica %d", z, r)
		}
	})
}

// Stranica letve koja još nije naučena ne čeka učenje: stadij odmah dobije
// „nije provjereno”.
func TestStranicaLetveNeCekaUcenje(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	prov := service.NovaProvjeraKvara(nenaucenaMjerila{kv}, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
	p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })
	pocetak := time.Now()
	stranica := zoviKao(t, p.mux, "/readings/station/"+p.luka.ID.String())
	if d := time.Since(pocetak); d > 2*time.Second {
		t.Errorf("stranica je čekala %v", d)
	}
	if vrh := znackaRe.FindStringSubmatch(vrhStraniceRe.FindString(stranica)); vrh == nil || vrh[1] != "Izvanredna obrana · nije provjereno" {
		t.Errorf("vrh stranice letve: %q", vrh)
	}
}

// nenaucenaMjerila: letva se još uči, a kvarovi razdoblja čekaju učenje.
type nenaucenaMjerila struct{ *kvaroviZadani }

func (nenaucenaMjerila) Naucenost(context.Context, string) plato.Naucenost { return plato.Nenaucena }

func (n nenaucenaMjerila) KvaroviRazdoblja(ctx context.Context, sifra string, od, do time.Time) ([]plato.Kvar, error) {
	time.Sleep(3 * time.Second)
	return n.kvaroviZadani.KvaroviRazdoblja(ctx, sifra, od, do)
}
