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

// izdvojena su izdvojena očitanja izvora hv-uzivo u zadanim vremenima.
func izdvojena(kad ...time.Time) []repository.IzdvojenoOcitanje {
	out := make([]repository.IzdvojenoOcitanje, len(kad))
	for i, k := range kad {
		out[i] = repository.IzdvojenoOcitanje{Izvor: "hv-uzivo", Vrijeme: k, Vrijednost: 1}
	}
	return out
}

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
	r := razdoblja(izdvojena(sat(5), sat(6), sat(8), sat(10), sat(11), sat(12), sat(13), sat(15), sat(19), sat(20), sat(21)), razlozi, skrivanje{})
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

// Izdvojeno ručno očitanje i preračunato ručno imaju svoj razlog, i kad
// sat drži oznaka kvara uređaja ili kad popisa nema, jer ne govore o
// mjernom uređaju (nalaz pregleda #1123). Dojava uređaja u istom satu
// zadržava razlog oznake.
func TestRazlogIzdvojenogRucnog(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC) }
	razlozi := []razlogKvara{{od: sat(10), do: sat(10), tekst: "kvar je označio operater"}}
	ocitanja := []repository.IzdvojenoOcitanje{
		{Izvor: "cop-rucno", Vrijeme: sat(7), Vrijednost: 1},
		{Izvor: "hv-uzivo", Vrijeme: sat(10), Vrijednost: 1},
		{Izvor: "cop-rucno", Vrijeme: sat(10), Vrijednost: 1},
		{Izvor: arhiva.IzvorPreracunaRucnog, Vrijeme: sat(12), Vrijednost: 1},
	}
	want := []string{
		"Iz arhive je izdvojen 1 sat, 15. 12. u 13 h: " + razlogRucnog + "." + nijeObrisan,
		"Iz arhive je izdvojen 1 sat, 15. 12. u 11 h: " + razlogRucnog + "." + nijeObrisan,
		"Iz arhive je izdvojen 1 sat, 15. 12. u 11 h: kvar je označio operater." + nijeObrisan,
	}
	if g := natpisiIzdvojenih(razdoblja(ocitanja, razlozi, skrivanje{})); !slices.Equal(g, want) {
		t.Errorf("natpis:\n%s\nželim:\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
	if g := natpisiIzdvojenih(razdoblja(ocitanja[:1], nil, skrivanje{})); len(g) != 1 || !strings.Contains(g[0], razlogRucnog) {
		t.Errorf("bez popisa: %v", g)
	}
}

// Operater je oznaku obrisao kao pogrešnu, a popis programa i arhiva to
// doznaju tek iduće noći. Sati te oznake se ne pokazuju, osim kad za njih
// postoji drugi razlog. Redak oznake koja još postoji ne skriva ništa, ni
// kad je prenesen na drugi niz i počne kasnije od oznake.
func TestObrisanaOznakaNijeUNatpisu(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC) }
	sada := sat(23)
	do := sat(14)
	popis := []arhiva.KvarPrograma{
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(10), Do: &do, Razlog: arhiva.RazlogOznaka},
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(18), Razlog: arhiva.RazlogOznaka},
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(20), Razlog: arhiva.RazlogSusjed},
		// redak žive oznake prenesen na drugi niz počne kasnije od oznake
		{Letva: "proba", Izvor: "letva-hv", Velicina: "vodostaj", Od: sat(19), Razlog: arhiva.RazlogOznaka},
	}
	zive := []models.KvarUredjaja{{ID: "o2", Od: sat(18).Add(20 * time.Second)}}
	obrisane, drugi := obrisaneOznake(popis, zive, sada)
	if len(obrisane) != 1 || !obrisane[0].od.Equal(sat(10)) || len(drugi) != 3 {
		t.Fatalf("obrisane oznake %+v, želim samo onu od 10 h; drugi retci %+v", obrisane, drugi)
	}
	razlozi := append(razloziOznaka(zive, sada), razlogKvara{od: sat(12), do: sat(12), tekst: "kvar je potvrdila susjedna letva Gornji Brod"})
	r := razdoblja(izdvojena(sat(10), sat(11), sat(12), sat(13), sat(18)), razlozi, skrivanje{obrisane: obrisane, drugi: drugi})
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
	if g := h.izdvojeniSati(ctx, st, nil, true, models.CekanjeRucnog{}, sada); g != nil {
		t.Errorf("bez arhive: %v", g)
	}
	kvarna := arhivaBrojki(t, nil, "DROP TABLE ocitanja")
	h.SetArhiva(func() *repository.ArhivaRepository { return kvarna })
	if g := h.izdvojeniSati(ctx, st, nil, true, models.CekanjeRucnog{}, sada); g != nil {
		t.Errorf("arhiva bez očitanja: %v", g)
	}
	prazna := arhivaBrojki(t, nil)
	h.SetArhiva(func() *repository.ArhivaRepository { return prazna })
	if g := h.izdvojeniSati(ctx, st, nil, true, models.CekanjeRucnog{}, sada); g != nil {
		t.Errorf("bez izdvojenih sati: %v", g)
	}

	if r := razloziOznaka([]models.KvarUredjaja{{ID: "o1", Od: sada.Add(-time.Hour)}}, sada); len(r) != 1 || !r[0].do.Equal(sada) {
		t.Errorf("oznaka koja traje vrijedi do sada: %+v", r)
	}
	if p, err := h.popisPrograma(); p != nil || err != nil {
		t.Errorf("popis bez stabla: %v, %v", p, err)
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
	popis, err := h.popisPrograma()
	if err != nil {
		t.Fatal(err)
	}
	if r := h.razloziSusjeda(ctx, retciLetve(popis, "proba", sada.AddDate(0, 0, -30)), sada); len(r) != 0 {
		t.Errorf("susjed kojeg nema u registru dao je razlog: %+v", r)
	}
	if err := os.WriteFile(filepath.Join(stablo, "kvarovi-programa.csv"), []byte("letva;izvor\nproba;hv-uzivo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, err := h.popisPrograma(); p != nil || err == nil {
		t.Errorf("pokvaren popis: %v, %v", p, err)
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
	if g := h.izdvojeniSati(context.Background(), &models.Station{Code: "proba"}, nil, true, models.CekanjeRucnog{}, sada); !slices.Equal(g, want) {
		t.Errorf("natpis %q, želim %q", g, want)
	}
}

// Sat obrisane oznake koji drži i drugi redak popisa programa (susjed bez
// napomene, susjed kojeg nema u registru) ili ručnog popisa ostaje u
// natpisu, s razlogom da je uređaj bio u kvaru. Redak ručnog popisa drži
// samo svoj izvor i vrijednosti u svom rasponu. Nalaz pregleda #1111.
func TestObrisanaOznakaIDrugiRetci(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC) }
	sada := sat(23)
	do, do11, do13 := sat(16), sat(11), sat(13)
	popis := []arhiva.KvarPrograma{
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(10), Do: &do, Razlog: arhiva.RazlogOznaka},
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(11), Do: &do11, Razlog: arhiva.RazlogSusjed},
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(13), Do: &do13, Napomena: arhiva.NapomenaSusjeda + "nema-ga", Razlog: arhiva.RazlogSusjed},
	}
	stablo := t.TempDir()
	if err := os.WriteFile(filepath.Join(stablo, "kvarovi.csv"), []byte("letva;izvor;velicina;od;do;najmanje;najvise;napomena\n"+
		"proba;letva-hv;vodostaj;2026-12-15 13:00;2026-12-15 15:00;300;400;nasjelo\n"+
		"druga;hv-uzivo;vodostaj;2026-12-15 10:00;2026-12-15 16:00;;;druga letva\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	arh := arhivaBrojki(t, []nizBrojki{{letva: "proba", izvor: "hv-uzivo-kvar", velicina: "vodostaj", vrsta: "satni"},
		{letva: "proba", izvor: "letva-hv-kvar", velicina: "vodostaj", vrsta: "satni"}},
		fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 1), (1, %d, 1), (1, %d, 1), (2, %d, 350), (2, %d, 500), (1, %d, 1)`,
			sat(10).Unix(), sat(11).Unix(), sat(12).Unix(), sat(14).Unix(), sat(15).Unix(), sat(13).Unix()))
	h := &ReadingsHandler{}
	h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	h.SetStabloArhive(func() string { return stablo })
	if err := arhiva.PisiKvarovePrograma(stablo, popis); err != nil {
		t.Fatal(err)
	}
	// 10 i 12 h drži samo obrisana oznaka, a 15 h ručni redak ne drži
	// (vrijednost izvan raspona, sat izvan retka)
	want := []string{
		"Iz arhive su izdvojena 2 sata, od " + satOznake(sat(13)) + " do " + satOznake(sat(14)) + ": mjerni uređaj je bio u kvaru." + nisuObrisani,
		"Iz arhive je izdvojen 1 sat, " + satOznake(sat(11)) + ": mjerni uređaj je bio u kvaru." + nijeObrisan,
	}
	if g := h.izdvojeniSati(context.Background(), &models.Station{Code: "proba"}, nil, true, models.CekanjeRucnog{}, sada); !slices.Equal(g, want) {
		t.Errorf("natpis:\n%s\nželim:\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
	// Pokvaren ručni popis ne daje retke, pa se ne zna koji sat drži samo
	// obrisana oznaka: ne skriva se ništa. Nalaz pregleda #1117.
	if err := os.WriteFile(filepath.Join(stablo, "kvarovi.csv"), []byte("letva;izvor\nproba;letva-hv\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, err := h.rucniPopis(); p != nil || err == nil {
		t.Errorf("pokvaren ručni popis: %v, %v", p, err)
	}
	want = []string{"Iz arhive je izdvojeno 6 sati, od " + satOznake(sat(10)) + " do " + satOznake(sat(15)) + ": mjerni uređaj je bio u kvaru." + nisuObrisani}
	if g := h.izdvojeniSati(context.Background(), &models.Station{Code: "proba"}, nil, true, models.CekanjeRucnog{}, sada); !slices.Equal(g, want) {
		t.Errorf("uz pokvaren ručni popis:\n%s\nželim:\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
}

// Obrisana oznaka koja se preklapa sa živom ostaje obrisana: redak pripada
// samo oznaci koja ga drži cijelog, a preneseni redak smije završiti
// najviše minutu nakon nje. Oznaka koja završi u satu koji se pri prelasku
// na zimsko vrijeme ponavlja drži svoj redak i kad ga popis pročita sat
// kasnije. Nalaz pregleda #1117.
func TestObrisanaOznakaPreklapaZivu(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC) }
	sada := sat(23)
	red := func(izvor string, od time.Time, do *time.Time) arhiva.KvarPrograma {
		return arhiva.KvarPrograma{Letva: "proba", Izvor: izvor, Velicina: "vodostaj", Od: od, Do: do, Razlog: arhiva.RazlogOznaka}.KaoUPopisu()
	}
	do14, do20 := sat(14), sat(20)
	zive := []models.KvarUredjaja{{ID: "o2", Od: sat(12), Do: &do20}}
	obrisane, drugi := obrisaneOznake([]arhiva.KvarPrograma{red("hv-uzivo", sat(10), &do14), red("hv-uzivo", sat(12), &do20)}, zive, sada)
	if len(obrisane) != 1 || !obrisane[0].od.Equal(sat(10)) || len(drugi) != 1 || !drugi[0].Od.Equal(sat(12)) {
		t.Errorf("obrisane %+v, drugi %+v; želim obrisanu od 10 h i živu od 12 h", obrisane, drugi)
	}
	minutKasnije, dvijeKasnije := sat(20).Add(time.Minute), sat(20).Add(2*time.Minute)
	if k := red("letva-hv", sat(13), &minutKasnije); !drziRedak(zive[0], k, *k.Do, sada) {
		t.Error("preneseni redak do minute nakon oznake ne pripada oznaci")
	}
	if k := red("letva-hv", sat(13), &dvijeKasnije); drziRedak(zive[0], k, *k.Do, sada) {
		t.Error("redak dvije minute dulji od oznake pripada oznaci")
	}

	pocetak, ponovljeni := time.Date(2026, 10, 24, 22, 0, 0, 0, time.UTC), time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC) // 2:30 po ljetnom vremenu
	k := red("hv-uzivo", pocetak, &ponovljeni)
	if k.Do.Equal(ponovljeni) {
		t.Fatalf("popis čita ponovljeni sat kao %v, test ne provjerava ništa", k.Do)
	}
	if o, _ := obrisaneOznake([]arhiva.KvarPrograma{k}, []models.KvarUredjaja{{ID: "o3", Od: pocetak, Do: &ponovljeni}}, sada); len(o) != 0 {
		t.Errorf("oznaka koja završi u ponovljenom satu ne drži svoj redak: %+v", o)
	}
}

// Oznaka do 11:50 drži očitanje u 11:45, iako se ono prikazuje kao sat u
// 12 h, a ne drži očitanje u 11:55. Dva očitanja istog sata broje se kao
// jedan sat. Isto vrijedi i za obrisanu oznaku. Nalaz pregleda #1111.
func TestRazlogPoStvarnomVremenu(t *testing.T) {
	sat := func(h, m int) time.Time { return time.Date(2026, 12, 15, h, m, 0, 0, time.UTC) }
	oznaka := []razlogKvara{{od: sat(9, 50), do: sat(11, 50), tekst: "kvar je označio operater"}}
	ocitanja := izdvojena(sat(10, 45), sat(11, 45), sat(11, 55))
	ocitanja = append(ocitanja, repository.IzdvojenoOcitanje{Izvor: "letva-hv", Vrijeme: sat(11, 40), Vrijednost: 1})
	slices.SortFunc(ocitanja, func(a, b repository.IzdvojenoOcitanje) int { return a.Vrijeme.Compare(b.Vrijeme) })
	r := razdoblja(ocitanja, oznaka, skrivanje{})
	if len(r) != 2 || r[0].tekst != oznaka[0].tekst || r[0].sati != 2 || !r[0].od.Equal(sat(11, 0)) || !r[0].do.Equal(sat(12, 0)) ||
		r[1].tekst != razlogUredjaja || r[1].sati != 1 || !r[1].od.Equal(sat(12, 0)) {
		t.Errorf("razdoblja %+v", r)
	}
	r = razdoblja(ocitanja, nil, skrivanje{obrisane: []razlogKvara{{od: sat(9, 50), do: sat(11, 50)}}})
	if len(r) != 1 || r[0].sati != 1 || !r[0].od.Equal(sat(12, 0)) {
		t.Errorf("uz obrisanu oznaku ostaje samo očitanje u 11:55: %+v", r)
	}
}

// Kad se oznake ne daju pročitati, nijedan sat se ne skriva: redak ručne
// oznake ne izgleda kao obrisan. Nalaz pregleda #1111.
func TestBezOznakaNistaSeNeSkriva(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC) }
	do := sat(12)
	stablo := t.TempDir()
	if err := arhiva.PisiKvarovePrograma(stablo, []arhiva.KvarPrograma{
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(10), Do: &do, Razlog: arhiva.RazlogOznaka}}); err != nil {
		t.Fatal(err)
	}
	arh := arhivaBrojki(t, []nizBrojki{{letva: "proba", izvor: "hv-uzivo-kvar", velicina: "vodostaj", vrsta: "satni"}},
		fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 1)`, sat(11).Unix()))
	h := &ReadingsHandler{}
	h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	h.SetStabloArhive(func() string { return stablo })
	st := &models.Station{Code: "proba"}
	if g := h.izdvojeniSati(context.Background(), st, nil, true, models.CekanjeRucnog{}, sat(23)); len(g) != 0 {
		t.Errorf("uz pročitane oznake sat obrisane oznake se vidi: %v", g)
	}
	want := []string{"Iz arhive je izdvojen 1 sat, " + satOznake(sat(11)) + ": mjerni uređaj je bio u kvaru." + nijeObrisan}
	if g := h.izdvojeniSati(context.Background(), st, nil, false, models.CekanjeRucnog{}, sat(23)); !slices.Equal(g, want) {
		t.Errorf("bez oznaka natpis %q, želim %q", g, want)
	}
	if o, procitane := h.procitaneOznake(context.Background(), st); o != nil || procitane {
		t.Error("oznake bez repozitorija su pročitane")
	}
}

// Skok i obrisano očitanje iz popisa programa imaju svoj razlog. Uz obrisano
// ne piše da sat nije obrisan, ni za jedan sat ni za više njih; uz skok i
// dalje piše, jer je očitanje u programu ostalo. Redak bez kraja vrijedi do
// sada.
func TestNatpisSkokaIObrisanog(t *testing.T) {
	pocetak := time.Now().Add(-72 * time.Hour).Truncate(time.Hour).UTC()
	sat := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	upis := ""
	for _, h := range []int{0, 10, 11, 12, 20, 21} {
		upis += fmt.Sprintf("INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 1);", sat(h).Unix())
	}
	arh := arhivaBrojki(t, []nizBrojki{{letva: "proba", izvor: "hv-uzivo-kvar", velicina: "vodostaj", vrsta: "satni"}}, upis)
	redak := func(od, do int, razlog string) arhiva.KvarPrograma {
		kraj := sat(do)
		return arhiva.KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(od), Do: &kraj, Razlog: razlog}
	}
	stablo := t.TempDir()
	traje := redak(20, 20, arhiva.RazlogSkok)
	traje.Do = nil
	if err := arhiva.PisiKvarovePrograma(stablo, []arhiva.KvarPrograma{redak(0, 0, arhiva.RazlogObrisano), redak(10, 12, arhiva.RazlogObrisano), traje}); err != nil {
		t.Fatal(err)
	}
	h := &ReadingsHandler{}
	h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	h.SetStabloArhive(func() string { return stablo })
	od := func(a, b int) string { return "od " + satOznake(sat(a)) + " do " + satOznake(sat(b)) }
	want := []string{
		"Iz arhive su izdvojena 2 sata, " + od(20, 21) + ": vrijednost uređaja naglo je odskočila, previsoka je za ovu letvu ili čeka da je potvrdi iduće očitanje." + nisuObrisani,
		"Iz arhive su izdvojena 3 sata, " + od(10, 12) + ": očitanje je u programu obrisano, ostalo bez vodostaja ili označeno kao nepouzdano. Prognoza iz njih ne uči.",
		"Iz arhive je izdvojen 1 sat, " + satOznake(sat(0)) + ": očitanje je u programu obrisano, ostalo bez vodostaja ili označeno kao nepouzdano. Prognoza iz njega ne uči.",
	}
	if g := h.izdvojeniSati(context.Background(), &models.Station{Code: "proba"}, nil, true, models.CekanjeRucnog{}, time.Now()); !slices.Equal(g, want) {
		t.Errorf("natpis:\n%s\nželim:\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
}
