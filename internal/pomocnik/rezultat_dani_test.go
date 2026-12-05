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
	zelim := `{"asked_at":"2026-12-04T14:50:00+01:00",` +
		`"meter_fault":{"since":"2026-12-03T08:00:00+01:00","since_day":"jučer","last":"2026-12-04T06:00:00+01:00","last_day":"danas"},` +
		`"from":"2026-12-02T00:00:00+01:00","to":"2026-12-05T00:00:00+01:00","to_day":"sutra",` +
		`"recent":[{"start":"2026-12-04T01:00:00+01:00","start_day":"danas","end":"2026-11-20T01:00:00+01:00"}],` +
		`"act":{"valid_from":"2026-12-03T10:00:00+01:00","valid_from_day":"jučer"},` +
		`"highest":{"date":"2026-12-05","day":"sutra","level_cm":1,"from":"arhiva"},` +
		`"series":{"from":"2026-12-03","from_day":"jučer","to":"2026-12-06","to_day":"prekosutra"},"today":"2026-12-04",` +
		`"max_fdd_day":"2026-12-03","name":"2026-12-04 je samo tekst","issued_at":"2026-12-03T15:00:00+01:00","issued_day":"jučer"}`
	if got := string(uzDane([]byte(ulaz), sad)); got != zelim {
		t.Errorf("rezultat\n%s\nželim\n%s", got, zelim)
	}
}
