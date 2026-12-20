// Package analiza slaže paket za analizu prognoze: CSV datoteke koje
// analitičar čita u R-u, iz baza i stabla ovog računala. Sve se samo čita;
// paket ne mijenja ni arhivu ni model. Datoteke i stupci isti su kao u
// izvozu za rad o modelu (19. 12. 2026.), pa iste R skripte čitaju oboje.
package analiza

import (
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

func utc(s int64) string { return time.Unix(s, 0).UTC().Format("2006-01-02T15:04:05Z") }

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
// „rkm 1.234,56”, „rkm 123+456” ili „rkm 12,345”. Inače prazno.
func rkm(stacionaza string) string {
	s, ok := strings.CutPrefix(strings.TrimSpace(stacionaza), "rkm ")
	if !ok {
		return ""
	}
	s = strings.TrimSpace(s)
	if km, m, plus := strings.Cut(s, "+"); plus {
		return kmIMetri(km, m)
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", "."), 64)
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
