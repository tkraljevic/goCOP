package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// Čišćenje briše samo verzije koje razmjena danas ne bi primila; ispravne,
// i one malo ispred sata, ostaju
func TestObrisiNeispravne(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "laptop-baranja")
	ctx := context.Background()
	sada := time.Now()
	ubaci := func(id, autor string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES (?, 'stations', ?, ?, '', 0, '{}', ?, 1, '')`, id, id, autor, sada.UTC()); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := rec.ObrisiNeispravne(ctx, sada); err != nil || n != 0 {
		t.Fatalf("prazna knjiga: %d %v", n, err)
	}
	dobra := oznakaU(sada.Add(-time.Hour), "000000000001")
	ubaci(dobra, "cop-osijek")
	ubaci(oznakaU(sada.Add(NajviseUnaprijed-time.Second), "000000000002"), "cop-osijek")
	ubaci("~", "cop-osijek")
	ubaci("ffffffff-ffff-7fff-bfff-ffffffffffff", "cop-osijek")
	ubaci(oznakaU(sada.Add(-2*time.Hour), "000000000003"), "cop|osijek")
	n, err := rec.ObrisiNeispravne(ctx, sada)
	if err != nil || n != 3 {
		t.Fatalf("obrisano %d, %v; očekivano 3", n, err)
	}
	if n := brojVerzija(t, db); n != 2 {
		t.Errorf("u knjizi %d verzija, očekivano 2", n)
	}
	if ostalo, _, err := rec.NeispravneUKnjizi(ctx, sada, 0); err != nil || ostalo != 0 {
		t.Errorf("nakon čišćenja neispravnih %d, %v", ostalo, err)
	}
	if v, err := rec.Latest(ctx, "stations", dobra); err != nil || v == nil {
		t.Errorf("ispravna verzija je obrisana: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.ObrisiNeispravne(ctx, sada); err == nil {
		t.Error("zatvorena baza mora javiti grešku")
	}
}

// Kad brisanje ne prođe, knjiga ostaje kakva je bila
func TestObrisiNeispravneKadBrisanjeNeProde(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "laptop-baranja")
	if _, err := db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES ('~', 'stations', 's1', 'cop-osijek', '', 0, '{}', ?, 1, '')`, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER bez_brisanja BEFORE DELETE ON record_versions BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`); err != nil {
		t.Fatal(err)
	}
	if n, err := rec.ObrisiNeispravne(context.Background(), time.Now()); err == nil || n != 0 {
		t.Fatalf("obrisano %d, %v; očekivana greška", n, err)
	}
	if n := brojVerzija(t, db); n != 1 {
		t.Errorf("u knjizi %d verzija, očekivano 1", n)
	}
}

// Entitet koji u sadržaju nosi svoje vrijeme: ono se uspoređuje s vremenom u
// oznaci te verzije, a ne sa satom računala koje je prima. Zato je ishod isti
// danas i za mjesec dana. Dok se gledao sat, verzija je samo čekala, a kad bi
// joj došlo vrijeme, stala bi iza onoga što je u međuvremenu odlučeno, ili ne bi
// stigla nikad, jer je granica razmjene već prešla preko nje. Takvu verziju
// knjiga ne upisuje, a ako je već u njoj, briše je čišćenje. Ostali entiteti s
// istim sadržajem ostaju.
func TestVrijemeUZapisu(t *testing.T) {
	PostaviVrijemeZapisa("odluke_probno", func(v Version) time.Time {
		var p struct{ Kad time.Time }
		if json.Unmarshal(v.Payload, &p) != nil {
			return time.Time{}
		}
		return p.Kad
	})
	t.Cleanup(func() {
		shemeMu.Lock()
		defer shemeMu.Unlock()
		delete(vremena, "odluke_probno")
	})
	db := openTestDB(t)
	rec := New(db, "laptop-baranja")
	ctx, sada := context.Background(), time.Now()
	napisana := sada.Add(-time.Hour).Truncate(time.Millisecond)
	verzija := func(red, entitet, sadrzaj string) Version {
		return Version{VersionID: oznakaU(napisana, red), Entity: entitet, EntityID: red, NodeID: "cop-osijek", Payload: json.RawMessage(sadrzaj)}
	}
	uz := func(pomak time.Duration) string {
		return `{"Kad":"` + napisana.Add(pomak).UTC().Format(time.RFC3339Nano) + `"}`
	}
	var sve []Version
	for _, p := range []struct {
		v      Version
		razlog error
	}{
		{verzija("000000000001", "odluke_probno", uz(-time.Minute)), nil},
		{verzija("000000000002", "odluke_probno", uz(NajviseUnaprijed)), nil},
		{verzija("000000000003", "odluke_probno", uz(NajviseUnaprijed+time.Second)), ErrZapisIspredOznake},
		{verzija("000000000004", "odluke_probno", `{"Kad":"nije vrijeme"}`), nil},
		{verzija("000000000005", "stations", uz(24*time.Hour)), nil},
	} {
		for _, sat := range []time.Time{sada, sada.AddDate(0, 1, 0)} {
			if err := ProvjeriPrimljenu(p.v, "laptop-baranja", sat); !errors.Is(err, p.razlog) {
				t.Errorf("%s %s, sat %s: %v, očekivano %v", p.v.Entity, p.v.Payload, sat, err, p.razlog)
			}
		}
		sve = append(sve, p.v)
	}
	if n, err := rec.Apply(ctx, sve); err != nil || n != 4 {
		t.Fatalf("upisano %d, %v; očekivane 4", n, err)
	}
	if _, err := db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES (?, 'odluke_probno', 's3', 'cop-osijek', '', 0, ?, ?, 1, '')`, sve[2].VersionID, string(sve[2].Payload), sada.UTC()); err != nil {
		t.Fatal(err)
	}
	if n, err := rec.ObrisiNeispravne(ctx, sada); err != nil || n != 1 {
		t.Errorf("obrisano %d, %v; očekivana 1", n, err)
	}
	if n := brojVerzija(t, db); n != 4 {
		t.Errorf("u knjizi %d verzija, očekivane 4", n)
	}
}
