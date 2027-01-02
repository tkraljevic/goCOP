package prognoza

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// arhivaDnevnogGlavnog je arhiva s dnevnim nizovima cilja „donja”, uzvodne
// „gornja”, pritoke i kišomjera međusliva B, dovoljno duga za model iz programa.
func arhivaDnevnogGlavnog(t *testing.T) *sql.DB {
	t.Helper()
	arhiva, _ := arhivaUDatoteci(t)
	pritoka := func(d int64) float64 { return 120 + 50*math.Sin(float64(d)/5.3) }
	upisiDnevne(t, arhiva, "gornja", "vodostaj", 4500, valIzmisljeni)
	upisiDnevne(t, arhiva, "pritoka", "vodostaj", 4500, pritoka)
	upisiDnevne(t, arhiva, "donja", "vodostaj", 4500, func(d int64) float64 { return valIzmisljeni(d-2) + 0.4*pritoka(d-1) + 20 })
	upisiDnevne(t, arhiva, "tocka-b", "oborina", 4500, kisaIzmisljena)
	return arhiva
}

var tockeB = []OborinskaTocka{{Code: "tocka-b", Sliv: "B", Tezina: 1}}

// Dnevni blok letve ide od nacrta preko probe do retka u modelu. Proba mjeri
// nove ulaze i sadašnje na istim danima, primjena traži probu i razlog, a
// uklanjanje vraća letvu na program.
func TestNacrtProbaIPrimjenaDnevnogBloka(t *testing.T) {
	bezDnevnePostave(t)
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "donja", Ulazi: []string{"gornja"}, Slivovi: []string{"B"}}})
	arhiva, baza := arhivaDnevnogGlavnog(t), otvoriProbnu(t, "p.db")
	if err := SpremiDnevniNacrt(baza, NacrtDnevnog{Letva: "donja", Blok: DnevniLetve{Ulazi: []string{"donja"}}}); !porukaIma(err, "sama sebi ulaz") {
		t.Errorf("neispravan blok: %v", err)
	}
	if _, err := ProbajDnevniGlavni(arhiva, baza, tockeB, "donja", "08:00"); !porukaIma(err, "nema nacrt dnevnog modela") {
		t.Errorf("proba bez nacrta: %v", err)
	}
	nacrt := NacrtDnevnog{Letva: "donja", Tko: "Iva Proba", Kad: "07:55",
		Blok: DnevniLetve{Ulazi: []string{"gornja", "pritoka"}, Slivovi: []string{"B"}, OdDana: pok(3)}}
	if err := SpremiDnevniNacrt(baza, nacrt); err != nil {
		t.Fatal(err)
	}
	if satni, err := Nacrti(baza); err != nil || len(satni) != 0 {
		t.Errorf("nacrt dnevnog bloka nije nacrt satnog računa: %v, %v", satni, err)
	}
	promjena := PromjenaLetve{Kad: "22. 11. 2026. 17:00", Tko: "Iva Proba", Razlog: "pritoka nosi dio vala"}
	if err := PrimijeniDnevniGlavni(baza, "donja", promjena); !porukaIma(err, "nije proban") {
		t.Errorf("primjena bez probe: %v", err)
	}
	n, err := ProbajDnevniGlavni(arhiva, baza, tockeB, "donja", "08:00")
	if err != nil {
		t.Fatal(err)
	}
	p := n.Proba
	if p == nil || len(p.Dani) != DnevniDosezi || len(p.Prije) != DnevniDosezi || len(p.Razdoblje) != 2 || p.Dani[0].Slucaja == 0 ||
		!slices.Contains(p.Natpisi, NatpisCistiModel) || !slices.Contains(p.Natpisi, NatpisTocnaKisa) || slices.Contains(p.Natpisi, NatpisBezUzvodnog) {
		t.Fatalf("proba: %+v", p)
	}
	// pritoka objašnjava dio vala, pa je s njom prvi dan točniji
	if p.Dani[0].Promasaj >= p.Prije[0].Promasaj {
		t.Errorf("s pritokom mora biti točnije: %.2f prema %.2f", p.Dani[0].Promasaj, p.Prije[0].Promasaj)
	}
	if err := PrimijeniDnevniGlavni(baza, "donja", PromjenaLetve{Razlog: "  "}); !porukaIma(err, "upiši razlog") {
		t.Errorf("primjena bez razloga: %v", err)
	}
	if err := PrimijeniDnevniGlavni(baza, "donja", promjena); err != nil {
		t.Fatal(err)
	}
	zapisi, _, err := ZapisiLetvi(baza)
	z := zapisi["donja"]
	blok, errBlok := z.DnevniBlok()
	if err != nil || errBlok != nil || z.Metoda != MetodaDnevni || !slices.Equal(blok.Ulazi, []string{"gornja", "pritoka"}) || *blok.OdDana != 3 ||
		len(z.Promjene) != 1 || z.Promjene[0].Razlog != "pritoka nosi dio vala" {
		t.Fatalf("redak nakon primjene: %+v, %v %v", z, err, errBlok)
	}
	if nacrti, err := DnevniNacrti(baza); err != nil || len(nacrti) != 0 {
		t.Errorf("nacrt se nakon primjene briše: %v, %v", nacrti, err)
	}
	if c, _ := sadasnjiDnevniCilj("donja"); !slices.Equal(c.Ulazi, []string{"gornja", "pritoka"}) || !DnevniRacunIzZapisa("donja") {
		t.Errorf("primijenjeni blok mora odmah vrijediti: %+v", c)
	}
	if d, _ := DnevnaOdDanaLetve("donja"); d != 3 {
		t.Errorf("dan prijelaza iz primijenjenog bloka: %d", d)
	}
	if err := UkloniDnevniGlavni(baza, "donja", PromjenaLetve{}); !porukaIma(err, "upiši razlog") {
		t.Errorf("uklanjanje bez razloga: %v", err)
	}
	if err := UkloniDnevniGlavni(baza, "donja", promjena); err != nil {
		t.Fatal(err)
	}
	if zapisi, _, err := ZapisiLetvi(baza); err != nil || len(zapisi) != 0 || DnevniRacunIzZapisa("donja") {
		t.Errorf("redak samo s dnevnim blokom nakon uklanjanja nestaje: %v, %v", zapisi, err)
	}
	if err := UkloniDnevniGlavni(baza, "donja", promjena); !porukaIma(err, "nema dnevni model iz zapisa") {
		t.Errorf("uklanjanje bez bloka: %v", err)
	}
}

// Letva glavnog lanca dobiva redak samo s dnevnim blokom, bez zamrzavanja
// satnog računa iz programa; uklanjanje bloka briše redak, a primjena satnog
// računa čuva dnevni blok.
func TestDnevniBlokULetviGlavnogLanca(t *testing.T) {
	bezDnevnePostave(t)
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "donja", Ulazi: []string{"gornja"}, Slivovi: []string{"B"}}})
	tokoviProbe(t, Racun{Letva: "donja", Ulazi: []string{"gornja"}})
	postavi(t, &Velicine, map[string]string{"donja": "vodostaj", "gornja": "vodostaj"})
	postavi(t, &Rezerve, map[string][][]string{})
	arhiva, baza := arhivaDnevnogGlavnog(t), otvoriProbnu(t, "p.db")
	if err := SpremiDnevniNacrt(baza, NacrtDnevnog{Letva: "donja", Blok: DnevniLetve{Ulazi: []string{"gornja", "pritoka"}, Slivovi: []string{"B"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProbajDnevniGlavni(arhiva, baza, tockeB, "donja", "08:00"); err != nil {
		t.Fatal(err)
	}
	promjena := PromjenaLetve{Kad: "17:00", Tko: "Iva Proba", Razlog: "pritoka"}
	if err := PrimijeniDnevniGlavni(baza, "donja", promjena); err != nil {
		t.Fatal(err)
	}
	zapisi, _, err := ZapisiLetvi(baza)
	z := zapisi["donja"]
	glavni, odbijeni, errGlavni := GlavniZapisi(baza, OkvirModela{})
	if err != nil || errGlavni != nil || len(glavni) != 0 || len(odbijeni) != 0 || z.Metoda != MetodaDnevni || len(z.Racun.Ulazi) != 0 || !DnevniRacunIzZapisa("donja") {
		t.Fatalf("redak letve glavnog lanca s dnevnim blokom: %+v, glavni=%v, odbijeni=%v, %v %v", z, glavni, odbijeni, err, errGlavni)
	}
	// primjena satnog računa ne dira dnevni blok i čuva povijest
	satni := glavniZapis("donja", "vodostaj", "gornja")
	if novi := zapisZaGlavnu(satni, zapisi, promjena); string(novi.Dnevni) != string(z.Dnevni) || len(novi.Promjene) != 2 {
		t.Errorf("dnevni blok nakon primjene satnog računa: %s", novi.Dnevni)
	}
	if err := UkloniDnevniGlavni(baza, "donja", promjena); err != nil {
		t.Fatal(err)
	}
	if zapisi, _, err := ZapisiLetvi(baza); err != nil || len(zapisi) != 0 || DnevniRacunIzZapisa("donja") {
		t.Errorf("redak bez satnog računa nakon uklanjanja dnevnog bloka mora nestati: %+v, %v", zapisi, err)
	}
}

// Proba se odbija za letvu koja nije cilj dnevnog modela i kad se arhiva ne da
// pročitati; sadašnji model koji se ne da izmjeriti ostavlja probu bez usporedbe.
func TestProbaDnevnogBlokaRubovi(t *testing.T) {
	bezDnevnePostave(t)
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "donja", Ulazi: []string{"nema-arhive"}}})
	arhiva, baza := arhivaDnevnogGlavnog(t), otvoriProbnu(t, "p.db")
	if err := SpremiDnevniNacrt(baza, NacrtDnevnog{Letva: "donja", Blok: DnevniLetve{Ulazi: []string{"gornja"}}}); err != nil {
		t.Fatal(err)
	}
	n, err := ProbajDnevniGlavni(arhiva, baza, nil, "donja", "08:00")
	if err != nil || len(n.Proba.Dani) != DnevniDosezi || n.Proba.Prije != nil {
		t.Errorf("proba kad se sadašnji model ne da izmjeriti: %+v, %v", n.Proba, err)
	}
	if err := SpremiDnevniNacrt(baza, NacrtDnevnog{Letva: "donja", Blok: DnevniLetve{Ulazi: []string{"bez-niza"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProbajDnevniGlavni(arhiva, baza, nil, "donja", "08:00"); err == nil {
		t.Error("ulaz bez dnevnog niza mora javiti grešku")
	}
	// nacrt letve koja više nije cilj dnevnog modela
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "druga", Ulazi: []string{"gornja"}}})
	if _, err := ProbajDnevniGlavni(arhiva, baza, nil, "donja", "08:00"); !porukaIma(err, "nije cilj dnevnog modela") {
		t.Errorf("letva izvan dnevnog modela: %v", err)
	}
	if err := PrimijeniDnevniGlavni(baza, "donja", PromjenaLetve{Razlog: "proba"}); err == nil {
		t.Error("primjena nacrta bez probe ili izvan modela mora javiti grešku")
	}
	if _, err := baza.Exec(`INSERT INTO model_nacrt (letva, sadrzaj) VALUES ('dnevni:pokvaren', '{nije json')`); err != nil {
		t.Fatal(err)
	}
	if nacrti, err := DnevniNacrti(baza); err != nil || len(nacrti) != 1 {
		t.Errorf("pokvaren redak nacrta se preskače: %v, %v", nacrti, err)
	}
	if err := arhiva.Close(); err != nil {
		t.Fatal(err)
	}
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "donja", Ulazi: []string{"gornja"}}})
	if _, err := ProbajDnevniGlavni(arhiva, baza, nil, "donja", "08:00"); err == nil {
		t.Error("zatvorena arhiva mora javiti grešku")
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	for ime, err := range map[string]error{
		"nacrti":   func() error { _, err := DnevniNacrti(baza); return err }(),
		"proba":    func() error { _, err := ProbajDnevniGlavni(arhiva, baza, nil, "donja", "08:00"); return err }(),
		"primjena": PrimijeniDnevniGlavni(baza, "donja", PromjenaLetve{Razlog: "proba"}),
		"ukloni":   UkloniDnevniGlavni(baza, "donja", PromjenaLetve{Razlog: "proba"}),
		"brisanje": ObrisiDnevniNacrt(baza, "donja"),
		"spremi":   SpremiDnevniNacrt(baza, NacrtDnevnog{Letva: "donja", Blok: DnevniLetve{Ulazi: []string{"gornja"}}}),
	} {
		if err == nil {
			t.Errorf("%s: zatvorena baza mora javiti grešku", ime)
		}
	}
}

// Letvi s ispravkom po uzvodnim letvama proba kaže da on uz druge ulaze prestaje
// vrijediti; uz iste ulaze ne kaže.
func TestNatpisBezUzvodnog(t *testing.T) {
	iz, _ := ciljIzPrograma("batina")
	isti := DnevniCilj{Letva: "batina", Ulazi: slices.Clone(iz.Ulazi), Slivovi: slices.Clone(iz.Slivovi)}
	if slices.Contains(natpisiProbeBloka(nil, isti), NatpisBezUzvodnog) {
		t.Error("isti ulazi ne gase uzvodni ispravak")
	}
	drugi := DnevniCilj{Letva: "batina", Ulazi: []string{"mohacs"}, Slivovi: slices.Clone(iz.Slivovi)}
	if n := natpisiProbeBloka([]string{NatpisTocnaKisa}, drugi); !slices.Contains(n, NatpisBezUzvodnog) || n[0] != NatpisTocnaKisa {
		t.Errorf("drugi ulazi gase uzvodni ispravak: %v", n)
	}
}

// Grane grešaka: nacrt koji se ne da zapisati, tablica nacrta i redaka koja se
// ne da pročitati, arhiva koja se ne da pročitati.
func TestDnevniBlokGreskeCitanjaIPisanja(t *testing.T) {
	bezDnevnePostave(t)
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "donja", Ulazi: []string{"gornja"}}})
	arhiva, baza := arhivaDnevnogGlavnog(t), otvoriProbnu(t, "p.db")
	if err := upisiDnevniNacrt(baza, NacrtDnevnog{Letva: "donja", Blok: DnevniLetve{VisokaVoda: pok(math.NaN())}}); err == nil {
		t.Error("nacrt koji se ne da zapisati mora javiti grešku")
	}
	if err := SpremiDnevniNacrt(baza, NacrtDnevnog{Letva: "donja", Blok: DnevniLetve{Ulazi: []string{"gornja", "pritoka"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProbajDnevniGlavni(arhiva, baza, nil, "donja", "08:00"); err != nil {
		t.Fatal(err)
	}
	// redci modela koji se ne daju pročitati prekidaju primjenu i uklanjanje
	if _, err := baza.Exec(`DROP TABLE model_letve; CREATE TABLE model_letve (a TEXT, b TEXT, c TEXT)`); err != nil {
		t.Fatal(err)
	}
	promjena := PromjenaLetve{Razlog: "proba"}
	if err := PrimijeniDnevniGlavni(baza, "donja", promjena); err == nil {
		t.Error("nečitljivi redci moraju prekinuti primjenu")
	}
	if err := UkloniDnevniGlavni(baza, "donja", promjena); err == nil {
		t.Error("nečitljivi redci moraju prekinuti uklanjanje")
	}
	if n, err := DnevniNacrti(baza); err != nil || n["donja"].Proba == nil {
		t.Errorf("nacrt nakon neuspjele primjene ostaje: %v", err)
	}
	// tablica nacrta s retkom koji se ne da pročitati i bez stupca
	if _, err := baza.Exec(`DROP TABLE model_nacrt; CREATE TABLE model_nacrt (letva TEXT, sadrzaj TEXT);
		INSERT INTO model_nacrt VALUES ('dnevni:donja', NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := DnevniNacrti(baza); err == nil {
		t.Error("redak bez sadržaja mora javiti grešku")
	}
	if _, err := baza.Exec(`DROP TABLE model_nacrt; CREATE TABLE model_nacrt (nesto TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := DnevniNacrti(baza); err == nil {
		t.Error("tablica bez stupaca mora javiti grešku")
	}
	if err := arhiva.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := izmjeriDnevniCilj(arhiva, nil, DnevniCilj{Letva: "donja", Ulazi: []string{"gornja"}}, 3000, 3700); err == nil {
		t.Error("zatvorena arhiva mora javiti grešku")
	}
	if err := redomDoGreske(); err != nil {
		t.Errorf("bez koraka nema greške: %v", err)
	}
}

// Primjena dnevnog modela letvi glavnog lanca zapisuje samo dnevni blok bez
// satnog računa, pa novo izdanje programa može promijeniti satni račun,
// provjera kruga i dalje čita programski lanac, uloge letava nemaju odbijenih
// redaka, a kasnija primjena satnog računa čuva dnevni blok i povijest.
func TestDnevniBlokNeZamrzavaSatniRacun(t *testing.T) {
	bezDnevnePostave(t)
	postaviLanacProbe(t)
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "cilj", Ulazi: []string{"ulaz"}, Slivovi: []string{"B"}}})
	arhivaDnevna, _ := arhivaUDatoteci(t)
	pritoka := func(d int64) float64 { return 120 + 50*math.Sin(float64(d)/5.3) }
	upisiDnevne(t, arhivaDnevna, "ulaz", "vodostaj", 4500, valIzmisljeni)
	upisiDnevne(t, arhivaDnevna, "pritoka", "vodostaj", 4500, pritoka)
	upisiDnevne(t, arhivaDnevna, "cilj", "vodostaj", 4500, func(d int64) float64 { return valIzmisljeni(d-2) + 0.4*pritoka(d-1) + 20 })
	upisiDnevne(t, arhivaDnevna, "tocka-b", "oborina", 4500, kisaIzmisljena)
	baza := otvoriProbnu(t, "p.db")

	primijeni := func(ulazi []string, razlog string) {
		t.Helper()
		if err := SpremiDnevniNacrt(baza, NacrtDnevnog{Letva: "cilj", Blok: DnevniLetve{Ulazi: ulazi, Slivovi: []string{"B"}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := ProbajDnevniGlavni(arhivaDnevna, baza, tockeB, "cilj", "08:00"); err != nil {
			t.Fatal(err)
		}
		if err := PrimijeniDnevniGlavni(baza, "cilj", PromjenaLetve{Kad: "17:00", Tko: "Iva Proba", Razlog: razlog}); err != nil {
			t.Fatal(err)
		}
	}
	primijeni([]string{"ulaz", "pritoka"}, "prvi dnevni")

	zapisi, pokvareni, err := ZapisiLetvi(baza)
	z := zapisi["cilj"]
	if err != nil || len(pokvareni) != 0 || z.Metoda != MetodaDnevni || len(z.Racun.Ulazi) != 0 || !DnevniRacunIzZapisa("cilj") {
		t.Fatalf("redak nakon primjene dnevnog bloka mora nositi samo dnevni model: %+v, pokvareni %v, %v", z, pokvareni, err)
	}
	glavni, odbijeni, err := GlavniZapisi(baza, OkvirModela{})
	if err != nil || len(glavni) != 0 || len(odbijeni) != 0 {
		t.Fatalf("redak samo s dnevnim blokom ne smije biti ni zamrznuti ni odbijeni glavni zapis: glavni=%v odbijeni=%v err=%v", glavni, odbijeni, err)
	}
	// ni druga primjena dnevnog bloka ne stvara prethodni satni račun
	primijeni([]string{"ulaz", "pritoka"}, "drugi dnevni")
	if _, err := PrethodniGlavni(baza, "cilj"); !porukaIma(err, "nema prethodnu inačicu") {
		t.Errorf("prethodni satni račun ne smije postojati uz dnevni redak: %v", err)
	}

	// kad novo izdanje programa promijeni satni račun, namještanje uzima novi račun iz programa
	tokoviProbe(t, Racun{Letva: "cilj:protok", Ulazi: []string{"drugi:protok"}})
	var w bytes.Buffer
	if _, err := NamjestiLanac(arhivaLanca(t), baza, OpcijeNamjestanja{Dnevnik: &w}); err != nil {
		t.Fatalf("NamjestiLanac: %v\n%s", err, w.String())
	}
	in, err := InaciceLetve(baza, "cilj")
	if err != nil || len(in) != 1 || in[0][0].Ulazi[0].Letva != "drugi" {
		t.Fatalf("satni račun mora doći iz novog programa (drugi): %+v, %v\n%s", in, err, w.String())
	}
	if strings.Contains(w.String(), "se ne koristi") || strings.Contains(w.String(), "(iz zapisa)") {
		t.Errorf("namještanje uz dnevni redak ne smije javljati odbijeni ni zapisani satni račun:\n%s", w.String())
	}

	// provjera kruga i dalje čita programski satni račun letve cilj (cilj <- drugi)
	tokoviProbe(t, Racun{Letva: "drugi:protok", Ulazi: []string{"ulaz:protok"}}, Racun{Letva: "cilj:protok", Ulazi: []string{"drugi:protok"}})
	zapisi, _, err = ZapisiLetvi(baza)
	if err != nil {
		t.Fatal(err)
	}
	if err := glavniZapis("drugi", "protok", "cilj").ProvjeriGlavni(OkvirModela{}, zapisi); !porukaIma(err, "vrti u krug") {
		t.Errorf("krug kroz letvu s dnevnim retkom mora biti odbijen: %v", err)
	}

	// uloge letava čitaju satni ulaz iz programa i dnevni ulaz iz zapisa, bez odbijenih
	uloge, odbijeniUloge, err := UlogeSaZapisima(baza, OkvirModela{}, 0)
	if err != nil || len(odbijeniUloge) != 0 || !slices.Equal(uloge["cilj"].Ulazi, []string{"drugi:protok"}) || !slices.Contains(uloge["pritoka"].Uloge, "dnevni-ulaz") {
		t.Errorf("uloge uz dnevni redak glavne letve: cilj=%+v pritoka=%+v odbijeni=%v err=%v", uloge["cilj"], uloge["pritoka"], odbijeniUloge, err)
	}

	// naknadna primjena satnog računa čuva dnevni blok, povijest i postavlja račun iz programa kao prethodni
	satni := glavniZapis("cilj", "protok", "ulaz")
	novi := zapisZaGlavnu(satni, zapisi, PromjenaLetve{Kad: "18:00", Tko: "Iva Proba", Razlog: "satni"})
	var prethodni ZapisLetve
	if string(novi.Dnevni) != string(zapisi["cilj"].Dnevni) || len(novi.Promjene) != 3 ||
		json.Unmarshal(novi.Prethodni, &prethodni) != nil || prethodni.Metoda != MetodaLanac || !slices.Equal(prethodni.Racun.Ulazi, []string{"drugi"}) {
		t.Fatalf("zapisZaGlavnu nad dnevnim retkom: novi=%+v prethodni=%+v", novi, prethodni)
	}
	if err := upisiZapisLetve(baza, novi, ""); err != nil {
		t.Fatal(err)
	}
	if vrati, err := PrethodniGlavni(baza, "cilj"); err != nil || vrati.Metoda != MetodaLanac || !slices.Equal(vrati.Racun.Ulazi, []string{"drugi"}) {
		t.Errorf("PrethodniGlavni nakon primjene satnog računa: %+v, %v", vrati, err)
	}
	// prethodni zapis koji nosi dnevnu metodu nije valjan prethodni satni račun
	novi.Prethodni = json.RawMessage(`{"oblik":1,"letva":"cilj","metoda":"dnevni","velicina":"vodostaj"}`)
	if err := upisiZapisLetve(baza, novi, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := PrethodniGlavni(baza, "cilj"); !porukaIma(err, "nema prethodnu inačicu") {
		t.Errorf("prethodni zapis s metodom dnevni mora biti odbijen: %v", err)
	}

	// uklanjanje dnevnog bloka na retku koji nosi samo dnevni blok briše redak
	if _, err := baza.Exec(`DELETE FROM model_letve`); err != nil {
		t.Fatal(err)
	}
	primijeni([]string{"ulaz", "pritoka"}, "samo dnevni")
	if err := UkloniDnevniGlavni(baza, "cilj", PromjenaLetve{Kad: "19:00", Tko: "Iva Proba", Razlog: "natrag"}); err != nil {
		t.Fatal(err)
	}
	if preostali, _, err := ZapisiLetvi(baza); err != nil || len(preostali) != 0 || DnevniRacunIzZapisa("cilj") {
		t.Errorf("nakon uklanjanja dnevnog bloka redak bez satnog računa mora nestati: %+v, %v", preostali, err)
	}
}

// Već spremljeni zapisi sa satnim računom (metoda „lanac”) i dalje se čitaju i
// vrijede; primjena i uklanjanje dnevnog bloka čuvaju njihov satni račun pa se
// prognoza ne mijenja bez poruke.
func TestVecSpremljeniSatniZapisOstajeCitljiv(t *testing.T) {
	bezDnevnePostave(t)
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "donja", Ulazi: []string{"gornja"}, Slivovi: []string{"B"}}})
	tokoviProbe(t, Racun{Letva: "donja", Ulazi: []string{"gornja"}})
	postavi(t, &Velicine, map[string]string{"donja": "vodostaj", "gornja": "vodostaj", "stari-ulaz": "vodostaj"})
	postavi(t, &Rezerve, map[string][][]string{})
	arhiva, baza := arhivaDnevnogGlavnog(t), otvoriProbnu(t, "p.db")

	stari := zapisSDnevnim(t, "donja", DnevniLetve{Ulazi: []string{"gornja", "pritoka"}, Slivovi: []string{"B"}}, "stari-ulaz")
	stari.Promjene = []PromjenaLetve{{Kad: "16:00", Tko: "Marko Primjer", Razlog: "ranije spremljen"}}
	upisiZapis(t, baza, stari)

	glavni, odbijeni, err := GlavniZapisi(baza, OkvirModela{})
	if err != nil || len(odbijeni) != 0 || len(glavni) != 1 || !slices.Equal(glavni["donja"].Racun.Ulazi, []string{"stari-ulaz"}) {
		t.Fatalf("postojeći satni zapis mora ostati čitljiv: glavni=%+v odbijeni=%v err=%v", glavni, odbijeni, err)
	}
	if _, err := UcitajDnevneIzZapisa(baza); err != nil || !DnevniRacunIzZapisa("donja") {
		t.Fatalf("dnevni blok uz postojeći satni zapis: %v", err)
	}
	// uklanjanje dnevnog bloka ostavlja već spremljeni satni račun
	if err := UkloniDnevniGlavni(baza, "donja", PromjenaLetve{Kad: "17:00", Tko: "Iva Proba", Razlog: "natrag dnevni"}); err != nil {
		t.Fatal(err)
	}
	glavni, odbijeni, err = GlavniZapisi(baza, OkvirModela{})
	if err != nil || len(odbijeni) != 0 || len(glavni) != 1 || !slices.Equal(glavni["donja"].Racun.Ulazi, []string{"stari-ulaz"}) ||
		len(glavni["donja"].Promjene) != 2 || DnevniRacunIzZapisa("donja") {
		t.Fatalf("satni račun iz postojećeg zapisa mora ostati nakon uklanjanja dnevnog bloka: %+v, %v, %v", glavni, odbijeni, err)
	}
	// ponovna primjena dnevnog bloka na postojeći satni zapis čuva satni račun
	if err := SpremiDnevniNacrt(baza, NacrtDnevnog{Letva: "donja", Blok: DnevniLetve{Ulazi: []string{"gornja", "pritoka"}, Slivovi: []string{"B"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProbajDnevniGlavni(arhiva, baza, tockeB, "donja", "08:00"); err != nil {
		t.Fatal(err)
	}
	if err := PrimijeniDnevniGlavni(baza, "donja", PromjenaLetve{Kad: "18:00", Tko: "Iva Proba", Razlog: "novi dnevni"}); err != nil {
		t.Fatal(err)
	}
	glavni, _, err = GlavniZapisi(baza, OkvirModela{})
	if err != nil || len(glavni) != 1 || !slices.Equal(glavni["donja"].Racun.Ulazi, []string{"stari-ulaz"}) || !DnevniRacunIzZapisa("donja") {
		t.Fatalf("satni račun iz postojećeg zapisa mora ostati i nakon primjene dnevnog bloka: %+v, %v", glavni, err)
	}
}

// Isto izdanje prije i poslije za letvu bez primijenjenog modela mora biti
// jednako u svakoj vrijednosti: i dok druga letva ima primijenjen dnevni blok,
// i nakon što je dnevni blok primijenjen pa uklonjen.
func TestIzdanjePrijeIPoslijeZaLetvuBezModela(t *testing.T) {
	bezDnevnePostave(t)
	postavi(t, &PoluvijekIspravka, 0)
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "donja", Ulazi: []string{"gornja"}, Slivovi: []string{"B"}}})
	tokoviProbe(t, Racun{Letva: "donja", Ulazi: []string{"gornja"}}, Racun{Letva: "druga", Ulazi: []string{"gornja"}})
	postavi(t, &Velicine, map[string]string{"gornja": "vodostaj", "donja": "vodostaj", "druga": "vodostaj"})
	postavi(t, &Rezerve, map[string][][]string{})

	zadnji := time.Now().UTC().Truncate(time.Hour)
	oc := probneOcitanja(t, 48, zadnji)
	dodajLetvuPotoka(t, oc, "3", "druga", zadnji, 48)
	o := probniOsvjezivac(t, oc)
	o.Iznova = true
	pojasi := []Pojas{
		{Letva: "donja", Velicina: "vodostaj", Od: -1000, Do: 1000, Rasap: 3, Ulazi: []Ulaz{{Letva: "gornja", Velicina: "vodostaj", PomakH: 3, Sirina: 1, Nagib: 1}}},
		{Letva: "druga", Velicina: "vodostaj", Od: -1000, Do: 1000, Rasap: 2, Ulazi: []Ulaz{{Letva: "gornja", Velicina: "vodostaj", PomakH: 4, Sirina: 1, Nagib: 0.9}}},
	}
	if err := Spremi(o.Baza, pojasi, "proba"); err != nil {
		t.Fatal(err)
	}
	prije, err := o.Osvjezi(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	redciLetve := func(i *Ishod, letva string) []Izdana {
		var out []Izdana
		for _, x := range i.Izdane {
			if x.Letva == letva {
				out = append(out, x)
			}
		}
		return out
	}
	if len(redciLetve(prije, "druga")) == 0 || len(redciLetve(prije, "donja")) == 0 {
		t.Fatalf("očekivane izdane vrijednosti za druga i donja: %d", len(prije.Izdane))
	}

	arhiva := arhivaDnevnogGlavnog(t)
	if err := SpremiDnevniNacrt(o.Baza, NacrtDnevnog{Letva: "donja", Blok: DnevniLetve{Ulazi: []string{"gornja", "pritoka"}, Slivovi: []string{"B"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProbajDnevniGlavni(arhiva, o.Baza, tockeB, "donja", "08:00"); err != nil {
		t.Fatal(err)
	}
	if err := PrimijeniDnevniGlavni(o.Baza, "donja", PromjenaLetve{Kad: "17:00", Tko: "Iva Proba", Razlog: "pritoka"}); err != nil {
		t.Fatal(err)
	}
	saDnevnim, err := o.Osvjezi(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(redciLetve(saDnevnim, "druga"), redciLetve(prije, "druga")) {
		t.Fatalf("letva bez primijenjenog modela promijenila se uz dnevni blok druge letve:\nprije=%+v\nposlije=%+v",
			redciLetve(prije, "druga"), redciLetve(saDnevnim, "druga"))
	}
	if err := UkloniDnevniGlavni(o.Baza, "donja", PromjenaLetve{Kad: "18:00", Tko: "Iva Proba", Razlog: "natrag"}); err != nil {
		t.Fatal(err)
	}
	poslije, err := o.Osvjezi(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(poslije.Izdane, prije.Izdane) || !reflect.DeepEqual(poslije.Dnevne, prije.Dnevne) ||
		!reflect.DeepEqual(poslije.Izbor, prije.Izbor) || !reflect.DeepEqual(poslije.Upozorenja, prije.Upozorenja) {
		t.Fatalf("izdanje poslije uklanjanja dnevnog bloka nije jednako izdanju prije:\nprije=%+v\nposlije=%+v", prije, poslije)
	}
}
