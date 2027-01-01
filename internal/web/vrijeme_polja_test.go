package web

import (
	"net/url"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

func TestVrijemeIzPoljaBezSekundi(t *testing.T) {
	want := time.Date(2026, 11, 24, 12, 0, 0, 0, models.Zagreb)
	for _, v := range []string{"2026-11-24T12:00", " 2026-11-24T12:00:23 ", "2026-11-24T12:00:23.456"} {
		got, err := vrijemeIzPolja(v)
		if err != nil || !got.Equal(want) {
			t.Errorf("vrijemeIzPolja(%q) = %v, %v; želim %v", v, got, err, want)
		}
	}
	for _, v := range []string{"", "24.11.2026. 12:00", "2026-11-24T12"} {
		if _, err := vrijemeIzPolja(v); err == nil {
			t.Errorf("vrijemeIzPolja(%q) bez greške", v)
		}
	}
	if got := minutaPolja("2026-11-24T12:00:59"); got != "2026-11-24T12:00" {
		t.Errorf("minutaPolja = %q", got)
	}
}

// Safari šalje skrivene sekunde; ručni vodostaj akta ih mora prihvatiti
func TestRucnoOcitanjeSaSekundama(t *testing.T) {
	var z service.ZahtjevAkta
	if err := rucnoOcitanje(&z, nil, url.Values{"vodostaj_rucno": {"36"}, "vodostaj_kad": {"2026-11-24T12:00:23"}}); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 24, 12, 0, 0, 0, models.Zagreb)
	if z.RucniCm == nil || *z.RucniCm != 36 || !z.RucnoKad.Equal(want) {
		t.Fatalf("ručno očitanje = %v u %v", z.RucniCm, z.RucnoKad)
	}
}

// U jesenskom satu koji dolazi dvaput polje nema pomak vremenske zone: dok
// zimski sat još nije došao, upisana minuta pripada ljetnom vremenu, a kad
// zimski sat prođe, zimskom.
func TestVrijemeIzPoljaPonovljeniSat(t *testing.T) {
	utc := func(dan, sat, min int) time.Time {
		return time.Date(2028, time.October, dan, sat, min, 0, 0, time.UTC)
	}
	for _, x := range []struct {
		ime   string
		polje string
		sad   time.Time
		want  time.Time
	}{
		{"u ljetnom satu, 15 min ranije", "2028-10-29T02:15", utc(29, 0, 30), utc(29, 0, 15)},
		{"u ljetnom satu, ista minuta", "2028-10-29T02:30", utc(29, 0, 30), utc(29, 0, 30)},
		{"u ljetnom satu, 15 min unaprijed", "2028-10-29T02:45", utc(29, 0, 30), utc(29, 0, 45)},
		{"u zimskom satu, 10 min ranije", "2028-10-29T02:05", utc(29, 1, 15), utc(29, 1, 5)},
		{"u zimskom satu, 30 min ranije iz ljetnog", "2028-10-29T02:45", utc(29, 1, 15), utc(29, 0, 45)},
		{"nakon pomaka sata", "2028-10-29T02:15", utc(29, 5, 0), utc(29, 1, 15)},
		{"običan sat", "2028-10-29T03:15", utc(29, 2, 0), utc(29, 2, 15)},
	} {
		got, err := vrijemeIzPoljaUz(x.polje, x.sad)
		if err != nil || !got.Equal(x.want) {
			t.Errorf("%s: dobiveno %v (%v), želim %v", x.ime, got.UTC(), err, x.want)
		}
	}
}
