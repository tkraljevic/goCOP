package repository

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// listStarijegPrograma je list kako ga piše program koji ne zna za tekst
// vodostaja programa
type listStarijegPrograma struct {
	ID          string    `json:"id"`
	JournalID   string    `json:"journal_id"`
	Date        time.Time `json:"date"`
	WaterLevels string    `json:"water_levels"`
}

// Tekst vodostaja koji je program sam upisao putuje razmjenom. Stariji
// program ga pri svojoj izmjeni lista ne briše, pa su vodostaje koje je
// ondje promijenio ručni i na drugom računalu. List koji je stigao bez tog
// teksta ima ručne vodostaje.
func TestTekstVodostajaProgramaPutujeSListom(t *testing.T) {
	a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
	dan := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	list := &models.JournalSheet{JournalID: osnovaDnevnik, Date: dan, WaterLevels: "Primjerovo: 10 cm", VodostajiPrograma: "Primjerovo: 10 cm"}
	nuzno(t, NewJournalRepository(a.db, a.rec).SaveSheet(ctxRaz, list))
	posalji(t, a, b)
	sh, err := NewJournalRepository(b.db, b.rec).GetSheet(ctxRaz, list.ID)
	if err != nil || sh == nil || sh.VodostajiPrograma != "Primjerovo: 10 cm" || sh.RucniVodostaji() {
		t.Fatalf("list na drugom računalu: %+v, %v", sh, err)
	}

	// stariji program na A promijeni vodostaje
	tx, err := a.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	if _, err := a.rec.RecordIn(ctxRaz, tx, channelOfJournal(ctxRaz, tx, osnovaDnevnik), EntityJournalSheets, list.ID,
		listStarijegPrograma{ID: list.ID, JournalID: osnovaDnevnik, Date: dan, WaterLevels: "Primjerovo: 12 cm"}); err != nil {
		t.Fatal(err)
	}
	nuzno(t, tx.Commit())
	posalji(t, a, b)
	sh, err = NewJournalRepository(b.db, b.rec).GetSheet(ctxRaz, list.ID)
	if err != nil || sh.WaterLevels != "Primjerovo: 12 cm" || sh.VodostajiPrograma != "Primjerovo: 10 cm" || !sh.RucniVodostaji() {
		t.Errorf("nakon izmjene starijim programom: %+v, %v", sh, err)
	}

	// list sa starijeg računala koje polje nikad nije imalo
	stari := listStarijegPrograma{ID: "01900000-0000-7000-8000-00000000b001", JournalID: osnovaDnevnik, Date: dan, WaterLevels: "Primjerovo: 14 cm"}
	if err := primiPaket(t, b, verzijaZa(t, EntityJournalSheets, stari.ID, "01900000-0000-7000-8000-00000000b002", stari)); err != nil {
		t.Fatal(err)
	}
	sh, err = NewJournalRepository(b.db, b.rec).GetSheet(ctxRaz, stari.ID)
	if err != nil || sh == nil || sh.WaterLevels != "Primjerovo: 14 cm" || !sh.RucniVodostaji() {
		t.Errorf("list sa starijeg računala: %+v, %v", sh, err)
	}
}
