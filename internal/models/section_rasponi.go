package models

import (
	"math"
	"strings"
)

// RasponiNaVodi su rasponi stacionaže dijelova dionice na vodi s ovom
// šifrom, svaki sa svojom vrstom stacionaže, za popis dionica na stranici
// vode. Dijelovi iste vrste koji se nastavljaju jedan na drugi spajaju se u
// jedan raspon („kkm 0+000 – 40+976”), a ostali se nabrajaju odvojeni
// zarezom. Dio bez šifre vode pripada vodi dionice.
func (s Section) RasponiNaVodi(kod string) string {
	var dijelovi []SectionPart
	for _, p := range s.Parts {
		voda := p.WatercourseCode
		if voda == "" {
			voda = s.WatercourseCode
		}
		if voda != kod || p.KmFrom == nil || p.KmTo == nil {
			continue
		}
		if n := len(dijelovi); n > 0 && nastavlja(dijelovi[n-1], p) {
			do := *p.KmTo
			dijelovi[n-1].KmTo = &do
			continue
		}
		dijelovi = append(dijelovi, p)
	}
	rasponi := make([]string, 0, len(dijelovi))
	for _, p := range dijelovi {
		rasponi = append(rasponi, p.RangeLabel())
	}
	return strings.Join(rasponi, ", ")
}

// nastavlja: dio iste vrste stacionaže počinje gdje prethodni završava
// (do jednog metra)
func nastavlja(prethodni, p SectionPart) bool {
	return prethodni.StationingKind == p.StationingKind && math.Abs(*prethodni.KmTo-*p.KmFrom) < 0.001
}
