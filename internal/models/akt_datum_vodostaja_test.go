package models

import (
	"strings"
	"testing"
	"time"
)

// Akt vrijedi od jutra, a vodostaj je od sinoć: bez datuma bi se 19:00 čitalo
// kao vrijeme na dan akta.
func TestDatumUzVodostajDrugogDana(t *testing.T) {
	cm := 311
	akt := func(kad, vrijedi time.Time) Akt {
		return Akt{Sektor: "P", Stupanj: PhasePrep, StationName: "Primjerovo", Watercourse: "r. Primjerica", VodostajCm: &cm,
			VodostajKad: kad, Vrijedi: vrijedi, Tendencija: TendencijaPorast}
	}
	u := func(dan, sat, min int) time.Time { return time.Date(2026, 3, dan, sat, min, 0, 0, Zagreb) }
	for _, s := range []struct {
		ime                string
		a                  Akt
		recenica, trenutak string
	}{
		{"isti dan", akt(u(10, 7, 0), u(10, 8, 30)), "311 cm u 07:00 sati, s tendencijom", "u 07:00"},
		{"dan prije", akt(u(9, 19, 0), u(10, 7, 0)), "311 cm dana 9. 3. 2026. u 19:00 sati, s tendencijom", "9. 3. 2026. u 19:00"},
		{"akt vrijedi od sutra", akt(u(10, 19, 0), u(11, 7, 0)), "311 cm dana 10. 3. 2026. u 19:00 sati, s tendencijom", "10. 3. 2026. u 19:00"},
		// 00:30 kod nas je u UTC-u još prethodni dan
		{"poslije ponoći istog dana", akt(u(10, 0, 30).UTC(), u(10, 7, 0)), "311 cm u 00:30 sati, s tendencijom", "u 00:30"},
		{"bez vremena očitanja", akt(time.Time{}, u(10, 7, 0)), "311 cm, s tendencijom", ""},
	} {
		if got := s.a.Osnova(); !strings.Contains(got, "vodostaj od "+s.recenica) {
			t.Errorf("%s: %q, očekivano %q", s.ime, got, s.recenica)
		}
		if got := s.a.VodostajTrenutak(); got != s.trenutak {
			t.Errorf("%s: trenutak %q, očekivano %q", s.ime, got, s.trenutak)
		}
		if got := s.a.OsnovaBezDatuma(); strings.Contains(got, "dana ") {
			t.Errorf("%s: rečenica bez datuma ima datum: %q", s.ime, got)
		}
		if got := ZadanaSpranca("P").Uvod(s.a); !strings.Contains(got, s.recenica) {
			t.Errorf("%s: uvod novog nacrta %q", s.ime, got)
		}
	}
}

// Akt bez spremljenog uvoda nastao je prije datuma uz vodostaj. Tekst mu ostaje
// kakav je bio, jer je iz njega izračunat kod ovjere.
func TestStariAktNeDobivaDatumUzVodostaj(t *testing.T) {
	cm := 311
	a := Akt{Sektor: "P", Stupanj: PhasePrep, StationName: "Primjerovo", Watercourse: "r. Primjerica", VodostajCm: &cm,
		VodostajKad: time.Date(2026, 3, 9, 19, 0, 0, 0, Zagreb), Vrijedi: time.Date(2026, 3, 10, 7, 0, 0, 0, Zagreb)}
	if got := a.TekstUvoda(); !strings.Contains(got, "vodostaj od 311 cm u 19:00 sati, donosim") {
		t.Errorf("tekst starog akta promijenio se: %q", got)
	}
	if !strings.Contains(a.Sazetak(), "311 cm u 19:00 sati") {
		t.Errorf("sažetak starog akta promijenio se: %q", a.Sazetak())
	}
}
