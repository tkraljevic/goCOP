package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Poništenje i ispravak prijepisa moraju provjeriti potvrdu lista u istoj
// transakciji u kojoj spremaju upis, a sve četiri izmjene postojećeg upisa
// ponovno ga čitaju u toj transakciji pa istodobne izmjene različitih polja
// (npr. stanje naloga i odgovor davatelja) ne pregaze jedna drugu.
func TestIzmjeneUpisaUTransakciji(t *testing.T) {
	ctx := context.Background()
	dan := time.Date(2026, 10, 5, 0, 0, 0, 0, models.Zagreb)
	opseg := models.Opseg{Sektor: "P", Podrucje: 1}
	admin := &models.User{ID: uuid.New(), FullName: "Iva Ivić", IsGlobalAdmin: true, IsActive: true}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *admin}
	davatelj := &models.User{ID: uuid.New(), FullName: "Marko Markić", IsActive: true}

	cekaj := func(t *testing.T, ch <-chan error) error {
		t.Helper()
		select {
		case err := <-ch:
			return err
		case <-time.After(20 * time.Second):
			t.Fatal("isteklo čekanje na dovršetak izmjene upisa")
			return nil
		}
	}

	t.Run("poništenje odbijeno kad je list potvrđen neposredno prije spremanja", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		s := NewJournalService(o.dnevnici, nil, nil)
		j := &models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: 1, Title: "Dnevnik radova", Year: 2026}
		if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
		sh := &models.JournalSheet{JournalID: j.ID, Date: dan}
		if err := o.dnevnici.SaveSheet(ctx, sh); err != nil {
			t.Fatal(err)
		}
		e := &models.JournalEntry{JournalID: j.ID, SheetID: sh.ID, Date: dan, Kind: models.EntryKindWork, Side: models.EntrySideContractor, Text: "Košnja nasipa", UserID: admin.ID.String(), UserName: admin.FullName}
		if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}

		tx, err := o.baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		sad := time.Now().UTC()
		if _, err := tx.ExecContext(ctx, `UPDATE journal_sheets SET contractor_confirmed_by = 'Ana', contractor_confirmed_at = ?, supervisor_confirmed_by = 'Iva', supervisor_confirmed_at = ? WHERE id = ?`, sad, sad, sh.ID); err != nil {
			t.Fatal(err)
		}

		gotovo := make(chan error, 1)
		go func() {
			gotovo <- s.VoidEntry(ctx, admin, perms, opseg, j, e.ID, "krivi unos")
		}()
		time.Sleep(80 * time.Millisecond)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		err = cekaj(t, gotovo)
		if err == nil || !strings.Contains(err.Error(), "potvrdili izvođač i nadzor") {
			t.Fatalf("poništenje na upravo potvrđenom listu: %v", err)
		}
		got, err := o.dnevnici.GetEntry(ctx, e.ID)
		if err != nil || got == nil || got.Voided {
			t.Fatalf("upis je poništen na potvrđenom listu: %+v %v", got, err)
		}
	})

	t.Run("ispravak prijepisa odbijen kad je list potvrđen neposredno prije spremanja", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		s := NewJournalService(o.dnevnici, nil, nil)
		j := &models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: 1, Title: "Prijepis dnevnika", Year: 2026, Reconstruction: true}
		if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
		sh := &models.JournalSheet{JournalID: j.ID, Date: dan}
		if err := o.dnevnici.SaveSheet(ctx, sh); err != nil {
			t.Fatal(err)
		}
		e := &models.JournalEntry{JournalID: j.ID, SheetID: sh.ID, Date: dan, Kind: models.EntryKindNote, Side: models.EntrySideSupervisor, Text: "Stari tekst", UserID: admin.ID.String(), UserName: admin.FullName}
		if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}

		tx, err := o.baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		sad := time.Now().UTC()
		if _, err := tx.ExecContext(ctx, `UPDATE journal_sheets SET contractor_confirmed_by = 'Ana', contractor_confirmed_at = ?, supervisor_confirmed_by = 'Iva', supervisor_confirmed_at = ? WHERE id = ?`, sad, sad, sh.ID); err != nil {
			t.Fatal(err)
		}

		gotovo := make(chan error, 1)
		go func() {
			gotovo <- s.IspraviPrijepis(ctx, admin, perms, opseg, j, e.ID, models.JournalEntry{Kind: models.EntryKindNote, Text: "Ispravljeni tekst"})
		}()
		time.Sleep(80 * time.Millisecond)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		err = cekaj(t, gotovo)
		if err == nil || !strings.Contains(err.Error(), "potvrdili izvođač i nadzor") {
			t.Fatalf("ispravak na upravo potvrđenom listu: %v", err)
		}
		got, err := o.dnevnici.GetEntry(ctx, e.ID)
		if err != nil || got == nil || got.Text != "Stari tekst" {
			t.Fatalf("upis je prepravljen na potvrđenom listu: %+v %v", got, err)
		}
	})

	t.Run("stanje naloga ne gazi istodobni odgovor davatelja", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		s := NewJournalService(o.dnevnici, nil, nil)
		j := &models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: 1, Title: "Dnevnik radova", Year: 2026}
		if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
		sh := &models.JournalSheet{JournalID: j.ID, Date: dan}
		if err := o.dnevnici.SaveSheet(ctx, sh); err != nil {
			t.Fatal(err)
		}
		e := &models.JournalEntry{JournalID: j.ID, SheetID: sh.ID, Date: dan, Kind: models.EntryKindTask, Side: models.EntrySideContractor,
			Text: "Postaviti zečji nasip", Status: models.TaskOpen, DavateljID: davatelj.ID.String(), Davatelj: davatelj.FullName, UserID: admin.ID.String(), UserName: admin.FullName}
		if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}

		tx, err := o.baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		sad := time.Now().UTC()
		if _, err := tx.ExecContext(ctx, `UPDATE journal_entries SET odgovor = ?, odgovor_napomena = ?, odgovor_at = ? WHERE id = ?`, models.OdgovorPotvrden, "točno tako", sad, e.ID); err != nil {
			t.Fatal(err)
		}

		gotovo := make(chan error, 1)
		go func() {
			gotovo <- s.SetTaskStatus(ctx, admin, perms, opseg, j, e.ID, models.TaskDone)
		}()
		time.Sleep(80 * time.Millisecond)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if err := cekaj(t, gotovo); err != nil {
			t.Fatalf("SetTaskStatus: %v", err)
		}
		got, err := o.dnevnici.GetEntry(ctx, e.ID)
		if err != nil || got == nil || got.Status != models.TaskDone || got.Odgovor != models.OdgovorPotvrden || got.OdgovorNapomena != "točno tako" {
			t.Fatalf("stanje naloga pregazilo je odgovor davatelja: %+v %v", got, err)
		}
	})

	t.Run("odgovor davatelja ne gazi istodobno stanje naloga", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		s := NewJournalService(o.dnevnici, nil, nil)
		j := &models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: 1, Title: "Dnevnik radova", Year: 2026}
		if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
		sh := &models.JournalSheet{JournalID: j.ID, Date: dan}
		if err := o.dnevnici.SaveSheet(ctx, sh); err != nil {
			t.Fatal(err)
		}
		e := &models.JournalEntry{JournalID: j.ID, SheetID: sh.ID, Date: dan, Kind: models.EntryKindTask, Side: models.EntrySideContractor,
			Text: "Pregledati propust", Status: models.TaskOpen, DavateljID: davatelj.ID.String(), Davatelj: davatelj.FullName, UserID: admin.ID.String(), UserName: admin.FullName}
		if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}

		tx, err := o.baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `UPDATE journal_entries SET status = ? WHERE id = ?`, models.TaskDone, e.ID); err != nil {
			t.Fatal(err)
		}

		gotovo := make(chan error, 1)
		go func() {
			gotovo <- s.OdgovoriNaNalog(ctx, davatelj, j, e.ID, models.OdgovorPotvrden, "")
		}()
		time.Sleep(80 * time.Millisecond)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if err := cekaj(t, gotovo); err != nil {
			t.Fatalf("OdgovoriNaNalog: %v", err)
		}
		got, err := o.dnevnici.GetEntry(ctx, e.ID)
		if err != nil || got == nil || got.Status != models.TaskDone || got.Odgovor != models.OdgovorPotvrden {
			t.Fatalf("odgovor davatelja pregazio je stanje naloga: %+v %v", got, err)
		}
	})

	t.Run("stanje naloga i odgovor davatelja rade i na potvrđenom listu", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		s := NewJournalService(o.dnevnici, nil, nil)
		j := &models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: 1, Title: "Dnevnik radova", Year: 2026}
		if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
		sad := time.Now().UTC()
		sh := &models.JournalSheet{JournalID: j.ID, Date: dan, ContractorConfirmedBy: "Ana", ContractorConfirmedAt: &sad, SupervisorConfirmedBy: "Iva", SupervisorConfirmedAt: &sad}
		if err := o.dnevnici.SaveSheet(ctx, sh); err != nil {
			t.Fatal(err)
		}
		e := &models.JournalEntry{JournalID: j.ID, SheetID: sh.ID, Date: dan, Kind: models.EntryKindTask, Side: models.EntrySideContractor,
			Text: "Očistiti rešetku", Status: models.TaskOpen, DavateljID: davatelj.ID.String(), Davatelj: davatelj.FullName, UserID: admin.ID.String(), UserName: admin.FullName}
		if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
		if err := s.SetTaskStatus(ctx, admin, perms, opseg, j, e.ID, models.TaskDone); err != nil {
			t.Fatalf("stanje naloga na potvrđenom listu: %v", err)
		}
		if err := s.OdgovoriNaNalog(ctx, davatelj, j, e.ID, models.OdgovorPotvrden, ""); err != nil {
			t.Fatalf("odgovor davatelja na potvrđenom listu: %v", err)
		}
		if err := s.OdgovoriNaNalog(ctx, davatelj, nil, e.ID, models.OdgovorPotvrden, ""); err == nil || !strings.Contains(err.Error(), "nije pronađen") {
			t.Errorf("odgovor bez dnevnika: %v", err)
		}
		if err := s.OdgovoriNaNalog(ctx, davatelj, j, "nepostojeci", models.OdgovorPotvrden, ""); err == nil || !strings.Contains(err.Error(), "nije pronađen") {
			t.Errorf("odgovor na nepostojeći upis: %v", err)
		}
	})

	t.Run("provjere unutar transakcije za poništenje, stanje naloga i ispravak prijepisa", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		s := NewJournalService(o.dnevnici, nil, nil)
		j1 := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Prijepis COP", Year: 2026, Reconstruction: true}
		j2 := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Drugi COP", Year: 2026, Reconstruction: true}
		for _, j := range []*models.Journal{j1, j2} {
			if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
				t.Fatal(err)
			}
		}
		sektor, podrucje := "P", 1
		operater := &models.User{ID: uuid.New(), FullName: "Petar Petrić", IsActive: true,
			Duties: []models.Duty{{Title: "Rukovoditelj BP 1", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &podrucje, IsActive: true}}}
		opPerms := models.NewUserPermissions(*operater)
		opsegSektora := models.Opseg{Sektor: "P", Podrucja: []int{1}}

		napomena := &models.JournalEntry{JournalID: j1.ID, Date: dan, Kind: models.EntryKindNote, Text: "Bilješka", UserID: admin.ID.String(), UserName: admin.FullName}
		nalog := &models.JournalEntry{JournalID: j1.ID, Date: dan, Kind: models.EntryKindTask, Side: models.EntrySideSupervisor, Text: "Nalog", Status: models.TaskOpen, Voided: true, VoidReason: "storno", UserID: admin.ID.String(), UserName: admin.FullName}
		drugiZapis := &models.JournalEntry{JournalID: j2.ID, Date: dan, Kind: models.EntryKindNote, Text: "Iz drugog dnevnika", UserID: admin.ID.String(), UserName: admin.FullName}
		for _, e := range []*models.JournalEntry{napomena, nalog, drugiZapis} {
			if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
				t.Fatal(err)
			}
		}

		// VoidEntry: bez korisnika i prazan razlog
		if err := s.VoidEntry(ctx, nil, perms, opsegSektora, j1, napomena.ID, "razlog"); err == nil {
			t.Error("VoidEntry bez korisnika prošao")
		}
		if err := s.VoidEntry(ctx, admin, perms, opsegSektora, j1, napomena.ID, "   "); err == nil || !strings.Contains(err.Error(), "razlog") {
			t.Errorf("VoidEntry bez razloga: %v", err)
		}

		// SetTaskStatus: zapis nije nalog i poništen nalog
		if err := s.SetTaskStatus(ctx, admin, perms, opsegSektora, j1, napomena.ID, models.TaskDone); err == nil || !strings.Contains(err.Error(), "nalog nije pronađen") {
			t.Errorf("SetTaskStatus za bilješku: %v", err)
		}
		if err := s.SetTaskStatus(ctx, admin, perms, opsegSektora, j1, nalog.ID, models.TaskDone); err == nil || !strings.Contains(err.Error(), "poništen") {
			t.Errorf("SetTaskStatus za poništen nalog: %v", err)
		}

		// IspraviPrijepis: zapis iz drugog dnevnika, tuđi zapis, nepoznata vrsta, prazan tekst, krivo područje i uspješan ispravak
		if err := s.IspraviPrijepis(ctx, admin, perms, opsegSektora, j1, drugiZapis.ID, models.JournalEntry{Kind: models.EntryKindNote, Text: "x"}); err == nil || !strings.Contains(err.Error(), "nije pronađen") {
			t.Errorf("IspraviPrijepis iz drugog dnevnika: %v", err)
		}
		if err := s.IspraviPrijepis(ctx, operater, opPerms, opsegSektora, j1, napomena.ID, models.JournalEntry{Kind: models.EntryKindNote, Text: "x"}); err == nil || !strings.Contains(err.Error(), "tuđi") {
			t.Errorf("IspraviPrijepis tuđeg zapisa: %v", err)
		}
		if err := s.IspraviPrijepis(ctx, admin, perms, opsegSektora, j1, napomena.ID, models.JournalEntry{Kind: "NEPOZNATA", Text: "x"}); err == nil || !strings.Contains(err.Error(), "nepoznata vrsta") {
			t.Errorf("IspraviPrijepis nepoznate vrste: %v", err)
		}
		if err := s.IspraviPrijepis(ctx, admin, perms, opsegSektora, j1, napomena.ID, models.JournalEntry{Kind: models.EntryKindNote, Text: "   "}); err == nil || !strings.Contains(err.Error(), "mora imati tekst") {
			t.Errorf("IspraviPrijepis praznog teksta: %v", err)
		}
		tudePodrucje := 99
		if err := s.IspraviPrijepis(ctx, admin, perms, opsegSektora, j1, napomena.ID, models.JournalEntry{Kind: models.EntryKindNote, Text: "x", Podrucje: &tudePodrucje}); err == nil || !strings.Contains(err.Error(), "nije u sektoru") {
			t.Errorf("IspraviPrijepis tuđeg područja: %v", err)
		}
		if err := s.IspraviPrijepis(ctx, admin, perms, opsegSektora, j1, napomena.ID, models.JournalEntry{Kind: models.EntryKindNote, Text: "Ispravljen tekst"}); err != nil {
			t.Errorf("valjan IspraviPrijepis: %v", err)
		}
	})

	t.Run("izmjene odbijene kad se dnevnik ovjeri između otvaranja i spremanja", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		s := NewJournalService(o.dnevnici, nil, nil)
		j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Prijepis COP", Year: 2026, Reconstruction: true}
		if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
		zapis := &models.JournalEntry{JournalID: j.ID, Date: dan, Kind: models.EntryKindNote, Text: "Izvorni zapis", UserID: admin.ID.String(), UserName: admin.FullName}
		nalog := &models.JournalEntry{JournalID: j.ID, Date: dan, Kind: models.EntryKindTask, Side: models.EntrySideContractor,
			Text: "Izvorni nalog", Status: models.TaskOpen, DavateljID: davatelj.ID.String(), Davatelj: davatelj.FullName, UserID: admin.ID.String(), UserName: admin.FullName}
		for _, e := range []*models.JournalEntry{zapis, nalog} {
			if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
				t.Fatal(err)
			}
		}

		// dnevnik je otvoren kao neovjeren (j.ZakljucenoAt == nil), a druga
		// transakcija ga u međuvremenu ovjeri prije nego što spremanje prođe
		tx, err := o.baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		sad := time.Now().UTC()
		if _, err := tx.ExecContext(ctx, `UPDATE journals SET zakljucio_id = ?, zakljucio = 'Vinko Vodić', zakljuceno_at = ? WHERE id = ?`, admin.ID.String(), sad, j.ID); err != nil {
			t.Fatal(err)
		}

		gotovo := make(chan error, 1)
		go func() {
			gotovo <- s.IspraviPrijepis(ctx, admin, perms, opseg, j, zapis.ID, models.JournalEntry{Kind: models.EntryKindNote, Text: "Promijenjen nakon ovjere"})
		}()
		time.Sleep(80 * time.Millisecond)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if err := cekaj(t, gotovo); err == nil || !strings.Contains(err.Error(), "ovjereni dnevnik više se ne mijenja") {
			t.Fatalf("IspraviPrijepis na u međuvremenu ovjerenom dnevniku: %v", err)
		}
		if err := s.VoidEntry(ctx, admin, perms, opseg, j, zapis.ID, "kasni storno"); err == nil || !strings.Contains(err.Error(), "ovjereni dnevnik više se ne mijenja") {
			t.Fatalf("VoidEntry na u međuvremenu ovjerenom dnevniku: %v", err)
		}
		if err := s.SetTaskStatus(ctx, admin, perms, opseg, j, nalog.ID, models.TaskDone); err == nil || !strings.Contains(err.Error(), "ovjereni dnevnik više se ne mijenja") {
			t.Fatalf("SetTaskStatus na u međuvremenu ovjerenom dnevniku: %v", err)
		}
		if err := s.OdgovoriNaNalog(ctx, davatelj, j, nalog.ID, models.OdgovorPotvrden, ""); err == nil || !strings.Contains(err.Error(), "ovjereni dnevnik više se ne mijenja") {
			t.Fatalf("OdgovoriNaNalog na u međuvremenu ovjerenom dnevniku: %v", err)
		}
		gotZapis, err := o.dnevnici.GetEntry(ctx, zapis.ID)
		if err != nil || gotZapis == nil || gotZapis.Text != "Izvorni zapis" || gotZapis.Voided {
			t.Fatalf("zapis je promijenjen nakon ovjere dnevnika: %+v %v", gotZapis, err)
		}
		gotNalog, err := o.dnevnici.GetEntry(ctx, nalog.ID)
		if err != nil || gotNalog == nil || gotNalog.Status != models.TaskOpen || gotNalog.Odgovor != "" {
			t.Fatalf("nalog je promijenjen nakon ovjere dnevnika: %+v %v", gotNalog, err)
		}
	})
}
