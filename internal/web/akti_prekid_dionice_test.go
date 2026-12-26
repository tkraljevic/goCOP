package web

import (
	"context"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Obrazac otvoren s „Prekini” označi samo dionice na kojima akt još traje.
// Bez odabranog akta označene su sve, uz akt koji se ne nađe nijedna, a
// povratak na obrazac zadrži izbor.
func TestPrekiniOznaciDioniceKojeTraju(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "prekini.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	ctx := context.Background()
	repo := repository.NewAktiRepository(baza, ledger.New(baza, "test"))
	sat := time.Date(2026, 3, 10, 8, 0, 0, 0, models.Zagreb)
	for i, a := range []models.Akt{
		{ID: "u1", Radnja: models.AktUspostava, Dionice: []models.AktDionica{{Code: "P.1.1"}, {Code: "P.1.2"}}},
		{ID: "p1", Radnja: models.AktPrekid, Dionice: []models.AktDionica{{Code: "P.1.1"}}, PrekidaAktID: "u1"},
	} {
		a.Sektor, a.AreaID, a.StationID, a.Stupanj, a.Status = "P", 1, "primjerovo", models.PhasePrep, models.AktOvjeren
		a.Broj, a.Godina, a.Vrijedi = i+1, 2026, sat.Add(time.Duration(i)*time.Hour)
		if err := repo.SaveAkt(ctx, &a); err != nil {
			t.Fatal(err)
		}
	}
	s := service.NewAktService(repo, nil, nil, nil, nil, nil, nil, "test")

	for ime, z := range map[string]struct {
		q           url.Values
		prva, druga bool
	}{
		"Prekini uz akt": {url.Values{"prekida_akt_id": {"u1"}}, false, true},
		"bez akta":       {url.Values{}, true, true},
		"nepoznat akt":   {url.Values{"prekida_akt_id": {"nema-ga"}}, false, false},
		"zadržan unos":   {url.Values{"prekida_akt_id": {"u1"}, "vraceno": {"1"}, "dionica": {"P.1.1"}}, true, false},
		"ništa označeno": {url.Values{"prekida_akt_id": {"u1"}, "vraceno": {"1"}}, false, false},
	} {
		data := AktiPageData{Unos: unosObrasca(z.q)}
		pocetneDionice(ctx, s, "", &data)
		u := data.Unos
		if u.ImaDionicu("P.1.1") != z.prva || u.ImaDionicu("P.1.2") != z.druga {
			t.Errorf("%s: označene dionice %v %v, želim %v %v", ime, u.ImaDionicu("P.1.1"), u.ImaDionicu("P.1.2"), z.prva, z.druga)
		}
	}
}
