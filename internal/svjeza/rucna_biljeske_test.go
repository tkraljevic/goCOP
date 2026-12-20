package svjeza

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/trajno"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// iskljucujeBiljeska su vrste bilješke uz koje ručno očitanje ne ide u
// arhivu (Odluke (19. 12. 2026.)): u arhivu ide samo stvarno očitanje s
// letve.
var iskljucujeBiljeska = map[string]bool{
	models.BiljeskaProcjena:   true,
	models.BiljeskaNepouzdano: true,
	models.BiljeskaIznad:      true,
	models.BiljeskaIspod:      true,
}

// postavi izvrši upit nad bazom čvora.
func postavi(t *testing.T, u *Ulagac, upit string, args ...any) {
	t.Helper()
	if _, err := u.Baza.Exec(upit, args...); err != nil {
		t.Fatal(err)
	}
}

// Za svaku vrstu bilješke: procjena, nepouzdano, voda preko letve i letva
// na suhom ne ulaze u cop-rucno, a uz ostale vrste i bez bilješke ručno
// očitanje ulazi.
func TestRucnaBiljeskeNeUlaze(t *testing.T) {
	for _, v := range models.VrsteBiljeske {
		t.Run(v.Naziv, func(t *testing.T) {
			u, koren := cvor(t)
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
			rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
			postavi(t, u, `UPDATE readings SET vrsta_biljeske = ?, note = 'proba' WHERE id = 'r1'`, v.Vrsta)
			if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
				t.Fatal(err)
			}
			_, ima := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))[zg(2026, 11, 24, 7).UTC()]
			if ima == iskljucujeBiljeska[v.Vrsta] {
				t.Errorf("uz bilješku %q ručno je u arhivi: %v", v.Naziv, ima)
			}
		})
	}
	if n := len(iskljucujeBiljeska); n != 4 {
		t.Errorf("isključuju %d vrsta bilješke", n)
	}
}

// Odluke (19. 12. 2026.), dopuna 1, za 0.0.92: kad uloženo ručno očitanje
// u bazi dobije bilješku ili kvalitetu koja ga isključuje, ostaje u stablu i
// u popisu upisanih, a popis kvarova programa ga izdvaja, bez obzira na
// starost; kad se to makne, redak nestane. Preračunato dobije redak i za niz
// preračuna.
func TestRucnaIskljucenoSeIzdvajaIVraca(t *testing.T) {
	for ime, s := range map[string]struct{ stupac, vrijednost string }{
		"procjena":       {"vrsta_biljeske", models.BiljeskaProcjena},
		"nepouzdano":     {"vrsta_biljeske", models.BiljeskaNepouzdano},
		"voda preko":     {"vrsta_biljeske", models.BiljeskaIznad},
		"letva na suhom": {"vrsta_biljeske", models.BiljeskaIspod},
		"sumnjivo":       {"quality", models.QualityUncertain},
		"rekonstruirano": {"quality", models.QualityReconstructed},
	} {
		t.Run(ime, func(t *testing.T) {
			u, koren := cvor(t)
			staro := zg(2026, 11, 1, 7)
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 4, 10), 210, nil, nil, "")
			rucno(t, u, "staro", staro, 190, "", "")
			noc(t, u, zg(2026, 11, 5, 1))
			postavi(t, u, `UPDATE readings SET `+s.stupac+` = ? WHERE id = 'staro'`, s.vrijednost)
			noc(t, u, zg(2026, 11, 25, 1))
			if v, ima := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))[staro.UTC()]; !ima || v != 190 {
				t.Errorf("isključeno ručno nije ostalo u stablu: %v (ima %v)", v, ima)
			}
			if n := upisanih(t, u, "proba"); n != 1 {
				t.Errorf("popis upisanih drži %d ručnih", n)
			}
			zelim := []string{IzvorRucnog}
			if s.vrijednost == models.QualityReconstructed {
				zelim = append(zelim, izvorPreracuna)
			}
			if g := izdvojeni(t, koren, staro); !slices.Equal(g, zelim) {
				t.Errorf("izdvojeno pod %v; želim %v", g, zelim)
			}
			postavi(t, u, `UPDATE readings SET `+s.stupac+` = '' WHERE id = 'staro'`)
			noc(t, u, zg(2026, 11, 26, 1))
			if g := izdvojeni(t, koren, staro); len(g) != 0 {
				t.Errorf("redak je ostao: %v", g)
			}
		})
	}
}

// Isključeno ručno koje se poslije obriše svježa miče iz stabla i kad je
// starije od 12 dana, jer pospremanje takvo očitanje ne briše. Obrisano
// staro koje nije bilo izdvojeno samo se zaboravlja, kao i prije.
func TestRucnaIzdvojenoObrisanoSeMice(t *testing.T) {
	u, koren := cvor(t)
	staro, drugo := zg(2026, 11, 1, 7), zg(2026, 11, 2, 7)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 4, 10), 210, nil, nil, "")
	rucno(t, u, "staro", staro, 190, "", "")
	rucno(t, u, "drugo", drugo, 191, "", "")
	noc(t, u, zg(2026, 11, 5, 1))
	postavi(t, u, `UPDATE readings SET vrsta_biljeske = ? WHERE id = 'staro'`, models.BiljeskaProcjena)
	noc(t, u, zg(2026, 11, 25, 1))
	postavi(t, u, `DELETE FROM readings WHERE id IN ('staro', 'drugo')`)
	noc(t, u, zg(2026, 11, 26, 1))
	u2 := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))
	if v, ima := u2[staro.UTC()]; ima {
		t.Errorf("obrisano izdvojeno ostalo je u stablu: %v", v)
	}
	if v, ima := u2[drugo.UTC()]; !ima || v != 191 {
		t.Errorf("obrisano staro koje nije bilo izdvojeno: %v (ima %v)", v, ima)
	}
	if g := izdvojeni(t, koren, staro); len(g) != 0 {
		t.Errorf("redak obrisanog je ostao: %v", g)
	}
}

// Ručno koje od početka ne ulazi svježa ne upisuje, a redak ga ipak
// izdvaja; kad bilješka nestane, svježa ga upiše normalno.
func TestRucnaNepouzdanoNeUpisanoPaUpisano(t *testing.T) {
	u, koren := cvor(t)
	kad := zg(2026, 11, 24, 7)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "r1", kad, 205, "", "")
	postavi(t, u, `UPDATE readings SET vrsta_biljeske = ? WHERE id = 'r1'`, models.BiljeskaProcjena)
	noc(t, u, zg(2026, 11, 25, 1))
	if v, ima := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))[kad.UTC()]; ima {
		t.Errorf("procjena je upisana: %v", v)
	}
	if g := izdvojeni(t, koren, kad); !slices.Equal(g, []string{IzvorRucnog}) {
		t.Errorf("izdvojeno pod %v", g)
	}
	postavi(t, u, `UPDATE readings SET vrsta_biljeske = '' WHERE id = 'r1'`)
	noc(t, u, zg(2026, 11, 26, 1))
	if v, ima := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))[kad.UTC()]; !ima || v != 205 {
		t.Errorf("ručno bez bilješke nije upisano: %v (ima %v)", v, ima)
	}
	if g := izdvojeni(t, koren, kad); len(g) != 0 {
		t.Errorf("redak je ostao: %v", g)
	}
}

// Bilješka arhive čija vrsta nije na popisu pouzdanih (i vrsta koju zna
// tek noviji program) daje redak ručnom nizu kad joj je korak vrsta ručnog
// niza u stablu. Pouzdana bilješka i bilješka drugog koraka ne daju ništa,
// a ni bilješka trenutka u kojem je u bazi ručno očitanje: tada vrijedi
// baza (nalaz pregleda #1123). Gleda se točan trenutak: ručno pola minute
// poslije bilješku ne gasi, a bilješka iz pola minute ne daje redak, jer bi
// redak pogodio vrijednost iz pune minute (drugi pregled #1123).
func TestRetciIzBiljeskiArhive(t *testing.T) {
	u, koren := cvor(t)
	uBazi, satna, dnevna, vrh, nova := zg(2026, 11, 24, 7), zg(2026, 11, 24, 5), zg(2026, 11, 24, 8), zg(2026, 11, 24, 9), zg(2026, 11, 24, 6)
	uzPola, polaMinute := zg(2026, 11, 24, 3), zg(2026, 11, 24, 4)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "r1", uBazi, 205, "", "")
	rucno(t, u, "r2", uzPola.Add(30*time.Second), 204, "", "")
	for _, b := range []struct {
		kad          time.Time
		korak, vrsta string
	}{{satna, "satni", models.BiljeskaProcjena}, {uBazi, "satni", models.BiljeskaProcjena}, {dnevna, "dnevni", models.BiljeskaIznad},
		{vrh, "satni", models.BiljeskaVrh}, {nova, "satni", "NOVA"}, {uzPola, "satni", models.BiljeskaProcjena},
		{polaMinute.Add(30 * time.Second), "satni", models.BiljeskaProcjena}} {
		biljeskaArhive(t, u, b.kad, b.korak, b.vrsta)
	}
	noc(t, u, zg(2026, 11, 25, 1))
	for _, kad := range []time.Time{satna, nova, uzPola} {
		if g := izdvojeni(t, koren, kad); !slices.Equal(g, []string{IzvorRucnog}) {
			t.Errorf("bilješka satnog koraka %v: %v", kad, g)
		}
	}
	for _, kad := range []time.Time{uBazi, dnevna, vrh, polaMinute} {
		if g := izdvojeni(t, koren, kad); len(g) != 0 {
			t.Errorf("%v: redak %v", kad, g)
		}
	}
}

// biljeskaArhive upiše bilješku arhive uz vodostaj letve proba.
func biljeskaArhive(t *testing.T, u *Ulagac, kad time.Time, korak, vrsta string) {
	t.Helper()
	postavi(t, u, `INSERT INTO arhiva_biljeske (id, letva, velicina, korak, vrijeme, vrsta, created_at, updated_at)
		VALUES (?, 'proba', 'vodostaj', ?, ?, ?, datetime('now'), datetime('now'))`, korak+vrsta+kad.String(), korak, kad.UTC(), vrsta)
}

// noc pokrene svježu arhivu u trenutku sada.
func noc(t *testing.T, u *Ulagac, sada time.Time) {
	t.Helper()
	if _, err := u.Ulozi(sada, true, false); err != nil {
		t.Fatal(err)
	}
}

// izdvojeni su izvori pod kojima popis kvarova programa izdvaja ručno
// očitanje letve proba iz trenutka kad, poredani.
func izdvojeni(t *testing.T, koren string, kad time.Time) []string {
	t.Helper()
	kvarovi, err := arhiva.CitajKvarovePrograma(koren)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, k := range kvarovi {
		if k.Letva == "proba" && k.Razlog == arhiva.RazlogBiljeska && k.Od.Equal(kad) && k.Do != nil && k.Do.Equal(kad) {
			out = append(out, k.Izvor)
		}
	}
	slices.Sort(out)
	return out
}

// Odluke (19. 12. 2026.), dopuna 2: popis upisanih stoji u korijenu stabla,
// upisuje se cijeli i odjednom (trajno.Zapisi), a u bazi čvora ga nema.
func TestPopisRucnihUzStablo(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(koren, datotekaRucnih)
	pracenje, prestani := trajno.Prati()
	err := u.zapamtiRucna("druga", rucnaPromjene{upisi: []arhiva.Redak{{Vrijeme: zg(2026, 11, 23, 7).UTC(), Vrijednost: 99}}})
	prestani()
	if err != nil {
		t.Fatal(err)
	}
	if !pracenje.ImaUMapi(koren) || !pracenje.Ima(koren) {
		t.Error("popis upisanih nije zapisan kroz trajno.Zapisi")
	}
	b, err := os.ReadFile(put)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); s != glavaRucnih+"\ndruga;2026-11-23T06:00:00Z;99\nproba;2026-11-24T06:00:00Z;205\n" {
		t.Errorf("popis: %q", s)
	}
	var tablica int
	if err := u.Baza.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name LIKE '%rucna%'`).Scan(&tablica); err != nil || tablica != 0 {
		t.Errorf("u bazi čvora je %d tablica popisa (%v)", tablica, err)
	}
}

// Odluke (19. 12. 2026.), dopuna 2: kad popisa upisanih nema ili je
// oštećen, svježa ne miče ništa, nego samo dopunjuje, kao prvi put.
// Oštećen popis ostaje za pregled pod imenom .ostecen.
func TestRucnaBezPopisaNeMiceNista(t *testing.T) {
	for ime, kvar := range map[string]func(put string) error{
		"nema popisa":   os.Remove,
		"oštećen popis": func(put string) error { return os.WriteFile(put, []byte("nije popis\n"), 0o644) },
		"krnji redak":   func(put string) error { return os.WriteFile(put, []byte(glavaRucnih+"\nproba;2026\n"), 0o644) },
	} {
		t.Run(ime, func(t *testing.T) {
			u, koren := cvor(t)
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
			rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
			rucno(t, u, "r2", zg(2026, 11, 23, 7), 204, "", "")
			if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
				t.Fatal(err)
			}
			put := filepath.Join(koren, datotekaRucnih)
			if err := kvar(put); err != nil {
				t.Fatal(err)
			}
			postavi(t, u, `DELETE FROM readings WHERE id = 'r1'`)
			if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
				t.Fatal(err)
			}
			if r := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj")); r[zg(2026, 11, 24, 7).UTC()] != 205 {
				t.Errorf("bez popisa svježa je maknula ručno: %v", r)
			}
			if n := upisanih(t, u, "proba"); n != 1 {
				t.Errorf("novi popis drži %d ručnih, želim samo ono koje je još u bazi", n)
			}
			if _, err := os.Stat(put + ".ostecen"); (err == nil) == (ime == "nema popisa") {
				t.Errorf("oštećen popis za pregled: %v", err)
			}
		})
	}
}

// Svaki redak popisa mora biti ispravan; inače se popis ne čita.
func TestRazumiPopisRucnih(t *testing.T) {
	for _, s := range []string{
		"",
		"drugo;zaglavlje\n",
		glavaRucnih + "\n;2026-11-24T06:00:00Z;205\n",
		glavaRucnih + "\nproba;24. 11. 2026.;205\n",
		glavaRucnih + "\nproba;2026-11-24T06:00:00Z;dvjesto\n",
	} {
		if p, err := razumiPopisRucnih(s); err == nil {
			t.Errorf("%q pročitan je kao %v", s, p)
		}
	}
	p, err := razumiPopisRucnih(glavaRucnih + "\nproba;2026-11-24T06:00:00Z;205.5\n")
	if err != nil || len(p) != 1 || p["proba"][zg(2026, 11, 24, 7).Unix()] != 205.5 {
		t.Errorf("ispravan popis: %v (%v)", p, err)
	}
	if !strings.HasSuffix(datotekaRucnih, ".csv") {
		t.Errorf("popis se zove %q", datotekaRucnih)
	}
}

// Greška baze pri izboru letava i pri čitanju ručnih ne prolazi tiho; ona
// pri izboru letava ide u ostatke, da ulaganje točaka ide dalje.
func TestRucnaZatvorenaBaza(t *testing.T) {
	u, _ := cvor(t)
	if err := u.Baza.Close(); err != nil {
		t.Fatal(err)
	}
	var iz Ishod
	var ostaci error
	if u.uloziSamoRucne(nil, nil, nil, zg(2026, 11, 25, 0), zg(2026, 11, 25, 1), &iz, &ostaci); ostaci == nil {
		t.Error("izbor letava prošao je bez baze")
	}
	if _, err := u.rucna("proba", zg(2026, 11, 25, 0)); err == nil {
		t.Error("čitanje ručnih prošlo je bez baze")
	}
}

// Letva sa živim izvorom kojoj uređaj nije javio ništa novo, a mape u
// stablu još nema, ne broji se među letvama sa samo ručnim očitanjima:
// mapu joj napravi ulaganje uređaja.
func TestRucnaZivaBezMapeNijeSamoRucna(t *testing.T) {
	u, _ := cvor(t)
	var iz Ishod
	var ostaci error
	if err := u.uloziSamoRucnu("bez-mape", "", true, zg(2026, 11, 25, 0), zg(2026, 11, 25, 1), &iz, &ostaci); err != nil ||
		len(iz.RucneBezMape)+len(iz.Letve) != 0 {
		t.Errorf("živa letva bez mape: %+v (%v)", iz, err)
	}
}
