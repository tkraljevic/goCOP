package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/prognoza"
	"gocop/internal/sadrzaj"
)

// cvorZaIstodobniTest otvara bazu s istim postavkama kao u radu (WAL i
// transakcija s pravom pisanja od početka) kako bi dva istodobna upisa u
// knjigu radila u stvarnim uvjetima.
func cvorZaIstodobniTest(t *testing.T, ime string) (*sql.DB, *ledger.Recorder, *sql.DB) {
	t.Helper()
	dir := t.TempDir()
	put := filepath.Join(dir, "gocop.db")
	if err := db.UpisiPredlozak(put); err != nil {
		t.Fatal(err)
	}
	baza, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	pb, err := prognoza.Otvori(filepath.Join(dir, "prognoze.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pb.Close() })
	return baza, ledger.New(baza, ime), pb
}

// Kad drugi upis u zajednički kanal već drži pravo pisanja i dovrši ga dok
// objaviPrognozu ili upisiUKazalo pokušavaju upisati model, izdanje ili
// kazalo arhive, njihova verzija mora nastati tek nakon tog upisa: imati veću
// oznaku (pa je razmjena iza te granice pošalje) i zamjenjivati zadnju
// verziju istog zapisa.
func TestIstodobniUpisKnjigeRedoslijed(t *testing.T) {
	ctx := context.Background()
	cekaj := func(t *testing.T, done <-chan error) {
		t.Helper()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("upis nije uspio: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("upis nije završio u roku")
		}
	}
	provjeriIzaGranice := func(t *testing.T, rec *ledger.Recorder, granica, ocekivana string) {
		t.Helper()
		if ocekivana <= granica {
			t.Errorf("verzija %s upisana je iza potvrđenog %s, a ima manju ili jednaku oznaku", ocekivana, granica)
		}
		delta, err := rec.Delta(ctx, map[string]string{ledger.FrontierKey(rec.Cvor(), ""): granica}, nil, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range delta {
			if v.VersionID == ocekivana {
				return
			}
		}
		t.Errorf("razmjena iza granice %s ne šalje verziju %s (dobiveno %d verzija)", granica, ocekivana, len(delta))
	}

	pripremiPrognozu := func(t *testing.T, pb *sql.DB, sada int64, v float64) *prognoza.Ishod {
		t.Helper()
		ishod := &prognoza.Ishod{Sada: sada, Izdane: []prognoza.Izdana{{
			Letva: "primjer-1", Velicina: "vodostaj", Izdano: sada, Ciljni: sada + 1,
			Vrijednost: v, Dolje: v - 2, Gore: v + 2, Model: "lanac",
		}}}
		if err := (&prognoza.Osvjezivac{Baza: pb, Cvor: "cop-primjer"}).Zapisi(ishod); err != nil {
			t.Fatal(err)
		}
		return ishod
	}

	t.Run("model i izdanje uz drugi upis", func(t *testing.T) {
		baza, rec, pb := cvorZaIstodobniTest(t, "primjer-a")
		if _, err := pb.Exec(`INSERT INTO pojasi (letva, velicina, pojas_od, pojas_do, odsjecak, r, rasap, sati, namjesteno) VALUES ('primjer-1','vodostaj',0,1000,1.5,0.9,3,5000,'2026-09-30')`); err != nil {
			t.Fatal(err)
		}
		ishod := pripremiPrognozu(t, pb, 2000, 120)

		tx1, err := baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			done <- objaviPrognozu(ctx, baza, rec, pb, nil, ishod, "cop-primjer")
		}()
		time.Sleep(40 * time.Millisecond)
		vDrugi, err := rec.Record(ctx, tx1, "stations", "st-druga", map[string]string{"id": "st-druga"})
		if err != nil {
			tx1.Rollback()
			t.Fatal(err)
		}
		if err := tx1.Commit(); err != nil {
			t.Fatal(err)
		}
		cekaj(t, done)

		vModel, err := rec.Latest(ctx, prognoza.EntitetModela, prognoza.KljucModela)
		if err != nil {
			t.Fatal(err)
		}
		vIzdanje, err := rec.Latest(ctx, prognoza.EntitetIzdanja, strconv.FormatInt(ishod.Sada, 10))
		if err != nil {
			t.Fatal(err)
		}
		provjeriIzaGranice(t, rec, vDrugi, vModel.VersionID)
		provjeriIzaGranice(t, rec, vDrugi, vIzdanje.VersionID)
		if vIzdanje.VersionID <= vModel.VersionID {
			t.Errorf("izdanje %s nije iza modela %s", vIzdanje.VersionID, vModel.VersionID)
		}
	})

	t.Run("izdanje bez promjene modela uz drugi upis", func(t *testing.T) {
		baza, rec, pb := cvorZaIstodobniTest(t, "primjer-b")
		if _, err := pb.Exec(`INSERT INTO pojasi (letva, velicina, pojas_od, pojas_do, odsjecak, r, rasap, sati, namjesteno) VALUES ('primjer-1','vodostaj',0,1000,1.5,0.9,3,5000,'2026-09-30')`); err != nil {
			t.Fatal(err)
		}
		ishod1 := pripremiPrognozu(t, pb, 2000, 120)
		if err := objaviPrognozu(ctx, baza, rec, pb, nil, ishod1, "cop-primjer"); err != nil {
			t.Fatal(err)
		}
		ishod2 := pripremiPrognozu(t, pb, 2001, 125)

		tx1, err := baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			done <- objaviPrognozu(ctx, baza, rec, pb, nil, ishod2, "cop-primjer")
		}()
		time.Sleep(40 * time.Millisecond)
		vDrugi, err := rec.Record(ctx, tx1, "stations", "st-druga", map[string]string{"id": "st-druga"})
		if err != nil {
			tx1.Rollback()
			t.Fatal(err)
		}
		if err := tx1.Commit(); err != nil {
			t.Fatal(err)
		}
		cekaj(t, done)

		vIzdanje, err := rec.Latest(ctx, prognoza.EntitetIzdanja, strconv.FormatInt(ishod2.Sada, 10))
		if err != nil {
			t.Fatal(err)
		}
		provjeriIzaGranice(t, rec, vDrugi, vIzdanje.VersionID)
	})

	t.Run("istodobni model ne udvostrucuje verziju", func(t *testing.T) {
		baza, rec, pb := cvorZaIstodobniTest(t, "primjer-c")
		if _, err := pb.Exec(`INSERT INTO pojasi (letva, velicina, pojas_od, pojas_do, odsjecak, r, rasap, sati, namjesteno) VALUES ('primjer-1','vodostaj',0,1000,1.5,0.9,3,5000,'2026-09-30')`); err != nil {
			t.Fatal(err)
		}
		pm, otisak, err := prognoza.SastaviModel(pb)
		if err != nil {
			t.Fatal(err)
		}
		om, err := prognoza.Zamotaj(prognoza.Omotnica{Cvor: "cop-primjer", Otisak: otisak}, pm)
		if err != nil {
			t.Fatal(err)
		}
		ishod := pripremiPrognozu(t, pb, 2000, 120)

		tx1, err := baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			done <- objaviPrognozu(ctx, baza, rec, pb, nil, ishod, "cop-primjer")
		}()
		time.Sleep(40 * time.Millisecond)
		if _, err := rec.Record(ctx, tx1, prognoza.EntitetModela, prognoza.KljucModela, om); err != nil {
			tx1.Rollback()
			t.Fatal(err)
		}
		if err := tx1.Commit(); err != nil {
			t.Fatal(err)
		}
		cekaj(t, done)

		povijest, err := rec.History(ctx, prognoza.EntitetModela, prognoza.KljucModela)
		if err != nil {
			t.Fatal(err)
		}
		if len(povijest) != 1 {
			t.Errorf("isti model upisan %d puta umjesto jednom", len(povijest))
		}
	})

	t.Run("kazalo arhive uz drugi upis i isti zapis", func(t *testing.T) {
		baza, rec, _ := cvorZaIstodobniTest(t, "primjer-d")
		sp, err := sadrzaj.Otvori("")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := sp.Zatvori(); err != nil {
				t.Error(err)
			}
		})
		a := &razmjenaArhive{baza: baza, rec: rec, sp: sp, javljeno: map[string]bool{}}
		p := arhiva.UPaketu{Letva: "primjer-letva", Izdanje: 2, Otisak: "otisak-2", Nizova: 1, Zapisa: 10, Od: "2026-01-01", Do: "2026-01-02"}

		tx1, err := baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			done <- a.upisiUKazalo(ctx, p, []byte("paket primjer v2"), ledger.ChannelArhiva+"/0/0")
		}()
		time.Sleep(40 * time.Millisecond)
		vPrvi, err := rec.Record(ctx, tx1, EntitetArhive, p.Letva, paketUKnjizi{
			Letva: p.Letva, Izdanje: 1, Otisak: "otisak-1", Sadrzaj: "s1", Izdao: rec.Cvor(), Kanal: ledger.ChannelArhiva + "/0/0",
		})
		if err != nil {
			tx1.Rollback()
			t.Fatal(err)
		}
		if err := tx1.Commit(); err != nil {
			t.Fatal(err)
		}
		cekaj(t, done)

		vDrugi, err := rec.Latest(ctx, EntitetArhive, p.Letva)
		if err != nil {
			t.Fatal(err)
		}
		provjeriIzaGranice(t, rec, vPrvi, vDrugi.VersionID)
		if vDrugi.Supersedes != vPrvi {
			t.Errorf("kazalo v2 zamjenjuje %q umjesto %q", vDrugi.Supersedes, vPrvi)
		}
	})
}

// Greške otvaranja transakcije, čitanja ili upisa u knjigu i greške baze
// prognoza uredno se vraćaju i ne ostavljaju polovičan upis u knjizi.
func TestUpisRazmjeneGreske(t *testing.T) {
	ctx := context.Background()
	baza, rec, pb := cvorZaIstodobniTest(t, "primjer-greske")
	if _, err := pb.Exec(`INSERT INTO pojasi (letva, velicina, pojas_od, pojas_do, odsjecak, r, rasap, sati, namjesteno) VALUES ('primjer-1','vodostaj',0,1000,1.5,0.9,3,5000,'2026-09-30')`); err != nil {
		t.Fatal(err)
	}
	ishod := &prognoza.Ishod{Sada: 2100, Izdane: []prognoza.Izdana{{
		Letva: "primjer-1", Velicina: "vodostaj", Izdano: 2100, Ciljni: 2101,
		Vrijednost: 100, Dolje: 98, Gore: 102, Model: "lanac",
	}}}
	if err := (&prognoza.Osvjezivac{Baza: pb, Cvor: "cop-primjer"}).Zapisi(ishod); err != nil {
		t.Fatal(err)
	}

	// Greška čitanja oborina ne ruši objavu, a zatvorena baza prognoza ruši SastaviModel
	obZatvorena := baziOborina(t)
	obZatvorena.Close()
	if err := objaviPrognozu(ctx, baza, rec, pb, obZatvorena, ishod, "cop-primjer"); err != nil {
		t.Fatalf("greška oborina ne smije srušiti objavu: %v", err)
	}

	// Kad padne upis izdanja, cijela transakcija (uključujući novi model) se vraća
	baza2, rec2, pb2 := cvorZaIstodobniTest(t, "primjer-rollback")
	if _, err := pb2.Exec(`INSERT INTO pojasi (letva, velicina, pojas_od, pojas_do, odsjecak, r, rasap, sati, namjesteno) VALUES ('primjer-1','vodostaj',0,1000,1.5,0.9,3,5000,'2026-09-30')`); err != nil {
		t.Fatal(err)
	}
	if err := (&prognoza.Osvjezivac{Baza: pb2, Cvor: "cop-primjer"}).Zapisi(ishod); err != nil {
		t.Fatal(err)
	}
	if _, err := baza2.Exec(`CREATE TRIGGER kvar_izdanja BEFORE INSERT ON record_versions WHEN NEW.entity = 'prognoza_izdanje' BEGIN SELECT RAISE(ABORT, 'kvar izdanja'); END`); err != nil {
		t.Fatal(err)
	}
	if err := objaviPrognozu(ctx, baza2, rec2, pb2, nil, ishod, "cop-primjer"); err == nil {
		t.Error("očekivana greška upisa izdanja")
	}
	if h, err := rec2.History(ctx, prognoza.EntitetModela, prognoza.KljucModela); err != nil || len(h) != 0 {
		t.Errorf("model je ostao u knjizi nakon neuspjelog upisa izdanja: %d (%v)", len(h), err)
	}

	// Greška čitanja zadnjeg modela (nedostaje record_versions) ruši upisiModelAkoTreba
	bazaBezTablice, recBezTablice, _ := cvorZaIstodobniTest(t, "primjer-bez")
	if _, err := bazaBezTablice.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if err := objaviPrognozu(ctx, bazaBezTablice, recBezTablice, pb, nil, ishod, "cop-primjer"); err == nil {
		t.Error("očekivana greška bez tablice record_versions")
	}

	// Greška SastaviIzdanje (nedostaje tablica izdane u bazi prognoza)
	if _, err := pb2.Exec(`DROP TABLE izdane`); err != nil {
		t.Fatal(err)
	}
	if err := objaviPrognozu(ctx, baza, rec, pb2, nil, ishod, "cop-primjer"); err == nil {
		t.Error("očekivana greška SastaviIzdanje")
	}

	// Zatvorena baza prognoza ruši SastaviModel
	pb2.Close()
	if err := objaviPrognozu(ctx, baza, rec, pb2, nil, ishod, "cop-primjer"); err == nil {
		t.Error("očekivana greška zatvorene baze prognoza")
	}

	// Zatvorena baza knjige ruši BeginTx u objaviPrognozu i upisiUKazalo
	bazaZatvorena, recZatvorena, _ := cvorZaIstodobniTest(t, "primjer-zatv")
	bazaZatvorena.Close()
	if err := objaviPrognozu(ctx, bazaZatvorena, recZatvorena, pb, nil, ishod, "cop-primjer"); err == nil {
		t.Error("očekivana greška zatvorene baze u objaviPrognozu")
	}

	sp, err := sadrzaj.Otvori("")
	if err != nil {
		t.Fatal(err)
	}
	a := &razmjenaArhive{baza: bazaZatvorena, rec: recZatvorena, sp: sp, javljeno: map[string]bool{}}
	p := arhiva.UPaketu{Letva: "primjer-letva", Izdanje: 1, Otisak: "o1"}
	if err := a.upisiUKazalo(ctx, p, []byte("paket"), ledger.ChannelArhiva+"/0/0"); err == nil {
		t.Error("očekivana greška zatvorene baze u upisiUKazalo")
	}
	if err := sp.Zatvori(); err != nil {
		t.Fatal(err)
	}
	a.baza, a.rec = baza, rec
	if err := a.upisiUKazalo(ctx, p, []byte("paket"), ledger.ChannelArhiva+"/0/0"); err == nil {
		t.Error("očekivana greška zatvorenog spremišta u upisiUKazalo")
	}
}
