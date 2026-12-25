package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Upis lista uz noviji tekst na površini. Vodočuvar Pero Perić je izmišljen.
func TestListPreuzimaNovijiTekstSPovrsine(t *testing.T) {
	n := noviCvor(t, "ured")
	repo := NewVodocuvarRepository(n.db, n.rec)
	pisano := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	kasnije := pisano.Add(time.Hour)
	l := &models.VodocuvarskiList{UserID: uuid.NewString(), Ime: "Pero Perić", Sektor: "B", AreaID: 16, Broj: 3, Datum: pisano, Od: "07:00", Do: "15:00",
		Opis: "stari tekst", NapisanoAt: &pisano}
	nuzno(t, repo.Save(ctxRaz, l))
	stari, err := repo.Get(ctxRaz, l.ID)
	nuzno(t, err)
	l.Opis, l.Do, l.NapisanoAt = "noviji tekst", "16:00", &kasnije
	l.Zadaci = []models.ZadatakNaListu{{ID: "z", Tekst: "pregledati ustavu"}}
	nuzno(t, repo.Save(ctxRaz, l))

	// upis rukovoditelja nosi list pročitan prije novijeg teksta
	uzStari := *stari
	uzStari.Broj = 0
	uzStari.Upisi = []models.UpisRukovoditelja{{Tekst: "pregledano"}}
	nuzno(t, repo.Save(ctxRaz, &uzStari))
	if b, err := repo.Get(ctxRaz, l.ID); err != nil || b.Opis != "noviji tekst" || b.Do != "16:00" || len(b.Zadaci) != 1 || b.Broj != 3 || len(b.Upisi) != 1 || !b.NapisanoAt.Equal(kasnije) {
		t.Errorf("list: %+v %v", b, err)
	}

	// vodočuvarov obrazac otvoren prije novijeg teksta ne prepisuje ga
	obrazac := *stari
	obrazac.Opis, obrazac.ZatekaoNapisano = "treći tekst", &pisano
	if err := repo.Save(ctxRaz, &obrazac); !errors.Is(err, ErrListIzmijenjen) {
		t.Errorf("stari obrazac: %v", err)
	}
	if b, err := repo.Get(ctxRaz, l.ID); err != nil || b.Opis != "noviji tekst" {
		t.Errorf("stari obrazac prepisao je tekst: %q", b.Opis)
	}

	_, err = n.db.Exec(`ALTER TABLE vodocuvarski_listovi RENAME COLUMN upisi TO upisi_sa_strane`)
	nuzno(t, err)
	if err := repo.Save(ctxRaz, stari); err == nil {
		t.Error("list se sprema i kad se zatečeni ne da pročitati")
	}
}
