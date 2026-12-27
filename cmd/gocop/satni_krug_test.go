package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/javnivodostaji"
	"gocop/internal/ledger"
	"gocop/internal/oborine"
	"gocop/internal/peers"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/ulogecvora"
)

// okolinaKruga je čvor s glavnom bazom, bazom prognoza i lažnim stranim
// prognozama; izdaje kaže ima li čvor ulogu izdavanja
func okolinaKruga(t *testing.T, izdaje bool) (*satniKrug, *javnivodostaji.Uvoznik) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gocop.db")
	baza, err := db.BazaIzPredloska(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "pperic-thinkpad")
	cvor, err := peers.LoadNode(dbPath, "pperic-thinkpad", "Probni", "test")
	if err != nil {
		t.Fatal(err)
	}
	mreza, err := peers.NewService(baza, rec, cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ulogecvora.Prijavi(mreza); err != nil { // kao main.go pri pokretanju
		t.Fatal(err)
	}
	if err := ulogecvora.Postavi(context.Background(), mreza, ulogecvora.Uloge{Izdaje: izdaje}); err != nil {
		t.Fatal(err)
	}
	pb, err := prognoza.Otvori(filepath.Join(dir, "prognoze.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pb.Close() })
	praznaArhiva, err := sql.Open("sqlite", filepath.Join(dir, "vodostaji.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { praznaArhiva.Close() })
	uvoznik := javnivodostaji.NoviUvoznik(repository.NewJavniSpremiste(baza, repository.NewReadingRepository(baza, rec)), t.Logf)
	k := &satniKrug{
		uvoznik: uvoznik, mreza: mreza, baza: baza, prognoze: pb,
		osvjezivac: &prognoza.Osvjezivac{Baza: pb, Ocitanja: baza, Arhiva: praznaArhiva, Najdalje: 96, Model: prognoza.ModelLanac, Cvor: "Probni"},
		objavi:     func(context.Context, *prognoza.Ishod) error { t.Error("objava bez izračuna"); return nil },
	}
	return k, uvoznik
}

// lazneStranePrognoze zamijene dohvate s interneta; vraća koliko je puta
// koji pozvan
func lazneStranePrognoze(t *testing.T) *[3]int {
	t.Helper()
	stari := [3]func(context.Context, *http.Client) ([]prognoza.Letva, error){dohvatiMadjarsku, dohvatiAustrijsku, dohvatiSrpsku}
	t.Cleanup(func() { dohvatiMadjarsku, dohvatiAustrijsku, dohvatiSrpsku = stari[0], stari[1], stari[2] })
	var pozvano [3]int
	// isto izdanje pri svakom dohvatu, i kad između dva kruga prođe puni sat
	izdano := time.Now()
	sutra := izdano.UTC().Truncate(time.Hour).Add(24 * time.Hour)
	dohvatiMadjarsku = func(context.Context, *http.Client) ([]prognoza.Letva, error) {
		pozvano[0]++
		return []prognoza.Letva{
			{Naziv: "Zalabér", Izdano: izdano, Dani: []prognoza.Dan{{Kad: sutra, Cm: 312}, {Kad: sutra.Add(24 * time.Hour), Cm: 320}}},
			{Naziv: "Nepoznata letva", Izdano: izdano, Dani: []prognoza.Dan{{Kad: sutra, Cm: 1}}},
		}, nil
	}
	dohvatiAustrijsku = func(context.Context, *http.Client) ([]prognoza.Letva, error) {
		pozvano[1]++
		return nil, errors.New("noel.gv.at ne odgovara")
	}
	dohvatiSrpsku = func(context.Context, *http.Client) ([]prognoza.Letva, error) {
		pozvano[2]++
		return []prognoza.Letva{{Naziv: "SENTA", Izdano: izdano, Dani: []prognoza.Dan{{Kad: sutra, Cm: 205}}}}, nil
	}
	return &pozvano
}

// Čvor koji prognozu ne izdaje ne dohvaća ni tuđe prognoze ni kišu, ništa
// ne računa: izdanje mu stiže razmjenom
func TestSatniKrugCvorKojiNeIzdaje(t *testing.T) {
	k, uvoznik := okolinaKruga(t, false)
	pozvano := lazneStranePrognoze(t)
	k.vrti(context.Background())
	if *pozvano != [3]int{} {
		t.Errorf("dohvati: %v", *pozvano)
	}
	if r := uvoznik.Napredak().Redci; len(r) != 1 || r[0] != "prognozu izdaje drugo računalo; izdanje stiže razmjenom" {
		t.Errorf("redci: %q", r)
	}
}

// Čvor koji izdaje: tri strane prognoze redom (greška jedne ne zaustavlja
// ostale), zapisuju se samo nove vrijednosti (i postaje kojih nemamo, kao
// „strana-naziv”), pa izračun; bez podataka u arhivi izračun javlja grešku i
// ništa se ne objavljuje
func TestSatniKrugCvorKojiIzdaje(t *testing.T) {
	k, uvoznik := okolinaKruga(t, true)
	pozvano := lazneStranePrognoze(t)
	k.vrti(context.Background())
	if *pozvano != [3]int{1, 1, 1} {
		t.Errorf("dohvati: %v", *pozvano)
	}
	redci := uvoznik.Napredak().Redci
	zelim := []string{
		"mađarska prognoza (hydroinfo.hu)",
		prognoza.Podrijetlo + ": 2 letve, 3 nove vrijednosti", // Zalabér dva dana i jedna strana letva
		"austrijska prognoza (noel.gv.at)",
		prognoza.PodrijetloNOEL + ": noel.gv.at ne odgovara",
		"srpska prognoza (hidmet.gov.rs)",
		prognoza.PodrijetloHidmet + ": 1 letva, 1 nova vrijednost",
		"izračun prognoze",
	}
	if len(redci) != len(zelim)+1 {
		t.Fatalf("redci: %q", redci)
	}
	for i, z := range zelim {
		if redci[i] != z {
			t.Errorf("redak %d: %q, želim %q", i, redci[i], z)
		}
	}
	if !strings.HasPrefix(redci[len(zelim)], "prognoza: ") {
		t.Errorf("izračun bez arhive: %q", redci[len(zelim)])
	}
	// drugi krug: iste vrijednosti nisu nove
	k.vrti(context.Background())
	redci = uvoznik.Napredak().Redci
	nadji := func(pocetak string) string {
		for i := len(redci) - 1; i >= 0; i-- {
			if strings.HasPrefix(redci[i], pocetak) {
				return redci[i]
			}
		}
		return ""
	}
	if r := nadji(prognoza.Podrijetlo + ":"); r != prognoza.Podrijetlo+": 2 letve, 0 novih vrijednosti" {
		t.Errorf("drugi krug, mađarska: %q", r)
	}
	if r := nadji(prognoza.PodrijetloHidmet + ":"); r != prognoza.PodrijetloHidmet+": 1 letva, 0 novih vrijednosti" {
		t.Errorf("drugi krug, srpska: %q", r)
	}
}

// Dnevnik kruga kaže koji dnevni ciljevi nemaju dnevnu prognozu i zašto,
// otvorena upozorenja izdanja, napomene uzvodnog ispravka i lažnog skoka; cilj kojem je
// rezerva računala i ostale napomene se ne javljaju.
func TestSatniKrugJavljaUpozorenja(t *testing.T) {
	k, uvoznik := okolinaKruga(t, true)
	sada := int64(497635)
	ishod := &prognoza.Ishod{Sada: sada,
		Dnevne: []prognoza.DnevnaIzdana{{Letva: "gornja", Dan: 1}},
		BezDnevne: map[string]error{
			"donja":   &prognoza.NepotpuniDani{Letva: "donja", Fali: []string{"srednja"}},
			"cetvrta": errors.New("cetvrta: nema arhive"),
			"gornja":  errors.New("gornja: glavni model nije naučen"), // rezerva je računala
		},
		Upozorenja: []prognoza.Upozorenje{
			{Vrsta: prognoza.VrstaUlaz, Tezina: prognoza.TezinaUpozorenje, Letva: "srednja",
				Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: -1, Dnevno: true}}},
			{Vrsta: prognoza.VrstaBezPrognoze, Tezina: prognoza.TezinaNapomena, Letva: "ustava", Opis: "nema ulaza"},
			{Vrsta: prognoza.VrstaUzvodno, Tezina: prognoza.TezinaNapomena, Letva: "gornja",
				Opis: "nema mjerenja za 22. 10. u 17 h (prije 24 sata); dnevna prognoza Dunava od 4. dana ispravlja se samo prema letvi srednja"},
			{Vrsta: prognoza.VrstaSkok, Tezina: prognoza.TezinaNapomena, Letva: "donja",
				Opis: "prognoza ne uzima 830 cm (24. 10. u 21 h): odskočilo je od −123 cm, a iduće očitanje vratilo se na −121 cm"},
		}}
	javiUpozorenja(k.uvoznik, ishod)
	zelim := []string{
		"bez dnevne prognoze cetvrta: nema arhive",
		"bez dnevne prognoze donja: nepotpuna zadnja četiri dana na [srednja]",
		"upozorenje: ulaz srednja; upitno: donja dnevna",
		"napomena: uzvodno gornja; nema mjerenja za 22. 10. u 17 h (prije 24 sata); dnevna prognoza Dunava od 4. dana ispravlja se samo prema letvi srednja",
		"napomena: skok donja; prognoza ne uzima 830 cm (24. 10. u 21 h): odskočilo je od −123 cm, a iduće očitanje vratilo se na −121 cm",
	}
	if r := uvoznik.Napredak().Redci; strings.Join(r, "\n") != strings.Join(zelim, "\n") {
		t.Errorf("redci:\n%s\nželim:\n%s", strings.Join(r, "\n"), strings.Join(zelim, "\n"))
	}
}

// Svaka strana prognoza dobiva vlastiti rok koji ne prelazi trećinu minute i
// zatvara se odmah poslije izvora, pa kontekst prethodnog izvora više nije živ
// kad počne idući.
func TestSatniKrugSvakaStranaImaSvojRok(t *testing.T) {
	k, _ := okolinaKruga(t, true)
	stari := [3]func(context.Context, *http.Client) ([]prognoza.Letva, error){dohvatiMadjarsku, dohvatiAustrijsku, dohvatiSrpsku}
	t.Cleanup(func() { dohvatiMadjarsku, dohvatiAustrijsku, dohvatiSrpsku = stari[0], stari[1], stari[2] })

	var ctxovi [3]context.Context
	var rokovi [3]time.Duration
	snimi := func(i int) func(context.Context, *http.Client) ([]prognoza.Letva, error) {
		return func(ctx context.Context, _ *http.Client) ([]prognoza.Letva, error) {
			if i > 0 && ctxovi[i-1].Err() == nil {
				t.Errorf("izvor %d: rok prethodnog izvora još nije zatvoren", i)
			}
			d, ok := ctx.Deadline()
			if !ok {
				t.Errorf("izvor %d: nema roka", i)
			} else {
				rokovi[i] = time.Until(d)
			}
			ctxovi[i] = ctx
			return nil, nil
		}
	}
	dohvatiMadjarsku = snimi(0)
	dohvatiAustrijsku = snimi(1)
	dohvatiSrpsku = snimi(2)

	k.vrti(context.Background())

	for i, r := range rokovi {
		if r <= 0 || r > 21*time.Second {
			t.Errorf("izvor %d: rok %v, želim najviše 20 s", i, r)
		}
	}
	if ctxovi[2] == nil || ctxovi[2].Err() == nil {
		t.Error("rok zadnjeg izvora ostao je otvoren poslije kruga")
	}
}

// Kad prva strana prognoza probije svoj rok, drugi i treći izvor dobivaju svjež
// rok i uredno se pročitaju i zapišu, a krug pritom odradi i oborine.
func TestSatniKrugSporaPrvaNeGusiOstale(t *testing.T) {
	k, uvoznik := okolinaKruga(t, true)
	k.rokStrane = 30 * time.Millisecond
	ob, err := oborine.Otvori(filepath.Join(t.TempDir(), "oborine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ob.Close() })
	k.oborine = &oborine.Uvoznik{DB: ob, Tocke: func() ([]oborine.Tocka, error) { return nil, nil }}

	stari := [3]func(context.Context, *http.Client) ([]prognoza.Letva, error){dohvatiMadjarsku, dohvatiAustrijsku, dohvatiSrpsku}
	t.Cleanup(func() { dohvatiMadjarsku, dohvatiAustrijsku, dohvatiSrpsku = stari[0], stari[1], stari[2] })

	izdano := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	sutra := izdano.Add(24 * time.Hour)
	var pozvano [3]int
	dohvatiMadjarsku = func(ctx context.Context, _ *http.Client) ([]prognoza.Letva, error) {
		pozvano[0]++
		<-ctx.Done()
		return nil, ctx.Err()
	}
	dohvatiAustrijsku = func(ctx context.Context, _ *http.Client) ([]prognoza.Letva, error) {
		pozvano[1]++
		if err := ctx.Err(); err != nil {
			t.Errorf("drugi izvor dobio je istekao rok: %v", err)
			return nil, err
		}
		return []prognoza.Letva{{Naziv: "Gornja Magla", Izdano: izdano, Dani: []prognoza.Dan{{Kad: sutra, Cm: 145}}}}, nil
	}
	dohvatiSrpsku = func(ctx context.Context, _ *http.Client) ([]prognoza.Letva, error) {
		pozvano[2]++
		if err := ctx.Err(); err != nil {
			t.Errorf("treći izvor dobio je istekao rok: %v", err)
			return nil, err
		}
		return []prognoza.Letva{{Naziv: "Donji Ključ", Izdano: izdano, Dani: []prognoza.Dan{{Kad: sutra, Cm: 218}}}}, nil
	}

	pocetak := time.Now()
	k.vrti(context.Background())
	if proteklo := time.Since(pocetak); proteklo > 2*time.Second {
		t.Errorf("krug je trajao predugo (%v)", proteklo)
	}
	if pozvano != [3]int{1, 1, 1} {
		t.Fatalf("pozivi izvora: %v", pozvano)
	}
	redci := strings.Join(uvoznik.Napredak().Redci, "\n")
	for _, z := range []string{
		prognoza.Podrijetlo + ": context deadline exceeded",
		prognoza.PodrijetloNOEL + ": 1 letva, 1 nova vrijednost",
		prognoza.PodrijetloHidmet + ": 1 letva, 1 nova vrijednost",
	} {
		if !strings.Contains(redci, z) {
			t.Errorf("u retcima kruga nedostaje %q:\n%s", z, redci)
		}
	}
}
