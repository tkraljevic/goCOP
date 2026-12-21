// Package analiza slaže paket za analizu prognoze: CSV datoteke koje
// analitičar čita u R-u, iz baza i stabla ovog računala. Sve se samo čita;
// paket ne mijenja ni arhivu ni model. Datoteke i stupci isti su kao u
// izvozu za rad o modelu (19. 12. 2026.), pa iste R skripte čitaju oboje.
package analiza

import (
	"database/sql"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func broj(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func pbroj(v *float64) string {
	if v == nil {
		return ""
	}
	return broj(*v)
}

// nbroj je broj iz stupca koji smije biti prazan.
func nbroj(v sql.NullFloat64) string {
	if !v.Valid {
		return ""
	}
	return broj(v.Float64)
}

func utc(s int64) string { return time.Unix(s, 0).UTC().Format("2006-01-02T15:04:05Z") }

// rfcUUTC prepiše vrijeme zapisano s pomakom zone u UTC; ono što nije takvo
// vrijeme ostaje kakvo jest.
func rfcUUTC(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return utc(t.Unix())
}

func datum(s int64) string { return time.Unix(s, 0).UTC().Format("2006-01-02") }

// vrijeme je trenutak u UTC-u, a nulti trenutak prazno polje (bez granice).
func vrijeme(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return utc(t.Unix())
}

func logicki(b bool) string {
	if b {
		return "TRUE"
	}
	return "FALSE"
}

// jedanRed spaja višeredni tekst u jedan red, da ga svaki čitač CSV-a pročita.
func jedanRed(s string) string { return strings.Join(strings.Fields(s), " ") }

// rkm je riječni kilometar iz stacionaže, samo kad je zapisana kao rkm:
// „rkm 1.234,56”, „rkm 123+456”, „rkm 12,345” ili „rkm 12.5”. Inače prazno.
func rkm(stacionaza string) string {
	s, ok := strings.CutPrefix(strings.TrimSpace(stacionaza), "rkm ")
	if !ok {
		return ""
	}
	s = strings.TrimSpace(s)
	if km, m, plus := strings.Cut(s, "+"); plus {
		return kmIMetri(km, m)
	}
	v, err := strconv.ParseFloat(decimalnaTocka(s), 64)
	if err != nil {
		return ""
	}
	return broj(v)
}

func kmIMetri(km, m string) string {
	k, err1 := strconv.Atoi(km)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil {
		return ""
	}
	return broj(float64(k) + float64(mm)/1000)
}

// tisuce je broj kojem točke dijele samo tisuće, bez decimala: „1.234”.
var tisuce = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{3})+$`)

// decimalnaTocka prepisuje broj iz hrvatskog zapisa u zapis s decimalnom
// točkom. Uz zarez su točke tisuće („1.234,5”). Bez zareza točka je
// decimalna („12.5”), osim kad dijeli samo tisuće („1.234” je 1234).
func decimalnaTocka(s string) string {
	if strings.Contains(s, ",") {
		return strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	}
	if tisuce.MatchString(s) {
		return strings.ReplaceAll(s, ".", "")
	}
	return s
}
