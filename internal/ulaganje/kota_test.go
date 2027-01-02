package ulaganje

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"

	"github.com/google/uuid"
)

// Kota vode ne ide u arhivu dok letva nema kotu nule, ni ručna ni uvezena iz
// tablice, a temperatura uz nju ide. Kad se nula upiše, uloži se vodostaj u
// cm, i očitanja koje je već ušlo temperaturom. Brojevi su izmišljeni.
func TestKotaIdeUArhivuTekSKotomNule(t *testing.T) {
	r := novoRacunalo(t, "racunalo-a")
	ctx := context.Background()
	letve := repository.NewStationRepository(r.baza, r.knjiga)
	izmijeni := func(uredi func(*models.Station)) {
		t.Helper()
		st, err := letve.GetStationByID(ctx, uuid.MustParse(idBatine))
		if err != nil {
			t.Fatal(err)
		}
		uredi(st)
		if err := letve.UpdateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	izmijeni(func(s *models.Station) { s.AkumulacijaRetencija = true })
	temp := 6.5
	upisi := func(sat, kota int, izvor string, temp *float64) {
		t.Helper()
		if err := r.repo.Create(ctx, &models.Reading{StationID: idBatine, MeasuredAt: pocetak.Add(time.Duration(sat) * time.Hour), LevelCm: &kota,
			TempC: temp, Jedinica: models.JedinicaM, Source: izvor, Note: "javio čuvar"}); err != nil {
			t.Fatal(err)
		}
	}
	upisi(6, 21638, models.ReadingSourceManual, nil)
	upisi(7, 21640, models.ReadingSourceImport, &temp)
	upisi(8, 21641, models.ReadingSourceManual, &temp)

	o, _, err := ocitanjaZaUlaganje(ctx, r.baza, idBatine, pocetak, pocetak.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	iz, nisu := razvrstaj(o, models.Umjerenje{})
	if len(iz.rucno)+len(iz.mjereno) != 0 || nisu.kotaBezNule != 3 || iz.broj("temperatura") != 2 {
		t.Errorf("bez nule: vodostaja %d, kota koje čekaju %d, temperatura %d", len(iz.rucno)+len(iz.mjereno), nisu.kotaBezNule, iz.broj("temperatura"))
	}
	for _, x := range o {
		if !izvanArhive(x) {
			t.Errorf("pospremanje bi obrisalo kotu %s koja nije u arhivi", x.VodostajTekst())
		}
	}
	if iz := r.ulozi(t); iz.Oznaceno != 2 {
		t.Fatalf("bez nule označeno %d očitanja, a treba 2 s temperaturom", iz.Oznaceno)
	}
	if ceka, err := Pospremivo(ctx, r.baza); err != nil || len(ceka) != 0 {
		t.Errorf("za pospremanje se nude očitanja s kotom: %+v, %v", ceka, err)
	}

	nula := 210.0
	izmijeni(func(s *models.Station) { s.ZeroDatum = &nula })
	if iz := r.ulozi(t); iz.Oznaceno != 3 {
		t.Fatalf("s nulom označeno %d očitanja, a treba 3", iz.Oznaceno)
	}
	u := r.rucnaUArhivi(t)
	if len(u) != 2 || u[pocetak.Add(6*time.Hour).Unix()] != 638 || u[pocetak.Add(8*time.Hour).Unix()] != 641 {
		t.Errorf("ručno u arhivi: %v", u)
	}
	if _, err := Zaboravi(ctx, r.baza, r.arh, idBatine, nil); err != nil {
		t.Errorf("pospremanje poslije ulaganja: %v", err)
	}
}
