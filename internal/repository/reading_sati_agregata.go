package repository

import (
	"encoding/json"
	"fmt"

	"gocop/internal/models"
)

// satiDaljeUTekst su sati rada četvrtog agregata i dalje za stupac
// ag_hours_dalje: JSON popis u kojem je null agregat bez upisa. Kad nijedan
// nema upis, tekst je prazan.
func satiDaljeUTekst(sati []*int) string {
	sati = models.BezPraznihAgregata(sati)
	if sati == nil {
		return ""
	}
	b, _ := json.Marshal(sati) // popis cijelih brojeva uvijek ima JSON zapis
	return string(b)
}

// satiDaljeIzTeksta čita stupac ag_hours_dalje. Nečitljiv zapis je greška:
// inače bi idućim spremanjem očitanja upisani sati nestali.
func satiDaljeIzTeksta(s string) ([]*int, error) {
	if s == "" {
		return nil, nil
	}
	var sati []*int
	if err := json.Unmarshal([]byte(s), &sati); err != nil {
		return nil, fmt.Errorf("sati rada agregata nisu čitljivi: %w", err)
	}
	return models.BezPraznihAgregata(sati), nil
}
