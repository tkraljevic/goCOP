package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/xlsxw"
)

// Nazivi stupaca prognoze u Excelu sažetka (i u tablici usporedbe) računaju
// se iz datuma stupca i dana izdanja u našem vremenu (models.Zagreb): kad je
// izdanje prije 07 h, prvi stupac je „Danas”, treći „Prekosutra”, peti „Za 4
// dana”; od 07 h naviše „Sutra”, „Za 3 dana”, „Za 5 dana”. Vrijednosti u
// stupcima ostaju iste. Podaci su izmišljeni.
func TestSazetakNaziviStupacaPoSatuIDanuPomaka(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	slucajevi := []struct {
		ime    string
		izdano time.Time
		prvi   string
		treci  string
		peti   string
		usp3   string
		usp5   string
	}{
		{
			ime:    "običan dan u 00 h",
			izdano: time.Date(2026, 5, 14, 0, 0, 0, 0, models.Zagreb),
			prvi:   "Danas 14. 5.",
			treci:  "Prekosutra 16. 5.",
			peti:   "Za 4 dana 18. 5.",
			usp3:   "Prekosutra (16. 5.)",
			usp5:   "Za 4 dana (18. 5.)",
		},
		{
			ime:    "običan dan u 06 h",
			izdano: time.Date(2026, 5, 14, 6, 0, 0, 0, models.Zagreb),
			prvi:   "Danas 14. 5.",
			treci:  "Prekosutra 16. 5.",
			peti:   "Za 4 dana 18. 5.",
			usp3:   "Prekosutra (16. 5.)",
			usp5:   "Za 4 dana (18. 5.)",
		},
		{
			ime:    "običan dan u 07 h",
			izdano: time.Date(2026, 5, 14, 7, 0, 0, 0, models.Zagreb),
			prvi:   "Sutra 15. 5.",
			treci:  "Za 3 dana 17. 5.",
			peti:   "Za 5 dana 19. 5.",
			usp3:   "Za 3 dana (17. 5.)",
			usp5:   "Za 5 dana (19. 5.)",
		},
		{
			ime:    "običan dan u 23 h",
			izdano: time.Date(2026, 5, 14, 23, 0, 0, 0, models.Zagreb),
			prvi:   "Sutra 15. 5.",
			treci:  "Za 3 dana 17. 5.",
			peti:   "Za 5 dana 19. 5.",
			usp3:   "Za 3 dana (17. 5.)",
			usp5:   "Za 5 dana (19. 5.)",
		},
		{
			ime:    "proljetni pomak sata u 00 h",
			izdano: time.Date(2026, 3, 29, 0, 0, 0, 0, models.Zagreb),
			prvi:   "Danas 29. 3.",
			treci:  "Prekosutra 31. 3.",
			peti:   "Za 4 dana 2. 4.",
			usp3:   "Prekosutra (31. 3.)",
			usp5:   "Za 4 dana (2. 4.)",
		},
		{
			ime:    "proljetni pomak sata u 06 h",
			izdano: time.Date(2026, 3, 29, 6, 0, 0, 0, models.Zagreb),
			prvi:   "Danas 29. 3.",
			treci:  "Prekosutra 31. 3.",
			peti:   "Za 4 dana 2. 4.",
			usp3:   "Prekosutra (31. 3.)",
			usp5:   "Za 4 dana (2. 4.)",
		},
		{
			ime:    "proljetni pomak sata u 07 h",
			izdano: time.Date(2026, 3, 29, 7, 0, 0, 0, models.Zagreb),
			prvi:   "Sutra 30. 3.",
			treci:  "Za 3 dana 1. 4.",
			peti:   "Za 5 dana 3. 4.",
			usp3:   "Za 3 dana (1. 4.)",
			usp5:   "Za 5 dana (3. 4.)",
		},
		{
			ime:    "jesenski pomak sata u 00 h",
			izdano: time.Date(2026, 10, 25, 0, 0, 0, 0, models.Zagreb),
			prvi:   "Danas 25. 10.",
			treci:  "Prekosutra 27. 10.",
			peti:   "Za 4 dana 29. 10.",
			usp3:   "Prekosutra (27. 10.)",
			usp5:   "Za 4 dana (29. 10.)",
		},
		{
			ime:    "jesenski pomak sata u 06 h",
			izdano: time.Date(2026, 10, 25, 6, 0, 0, 0, models.Zagreb),
			prvi:   "Danas 25. 10.",
			treci:  "Prekosutra 27. 10.",
			peti:   "Za 4 dana 29. 10.",
			usp3:   "Prekosutra (27. 10.)",
			usp5:   "Za 4 dana (29. 10.)",
		},
		{
			ime:    "jesenski pomak sata u 07 h",
			izdano: time.Date(2026, 10, 25, 7, 0, 0, 0, models.Zagreb),
			prvi:   "Sutra 26. 10.",
			treci:  "Za 3 dana 28. 10.",
			peti:   "Za 5 dana 30. 10.",
			usp3:   "Za 3 dana (28. 10.)",
			usp5:   "Za 5 dana (30. 10.)",
		},
		{
			ime:    "dan prije jesenskog pomaka u 23 h",
			izdano: time.Date(2026, 10, 24, 23, 0, 0, 0, models.Zagreb),
			prvi:   "Sutra 25. 10.",
			treci:  "Za 3 dana 27. 10.",
			peti:   "Za 5 dana 29. 10.",
			usp3:   "Za 3 dana (27. 10.)",
			usp5:   "Za 5 dana (29. 10.)",
		},
	}

	h := &PrognozeHandler{}
	z := ZaglavljeIzvoza{Organizacija: "Probna ustanova", Datum: time.Date(2026, 5, 14, 6, 0, 0, 0, models.Zagreb)}

	for _, sc := range slucajevi {
		t.Run(sc.ime, func(t *testing.T) {
			naslovi, _ := daniPregleda(sc.izdano)
			celije := make([]CelijaDana, 5)
			nase := []float64{211, 222, 233, 244, 255}
			hu := []float64{210, 220, 230, 240, 250}
			for i := range celije {
				celije[i] = CelijaDana{
					Naslov: naslovi[i],
					CmV:    v(nase[i]),
					Tude:   []TudaCelija{{Oznaka: "HU", CmV: hu[i]}},
				}
			}
			data := PrognozePageData{
				Izdano:    sc.izdano.Format("2.1.2006. u 15:04"),
				IzdanoSat: sc.izdano.Unix() / 3600,
				Tablice: []TablicaPrognoza{{
					Naslov: "Drava",
					Letve: []LetvaPrognoze{{
						Kod:     sazetakSkupine[0].Letve[0],
						Naziv:   "Probna Letva",
						SadaCmV: v(205),
						Dani:    celije,
					}},
				}},
			}
			k := &xlsxw.Knjiga{}
			h.listSazetka(context.Background(), k, z, data)
			txt := tekstKnjige(t, k)
			for _, mora := range []string{sc.prvi, sc.treci, sc.peti, sc.usp3, sc.usp5, ">211<", ">233<", ">255<", ">230<", ">250<"} {
				if !strings.Contains(txt, mora) {
					t.Errorf("%s: u Excelu nedostaje %q", sc.ime, mora)
				}
			}
		})
	}

	// Rubni slučajevi pomoćne funkcije: bez sata izdanja i indeks izvan raspona.
	if got := oznakaDanaSazetka(0, 0); got != "Sutra" {
		t.Errorf("oznakaDanaSazetka(0, 0) = %q, želim Sutra", got)
	}
	if got := oznakaDanaSazetka(time.Date(2026, 5, 14, 6, 0, 0, 0, models.Zagreb).Unix()/3600, 99); got != "Za 100 dana" {
		t.Errorf("oznakaDanaSazetka(..., 99) = %q, želim Za 100 dana", got)
	}
}
