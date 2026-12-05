package prognoza

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// Odnos koji se nije dao naučiti (npr. arhiva je bila zauzeta) pokušava se
// opet idući sat, a ne tek sutra; u istom satu ne pokušava se opet. Naučeni
// odnos ne uči se iznova do zagrebačke ponoći, i to po Zagrebu, a ne po UTC-u.
func TestPrijenosNeuspjeliPonovnoIduciSat(t *testing.T) {
	postavi(t, &PreneseneLetve, []struct {
		Letva  string
		Izvori []string
	}{
		{"preko", []string{"gornja"}},
		{"nasuprot", []string{"donja"}},
	})
	podmetniPrijenose(t, nil)
	prijenosi.Lock()
	prijenosi.dan = ""
	prijenosi.Unlock()
	// Donje u arhivi još nema, pa se Nasuprot ne da naučiti.
	arhiva := arhivaDnevnih(t, map[string]func(int) float64{
		"gornja":   func(d int) float64 { return 200 + 40*math.Sin(float64(d)/9) },
		"preko":    func(d int) float64 { return 178 + 40*math.Sin(float64(d)/9) },
		"nasuprot": func(d int) float64 { return 120 + 30*math.Cos(float64(d)/11) },
	}, 400)
	o := &Osvjezivac{Arhiva: arhiva}
	g, m, d := time.Now().In(models.Zagreb).Date()
	var kad time.Time
	postavi(t, &sadaPrijenosa, func() time.Time { return kad })
	uci := func(dan, sat, minuta int) map[string]Prijenos {
		kad = time.Date(g, m, d+dan, sat, minuta, 0, 0, models.Zagreb)
		return o.prijenosiZaDanas(context.Background())
	}
	pomak := func(odnosi map[string]Prijenos, letva string) float64 {
		t.Helper()
		p, ima := odnosi[letva]
		if !ima {
			t.Fatalf("%s nije naučena: %+v", letva, odnosi)
		}
		return p.Koef[0]
	}

	prvi := uci(0, 22, 10)
	if _, ima := prvi["nasuprot"]; ima || math.Abs(pomak(prvi, "preko")+22) > 1e-6 {
		t.Fatalf("prvi poziv: %+v; želim samo Preko, −22 cm", prvi)
	}
	// Donja stiže u arhivu, a Gornja se mijenja: Preko bi, naučena iznova,
	// dala drugi odnos.
	if _, err := arhiva.Exec(`INSERT INTO spoj SELECT 'donja', velicina, korak, vrijeme, vrijednost - 15, izvor, vrsta, tocnost
		FROM spoj WHERE letva = 'nasuprot'`); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Exec(`UPDATE spoj SET vrijednost = vrijednost + 50 WHERE letva = 'gornja'`); err != nil {
		t.Fatal(err)
	}

	if isti := uci(0, 22, 50); len(isti) != 1 {
		t.Errorf("u istom satu učilo se opet: %+v", isti)
	}
	idući := uci(0, 23, 10)
	if math.Abs(pomak(idući, "nasuprot")-15) > 1e-6 {
		t.Errorf("Nasuprot idući sat: %+v, želim +15 cm", idući["nasuprot"])
	}
	if !reflect.DeepEqual(idući["preko"], prvi["preko"]) {
		t.Errorf("Preko je učena iznova istog dana: %+v, a bila je %+v", idući["preko"], prvi["preko"])
	}
	// 0:10 po Zagrebu je novi dan, iako je po UTC-u još jučer.
	if sutra := uci(1, 0, 10); math.Abs(pomak(sutra, "preko")+72) > 1e-6 {
		t.Errorf("Preko nakon zagrebačke ponoći: %+v, želim −72 cm (učeno iznova)", sutra["preko"])
	}
}

// Kad se svi odnosi dadu naučiti, prenesena prognoza ista je bajt po bajt
// kao prije, kad su se odnosi učili jednom na dan za svaku letvu redom.
func TestPrijenosiSvjeziUlaziDajuIstoKaoPrije(t *testing.T) {
	postavi(t, &PreneseneLetve, []struct {
		Letva  string
		Izvori []string
	}{
		{"preko", []string{"gornja"}},
		{"izmedju", []string{"gornja", "donja"}},
		{"kratka", []string{"donja"}},
	})
	sada := time.Now()
	postavi(t, &sadaPrijenosa, func() time.Time { return sada })
	gornja := func(d int) float64 { return 300 + 90*math.Sin(float64(d)/17) }
	donja := func(d int) float64 { return 150 + 70*math.Cos(float64(d)/23) }
	arhiva := arhivaDnevnih(t, map[string]func(int) float64{
		"gornja":  gornja,
		"donja":   donja,
		"preko":   func(d int) float64 { return 12 + 0.97*gornja(d) + 3*math.Sin(float64(d)) },
		"izmedju": func(d int) float64 { return 5 + 0.4*gornja(d) + 0.55*donja(d) + 2*math.Cos(float64(d)/2) },
		"kratka":  func(d int) float64 { return donja(d) - 8 + float64(d%4) },
	}, 500)
	// Kratka ima samo 40 dana: uči se samo pomak.
	if _, err := arhiva.Exec(`DELETE FROM spoj WHERE letva = 'kratka' AND vrijeme < ?`, sada.AddDate(0, 0, -40).Unix()); err != nil {
		t.Fatal(err)
	}
	sat := sada.Unix() / 3600
	od := time.Unix((sat-48)*3600, 0)
	ocitanja := praznaOcitanjaRacuna(t)
	for letva, cm := range map[string]int{"gornja": 310, "donja": 140, "preko": 315, "izmedju": 210, "kratka": 133} {
		dodajSatnaOcitanja(t, ocitanja, letva, od, time.Unix(sat*3600, 0), func(h int) int { return cm + h%3 })
	}
	satna := func(letva string, k int64, v, h float64) Izdana {
		return Izdana{Letva: letva, Velicina: "vodostaj", Izdano: sat, Ciljni: sat + k, Vrijednost: v, Dolje: v - h, Gore: v + h, Model: ModelLanac}
	}
	dnevna := func(letva string, dan int, v, h float64) DnevnaIzdana {
		return DnevnaIzdana{Letva: letva, Izdano: sat, Dan: dan, Ciljni: sat + int64(24*dan), Vrijednost: v, Dolje: v - h, Gore: v + h, Model: ModelDnevni}
	}
	ishod := &Ishod{Sada: sat,
		Izdane: []Izdana{
			satna("gornja", 1, 312, 2), satna("gornja", 2, 315, 3), satna("gornja", 3, 319, 4),
			satna("donja", 1, 141, 1), satna("donja", 2, 143, 2),
		},
		Dnevne: []DnevnaIzdana{dnevna("gornja", 1, 330, 10), dnevna("gornja", 2, 350, 14), dnevna("donja", 1, 150, 6)},
	}
	o := &Osvjezivac{Arhiva: arhiva, Ocitanja: ocitanja, Model: "proba"}
	ctx := context.Background()

	// Prije: svaka letva učena je jednom na dan, redom, a neuspjela se
	// ispuštala do sutra.
	staro := map[string]Prijenos{}
	for _, pl := range PreneseneLetve {
		if p, err := NamjestiPrijenos(ctx, o.Arhiva, o.Ocitanja, pl.Letva, pl.Izvori, sada); err == nil {
			staro[pl.Letva] = p
		}
	}
	if len(staro) != len(PreneseneLetve) {
		t.Fatalf("ulazi nisu svježi, naučeno je samo %+v", staro)
	}
	podmetniPrijenose(t, staro)
	prije := ispisPrenesenih(t, o, ishod, od)

	prijenosi.Lock()
	prijenosi.dan = ""
	prijenosi.Unlock()
	poslije := ispisPrenesenih(t, o, ishod, od)
	if !bytes.Equal(prije, poslije) {
		t.Errorf("prenesena prognoza promijenila se:\nprije   %s\nposlije %s", prije, poslije)
	}
	if got := PrijenosiZaDanas(); !reflect.DeepEqual(got, staro) {
		t.Errorf("naučeno %+v\nprije   %+v", got, staro)
	}
	if !bytes.Contains(prije, []byte(`"preneseno:kratka"`)) || !bytes.Contains(prije, []byte(`"preneseno:izmedju"`)) {
		t.Errorf("proba ne pokriva sve letve: %s", prije)
	}
}

// ispisPrenesenih je prenesena prognoza kao JSON, posložena, da se dva
// računa mogu usporediti bajt po bajt.
func ispisPrenesenih(t *testing.T, o *Osvjezivac, ishod *Ishod, od time.Time) []byte {
	t.Helper()
	izdane, dnevne, izbor := o.prenesene(context.Background(), ishod, od)
	slices.SortFunc(izdane, func(a, b Izdana) int {
		return cmp.Or(cmp.Compare(a.Letva, b.Letva), cmp.Compare(a.Ciljni, b.Ciljni))
	})
	slices.SortFunc(dnevne, func(a, b DnevnaIzdana) int {
		return cmp.Or(cmp.Compare(a.Letva, b.Letva), cmp.Compare(a.Dan, b.Dan))
	})
	b, err := json.Marshal(struct {
		Izdane []Izdana
		Dnevne []DnevnaIzdana
		Izbor  map[string]Izbor
	}{izdane, dnevne, izbor})
	if err != nil {
		t.Fatal(err)
	}
	return b
}
