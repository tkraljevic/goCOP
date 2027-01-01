package peers

// Brisanje kanala zapisa nastalih ovdje koje je ured poslije mijenjao ili
// obrisao, na jednom čvoru bez mreže: tuđe izmjene odlaze, ured je obrisano
// ostaje obrisano kao vlastiti spomenik, a površina se odmah obnovi iz
// onoga što ostaje u knjizi.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/ledger"
)

// vrijemeVerzije je vrijeme nastanka verzije u milisekundama, iz UUIDv7
func vrijemeVerzije(t *testing.T, id string) int64 {
	t.Helper()
	u, err := uuid.Parse(id)
	if err != nil || u.Version() != 7 {
		t.Fatalf("oznaka verzije %s: %v", id, err)
	}
	var ms int64
	for _, b := range u[:6] {
		ms = ms<<8 | int64(b)
	}
	return ms
}

// tudjiSpomenik upisuje brisanje zapisa kakvo je ovaj čvor primio s ureda
func tudjiSpomenik(t *testing.T, s *Service, kanal, entitet, id string) {
	t.Helper()
	if _, err := ledger.New(s.db, "cop-osijek-ured").ArchiveIn(ctxRub, s.db, kanal, entitet, id, map[string]string{"id": id, "obrisao": "ured"}); err != nil {
		t.Fatal(err)
	}
}

// Prijavu p-nasa napisao je laptop, a ured ju je obrisao; prijavu
// p-ispravljena laptop je napisao, a ured ispravio; p-ured je samo s
// ureda. Brisanje kanala obrisanu prijavu ostavi obrisanom vlastitim
// spomenikom, a obje prijave nastale ovdje preda primjeni sa zadnjom
// vlastitom verzijom. Drugo brisanje nema više ništa za obnoviti.
func TestBrisanjeKanalaObnavljaVlastitoIzKnjige(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	probnoBrisanje(t, s)
	kanal := "prijave/16/2026"
	vlastitaVerzija(t, s, kanal, "prijave", "p-nasa")
	tudjiSpomenik(t, s, kanal, "prijave", "p-nasa")
	vlastitaVerzija(t, s, kanal, "prijave", "p-ispravljena")
	tudjaVerzija(t, s, kanal, "prijave", "p-ispravljena")
	tudjaVerzija(t, s, kanal, "prijave", "p-ured")
	var primijenjeno []ledger.Version
	s.OnApplied(func(_ context.Context, v []ledger.Version) error {
		primijenjeno = append(primijenjeno, v...)
		return nil
	})

	uredovo, err := s.rec.Latest(ctxRub, "prijave", "p-nasa")
	if err != nil {
		t.Fatal(err)
	}

	if b := obrisiKanal(t, s, kanal); b != (Brisanje{Kanal: kanal, Verzija: 3, OstajeVerzija: 3}) {
		t.Errorf("brisanje: %+v", b)
	}
	zadnja, err := s.rec.Latest(ctxRub, "prijave", "p-nasa")
	if err != nil || !zadnja.Archived || zadnja.NodeID != "laptop-baranja" || zadnja.Channel != kanal || !strings.Contains(string(zadnja.Payload), `"obrisao":"ured"`) {
		t.Fatalf("zadnja verzija obrisane prijave: %+v %v", zadnja, err)
	}
	// vlastiti spomenik stoji odmah iza uredova, ne s vremenom brisanja
	if zadnja.VersionID <= uredovo.VersionID || vrijemeVerzije(t, zadnja.VersionID)-vrijemeVerzije(t, uredovo.VersionID) != 1 {
		t.Errorf("vlastiti spomenik %s nije milisekundu iza uredova %s", zadnja.VersionID, uredovo.VersionID)
	}
	sort.Slice(primijenjeno, func(i, j int) bool { return primijenjeno[i].EntityID < primijenjeno[j].EntityID })
	if len(primijenjeno) != 2 || primijenjeno[0].EntityID != "p-ispravljena" || primijenjeno[0].Archived || primijenjeno[0].NodeID != "laptop-baranja" ||
		primijenjeno[1].EntityID != "p-nasa" || primijenjeno[1].VersionID != zadnja.VersionID {
		t.Errorf("primijenjeno nakon brisanja: %+v", primijenjeno)
	}

	primijenjeno = nil
	if b := obrisiKanal(t, s, kanal); b != (Brisanje{Kanal: kanal, OstajeVerzija: 3}) || len(primijenjeno) != 0 {
		t.Errorf("drugo brisanje: %+v, primijenjeno %+v", b, primijenjeno)
	}
}

// Kad se vlastiti spomenik ne može upisati, ne briše se ništa. Kad se
// površina poslije brisanja ne da obnoviti, brisanje to javi s uputom.
func TestBrisanjeKanalaKadObnovaPadne(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	probnoBrisanje(t, s)
	kanal := "prijave/16/2026"
	vlastitaVerzija(t, s, kanal, "prijave", "p-nasa")
	tudjiSpomenik(t, s, kanal, "prijave", "p-nasa")
	kvarUpisa(t, s, "INSERT", "record_versions", "NEW.node_id = 'laptop-baranja'")
	if b, err := s.PurgeChannel(ctxRub, kanal); err == nil || b != (Brisanje{Kanal: kanal}) {
		t.Errorf("brisanje bez upisa spomenika: %+v %v", b, err)
	}
	if c, _ := s.rec.CountByChannel(ctxRub); c[kanal] != 2 {
		t.Errorf("knjiga kanala nakon neuspjela brisanja: %v", c)
	}

	drugi := rubniCvor(t, "laptop-drugi")
	probnoBrisanje(t, drugi)
	vlastitaVerzija(t, drugi, kanal, "prijave", "p-ispravljena")
	tudjaVerzija(t, drugi, kanal, "prijave", "p-ispravljena")
	drugi.OnApplied(func(context.Context, []ledger.Version) error { return errors.New("namjerni kvar") })
	b, err := drugi.PurgeChannel(ctxRub, kanal)
	if err == nil || !strings.HasPrefix(err.Error(), "Obrisani su zapisi koji su stigli s drugih računala, ali zapisi nastali") || b.Verzija != 1 {
		t.Errorf("obnova koja padne: %+v %v", b, err)
	}

	treci := rubniCvor(t, "laptop-treci")
	probnoBrisanje(t, treci)
	vlastitaVerzija(t, treci, kanal, "prijave", "p-ispravljena")
	tudjaVerzija(t, treci, kanal, "prijave", "p-ispravljena")
	if _, err := treci.db.Exec(`UPDATE record_versions SET created_at = 'nije vrijeme' WHERE node_id = 'laptop-treci'`); err != nil {
		t.Fatal(err)
	}
	treci.OnApplied(func(context.Context, []ledger.Version) error { return nil })
	if _, err := treci.PurgeChannel(ctxRub, kanal); err == nil || !strings.Contains(err.Error(), "Ponovno pokreni program") {
		t.Errorf("nečitljiva zadnja verzija: %v", err)
	}
}

// citajZapise javi grešku upita i retka koji se ne da pročitati
func TestCitajZapiseKadUpitPadne(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	tx, err := s.db.BeginTx(ctxRub, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := citajZapise(ctxRub, tx, `SELECT nema FROM nigdje`, nil, false); err == nil {
		t.Error("upit nad nepostojećom tablicom")
	}
	if _, err := citajZapise(ctxRub, tx, `SELECT NULL, 'p-1', 'x', 'v-1', ''`, nil, true); err == nil {
		t.Error("redak bez entiteta")
	}
	if z, err := citajZapise(ctxRub, tx, `SELECT 'prijave', 'p-1', '{}', 'v-1', 'v-2'`, nil, true); err != nil || len(z) != 1 || z[0].sadrzaj != "{}" || z[0].verzija != "v-1" || z[0].sljedeca != "v-2" {
		t.Errorf("redak sa sadržajem: %+v %v", z, err)
	}
}

// Rubni slučajevi, greške baze i plan upita na 50.000 redaka za čuvanje
// spomenika obrisanog roditelja uz živo vlastito dijete (VezeRoditelja).
func TestTudjiSpomeniciRoditeljaRuboviIGreske(t *testing.T) {
	s := rubniCvor(t, "laptop-baranja")
	if _, err := s.db.ExecContext(ctxRub, `CREATE TABLE IF NOT EXISTS roditelji_a (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctxRub, `CREATE TABLE IF NOT EXISTS roditelji_b (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := s.PrijaviBrisanje(PrijavaBrisanja{
		Za: func(kanal string) (KoraciKanala, bool) { return KoraciKanala{}, true },
		VezeRoditelja: []VezaRoditelja{
			{Dijete: "djeca_a", Stupac: "rod_id", Roditelj: "roditelji_a"},
			{Dijete: "djeca_b", Stupac: "rod_id", Roditelj: "roditelji_b"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	kanal := "dnevnici/16/2026"
	ured := ledger.New(s.db, "cop-osijek-ured")
	// 1. Roditelj koji već ima vlastitu verziju + tuđi spomenik (u vec -> preskače se)
	vlastitaVerzija(t, s, kanal, "roditelji_a", "r-vec")
	tudjiSpomenik(t, s, kanal, "roditelji_a", "r-vec")
	if _, err := s.rec.RecordIn(ctxRub, s.db, kanal, "djeca_a", "d-vec", map[string]string{"id": "d-vec", "rod_id": "r-vec"}); err != nil {
		t.Fatal(err)
	}
	// 2. Roditelj bez verzije u knjizi (ErrNoRows) i živi roditelj na površini
	if _, err := s.rec.RecordIn(ctxRub, s.db, kanal, "djeca_a", "d-nema", map[string]string{"id": "d-nema", "rod_id": "r-nema"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctxRub, `INSERT INTO roditelji_a (id) VALUES ('r-ziv')`); err != nil {
		t.Fatal(err)
	}
	tudjiSpomenik(t, s, kanal, "roditelji_a", "r-ziv")
	if _, err := s.rec.RecordIn(ctxRub, s.db, kanal, "djeca_a", "d-ziv", map[string]string{"id": "d-ziv", "rod_id": "r-ziv"}); err != nil {
		t.Fatal(err)
	}
	// 3. Obrisani roditelji iz dva različita entiteta + dva ista entiteta (provjera poretka)
	for _, x := range []struct{ ent, rid, did string }{
		{"roditelji_b", "r-b1", "d-b1"},
		{"roditelji_a", "r-a2", "d-a2"},
		{"roditelji_a", "r-a1", "d-a1"},
	} {
		tudjiSpomenik(t, s, kanal, x.ent, x.rid)
		dijeteEnt := "djeca_a"
		if x.ent == "roditelji_b" {
			dijeteEnt = "djeca_b"
		}
		if _, err := s.rec.RecordIn(ctxRub, s.db, kanal, dijeteEnt, x.did, map[string]string{"id": x.did, "rod_id": x.rid}); err != nil {
			t.Fatal(err)
		}
	}
	// 4. Dijete s nečitljivim JSON-om (preskače se bez greške)
	if _, err := s.db.ExecContext(ctxRub, `INSERT INTO record_versions
		(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES ('01960000-0000-7000-8000-000000000001', 'djeca_a', 'd-los', 'laptop-baranja', '', 0, '{los', '2026-05-01T00:00:00Z', 1, ?)`, kanal); err != nil {
		t.Fatal(err)
	}
	// 5. Roditelj čiji je zadnji spomenik u drugom kanalu (preskače se)
	if _, err := ured.ArchiveIn(ctxRub, s.db, "dnevnici/3/2026", "roditelji_a", "r-drugi", map[string]string{"id": "r-drugi"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.rec.RecordIn(ctxRub, s.db, kanal, "djeca_a", "d-drugi", map[string]string{"id": "d-drugi", "rod_id": "r-drugi"}); err != nil {
		t.Fatal(err)
	}

	oblik, najvisa := ledger.OznakeGranice(ledger.Sada())
	tx, err := s.db.BeginTx(ctxRub, nil)
	if err != nil {
		t.Fatal(err)
	}
	spomenici, err := s.spomeniciZaCuvanje(ctxRub, tx, kanal, oblik, najvisa)
	_ = tx.Rollback()
	if err != nil {
		t.Fatalf("spomeniciZaCuvanje: %v", err)
	}
	if len(spomenici) != 4 {
		t.Fatalf("očekivana 4 spomenika (r-vec, r-a1, r-a2, r-b1), dobiveno %d: %+v", len(spomenici), spomenici)
	}

	// Greška čitanja tablice roditelja
	if _, err := s.db.ExecContext(ctxRub, `DROP TABLE roditelji_b`); err != nil {
		t.Fatal(err)
	}
	tx2, err := s.db.BeginTx(ctxRub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.spomeniciZaCuvanje(ctxRub, tx2, kanal, oblik, najvisa); err == nil {
		t.Error("nedostajuća tablica roditelja nije javila grešku")
	}
	_ = tx2.Rollback()

	// Greška čitanja djece: upit u zatvorenoj transakciji mora se vratiti
	if _, err := s.tudjiSpomeniciRoditelja(ctxRub, tx2, kanal, oblik, najvisa, nil); err == nil {
		t.Error("greška čitanja djece nije javljena")
	}

	// Greška skeniranja u procitajRoditeljeDjece
	tx3, err := s.db.BeginTx(ctxRub, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := tx3.QueryContext(ctxRub, `SELECT NULL, '{}'`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := procitajRoditeljeDjece(rows, map[string][]VezaRoditelja{}); err == nil {
		t.Error("NULL entitet u procitajRoditeljeDjece nije javio grešku")
	}
	_ = rows.Close()
	_ = tx3.Rollback()

	// Plan upita na 50.000 redaka u record_versions
	txFill, err := s.db.BeginTx(ctxRub, nil)
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := txFill.PrepareContext(ctxRub, `INSERT INTO record_versions
		(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES (?, 'readings', ?, 'cop-osijek-ured', '', 0, '{}', '2026-05-01T00:00:00Z', 1, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50000; i++ {
		ch := "ocitanja/16/2026"
		if i%5 == 0 {
			ch = kanal
		}
		if _, err := stmt.ExecContext(ctxRub, fmt.Sprintf("01960001-%04x-7000-8000-%012x", i>>16, i), fmt.Sprintf("r-%d", i), ch); err != nil {
			t.Fatal(err)
		}
	}
	if err := stmt.Close(); err != nil {
		t.Fatal(err)
	}
	if err := txFill.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctxRub, `ANALYZE`); err != nil {
		t.Fatal(err)
	}
	upitDjece := `SELECT r.entity, r.payload FROM record_versions r
		WHERE r.node_id = @cvor AND r.channel = @kanal AND r.archived = 0
		  AND r.entity IN ('djeca_a', 'djeca_b')
		  AND NOT EXISTS (SELECT 1 FROM record_versions a
		                  WHERE a.entity = r.entity AND a.entity_id = r.entity_id
		                    AND a.archived = 1 AND a.version_id > r.version_id
		                    AND a.version_id GLOB @oblik AND a.version_id <= @najvisa)`
	pRows, err := s.db.QueryContext(ctxRub, "EXPLAIN QUERY PLAN "+upitDjece,
		sql.Named("cvor", s.rec.Cvor()), sql.Named("kanal", kanal),
		sql.Named("oblik", oblik), sql.Named("najvisa", najvisa))
	if err != nil {
		t.Fatal(err)
	}
	var plan []string
	for pRows.Next() {
		var id, parent, notused int
		var detail string
		if err := pRows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	_ = pRows.Close()
	tekst := strings.Join(plan, "\n")
	if strings.Contains(tekst, "SCAN record_versions") {
		t.Errorf("roditeljiVlastiteDjece radi puni SCAN record_versions:\n%s", tekst)
	}
	t.Logf("roditeljiVlastiteDjece plan:\n%s", tekst)

	// Greška čitanja record_versions u roditeljiVlastiteDjece
	pokvariTablicu(t, s, "record_versions")
	tx4, err := s.db.BeginTx(ctxRub, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.roditeljiVlastiteDjece(ctxRub, tx4, kanal, oblik, najvisa, s.prijavaBrisanja().VezeRoditelja); err == nil {
		t.Error("nečitljiva knjiga u roditeljiVlastiteDjece nije javila grešku")
	}
	if _, _, err := s.tudjiSpomenikRoditelja(ctxRub, tx4, kanal, oblik, najvisa, zapisKnjige{entitet: "roditelji_a", id: "r-a1"}); err == nil {
		t.Error("nečitljiva knjiga u tudjiSpomenikRoditelja nije javila grešku")
	}
	_ = tx4.Rollback()
}
