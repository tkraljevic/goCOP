package service

import (
	"context"
	"slices"
	"testing"

	"gocop/internal/models"
)

// Dio bez vode, raspona i opsega piše izvorni opis iz Privitka, a dio bez
// ičega izostaje; dionica s više dijelova i tada ima crticu
func TestRetciDijelovaBezPodataka(t *testing.T) {
	s := &AktService{}
	sec := models.Section{Code: "P.9.1", Parts: []models.SectionPart{
		{Seq: 1, Description: "nasip uz izmišljeno selo"},
		{Seq: 2},
		{Seq: 3, WatercourseName: "kanal Probnik (Probno)", Bank: "L"},
	}}
	got := s.retciDijelova(context.Background(), sec, []int{1, 2, 3})
	if ocek := []string{"– nasip uz izmišljeno selo", "– l.o. kanal Probnik"}; !slices.Equal(got, ocek) {
		t.Errorf("retci: %q, očekivano %q", got, ocek)
	}
	if opis, err := s.opisDionice(context.Background(), nil, models.Section{Code: "P.9.2", Description: " opis dionice ", Parts: []models.SectionPart{{Seq: 1}}}, nil, false); err != nil || opis != "opis dionice" {
		t.Errorf("dionica s praznim dijelom: %q (%v)", opis, err)
	}
}

// Dio uz obje obale nema oznake obale pred vodom, a opseg koji je u
// registru već u zagradi ne dobiva drugu zagradu
func TestRedakDijelaObjeObaleIZagrada(t *testing.T) {
	s := &AktService{}
	km := func(v float64) *float64 { return &v }
	p := models.SectionPart{WatercourseName: "kanal Probnik", Bank: "LD", StationingKind: "kkm", KmFrom: km(0), KmTo: km(1.5), Extent: "(ušće - most kod Probnog Sela)"}
	if r, ocek := s.redakDijela(context.Background(), p), "kanal Probnik, km 0+000 – 1+500, (ušće – most kod Probnog Sela)"; r != ocek {
		t.Errorf("redak: %q, očekivano %q", r, ocek)
	}
}

// Iz opisa dionice u aktu prepoznaju se dijelovi koje je nabrojao, a kad se
// registar u međuvremenu promijenio, ne pogađa se
func TestDijeloviPrepoznatiIzAkta(t *testing.T) {
	s, ctx := &AktService{}, context.Background()
	sec := models.Section{Code: "P.1.1", Parts: []models.SectionPart{{Seq: 1, Extent: "ušće – most"}, {Seq: 2, Extent: "most – ustava"}, {Seq: 3, Extent: "most – ustava"}, {Seq: 4}}}
	prvi, drugi := models.CrticaDijela+"(ušće – most)", models.CrticaDijela+"(most – ustava)"
	for ime, z := range map[string]struct {
		opis  string
		izbor []int
		isti  bool
	}{
		"jedan dio":         {prvi, []int{1}, true},
		"svi dijelovi":      {prvi + "\n" + drugi + "\n" + drugi, []int{1, 2, 3}, true},
		"dva ista retka":    {drugi, []int{2, 3}, false},
		"redak kojeg nema":  {prvi + "\n" + models.CrticaDijela + "(ustava – cesta)", []int{1}, false},
		"opis bez dijelova": {"rijeka Primjerica", nil, false},
		"prazan opis":       {"", nil, false},
	} {
		if izbor, isti := s.DijeloviAkta(ctx, sec, z.opis); !slices.Equal(izbor, z.izbor) || isti != z.isti {
			t.Errorf("%s: %v %v, želim %v %v", ime, izbor, isti, z.izbor, z.isti)
		}
	}
}
