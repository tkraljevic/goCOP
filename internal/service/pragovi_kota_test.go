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

// Pragovi rastu prema izvanrednom stanju, a stadij bez praga se preskače.
func TestRedoslijedPragova(t *testing.T) {
	s := &StationService{}
	for _, c := range []struct {
		opis    string
		pragovi [4]*int
		kotaNM  bool
		ocekuje string
		bezNule bool
	}{
		{opis: "bez pragova"},
		{opis: "jedan prag", pragovi: [4]*int{nil, cmP(300)}},
		{opis: "rastu", pragovi: [4]*int{cmP(-20), cmP(300), cmP(400), cmP(500)}},
		{opis: "isti", pragovi: [4]*int{cmP(300), cmP(300)}, ocekuje: "prag za redovna obrana (300 cm) mora biti viši od praga za pripremno stanje (300 cm)"},
		{opis: "preko praznog stadija", pragovi: [4]*int{nil, cmP(400), nil, cmP(350)}, ocekuje: "prag za izvanredno stanje (350 cm) mora biti viši od praga za redovna obrana (400 cm)"},
		{opis: "kote bez nule", pragovi: [4]*int{cmP(21600), cmP(21700)}, bezNule: true},
		{opis: "kote bez nule padaju", pragovi: [4]*int{cmP(21700), cmP(21600)}, bezNule: true, ocekuje: "prag za redovna obrana (216,00 m n. J. m.) mora biti viši od praga za pripremno stanje (217,00 m n. J. m.)"},
		{opis: "letva HEP-a", pragovi: [4]*int{cmP(4990), cmP(5010)}, kotaNM: true},
		{opis: "kota poslije cm", pragovi: [4]*int{cmP(4990), cmP(5010)}, bezNule: true, ocekuje: "svi pragovi letve moraju biti u istoj jedinici, a prag za redovna obrana je 50,10 m n. J. m., dok je prag za pripremno stanje 4990 cm"},
	} {
		st := &models.Station{Name: "Jezerce", AkumulacijaRetencija: c.bezNule, KotaNM: c.kotaNM}
		for i, prag := range []*models.Threshold{&st.Prep, &st.Regular, &st.Emergency, &st.State} {
			prag.Cm = c.pragovi[i]
		}
		if err := s.validate(st); (err == nil) != (c.ocekuje == "") || err != nil && err.Error() != c.ocekuje {
			t.Errorf("%s: %v, a treba %q", c.opis, err, c.ocekuje)
		}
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
