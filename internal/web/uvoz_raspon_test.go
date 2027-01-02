package web

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Letva akumulacije vodi kotu u cm n. m., pa joj je raspon drugi, a poruka
// govori o koti.
func TestRasponUnosaZaKotu(t *testing.T) {
	sada := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	redci := []ZalijepljenoOcitanje{{Kad: sada.Add(-time.Hour), Vrijedi: 19089}, {Kad: sada.Add(-time.Hour), Vrijedi: 100}}
	oznaciIzvanRasponaUnosa(redci, true, sada)
	if redci[0].Greska != "" || redci[1].Greska != "kota je izvan razumnog raspona, od 5000 do 40000 cm" {
		t.Errorf("kota: %+v", redci)
	}
}

// Vrijeme u budućnosti ne upisuje se, a redak koji se nije dao pročitati
// zadrži svoju poruku.
func TestRasponUnosaVrijeme(t *testing.T) {
	sada := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	redci := []ZalijepljenoOcitanje{{Kad: sada.AddDate(0, 0, 2), Vrijedi: 120}, {Greska: "nema vodostaja"}}
	oznaciIzvanRasponaUnosa(redci, false, sada)
	if redci[0].Greska != "vrijeme očitanja ne može biti u budućnosti" || !redci[0].IzvanRaspona {
		t.Errorf("sutrašnje vrijeme: %+v", redci[0])
	}
	if redci[1].Greska != "nema vodostaja" || redci[1].IzvanRaspona {
		t.Errorf("nepročitan redak: %+v", redci[1])
	}
}

// Skupni unos na akumulaciji s kotom nule 210,00: svaki se redak preračuna u
// cm na letvi ili dobije razlog zbog kojeg se ne upisuje.
func TestJedinicaSkupnogUnosaPoRetku(t *testing.T) {
	nula := 210.0
	st := models.Station{Name: "Jezerce", AkumulacijaRetencija: true, ZeroDatum: &nula, ZeroDatumSystem: models.ZeroDatumSystemOld}
	sada := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	jutros := sada.Add(-5 * time.Hour)
	for _, c := range []struct {
		opis, jedinica string
		red            ZalijepljenoOcitanje
		cm             float64
		greska         string
	}{
		{"kota", models.JedinicaM, ZalijepljenoOcitanje{Kad: jutros, Vrijedi: 216.38, Upisano: "216,38"}, 638, ""},
		{"kota bez decimala uz druge s decimalama", models.JedinicaM, ZalijepljenoOcitanje{Kad: jutros, Vrijedi: 216, Upisano: "216"}, 600, ""},
		{"cm", models.JedinicaCm, ZalijepljenoOcitanje{Kad: jutros, Vrijedi: 638, Upisano: "638"}, 638, ""},
		{"previsok vodostaj", models.JedinicaCm, ZalijepljenoOcitanje{Kad: jutros, Vrijedi: 3500, Upisano: "3500"}, 3500, "vodostaj 3500 cm je izvan raspona"},
		{"kota kao cm", models.JedinicaCm, ZalijepljenoOcitanje{Kad: jutros, Vrijedi: 21638, Upisano: "21638"}, 21638, "izgleda kao kota vode"},
		{"sutra", models.JedinicaCm, ZalijepljenoOcitanje{Kad: sada.AddDate(0, 0, 2), Vrijedi: 638, Upisano: "638"}, 638, "vrijeme očitanja ne može biti u budućnosti"},
		{"nepročitan redak", models.JedinicaM, ZalijepljenoOcitanje{Greska: "nema vodostaja"}, 0, "nema vodostaja"},
	} {
		redci := []ZalijepljenoOcitanje{c.red, {Kad: jutros, Vrijedi: 216.4, Upisano: "216,40"}}
		procitajJedinicuUnosa(redci, st, c.jedinica, sada)
		if red := redci[0]; red.Vrijedi != c.cm || (red.Greska == "") != (c.greska == "") || !strings.Contains(red.Greska, c.greska) ||
			red.IzvanRaspona != (c.greska != "" && c.red.Greska == "") {
			t.Errorf("%s: %+v, a treba %v i poruka %q", c.opis, red, c.cm, c.greska)
		}
	}
}

// U datoteci s ispravcima ne gleda se redak bez izmjene ni redak za brisanje,
// a vrijeme u budućnosti se odbije. Kota na nizvodnoj letvi zabilježi se uz
// nizvodni vodostaj.
func TestIspravakIzDatotekePoRetku(t *testing.T) {
	sada := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	cm := func(v int) *int { return &v }
	staro := models.Reading{StructureID: uuid.NewString(), MeasuredAt: sada.Add(-5 * time.Hour), LevelCm: cm(120), Level2Cm: cm(21638), Jedinica2: models.JedinicaM}
	redak := func(promijeni func(*models.Reading)) RedakOcitanja {
		novo := staro
		promijeni(&novo)
		return RedakOcitanja{Staro: staro, Novo: novo, Izmjene: razlike(staro, novo)}
	}
	previsok := func(r *models.Reading) { r.LevelCm = cm(9999) }
	redci := []RedakOcitanja{
		redak(func(*models.Reading) {}),
		redak(previsok),
		redak(func(r *models.Reading) { r.MeasuredAt = sada.AddDate(0, 0, 2) }),
		redak(previsok),
		redak(func(r *models.Reading) { r.Level2Cm = cm(21640) }),
		redak(func(r *models.Reading) { r.Level2Cm = cm(640) }),
	}
	redci[1].Brisati = true
	oznaciIzvanRasponaIspravaka(redci, service.LetveOcitanja{{Name: "Brestik"}, {Name: "Jezerce", AkumulacijaRetencija: true}}, sada)
	for i, zeli := range []string{"", "", "vrijeme očitanja ne može biti u budućnosti", "vodostaj 9999 cm je izvan raspona", "",
		"letva nema kotu nule, pa se kota vode upisuje u stupac nizvodna_kota_m (npr. 112,50 za 112,50 m n. J. m.)"} {
		if g := redci[i].Greska; (g == "") != (zeli == "") || !strings.Contains(g, zeli) {
			t.Errorf("%d. redak: %q, a treba %q", i+1, g, zeli)
		}
	}
	if n := redci[4].Novo; n.Jedinica2 != models.JedinicaM || n.Jedinica != "" || *n.Level2Cm != 21640 {
		t.Errorf("kota na nizvodnoj letvi: jedinice %q i %q, vodostaj %d", n.Jedinica, n.Jedinica2, *n.Level2Cm)
	}
}
