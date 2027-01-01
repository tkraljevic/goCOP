package repository

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"testing/iotest"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Izmjena računa kojem se vrijeme zadnje izmjene ne da pročitati ne uspije i
// ne mijenja ništa.
func TestIzmjenaRacunaNecitljivogVremena(t *testing.T) {
	n := noviCvor(t, "ured")
	repo := NewUserRepository(n.db, n.rec)
	pero := novaOsoba(t, repo, "pperic", "Pero Perić", nil)
	if _, err := n.db.Exec(`UPDATE users SET updated_at = 'nije vrijeme' WHERE id = ?`, pero.ID.String()); err != nil {
		t.Fatal(err)
	}
	prije := verzijaEntiteta(t, n, EntityUsers)
	izmjena := *pero
	izmjena.FullName = "Petar Perić"
	if err := repo.UpdateUser(&izmjena); err == nil {
		t.Error("izmjena podataka je prošla")
	}
	if _, err := repo.OdlazakIzSluzbe(pero.ID, models.OdlazakMirovina, time.Now()); err == nil {
		t.Error("odlazak iz službe je prošao")
	}
	if brojRedaka(t, n.db, `SELECT COUNT(*) FROM users WHERE full_name = 'Pero Perić' AND is_active = 1`) != 1 {
		t.Error("račun je promijenjen")
	}
	if poslije := verzijaEntiteta(t, n, EntityUsers); poslije != prije {
		t.Errorf("verzija računa: %d, prije %d", poslije, prije)
	}
}

// Bez nove oznake zaduženje se ne upisuje.
func TestZaduzenjeBezOznake(t *testing.T) {
	n := noviCvor(t, "ured")
	repo := NewUserRepository(n.db, n.rec)
	pero := novaOsoba(t, repo, "pperic", "Pero Perić", nil)
	kvar := errors.New("nema slučajnih brojeva")
	uuid.SetRand(iotest.ErrReader(kvar))
	err := repo.AddDuty(&models.Duty{UserID: pero.ID, Role: models.RoleViewer})
	uuid.SetRand(nil)
	if !errors.Is(err, kvar) || verzijaEntiteta(t, n, EntityDuties) != 0 {
		t.Errorf("zaduženje bez oznake: %v", err)
	}
}

// Za račun na površinu ide verzija koja odlučuje, i kad se pita za stariju.
func TestVerzijaRacunaZaPovrsinu(t *testing.T) {
	n := noviCvor(t, "ured")
	repo := NewUserRepository(n.db, n.rec)
	pero := novaOsoba(t, repo, "pperic", "Pero Perić", nil)
	pero.FullName = "Petar Perić"
	nuzno(t, repo.UpdateUser(pero))
	povijest, err := n.rec.History(ctxRaz, EntityUsers, pero.ID.String())
	nuzno(t, err)
	if len(povijest) != 2 {
		t.Fatalf("verzija računa: %d", len(povijest))
	}
	for _, v := range povijest {
		if na, ide, err := verzijaZaPovrsinu(ctxRaz, n.rec, v); err != nil || !ide || na.VersionID != povijest[0].VersionID {
			t.Errorf("uz %s: %s %v %v", v.VersionID, na.VersionID, ide, err)
		}
	}
}

func TestPromjenaPravaMijenjaLozinku(t *testing.T) {
	for promjene, treba := range map[string]bool{
		opisLozinke: true,
		opisIskljucen + razmakPromjena + opisLozinke: true,
		opisIskljucen: false,
		"":            false,
	} {
		if (PromjenaPrava{Promjene: promjene}).MijenjaLozinku() != treba {
			t.Errorf("%q: treba %v", promjene, treba)
		}
	}
}

func TestGreskaVerzijeListaCuvaUzrok(t *testing.T) {
	uzrok := errors.New("nečitljiv sadržaj")
	if err := error(greskaVerzijeLista{"list-1", uzrok}); !errors.Is(err, uzrok) {
		t.Errorf("uzrok nije sačuvan: %v", err)
	}
}

// Kad se knjiga ili popis popravaka ne da pročitati, greška se javi.
func TestGreskaCitanjaSeJavi(t *testing.T) {
	n := noviCvor(t, "ured")
	pokvari(t, n, kvarBaze{"knjiga", `ALTER TABLE record_versions RENAME TO record_versions_stara`})
	if err := uJednojTransakciji(ctxRaz, n.db, func(tx *sql.Tx) error { return upisiNajkasnijuPrijavu(ctxRaz, tx, "osoba") }); err == nil {
		t.Error("zadnja prijava bez knjige")
	}
	pokvari(t, n, kvarBaze{naziv: "zatvorena baza"})
	if obavljen, err := popravakObavljen(ctxRaz, n.db, "probni"); err == nil || obavljen {
		t.Errorf("popravak uz zatvorenu bazu: %v %v", obavljen, err)
	}
	pozvano := false
	if err := uJednojTransakciji(context.Background(), n.db, func(*sql.Tx) error { pozvano = true; return nil }); err == nil || pozvano {
		t.Errorf("transakcija uz zatvorenu bazu: %v, pozvano %v", err, pozvano)
	}
}
