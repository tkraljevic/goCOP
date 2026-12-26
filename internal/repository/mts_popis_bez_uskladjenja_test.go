package repository

import (
	"testing"

	"gocop/internal/models"
)

// Stanje za inventuru ne broji usklađenje koje je upisala ona sama, a broji
// tuđe. Skladište i količine su izmišljeni.
func TestStanjeZaPopisBezVlastitogUskladjenja(t *testing.T) {
	repo, p := nacrtInventure(t, noviCvor(t, "ured"))
	nuzno(t, repo.ZakljuciPopis(ctxRaz, p.ID, uskladiLopate))
	kolicina := func(p *models.Popis) float64 {
		t.Helper()
		st, err := repo.StanjeZaPopis(ctxRaz, p)
		nuzno(t, err)
		if len(st) != 1 {
			t.Fatalf("stanje: %+v", st)
		}
		return st[0].Kolicina
	}
	if k := kolicina(p); k != 42 {
		t.Errorf("stanje za istu inventuru %v, očekivano 42", k)
	}
	druga := *p
	druga.ID = "druga-inventura"
	if k := kolicina(&druga); k != 44 {
		t.Errorf("stanje za drugu inventuru %v, očekivano 44", k)
	}
}

// Briše se usklađenje kojeg više nema, stavka bez razlike i usklađenje za
// napunjeno uz stavku bez oblika, svako jednom, a novo usklađenje ostaje
func TestBezUskladjenja(t *testing.T) {
	p := &models.Popis{ID: "p", SkladisteID: "s", Sektor: "B", Stavke: []models.PopisnaStavka{
		{VrstaID: "lopata"}, {VrstaID: "vreca"}, {VrstaID: "pumpa"}, {VrstaID: "boca", Oblik: models.OblikPrazno},
	}}
	id := func(vrsta, oblik string) string { return models.IDUskladjenja(p.ID, vrsta, oblik) }
	upisana := []models.Promet{{ID: "staro"}, {ID: id("vreca", "")}, {ID: id("lopata", "")}}
	var got []string
	for _, x := range bezUskladjenja(p, upisana, map[string]bool{id("lopata", ""): true}) {
		got = append(got, x.ID)
	}
	want := []string{
		"staro",
		id("vreca", ""),
		id("lopata", models.OblikPunjeno),
		id("vreca", models.OblikPunjeno),
		id("pumpa", ""),
		id("pumpa", models.OblikPunjeno),
		id("boca", models.OblikPrazno),
	}
	if len(got) != len(want) {
		t.Fatalf("za brisanje %d (%q), želim %d (%q)", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %s, želim %s", i, got[i], want[i])
		}
	}
}
