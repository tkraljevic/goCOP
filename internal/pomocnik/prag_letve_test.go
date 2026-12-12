package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"gocop/internal/models"
)

func TestPragLetve(t *testing.T) {
	letva := models.Station{Prep: models.Threshold{Cm: new(300)}, Regular: models.Threshold{Cm: new(400)},
		State: models.Threshold{Raw: "po odluci"}}
	for _, s := range []struct {
		ime      string
		st       models.Station
		razina   *int
		faza     models.DefensePhase
		prag     *int
		dosegnut bool
		iznad    *int
		fali     *int
		napomena string
	}{
		{ime: "ispod", st: letva, razina: new(346), faza: models.PhaseRegular, prag: new(400), fali: new(54)},
		{ime: "na pragu je dosegnut", st: letva, razina: new(400), faza: models.PhaseRegular, prag: new(400), dosegnut: true, iznad: new(0)},
		{ime: "iznad", st: letva, razina: new(420), faza: models.PhasePrep, prag: new(300), dosegnut: true, iznad: new(120)},
		{ime: "prag samo tekstom", st: letva, razina: new(420), faza: models.PhaseState, napomena: nemaPragaStadija},
		{ime: "prag nije upisan", st: letva, razina: new(420), faza: models.PhaseEmergency, napomena: nemaPragaStadija},
		{ime: "bez očitanja", st: letva, faza: models.PhaseRegular, napomena: pragoviBezOcitanj},
		{ime: "akumulacija", st: models.Station{KotaNM: true, Regular: models.Threshold{Cm: new(300)}}, razina: new(9000),
			faza: models.PhaseRegular, napomena: pragoviKota},
	} {
		t.Run(s.ime, func(t *testing.T) {
			got := pragLetve(s.st, s.razina, s.faza)
			if got.Threshold != pragStadija(s.faza) || !isti(got.Cm, s.prag) || got.Reached != s.dosegnut ||
				!isti(got.AboveCm, s.iznad) || !isti(got.MissingCm, s.fali) || got.Note != s.napomena {
				t.Errorf("%+v", got)
			}
		})
	}
}

// Pokus 12. 12. 2026.: model je letve Dunava poredao po vodostaju, pa je
// Batina (361 cm do praga) bila ispred Iloka (293 cm). Alat sad poreda sam
// (izmišljene letve, razlike iz tog pokusa).
func TestPoredajPremaPragu(t *testing.T) {
	ispod := func(ime string, fali int) ZadnjeJa {
		return ZadnjeJa{LetvaKratko: LetvaKratko{Name: ime}, VsThreshold: &PragLetveJa{Cm: new(500), MissingCm: &fali}}
	}
	iznad := func(ime string, cm int) ZadnjeJa {
		return ZadnjeJa{LetvaKratko: LetvaKratko{Name: ime}, VsThreshold: &PragLetveJa{Cm: new(500), Reached: true, AboveCm: &cm}}
	}
	letve := []ZadnjeJa{ispod("Prva", 54), ispod("Druga", 109), ispod("Treća", 127), ispod("Četvrta", 361),
		ispod("Peta", 293), {LetvaKratko: LetvaKratko{Name: "Bez praga"}, VsThreshold: &PragLetveJa{Note: nemaPragaStadija}},
		iznad("Na pragu", 0), {LetvaKratko: LetvaKratko{Name: "Bez usporedbe"}}, iznad("Iznad", 15)}
	poredajPremaPragu(letve)
	var imena []string
	for _, l := range letve {
		imena = append(imena, l.Name)
	}
	want := []string{"Iznad", "Na pragu", "Prva", "Druga", "Treća", "Peta", "Četvrta", "Bez praga", "Bez usporedbe"}
	if !slices.Equal(imena, want) {
		t.Errorf("poredak %v", imena)
	}
}

func TestGetLatestReadingsPremaPragu(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())
	z := pozovi[OdgovorZadnjih](t, s, k, "get_latest_readings", `{"threshold":"regular"}`)
	if z.Total != 3 || !strings.Contains(z.Order, "najbliže pragu redovne obrane") {
		t.Fatalf("%+v", z)
	}
	if r := z.Stations[0]; r.Code != "p-ravnica" || r.VsThreshold == nil || !r.VsThreshold.Reached || *r.VsThreshold.Cm != 400 ||
		*r.VsThreshold.AboveCm != 20 || r.VsThreshold.Threshold != pragStadija(models.PhaseRegular) {
		t.Errorf("Ravnica prva, 20 cm iznad: %+v %+v", r, r.VsThreshold)
	}
	napomene := map[string]string{}
	for _, l := range z.Stations[1:] {
		napomene[l.Code] = l.VsThreshold.Note
	}
	if napomene["p-brdo"] != nemaPragaStadija || napomene["q-daleko"] != pragoviKota {
		t.Errorf("napomene %v", napomene)
	}
	z = pozovi[OdgovorZadnjih](t, s, k, "get_latest_readings", `{"threshold":"prep"}`)
	if r := z.Stations[0].VsThreshold; *r.Cm != 300 || *r.AboveCm != 120 {
		t.Errorf("pripremno %+v", r)
	}
	z = pozovi[OdgovorZadnjih](t, s, k, "get_latest_readings", `{}`)
	if z.Order != "" || z.Stations[0].VsThreshold != nil {
		t.Errorf("bez threshold nema usporedbe ni poretka: %+v", z)
	}
	if _, err := s.Pozovi(context.Background(), k, "get_latest_readings", json.RawMessage(`{"threshold":"redovna"}`), "test"); !errors.Is(err, ErrNepoznatPrag) {
		t.Errorf("nepoznat prag: %v", err)
	}
}

// Uputa traži brojke i usporedbe iz alata ili od calculate, a sjemenke
// vode na get_latest_readings s threshold za poredak letava prema pragu
func TestPoredakPremaPraguUUputi(t *testing.T) {
	uputa := strings.Join(strings.Fields(uputaLetviceTekst), " ")
	if !strings.Contains(uputa, "prepisuješ iz alata ili računaš alatom `calculate`, nikad napamet") {
		t.Error("uputa ne kaže da se brojke ne računaju napamet")
	}
	for _, ime := range []string{"sjemenke/letve-i-ocitanja.md", "sjemenke/racunanje.md"} {
		b, err := ugradjene.ReadFile(ime)
		if err != nil {
			t.Fatal(err)
		}
		if tekst := strings.Join(strings.Fields(string(b)), " "); !strings.Contains(tekst, "`get_latest_readings` s `threshold`") {
			t.Errorf("%s ne vodi na get_latest_readings s threshold", ime)
		}
	}
}
