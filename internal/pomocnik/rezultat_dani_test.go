package pomocnik

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Dan stoji i uz since, from, start, valid_from i dane YYYY-MM-DD; uz ključ
// koji već kaže dan, uz today i uz tekst koji nije vrijeme ne stoji ništa
func TestDanUzOstalaVremena(t *testing.T) {
	sad := time.Date(2026, 12, 4, 14, 50, 0, 0, models.Zagreb)
	ulaz := `{"meter_fault":{"since":"2026-12-03T08:00:00+01:00","last":"2026-12-04T06:00:00+01:00"},` +
		`"from":"2026-12-02T00:00:00+01:00","to":"2026-12-05T00:00:00+01:00",` +
		`"recent":[{"start":"2026-12-04T01:00:00+01:00","end":"2026-11-20T01:00:00+01:00"}],` +
		`"act":{"valid_from":"2026-12-03T10:00:00+01:00"},"highest":{"date":"2026-12-05","level_cm":1,"from":"arhiva"},` +
		`"series":{"from":"2026-12-03","to":"2026-12-06"},"today":"2026-12-04","max_fdd_day":"2026-12-03",` +
		`"name":"2026-12-04 je samo tekst","issued_at":"2026-12-03T15:00:00+01:00"}`
	zelim := `{"current_time":"2026-12-04T14:50:00+01:00","current_day":"petak, 4. 12. 2026.",` +
		`"meter_fault":{"since":"2026-12-03T08:00:00+01:00","since_day":"jučer","last":"2026-12-04T06:00:00+01:00","last_day":"danas"},` +
		`"from":"2026-12-02T00:00:00+01:00","from_day":"srijeda, prije 2 dana","to":"2026-12-05T00:00:00+01:00","to_day":"sutra",` +
		`"recent":[{"start":"2026-12-04T01:00:00+01:00","start_day":"danas","end":"2026-11-20T01:00:00+01:00"}],` +
		`"act":{"valid_from":"2026-12-03T10:00:00+01:00","valid_from_day":"jučer"},` +
		`"highest":{"date":"2026-12-05","day":"sutra","level_cm":1,"from":"arhiva"},` +
		`"series":{"from":"2026-12-03","from_day":"jučer","to":"2026-12-06","to_day":"prekosutra"},"today":"2026-12-04",` +
		`"max_fdd_day":"2026-12-03","name":"2026-12-04 je samo tekst","issued_at":"2026-12-03T15:00:00+01:00","issued_day":"jučer"}`
	if got := string(uzDane([]byte(ulaz), sad)); got != zelim {
		t.Errorf("rezultat\n%s\nželim\n%s", got, zelim)
	}
}

// Od dva do šest dana unatrag i tri do šest unaprijed dan nosi dan u tjednu
// i razmak; u retcima readings ostaju samo jučer i danas (petak 4. 12.)
func TestDanUTjednu(t *testing.T) {
	sad := time.Date(2026, 12, 4, 14, 50, 0, 0, models.Zagreb)
	for _, sl := range []struct {
		dan, oznaka string
	}{
		{"2026-11-27", ""}, {"2026-11-28", "subota, prije 6 dana"}, {"2026-11-30", "ponedjeljak, prije 4 dana"},
		{"2026-12-02", "srijeda, prije 2 dana"}, {"2026-12-03", "jučer"}, {"2026-12-06", "prekosutra"},
		{"2026-12-07", "ponedjeljak, za 3 dana"}, {"2026-12-10", "četvrtak, za 6 dana"}, {"2026-12-11", ""},
	} {
		d, err := time.ParseInLocation(time.DateOnly, sl.dan, models.Zagreb)
		if err != nil {
			t.Fatal(err)
		}
		if got := oznakaUzVrijeme(d.Add(23*time.Hour), sad, true); got != sl.oznaka {
			t.Errorf("%s: %q, želim %q", sl.dan, got, sl.oznaka)
		}
	}
	ulaz := `{"readings":[{"at":"2026-12-03T07:00:00+01:00"},{"at":"2026-12-01T07:00:00+01:00","x":{"at":"2026-12-01T08:00:00+01:00"}}],` +
		`"summary":{"period_lowest":{"at":"2026-12-01T07:00:00+01:00"}},"daily_model":[{"ends_at":"2026-12-08T07:00:00+01:00"}]}`
	zelim := `{"current_time":"2026-12-04T14:50:00+01:00","current_day":"petak, 4. 12. 2026.","readings":[{"at":"2026-12-03T07:00:00+01:00","day":"jučer"},` +
		`{"at":"2026-12-01T07:00:00+01:00","x":{"at":"2026-12-01T08:00:00+01:00"}}],` +
		`"summary":{"period_lowest":{"at":"2026-12-01T07:00:00+01:00","day":"utorak, prije 3 dana"}},` +
		`"daily_model":[{"ends_at":"2026-12-08T07:00:00+01:00","ends_day":"utorak, za 4 dana"}]}`
	if got := string(uzDane([]byte(ulaz), sad)); got != zelim {
		t.Errorf("rezultat\n%s\nželim\n%s", got, zelim)
	}
}
