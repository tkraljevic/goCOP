package web

import (
	"io/fs"
	"regexp"
	"testing"
	"time"

	webassets "gocop/web"
)

// Vrijeme iz baze je svjetsko, a na stranici mora biti naše, ljeti i zimi
func TestFormatDateNaseVrijeme(t *testing.T) {
	f := templateFuncs()["formatDate"].(func(time.Time) string)
	for _, c := range []struct {
		t    time.Time
		want string
	}{
		{time.Date(2026, 7, 1, 6, 30, 0, 0, time.UTC), "01.07.2026 08:30"},
		{time.Date(2026, 12, 1, 7, 30, 0, 0, time.UTC), "01.12.2026 08:30"},
		{time.Date(2026, 6, 30, 22, 30, 0, 0, time.UTC), "01.07.2026 00:30"},
		{time.Time{}, "-"},
	} {
		if got := f(c.t); got != c.want {
			t.Errorf("%v: %q, a treba %q", c.t, got, c.want)
		}
	}
}

// Vrijeme upisa u knjizi skladišta piše se po našem satu
func TestVrijemeUpisaUSkladistu(t *testing.T) {
	o := novaOkolinaSredstava(t)
	stranica := stvarneStraniceSredstava(t, o)
	for utc, nase := range map[string]string{"2026-07-01 22:30:00 +0000 UTC": "2.7.2026. 00:30", "2026-12-01 07:30:00 +0000 UTC": "1.12.2026. 08:30"} {
		if _, err := o.baza.Exec(`UPDATE mts_promet SET created_at = ?`, utc); err != nil {
			t.Fatal(err)
		}
		ocekuj(t, utc, stranica("/sredstva/skladista/"+o.sk.ID), []string{nase}, nil)
	}
}

// Trenutak koji repozitorij vraća onako kako je u bazi predložak mora sam
// prebaciti u naše vrijeme (localTime). Izvješća, inventure i dežurstva
// repozitorij već prebaci. Stranica Uparivanje još čeka popravak.
func TestTrenuciNaStranicamaIduKrozNaseVrijeme(t *testing.T) {
	sirovo := regexp.MustCompile(`\.(Journal\.ZakljucenoAt|EndedAt|StartedAt|CreatedAt|OpozvanoAt|LastLoginAt|PrimljenoAt|Oldest)\.Format `)
	predlosci, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	datoteke, err := fs.Glob(predlosci, "*.html")
	if err != nil || len(datoteke) == 0 {
		t.Fatalf("predlošci: %v", err)
	}
	for _, d := range datoteke {
		b, err := fs.ReadFile(predlosci, d)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range sirovo.FindAllString(string(b), -1) {
			t.Errorf("%s: %q bez localTime", d, m)
		}
	}
}
