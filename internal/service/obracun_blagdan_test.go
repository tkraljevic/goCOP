package service

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/obracun"
	"gocop/internal/repository"
)

// Testovi ObracunService.SpremiBlagdan: provjera pravila po vrsti, polja koja
// vrsti ne pripadaju brišu se prije upisa, a oznaka novog blagdana izvodi se iz
// naziva. Blagdani u primjerima su izmišljeni.

func novaOkolinaBlagdana(t *testing.T) (*sql.DB, *ObracunService) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "blagdani.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`DELETE FROM blagdani`); err != nil {
		t.Fatal(err)
	}
	return baza, NewObracunService(repository.NewObracunRepository(baza, ledger.New(baza, "test")))
}

func TestSpremiBlagdanOdbijeno(t *testing.T) {
	_, svc := novaOkolinaBlagdana(t)
	ctx := context.Background()
	for _, s := range []struct {
		ime    string
		p      obracun.Pravilo
		greska string
	}{
		{"bez naziva", obracun.Pravilo{Naziv: "   ", Vrsta: obracun.Stalni, Mjesec: 5, Dan: 30}, "blagdan mora imati naziv"},
		{"stalni bez mjeseca", obracun.Pravilo{Naziv: "Dan Primjerova", Vrsta: obracun.Stalni, Dan: 30}, "stalni blagdan traži mjesec i dan"},
		{"stalni s mjesecom 13", obracun.Pravilo{Naziv: "Dan Primjerova", Vrsta: obracun.Stalni, Mjesec: 13, Dan: 30}, "stalni blagdan traži mjesec i dan"},
		{"stalni bez dana", obracun.Pravilo{Naziv: "Dan Primjerova", Vrsta: obracun.Stalni, Mjesec: 5}, "stalni blagdan traži mjesec i dan"},
		{"stalni s danom 32", obracun.Pravilo{Naziv: "Dan Primjerova", Vrsta: obracun.Stalni, Mjesec: 5, Dan: 32}, "stalni blagdan traži mjesec i dan"},
		{"jednokratni bez datuma", obracun.Pravilo{Naziv: "Dan žalosti", Vrsta: obracun.Jednokratni}, "jednokratni neradni dan traži datum"},
		{"jednokratni s kratkim datumom", obracun.Pravilo{Naziv: "Dan žalosti", Vrsta: obracun.Jednokratni, Datum: "2026-3-5"}, "jednokratni neradni dan traži datum"},
		{"nepoznata vrsta", obracun.Pravilo{Naziv: "Dan Primjerova", Vrsta: "MJESECNI", Mjesec: 5, Dan: 30}, "nepoznata vrsta blagdana"},
		{"bez vrste", obracun.Pravilo{Naziv: "Dan Primjerova", Mjesec: 5, Dan: 30}, "nepoznata vrsta blagdana"},
		{"godina do prije godine od", obracun.Pravilo{Naziv: "Dan Primjerova", Vrsta: obracun.Stalni, Mjesec: 5, Dan: 30, OdGodine: 2026, DoGodine: 2025},
			"godina do ne može biti prije godine od"},
	} {
		err := svc.SpremiBlagdan(ctx, s.p)
		if err == nil || err.Error() != s.greska {
			t.Errorf("%s: očekivano „%s”, dobiveno %v", s.ime, s.greska, err)
		}
	}
	upisani, err := svc.Blagdani(ctx)
	if err != nil || len(upisani) != 0 {
		t.Errorf("odbijena pravila ostavila su upis: %+v, %v", upisani, err)
	}
}

func TestSpremiBlagdanUpisuje(t *testing.T) {
	_, svc := novaOkolinaBlagdana(t)
	ctx := context.Background()
	for _, s := range []struct {
		ime     string
		p, zeli obracun.Pravilo
	}{
		// Stalni nosi samo mjesec i dan: pomak i datum s obrasca se brišu
		{"stalni", obracun.Pravilo{Naziv: "  Dan grada Primjerova ", Vrsta: obracun.Stalni, Mjesec: 5, Dan: 30, Pomak: 7, Datum: "2026-05-30", OdGodine: 2020, DoGodine: 2020},
			obracun.Pravilo{ID: "dan-grada-primjerova", Naziv: "Dan grada Primjerova", Vrsta: obracun.Stalni, Mjesec: 5, Dan: 30, OdGodine: 2020, DoGodine: 2020}},
		{"stalni na rubu", obracun.Pravilo{Naziv: "Šćućurena Đurđica (Žabnjak)", Vrsta: obracun.Stalni, Mjesec: 12, Dan: 31, DoGodine: 2030},
			obracun.Pravilo{ID: "scucurena-durdica-zabnjak", Naziv: "Šćućurena Đurđica (Žabnjak)", Vrsta: obracun.Stalni, Mjesec: 12, Dan: 31, DoGodine: 2030}},
		// Po Uskrsu nosi samo pomak
		{"po Uskrsu", obracun.Pravilo{Naziv: "Primjerni ponedjeljak", Vrsta: obracun.PoUskrsu, Pomak: 8, Mjesec: 4, Dan: 6, Datum: "2026-04-13", OdGodine: 2026},
			obracun.Pravilo{ID: "primjerni-ponedjeljak", Naziv: "Primjerni ponedjeljak", Vrsta: obracun.PoUskrsu, Pomak: 8, OdGodine: 2026}},
		// Jednokratni nosi samo datum, a datum ulazi i u oznaku
		{"jednokratni", obracun.Pravilo{Naziv: "Dan žalosti", Vrsta: obracun.Jednokratni, Datum: "2026-03-05", Mjesec: 3, Dan: 5, Pomak: 2},
			obracun.Pravilo{ID: "dan-zalosti-2026-03-05", Naziv: "Dan žalosti", Vrsta: obracun.Jednokratni, Datum: "2026-03-05"}},
		// Postojeća oznaka se čuva, pa promjena naziva ne stvara drugi blagdan
		{"izmjena naziva", obracun.Pravilo{ID: "dan-grada-primjerova", Naziv: "Dan Primjerova", Vrsta: obracun.Stalni, Mjesec: 6, Dan: 1},
			obracun.Pravilo{ID: "dan-grada-primjerova", Naziv: "Dan Primjerova", Vrsta: obracun.Stalni, Mjesec: 6, Dan: 1}},
	} {
		if err := svc.SpremiBlagdan(ctx, s.p); err != nil {
			t.Fatalf("%s: %v", s.ime, err)
		}
		upisani, err := svc.Blagdani(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var nadjen *obracun.Pravilo
		for i := range upisani {
			if upisani[i].ID == s.zeli.ID {
				nadjen = &upisani[i]
			}
		}
		if nadjen == nil || *nadjen != s.zeli {
			t.Errorf("%s: upisano %+v, očekivano %+v", s.ime, nadjen, s.zeli)
		}
	}
	upisani, err := svc.Blagdani(ctx)
	if err != nil || len(upisani) != 4 {
		t.Errorf("upisana su %d pravila, očekivana 4 (izmjena ne dodaje novo): %v", len(upisani), err)
	}
}

func TestSpremiBlagdanGreskaBaze(t *testing.T) {
	baza, svc := novaOkolinaBlagdana(t)
	if _, err := baza.Exec(`CREATE TRIGGER bez_upisa BEFORE INSERT ON blagdani BEGIN SELECT RAISE(ABORT, 'upis zabranjen'); END`); err != nil {
		t.Fatal(err)
	}
	err := svc.SpremiBlagdan(context.Background(), obracun.Pravilo{Naziv: "Dan Primjerova", Vrsta: obracun.Stalni, Mjesec: 5, Dan: 30})
	if err == nil || !strings.Contains(err.Error(), "upis blagdana: constraint failed: upis zabranjen") {
		t.Errorf("očekivana greška upisa, dobiveno %v", err)
	}
}

func TestObracunPostavkeCitanjeIGreske(t *testing.T) {
	ctx := context.Background()
	var prazan *ObracunService
	if kal, err := prazan.Kalendar(ctx); err != nil || kal == nil {
		t.Errorf("nil servis Kalendar: %v %v", kal, err)
	}
	if rv, err := prazan.RadnoVrijeme(ctx); err != nil || rv != obracun.Zadano {
		t.Errorf("nil servis RadnoVrijeme: %+v %v", rv, err)
	}
	if k, err := prazan.Koeficijenti(ctx); err != nil || len(k) == 0 {
		t.Errorf("nil servis Koeficijenti: %v %v", k, err)
	}

	baza, svc := novaOkolinaBlagdana(t)
	if _, err := svc.Kalendar(ctx); err != nil {
		t.Fatalf("prazni blagdani moraju vratiti zadani kalendar bez greške: %v", err)
	}
	if err := svc.SpremiBlagdan(ctx, obracun.Pravilo{Naziv: "Dan Primjerova", Vrsta: obracun.Stalni, Mjesec: 5, Dan: 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Kalendar(ctx); err != nil {
		t.Fatalf("upisani blagdani: %v", err)
	}
	if k, err := svc.Koeficijenti(ctx); err != nil || len(k) == 0 {
		t.Fatalf("zadani koeficijenti iz prazne tablice: %v %v", k, err)
	}

	// greška čitanja svake tablice vraća poruku s nazivom i uputom za ponovni pokušaj
	provjeri := func(tablica, rijec string, fn func() error) {
		t.Helper()
		if _, err := baza.Exec(`ALTER TABLE ` + tablica + ` RENAME TO ` + tablica + `_sakriveno`); err != nil {
			t.Fatal(err)
		}
		err := fn()
		if _, e := baza.Exec(`ALTER TABLE ` + tablica + `_sakriveno RENAME TO ` + tablica); e != nil {
			t.Fatal(e)
		}
		if err == nil || !strings.Contains(err.Error(), rijec) || !strings.Contains(err.Error(), "pokušaj ponovno") {
			t.Errorf("bez tablice %s: očekivana poruka s %q i „pokušaj ponovno”, dobiveno %v", tablica, rijec, err)
		}
	}
	provjeri("blagdani", "blagdani", func() error { _, err := svc.Kalendar(ctx); return err })
	provjeri("obracun_postavke", "radno vrijeme", func() error { _, err := svc.Kalendar(ctx); return err })
	provjeri("obracun_postavke", "radno vrijeme", func() error { _, err := svc.RadnoVrijeme(ctx); return err })
	provjeri("koeficijenti", "koeficijenti", func() error { _, err := svc.Koeficijenti(ctx); return err })
}
