package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Zapis dnevnika COP-a, novi dnevnik i novi nacrt akta iz istog obrasca
// upisuju se jednom; ako su u međuvremenu obrisani, ponovno slanje javlja
// ErrObrazacUpisan i ne vraća ih na površinu.
func TestObrazacJednomZapisiAktIDnevnik(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaOcitanja(t)
	jRepo := NewJournalRepository(o.baza, o.rec)
	aRepo := NewAktiRepository(o.baza, o.rec)

	dan := time.Date(2026, 4, 2, 0, 0, 0, 0, models.Zagreb)
	cop := &models.Journal{ID: uuid.NewString(), CentarSektor: "P", Kind: models.JournalKindDefense, Title: "COP Primjerovo", Year: 2026, StartedAt: &dan}
	if err := jRepo.SaveJournal(ctx, cop); err != nil {
		t.Fatal(err)
	}

	// 1. Zapis u dnevniku COP-a
	eID := models.ZapisIzObrasca("cop-zapis", "osoba-1", cop.ID+"|o1").String()
	e := &models.JournalEntry{ID: eID, JournalID: cop.ID, Date: dan, Kind: models.EntryKindReport, Text: "porast vodostaja", UserID: "osoba-1", UserName: "Iva Ivić"}
	if err := jRepo.SaveEntryJednom(ctx, e); err != nil || e.Number != 1 {
		t.Fatalf("prvi zapis: num=%d err=%v", e.Number, err)
	}
	e2 := &models.JournalEntry{ID: eID, JournalID: cop.ID, Date: dan, Kind: models.EntryKindReport, Text: "porast vodostaja", UserID: "osoba-1", UserName: "Iva Ivić"}
	if err := jRepo.SaveEntryJednom(ctx, e2); !errors.Is(err, ErrObrazacUpisan) || e2.Number != 0 {
		t.Fatalf("drugi zapis: num=%d err=%v", e2.Number, err)
	}
	// Obrisan (arhiviran) zapis u knjizi vraća ErrObrazacUpisan i ne vraća se
	if _, err := o.baza.Exec(`DELETE FROM journal_entries WHERE id = ?`, eID); err != nil {
		t.Fatal(err)
	}
	if _, err := o.rec.Archive(ctx, o.baza, EntityJournalEntries, eID, e); err != nil {
		t.Fatal(err)
	}
	if err := jRepo.SaveEntryJednom(ctx, e2); !errors.Is(err, ErrObrazacUpisan) {
		t.Fatalf("obrisan zapis: %v", err)
	}

	// 2. Novi dnevnik usluge
	dID := models.ZapisIzObrasca("dnevnik", "osoba-1", "o2").String()
	d := &models.Journal{ID: dID, AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "Kanali", Year: 2026}
	if err := jRepo.SaveJournalJednom(ctx, d); err != nil {
		t.Fatalf("prvi dnevnik: %v", err)
	}
	if err := jRepo.SaveJournalJednom(ctx, &models.Journal{ID: dID, AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "Kanali", Year: 2026}); !errors.Is(err, ErrObrazacUpisan) {
		t.Fatalf("drugi dnevnik: %v", err)
	}
	if _, err := jRepo.ArhivirajDnevnik(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := jRepo.SaveJournalJednom(ctx, &models.Journal{ID: dID, AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "Kanali", Year: 2026}); !errors.Is(err, ErrObrazacUpisan) {
		t.Fatalf("obrisan dnevnik: %v", err)
	}

	// 3. Novi nacrt akta
	aID := models.ZapisIzObrasca("akt", "osoba-1", "o3").String()
	noviAkt := func() *models.Akt {
		return &models.Akt{
			ID: aID, Sektor: "P", AreaID: 1, Godina: 2026, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
			StationID: letvaPrimjerovo, StationName: "Primjerovo", Vrijedi: dan, Status: models.AktNacrt,
			Dionice: []models.AktDionica{{Code: "P.1.1", Opis: "rijeka Primjerica"}},
		}
	}
	if err := aRepo.SaveNacrtJednom(ctx, &models.Akt{ID: aID, Status: models.AktOvjeren, Broj: 1}); err == nil || errors.Is(err, ErrObrazacUpisan) {
		t.Fatalf("ovjeren akt kao nacrt: %v", err)
	}
	if err := aRepo.SaveNacrtJednom(ctx, noviAkt()); err != nil {
		t.Fatalf("prvi nacrt: %v", err)
	}
	if err := aRepo.SaveNacrtJednom(ctx, noviAkt()); !errors.Is(err, ErrObrazacUpisan) {
		t.Fatalf("drugi nacrt: %v", err)
	}
	if err := aRepo.DeleteAkt(ctx, aID); err != nil {
		t.Fatal(err)
	}
	if err := aRepo.SaveNacrtJednom(ctx, noviAkt()); !errors.Is(err, ErrObrazacUpisan) {
		t.Fatalf("obrisan nacrt: %v", err)
	}
}

// Kvarovi baze (prekinut kontekst, nedostajuća tablica, okidač koji odbija upis)
// vraćaju stvarnu grešku, nikad ErrObrazacUpisan.
func TestObrazacJednomZapisiKvaroviBaze(t *testing.T) {
	zatvorena, prekini := context.WithCancel(context.Background())
	prekini()
	dan := time.Date(2026, 4, 2, 0, 0, 0, 0, models.Zagreb)
	for _, s := range []struct {
		naziv, kvar string
		ctx         context.Context
	}{
		{"prekinut kontekst", "", zatvorena},
		{"nema knjige", `ALTER TABLE record_versions RENAME TO rv_x`, t.Context()},
		{"nema tablica", `ALTER TABLE journal_entries RENAME TO je_x; ALTER TABLE journals RENAME TO j_x; ALTER TABLE akti RENAME TO a_x`, t.Context()},
		{"okidači odbijaju upis", `
			CREATE TRIGGER odbij_je BEFORE INSERT ON journal_entries BEGIN SELECT RAISE(ABORT, 'ne'); END;
			CREATE TRIGGER odbij_j BEFORE INSERT ON journals BEGIN SELECT RAISE(ABORT, 'ne'); END;
			CREATE TRIGGER odbij_a BEFORE INSERT ON akti BEGIN SELECT RAISE(ABORT, 'ne'); END`, t.Context()},
		{"okidač odbija kanal dnevnika", `CREATE TRIGGER odbij_j_upd BEFORE UPDATE ON journals BEGIN SELECT RAISE(ABORT, 'ne'); END`, t.Context()},
	} {
		t.Run(s.naziv, func(t *testing.T) {
			o := novaOkolinaOcitanja(t)
			if _, err := o.baza.Exec(s.kvar); err != nil {
				t.Fatal(err)
			}
			jRepo := NewJournalRepository(o.baza, o.rec)
			aRepo := NewAktiRepository(o.baza, o.rec)
			if s.naziv != "okidač odbija kanal dnevnika" {
				if err := jRepo.SaveEntryJednom(s.ctx, &models.JournalEntry{ID: uuid.NewString(), JournalID: uuid.NewString(), Date: dan, Kind: models.EntryKindReport, Text: "x"}); err == nil || errors.Is(err, ErrObrazacUpisan) {
					t.Errorf("SaveEntryJednom: %v", err)
				}
				if err := aRepo.SaveNacrtJednom(s.ctx, &models.Akt{ID: uuid.NewString(), Sektor: "P", AreaID: 1, Godina: 2026, Radnja: models.AktUspostava, Stupanj: models.PhasePrep, StationID: letvaPrimjerovo, Vrijedi: dan, Status: models.AktNacrt}); err == nil || errors.Is(err, ErrObrazacUpisan) {
					t.Errorf("SaveNacrtJednom: %v", err)
				}
			}
			if err := jRepo.SaveJournalJednom(s.ctx, &models.Journal{ID: uuid.NewString(), AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "x", Year: 2026}); err == nil || errors.Is(err, ErrObrazacUpisan) {
				t.Errorf("SaveJournalJednom: %v", err)
			}
		})
	}
}
