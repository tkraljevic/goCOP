package plato

import (
	"context"
	"testing"

	"gocop/internal/models"
)

// Donji Brod se osam sati držao na 1400 cm umjesto 100, a Gornji Brod je
// mirovao (izmišljeni brojevi). Kad se arhiva ne da pročitati, strogo
// prepoznavanje javlja grešku, a obično radi sa zadanim svojstvima. Računalo
// koje arhivu nema, i ono kojem je arhiva čitljiva, kvar vidi i strogo.
func TestStrogoPrepoznavanje(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	upisi(t, baza, "d", models.ReadingSourceImport, 0, spoji(isto(100, 14), isto(1400, 8), isto(100, 4))...)
	upisi(t, baza, "g", models.ReadingSourceImport, 0, isto(60, 26)...)
	arhiva := probnaArhiva(t, map[string][]Tocka{"donji-brod": godisnji(2020, 100, 30, 0), "gornji-brod": godisnji(2020, 50, 1, 0)})
	necitljiva := probnaArhiva(t, nil)
	if _, err := necitljiva.Exec(`DROP TABLE spoj`); err != nil {
		t.Fatal(err)
	}
	postoji := func(ima bool) func() bool { return func() bool { return ima } }
	for ime, s := range map[string]struct {
		p      *Procjenitelj
		ima    func() bool
		greska bool
	}{
		"bez veze na arhivu":  {Novi(baza, nil, nil, nil), nil, false},
		"arhive nema":         {Novi(baza, necitljiva, nil, nil), postoji(false), false},
		"arhiva nečitljiva":   {Novi(baza, necitljiva, nil, nil), postoji(true), true},
		"ne zna se ima li je": {Novi(baza, necitljiva, nil, nil), nil, true},
		"arhiva čitljiva":     {Novi(baza, arhiva, nil, nil), postoji(true), false},
	} {
		t.Run(ime, func(t *testing.T) {
			s.p.PostaviArhivu(s.ima)
			tocke, err := s.p.Ocitanja(ctx, "donji-brod", sat(0), sat(40))
			if err != nil {
				t.Fatal(err)
			}
			obicno, err := s.p.Kvarovi(ctx, "donji-brod", tocke)
			if err != nil {
				t.Fatalf("obično prepoznavanje: %v", err)
			}
			strogo, err := Strogo{P: s.p}.Kvarovi(ctx, "donji-brod", tocke)
			if (err != nil) != s.greska {
				t.Fatalf("strogo prepoznavanje: greška %v, želim je %v", err, s.greska)
			}
			if !s.greska && (len(strogo) != 1 || len(strogo) != len(obicno)) {
				t.Errorf("strogo %+v, obično %+v", strogo, obicno)
			}
		})
	}
}
