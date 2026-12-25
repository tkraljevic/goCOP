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

// Rukovoditelj branjenog područja otvara jedini dnevnik COP-a sektora, a u
// njega upisuje samo za svoje područje i tuđe zapise ne dira. Zaglavlje i
// kraj dnevnika i dalje mijenja uprava sektora, a aktivna obrana ostaje po
// sektoru (Odluke (11. 12. 2026.)). Osobe su izmišljene.
func TestRukovoditeljPodrucjaUDnevnikuCOPa(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cop-podrucje.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (15, 'B', 'Mali sliv Prvi', 'VGI Prvi', 'Prvovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (20, 'B', 'Mali sliv Drugi', 'VGI Drugi', 'Drugovo')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	s := NewJournalService(repository.NewJournalRepository(baza, ledger.New(baza, "test")), nil, nil)
	sektor, bp15, bp20 := "B", 15, 20
	osoba := func(ime string, d models.Duty) (*models.User, *models.UserPermissions) {
		d.IsActive = true
		u := &models.User{ID: uuid.New(), FullName: ime, IsActive: true, Duties: []models.Duty{d}}
		return u, models.NewUserPermissions(*u)
	}
	ana, anaOvl := osoba("Ana Anić", models.Duty{Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &bp15})
	ivo, ivoOvl := osoba("Ivo Ivić", models.Duty{Role: models.RoleAreaDeputy, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &bp20})
	voditelj, upravaOvl := osoba("Iva Ivić", models.Duty{Role: models.RoleCopLeader, ScopeType: models.ScopeSector, SectorID: &sektor})
	drugi, drugiOvl := osoba("Marko Markić", models.Duty{Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: new(string), AreaID: new(int)})

	if !s.MozeOtvoritiCOP(anaOvl, "B") || !s.MozeOtvoritiCOP(ivoOvl, "B") || s.MozeOtvoritiCOP(anaOvl, "D") || s.MozeOtvoritiCOP(drugiOvl, "B") {
		t.Fatal("dnevnik COP-a otvara rukovoditelj ili zamjenik područja svog sektora")
	}
	if UpravljaDnevnikomCOP(anaOvl, "B") || !UpravljaDnevnikomCOP(upravaOvl, "B") {
		t.Fatal("zaglavlje mijenja samo uprava sektora")
	}
	if a, err := s.AktivnaObrana(ctx, "B"); err != nil || a != nil {
		t.Fatalf("prije otvaranja obrana je preventivna: %+v %v", a, err)
	}

	pocetak := time.Now().In(models.Zagreb).Truncate(24 * time.Hour)
	kraj := pocetak.AddDate(0, 0, 5)
	if err := s.SpremiCOPDnevnik(ctx, ana, anaOvl, &models.Journal{CentarSektor: "B", StartedAt: &pocetak, EndedAt: &kraj}); err == nil ||
		!strings.Contains(err.Error(), "kraj dnevnika") {
		t.Errorf("rukovoditelj područja ne otvara dnevnik s krajem: %v", err)
	}
	j := models.Journal{CentarSektor: "B", StartedAt: &pocetak}
	if err := s.SpremiCOPDnevnik(ctx, ana, anaOvl, &j); err != nil {
		t.Fatalf("rukovoditelj područja otvara dnevnik COP-a: %v", err)
	}
	if a, err := s.AktivnaObrana(ctx, "B"); err != nil || a == nil || a.ID != j.ID {
		t.Fatalf("otvoren dnevnik znači aktivnu obranu u sektoru, bez obzira tko ga je otvorio: %+v %v", a, err)
	}
	if err := s.SpremiCOPDnevnik(ctx, voditelj, upravaOvl, &models.Journal{CentarSektor: "B", StartedAt: &pocetak}); err != nil {
		t.Fatal(err) // drugi dnevnik istog sektora ne smeta pravilu
	}
	zaglavlje := models.Journal{ID: j.ID, Title: "Moj dnevnik", StartedAt: &pocetak, EndedAt: &kraj}
	if err := s.SpremiCOPDnevnik(ctx, ana, anaOvl, &zaglavlje); err == nil {
		t.Error("rukovoditelj područja mijenja zaglavlje i kraj dnevnika COP-a")
	}

	o := models.OpsegDnevnika(j, nil, []models.Area{{ID: 15, SectorID: "B"}, {ID: 20, SectorID: "B"}})
	if svoja, sve := PodrucjaUpisaCOP(anaOvl, o); sve || len(svoja) != 1 || svoja[0] != 15 {
		t.Errorf("Ana upisuje za %v (cijeli sektor %v)", svoja, sve)
	}
	if _, sve := PodrucjaUpisaCOP(upravaOvl, o); !sve {
		t.Error("uprava sektora upisuje i za cijeli sektor")
	}
	zapis := func(podrucje *int) *models.JournalEntry {
		return &models.JournalEntry{Kind: models.EntryKindReport, Date: pocetak, Text: "dojava s nasipa", Podrucje: podrucje}
	}
	for ime, p := range map[string]*int{"cijeli sektor": nil, "tuđe područje": &bp20} {
		if err := s.DodajZapisCOP(ctx, ana, anaOvl, o, &j, zapis(p)); err == nil || !strings.Contains(err.Error(), "svoje branjeno područje") {
			t.Errorf("Ana upisuje za %s: %v", ime, err)
		}
	}
	anin := zapis(&bp15)
	if err := s.DodajZapisCOP(ctx, ana, anaOvl, o, &j, anin); err != nil {
		t.Fatalf("Ana upisuje za svoje područje: %v", err)
	}
	ivin := zapis(&bp20)
	if err := s.DodajZapisCOP(ctx, ivo, ivoOvl, o, &j, ivin); err != nil {
		t.Fatalf("zamjenik drugog područja upisuje za svoje: %v", err)
	}
	sektorski := zapis(nil)
	if err := s.DodajZapisCOP(ctx, voditelj, upravaOvl, o, &j, sektorski); err != nil {
		t.Fatalf("voditelj COP-a upisuje za cijeli sektor: %v", err)
	}

	// tuđe zapise ne dira, svoj poništava kao i dosad
	for ime, e := range map[string]*models.JournalEntry{"zamjenika drugog područja": ivin, "voditelja COP-a": sektorski} {
		if err := s.VoidEntry(ctx, ana, anaOvl, o, &j, e.ID, "krivo"); err == nil {
			t.Errorf("Ana poništava zapis %s", ime)
		}
	}
	if err := s.VoidEntry(ctx, ana, anaOvl, o, &j, anin.ID, "upisano dvaput"); err != nil {
		t.Errorf("Ana poništava svoj zapis: %v", err)
	}
	if err := s.VoidEntry(ctx, voditelj, upravaOvl, o, &j, ivin.ID, "krivo područje"); err != nil {
		t.Errorf("Centar obrane od poplava poništava tuđi zapis kao i dosad: %v", err)
	}
	if s.CanSupervise(ana, anaOvl, o, &j) || !s.CanSupervise(voditelj, upravaOvl, o, &j) {
		t.Error("nadzor u dnevniku COP-a je samo tko piše u cijelom sektoru")
	}
	_ = drugi
	if err := s.SpremiCOPDnevnik(ctx, voditelj, upravaOvl, &models.Journal{ID: uuid.NewString(), StartedAt: &pocetak}); err == nil ||
		!strings.Contains(err.Error(), "nije pronađen") {
		t.Errorf("zaglavlje nepostojećeg dnevnika: %v", err)
	}
	baza.Close()
	if err := s.SpremiCOPDnevnik(ctx, voditelj, upravaOvl, &models.Journal{ID: j.ID, StartedAt: &pocetak}); err == nil {
		t.Error("bez baze zaglavlje nije javilo grešku")
	}
	if vodiPodrucjeSektora(nil, "B") || vodiPodrucjeSektora(anaOvl, "") {
		t.Error("bez ovlasti ili bez sektora nitko ne vodi područje")
	}
}

// U prijepisu dnevnika COP-a rukovoditelj područja ispravlja samo svoj
// zapis, i to za svoje područje
func TestIspravakPrijepisaZaSvojePodrucje(t *testing.T) {
	s := &JournalService{}
	sektor, bp15 := "B", 15
	d := models.Duty{Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &bp15, IsActive: true}
	ana := &models.User{ID: uuid.New(), FullName: "Ana Anić", IsActive: true, Duties: []models.Duty{d}}
	o := models.Opseg{Sektor: "B", Podrucja: []int{15, 20}}
	if err := podrucjeUpisaCOP(models.NewUserPermissions(*ana), o, nil); err == nil {
		t.Error("bez područja")
	}
	if err := podrucjeUpisaCOP(nil, o, &bp15); err == nil {
		t.Error("bez ovlasti")
	}
	tudi := &models.JournalEntry{UserID: uuid.NewString()}
	j := &models.Journal{ID: "dn", CentarSektor: "B", Reconstruction: true}
	if err := s.tudiZapisCOP(ana, models.NewUserPermissions(*ana), o, j, tudi); err == nil || !strings.Contains(err.Error(), "tuđi zapis") {
		t.Errorf("tuđi zapis prijepisa: %v", err)
	}
}
