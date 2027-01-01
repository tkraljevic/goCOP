package repository

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gocop/internal/models"
)

// IzmijeniList izmjenu radi na listu kakav je u bazi i sprema ga s
// verzijom u knjizi. Kad izmjena odbije ili list ne postoji, ništa se ne
// sprema. Podaci su izmišljeni.
func TestIzmijeniList(t *testing.T) {
	p := noviDnevniciProbe(t)
	ctx := context.Background()
	if _, err := p.baza.Exec(`UPDATE journal_sheets SET staff = 'upisano u međuvremenu' WHERE id = ?`, p.list1.ID); err != nil {
		t.Fatal(err)
	}
	novi, err := p.repo.IzmijeniList(ctx, p.list1.ID, func(l *models.JournalSheet) error {
		l.Machines = "kosilica"
		return nil
	})
	if err != nil || novi.Staff != "upisano u međuvremenu" || novi.Machines != "kosilica" {
		t.Fatalf("izmjena: %+v, %v", novi, err)
	}
	v, err := p.repo.rec.Latest(ctx, EntityJournalSheets, p.list1.ID)
	if err != nil || v == nil || !strings.Contains(string(v.Payload), "kosilica") {
		t.Fatalf("verzija u knjizi: %v, %v", v, err)
	}

	odbij := errors.New("odbijeno")
	if _, err := p.repo.IzmijeniList(ctx, p.list1.ID, func(l *models.JournalSheet) error {
		l.Machines = "bager"
		return odbij
	}); !errors.Is(err, odbij) {
		t.Errorf("odbijena izmjena: %v", err)
	}
	if l, err := p.repo.GetSheet(ctx, p.list1.ID); err != nil || l == nil || l.Machines != "kosilica" {
		t.Errorf("odbijena izmjena je spremljena: %+v, %v", l, err)
	}
	if _, err := p.repo.IzmijeniList(ctx, "nepostojeci", func(*models.JournalSheet) error { return nil }); !errors.Is(err, ErrListNijePronaden) {
		t.Errorf("list kojeg nema: %v", err)
	}
}

// Upis s provjerom lista prolazi kad provjera prođe, a ne sprema se kad
// provjera odbije ili lista nema. Podaci su izmišljeni.
func TestSaveEntryNaListu(t *testing.T) {
	p := noviDnevniciProbe(t)
	ctx := context.Background()
	upis := func(tekst string) *models.JournalEntry {
		return &models.JournalEntry{JournalID: p.odrzavanje.ID, SheetID: p.list2.ID, Date: p.list2.Date, Kind: models.EntryKindNote, Text: tekst}
	}
	vidio := ""
	e := upis("prolazi")
	if err := p.repo.SaveEntryNaListu(ctx, e, func(l *models.JournalSheet) error { vidio = l.ID; return nil }); err != nil || vidio != p.list2.ID || e.Number == 0 {
		t.Fatalf("upis s provjerom: broj %d, list %q, %v", e.Number, vidio, err)
	}
	odbij := errors.New("list je potvrđen")
	if err := p.repo.SaveEntryNaListu(ctx, upis("odbijen"), func(*models.JournalSheet) error { return odbij }); !errors.Is(err, odbij) {
		t.Errorf("odbijen upis: %v", err)
	}
	bez := upis("na listu kojeg nema")
	bez.SheetID = "nepostojeci"
	if err := p.repo.SaveEntryNaListu(ctx, bez, func(*models.JournalSheet) error { return nil }); !errors.Is(err, ErrListNijePronaden) {
		t.Errorf("upis na list kojeg nema: %v", err)
	}
	upisi, err := p.repo.EntriesForSheet(ctx, p.list2.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range upisi {
		if u.Text == "odbijen" {
			t.Error("odbijen upis je spremljen")
		}
	}
}

// Kad baza odbije upis lista ili upisa, ili knjiga verzija ne prima,
// greška se vrati i ništa ne ostane napola spremljeno.
func TestIzmjenaListaIUpisUzKvarBaze(t *testing.T) {
	p := noviDnevniciProbe(t)
	ctx := context.Background()
	nista := func(*models.JournalSheet) error { return nil }
	upis := &models.JournalEntry{JournalID: p.odrzavanje.ID, SheetID: p.list2.ID, Date: p.list2.Date, Kind: models.EntryKindNote, Text: "kvar"}
	for _, q := range []string{
		`CREATE TRIGGER zz_bez_lista BEFORE UPDATE ON journal_sheets BEGIN SELECT RAISE(ABORT, 'list odbijen'); END`,
		`CREATE TRIGGER zz_bez_upisa BEFORE INSERT ON journal_entries BEGIN SELECT RAISE(ABORT, 'upis odbijen'); END`,
	} {
		if _, err := p.baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.repo.IzmijeniList(ctx, p.list1.ID, nista); err == nil {
		t.Error("izmjena lista uz odbijen upis lista prošla")
	}
	if err := p.repo.SaveEntryNaListu(ctx, upis, nista); err == nil {
		t.Error("upis uz odbijen upis prošao")
	}
	for _, q := range []string{`DROP TRIGGER zz_bez_lista`, `DROP TRIGGER zz_bez_upisa`, `DROP TABLE record_versions`} {
		if _, err := p.baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.repo.IzmijeniList(ctx, p.list1.ID, nista); err == nil {
		t.Error("izmjena lista bez knjige verzija prošla")
	}
	if err := p.repo.SaveEntry(ctx, upis); err == nil {
		t.Error("upis bez knjige verzija prošao")
	}
	if l, err := p.repo.GetSheet(ctx, p.list1.ID); err != nil || l == nil || l.Machines != "" {
		t.Errorf("list napola spremljen: %+v, %v", l, err)
	}
	if err := p.baza.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.repo.IzmijeniList(ctx, p.list1.ID, nista); err == nil {
		t.Error("izmjena lista na zatvorenoj bazi prošla")
	}
	if err := p.repo.SaveEntryNaListu(ctx, upis, nista); err == nil {
		t.Error("upis na zatvorenoj bazi prošao")
	}
}

// IzmijeniUpis čita najnoviji upis, njegov dnevnik i list (kad ga ima) u istoj
// transakciji u kojoj sprema promjenu s verzijom u knjizi; kad izmjena odbije
// ili upis ne postoji, ništa se ne sprema.
func TestIzmijeniUpis(t *testing.T) {
	p := noviDnevniciProbe(t)
	ctx := context.Background()

	naListu := &models.JournalEntry{JournalID: p.odrzavanje.ID, SheetID: p.list1.ID, Date: p.list1.Date, Kind: models.EntryKindTask, Text: "Popraviti ogradu", Status: models.TaskOpen}
	if err := p.repo.SaveEntry(ctx, naListu); err != nil {
		t.Fatal(err)
	}
	bezLista := &models.JournalEntry{JournalID: p.obrana.ID, Date: p.list1.Date, Kind: models.EntryKindNote, Text: "Zapis bez lista"}
	if err := p.repo.SaveEntry(ctx, bezLista); err != nil {
		t.Fatal(err)
	}

	// izmjena s listom vidi svježi upis, njegov dnevnik i list te sprema verziju
	if _, err := p.baza.Exec(`UPDATE journal_entries SET odgovor = 'POTVRDIO' WHERE id = ?`, naListu.ID); err != nil {
		t.Fatal(err)
	}
	var vidioList, vidioDnevnik string
	if err := p.repo.IzmijeniUpis(ctx, naListu.ID, func(e *models.JournalEntry, sh *models.JournalSheet, j *models.Journal) error {
		if sh != nil {
			vidioList = sh.ID
		}
		if j != nil {
			vidioDnevnik = j.ID
		}
		e.Status = models.TaskDone
		return nil
	}); err != nil {
		t.Fatalf("IzmijeniUpis s listom: %v", err)
	}
	if vidioList != p.list1.ID || vidioDnevnik != p.odrzavanje.ID {
		t.Errorf("list/dnevnik u transakciji: %q / %q, želi %q / %q", vidioList, vidioDnevnik, p.list1.ID, p.odrzavanje.ID)
	}
	got, err := p.repo.GetEntry(ctx, naListu.ID)
	if err != nil || got == nil || got.Status != models.TaskDone || got.Odgovor != "POTVRDIO" {
		t.Fatalf("nakon IzmijeniUpis: %+v %v", got, err)
	}
	v, err := p.repo.rec.Latest(ctx, EntityJournalEntries, naListu.ID)
	if err != nil || v == nil || !strings.Contains(string(v.Payload), models.TaskDone) {
		t.Fatalf("verzija upisa u knjizi: %v %v", v, err)
	}

	// upis bez lista predaje nil list i svježi dnevnik (uključujući ovjeru)
	if _, err := p.baza.Exec(`UPDATE journals SET zakljucio = 'Vinko Vodić', zakljuceno_at = '2026-10-06T12:00:00Z' WHERE id = ?`, p.obrana.ID); err != nil {
		t.Fatal(err)
	}
	var vidioOvjeru bool
	if err := p.repo.IzmijeniUpis(ctx, bezLista.ID, func(e *models.JournalEntry, sh *models.JournalSheet, j *models.Journal) error {
		if sh != nil {
			t.Errorf("upis bez lista dobio je list: %+v", sh)
		}
		vidioOvjeru = j != nil && j.Ovjeren()
		e.Text = "Dopunjen zapis"
		return nil
	}); err != nil {
		t.Fatalf("IzmijeniUpis bez lista: %v", err)
	}
	if !vidioOvjeru {
		t.Error("IzmijeniUpis nije pročitao svježu ovjeru dnevnika u transakciji")
	}

	// odbijena izmjena ne sprema ništa; nepostojeći upis vraća ErrUpisNijePronaden
	odbij := errors.New("odbijeno")
	if err := p.repo.IzmijeniUpis(ctx, bezLista.ID, func(e *models.JournalEntry, _ *models.JournalSheet, _ *models.Journal) error {
		e.Text = "Ne smije ostati"
		return odbij
	}); !errors.Is(err, odbij) {
		t.Errorf("odbijena izmjena: %v", err)
	}
	if e, err := p.repo.GetEntry(ctx, bezLista.ID); err != nil || e == nil || e.Text != "Dopunjen zapis" {
		t.Errorf("odbijena izmjena je spremljena: %+v %v", e, err)
	}
	if err := p.repo.IzmijeniUpis(ctx, "nepostojeci", func(*models.JournalEntry, *models.JournalSheet, *models.Journal) error { return nil }); !errors.Is(err, ErrUpisNijePronaden) {
		t.Errorf("nepostojeći upis: %v, želi ErrUpisNijePronaden", err)
	}

	// upis s nestalim listom dobiva nil list bez greške
	if _, err := p.baza.Exec(`UPDATE journal_entries SET sheet_id = 'nestali-list' WHERE id = ?`, naListu.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.repo.IzmijeniUpis(ctx, naListu.ID, func(_ *models.JournalEntry, sh *models.JournalSheet, _ *models.Journal) error {
		if sh != nil {
			t.Errorf("nestali list vratio je %+v", sh)
		}
		return nil
	}); err != nil {
		t.Errorf("IzmijeniUpis s nestalim listom: %v", err)
	}

	// dnevnikUTx za nepostojeći dnevnik vraća nil bez greške
	tx, err := p.baza.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if j, err := dnevnikUTx(ctx, tx, "nepostojeci-dnevnik"); err != nil || j != nil {
		t.Errorf("dnevnikUTx nepostojeći: %+v %v", j, err)
	}
	_ = tx.Rollback()

	// kvar baze pri zatvorenoj bazi vraća grešku
	if err := p.baza.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.repo.IzmijeniUpis(ctx, bezLista.ID, func(*models.JournalEntry, *models.JournalSheet, *models.Journal) error { return nil }); err == nil {
		t.Error("IzmijeniUpis na zatvorenoj bazi prošao")
	}
}
