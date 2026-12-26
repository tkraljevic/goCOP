package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

func TestSpremiCOPDnevnikGranicePoZapisima(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cop-granice.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := repository.NewJournalRepository(baza, ledger.New(baza, "test"))
	js := NewJournalService(repo, nil, nil)

	vod := &models.User{ID: uuid.New(), FullName: "Ana Anić"}
	uprava := &models.UserPermissions{User: *vod, AdminSectors: map[string]bool{"P": true}, AllowedSectors: map[string]bool{"P": true}}
	opseg := models.Opseg{Sektor: "P"}

	dan := func(g int, m time.Month, d int) time.Time {
		return time.Date(g, m, d, 0, 0, 0, 0, models.Zagreb)
	}
	kad := func(g int, m time.Month, d, h, min int) *time.Time {
		v := time.Date(g, m, d, h, min, 0, 0, models.Zagreb)
		return &v
	}

	poc := dan(2026, 12, 30)
	j := &models.Journal{CentarSektor: "P", Title: "Dnevnik COP-a, 2026.", StartedAt: &poc}
	if err := js.SpremiCOPDnevnik(ctx, vod, uprava, j); err != nil {
		t.Fatal(err)
	}

	// Zapisi: prvi 30.12. 09:15, isti dan i isti sat, srednji 31.12. 23:55, pa raniji unos istog dana, zadnji 1.1.2027. 00:05
	z1 := &models.JournalEntry{Kind: models.EntryKindReport, Date: dan(2026, 12, 30), HappenedAt: kad(2026, 12, 30, 9, 15), Text: "prvi zapis"}
	z1b := &models.JournalEntry{Kind: models.EntryKindReport, Date: dan(2026, 12, 30), HappenedAt: kad(2026, 12, 30, 9, 15), Text: "isti sat"}
	z1c := &models.JournalEntry{Kind: models.EntryKindReport, Date: dan(2026, 12, 30), HappenedAt: kad(2026, 12, 30, 12, 0), Text: "kasnije istog dana"}
	z2 := &models.JournalEntry{Kind: models.EntryKindReport, Date: dan(2026, 12, 31), HappenedAt: kad(2026, 12, 31, 23, 55), Text: "pred ponoć"}
	z2b := &models.JournalEntry{Kind: models.EntryKindReport, Date: dan(2026, 12, 31), HappenedAt: kad(2026, 12, 31, 10, 0), Text: "naknadno upisan raniji"}
	z3 := &models.JournalEntry{Kind: models.EntryKindReport, Date: dan(2027, 1, 1), HappenedAt: kad(2027, 1, 1, 0, 5), Text: "poslije ponoći"}
	for _, z := range []*models.JournalEntry{z1, z1b, z1c, z2, z2b, z3} {
		if err := js.DodajZapisCOP(ctx, vod, uprava, opseg, j, z); err != nil {
			t.Fatal(err)
		}
	}

	// Kraj 31.12.2026. raniji je od zadnjeg neponištenog zapisa (1.1.2027. u 00:05)
	kraj31 := dan(2026, 12, 31)
	pokusaj := *j
	pokusaj.EndedAt = &kraj31
	if err := js.SpremiCOPDnevnik(ctx, vod, uprava, &pokusaj); err == nil || !strings.Contains(err.Error(), "1. 1. 2027. u 00:05") {
		t.Errorf("kraj prije zadnjeg zapisa: %v", err)
	}

	// Početak 31.12.2026. kasniji je od prvog neponištenog zapisa (30.12.2026. u 09:15), a 29.12.2026. prolazi
	pokusajPoc := *j
	pokusajPoc.StartedAt = &kraj31
	if err := js.SpremiCOPDnevnik(ctx, vod, uprava, &pokusajPoc); err == nil || !strings.Contains(err.Error(), "30. 12. 2026. u 09:15") {
		t.Errorf("početak poslije prvog zapisa: %v", err)
	}
	poc29 := dan(2026, 12, 29)
	pokusajPocOk := *j
	pokusajPocOk.StartedAt = &poc29
	if err := js.SpremiCOPDnevnik(ctx, vod, uprava, &pokusajPocOk); err != nil {
		t.Fatalf("raniji početak od prvog zapisa mora proći: %v", err)
	}
	*j = pokusajPocOk

	// Nakon storniranja zapisa od 1.1.2027., kraj 31.12.2026. prolazi
	if err := js.VoidEntry(ctx, vod, uprava, opseg, j, z3.ID, "preneseno u dnevnik 2027."); err != nil {
		t.Fatal(err)
	}
	pokusaj2 := *j
	pokusaj2.EndedAt = &kraj31
	if err := js.SpremiCOPDnevnik(ctx, vod, uprava, &pokusaj2); err != nil {
		t.Fatalf("kraj nakon storniranja kasnijeg zapisa: %v", err)
	}

	// Zapis bez upisanog sata (samo dan) također daje jasnu poruku s danom
	jBezSata := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Bez sata", Year: 2026, StartedAt: &poc}
	if err := repo.SaveJournal(ctx, jBezSata); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveEntry(ctx, &models.JournalEntry{JournalID: jBezSata.ID, Date: dan(2027, 1, 1), Kind: models.EntryKindReport, Text: "bez sata 1"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveEntry(ctx, &models.JournalEntry{JournalID: jBezSata.ID, Date: dan(2027, 1, 1), Kind: models.EntryKindReport, Text: "bez sata 2"}); err != nil {
		t.Fatal(err)
	}
	pokusajBezSata := *jBezSata
	pokusajBezSata.EndedAt = &kraj31
	if err := js.SpremiCOPDnevnik(ctx, vod, uprava, &pokusajBezSata); err == nil || !strings.Contains(err.Error(), "1. 1. 2027.") {
		t.Errorf("kraj prije zapisa bez sata: %v", err)
	}

	// Zatečeni dnevnik u bazi koji već ima kraj 31.12. i neponišten zapis 1.1.:
	// izmjena naslova/bilješke bez promjene kraja mora proći; promjena kraja na 30.12. odbija se; brisanje kraja prolazi.
	jZatecen := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Stari", Year: 2026, StartedAt: &poc, EndedAt: &kraj31}
	if err := repo.SaveJournal(ctx, jZatecen); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveEntry(ctx, &models.JournalEntry{JournalID: jZatecen.ID, Date: dan(2027, 1, 1), HappenedAt: kad(2027, 1, 1, 0, 5), Kind: models.EntryKindReport, Text: "kasniji"}); err != nil {
		t.Fatal(err)
	}
	izmjenaNaslova := *jZatecen
	izmjenaNaslova.Title = "Stari — dopunjen naslov"
	if err := js.SpremiCOPDnevnik(ctx, vod, uprava, &izmjenaNaslova); err != nil {
		t.Fatalf("spremanje zatečenog zaglavlja bez promjene kraja: %v", err)
	}
	kraj30 := dan(2026, 12, 30)
	izmjenaKraja := *jZatecen
	izmjenaKraja.EndedAt = &kraj30
	if err := js.SpremiCOPDnevnik(ctx, vod, uprava, &izmjenaKraja); err == nil || !strings.Contains(err.Error(), "1. 1. 2027. u 00:05") {
		t.Errorf("promjena kraja zatečenog dnevnika: %v", err)
	}
	ponovnoOtvori := *jZatecen
	ponovnoOtvori.EndedAt = nil
	if err := js.SpremiCOPDnevnik(ctx, vod, uprava, &ponovnoOtvori); err != nil {
		t.Fatalf("brisanje kraja zatečenog dnevnika: %v", err)
	}

	// Greška čitanja zapisa vraća grešku
	if _, err := baza.Exec(`DROP TABLE journal_entries`); err != nil {
		t.Fatal(err)
	}
	pokusajKvar := *jZatecen
	pokusajKvar.EndedAt = &kraj31
	if err := js.SpremiCOPDnevnik(ctx, vod, uprava, &pokusajKvar); err == nil {
		t.Error("očekivana greška kad se zapisi dnevnika ne daju pročitati")
	}
}
