package repository

import (
	"errors"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Oznaka kvara ide u zajednički kanal; druga oznaka iste letve dok je prva
// otvorena se odbija, zatvaranje je nova verzija, a brisanje pogrešne
// oznake ostavlja spomenik.
func TestOznakaKvaraUredjaja(t *testing.T) {
	c := noviCvor(t, "ured")
	repo := NewKvarUredjajaRepository(c.db, c.rec)
	sada := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	if err := repo.Oznaci(ctxRaz, &models.KvarUredjaja{Letva: "izmisljena", Od: sada.Add(time.Hour)}, sada); !errors.Is(err, models.ErrKvarUBuducnosti) {
		t.Errorf("u budućnosti: %v", err)
	}
	if ima(t, c, `SELECT count(*) FROM record_versions`) {
		t.Fatal("kriva oznaka upisala je verziju")
	}
	k := models.KvarUredjaja{Letva: "izmisljena", Od: sada.Add(-2 * time.Hour), Razlog: " ne javlja se ", Oznacio: "Ana Anić", OznacioID: "aanic"}
	nuzno(t, repo.Oznaci(ctxRaz, &k, sada))
	if err := repo.Oznaci(ctxRaz, &models.KvarUredjaja{Letva: "izmisljena", Od: sada}, sada); !errors.Is(err, models.ErrKvarVecOznacen) {
		t.Errorf("druga otvorena oznaka: %v", err)
	}
	nuzno(t, repo.Oznaci(ctxRaz, &models.KvarUredjaja{Letva: "druga", Od: sada}, sada))
	if v, err := c.rec.Latest(ctxRaz, EntityKvaroviUredjaja, k.ID); err != nil || v.Channel != "" {
		t.Errorf("oznaka nije u zajedničkom kanalu: %+v %v", v, err)
	}
	if err := repo.Zatvori(ctxRaz, k.ID, "Iva Ivić", "iivic", sada.Add(-3*time.Hour)); !errors.Is(err, models.ErrKrajKvara) {
		t.Errorf("zatvaranje prije početka: %v", err)
	}
	nuzno(t, repo.Zatvori(ctxRaz, k.ID, "Iva Ivić", "iivic", sada.Add(time.Hour)))
	nuzno(t, repo.Zatvori(ctxRaz, k.ID, "Netko Drugi", "x", sada.Add(5*time.Hour))) // zatvorena ostaje zatvorena
	nuzno(t, repo.Zatvori(ctxRaz, "nema-je", "x", "x", sada))
	x, err := repo.Kvar(ctxRaz, k.ID)
	if err != nil || x == nil || x.Aktivan() || !x.Do.Equal(sada.Add(time.Hour)) || x.Zatvorio != "Iva Ivić" || x.Razlog != "ne javlja se" || x.OznacioID != "aanic" {
		t.Fatalf("zatvorena: %+v %v", x, err)
	}
	// nakon zatvaranja letva smije dobiti novu oznaku
	nova := models.KvarUredjaja{Letva: "izmisljena", Od: sada.Add(2 * time.Hour)}
	nuzno(t, repo.Oznaci(ctxRaz, &nova, sada.Add(3*time.Hour)))
	popis, err := repo.ZaLetvu(ctxRaz, "izmisljena")
	if err != nil || len(popis) != 2 || popis[0].ID != nova.ID || popis[1].ID != k.ID {
		t.Fatalf("popis letve: %+v %v", popis, err)
	}

	nuzno(t, repo.Obrisi(ctxRaz, k.ID))
	nuzno(t, repo.Obrisi(ctxRaz, k.ID)) // druga ne radi ništa
	if x, err := repo.Kvar(ctxRaz, k.ID); err != nil || x != nil {
		t.Errorf("obrisana oznaka: %+v %v", x, err)
	}
	if n := brojRedaka(t, c.db, `SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityKvaroviUredjaja, k.ID); n != 3 {
		t.Errorf("u knjizi je %d verzija oznake, a trebaju 3 (oznaka, zatvaranje i spomenik)", n)
	}

	_ = c.db.Close() // zatvorena baza
	if err := repo.Obrisi(ctxRaz, nova.ID); err == nil {
		t.Error("brisanje na zatvorenoj bazi")
	}
	if _, err := repo.ZaLetvu(ctxRaz, "izmisljena"); err == nil {
		t.Error("popis na zatvorenoj bazi")
	}
	if _, err := repo.Kvar(ctxRaz, nova.ID); err == nil {
		t.Error("oznaka na zatvorenoj bazi")
	}
	if err := repo.Oznaci(ctxRaz, &models.KvarUredjaja{Letva: "treca", Od: sada}, sada); err == nil {
		t.Error("upis na zatvorenoj bazi")
	}
}

// Greška baze ne ostavlja oznaku napola: ni oznaku bez verzije ni verziju
// bez oznake. Nečitljiva primljena oznaka ne ide na površinu.
func TestOznakaKvaraGreskeBaze(t *testing.T) {
	c := noviCvor(t, "ured")
	repo := NewKvarUredjajaRepository(c.db, c.rec)
	sada := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	izvedi := func(q string) {
		t.Helper()
		if _, err := c.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	k := models.KvarUredjaja{Letva: "izmisljena", Od: sada}
	nuzno(t, repo.Oznaci(ctxRaz, &k, sada))

	izvedi(`CREATE TRIGGER bez_verzije BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'knjiga'); END`)
	if err := repo.Oznaci(ctxRaz, &models.KvarUredjaja{Letva: "druga", Od: sada}, sada); err == nil {
		t.Error("oznaka bez verzije u knjizi")
	}
	if err := repo.Zatvori(ctxRaz, k.ID, "x", "x", sada); err == nil {
		t.Error("zatvaranje bez verzije u knjizi")
	}
	if err := repo.Obrisi(ctxRaz, k.ID); err == nil {
		t.Error("brisanje bez spomenika u knjizi")
	}
	if popis, err := repo.ZaLetvu(ctxRaz, "druga"); err != nil || len(popis) != 0 {
		t.Errorf("oznaka upisana bez verzije: %+v %v", popis, err)
	}
	if x, err := repo.Kvar(ctxRaz, k.ID); err != nil || x == nil || !x.Aktivan() {
		t.Errorf("oznaka promijenjena bez verzije: %+v %v", x, err)
	}
	izvedi(`DROP TRIGGER bez_verzije`)

	izvedi(`CREATE TRIGGER bez_upisa BEFORE UPDATE ON kvarovi_uredjaja BEGIN SELECT RAISE(ABORT, 'upis'); END`)
	if err := repo.Zatvori(ctxRaz, k.ID, "x", "x", sada); err == nil {
		t.Error("zaključan upis, a greška nije javljena")
	}
	izvedi(`CREATE TRIGGER bez_brisanja BEFORE DELETE ON kvarovi_uredjaja BEGIN SELECT RAISE(ABORT, 'brisanje'); END`)
	if err := repo.Obrisi(ctxRaz, k.ID); err == nil {
		t.Error("zaključano brisanje, a greška nije javljena")
	}
	// zapis koji se ne da pročitati
	izvedi(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES ('kriv', 'kriva', 'nije vrijeme', '', '', '', '', '', 'x', 'x')`)
	if _, err := repo.ZaLetvu(ctxRaz, "kriva"); err == nil {
		t.Error("nečitljiv zapis u popisu")
	}
	izvedi(`DROP TABLE kvarovi_uredjaja`)
	if err := repo.Oznaci(ctxRaz, &models.KvarUredjaja{Letva: "treca", Od: sada}, sada); err == nil {
		t.Error("upis bez tablice")
	}

	tx, err := c.db.BeginTx(ctxRaz, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() // samo provjera
	if err := primijeniKvarUredjaja(ctxRaz, tx, ledger.Version{Payload: []byte("{")}); err == nil {
		t.Error("nečitljiva oznaka primijenjena")
	}
}
