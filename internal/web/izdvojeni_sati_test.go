package web

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/repository"
)

const (
	nisuObrisani = " Sati nisu obrisani, ali prognoza iz njih ne uči."
	nijeObrisan  = " Sat nije obrisan, ali prognoza iz njega ne uči."
)

// Glagol i imenica slažu se s brojem sati.
func TestIzdvojenoSati(t *testing.T) {
	for n, want := range map[int]string{
		1: "je izdvojen 1 sat", 2: "su izdvojena 2 sata", 4: "su izdvojena 4 sata", 5: "je izdvojeno 5 sati",
		11: "je izdvojeno 11 sati", 12: "je izdvojeno 12 sati", 14: "je izdvojeno 14 sati", 21: "je izdvojen 21 sat",
		22: "su izdvojena 22 sata", 81: "je izdvojen 81 sat", 111: "je izdvojeno 111 sati", 112: "je izdvojeno 112 sati",
		124: "su izdvojena 124 sata",
	} {
		if g := izdvojenoSati(n); g != want {
			t.Errorf("izdvojenoSati(%d) = %q, želim %q", n, g, want)
		}
	}
}

// Razdoblje su sati istog razloga koji idu jedan za drugim; rupa ga
// prekida i uz isti razlog. Sat pripada retku samo ako je u [od, do], pa
// sat prije početka retka susjeda nije njegov. Natpis ima najviše tri
// retka, najnoviji prvi, a jedan sat piše se bez „od … do” i u jednini.
func TestRazdobljaIzdvojenih(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC) }
	razlozi := []razlogKvara{
		{od: sat(10), do: sat(12), tekst: "kvar je označio operater"},
		{od: sat(11), do: sat(13), tekst: "kvar je označio operater"},
		{od: sat(19).Add(30 * time.Minute), do: sat(21).Add(29 * time.Minute), tekst: "kvar je potvrdila susjedna letva Gornji Brod"},
	}
	r := razdoblja([]time.Time{sat(5), sat(6), sat(8), sat(10), sat(11), sat(12), sat(13), sat(15), sat(19), sat(20), sat(21)}, razlozi, nil)
	var sati []int
	for _, x := range r {
		sati = append(sati, x.sati)
	}
	if !slices.Equal(sati, []int{2, 1, 4, 1, 1, 2}) {
		t.Fatalf("razdoblja po satima %v, želim [2 1 4 1 1 2]", sati)
	}
	want := []string{
		"Iz arhive su izdvojena 2 sata, od 15. 12. u 21 h do 15. 12. u 22 h: kvar je potvrdila susjedna letva Gornji Brod." + nisuObrisani,
		"Iz arhive je izdvojen 1 sat, 15. 12. u 20 h: mjerni uređaj je bio u kvaru." + nijeObrisan,
		"Iz arhive je izdvojen 1 sat, 15. 12. u 16 h: mjerni uređaj je bio u kvaru." + nijeObrisan,
	}
	if g := natpisiIzdvojenih(r); !slices.Equal(g, want) {
		t.Errorf("natpis:\n%s\nželim:\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
}

// Operater je oznaku obrisao kao pogrešnu, a popis programa i arhiva to
// doznaju tek iduće noći. Sati te oznake se ne pokazuju, osim kad za njih
// postoji drugi razlog. Redak oznake koja još postoji ne skriva ništa.
func TestObrisanaOznakaNijeUNatpisu(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC) }
	sada := sat(23)
	do := sat(14)
	popis := []arhiva.KvarPrograma{
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(10), Do: &do, Razlog: arhiva.RazlogOznaka},
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(18), Razlog: arhiva.RazlogOznaka},
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(20), Razlog: arhiva.RazlogSusjed},
	}
	zive := []models.KvarUredjaja{{ID: "o2", Od: sat(18).Add(20 * time.Second)}}
	obrisane := obrisaneOznake(popis, zive, sada)
	if len(obrisane) != 1 || !obrisane[0].od.Equal(sat(10)) {
		t.Fatalf("obrisane oznake %+v, želim samo onu od 10 h", obrisane)
	}
	razlozi := append(razloziOznaka(zive, sada), razlogKvara{od: sat(12), do: sat(12), tekst: "kvar je potvrdila susjedna letva Gornji Brod"})
	r := razdoblja([]time.Time{sat(10), sat(11), sat(12), sat(13), sat(18)}, razlozi, obrisane)
	if len(r) != 2 || r[0].sati != 1 || !r[0].od.Equal(sat(12)) || r[1].sati != 1 || !r[1].od.Equal(sat(18)) {
		t.Errorf("razdoblja %+v, želim sat susjeda u 12 h i sat žive oznake u 18 h", r)
	}
}

// Bez arhive, s arhivom koja se ne da čitati i bez izdvojenih sati natpisa
// nema. Pokvaren popis programa ne daje razlog, a susjed kojeg nema u
// registru ne daje razlog, pa šifra nigdje ne piše.
func TestIzdvojeniSatiRubovi(t *testing.T) {
	ctx := context.Background()
	sada := time.Now()
	st := &models.Station{Code: "proba"}
	h := &ReadingsHandler{}
	if g := h.izdvojeniSati(ctx, st, nil, models.CekanjeRucnog{}, sada); g != nil {
		t.Errorf("bez arhive: %v", g)
	}
	kvarna := arhivaBrojki(t, nil, "DROP TABLE ocitanja")
	h.SetArhiva(func() *repository.ArhivaRepository { return kvarna })
	if g := h.izdvojeniSati(ctx, st, nil, models.CekanjeRucnog{}, sada); g != nil {
		t.Errorf("arhiva bez očitanja: %v", g)
	}
	prazna := arhivaBrojki(t, nil)
	h.SetArhiva(func() *repository.ArhivaRepository { return prazna })
	if g := h.izdvojeniSati(ctx, st, nil, models.CekanjeRucnog{}, sada); g != nil {
		t.Errorf("bez izdvojenih sati: %v", g)
	}

	if r := razloziOznaka([]models.KvarUredjaja{{ID: "o1", Od: sada.Add(-time.Hour)}}, sada); len(r) != 1 || !r[0].do.Equal(sada) {
		t.Errorf("oznaka koja traje vrijedi do sada: %+v", r)
	}
	if h.popisPrograma() != nil {
		t.Error("popis bez stabla")
	}
	stablo := t.TempDir()
	h.SetStabloArhive(func() string { return stablo })
	do := sada
	if err := arhiva.PisiKvarovePrograma(stablo, []arhiva.KvarPrograma{
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sada.Add(-time.Hour), Do: &do, Napomena: arhiva.NapomenaSusjeda + "gornji-brod", Razlog: arhiva.RazlogSusjed},
		{Letva: "druga", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sada.Add(-time.Hour), Napomena: arhiva.NapomenaSusjeda + "gornji-brod", Razlog: arhiva.RazlogSusjed},
		{Letva: "proba", Izvor: "geolux-uzivo", Velicina: "vodostaj", Od: sada.Add(-time.Hour), Napomena: "stoji", Razlog: arhiva.RazlogOznaka},
	}); err != nil {
		t.Fatal(err)
	}
	if r := h.razloziSusjeda(ctx, retciLetve(h.popisPrograma(), "proba", sada.AddDate(0, 0, -30)), sada); len(r) != 0 {
		t.Errorf("susjed kojeg nema u registru dao je razlog: %+v", r)
	}
	if err := os.WriteFile(filepath.Join(stablo, "kvarovi-programa.csv"), []byte("letva;izvor\nproba;hv-uzivo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if h.popisPrograma() != nil {
		t.Error("pokvaren popis dao je retke")
	}
}

// Stranica letve ispod popisa oznaka kaže koliko je sati izdvojeno iz
// arhive i zašto: susjedna letva iz popisa programa, operater po oznaci,
// a sat bez poznatog razloga samo da je uređaj bio u kvaru. Letva bez
// izdvojenih sati natpisa nema.
func TestNatpisIzdvojenihSati(t *testing.T) {
	p, _, repo := postavaOznake(t, &kvaroviSPamcenjem{})
	ctx := context.Background()
	pocetak := time.Now().Add(-72 * time.Hour).Truncate(time.Hour)
	sat := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	arh := arhivaBrojki(t, []nizBrojki{{letva: "donji-brod", izvor: "hv-uzivo-kvar", velicina: "vodostaj", vrsta: "satni"}},
		fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 1), (1, %d, 1), (1, %d, 1), (1, %d, 1)`,
			sat(0).Unix(), sat(1).Unix(), sat(10).Unix(), sat(20).Unix()))
	p.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	stablo := t.TempDir()
	do := sat(1)
	if err := arhiva.PisiKvarovePrograma(stablo, []arhiva.KvarPrograma{{Letva: "donji-brod", Izvor: "hv-uzivo", Velicina: "vodostaj",
		Od: sat(0), Do: &do, Napomena: arhiva.NapomenaSusjeda + "srednji-brod", Razlog: arhiva.RazlogSusjed}}); err != nil {
		t.Fatal(err)
	}
	p.h.SetStabloArhive(func() string { return stablo })
	k := models.KvarUredjaja{Letva: "donji-brod", Od: sat(10), Oznacio: "Ana Anić"}
	if err := repo.Oznaci(ctx, &k, sat(10)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Zatvori(ctx, k.ID, "Ana Anić", "aanic", sat(11)); err != nil {
		t.Fatal(err)
	}
	stranica := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+p.donji.ID.String(), nil, false).Body.String()
	if !strings.Contains(stranica, "data-izdvojeni-sati") {
		t.Fatal("stranica nema natpis o izdvojenim satima")
	}
	prije := -1
	for _, dio := range []string{
		"Iz arhive je izdvojen 1 sat, " + satOznake(sat(20)) + ": mjerni uređaj je bio u kvaru." + nijeObrisan,
		"Iz arhive je izdvojen 1 sat, " + satOznake(sat(10)) + ": kvar je označio operater." + nijeObrisan,
		"Iz arhive su izdvojena 2 sata, od " + satOznake(sat(0)) + " do " + satOznake(sat(1)) + ": kvar je potvrdila susjedna letva Srednji Brod." + nisuObrisani,
	} {
		i := strings.Index(stranica, dio)
		if i <= prije {
			t.Errorf("stranica nema %q iza prethodnog retka", dio)
		}
		prije = i
	}
	if s := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+p.srednji.ID.String(), nil, false).Body.String(); strings.Contains(s, "data-izdvojeni-sati") {
		t.Error("letva bez izdvojenih sati ima natpis")
	}
}

// Popis programa za natpis daje samo retke vodostaja letve koji sežu u
// zadnjih 30 dana, a arhiva samo izdvojene sate iz tih 30 dana: sat star
// 31 dan ne ulazi u natpis.
func TestIzdvojeniSatiZadnjih30Dana(t *testing.T) {
	sada := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	staro, novo := sada.AddDate(0, 0, -31), sada.AddDate(0, 0, -1)
	davno := staro.Add(time.Hour)
	popis := []arhiva.KvarPrograma{
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: staro, Do: &davno, Razlog: arhiva.RazlogSusjed},
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "protok", Od: novo, Razlog: arhiva.RazlogSusjed},
		{Letva: "druga", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: novo, Razlog: arhiva.RazlogSusjed},
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: novo, Razlog: arhiva.RazlogSusjed},
	}
	if r := retciLetve(popis, "proba", sada.AddDate(0, 0, -30)); len(r) != 1 || !r[0].Od.Equal(novo) {
		t.Errorf("retci letve %+v, želim samo vodostaj iz zadnjih 30 dana", r)
	}
	arh := arhivaBrojki(t, []nizBrojki{{letva: "proba", izvor: "hv-uzivo-kvar", velicina: "vodostaj", vrsta: "satni"},
		{letva: "proba", izvor: "hv-uzivo-kvar", velicina: "vodostaj", vrsta: "jutarnji"}},
		fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 1), (1, %d, 1), (2, %d, 1)`,
			staro.Unix(), novo.Add(-20*time.Minute).Unix(), novo.Add(3*time.Hour).Unix()))
	h := &ReadingsHandler{}
	h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	want := []string{"Iz arhive je izdvojen 1 sat, " + satOznake(novo) + ": mjerni uređaj je bio u kvaru." + nijeObrisan}
	if g := h.izdvojeniSati(context.Background(), &models.Station{Code: "proba"}, nil, models.CekanjeRucnog{}, sada); !slices.Equal(g, want) {
		t.Errorf("natpis %q, želim %q", g, want)
	}
}
