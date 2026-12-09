package hydro

import "testing"

// Šifra iz naziva sa slovačkim i mađarskim slovima ne gubi slovo: prije je
// "rijeka Váh" postala "rijeka-v-h", a "Šaľa (Slovačka)" "sa-a-slovacka".
func TestSlugStranaSlova(t *testing.T) {
	for naziv, sifra := range map[string]string{
		"rijeka Váh":                "rijeka-vah",
		"Šaľa (Slovačka)":           "sala-slovacka",
		"Medveďov (Slovačka)":       "medvedov-slovacka",
		"Štúrovo (Slovačka)":        "sturovo-slovacka",
		"kanal Gabčíkovo–Topoľníky": "kanal-gabcikovo-topolniky",
		"Záhorská Ves (Slovačka)":   "zahorska-ves-slovacka",
		"Győr (Mađarska)":           "gyor-madarska",
		"potok Karašica (Baranja)":  "potok-karasica-baranja",
		"Đakovo – Čepin":            "dakovo-cepin",
	} {
		if got := Slug(naziv); got != sifra {
			t.Errorf("Slug(%q) = %q, treba %q", naziv, got, sifra)
		}
	}
}
