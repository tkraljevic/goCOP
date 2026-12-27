package repository

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/sadrzaj"
)

// Brisanje nacrta prijave: (1) uspješno brisanje miče nacrt i fotografije,
// (2) neuspjelo brisanje (pad nakon DELETE, prije Commit) čuva i nacrt i
// fotografije koje se i dalje mogu otvoriti, (3) brisanje primljeno s drugog
// računala uklanja nacrt kao dosad, i (4) kvar brisanja fotografije poslije
// Commit samo zapisuje razlog u dnevnik, a nacrt ostaje obrisan.
func TestBrisanjeNacrtaPrijaveCuvaFotografijePriKvaru(t *testing.T) {
	ctx := context.Background()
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

	rec := ledger.New(baza, "cvor-a")
	repo := NewPrijavaRepository(baza, rec)

	spremiNacrt := func(id, slikaID string, jpg []byte) *models.PrijavaSTerena {
		t.Helper()
		p := &models.PrijavaSTerena{
			ID: id, UserID: "u-1", Ime: "Ana Anić", Sektor: "B", AreaID: 16,
			Vrsta: models.PrijavaObavijest, Naslov: "Nacrt " + id, Opis: "opis",
			Datum:  time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC),
			Status: models.PrijavaNacrt,
			Slike:  []models.SlikaPrijave{{ID: slikaID, Bajtova: len(jpg), Sadrzaj: sadrzaj.Otisak(jpg)}},
		}
		if err := repo.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		if err := repo.SaveSlika(ctx, slikaID, p, jpg); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 1. Uspješno brisanje: nacrt nestaje, spomenik je u knjizi, fotografija je obrisana
	jpg1 := []byte("prva fotografija nacrta")
	spremiNacrt("nacrt-1", "sl-1", jpg1)
	if err := repo.Delete(ctx, "nacrt-1"); err != nil {
		t.Fatalf("uspješno brisanje: %v", err)
	}
	if p, err := repo.Get(ctx, "nacrt-1"); err != nil || p != nil {
		t.Fatalf("obrisani nacrt ostao u bazi: %+v, %v", p, err)
	}
	if b, err := repo.Slika(ctx, "sl-1"); err != nil || len(b) != 0 {
		t.Errorf("fotografija obrisanog nacrta ostala u spremištu: %d bajtova, %v", len(b), err)
	}
	// Brisanje nepostojećeg nacrta ne vraća grešku
	if err := repo.Delete(ctx, "nema-ga"); err != nil {
		t.Errorf("brisanje nepostojećeg: %v", err)
	}

	// 2. Neuspjelo brisanje (pad pri upisu spomenika u knjigu nakon DELETE):
	//    transakcija se poništava, a fotografije MORAJU ostati i moći se otvoriti!
	jpg2 := []byte("druga fotografija koja mora prezivjeti kvar")
	spremiNacrt("nacrt-2", "sl-2", jpg2)
	if _, err := baza.Exec(`CREATE TRIGGER kvar_knjige BEFORE INSERT ON record_versions
		WHEN NEW.entity = 'prijave' AND NEW.archived = 1
		BEGIN SELECT RAISE(ABORT, 'kvar knjige verzija'); END`); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, "nacrt-2"); err == nil {
		t.Fatal("brisanje uz okidač kvara moralo je vratiti grešku")
	}
	if _, err := baza.Exec(`DROP TRIGGER kvar_knjige`); err != nil {
		t.Fatal(err)
	}
	if p, err := repo.Get(ctx, "nacrt-2"); err != nil || p == nil {
		t.Fatalf("nacrt nije smio nestati pri neuspjelom brisanju: %+v, %v", p, err)
	}
	if b, err := repo.Slika(ctx, "sl-2"); err != nil || string(b) != string(jpg2) {
		t.Fatalf("fotografija nacrta izgubljena pri neuspjelom brisanju: %q, %v", b, err)
	}

	// Kvar već na DELETE FROM prijave također čuva fotografije
	if _, err := baza.Exec(`CREATE TRIGGER kvar_brisanja BEFORE DELETE ON prijave
		BEGIN SELECT RAISE(ABORT, 'zabrana brisanja'); END`); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, "nacrt-2"); err == nil {
		t.Fatal("brisanje uz zabranu DELETE moralo je vratiti grešku")
	}
	if _, err := baza.Exec(`DROP TRIGGER kvar_brisanja`); err != nil {
		t.Fatal(err)
	}
	if b, err := repo.Slika(ctx, "sl-2"); err != nil || string(b) != string(jpg2) {
		t.Fatalf("fotografija izgubljena pri greški DELETE: %q, %v", b, err)
	}

	// 3. Brisanje primljeno s drugog računala: čvor B prima nacrt pa spomenik
	//    brisanja s čvora A i briše nacrt iz svoje baze kao dosad.
	bazaB, err := db.BazaIzPredloska(filepath.Join(dir, "cvor-b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer bazaB.Close()
	recB := ledger.New(bazaB, "cvor-b")
	repoB := NewPrijavaRepository(bazaB, recB)
	primijeni := func() {
		t.Helper()
		verzije, err := rec.Since(ctx, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := recB.Apply(ctx, verzije); err != nil {
			t.Fatalf("recB.Apply: %v", err)
		}
		if err := ApplyVersions(ctx, bazaB, recB, verzije); err != nil {
			t.Fatalf("ApplyVersions: %v", err)
		}
	}
	primijeni()
	if p, err := repoB.Get(ctx, "nacrt-2"); err != nil || p == nil {
		t.Fatalf("čvor B nije primio nacrt-2: %+v, %v", p, err)
	}
	if err := repo.Delete(ctx, "nacrt-2"); err != nil {
		t.Fatalf("brisanje nacrt-2 na čvoru A: %v", err)
	}
	primijeni()
	if p, err := repoB.Get(ctx, "nacrt-2"); err != nil || p != nil {
		t.Errorf("brisanje primljeno s drugog računala nije maknulo nacrt-2: %+v, %v", p, err)
	}

	// 4. Kad brisanje fotografije padne tek poslije Commit (npr. zatvoreno ili
	//    neispravno spremište), nacrt je svejedno obrisan, a greška ide u dnevnik.
	jpg3 := []byte("treca fotografija")
	spremiNacrt("nacrt-3", "sl-3", jpg3)
	// Zatvori spremište -> OdveziUlogu pada? OtisakZapisaPoUlozi na zatvorenom
	// vraća "", pa za stvarnu grešku OdveziUlogu stavimo okidač u sadrzaj.db.
	spDB, err := sql.Open("sqlite", filepath.Join(dir, "sadrzaj.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer spDB.Close()
	if _, err := spDB.Exec(`CREATE TRIGGER kvar_veze BEFORE DELETE ON sadrzaj_veze
		BEGIN SELECT RAISE(ABORT, 'kvar spremista'); END`); err != nil {
		t.Fatal(err)
	}
	var dnevnik bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&dnevnik)
	defer log.SetOutput(stari)
	if err := repo.Delete(ctx, "nacrt-3"); err != nil {
		t.Fatalf("nacrt mora biti obrisan i kad brisanje fotografije padne: %v", err)
	}
	if _, err := spDB.Exec(`DROP TRIGGER kvar_veze`); err != nil {
		t.Fatal(err)
	}
	if p, err := repo.Get(ctx, "nacrt-3"); err != nil || p != nil {
		t.Errorf("nacrt-3 nije obrisan: %+v, %v", p, err)
	}
	if !strings.Contains(dnevnik.String(), "brisanje fotografije") {
		t.Errorf("kvar brisanja fotografije nije zapisan u dnevnik: %q", dnevnik.String())
	}

	// 5. Zatvorena baza prijave -> Delete vraća grešku
	zatBaza, err := db.BazaIzPredloska(filepath.Join(dir, "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	repoZat := NewPrijavaRepository(zatBaza, ledger.New(zatBaza, "cvor-z"))
	_ = zatBaza.Close()
	if err := repoZat.Delete(ctx, "nacrt-1"); err == nil {
		t.Error("zatvorena baza mora vratiti grešku na Delete")
	}
}
