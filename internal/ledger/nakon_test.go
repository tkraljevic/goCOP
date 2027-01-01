package ledger

import (
	"context"
	"encoding/binary"
	"testing"

	"github.com/google/uuid"
)

// msVerzije je vrijeme nastanka verzije u milisekundama, iz UUIDv7
func msVerzije(t *testing.T, id string) int64 {
	t.Helper()
	u, err := uuid.Parse(id)
	if err != nil || u.Version() != 7 || u.Variant() != uuid.RFC4122 {
		t.Fatalf("oznaka %s nije UUIDv7: %v", id, err)
	}
	var ms int64
	for _, b := range u[:6] {
		ms = ms<<8 | int64(b)
	}
	return ms
}

// Brisanje koje ponavlja tuđe brisanje stoji u poretku milisekundu iza
// njega, a ne s današnjim vremenom: starije je od svega što je drugi čvor
// napisao poslije, pa razmjenom ne pregazi to. Dva takva brisanja dobiju
// različite oznake. Bez zadane verzije ili s verzijom bez vremena nastanka
// ne upisuje se ništa.
func TestBrisanjeIzaZadaneVerzije(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	ured := New(db, "ured")
	laptop := New(db, "laptop")
	kanal := "vodocuvarski/16/2026"
	uredovo, err := ured.ArchiveIn(ctx, db, kanal, "vodocuvarski_listovi", "l-ivo", probni{"Ivin list", 1})
	if err != nil {
		t.Fatal(err)
	}

	vlastito, err := laptop.ArchiveNakon(ctx, db, kanal, "vodocuvarski_listovi", "l-ivo", probni{"Ivin list", 1}, uredovo)
	if err != nil {
		t.Fatal(err)
	}
	if vlastito <= uredovo || msVerzije(t, vlastito)-msVerzije(t, uredovo) != 1 {
		t.Errorf("vlastito brisanje %s nije milisekundu iza uredova %s", vlastito, uredovo)
	}
	if v, err := laptop.Latest(ctx, "vodocuvarski_listovi", "l-ivo"); err != nil || v.Supersedes != uredovo || v.NodeID != "laptop" || !v.Archived {
		t.Errorf("vlastito brisanje: %+v %v", v, err)
	}
	drugo, err := laptop.ArchiveNakon(ctx, db, kanal, "vodocuvarski_listovi", "l-ivo", probni{"Ivin list", 1}, uredovo)
	if err != nil || drugo == vlastito || msVerzije(t, drugo) != msVerzije(t, vlastito) {
		t.Errorf("drugo brisanje iza iste verzije: %s (prvo %s), %v", drugo, vlastito, err)
	}

	for _, nakon := range []string{"", "nije-oznaka", uuid.NewString()} {
		if id, err := laptop.ArchiveNakon(ctx, db, kanal, "vodocuvarski_listovi", "l-pero", probni{"Perin list", 1}, nakon); err == nil {
			t.Errorf("brisanje iza %q upisano kao %s", nakon, id)
		}
	}
	if n, err := laptop.History(ctx, "vodocuvarski_listovi", "l-pero"); err != nil || len(n) != 0 {
		t.Errorf("neuspjela brisanja ostavila su verzije: %v %v", n, err)
	}
}

// uuid7UMs slaže kanonski UUIDv7 sa zadanim milisekundama i zadnjim bajtom
func uuid7UMs(ms uint64, zadnji byte) string {
	var u uuid.UUID
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], ms)
	copy(u[:6], b[2:])
	u[6] = 0x70
	u[8] = 0x80
	u[15] = zadnji
	return u.String()
}

// ArchiveIzmedu upisuje vlastiti spomenik strogo između tuđeg spomenika i
// novije verzije (i kad su nastale u istoj ili susjednoj milisekundi), s
// prethodnicom na tuđem spomeniku umjesto na novijoj verziji.
func TestArchiveIzmedu(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	laptop := New(db, "laptop")
	kanal := "vodocuvarski/16/2026"
	const bazaMs uint64 = 1_780_000_000_000

	for _, sc := range []struct {
		ime   string
		nakon string
		prije string
		istMs bool
	}{
		{"bez gornje granice", uuid7UMs(bazaMs, 1), "", false},
		{"razmak više od milisekunde", uuid7UMs(bazaMs+10, 1), uuid7UMs(bazaMs+15, 1), false},
		{"susjedna milisekunda", uuid7UMs(bazaMs+20, 1), uuid7UMs(bazaMs+21, 1), true},
		{"ista milisekunda", uuid7UMs(bazaMs+30, 0x10), uuid7UMs(bazaMs+30, 0xf0), true},
	} {
		t.Run(sc.ime, func(t *testing.T) {
			id := "l-" + sc.ime
			// upišemo tuđi spomenik i noviju verziju više sheme (koja ne smije blokirati upis iza spomenika)
			if _, err := db.ExecContext(ctx, `INSERT INTO record_versions
				(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
				VALUES (?, 'vodocuvarski_listovi', ?, 'ured', '', 1, '{"id":"x"}', '2026-05-10T08:00:00Z', 1, ?)`,
				sc.nakon, id, kanal); err != nil {
				t.Fatal(err)
			}
			if sc.prije != "" {
				if _, err := db.ExecContext(ctx, `INSERT INTO record_versions
					(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
					VALUES (?, 'vodocuvarski_listovi', ?, 'ured', ?, 0, '{"id":"x"}', '2026-05-10T08:00:01Z', 99, ?)`,
					sc.prije, id, sc.nakon, kanal); err != nil {
					t.Fatal(err)
				}
			}
			v1, err := laptop.ArchiveIzmedu(ctx, db, kanal, "vodocuvarski_listovi", id, probni{"nacrt", 1}, sc.nakon, sc.prije)
			if err != nil {
				t.Fatalf("ArchiveIzmedu: %v", err)
			}
			if !IspravnaOznaka(v1) {
				t.Fatalf("neispravna oznaka %q", v1)
			}
			if v1 <= sc.nakon {
				t.Errorf("oznaka %s nije iza %s", v1, sc.nakon)
			}
			if sc.prije != "" && v1 >= sc.prije {
				t.Errorf("oznaka %s nije ispred %s", v1, sc.prije)
			}
			if !sc.istMs && msVerzije(t, v1)-msVerzije(t, sc.nakon) != 1 {
				t.Errorf("razmak %d ms umjesto 1 ms", msVerzije(t, v1)-msVerzije(t, sc.nakon))
			}
			var sup string
			if err := db.QueryRowContext(ctx, `SELECT supersedes FROM record_versions WHERE version_id = ?`, v1).Scan(&sup); err != nil || sup != sc.nakon {
				t.Errorf("prethodnica spomenika = %q (%v), očekivano %q", sup, err, sc.nakon)
			}
		})
	}

	// greške: bez nakon, neispravne oznake, krivi redoslijed i bez mjesta između susjednih oznaka
	for _, g := range []struct{ nakon, prije string }{
		{"", ""},
		{"nije-uuid", uuid7UMs(bazaMs, 2)},
		{uuid7UMs(bazaMs, 1), "nije-uuid"},
		{uuid7UMs(bazaMs, 5), uuid7UMs(bazaMs, 5)},
		{uuid7UMs(bazaMs, 5), uuid7UMs(bazaMs, 4)},
		{uuid7UMs(bazaMs, 1), uuid7UMs(bazaMs, 2)},
	} {
		if _, err := laptop.ArchiveIzmedu(ctx, db, kanal, "vodocuvarski_listovi", "l-greska", probni{"x", 1}, g.nakon, g.prije); err == nil {
			t.Errorf("ArchiveIzmedu(%q, %q) uspio bez greške", g.nakon, g.prije)
		}
	}
}
