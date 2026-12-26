package service

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Ovjerena verzija dnevnika COP-a te živi upis i dežurstvo ovjerenog dnevnika
// ne smiju se obrisati iz Događanja ni kad je poslije njih stigla novija
// verzija s drugog računala koje za ovjeru nije znalo. Starija verzija koja
// se ne prikazuje i dalje se smije obrisati.
func TestZidNeBriseOvjereniDnevnikIDjecu(t *testing.T) {
	z := noviZidPrijava(t)
	ana := &models.UserPermissions{IsGlobalAdmin: true, User: models.User{ID: uuid.New(), FullName: "Ana Anić", IsGlobalAdmin: true}}
	drugi := ledger.New(z.baza, "drugi-cvor")
	kanal := ledger.ChannelFor(ledger.ChannelJournals, 1, 2026)

	dan := time.Date(2026, 10, 5, 0, 0, 0, 0, models.Zagreb)
	ovjera := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)
	jID := uuid.NewString()
	neovjeren := models.Journal{ID: jID, CentarSektor: "P", Kind: models.JournalKindDefense, Title: "COP Primjerovo", Year: 2026, StartedAt: &dan}
	ovjeren := neovjeren
	ovjeren.ZakljucioID, ovjeren.Zakljucio, ovjeren.ZakljucenoAt = "v1", "Ivo Ivić", &ovjera

	// v1: otvoren, v2: ovjeren na čvoru test, v3: izmjena s drugog čvora bez ovjere
	v1, err := z.rec.RecordIn(z.ctx, z.baza, kanal, repository.EntityJournals, jID, neovjeren)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := z.rec.RecordIn(z.ctx, z.baza, kanal, repository.EntityJournals, jID, ovjeren)
	if err != nil {
		t.Fatal(err)
	}
	neovjeren.Notes = "izmjena bez ovjere"
	if _, err := drugi.RecordIn(z.ctx, z.baza, kanal, repository.EntityJournals, jID, neovjeren); err != nil {
		t.Fatal(err)
	}

	// Živi upis i dežurstvo ovjerenog dnevnika + brisanje bez ovjere s drugog čvora
	eID := uuid.NewString()
	upis := models.JournalEntry{ID: eID, JournalID: jID, Date: dan, Kind: models.EntryKindReport, Text: "vodostaj 300"}
	eStari, err := z.rec.RecordIn(z.ctx, z.baza, kanal, repository.EntityJournalEntries, eID, upis)
	if err != nil {
		t.Fatal(err)
	}
	upis.Text = "vodostaj 310"
	eZivi, err := z.rec.RecordIn(z.ctx, z.baza, kanal, repository.EntityJournalEntries, eID, upis)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := drugi.ArchiveIn(z.ctx, z.baza, kanal, repository.EntityJournalEntries, eID, upis); err != nil {
		t.Fatal(err)
	}

	dID := uuid.NewString()
	dez := models.Dezurstvo{ID: dID, JournalID: jID, UserID: "u1", UserName: "Iva Ivić", Od: dan, Do: dan.Add(8 * time.Hour)}
	dZivi, err := z.rec.RecordIn(z.ctx, z.baza, kanal, repository.EntityDezurstva, dID, dez)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := drugi.ArchiveIn(z.ctx, z.baza, kanal, repository.EntityDezurstva, dID, dez); err != nil {
		t.Fatal(err)
	}

	// Još jedan zapis čvora test u istom kanalu, da v2/eZivi/dZivi nisu zadnji upis autora
	if _, err := z.rec.RecordIn(z.ctx, z.baza, kanal, repository.EntityJournals, uuid.NewString(), models.Journal{ID: "drugi", CentarSektor: "P"}); err != nil {
		t.Fatal(err)
	}

	for ime, vid := range map[string]string{
		"ovjereni dnevnik":         v2,
		"živi upis ovjerenog":      eZivi,
		"živo dežurstvo ovjerenog": dZivi,
	} {
		err := z.zid.ObrisiDogadjaj(z.ctx, ana, vid)
		if !errors.Is(err, repository.ErrVerzijaNaPovrsini) || !errors.Is(err, ledger.ErrVazecaVerzija) {
			t.Errorf("%s (%s): očekivan ErrVerzijaNaPovrsini, dobiveno %v", ime, vid, err)
		}
		if ostale, gerr := z.rec.Verzije(z.ctx, []string{vid}); gerr != nil || len(ostale) != 1 {
			t.Errorf("%s: verzija je nestala iz knjige: %d %v", ime, len(ostale), gerr)
		}
	}

	// Starija neovjerena verzija dnevnika i zamijenjeni stari upis smiju se obrisati
	for ime, vid := range map[string]string{
		"stariji neovjereni dnevnik": v1,
		"stariji zamijenjeni upis":   eStari,
	} {
		if err := z.zid.ObrisiDogadjaj(z.ctx, ana, vid); err != nil {
			t.Errorf("%s: neočekivana greška brisanja: %v", ime, err)
		}
	}

	// Greška čitanja knjige vraća se izravno
	if _, err := z.baza.Exec(`ALTER TABLE record_versions RENAME TO rv_nema`); err != nil {
		t.Fatal(err)
	}
	if err := z.zid.ObrisiDogadjaj(z.ctx, ana, v2); err == nil {
		t.Error("brisanje bez tablice knjige prošlo bez greške")
	}
}
