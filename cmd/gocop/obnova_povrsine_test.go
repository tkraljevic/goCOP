package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/repository"
)

// Očitanje koje je u knjizi, a nema ga u tablici, vrati obnova pri
// pokretanju i to zapiše u dnevnik. Primljena razmjena ne pokreće obnovu: ona
// prolazi cijelu knjigu, a razmjena i uvoz idu u paketima. Kad nema što
// popraviti, obnova ne piše ništa, a grešku zapiše.
func TestObnovaPovrsineIdePriPokretanju(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obnova.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	repository.SetReadingHistoryPolicy(repository.ReadingHistoryPolicy{})
	cm := 140
	rd := &models.Reading{StationID: "letva-proba", MeasuredAt: time.Now().UTC().Add(-time.Hour), LevelCm: &cm,
		Source: models.ReadingSourceManual}
	if err := repository.NewReadingRepository(baza, rec).Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	// primjena se nije dovršila: verzija je u knjizi, a retka nema
	if _, err := baza.Exec(`DELETE FROM readings`); err != nil {
		t.Fatal(err)
	}
	ocitanja := func() int {
		t.Helper()
		var n int
		if err := baza.QueryRow(`SELECT count(*) FROM readings`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })

	// razmjena koja ne donosi ništa za ovo očitanje ne prolazi cijelu knjigu
	if err := primljeno(ctx, baza, rec, nil, &razmjenaArhive{}, nil); err != nil {
		t.Fatal(err)
	}
	if n := ocitanja(); n != 0 || zapis.Len() != 0 {
		t.Fatalf("primljena razmjena je pokrenula obnovu: %d očitanja, dnevnik:\n%s", n, zapis.String())
	}

	obnoviPovrsinu(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "Obnova površine: upisano što je bilo samo u knjizi: očitanja 1") || ocitanja() != 1 {
		t.Errorf("dnevnik ne kaže što je obnova upisala:\n%s", zapis.String())
	}
	zapis.Reset()
	obnoviPovrsinu(ctx, baza, rec)
	if zapis.Len() != 0 {
		t.Errorf("obnova bez popravka piše u dnevnik:\n%s", zapis.String())
	}
	baza.Close()
	obnoviPovrsinu(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "Obnova površine nije dovršena") {
		t.Errorf("greška obnove nije u dnevniku:\n%s", zapis.String())
	}
}

// kljucKojiGleda je ključ mreže koji pri svakom pitanju pogleda koliko je očitanja
// tada na površini
type kljucKojiGleda struct {
	repository.PotpisMreze
	ocitanja func() int
	vidjeno  []int
}

func (k *kljucKojiGleda) DrziKljucMreze() bool {
	k.vidjeno = append(k.vidjeno, k.ocitanja())
	return true
}

// Računi kojima je uprava istekla usklađuju se prije nego što primljeno ili obnova
// pri pokretanju dođe na površinu: poslije bi promjena koja čeka već prošla. Tada se
// i primljene izmjene računa uspoređuju s odlukama. Greška ide u dnevnik i ne
// zaustavlja ostalo.
func TestIstekleUpraveUskladjujuSePrijePovrsine(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "istekle.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	cm := 140
	rd := &models.Reading{StationID: "letva-proba", MeasuredAt: time.Now().UTC().Add(-time.Hour), LevelCm: &cm,
		Source: models.ReadingSourceManual}
	if err := repository.NewReadingRepository(baza, rec).Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	kljuc := &kljucKojiGleda{ocitanja: func() int {
		var n int
		if err := baza.QueryRow(`SELECT count(*) FROM readings`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}}
	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	if _, err := baza.Exec(`ALTER TABLE prava_na_potvrdi RENAME TO sklonjeno`); err != nil {
		t.Fatal(err)
	}
	verzije, err := rec.LatestOf(ctx, []string{repository.EntityReadings})
	if err != nil || len(verzije) != 1 {
		t.Fatalf("verzije očitanja %+v %v", verzije, err)
	}
	for put, x := range map[string]struct {
		radi  func()
		treba []int // koliko je očitanja na površini kad se pita za ključ
	}{
		"primljeno": {func() {
			if err := primljeno(ctx, baza, rec, kljuc, nil, verzije); err != nil {
				t.Error(err)
			}
		}, []int{0, 0}}, // istekle uprave, pa primljene izmjene računa
		"pokretanje": {func() { obnovaPriPokretanju(ctx, baza, rec, kljuc) }, []int{0}},
	} {
		if _, err := baza.Exec(`DELETE FROM readings`); err != nil {
			t.Fatal(err)
		}
		kljuc.vidjeno = nil
		zapis.Reset()
		x.radi()
		if !slices.Equal(kljuc.vidjeno, x.treba) || kljuc.ocitanja() != 1 {
			t.Errorf("%s: pri usklađivanju je na površini bilo %v očitanja, poslije %d; treba %v i 1", put, kljuc.vidjeno, kljuc.ocitanja(), x.treba)
		}
		if !strings.Contains(zapis.String(), "računi nisu usklađeni s odlukama") {
			t.Errorf("%s: greška usklađivanja nije u dnevniku:\n%s", put, zapis.String())
		}
	}

	// dok zbog kvara baze nije usklađen nijedan račun, primjena ih ne dira
	osoba := &models.User{Username: "ana.anic", FullName: "Ana Anić", Email: "ana@primjer.hr", IsActive: true}
	if err := repository.NewUserRepository(baza, rec).CreateUser(osoba, nil); err != nil {
		t.Fatal(err)
	}
	racuni, err := rec.LatestOf(ctx, []string{repository.EntityUsers})
	if err != nil || len(racuni) != 1 {
		t.Fatalf("verzije računa %+v %v", racuni, err)
	}
	if _, err := baza.Exec(`UPDATE users SET full_name = 'Ana Horvat'`); err != nil {
		t.Fatal(err)
	}
	var ime string
	if err := primljeno(ctx, baza, rec, kljuc, nil, racuni); err != nil {
		t.Error(err)
	}
	if err := baza.QueryRow(`SELECT full_name FROM users`).Scan(&ime); err != nil || ime != "Ana Horvat" {
		t.Errorf("uz kvar baze račun je primijenjen: %q, %v", ime, err)
	}

	// kvar pri usporedbi računa s odlukama: primjena se svejedno pokuša
	if _, err := baza.Exec(`ALTER TABLE sklonjeno RENAME TO prava_na_potvrdi; DROP TABLE network`); err != nil {
		t.Fatal(err)
	}
	zapis.Reset()
	if err := primljeno(ctx, baza, rec, kljuc, nil, racuni); err == nil || !strings.Contains(zapis.String(), "nisu uspoređene s odlukama") {
		t.Errorf("kvar pri usporedbi: %v, dnevnik:\n%s", err, zapis.String())
	}
}

// Račun koji se poslije isteka uprave ne da uskladiti primljeno i pokretanje preskaču:
// lozinka koja na njemu čeka odluku ne prođe, dnevnik kaže koji je to račun i zašto, a
// ostalo se primijeni. Kad kvar prođe, račun se uskladi.
func TestNeuskladjenRacunSePreskace(t *testing.T) {
	ctx := context.Background()
	baza, rec, mreza, _ := cvorPlocice(t)
	if err := mreza.CreateNetwork(ctx, "Proba"); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.PotpisiStanjePrava(ctx, baza, rec, mreza); err != nil {
		t.Fatal(err)
	}
	racuni := repository.NewUserRepository(baza, rec)
	racuni.PostaviPotpisMreze(mreza)
	ana := models.User{Username: "ana.anic", FullName: "Ana Anić", PasswordHash: "prava", IsActive: true, OrgType: models.OrgHrvatskeVode}
	rok := time.Now().Add(1500 * time.Millisecond)
	if err := racuni.CreateUser(&ana, nil); err != nil {
		t.Fatal(err)
	}
	if err := racuni.AddDuty(&models.Duty{ID: uuid.New(), UserID: ana.ID, Role: models.RoleGlobalAdmin, ScopeType: models.ScopeAll,
		IsActive: true, IsTemporary: true, ExpiresAt: &rok}); err != nil {
		t.Fatal(err)
	}
	// primi je razmjena: laptop šalje račun u, a ovo računalo ga upiše i primijeni
	primi := func(u models.User) {
		t.Helper()
		time.Sleep(2 * time.Millisecond)
		p, err := json.Marshal(struct {
			models.User
			PasswordHash string `json:"password_hash"`
		}{u, u.PasswordHash})
		if err != nil {
			t.Fatal(err)
		}
		v := []ledger.Version{{VersionID: uuid.Must(uuid.NewV7()).String(), Entity: repository.EntityUsers, EntityID: u.ID.String(),
			NodeID: "laptop-baranja", Payload: p, CreatedAt: time.Now(), SchemaVersion: ledger.SchemaVersion}}
		if _, err := rec.Apply(ctx, v); err != nil {
			t.Fatal(err)
		}
		if err := primljeno(ctx, baza, rec, mreza, nil, v); err != nil {
			t.Error(err)
		}
	}
	ana.PasswordHash = "s-laptopa"
	primi(ana)
	time.Sleep(time.Until(rok.Add(10 * time.Millisecond)))

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	stanje := func(kada, treba string) {
		t.Helper()
		var lozinka, promjena string
		if err := baza.QueryRow(`SELECT u.password_hash, p.stanje FROM users u JOIN prava_na_potvrdi p ON p.entity_id = u.id
			WHERE u.id = ?`, ana.ID.String()).Scan(&lozinka, &promjena); err != nil || lozinka != "prava" || promjena != treba {
			t.Errorf("%s: lozinka %q, promjena %q, %v; treba prava i %q", kada, lozinka, promjena, err, treba)
		}
	}
	if _, err := baza.Exec(`CREATE TRIGGER kvar BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`); err != nil {
		t.Fatal(err)
	}
	for kada, radi := range map[string]func(){
		"pokretanje": func() { obnovaPriPokretanju(ctx, baza, rec, mreza) },
		"primljeno": func() {
			if err := primljeno(ctx, baza, rec, mreza, nil, nil); err != nil {
				t.Error(err)
			}
		},
	} {
		zapis.Reset()
		radi()
		stanje(kada, repository.PravaCeka)
		if !strings.Contains(zapis.String(), "Ana Anić (ana.anic)") || !strings.Contains(zapis.String(), "proba kvara") {
			t.Errorf("%s: u dnevniku ne piše koji račun nije usklađen i zašto:\n%s", kada, zapis.String())
		}
	}
	if _, err := baza.Exec(`DROP TRIGGER kvar`); err != nil {
		t.Fatal(err)
	}
	iva := models.User{ID: uuid.New(), Username: "iva.ivic", FullName: "Iva Ivić", IsActive: true, OrgType: models.OrgHrvatskeVode}
	primi(iva)
	stanje("poslije kvara", repository.PravaOdbijeno)
	if _, err := racuni.GetUserByID(iva.ID); err != nil {
		t.Errorf("novi račun: %v", err)
	}
}

// Izmjena s laptopa koji za zamijenjenu lozinku ne zna stigne baš kad se odbijanje ne da
// upisati. Ni primljeno ni ponovno pokretanje je ne primijene, a dnevnik kaže koji je to
// račun. Kad kvar prođe, pokretanje je odbije, a telefon iz nje ostane.
func TestZastarjelaIzmjenaCekaDoPokretanja(t *testing.T) {
	ctx := context.Background()
	baza, rec, mreza, _ := cvorPlocice(t)
	rec.UzPrimljeno(repository.ZabiljeziZaPregled(mreza)) // kao main.go
	racuni := repository.NewUserRepository(baza, rec)
	racuni.PostaviPotpisMreze(mreza)
	ana := models.User{Username: "ana.anic", FullName: "Ana Anić", PasswordHash: "stara", IsActive: true, OrgType: models.OrgHrvatskeVode}
	uprava := models.Duty{ID: uuid.New(), Role: models.RoleGlobalAdmin, ScopeType: models.ScopeAll, IsActive: true}
	uBazi := func(upit string) {
		t.Helper()
		if _, err := baza.Exec(upit); err != nil {
			t.Fatal(err)
		}
	}
	for _, korak := range []func() error{
		func() error { return mreza.CreateNetwork(ctx, "Proba") },
		func() error { _, err := repository.PotpisiStanjePrava(ctx, baza, rec, mreza); return err },
		func() error {
			return racuni.CreateUser(&models.User{Username: "admin", FullName: "Ivo Ivić", IsActive: true, IsGlobalAdmin: true, OrgType: models.OrgHrvatskeVode}, nil)
		},
		func() error { return racuni.CreateUser(&ana, nil) },
		func() error { uprava.UserID = ana.ID; return racuni.AddDuty(&uprava) },
		func() error { return racuni.ChangePassword(ana.ID, "nova") },
		func() error { return racuni.RevokeDuty(uprava.ID) },
	} {
		if err := korak(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	ana.Phone, ana.UpdatedAt = "031 2", time.Now().UTC()
	sadrzaj, err := json.Marshal(struct {
		models.User
		PasswordHash string `json:"password_hash"`
	}{ana, ana.PasswordHash})
	if err != nil {
		t.Fatal(err)
	}
	s := []ledger.Version{{VersionID: uuid.Must(uuid.NewV7()).String(), Entity: repository.EntityUsers, EntityID: ana.ID.String(),
		NodeID: "laptop-baranja", Payload: sadrzaj, CreatedAt: time.Now(), SchemaVersion: ledger.SchemaVersion}}
	if _, err := rec.Apply(ctx, s); err != nil {
		t.Fatal(err)
	}
	uBazi(`CREATE TRIGGER kvar BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`)

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	racun := func(kada, lozinka, telefon string) {
		t.Helper()
		var l, f string
		if err := baza.QueryRow(`SELECT password_hash, phone FROM users WHERE id = ?`, ana.ID.String()).Scan(&l, &f); err != nil || l != lozinka || f != telefon {
			t.Errorf("%s: lozinka %q, telefon %q, %v; treba %q i %q", kada, l, f, err, lozinka, telefon)
		}
	}
	if err := primljeno(ctx, baza, rec, mreza, nil, s); err != nil {
		t.Error(err)
	}
	racun("primljeno uz kvar", "nova", "")
	zapis.Reset()
	obnovaPriPokretanju(ctx, baza, rec, mreza)
	racun("pokretanje uz kvar", "nova", "")
	if !strings.Contains(zapis.String(), "Ana Anić (ana.anic)") || !strings.Contains(zapis.String(), "proba kvara") {
		t.Errorf("u dnevniku ne piše koji račun čeka i zašto:\n%s", zapis.String())
	}
	uBazi(`DROP TRIGGER kvar`)
	obnovaPriPokretanju(ctx, baza, rec, mreza)
	racun("pokretanje poslije kvara", "nova", "031 2")
}

// Pri pokretanju dnevnik kaže koliko je obnova površine trajala i koliko
// očitanja ima više verzija: ispravljeno očitanje broji se, neispravljeno ne.
// Greška baze ne zaustavlja pokretanje, nego ide u dnevnik.
func TestObnovaPriPokretanjuJavljaTrajanjeIBroj(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obnova.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	repository.SetReadingHistoryPolicy(repository.ReadingHistoryPolicy{})
	ocitanja := repository.NewReadingRepository(baza, rec)
	for i, cm := range []int{140, 150} {
		rd := &models.Reading{StationID: "letva-proba", MeasuredAt: time.Now().UTC().Add(-time.Duration(i+1) * time.Hour), LevelCm: &cm,
			Source: models.ReadingSourceManual}
		if err := ocitanja.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			ispravak := cm + 2
			rd.LevelCm = &ispravak
			if err := ocitanja.Update(ctx, rd); err != nil {
				t.Fatal(err)
			}
		}
	}

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })

	obnovaPriPokretanju(ctx, baza, rec, nil)
	if !strings.Contains(zapis.String(), "Obnova površine pri pokretanju: zadnja verzija ") ||
		!strings.Contains(zapis.String(), "(od toga 1 očitanja)") {
		t.Errorf("dnevnik ne kaže trajanje i broj očitanja s više verzija:\n%s", zapis.String())
	}

	// baza koja se ne da čitati: greške idu u dnevnik, a pokretanje ide dalje
	zapis.Reset()
	baza.Close()
	obnovaPriPokretanju(ctx, baza, rec, nil)
	if !strings.Contains(zapis.String(), "očitanja s više verzija nisu prebrojena") {
		t.Errorf("greška brojanja nije u dnevniku:\n%s", zapis.String())
	}
}

// Dnevnik pri pokretanju kaže kojim se računima vratila izmjena i koje treba
// pregledati, a sažetak lozinke u njega ne ide
func TestDnevnikVracenihIzmjena(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "racuni.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() }) // samo testna baza
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	racuni := repository.NewUserRepository(baza, rec)
	u := models.User{Username: "ana.anic", FullName: "Ana Anić", PasswordHash: "stari-sazetak", IsActive: true, OrgType: models.OrgHrvatskeVode}
	if err := racuni.CreateUser(&u, nil); err != nil {
		t.Fatal(err)
	}
	var staro string
	if err := baza.QueryRow(`SELECT payload FROM record_versions WHERE entity_id = ?`, u.ID.String()).Scan(&staro); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if err := racuni.ChangePassword(u.ID, "novi-sazetak"); err != nil {
		t.Fatal(err)
	}
	// stanje koje je ostavio stariji program: prijava je zadnja i na površini
	if _, err := rec.Record(ctx, baza, repository.EntityUsers, u.ID.String(), json.RawMessage(staro)); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`UPDATE users SET password_hash = 'stari-sazetak' WHERE id = ?`, u.ID.String()); err != nil {
		t.Fatal(err)
	}

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	obnovaPriPokretanju(ctx, baza, rec, nil)
	javiVraceneIzmjene([]repository.VracenaIzmjena{{Ime: "Iva Ivić", Pregledati: true}})
	for _, treba := range []string{"Računi: Ana Anić ima opet zadnju izmjenu", "(vrijedi zadnja postavljena lozinka)", "Računi: Iva Ivić ima potvrđena prava prema starijim podacima"} {
		if !strings.Contains(zapis.String(), treba) {
			t.Errorf("u dnevniku nema %q:\n%s", treba, zapis.String())
		}
	}
	if strings.Contains(zapis.String(), "sazetak") {
		t.Errorf("u dnevniku je sažetak lozinke:\n%s", zapis.String())
	}
	zapis.Reset()
	obnovaPriPokretanju(ctx, baza, rec, nil)
	if strings.Contains(zapis.String(), "Računi:") {
		t.Errorf("drugo pokretanje opet javlja vraćene izmjene:\n%s", zapis.String())
	}
}

// Zapis bez zapisa na koji se oslanja (ovdje list bez dnevnika) program
// razmjeni javlja kao zapis bez oslonca, pa ga brisanje kanala ne prikaže
// kao grešku; druga greška ostaje greška
func TestPrimljenoBezOslonca(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	list := ledger.Version{VersionID: "01a00000-0000-7000-8000-000000000001", Entity: repository.EntityJournalSheets, EntityID: "l-1",
		NodeID: "cop-ured", Payload: []byte(`{"id":"l-1","journal_id":"nema","date":"2026-03-02T00:00:00Z"}`), SchemaVersion: ledger.SchemaVersion}
	if _, err := rec.Apply(ctx, []ledger.Version{list}); err != nil {
		t.Fatal(err)
	}
	if err := primljeno(ctx, baza, rec, nil, nil, []ledger.Version{list}); !errors.Is(err, peers.ErrBezOslonca) {
		t.Errorf("list bez dnevnika: %v", err)
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	if err := primljeno(ctx, baza, rec, nil, nil, []ledger.Version{list}); err == nil || errors.Is(err, peers.ErrBezOslonca) {
		t.Errorf("zatvorena baza: %v", err)
	}
}

// Popravak nečitljivih vremena pri pokretanju u dnevnik piše tablicu i
// oznaku zapisa, bez imena. Greška u tablici ide u dnevnik, a pokretanje ide
// dalje. Greška popravka u knjizi zaustavi pokretanje.
func TestPopravakVremenaPriPokretanju(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "vremena.db"))
	if err != nil {
		t.Fatal(err)
	}
	los := time.Date(10000, 1, 1, 4, 30, 0, 0, time.UTC)
	if _, err := baza.Exec(`INSERT INTO users (id, username, password_hash, full_name, org_type, created_at, updated_at)
		VALUES ('racun-1', 'iva', '-', 'Iva Ivić', 'HRVATSKE_VODE', ?, ?)`, los, los); err != nil {
		t.Fatal(err)
	}
	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })

	pokreni := func() error {
		zapis.Reset()
		return popraviVremena(context.Background(), baza, ledger.New(baza, "ured"))
	}
	if err := pokreni(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(zapis.String(), "zapisa po tablici: users 1 (racun-1)") || strings.Contains(zapis.String(), "Iva") {
		t.Errorf("dnevnik:\n%s", zapis.String())
	}
	if err := pokreni(); err != nil || zapis.Len() != 0 {
		t.Errorf("drugo pokretanje nije trebalo ništa javiti: %v\n%s", err, zapis.String())
	}
	if _, err := baza.Exec(`ALTER TABLE duties RENAME COLUMN expires_at TO x`); err != nil {
		t.Fatal(err)
	}
	if err := pokreni(); err != nil || !strings.Contains(zapis.String(), "nije dovršen, pokušat će se iznova") {
		t.Errorf("greška tablice: %v, dnevnik:\n%s", err, zapis.String())
	}
	if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at)
		VALUES (?, 'users', 'racun-1', 'ured', '{}', ?)`, uuid.Must(uuid.NewV7()).String(), los); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`CREATE TRIGGER kvar BEFORE UPDATE ON record_versions BEGIN SELECT RAISE(ABORT, 'kvar'); END`); err != nil {
		t.Fatal(err)
	}
	if err := pokreni(); !errors.Is(err, repository.ErrNastanakNijePopravljen) || !strings.Contains(err.Error(), "kvar") {
		t.Errorf("greška popravka u knjizi: %v", err)
	}
}

// Pokretanje (run) popravi nečitljiva vremena prije svega što čita zapise, pa
// obnovi površinu, a prava potpisuje tek nad obnovljenom. Kad popravak ne
// uspije, stane. Razmjena zna kojim zapisima vrijeme popravlja prije nego što
// računalo potpiše stare zapise i počne razmjenjivati. Prije toga knjiga zna i da
// primljene izmjene računa čekaju usporedbu s odlukama.
func TestPokretanjePopravljaVremenaPrijeObnove(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	mjesto, stane := map[string]token.Pos{}, false
	ast.Inspect(f, func(n ast.Node) bool {
		fn, jest := n.(*ast.FuncDecl)
		if jest && fn.Name.Name != "run" {
			return false
		}
		if uvjet, ok := n.(*ast.IfStmt); ok && uvjet.Init != nil && zove(uvjet.Init, "popraviVremena") {
			stane = zove(uvjet.Body, "Fatalf")
		}
		if c, ok := n.(*ast.CallExpr); ok {
			ime := imePoziva(c)
			if mjesto[ime] == token.NoPos {
				mjesto[ime] = c.Pos()
			}
		}
		return true
	})
	if !stane {
		t.Error("run nastavlja i kad popravak vremena u knjizi ne uspije")
	}
	red := []string{"popraviVremena", "RunFixups", "UzPrimljeno", "ZabiljeziZaPregled", "PostaviPopravakNastanka", "PotpisiVlastiteStare", "obnovaPriPokretanju", "upisiPunjenjeUKnjigu", "potpisiStanjePrava", "preracunajIstek", "Serve"}
	for i, ime := range red {
		if mjesto[ime] == token.NoPos {
			t.Errorf("run ne zove %s", ime)
		} else if i > 0 && mjesto[ime] < mjesto[red[i-1]] {
			t.Errorf("run zove %s prije %s", ime, red[i-1])
		}
	}
}

// imePoziva je ime pozvane funkcije ili metode, bez paketa
func imePoziva(c *ast.CallExpr) string {
	switch x := c.Fun.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return ""
}

// zove javlja ima li u dijelu koda poziv funkcije tog imena
func zove(dio ast.Node, ime string) (ima bool) {
	ast.Inspect(dio, func(n ast.Node) bool {
		c, jest := n.(*ast.CallExpr)
		ima = ima || jest && imePoziva(c) == ime
		return !ima
	})
	return ima
}
