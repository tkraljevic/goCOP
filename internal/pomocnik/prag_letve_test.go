package pomocnik

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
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
		{ime: "kota vode i prag u koti", st: models.Station{AkumulacijaRetencija: true, Regular: models.Threshold{Cm: new(21700)}}, razina: new(21638),
			faza: models.PhaseRegular, prag: new(21700), fali: new(62)},
		{ime: "vodostaj u cm, a prag u koti", st: models.Station{AkumulacijaRetencija: true, Regular: models.Threshold{Cm: new(21700)}}, razina: new(638),
			faza: models.PhaseRegular, napomena: nemaPragaStadija},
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
	if z.Total != 1 || !strings.Contains(z.Order, "najbliže pragu redovne obrane") {
		t.Fatalf("%+v", z)
	}
	if r := z.Stations[0]; r.Code != "p-ravnica" || r.VsThreshold == nil || !r.VsThreshold.Reached || *r.VsThreshold.Cm != 400 ||
		*r.VsThreshold.AboveCm != 20 || r.VsThreshold.Threshold != pragStadija(models.PhaseRegular) {
		t.Errorf("Ravnica prva, 20 cm iznad: %+v %+v", r, r.VsThreshold)
	}
	// Brdo nema pragova, a Daleko je akumulacija: samo se broje
	if z.WithoutThreshold != 2 || len(z.OutsideOrder) != 0 || !strings.Contains(z.Note, "Bez praga tog stadija") {
		t.Errorf("bez praga: %+v", z)
	}
	// Ravnica s kvarom uređaja ostaje u poretku dok joj je zadnje očitanje
	// ručno; kad je zadnje s uređaja, ide izvan poretka, s razlogom
	uKvaru := lazniKvarovi{kvar: map[string]*plato.Kvar{"p-ravnica": {Vrsta: plato.Zaglavljen, Traje: true}}}
	z = pozovi[OdgovorZadnjih](t, o.servis(t, uKvaru), k, "get_latest_readings", `{"threshold":"regular"}`)
	if z.Total != 1 || z.Stations[0].Code != "p-ravnica" || len(z.OutsideOrder) != 0 {
		t.Errorf("ručno uz kvar uređaja: %+v", z)
	}
	o = novaOkolinaOcitanja(t)
	if _, err := o.baza.Exec(`DELETE FROM readings WHERE id = ?`, o.rucno.ID.String()); err != nil {
		t.Fatal(err)
	}
	sKvarom := o.servis(t, uKvaru)
	z = pozovi[OdgovorZadnjih](t, sKvarom, k, "get_latest_readings", `{"threshold":"regular"}`)
	if z.Total != 0 || len(z.OutsideOrder) != 1 || z.OutsideOrder[0].Code != "p-ravnica" ||
		z.OutsideOrder[0].Reason != "mjerni uređaj je vjerojatno u kvaru" || z.Order != "" ||
		z.Note != "Nijedna letva s tim pragom nije u poretku: sve imaju staro mjerenje, upitno vrijeme, kvar "+
			"mjernog uređaja ili čekaju ručno očitanje, pa su navedene zasebno. Bez praga tog stadija upisanog brojem, pa izvan poretka: 2 letve." {
		t.Errorf("kvar: %+v", z)
	}
	// voda ispod dosega uređaja: razlog kao natpis na stranici
	naDnu := o.servis(t, lazniKvarovi{kvar: map[string]*plato.Kvar{"p-ravnica": {Vrsta: plato.Zaglavljen, Traje: true, NaDnu: true}}})
	z = pozovi[OdgovorZadnjih](t, naDnu, k, "get_latest_readings", `{"threshold":"regular"}`)
	if len(z.OutsideOrder) != 1 || z.OutsideOrder[0].Reason != "voda je vjerojatno ispod dosega mjernog uređaja" {
		t.Errorf("voda ispod dosega: %+v", z.OutsideOrder)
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

// Bez filtra je letava puno: alat vraća samo 15 najbližih pragu, već
// poredanih, a letve s kvarom, starim ili upitnim mjerenjem zasebno. Red
// letava na stranici nije red prema pragu, pa test pada kad alat ne slaže
// sam, i kad bi odgovor prešao granicu rezultata na /mcp.
func TestPremaPraguVelikPopis(t *testing.T) {
	sad := time.Date(2026, 12, 13, 7, 0, 0, 0, time.UTC)
	const n = 600
	var postaje []models.Station
	var sazeci []models.GaugeSummary
	kvarovi := map[string]*plato.Kvar{}
	type letva struct {
		sifra string
		cm    int
	}
	var zaPoredak []letva
	izvan := map[string]string{}
	for i := range n {
		st := models.Station{ID: uuid.New(), Code: fmt.Sprintf("x-letva-%03d", i),
			Name: fmt.Sprintf("Izmišljena letva s dugim imenom broj %d", i), Watercourse: "Izmišljena rijeka",
			Regular: models.Threshold{Cm: new(400)}}
		cm := 200 + (i*37)%400 // red stranice nije red prema pragu
		kad := sad.Add(-time.Hour)
		switch {
		case i%10 == 3:
			kad = sad.Add(-48 * time.Hour)
			izvan[st.Code] = "zadnje mjerenje prije 48 h"
		case i%25 == 7:
			kvarovi[st.Code] = &plato.Kvar{Vrsta: plato.Zaglavljen, Traje: true}
			izvan[st.Code] = "mjerni uređaj je vjerojatno u kvaru"
		case i == 11:
			kad = sad.Add(5 * time.Hour)
			izvan[st.Code] = razlogUpitnoVrijeme
		default:
			zaPoredak = append(zaPoredak, letva{st.Code, cm})
		}
		postaje = append(postaje, st)
		sazeci = append(sazeci, models.GaugeSummary{StationID: st.ID.String(),
			Latest: &models.Reading{MeasuredAt: kad, LevelCm: new(cm), Source: models.ReadingSourceImport}})
	}
	// prema pragu 400 cm: viši vodostaj je bliže pragu ili više iznad njega
	slices.SortStableFunc(zaPoredak, func(a, b letva) int { return cmp.Compare(b.cm, a.cm) })
	var ocekivano []string
	for _, l := range zaPoredak[:najviseUPoretku] {
		ocekivano = append(ocekivano, l.sifra)
	}

	iz := IzvoriOcitanja{Letve: lazneLetve{postaje: postaje}, Ocitanja: laznaOcitanja{sazeci: sazeci},
		Kvarovi: lazniKvarovi{kvar: kvarovi}, Sat: func() time.Time { return sad }}
	rez, err := iz.getLatestReadings(context.Background(), Korisnik{}, json.RawMessage(`{"threshold":"regular"}`))
	if err != nil {
		t.Fatal(err)
	}
	z := rez.(OdgovorZadnjih)
	var sifre []string
	for _, l := range z.Stations {
		sifre = append(sifre, l.Code)
	}
	if !slices.Equal(sifre, ocekivano) {
		t.Errorf("poredak %v, a treba %v", sifre, ocekivano)
	}
	if z.Total != najviseUPoretku || z.Omitted != len(zaPoredak)-najviseUPoretku || !strings.Contains(z.Note, "letava je dalje od praga. Ostale se vide kad se upit suzi na vodu ili sektor.") {
		t.Errorf("izostavljeno: total %d, omitted %d, %q", z.Total, z.Omitted, z.Note)
	}
	if len(z.OutsideOrder) != najviseIzvanPoretka || z.OutsideOmitted != len(izvan)-najviseIzvanPoretka {
		t.Errorf("izvan poretka %d, izostavljeno %d od %d", len(z.OutsideOrder), z.OutsideOmitted, len(izvan))
	}
	for _, l := range z.OutsideOrder {
		if izvan[l.Code] != l.Reason {
			t.Errorf("%s: razlog %q, a treba %q", l.Code, l.Reason, izvan[l.Code])
		}
	}
	if b, err := json.Marshal(z); err != nil || len(b) > NajviseRezultata/2 {
		t.Errorf("odgovor ima %d bajtova (granica na /mcp %d): %v", len(b), NajviseRezultata, err)
	}
}
