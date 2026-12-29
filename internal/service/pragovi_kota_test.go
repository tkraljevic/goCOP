package service

import (
	"strings"
	"testing"

	"gocop/internal/models"
)

// Pragovi upisani kao kota uspoređuju se po koti nule koja se upravo sprema,
// a prag u centimetrima ne miješa se s kotom.
func TestRedoslijedPragovaUKoti(t *testing.T) {
	letva := func(nulaPrije, nulaSada float64, redovna int) *models.Station {
		st := &models.Station{Name: "Jezerce", AkumulacijaRetencija: true, ZeroDatumSystem: models.ZeroDatumSystemOld,
			ZeroDatum: &nulaPrije, Prep: models.Threshold{Cm: cmP(21638)}}
		st.PreracunajPragove()
		st.ZeroDatum, st.Regular = &nulaSada, models.Threshold{Cm: cmP(redovna)}
		return st
	}
	s := &StationService{}
	if err := s.validate(letva(210, 211, 560)); err != nil {
		t.Errorf("po novoj nuli pripremno je 538 cm, pa je 560 u redu: %v", err)
	}
	if err := s.validate(letva(211, 210, 560)); err == nil || !strings.Contains(err.Error(), "(560 cm) mora biti viši od praga za pripremno stanje (638 cm)") {
		t.Errorf("po novoj nuli pripremno je 638 cm: %v", err)
	}
	if err := s.validate(letva(210, 0, 560)); err == nil || !strings.Contains(err.Error(), "istoj jedinici") || !strings.Contains(err.Error(), "216,38 m n. J. m.") {
		t.Errorf("kota i cm bez nule: %v", err)
	}
}

// Akt je sastavljen s kotom dok letva nije imala nulu; poslije je očitanje
// preračunato, a i dalje se zna da ga je upisala osoba.
func TestVodostajAktaNakonUpisaneNule(t *testing.T) {
	rds := []models.Reading{{LevelCm: cmP(638), KotaCm: cmP(21638), Jedinica: models.JedinicaM, Source: models.ReadingSourceManual}}
	if uredjaj, rucno := tkoJeDaoVodostaj(rds, 21638); uredjaj || !rucno {
		t.Errorf("uređaj %v, ručno %v", uredjaj, rucno)
	}
}
