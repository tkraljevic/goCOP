package repository

import (
	"errors"
	"strings"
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
	if _, err := repo.Zatvori(ctxRaz, k.ID, "Iva Ivić", "iivic", sada.Add(-3*time.Hour)); !errors.Is(err, models.ErrKrajKvara) {
		t.Errorf("zatvaranje prije početka: %v", err)
	}
	if n, err := repo.Zatvori(ctxRaz, k.ID, "Iva Ivić", "iivic", sada.Add(time.Hour)); err != nil || n != 1 {
		t.Errorf("zatvaranje: %d %v", n, err)
	}
	// zatvorena ostaje zatvorena, a oznake koje nema nema što zatvoriti
	if n, err := repo.Zatvori(ctxRaz, k.ID, "Netko Drugi", "x", sada.Add(5*time.Hour)); err != nil || n != 0 {
		t.Errorf("ponovno zatvaranje: %d %v", n, err)
	}
	nuzno(t, samoGreska(repo.Zatvori(ctxRaz, "nema-je", "x", "x", sada)))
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

	// popisi letava čitaju sve odjednom: po letvi, najnovija prva
	poLetvama, err := repo.PoLetvama(ctxRaz)
	if err != nil || len(poLetvama) != 2 || len(poLetvama["druga"]) != 1 {
		t.Fatalf("oznake po letvama: %+v %v", poLetvama, err)
	}
	if o := poLetvama["izmisljena"]; len(o) != 2 || o[0].ID != nova.ID || o[1].ID != k.ID || o[1].Do == nil {
		t.Errorf("oznake letve među svima: %+v", o)
	}

	if n, err := repo.Obrisi(ctxRaz, k.ID); err != nil || n != 1 {
		t.Fatalf("brisanje: %d %v", n, err)
	}
	if n, err := repo.Obrisi(ctxRaz, k.ID); err != nil || n != 0 { // druga ne radi ništa
		t.Fatalf("drugo brisanje: %d %v", n, err)
	}
	nuzno(t, samoGreska(repo.ObrisiSamo(ctxRaz, k.ID)))
	if x, err := repo.Kvar(ctxRaz, k.ID); err != nil || x != nil {
		t.Errorf("obrisana oznaka: %+v %v", x, err)
	}
	if n := brojRedaka(t, c.db, `SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityKvaroviUredjaja, k.ID); n != 3 {
		t.Errorf("u knjizi je %d verzija oznake, a trebaju 3 (oznaka, zatvaranje i spomenik)", n)
	}

	_ = c.db.Close() // zatvorena baza
	if _, err := repo.Obrisi(ctxRaz, nova.ID); err == nil {
		t.Error("brisanje na zatvorenoj bazi")
	}
	if _, err := repo.ObrisiSamo(ctxRaz, nova.ID); err == nil {
		t.Error("brisanje jedne na zatvorenoj bazi")
	}
	if _, err := repo.ZaLetvu(ctxRaz, "izmisljena"); err == nil {
		t.Error("popis na zatvorenoj bazi")
	}
	if o, err := repo.PoLetvama(ctxRaz); err == nil || o != nil {
		t.Errorf("oznake po letvama na zatvorenoj bazi: %+v", o)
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
	if _, err := repo.Zatvori(ctxRaz, k.ID, "x", "x", sada); err == nil {
		t.Error("zatvaranje bez verzije u knjizi")
	}
	if _, err := repo.Obrisi(ctxRaz, k.ID); err == nil {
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
	if _, err := repo.Zatvori(ctxRaz, k.ID, "x", "x", sada); err == nil {
		t.Error("zaključan upis, a greška nije javljena")
	}
	izvedi(`CREATE TRIGGER bez_brisanja BEFORE DELETE ON kvarovi_uredjaja BEGIN SELECT RAISE(ABORT, 'brisanje'); END`)
	if _, err := repo.Obrisi(ctxRaz, k.ID); err == nil {
		t.Error("zaključano brisanje, a greška nije javljena")
	}
	if _, err := repo.ObrisiSamo(ctxRaz, k.ID); err == nil {
		t.Error("zaključano brisanje jedne, a greška nije javljena")
	}
	// zapis koji se ne da pročitati
	izvedi(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES ('kriv', 'kriva', 'nije vrijeme', '', '', '', '', '', 'x', 'x')`)
	if _, err := repo.ZaLetvu(ctxRaz, "kriva"); err == nil {
		t.Error("nečitljiv zapis u popisu")
	}
	izvedi(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES ('kriv2', 'izmisljena', 'nije vrijeme', '', '', '', '', '', 'x', 'x')`)
	if _, err := repo.Zatvori(ctxRaz, k.ID, "x", "x", sada); err == nil {
		t.Error("zatvaranje uz nečitljivu drugu oznaku letve")
	}
	if _, err := repo.Obrisi(ctxRaz, k.ID); err == nil {
		t.Error("brisanje uz nečitljivu drugu oznaku letve")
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

// Dva računala bez veze označe kvar iste letve, pa nakon razmjene letva ima
// dvije otvorene oznake. „Uređaj opet radi” zatvara obje, a brisanje
// pogrešne otvorene oznake miče obje, na oba računala.
func TestDvijeOtvoreneOznakeIzRazmjene(t *testing.T) {
	sada := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	otvorenih := func(c *cvor) int {
		t.Helper()
		return brojRedaka(t, c.db, `SELECT count(*) FROM kvarovi_uredjaja WHERE letva = 'izmisljena' AND do_ IS NULL`)
	}
	oznaciNaOba := func() (*cvor, *cvor, *KvarUredjajaRepository, models.KvarUredjaja, models.KvarUredjaja) {
		t.Helper()
		ured, laptop := noviCvor(t, "ured"), noviCvor(t, "laptop")
		ka := models.KvarUredjaja{Letva: "izmisljena", Od: sada.Add(-3 * time.Hour), Oznacio: "Ana Anić"}
		kb := models.KvarUredjaja{Letva: "izmisljena", Od: sada.Add(-time.Hour), Oznacio: "Ivo Ivić"}
		nuzno(t, NewKvarUredjajaRepository(ured.db, ured.rec).Oznaci(ctxRaz, &ka, sada))
		rb := NewKvarUredjajaRepository(laptop.db, laptop.rec)
		nuzno(t, rb.Oznaci(ctxRaz, &kb, sada))
		posalji(t, ured, laptop)
		posalji(t, laptop, ured)
		if otvorenih(ured) != 2 || otvorenih(laptop) != 2 {
			t.Fatalf("nakon razmjene otvorenih: ured %d, laptop %d", otvorenih(ured), otvorenih(laptop))
		}
		return ured, laptop, rb, ka, kb
	}

	ured, laptop, rb, _, kb := oznaciNaOba()
	if n, err := rb.Zatvori(ctxRaz, kb.ID, "Ivo Ivić", "iivic", sada); err != nil || n != 2 {
		t.Fatalf("zatvaranje otvorenih: %d %v", n, err)
	}
	posalji(t, laptop, ured)
	if otvorenih(ured) != 0 || otvorenih(laptop) != 0 {
		t.Errorf("nakon zatvaranja otvorenih: ured %d, laptop %d", otvorenih(ured), otvorenih(laptop))
	}
	popis, err := NewKvarUredjajaRepository(ured.db, ured.rec).ZaLetvu(ctxRaz, "izmisljena")
	if err != nil || len(popis) != 2 || popis[1].Zatvorio != "Ivo Ivić" || !popis[1].Do.Equal(sada) {
		t.Errorf("zatvorene oznake na uredu: %+v %v", popis, err)
	}

	ured, laptop, rb, _, kb = oznaciNaOba()
	if n, err := rb.Obrisi(ctxRaz, kb.ID); err != nil || n != 2 {
		t.Fatalf("brisanje otvorenih: %d %v", n, err)
	}
	posalji(t, laptop, ured)
	if n := brojRedaka(t, ured.db, `SELECT count(*) FROM kvarovi_uredjaja`); n != 0 || otvorenih(laptop) != 0 {
		t.Errorf("nakon brisanja na uredu ostalo %d oznaka, na laptopu %d otvorenih", n, otvorenih(laptop))
	}

	// gumb u popisu oznaka briše samo svoju oznaku
	ured, laptop, rb, ka, kb := oznaciNaOba()
	if o, err := rb.ObrisiSamo(ctxRaz, kb.ID); err != nil || o == nil || o.ID != kb.ID {
		t.Fatalf("brisanje samo svoje: %+v %v", o, err)
	}
	posalji(t, laptop, ured)
	if otvorenih(ured) != 1 || otvorenih(laptop) != 1 {
		t.Errorf("nakon brisanja jedne: ured %d, laptop %d otvorenih", otvorenih(ured), otvorenih(laptop))
	}
	if x, err := rb.Kvar(ctxRaz, ka.ID); err != nil || x == nil || !x.Aktivan() {
		t.Errorf("druga oznaka nakon brisanja jedne: %+v %v", x, err)
	}

	// zatvaranje prije početka druge oznake: ona završava na svom početku
	ured, _, _, ka, kb = oznaciNaOba()
	ra := NewKvarUredjajaRepository(ured.db, ured.rec)
	nuzno(t, samoGreska(ra.Zatvori(ctxRaz, ka.ID, "Ana Anić", "aanic", sada.Add(-2*time.Hour))))
	if x, err := ra.Kvar(ctxRaz, kb.ID); err != nil || x == nil || x.Aktivan() || !x.Do.Equal(kb.Od) {
		t.Errorf("kasnija oznaka: %+v %v", x, err)
	}
}

// Zatvorena oznaka briše se sama, a druga oznaka iste letve ostaje.
func TestBrisanjeZatvoreneOznake(t *testing.T) {
	c := noviCvor(t, "ured")
	repo := NewKvarUredjajaRepository(c.db, c.rec)
	sada := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	stara := models.KvarUredjaja{Letva: "izmisljena", Od: sada.Add(-5 * time.Hour)}
	nuzno(t, repo.Oznaci(ctxRaz, &stara, sada))
	nuzno(t, samoGreska(repo.Zatvori(ctxRaz, stara.ID, "x", "x", sada.Add(-4*time.Hour))))
	nova := models.KvarUredjaja{Letva: "izmisljena", Od: sada.Add(-2 * time.Hour)}
	nuzno(t, repo.Oznaci(ctxRaz, &nova, sada))
	if n, err := repo.Obrisi(ctxRaz, stara.ID); err != nil || n != 1 {
		t.Fatalf("brisanje zatvorene: %d %v", n, err)
	}
	if popis, err := repo.ZaLetvu(ctxRaz, "izmisljena"); err != nil || len(popis) != 1 || popis[0].ID != nova.ID {
		t.Errorf("nakon brisanja zatvorene: %+v %v", popis, err)
	}
}

// samoGreska je greška iz para (vrijednost, greška), za nuzno.
func samoGreska[T any](_ T, err error) error { return err }

// Oznaka s krajem nastaje zatvorena, s krajem u istoj verziji, i smije se
// upisati i dok letva ima otvorenu oznaku. Kraj prije početka se odbija.
func TestZatvorenaOznakaKvara(t *testing.T) {
	c := noviCvor(t, "ured")
	repo := NewKvarUredjajaRepository(c.db, c.rec)
	sada := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	otvorena := models.KvarUredjaja{Letva: "izmisljena", Od: sada.Add(-2 * time.Hour)}
	nuzno(t, repo.Oznaci(ctxRaz, &otvorena, sada))
	kraj := sada.Add(-170 * time.Hour)
	k := models.KvarUredjaja{Letva: "izmisljena", Od: sada.Add(-171 * time.Hour), Do: &kraj, Oznacio: "Ana Anić"}
	nuzno(t, repo.Oznaci(ctxRaz, &k, sada))
	x, err := repo.Kvar(ctxRaz, k.ID)
	if err != nil || x == nil || x.Aktivan() || !x.Do.Equal(kraj) {
		t.Fatalf("zatvorena oznaka: %+v %v", x, err)
	}
	v, err := c.rec.Latest(ctxRaz, EntityKvaroviUredjaja, k.ID)
	if err != nil || !strings.Contains(string(v.Payload), `"do":`) {
		t.Errorf("verzija bez kraja: %s %v", v.Payload, err)
	}
	prerano := sada.Add(-172 * time.Hour)
	if err := repo.Oznaci(ctxRaz, &models.KvarUredjaja{Letva: "izmisljena", Od: sada.Add(-171 * time.Hour), Do: &prerano}, sada); !errors.Is(err, models.ErrKrajKvara) {
		t.Errorf("kraj prije početka: %v", err)
	}
}
