package models

import "testing"

// Objekt i nasip bez vrste stacionaže dobivaju za prikaz vrstu iz svojeg
// zapisa ili vrstu poddionice; upisana vrsta ostaje, a poddionica iz koje se
// slaže prikaz se ne mijenja.
func TestSVrstomStacionaze(t *testing.T) {
	km := func(v float64) *float64 { return &v }
	p := SectionPart{StationingKind: "rkm",
		Objects: []PartObject{
			{Name: "bez vrste", StationingText: "12+450"},
			{Name: "vrsta u zapisu", StationingText: "kkm 5+000"},
			{Name: "upisana vrsta", StationingKind: "nkm", StationingText: "0+300"},
			{Name: "samo km", Stationing: km(3)},
			{Name: "bez stacionaže"},
		},
		Embankments: []PartEmbankment{{Name: "bez vrste"}, {Name: "kanal", WaterKind: "kkm"}},
	}
	s := p.SVrstomStacionaze()
	for i, want := range []string{"rkm 12+450", "kkm 5+000", "nkm 0+300", "rkm 3+000", ""} {
		if got := s.Objects[i].StationingLabel(); got != want {
			t.Errorf("%s: %q, očekivano %q", s.Objects[i].Name, got, want)
		}
	}
	if s.Objects[1].StationingKind != "kkm" || s.Embankments[0].WaterKind != "rkm" || s.Embankments[1].WaterKind != "kkm" {
		t.Errorf("vrste: %+v %+v", s.Objects, s.Embankments)
	}
	if p.Objects[0].StationingKind != "" || p.Objects[0].StationingText != "12+450" || p.Embankments[0].WaterKind != "" {
		t.Errorf("poddionica je promijenjena: %+v", p)
	}
	if q := (SectionPart{Objects: []PartObject{{StationingText: "12+450"}}}).SVrstomStacionaze(); q.Objects[0].StationingLabel() != "12+450" {
		t.Errorf("poddionica bez vrste: %q", q.Objects[0].StationingLabel())
	}
}
