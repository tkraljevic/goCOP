package repository

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Isti upis dnevnika mijenjaju dva ili tri računala prije razmjene:
// poništenje, stanje naloga i odgovor davatelja slažu se iz svih živih
// verzija po zadnjoj svjesnoj izmjeni (Supersedes), a upisano poništenje
// nikad ne nestaje.

func noviNalogUpisa(t *testing.T, c *cvor) *models.JournalEntry {
	t.Helper()
	e := &models.JournalEntry{
		JournalID:  osnovaDnevnik,
		Date:       danRedoslijeda,
		Kind:       models.EntryKindTask,
		Side:       models.EntrySideContractor,
		Text:       "Učvrstiti nasip na probnoj dionici",
		Status:     models.TaskOpen,
		DavateljID: "u-davatelj",
		Davatelj:   "Ivo Davatelj",
		UserID:     "u-izvodjac",
		UserName:   "Ana Izvođač",
	}
	nuzno(t, NewJournalRepository(c.db, c.rec).SaveEntry(ctxRaz, e))
	return e
}

func izmijeniUpis(t *testing.T, c *cvor, id string, f func(*models.JournalEntry)) {
	t.Helper()
	nuzno(t, NewJournalRepository(c.db, c.rec).IzmijeniUpis(ctxRaz, id, func(e *models.JournalEntry, _ *models.JournalSheet, _ *models.Journal) error {
		f(e)
		return nil
	}))
}

func ponistiUpis(razlog, tko string) func(*models.JournalEntry) {
	return func(e *models.JournalEntry) {
		e.Voided, e.VoidReason, e.VoidedBy = true, razlog, tko
	}
}

func stanjeNaloga(s string) func(*models.JournalEntry) {
	return func(e *models.JournalEntry) { e.Status = s }
}

func odgovorNaloga(odg, napomena string, kad time.Time) func(*models.JournalEntry) {
	return func(e *models.JournalEntry) {
		t := kad.UTC()
		e.Odgovor, e.OdgovorNapomena, e.OdgovorAt = odg, napomena, &t
	}
}

func opisUpisa(t *testing.T, c *cvor, id string) string {
	t.Helper()
	e, err := NewJournalRepository(c.db, c.rec).GetEntry(ctxRaz, id)
	nuzno(t, err)
	if e == nil {
		return "nema upisa"
	}
	kad := "-"
	if e.OdgovorAt != nil {
		kad = e.OdgovorAt.UTC().Format(time.RFC3339Nano)
	}
	return fmt.Sprintf("%v|%s|%s|%s|%s|%s|%s", e.Voided, e.VoidReason, e.VoidedBy, e.Status, e.Odgovor, e.OdgovorNapomena, kad)
}

func TestUpisDnevnikaSDvaRacunala(t *testing.T) {
	tOdg := time.Date(2026, 9, 20, 11, 30, 0, 0, time.UTC)
	htioOdg := tOdg.Format(time.RFC3339Nano)
	type korak struct {
		racunalo int
		f        func(*models.JournalEntry)
	}
	for _, s := range []struct {
		opis   string
		koraci []korak
		htio   string
	}{
		{
			"poništenje pa stanje naloga na drugom računalu",
			[]korak{{0, ponistiUpis("krivi nalog", "Iva Nadzor")}, {1, stanjeNaloga(models.TaskDone)}},
			"true|krivi nalog|Iva Nadzor|IZVEDEN|||-",
		},
		{
			"stanje naloga pa poništenje na drugom računalu",
			[]korak{{1, stanjeNaloga(models.TaskDone)}, {0, ponistiUpis("krivi nalog", "Iva Nadzor")}},
			"true|krivi nalog|Iva Nadzor|IZVEDEN|||-",
		},
		{
			"poništenje pa odgovor davatelja na drugom računalu",
			[]korak{{0, ponistiUpis("dupli upis", "Iva Nadzor")}, {1, odgovorNaloga(models.OdgovorPotvrden, "točno rečeno", tOdg)}},
			"true|dupli upis|Iva Nadzor|OTVOREN|POTVRDIO|točno rečeno|" + htioOdg,
		},
		{
			"odgovor davatelja pa poništenje na drugom računalu",
			[]korak{{1, odgovorNaloga(models.OdgovorNijeTako, "rečeno 10 vreća", tOdg)}, {0, ponistiUpis("dupli upis", "Iva Nadzor")}},
			"true|dupli upis|Iva Nadzor|OTVOREN|NIJE_TAKO|rečeno 10 vreća|" + htioOdg,
		},
		{
			"stanje naloga pa odgovor davatelja na drugom računalu",
			[]korak{{0, stanjeNaloga(models.TaskDone)}, {1, odgovorNaloga(models.OdgovorPotvrden, "potvrđeno", tOdg)}},
			"false|||IZVEDEN|POTVRDIO|potvrđeno|" + htioOdg,
		},
		{
			"odgovor davatelja pa stanje naloga na drugom računalu",
			[]korak{{1, odgovorNaloga(models.OdgovorPotvrden, "potvrđeno", tOdg)}, {0, stanjeNaloga(models.TaskDone)}},
			"false|||IZVEDEN|POTVRDIO|potvrđeno|" + htioOdg,
		},
	} {
		t.Run(s.opis, func(t *testing.T) {
			sNedovrsenima(t)
			predlozak := noviCvor(t, "predlozak")
			a := kopijaCvora(t, predlozak, "ured")
			b := kopijaCvora(t, predlozak, "teren")
			naRedom := kopijaCvora(t, predlozak, "redom")
			naObrnuto := kopijaCvora(t, predlozak, "obrnuto")
			racunala := []*cvor{a, b}
			e := noviNalogUpisa(t, a)
			uObaSmjera(t, a, b)
			for _, k := range s.koraci {
				izmijeniUpis(t, racunala[k.racunalo], e.ID, k.f)
			}
			uObaSmjera(t, a, b)
			sve, err := a.rec.History(ctxRaz, EntityJournalEntries, e.ID)
			nuzno(t, err)
			// oba redoslijeda primanja i ponovljeno primanje
			for _, v := range slices.Backward(sve) {
				nuzno(t, primiPaket(t, naRedom, v))
			}
			for _, v := range sve {
				nuzno(t, primiPaket(t, naObrnuto, v))
			}
			for _, v := range sve {
				nuzno(t, primiPaket(t, naObrnuto, v))
			}
			svi := []*cvor{a, b, naRedom, naObrnuto}
			for _, c := range svi {
				if got := opisUpisa(t, c, e.ID); got != s.htio {
					t.Errorf("%s nakon razmjene:\n%s\nočekivano:\n%s", c.ime, got, s.htio)
				}
				if n := verzijaZapisa(t, c.db, EntityJournalEntries, e.ID); n != 3 {
					t.Errorf("%s ima %d verzija, očekivano 3 (primanje ne piše nove verzije)", c.ime, n)
				}
				_, err := ponovnoPokretanje(t, c)
				nuzno(t, err)
				if got := opisUpisa(t, c, e.ID); got != s.htio {
					t.Errorf("%s nakon ponovnog pokretanja:\n%s\nočekivano:\n%s", c.ime, got, s.htio)
				}
				_, err = SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
				nuzno(t, err)
				_, err = ponovnoPokretanje(t, c)
				nuzno(t, err)
				if got := opisUpisa(t, c, e.ID); got != s.htio {
					t.Errorf("%s nakon sažimanja i obnove:\n%s\nočekivano:\n%s", c.ime, got, s.htio)
				}
			}
		})
	}
}

func TestUpisDnevnikaTriRacunalaSviRedoslijedi(t *testing.T) {
	sNedovrsenima(t)
	predlozak := noviCvor(t, "predlozak")
	a, b, c := kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren"), kopijaCvora(t, predlozak, "centar")
	e := noviNalogUpisa(t, a)
	uObaSmjera(t, a, b)
	uObaSmjera(t, a, c)

	tOdg := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	izmijeniUpis(t, a, e.ID, ponistiUpis("kriva dionica", "Pero Nadzor"))
	izmijeniUpis(t, b, e.ID, stanjeNaloga(models.TaskDone))
	izmijeniUpis(t, c, e.ID, odgovorNaloga(models.OdgovorPotvrden, "u redu", tOdg))
	for range 2 {
		uObaSmjera(t, a, b)
		uObaSmjera(t, b, c)
		uObaSmjera(t, c, a)
	}
	htio := "true|kriva dionica|Pero Nadzor|IZVEDEN|POTVRDIO|u redu|" + tOdg.Format(time.RFC3339Nano)
	for _, x := range []*cvor{a, b, c} {
		if got := opisUpisa(t, x, e.ID); got != htio {
			t.Errorf("%s: %s, htio %s", x.ime, got, htio)
		}
	}
	sve, err := a.rec.History(ctxRaz, EntityJournalEntries, e.ID)
	nuzno(t, err)
	if len(sve) != 4 {
		t.Fatalf("očekivano 4 verzije, ima %d", len(sve))
	}
	for i, red := range sviRedoslijedi(len(sve)) {
		svjezi := kopijaCvora(t, predlozak, fmt.Sprintf("red-%d", i))
		for _, k := range red {
			nuzno(t, primiPaket(t, svjezi, sve[k]))
		}
		if got := opisUpisa(t, svjezi, e.ID); got != htio {
			t.Errorf("redoslijed %v: %s, htio %s", red, got, htio)
		}
	}
}

func TestUpisDnevnikaPonovnoOtvaranjeNakonSpajanjaISazimanje(t *testing.T) {
	sNedovrsenima(t)
	predlozak := noviCvor(t, "predlozak")
	a, b, c := kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren"), kopijaCvora(t, predlozak, "centar")
	e := noviNalogUpisa(t, a)
	uObaSmjera(t, a, b)
	uObaSmjera(t, a, c)

	tOdg := time.Date(2026, 9, 20, 13, 0, 0, 0, time.UTC)
	izmijeniUpis(t, a, e.ID, stanjeNaloga(models.TaskDone))
	izmijeniUpis(t, b, e.ID, odgovorNaloga(models.OdgovorPotvrden, "potvrđeno", tOdg))
	uObaSmjera(t, a, b)

	// na b je najnovija verzija u knjizi odgovor sa stanjem OTVOREN, a površina
	// ima IZVEDEN; ponovno otvaranje na b mora zapisati spojeno stanje i ostati
	// OTVOREN nakon razmjene i obnove (bez toga bi se vratilo IZVEDEN)
	izmijeniUpis(t, b, e.ID, stanjeNaloga(models.TaskOpen))
	// na a istodobno (s istog spojenog stanja) poništenje -> oba računala upišu
	// jednak zapis spajanja, a svaka izmjena nastavlja se na svoj
	izmijeniUpis(t, a, e.ID, ponistiUpis("ipak otkazano", "Nela Nadzor"))

	// sažimanje na b prije razmjene s c ne smije obrisati zapis spajanja ni
	// spriječiti ispravan spoj na c
	_, err := SazmiKnjigu(ctxRaz, b.db, b.rec, time.Now().Add(time.Hour))
	nuzno(t, err)
	for range 2 {
		uObaSmjera(t, a, b)
		uObaSmjera(t, b, c)
		uObaSmjera(t, c, a)
	}
	htio := "true|ipak otkazano|Nela Nadzor|OTVOREN|POTVRDIO|potvrđeno|" + tOdg.Format(time.RFC3339Nano)
	for _, x := range []*cvor{a, b, c} {
		if got := opisUpisa(t, x, e.ID); got != htio {
			t.Errorf("%s: %s, htio %s", x.ime, got, htio)
		}
		_, err := SazmiKnjigu(ctxRaz, x.db, x.rec, time.Now().Add(time.Hour))
		nuzno(t, err)
		_, err = ponovnoPokretanje(t, x)
		nuzno(t, err)
		if got := opisUpisa(t, x, e.ID); got != htio {
			t.Errorf("%s poslije sažimanja i obnove: %s, htio %s", x.ime, got, htio)
		}
	}
}

func TestUpisDnevnikaPonistenjeNeNestaje(t *testing.T) {
	sNedovrsenima(t)
	a := noviCvor(t, "ured")
	e := noviNalogUpisa(t, a)
	izmijeniUpis(t, a, e.ID, ponistiUpis("krivo upisano", "Ana Nadzor"))
	ponisteni, err := NewJournalRepository(a.db, a.rec).GetEntry(ctxRaz, e.ID)
	nuzno(t, err)
	vrijemePonistenja := ponisteni.UpdatedAt
	// stariji program ili izravna novija verzija poslije poništenja nosi Voided=false
	zadnja, err := a.rec.Latest(ctxRaz, EntityJournalEntries, e.ID)
	nuzno(t, err)
	kopija := *teret[models.JournalEntry](t, zadnja.Payload)
	kopija.Voided, kopija.VoidReason, kopija.VoidedBy = false, "", ""
	kopija.Status = models.TaskDone
	kopija.UpdatedAt = time.Now().UTC().Add(time.Minute)
	vNovija := verzijaZa(t, EntityJournalEntries, e.ID, oznakaU(time.Now().Add(time.Minute), 999), kopija)
	vNovija.Supersedes = zadnja.VersionID
	nuzno(t, primiPaket(t, a, vNovija))
	got, err := NewJournalRepository(a.db, a.rec).GetEntry(ctxRaz, e.ID)
	nuzno(t, err)
	if !got.Voided || got.VoidReason != "krivo upisano" || got.VoidedBy != "Ana Nadzor" || got.Status != models.TaskDone {
		t.Errorf("poništenje je nestalo: %+v", got)
	}
	if !got.UpdatedAt.Equal(vrijemePonistenja) {
		t.Errorf("vrijeme poništenja promijenjeno: %v, htio %v", got.UpdatedAt, vrijemePonistenja)
	}
}

func TestUpisDnevnikaJednoRacunaloIstoKaoPrije(t *testing.T) {
	sNedovrsenima(t)
	a := noviCvor(t, "ured")
	e := noviNalogUpisa(t, a)
	tOdg := time.Date(2026, 9, 20, 14, 0, 0, 0, time.UTC)
	izmijeniUpis(t, a, e.ID, stanjeNaloga(models.TaskDone))
	izmijeniUpis(t, a, e.ID, stanjeNaloga(models.TaskOpen))
	izmijeniUpis(t, a, e.ID, odgovorNaloga(models.OdgovorPotvrden, "uredu", tOdg))
	izmijeniUpis(t, a, e.ID, stanjeNaloga(models.TaskCancelled))
	if n := verzijaZapisa(t, a.db, EntityJournalEntries, e.ID); n != 5 {
		t.Fatalf("na jednom računalu upisano %d verzija, očekivano 5", n)
	}
	htio := "false|||OTKAZAN|POTVRDIO|uredu|" + tOdg.Format(time.RFC3339Nano)
	if got := opisUpisa(t, a, e.ID); got != htio {
		t.Errorf("na jednom računalu: %s, htio %s", got, htio)
	}
	// svjesno brisanje odgovora na istom računalu također prolazi
	izmijeniUpis(t, a, e.ID, func(x *models.JournalEntry) {
		x.Odgovor, x.OdgovorNapomena, x.OdgovorAt = "", "", nil
	})
	htioBez := "false|||OTKAZAN|||-"
	if got := opisUpisa(t, a, e.ID); got != htioBez {
		t.Errorf("nakon brisanja odgovora: %s, htio %s", got, htioBez)
	}
}

func TestUpisDnevnikaVerzijaNaPovrsini(t *testing.T) {
	sNedovrsenima(t)
	predlozak := noviCvor(t, "predlozak")
	a, b := kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren")
	e := noviNalogUpisa(t, a)
	uObaSmjera(t, a, b)
	izmijeniUpis(t, a, e.ID, ponistiUpis("greška", "Ana Nadzor"))
	izmijeniUpis(t, b, e.ID, stanjeNaloga(models.TaskDone))
	uObaSmjera(t, a, b)

	v := verzijeOd(t, a, EntityJournalEntries, e.ID)
	if len(v) != 3 {
		t.Fatalf("očekivano 3 verzije, ima %d", len(v))
	}
	// verzija s poništenjem (v[1]) i zadnja verzija (v[2]) ne smiju se obrisati
	provjeriOdbijenoPrikazano(t, "verzija s poništenjem", obrisiSProvjerom(t, a, v[1]))
	if !prikazanaVerzija(t, a, EntityJournalEntries, e.ID, v[2]) {
		t.Error("zadnja verzija nije prikazana")
	}
	// brisanje neovjerenog upisa skida sve verzije s površine
	_, err := a.rec.Archive(ctxRaz, a.db, EntityJournalEntries, e.ID, models.JournalEntry{ID: e.ID, JournalID: osnovaDnevnik})
	nuzno(t, err)
	if prikazanaVerzija(t, a, EntityJournalEntries, e.ID, v[1]) || prikazanaVerzija(t, a, EntityJournalEntries, e.ID, v[2]) {
		t.Error("obrisan upis ne smije imati prikazanih verzija")
	}
	// jedina čitljiva verzija upisa ne smije se obrisati kad je zadnja nečitljiva
	c := kopijaCvora(t, predlozak, "jedina")
	u := noviNalogUpisa(t, c)
	jedina := verzijeOd(t, c, EntityJournalEntries, u.ID)[0]
	_, err = c.rec.Record(ctxRaz, c.db, EntityJournalEntries, u.ID, map[string]any{"id": u.ID, "number": "krivo"})
	nuzno(t, err)
	provjeriOdbijenoPrikazano(t, "jedina čitljiva", obrisiSProvjerom(t, c, jedina))
	// mijenjaSlozeno bez živih verzija daje false
	if mijenjaSlozeno([]ledger.Version{{VersionID: "v1", Archived: true}}, "v1", nil, vrijemeUpisa, dijeloviUpisa) {
		t.Error("prazan skup živih verzija ne mijenja složeno")
	}
	// grana EntityDezurstva u VerzijaNaPovrsiniTx ostaje pokrivena
	txD, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	if ima, err := VerzijaNaPovrsiniTx(ctxRaz, txD, ledger.Version{Entity: EntityDezurstva, EntityID: "nema", VersionID: "v0"}); err != nil || ima {
		t.Errorf("EntityDezurstva prazna povijest: ima=%v err=%v", ima, err)
	}
	nuzno(t, txD.Rollback())
}

func TestUpisDnevnikaGreskeBaze(t *testing.T) {
	sNedovrsenima(t)
	a := noviCvor(t, "ured")
	e := noviNalogUpisa(t, a)
	// isto UpdatedAt kao zatečeno u bazi -> pomiče se za 1 ns i sprema ispravno
	zateceni, err := NewJournalRepository(a.db, a.rec).GetEntry(ctxRaz, e.ID)
	nuzno(t, err)
	tx, err := a.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	zateceni.Status = models.TaskDone
	nuzno(t, NewJournalRepository(a.db, a.rec).zabiljeziSpojeniUpis(ctxRaz, tx, "", zateceni))
	nuzno(t, tx.Rollback())

	// nečitljiva zadnja verzija u knjizi zaustavlja zabiljeziSpojeno
	_, err = a.db.Exec(`UPDATE record_versions SET payload = '{' WHERE entity = ? AND entity_id = ?`, EntityJournalEntries, e.ID)
	nuzno(t, err)
	if err := NewJournalRepository(a.db, a.rec).IzmijeniUpis(ctxRaz, e.ID, func(x *models.JournalEntry, _ *models.JournalSheet, _ *models.Journal) error {
		x.Status = models.TaskDone
		return nil
	}); err == nil {
		t.Error("spremanje preko nečitljive zadnje verzije prošlo je bez greške")
	}

	// primjena bez tablice record_versions javlja grešku
	b := noviCvor(t, "kvar")
	u := noviNalogUpisa(t, b)
	v, err := b.rec.Latest(ctxRaz, EntityJournalEntries, u.ID)
	nuzno(t, err)
	_, err = b.db.Exec(`ALTER TABLE record_versions RENAME TO record_versions_proba`)
	nuzno(t, err)
	tx2, err := b.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	defer tx2.Rollback()
	if err := primijeniUpisDnevnika(ctxRaz, tx2, *v); err == nil {
		t.Error("primijeniUpisDnevnika bez knjige prošlo je bez greške")
	}
	// upis bez knjige u zabiljeziSpojeniUpis (kad je tablica journal_entries nečitljiva)
	c := noviCvor(t, "kvar-tablica")
	tx3, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	defer tx3.Rollback()
	_, err = tx3.Exec(`DROP TABLE journal_entries`)
	nuzno(t, err)
	if err := NewJournalRepository(c.db, c.rec).zabiljeziSpojeniUpis(ctxRaz, tx3, "", &models.JournalEntry{ID: "x"}); err == nil {
		t.Error("zabiljeziSpojeniUpis bez tablice prošao je bez greške")
	}
	// zapis s arhiviranom zadnjom verzijom u zabiljeziSpojeno
	d := noviCvor(t, "arhiv")
	u2 := noviNalogUpisa(t, d)
	_, err = d.rec.Archive(ctxRaz, d.db, EntityJournalEntries, u2.ID, u2)
	nuzno(t, err)
	tx4, err := d.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	nuzno(t, zabiljeziSpojeno(ctxRaz, tx4, d.rec, "", EntityJournalEntries, u2.ID, u2, dijeloviUpisa))
	nuzno(t, tx4.Rollback())

	// upis na površini bez ijedne verzije u knjizi (sql.ErrNoRows u zadnjaVerzijaDijelaTx)
	_, err = d.db.Exec(`DELETE FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityJournalEntries, u2.ID)
	nuzno(t, err)
	izmijeniUpis(t, d, u2.ID, stanjeNaloga(models.TaskDone))
	if got, err := NewJournalRepository(d.db, d.rec).GetEntry(ctxRaz, u2.ID); err != nil || got.Status != models.TaskDone {
		t.Errorf("upis bez ranijih verzija u knjizi: %+v %v", got, err)
	}
}

// Upiti nad poviješću verzija moraju na 50.000 redaka koristiti indeks, bez
// punog prolaza po tablici record_versions.
func TestUpisDnevnikaExplainQueryPlan(t *testing.T) {
	c := noviCvor(t, "velika")
	tx, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	stmt, err := tx.PrepareContext(ctxRaz, `INSERT INTO record_versions
		(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES (?, ?, ?, ?, ?, 0, ?, ?, 1, '')`)
	nuzno(t, err)
	dan := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for i := range 50000 {
		ent, eid := EntityReadings, fmt.Sprintf("r-%d", i)
		if i < 500 {
			ent, eid = EntityJournalEntries, fmt.Sprintf("e-%d", i%100)
		}
		_, err = stmt.ExecContext(ctxRaz, oznakaU(dan.Add(time.Duration(i)*time.Millisecond), i), ent, eid, "ured", "", `{"id":"`+eid+`"}`, dan)
		nuzno(t, err)
	}
	nuzno(t, stmt.Close())
	nuzno(t, tx.Commit())
	_, err = c.db.ExecContext(ctxRaz, `ANALYZE`)
	nuzno(t, err)

	for naziv, q := range map[string]struct {
		sql  string
		args []any
	}{
		"povijestTx": {
			`SELECT version_id, COALESCE(supersedes, ''), node_id, archived, payload, channel, schema_version
			 FROM record_versions WHERE entity = ? AND entity_id = ? ORDER BY version_id DESC`,
			[]any{EntityJournalEntries, "e-1"},
		},
		"zadnjaVerzijaTx": {
			`SELECT archived, payload FROM record_versions WHERE entity = ? AND entity_id = ? ORDER BY version_id DESC LIMIT 1`,
			[]any{EntityJournalEntries, "e-1"},
		},
		"sazimanjePrethodnice": {
			`SELECT supersedes FROM record_versions WHERE entity = ? AND supersedes <> ''`,
			[]any{EntityJournalEntries},
		},
	} {
		rows, err := c.db.QueryContext(ctxRaz, `EXPLAIN QUERY PLAN `+q.sql, q.args...)
		nuzno(t, err)
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			nuzno(t, rows.Scan(&id, &parent, &notused, &detail))
			plan = append(plan, detail)
		}
		nuzno(t, rows.Err())
		rows.Close()
		tekst := strings.Join(plan, "; ")
		if strings.Contains(tekst, "SCAN record_versions") || !strings.Contains(tekst, "SEARCH record_versions USING INDEX") {
			t.Errorf("%s ne koristi indeks nad record_versions: %s", naziv, tekst)
		}
	}
}

func TestUpisDnevnikaObrisanINecitljiv(t *testing.T) {
	sNedovrsenima(t)
	predlozak := noviCvor(t, "predlozak")
	a, b := kopijaCvora(t, predlozak, "ured"), kopijaCvora(t, predlozak, "teren")
	repoA := NewJournalRepository(a.db, a.rec)
	j := &models.Journal{AreaID: 16, Kind: models.JournalKindMaintenanceA02, Title: "Probni A.02", Year: 2026}
	nuzno(t, repoA.SaveJournal(ctxRaz, j))
	e := &models.JournalEntry{JournalID: j.ID, Date: danRedoslijeda, Kind: models.EntryKindTask, Text: "Nalog za brisanje", Status: models.TaskOpen}
	nuzno(t, repoA.SaveEntry(ctxRaz, e))
	uObaSmjera(t, a, b)

	// izmjena na b, pa brisanje dnevnika na a -> na oba ostaje obrisan
	izmijeniUpis(t, b, e.ID, ponistiUpis("razlog", "Iva"))
	_, err := repoA.ArhivirajDnevnik(ctxRaz, j)
	nuzno(t, err)
	uObaSmjera(t, b, a)
	for _, c := range []*cvor{a, b} {
		if got := opisUpisa(t, c, e.ID); got != "nema upisa" {
			t.Errorf("%s: obrisan upis vratio se: %s", c.ime, got)
		}
		_, err := ponovnoPokretanje(t, c)
		nuzno(t, err)
		if got := opisUpisa(t, c, e.ID); got != "nema upisa" {
			t.Errorf("%s nakon obnove: %s", c.ime, got)
		}
	}

	// nečitljiva starija verzija u povijesti preskače se, a nečitljiva zadnja javlja grešku
	c := kopijaCvora(t, predlozak, "necitljiv")
	u := models.JournalEntry{ID: vid(800), JournalID: osnovaDnevnik, Number: 1, Date: danRedoslijeda, Kind: models.EntryKindTask, Status: models.TaskOpen, Text: "Nalog"}
	los := verzijaZa(t, EntityJournalEntries, u.ID, vid(1), u)
	los.Payload = []byte(strings.Replace(string(los.Payload), `"number":1`, `"number":"jedan"`, 1))
	ponisten := u
	ponisten.Voided, ponisten.VoidReason, ponisten.VoidedBy = true, "greška", "Ana"
	vPon := verzijaZa(t, EntityJournalEntries, u.ID, vid(2), ponisten)
	izveden := u
	izveden.Status = models.TaskDone
	vIzv := verzijaZa(t, EntityJournalEntries, u.ID, vid(3), izveden)
	for _, v := range []ledger.Version{vIzv, los, vPon} {
		nuzno(t, primiPaket(t, c, v))
	}
	got, err := NewJournalRepository(c.db, c.rec).GetEntry(ctxRaz, u.ID)
	nuzno(t, err)
	if !got.Voided || got.VoidReason != "greška" || got.Status != models.TaskDone {
		t.Errorf("nečitljiva starija verzija poremetila je spajanje: %+v", got)
	}
	kriva := los
	kriva.EntityID, kriva.VersionID = vid(801), vid(4)
	if err := primiPaket(t, c, kriva); err == nil {
		t.Error("nečitljiva zadnja verzija prošla je bez greške")
	}
}
