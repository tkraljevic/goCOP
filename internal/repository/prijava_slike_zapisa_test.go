package repository

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/sadrzaj"
)

// Ista oznaka fotografije stoji na dvije prijave (npr. prijava stigla s
// drugog računala s istim opisom fotografije). Brisanje fotografije jedne
// prijave ne dira fotografiju druge, a rok čuvanja briše po prijavi.
func TestFotografijaSeBriseSamoSPrijave(t *testing.T) {
	dir := t.TempDir()
	baza, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	sp, err := sadrzaj.Otvori(filepath.Join(dir, "sadrzaj.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Zatvori() //nolint:errcheck // privremeno spremište testa
	prijasnje := Spremiste()
	SetSpremiste(sp)
	defer SetSpremiste(prijasnje)
	ctx := context.Background()
	repo := NewPrijavaRepository(baza, ledger.New(baza, "cvor"))

	jpg := []byte("fotografija prve prijave")
	staro := time.Now().AddDate(0, 0, -400)
	spremi := func(id string, objavljeno *time.Time) {
		t.Helper()
		p := &models.PrijavaSTerena{ID: id, UserID: "u-" + id, Sektor: "B", AreaID: 16, Vrsta: models.PrijavaObavijest,
			Naslov: "Proba", Opis: "x", Datum: time.Now(), Status: models.PrijavaObjavljena, ObjavljenoAt: objavljeno,
			Slike: []models.SlikaPrijave{{ID: "s1", Bajtova: len(jpg), Sadrzaj: sadrzaj.Otisak(jpg)}}}
		if err := repo.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		if err := repo.SaveSlika(ctx, "s1", p, jpg); err != nil {
			t.Fatal(err)
		}
	}
	sad := time.Now()
	spremi("p1", &sad)
	spremi("p2", &staro)

	if err := repo.DeleteSlika(ctx, "p2", "s1"); err != nil {
		t.Fatal(err)
	}
	if sp.OtisakZapisaPoUlozi(ctx, EntityPrijave, "p1", ulogaSlike("s1")) == "" {
		t.Fatal("brisanje uz drugu prijavu odvezalo fotografiju prve")
	}
	if b, err := repo.Slika(ctx, "s1"); err != nil || string(b) != string(jpg) {
		t.Fatalf("fotografija prve prijave nakon brisanja uz drugu: %q %v", b, err)
	}
	if err := repo.DeleteSlika(ctx, "p2", "s1"); err != nil {
		t.Errorf("ponovno brisanje već maknute: %v", err)
	}

	// rok čuvanja: starija prijava više nema što maknuti, novija ostaje
	if n, err := repo.ObrisiStareSlike(ctx, time.Now().AddDate(0, 0, -180)); err != nil || n != 0 {
		t.Errorf("rok čuvanja: %d %v", n, err)
	}
	if n, err := repo.ObrisiStareSlike(ctx, time.Now().Add(time.Hour)); err != nil || n != 1 {
		t.Errorf("rok čuvanja nakon objave obje: %d %v", n, err)
	}
	if b, err := repo.Slika(ctx, "s1"); err != nil || len(b) != 0 {
		t.Errorf("fotografija ostala nakon roka: %d bajtova, %v", len(b), err)
	}

	// bez spremišta nema se što brisati
	SetSpremiste(nil)
	if err := repo.DeleteSlika(ctx, "p1", "s1"); err != nil {
		t.Errorf("brisanje bez spremišta: %v", err)
	}
	if n, err := repo.ObrisiStareSlike(ctx, time.Now()); err != nil || n != 0 {
		t.Errorf("brisanje starih bez spremišta: %d %v", n, err)
	}
}

// ObrisiStareSlike broji samo fotografije koje su stvarno uklonjene s diska:
// ponovno pokretanje (ReplaySurface) za staru prijavu čijih slika više nema,
// veza bez datoteke na disku i fotografija koju još drži novija prijava ne
// smiju povećati broj obrisanih.
func TestObrisiStareSlikeBrojiSamoObrisaneSDiska(t *testing.T) {
	dir := t.TempDir()
	baza, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	sp, err := sadrzaj.Otvori(filepath.Join(dir, "sadrzaj.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Zatvori() //nolint:errcheck // privremeno spremište testa
	prijasnje := Spremiste()
	SetSpremiste(sp)
	defer SetSpremiste(prijasnje)

	ctx := context.Background()
	rec := ledger.New(baza, "cvor-proba")
	repo := NewPrijavaRepository(baza, rec)

	staro := time.Now().AddDate(0, 0, -400)
	svjeze := time.Now().Add(-time.Hour)
	jpgStara := []byte("izmišljena stara fotografija")
	jpgZajednicka := []byte("izmišljena zajednička fotografija")
	otNedostaje := sadrzaj.Otisak([]byte("fotografija koja nikad nije stigla"))

	spremi := func(id string, objavljeno time.Time, slike []models.SlikaPrijave) *models.PrijavaSTerena {
		t.Helper()
		p := &models.PrijavaSTerena{
			ID: id, UserID: "u-1", Sektor: "B", AreaID: 16, Vrsta: models.PrijavaObavijest,
			Naslov: "Prijava " + id, Opis: "opis", Datum: objavljeno,
			Status: models.PrijavaObjavljena, ObjavljenoAt: &objavljeno, Slike: slike,
		}
		if err := repo.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 1. Stara prijava s fotografijom na disku i jednom vezom bez datoteke
	pStara := spremi("p-stara", staro, []models.SlikaPrijave{
		{ID: "s-disk", Bajtova: len(jpgStara), Sadrzaj: sadrzaj.Otisak(jpgStara)},
		{ID: "s-nema", Bajtova: 34, Sadrzaj: otNedostaje},
	})
	if err := repo.SaveSlika(ctx, "s-disk", pStara, jpgStara); err != nil {
		t.Fatal(err)
	}
	if err := sp.Vezi(ctx, otNedostaje, sadrzaj.Veza{Entitet: EntityPrijave, EntitetID: pStara.ID, Uloga: ulogaSlike("s-nema")}); err != nil {
		t.Fatal(err)
	}

	// 2. Zajednička fotografija na staroj i svježoj prijavi
	pZajStara := spremi("p-zaj-stara", staro, []models.SlikaPrijave{
		{ID: "s-zaj", Bajtova: len(jpgZajednicka), Sadrzaj: sadrzaj.Otisak(jpgZajednicka)},
	})
	if err := repo.SaveSlika(ctx, "s-zaj", pZajStara, jpgZajednicka); err != nil {
		t.Fatal(err)
	}
	pZajSvjeza := spremi("p-zaj-svjeza", svjeze, []models.SlikaPrijave{
		{ID: "s-zaj", Bajtova: len(jpgZajednicka), Sadrzaj: sadrzaj.Otisak(jpgZajednicka)},
	})
	if err := repo.SaveSlika(ctx, "s-zaj", pZajSvjeza, jpgZajednicka); err != nil {
		t.Fatal(err)
	}

	granica := time.Now().AddDate(0, 0, -180)
	// Prvo brisanje: uklanja se samo s-disk; s-nema nije bila na disku, a s-zaj
	// još drži svježa prijava.
	n, err := repo.ObrisiStareSlike(ctx, granica)
	if err != nil || n != 1 {
		t.Fatalf("prvo brisanje starih slika: n=%d err=%v, želim n=1", n, err)
	}
	if sp.Ima(ctx, sadrzaj.Otisak(jpgStara)) {
		t.Error("stara fotografija ostala na disku")
	}
	if !sp.Ima(ctx, sadrzaj.Otisak(jpgZajednicka)) {
		t.Error("zajednička fotografija obrisana iako je drži svježa prijava")
	}

	// Ponovno pokretanje (ReplaySurface) i novo brisanje: nijedna fotografija
	// nije na disku za stare prijave, pa broj mora biti 0.
	if _, err := ReplaySurface(ctx, baza, rec); err != nil {
		t.Fatalf("ReplaySurface: %v", err)
	}
	n, err = repo.ObrisiStareSlike(ctx, granica)
	if err != nil || n != 0 {
		t.Fatalf("brisanje nakon ponovnog pokretanja: n=%d err=%v, želim n=0", n, err)
	}

	// Kad i svježa prijava prijeđe rok, zajednička fotografija se stvarno briše.
	n, err = repo.ObrisiStareSlike(ctx, time.Now().Add(time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("brisanje kad istekne i svježa prijava: n=%d err=%v, želim n=1", n, err)
	}
	if sp.Ima(ctx, sadrzaj.Otisak(jpgZajednicka)) {
		t.Error("zajednička fotografija ostala na disku kad su obje istekle")
	}

	// Greška pri brisanju veze iz spremišta vraća grešku, a ne pripisuje brisanje.
	jpgKvar := []byte("izmišljena fotografija za kvar")
	pKvar := spremi("p-kvar", staro, []models.SlikaPrijave{
		{ID: "s-kvar", Bajtova: len(jpgKvar), Sadrzaj: sadrzaj.Otisak(jpgKvar)},
	})
	if err := repo.SaveSlika(ctx, "s-kvar", pKvar, jpgKvar); err != nil {
		t.Fatal(err)
	}
	spDB, err := sql.Open("sqlite", filepath.Join(dir, "sadrzaj.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer spDB.Close()
	if _, err := spDB.Exec(`CREATE TRIGGER kvar_stare_veze BEFORE DELETE ON sadrzaj_veze
		BEGIN SELECT RAISE(ABORT, 'kvar spremišta'); END`); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.ObrisiStareSlike(ctx, granica); err == nil || n != 0 {
		t.Errorf("kvar spremišta mora vratiti grešku i n=0: n=%d err=%v", n, err)
	}
	if _, err := spDB.Exec(`DROP TRIGGER kvar_stare_veze`); err != nil {
		t.Fatal(err)
	}

	// Greška upita nad zatvorenom bazom vraća grešku.
	zatBaza, err := db.BazaIzPredloska(filepath.Join(dir, "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	repoZat := NewPrijavaRepository(zatBaza, ledger.New(zatBaza, "cvor-z"))
	_ = zatBaza.Close()
	if n, err := repoZat.ObrisiStareSlike(ctx, granica); err == nil || n != 0 {
		t.Errorf("zatvorena baza mora vratiti grešku i n=0: n=%d err=%v", n, err)
	}
}
