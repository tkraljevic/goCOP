package models

import "testing"

// Popis dionica na stranici vode: svaki raspon sa svojom vrstom stacionaže,
// dijelovi koji se nastavljaju spojeni, a dijelovi drugih voda izostavljeni.
func TestRasponiDioniceNaVodi(t *testing.T) {
	km := func(v float64) *float64 { return &v }
	dio := func(voda, vrsta string, od, do float64) SectionPart {
		return SectionPart{WatercourseCode: voda, StationingKind: vrsta, KmFrom: km(od), KmTo: km(do)}
	}
	for _, tc := range []struct {
		opis    string
		dionica Section
		want    string
	}{
		{"dva dijela koji se nastavljaju", Section{Parts: []SectionPart{dio("kanal-proba", "kkm", 0, 18.142), dio("kanal-proba", "kkm", 18.142, 40.976)}}, "kkm 0+000 – 40+976"},
		{"razmak među dijelovima", Section{Parts: []SectionPart{dio("kanal-proba", "kkm", 0, 5), dio("kanal-proba", "kkm", 7, 9.5)}}, "kkm 0+000 – 5+000, kkm 7+000 – 9+500"},
		{"druga vrsta stacionaže", Section{Parts: []SectionPart{dio("kanal-proba", "kkm", 0, 5), dio("kanal-proba", "nkm", 5, 6)}}, "kkm 0+000 – 5+000, nkm 5+000 – 6+000"},
		{"dio druge vode", Section{Parts: []SectionPart{dio("rijeka-primjer", "rkm", 10, 12), dio("kanal-proba", "kkm", 0, 3)}}, "kkm 0+000 – 3+000"},
		{"dio bez šifre pripada vodi dionice", Section{WatercourseCode: "kanal-proba", Parts: []SectionPart{dio("", "kkm", 1, 2)}}, "kkm 1+000 – 2+000"},
		{"dio bez raspona", Section{Parts: []SectionPart{{WatercourseCode: "kanal-proba", StationingKind: "kkm"}}}, ""},
	} {
		if got := tc.dionica.RasponiNaVodi("kanal-proba"); got != tc.want {
			t.Errorf("%s: %q, a treba %q", tc.opis, got, tc.want)
		}
	}
	// spajanje ne mijenja zapis dionice
	d := Section{Parts: []SectionPart{dio("kanal-proba", "kkm", 0, 1), dio("kanal-proba", "kkm", 1, 2)}}
	d.RasponiNaVodi("kanal-proba")
	if *d.Parts[0].KmTo != 1 {
		t.Errorf("prvi dio promijenjen: %v", *d.Parts[0].KmTo)
	}
}
