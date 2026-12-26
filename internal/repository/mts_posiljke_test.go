package repository

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Roba na putu je slanje s odredištem kojem zaprimljeno ne pokriva sve.
// Filtri sužavaju po pošiljci, izvoru, odredištu i sektoru, a sektor je i
// onaj koji šalje i onaj koji prima.
func TestListPosiljke(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	repo := NewMtsRepository(baza, ledger.New(baza, "test"))
	for _, sk := range []*models.Skladiste{{ID: "osijek", Sektor: "B", Naziv: "Osijek", Aktivno: true}, {ID: "sava", Sektor: "D", Naziv: "Sava", Aktivno: true}} {
		if err := repo.SaveSkladiste(ctx, sk); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.SavePromet(ctx, []models.Promet{
		// prijenos u drugi sektor, djelomično zaprimljen
		{VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "B", SkladisteID: "osijek", PremaSkladisteID: "sava", Kolicina: -10, VezaID: "v1"},
		{VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "D", SkladisteID: "sava", Kolicina: 6, VezaID: "v1"},
		// izdavanje na teren, nezaprimljeno
		{VrstaID: "lopata", Vrsta: models.PrometIzdano, Sektor: "B", SkladisteID: "osijek", PremaAreaID: 34, PremaSectionCode: "B.34.1", Kolicina: -4, VezaID: "v2"},
		// sve zaprimljeno
		{VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "B", SkladisteID: "osijek", PremaSkladisteID: "sava", Kolicina: -2, VezaID: "v3"},
		{VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "D", SkladisteID: "sava", Kolicina: 2, VezaID: "v3"},
		// stari potez bez odredišta
		{VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "B", SkladisteID: "osijek", Kolicina: -1, VezaID: "v4"},
	}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []struct {
		opis   string
		f      FiltarPosiljki
		veze   string
		naPutu float64
	}{
		{"sve", FiltarPosiljki{}, "v1v2", 8},
		{"pošiljka", FiltarPosiljki{VezaID: "v1"}, "v1", 4},
		{"iz skladišta", FiltarPosiljki{SkladisteID: "osijek"}, "v1v2", 8},
		{"u skladište", FiltarPosiljki{PremaSkladisteID: "sava"}, "v1", 4},
		{"na teren", FiltarPosiljki{PremaAreaID: 34}, "v2", 4},
		{"sektor koji prima", FiltarPosiljki{Sektor: "D"}, "v1", 4},
		{"sektor koji šalje", FiltarPosiljki{Sektor: "B"}, "v1v2", 8},
		{"tuđi sektor", FiltarPosiljki{Sektor: "F"}, "", 0},
	} {
		p, err := repo.ListPosiljke(ctx, k.f)
		if err != nil {
			t.Fatal(err)
		}
		var veze string
		var naPutu float64
		for _, x := range p {
			veze += x.Slanje.VezaID
			naPutu += x.NaPutu()
		}
		if veze != k.veze || naPutu != k.naPutu {
			t.Errorf("%s: %s %v, očekivano %s %v", k.opis, veze, naPutu, k.veze, k.naPutu)
		}
	}
	p, err := repo.ListPosiljke(ctx, FiltarPosiljki{VezaID: "v1"})
	if err != nil || len(p) != 1 || p[0].Slanje.PremaSkladisteNaziv != "Sava" || p[0].PremaSektor != "D" || p[0].Slanje.SkladisteNaziv != "Osijek" {
		t.Errorf("pošiljka v1: %+v %v", p, err)
	}
	if p, err := repo.ListPosiljke(ctx, FiltarPosiljki{VezaID: "v2"}); err != nil || len(p) != 1 || p[0].PremaSektor != "B" {
		t.Errorf("teren nosi sektor skladišta koje je poslalo: %+v %v", p, err)
	}
	if v, err := repo.ListViskovi(ctx, FiltarPosiljki{}); err != nil || len(v) != 0 {
		t.Errorf("višak prije drugog zaprimanja: %+v %v", v, err)
	}
	// v3 zaprimljena još jednom, na drugom računalu
	if err := repo.SavePromet(ctx, []models.Promet{{VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "D", SkladisteID: "sava", Kolicina: 2, VezaID: "v3"}}); err != nil {
		t.Fatal(err)
	}
	if v, err := repo.ListViskovi(ctx, FiltarPosiljki{PremaSkladisteID: "sava"}); err != nil || len(v) != 1 || v[0].Slanje.VezaID != "v3" || v[0].Zaprimljeno != 4 || v[0].Visak() != 2 {
		t.Errorf("višak: %+v %v", v, err)
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ListPosiljke(ctx, FiltarPosiljki{}); err == nil {
		t.Error("zatvorena baza")
	}
}

// ListPosiljke uz NaDan vraća samo pošiljke poslane najkasnije tog dana (u
// našem vremenu) koje do tada nisu u cijelosti zaprimljene ni zatvorene.
func TestListPosiljkeNaDan(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	repo := NewMtsRepository(baza, ledger.New(baza, "test"))
	for _, sk := range []*models.Skladiste{{ID: "osijek", Sektor: "B", Naziv: "Osijek", Aktivno: true}, {ID: "sava", Sektor: "D", Naziv: "Sava", Aktivno: true}} {
		if err := repo.SaveSkladiste(ctx, sk); err != nil {
			t.Fatal(err)
		}
	}
	d30 := time.Date(2025, 12, 30, 10, 0, 0, 0, models.Zagreb)
	d31 := time.Date(2025, 12, 31, 10, 0, 0, 0, models.Zagreb)
	d02 := time.Date(2026, 1, 2, 10, 0, 0, 0, models.Zagreb)
	if err := repo.SavePromet(ctx, []models.Promet{
		{Datum: d30, VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "B", SkladisteID: "osijek", PremaSkladisteID: "sava", Kolicina: -10, VezaID: "v1"},
		{Datum: d02, VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "D", SkladisteID: "sava", Kolicina: 10, VezaID: "v1"},
		{Datum: d30, VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "B", SkladisteID: "osijek", PremaSkladisteID: "sava", Kolicina: -4, VezaID: "v2"},
		{Datum: d31, VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "D", SkladisteID: "sava", Kolicina: 4, VezaID: "v2"},
		{Datum: d02, VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "B", SkladisteID: "osijek", PremaSkladisteID: "sava", Kolicina: -7, VezaID: "v3"},
	}); err != nil {
		t.Fatal(err)
	}
	// UTC 30.12. 23:30 je 31.12. 00:30 u Zagrebu
	danUTC := time.Date(2025, 12, 30, 23, 30, 0, 0, time.UTC)
	for _, sektor := range []string{"B", "D"} {
		p, err := repo.ListPosiljke(ctx, FiltarPosiljki{Sektor: sektor, NaDan: &danUTC})
		if err != nil || len(p) != 1 || p[0].Slanje.VezaID != "v1" || p[0].NaPutu() != 10 {
			t.Errorf("sektor %s na 31.12.: %+v %v", sektor, p, err)
		}
	}
}
