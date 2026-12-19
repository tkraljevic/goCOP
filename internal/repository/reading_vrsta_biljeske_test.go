package repository

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Vrsta bilješke dodana ili maknuta izmjenom očitanja ostaje na ovom
// računalu i stiže na drugo, pa je vide ispravak mjernog uređaja, ulaganje
// ručnih i pospremanje baze.
func TestIzmjenaOcitanjaMijenjaVrstuBiljeske(t *testing.T) {
	for ime, sl := range map[string]struct{ prije, poslije string }{
		"dodana vrsta":  {"", models.BiljeskaProcjena},
		"maknuta vrsta": {models.BiljeskaProcjena, ""},
		"druga vrsta":   {models.BiljeskaNepouzdano, models.BiljeskaIznad},
	} {
		t.Run(ime, func(t *testing.T) {
			a, b := noviCvor(t, "cvor-a"), noviCvor(t, "cvor-b")
			repo := NewReadingRepository(a.db, a.rec)
			cm := 118
			rd := &models.Reading{StationID: osnovaLetva.String(), MeasuredAt: time.Date(2026, 9, 6, 6, 0, 0, 0, time.UTC),
				LevelCm: &cm, Source: models.ReadingSourceManual, VrstaBiljeske: sl.prije, Note: "upisano pri unosu"}
			nuzno(t, repo.Create(ctxRaz, rd))
			posalji(t, a, b)

			izmjena := *rd
			izmjena.VrstaBiljeske, izmjena.Note = sl.poslije, "izmijenjeno"
			nuzno(t, repo.Update(ctxRaz, &izmjena))
			posalji(t, a, b)

			for _, c := range []*cvor{a, b} {
				got, err := NewReadingRepository(c.db, c.rec).Get(ctxRaz, rd.ID)
				nuzno(t, err)
				if got == nil {
					t.Fatalf("%s: očitanja nema", c.ime)
				}
				if got.VrstaBiljeske != sl.poslije || got.Note != "izmijenjeno" {
					t.Errorf("%s: vrsta %q, napomena %q; očekivano %q, %q", c.ime, got.VrstaBiljeske, got.Note, sl.poslije, "izmijenjeno")
				}
			}
		})
	}
}
