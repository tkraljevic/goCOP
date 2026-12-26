package web

import (
	"reflect"
	"strings"
	"testing"

	"gocop/internal/models"
)

// listovi vraća staze svih polja strukture, do brojeva i tekstova
func listovi(v reflect.Value, staza string, posjeti func(string, reflect.Value)) {
	if v.Kind() == reflect.Struct {
		for i := range v.NumField() {
			listovi(v.Field(i), staza+"."+v.Type().Field(i).Name, posjeti)
		}
		return
	}
	posjeti(staza, v)
}

func upisiProbno(t *testing.T, staza string, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		v.SetString("probni upis")
		if strings.HasSuffix(staza, ".Tendencija") {
			v.SetString(models.TendencijaPorast)
		}
	case reflect.Int:
		v.SetInt(7)
	case reflect.Float64:
		v.SetFloat(2.5)
	case reflect.Slice:
		red := reflect.New(v.Type().Elem()).Elem()
		listovi(red, staza, func(s string, p reflect.Value) { upisiProbno(t, s, p) })
		v.Set(reflect.Append(v, red))
	default:
		t.Fatalf("%s: vrsta %s nije pokrivena", staza, v.Kind())
	}
}

// Kad se spremljeno izvješće i unos razlikuju, stranica pokazuje svako takvo
// polje: ponovno spremanje inače bi prepisalo podatak koji nitko nije vidio.
// Novo polje izvješća mora ući i u usporedbu.
func TestRazlikeIzvjescaPokrivajuSvaPolja(t *testing.T) {
	broj := 0
	listovi(reflect.ValueOf(models.IzvjesceSadrzaj{}), "", func(staza string, _ reflect.Value) {
		broj++
		spremljeno, upisano := &models.DnevnoIzvjesce{}, &models.DnevnoIzvjesce{}
		listovi(reflect.ValueOf(&spremljeno.Sadrzaj).Elem(), "", func(s string, v reflect.Value) {
			if s == staza {
				upisiProbno(t, s, v)
			}
		})
		r := razlikePolja(poljaDnevnogIzvjesca, spremljeno, upisano)
		if len(r) != 1 || r[0].Spremljeno == "" || r[0].Upisano != "" {
			t.Errorf("dnevno izvješće, polje %s: %+v", staza, r)
		}
	})
	if broj != len(poljaDnevnogIzvjesca)-1 { // stadij nije u sadržaju
		t.Errorf("polja u sadržaju %d, u usporedbi %d", broj, len(poljaDnevnogIzvjesca)-1)
	}
	r := razlikePolja(poljaDnevnogIzvjesca, &models.DnevnoIzvjesce{Stadij: models.PhasePrep}, &models.DnevnoIzvjesce{Stadij: models.PhaseNormal})
	if len(r) != 1 || r[0].Naziv != "Stadij obrane" {
		t.Errorf("stadij: %+v", r)
	}

	tip := reflect.TypeOf(models.SektorskiSadrzaj{})
	if tip.NumField() != len(poljaSektorskogIzvjesca) {
		t.Errorf("izvješće sektora ima %d polja, usporedba %d", tip.NumField(), len(poljaSektorskogIzvjesca))
	}
	prazno := &models.SektorskoIzvjesce{}
	for i := range tip.NumField() {
		spremljeno := &models.SektorskoIzvjesce{}
		polje := reflect.ValueOf(&spremljeno.Sadrzaj).Elem().Field(i)
		if tip.Field(i).Name == "Pregled" {
			spremljeno.Sadrzaj.Pregled.Podrucja = []models.PodrucjeUPregledu{{Dionice: []models.DionicaUPregledu{{Code: "P.1.1"}, {Code: "P.1.2"}}}}
		} else {
			upisiProbno(t, tip.Field(i).Name, polje)
		}
		if r := razlikePolja(poljaSektorskogIzvjesca, spremljeno, prazno); len(r) != 1 || r[0].Spremljeno == "" {
			t.Errorf("izvješće sektora, polje %s: %+v", tip.Field(i).Name, r)
		}
	}
}

func TestVodostajiRijecima(t *testing.T) {
	got := vodostajiRijecima([]models.VodostajUIzvjescu{
		{Postaja: "Primjerovo", Sat: "07:00", Vrijednost: "+120", Jedinica: "cm"},
		{Postaja: "Gornji Most", Sat: "07:00", Jedinica: "cm", Napomena: "nije potvrđeno"},
		{Postaja: "Donji Prag", Jedinica: "cm"},
	})
	want := "Primjerovo 07:00 +120 cm\nGornji Most 07:00 (nije potvrđeno)\nDonji Prag —"
	if got != want {
		t.Errorf("vodostaji: %q", got)
	}
}
