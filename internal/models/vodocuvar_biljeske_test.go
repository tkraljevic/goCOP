package models

import (
	"strings"
	"testing"
)

// Upisi u list dijele se na naredbe rukovoditelja i bilješke onoga tko list
// ne parafira (dežurni operater), svaka skupina redom upisa (Odluke (8. 10.
// 2026.), pitanje 1). Podaci su izmišljeni.
func TestUpisiNaredbeIBiljeske(t *testing.T) {
	l := VodocuvarskiList{Upisi: []UpisRukovoditelja{
		{Ime: "Ivo Ivić", Tekst: "Pojačati obilazak"},
		{Ime: "Ana Anić", Tekst: "Vodostaj raste", Biljeska: true},
		{Ime: "Ivo Ivić", Tekst: "Javiti se u 18 h"},
	}}
	naredbe, biljeske := l.UpisiNaredbe(), l.UpisiBiljeske()
	if len(naredbe) != 2 || naredbe[0].Tekst != "Pojačati obilazak" || naredbe[1].Tekst != "Javiti se u 18 h" {
		t.Errorf("naredbe: %+v", naredbe)
	}
	if len(biljeske) != 1 || biljeske[0].Ime != "Ana Anić" {
		t.Errorf("bilješke: %+v", biljeske)
	}
	if (VodocuvarskiList{}).UpisiBiljeske() != nil {
		t.Error("list bez upisa ima bilješke")
	}
}

// Opis vrste očitanja u obrascu ne smije obećavati da oznaka mijenja
// zabilježene ekstreme: program ih računa iz svih očitanja, s oznakom ili bez
// nje, a oznaka se vidi samo kao značka uz vrijednost.
func TestOpisVrsteOcitanjaNeObecavaEkstrem(t *testing.T) {
	for _, v := range VrsteBiljeske {
		for _, obecanje := range []string{"ulazi u zabilježene ekstreme", "ne odlučuje o ekstremu"} {
			if strings.Contains(v.Opis, obecanje) {
				t.Errorf("opis vrste %q obećava %q", v.Naziv, obecanje)
			}
		}
	}
}
