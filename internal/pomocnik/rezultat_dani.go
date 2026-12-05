package pomocnik

// Dan riječima i uz ostala vremena (5. 12. 2026.): osim at i …_at, vremena
// nose i since, last, from, to, start, end, valid_from (kvar uređaja,
// obrana, valovi, akti), a dani su tekst YYYY-MM-DD (date, series.from).
// Bez oznake je model dan računao sam iz datuma.

import (
	"strings"
	"time"

	"gocop/internal/models"
)

// kljuceviVremena su vremena i dani koji ne završavaju na _at
var kljuceviVremena = map[string]bool{"since": true, "last": true, "from": true, "to": true,
	"start": true, "end": true, "valid_from": true, "valid_to": true, "watch_from": true}

// vrijemeZaDan: ime polja s danom i vrijeme uz koje ide; ok je false kad
// vrijednost nije vrijeme ni dan ili uz ključ dan ne ide
func vrijemeZaDan(kljuc, vrijednost string) (ime string, t time.Time, ok bool) {
	if kljuc == "asked_at" {
		return "", time.Time{}, false
	}
	if kljuc == "at" || strings.HasSuffix(kljuc, "_at") {
		t, err := time.Parse(time.RFC3339, vrijednost)
		return imeDana(kljuc), t, err == nil
	}
	if d, err := time.ParseInLocation(time.DateOnly, vrijednost, models.Zagreb); err == nil {
		return imeDanaZaDatum(kljuc), d, imeDanaZaDatum(kljuc) != ""
	}
	if !kljuceviVremena[kljuc] {
		return "", time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, vrijednost)
	return kljuc + "_day", t, err == nil
}

// imeDanaZaDatum: uz date je day, uz since since_day; today je uvijek
// danas, a ključ koji već kaže dan (max_fdd_day, last_day_before) ostaje
// bez oznake, da ne nastane max_fdd_day_day
func imeDanaZaDatum(kljuc string) string {
	switch {
	case kljuc == "date":
		return "day"
	case kljuc == "today" || strings.Contains(kljuc, "day"):
		return ""
	}
	return kljuc + "_day"
}
