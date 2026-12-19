package svjeza

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// Odluke (19. 12. 2026.), dopuna 1: kad uloženo ručno očitanje u bazi
// dobije bilješku ili kvalitetu koja ga isključuje, svježa ga makne iz
// stabla bez obzira na starost; kad se to makne, redak se vrati.
func TestRucnaIskljucenoSeMiceIVraca(t *testing.T) {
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
			if _, err := u.Ulozi(zg(2026, 11, 5, 1), true, false); err != nil {
				t.Fatal(err)
			}
			uStablu := func() (float64, bool) {
				v, ima := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))[staro.UTC()]
				return v, ima
			}
			if v, ima := uStablu(); !ima || v != 190 {
				t.Fatalf("prva noć: %v (ima %v)", v, ima)
			}
			postavi(t, u, `UPDATE readings SET `+s.stupac+` = ? WHERE id = 'staro'`, s.vrijednost)
			if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
				t.Fatal(err)
			}
			if v, ima := uStablu(); ima {
				t.Errorf("isključeno ručno starije od 12 dana ostalo je u stablu: %v", v)
			}
			if n := upisanih(t, u, "proba"); n != 0 {
				t.Errorf("popis upisanih drži još %d ručnih", n)
			}
			postavi(t, u, `UPDATE readings SET `+s.stupac+` = '' WHERE id = 'staro'`)
			if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
				t.Fatal(err)
			}
			if v, ima := uStablu(); !ima || v != 190 {
				t.Errorf("ručno se nije vratilo: %v (ima %v)", v, ima)
			}
		})
	}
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
