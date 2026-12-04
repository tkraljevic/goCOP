package service

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Poništenje akta ide u iste dnevnike kao ovjera: inače dnevnici i dalje
// pišu da je stupanj proglašen
func TestPonistenjeAktaIdeUDnevnike(t *testing.T) {
	dnevnik := &models.Journal{ID: "dnevnik-cop", CentarSektor: "P"}
	svc, a, pero, uprava, objave := probnaOvjera(t, func(context.Context, string) *models.Journal { return dnevnik })
	ctx := context.Background()
	if _, _, err := svc.zakljuciOvjeru(ctx, uprava, pero, a, time.Now()); err != nil {
		t.Fatal(err)
	}
	ponisten, upozorenja, err := svc.Storniraj(ctx, uprava, pero, a.ID, "akt je izdan za krivu letvu")
	if err != nil || !ponisten.Storniran() || len(upozorenja) != 0 {
		t.Fatalf("poništenje: %v %v", upozorenja, err)
	}
	if len(*objave) != 2 || (*objave)[1].err != nil {
		t.Errorf("poništenje nije upisano u dnevnike: %+v", *objave)
	}
}

// Upis poništenja nosi vrijeme poništenja, osobu koja je akt poništila i
// razlog; upis ovjere ostaje kakav je bio
func TestUpisAkta(t *testing.T) {
	vrijedi := time.Date(2026, 9, 15, 12, 0, 0, 0, models.Zagreb)
	ponisteno := time.Date(2026, 9, 16, 8, 30, 0, 0, time.UTC)
	a := &models.Akt{Sektor: "P", AreaID: 1, Broj: 3, Godina: 2026, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: vrijedi, Dionice: []models.AktDionica{{Code: "P.1.1"}}, Status: models.AktOvjeren, OvjerioID: "ovjeritelj", Ovjerio: "Ivo Ivić"}
	upis, tekst, izvor := upisAkta(a)
	if upis != a || tekst != TekstObjave(a) || izvor != "goCOP, akt "+a.Oznaka() {
		t.Errorf("ovjera: %q %q", tekst, izvor)
	}
	a.Storno = &models.StornoAkta{PonistioID: "ponistio", Ponistio: "Pero Perić", PonistenoAt: ponisteno, Razlog: "krivo upisana letva."}
	upis, tekst, izvor = upisAkta(a)
	if upis == a || !upis.Vrijedi.Equal(ponisteno) || upis.OvjerioID != "ponistio" || upis.Ovjerio != "Pero Perić" || a.Ovjerio != "Ivo Ivić" {
		t.Errorf("upis poništenja: %+v", upis)
	}
	if izvor != "goCOP, poništenje akta "+a.Oznaka() {
		t.Errorf("izvor: %q", izvor)
	}
	want := "Poništen je akt " + a.Naslov() + " (" + a.Oznaka() + "), branjeno područje 1, dionice P.1.1. Razlog: krivo upisana letva. Akt ne vrijedi i ne ulazi u stanje obrane. Poništio Pero Perić."
	if tekst != want {
		t.Errorf("tekst poništenja:\n%q\n%q", tekst, want)
	}
}
