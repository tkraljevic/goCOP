package pomocnik

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Dan riječima je po kalendaru u našem vremenu, od jučer do prekosutra
func TestOznakaDana(t *testing.T) {
	sad := time.Date(2026, 12, 4, 14, 50, 0, 0, models.Zagreb)
	for _, sl := range []struct {
		t    time.Time
		dan  string
		opis string
	}{
		{time.Date(2026, 12, 3, 15, 0, 0, 0, models.Zagreb), "jučer", "jučer popodne"},
		{time.Date(2026, 12, 4, 0, 30, 0, 0, models.Zagreb), "danas", "danas iza ponoći"},
		{time.Date(2026, 12, 4, 23, 30, 0, 0, time.UTC), "sutra", "u UTC još 4. 12., kod nas 5. 12."},
		{time.Date(2026, 12, 6, 23, 59, 0, 0, models.Zagreb), "prekosutra", "kraj prekosutrašnjeg dana"},
		{time.Date(2026, 12, 7, 7, 0, 0, 0, models.Zagreb), "", "za tri dana"},
		{time.Date(2026, 12, 2, 7, 0, 0, 0, models.Zagreb), "", "prije dva dana"},
	} {
		if d := oznakaDana(sl.t, sad); d != sl.dan {
			t.Errorf("%s: %q, želim %q", sl.opis, d, sl.dan)
		}
	}
}

// Rezultat za model ima current_time i current_day na vrhu i dan uz
// vremena, a ostala polja
// redom i oblikom kao prije
func TestJSONRezultata(t *testing.T) {
	sad := time.Date(2026, 12, 4, 14, 50, 0, 0, models.Zagreb)
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{v: models.Visibility{}}, Zapis: &lazniZapis{}, Sat: func() time.Time { return sad }})
	if err != nil {
		t.Fatal(err)
	}
	type tocka struct {
		At      time.Time `json:"at"`
		LevelCm float64   `json:"level_cm"`
	}
	rez := struct {
		Station  string            `json:"station"`
		Issue    map[string]string `json:"issue"`
		Readings []tocka           `json:"readings"`
		Prazno   any               `json:"empty"`
		Da       bool              `json:"yes"`
	}{
		Station: "Ravnica <Ravna>",
		Issue:   map[string]string{"issued_at": "2026-12-03T15:00:00+01:00", "text": "nije vrijeme", "valid_at": "sutra"},
		Readings: []tocka{{At: time.Date(2026, 12, 4, 7, 0, 0, 0, models.Zagreb), LevelCm: 324.5},
			{At: time.Date(2026, 11, 30, 7, 0, 0, 0, models.Zagreb), LevelCm: 320}},
		Da: true,
	}
	b, err := s.JSONRezultata(rez)
	if err != nil {
		t.Fatal(err)
	}
	zelim := `{"current_time":"2026-12-04T14:50:00+01:00","current_day":"petak, 4. 12. 2026.","station":"Ravnica \u003cRavna\u003e",` +
		`"issue":{"issued_at":"2026-12-03T15:00:00+01:00","issued_day":"jučer","text":"nije vrijeme","valid_at":"sutra"},` +
		`"readings":[{"at":"2026-12-04T07:00:00+01:00","day":"danas","level_cm":324.5},{"at":"2026-11-30T07:00:00+01:00","level_cm":320}],` +
		`"empty":null,"yes":true}`
	if string(b) != zelim {
		t.Errorf("rezultat\n%s\nželim\n%s", b, zelim)
	}

	for _, sl := range []struct{ ulaz, izlaz string }{
		// alat koji sam nosi current_time (i current_day) ostaje kakav jest
		{`{"current_time":"2026-12-04T14:00:00+01:00","current_day":"petak, 4. 12. 2026.","total":1}`,
			`{"current_time":"2026-12-04T14:00:00+01:00","current_day":"petak, 4. 12. 2026.","total":1}`},
		{`[1,2]`, `[1,2]`},
		{`"tekst"`, `"tekst"`},
		{`{"a":`, `{"a":`},
		{`{"a":[1 x]}`, `{"a":[1 x]}`},
		{`{}`, `{"current_time":"2026-12-04T14:50:00+01:00","current_day":"petak, 4. 12. 2026."}`},
		// current_time dublje u objektu nije sada
		{`{"x":{"current_time":"a"},"total":1}`, `{"current_time":"2026-12-04T14:50:00+01:00","current_day":"petak, 4. 12. 2026.","x":{"current_time":"a"},"total":1}`},
		// porast letve: dan riječima ends_day, kao uz dnevni model
		{`{"day":1,"day_ends_at":"2026-12-05T07:00:00+01:00"}`,
			`{"current_time":"2026-12-04T14:50:00+01:00","current_day":"petak, 4. 12. 2026.","day":1,"day_ends_at":"2026-12-05T07:00:00+01:00","ends_day":"sutra"}`},
	} {
		if got := string(uzDane([]byte(sl.ulaz), sad)); got != sl.izlaz {
			t.Errorf("%s: %s, želim %s", sl.ulaz, got, sl.izlaz)
		}
	}
	if _, err := s.JSONRezultata(func() {}); err == nil {
		t.Error("funkcija nije JSON")
	}
	if g := s.GreskaRezultata("Letva nije nađena."); g != "Letva nije nađena.\ncurrent_time: 2026-12-04T14:50:00+01:00" {
		t.Errorf("greška: %q", g)
	}
}

// get_readings uzima razdoblje i kao zadnjih toliko sati ili dana
func TestGetReadingsSatiIDani(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())
	if r := pozovi[OdgovorOcitanja](t, s, k, "get_readings", `{"station":"p-ravnica","hours":5}`); !r.From.Equal(sadOcitanja.Add(-5 * time.Hour)) {
		t.Errorf("5 sati: od %v", r.From)
	}
	if r := pozovi[OdgovorOcitanja](t, s, k, "get_readings", `{"station":"p-ravnica","days":3}`); !r.From.Equal(sadOcitanja.AddDate(0, 0, -3)) {
		t.Errorf("3 dana: od %v", r.From)
	}
	// najviše po shemi prolazi i preko prelaska na ljetno vrijeme
	if r := pozovi[OdgovorOcitanja](t, s, k, "get_readings", `{"station":"p-ravnica","to":"2026-04-10T12:00","hours":744}`); r.To.Sub(r.From) != 744*time.Hour {
		t.Errorf("744 sata preko 29. 3.: od %v do %v", r.From, r.To)
	}
	for _, ulaz := range []string{`{"station":"p-ravnica","hours":-5}`, `{"station":"p-ravnica","hours":745}`,
		`{"station":"p-ravnica","days":-1}`, `{"station":"p-ravnica","days":32}`, `{"station":"p-ravnica","hours":5124096}`,
		// samo jedno od from, hours i days
		`{"station":"p-ravnica","days":3,"from":"2026-03-09"}`, `{"station":"p-ravnica","hours":6,"days":2}`} {
		greskaAlata(t, s, k, "get_readings", ulaz, nil)
	}
}
