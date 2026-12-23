package prognoza

import (
	"context"
	"testing"

	"gocop/internal/models"
)

// Sito javlja koji je sat vodilo ručno očitanje: sat u kojem je samo ručno
// jest ručni, sat s automatskim nije, a sat bez očitanja nije ni jedno.
// Brojke su izmišljene.
func TestSitoJavljaRucniSat(t *testing.T) {
	cm := 410
	rucno := models.Reading{MeasuredAt: satDB(30).UTC(), LevelCm: &cm, Source: models.ReadingSourceManual}
	p, err := NovoSito(praznaOcitanjaRacuna(t), nil, &kvaroviZadani{}).ProsijOcitanja(context.Background(), "donji-brod",
		append(ocitanjaDonjegBroda(), rucno))
	if err != nil {
		t.Fatal(err)
	}
	if !p.Rucni(satDB(30)) {
		t.Error("sat s ručnim očitanjem nije javljen kao ručni")
	}
	if p.Rucni(satDB(5)) || !p.Gledano(satDB(5)) {
		t.Errorf("sat s automatskim: ručni %v, gledano %v", p.Rucni(satDB(5)), p.Gledano(satDB(5)))
	}
	if p.Rucni(satDB(40)) {
		t.Error("sat bez očitanja javljen kao ručni")
	}
}
