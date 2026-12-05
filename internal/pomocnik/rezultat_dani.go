package pomocnik

// Dan riječima i uz ostala vremena (5. 12. 2026.): osim at i …_at, vremena
// nose i since, last, from, to, start, end, valid_from (kvar uređaja,
// obrana, valovi, akti), a dani su tekst YYYY-MM-DD (date, series.from).
// Bez oznake je model dan računao sam iz datuma. Dan od dva do šest dana
// unatrag ili tri do šest unaprijed nosi dan u tjednu i razmak
// („ponedjeljak, prije 4 dana”), jer bi sam „ponedjeljak” u istom odgovoru
// mogao biti i prošli i idući; retci niza readings to nemaju, ondje
// razdoblje pokriva summary.

import (
	"encoding/json"
	"fmt"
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

// vrijednost piše vrijednost ključa; za vrijeme niza readings (retci
// get_readings) dan u tjednu se ne piše
func (p *pisacDana) vrijednost(kljuc string, t json.Token) error {
	if kljuc == "readings" && t == json.Delim('[') {
		p.uOcitanjima++
		defer func() { p.uOcitanjima-- }()
	}
	return p.od(t)
}

var daniTjedna = [...]string{"nedjelja", "ponedjeljak", "utorak", "srijeda", "četvrtak", "petak", "subota"}

// oznakaUzVrijeme je jučer, danas, sutra ili prekosutra, a uz sTjednom i
// dan u tjednu s razmakom do šest dana unatrag ili unaprijed; dalje nema
// oznake
func oznakaUzVrijeme(t, sad time.Time, sTjednom bool) string {
	if d := oznakaDana(t, sad); d != "" || !sTjednom {
		return d
	}
	razmak := razmakDana(t, sad)
	tjedan := daniTjedna[t.In(models.Zagreb).Weekday()]
	switch {
	case razmak >= -6 && razmak <= -2:
		return fmt.Sprintf("%s, prije %d dana", tjedan, -razmak)
	case razmak >= 3 && razmak <= 6:
		return fmt.Sprintf("%s, za %d dana", tjedan, razmak)
	}
	return ""
}

// razmakDana su kalendarski dani od sad do t u našem vremenu
func razmakDana(t, sad time.Time) int {
	dan := func(x time.Time) time.Time {
		y, m, d := x.In(models.Zagreb).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return int(dan(t).Sub(dan(sad)).Hours() / 24)
}
