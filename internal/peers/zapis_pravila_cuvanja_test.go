package peers_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/pravilocuvanja"
)

// Zaključava što razmjena zapiše u rupe_pravilo i rupe_knjige pri
// pokretanju (PripremiRupe): jednokratni korak uz prvo pravilo od 12
// mjeseci s jednom letvom, pa proširenje na 24 mjeseca s dvije letve u
// sljedećoj transakciji rupa. Tuđe verzije su u zajedničkom kanalu, u
// ocitanja/16/2024, u dnevnici/16/2024 i u OCITANJA/1/2024 (velikim
// slovima), a jedna je vlastita. Očekivano je prepisano iz ispisa koda
// prije N05; pravilo čuvanja je od N05-PR21 u goCOP-ovu paketu
// pravilocuvanja, a ovaj test pokazuje svaku razliku. Ostaje u peers_test,
// kao testovi karte, jer treba sat zapisa rupa (ZadajSatOdbijenih); s peers
// u syncnet ne ide.
//
// namjerno promijenjeno: N05-PR18. Prvi korak bira kanale kao i ostatak
// ograde (kanalOcitanja), pa kanal OCITANJA/1/2024 s velikim slovima više
// ne dobije redak. Prije je birao s LIKE, koji ne razlikuje velika i mala
// slova.
func TestZapisPravilaCuvanjaStalan(t *testing.T) {
	ctx := context.Background()
	put := filepath.Join(t.TempDir(), "gocop.db")
	baza, err := db.BazaIzPredloska(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	n, err := peers.LoadNode(put, "laptop-zapis", "laptop-zapis", "test")
	if err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "laptop-zapis")
	s, err := peers.NewService(baza, rec, n, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	sat := time.Date(2026, 10, 15, 8, 0, 0, 0, time.UTC)
	s.ZadajSatOdbijenih(func() time.Time { return sat })

	verzija := func(id, cvor, kanal string) ledger.Version {
		return ledger.Version{VersionID: id, Entity: "probni", EntityID: "z-" + id[len(id)-3:], NodeID: cvor,
			Payload: json.RawMessage(`{}`), CreatedAt: sat, SchemaVersion: 1, Channel: kanal}
	}
	if n, err := rec.Apply(ctx, []ledger.Version{
		verzija("0190a000-0000-7000-8000-000000000301", "ured-osijek", ""),
		verzija("0190a000-0000-7000-8000-000000000302", "ured-osijek", "ocitanja/16/2024"),
		verzija("0190a000-0000-7000-8000-000000000303", "ured-osijek", "ocitanja/16/2024"),
		verzija("0190a000-0000-7000-8000-000000000304", "ured-osijek", "dnevnici/16/2024"),
		verzija("0190a000-0000-7000-8000-000000000305", "ured-osijek", "OCITANJA/1/2024"),
		verzija("0190a000-0000-7000-8000-000000000306", "laptop-zapis", "ocitanja/16/2024"),
	}); err != nil || n != 6 {
		t.Fatalf("upisano %d verzija: %v", n, err)
	}

	var b strings.Builder
	korak := func(naslov string) {
		fmt.Fprintf(&b, "== %s\n", naslov)
		zapisiRetke(t, &b, baza, `SELECT mjeseci, pracene, rub, CAST(zapisano AS TEXT), typeof(zapisano) FROM rupe_pravilo ORDER BY id`)
		zapisiRetke(t, &b, baza, `SELECT node_id, channel, odbijeno_od, odbijeno_do, trazi_od, trazi_do, CAST(trazi_nastalo AS TEXT), typeof(trazi_nastalo)
			FROM rupe_knjige ORDER BY node_id, channel`)
	}
	pravilo := func(mjeseci int, pracene ...string) {
		rub := sat.AddDate(0, -mjeseci, 0)
		stanje := func() (uint64, time.Time) { return uint64(mjeseci), rub }
		s.PostaviPraviloPrihvata(pravilocuvanja.Novo(func() (int, []string) { return mjeseci, pracene }, stanje))
		s.PostaviStanjePrihvata(stanje)
	}

	korak("prije pravila")
	pravilo(12, "station:letva-b")
	s.PripremiRupe(ctx)
	korak("12 mjeseci, jedna letva")
	sat = sat.Add(90 * time.Minute)
	pravilo(24, "station:letva-b", "station:letva-a")
	s.PripremiRupe(ctx)
	korak("24 mjeseca, dvije letve")

	const ocekivano = `== prije pravila
== 12 mjeseci, jedna letva
12|["station:letva-b"]|2025-10-15T08:00:00Z|2026-10-15 08:00:00 +0000 UTC|text
ured-osijek|||0190a000-0000-7000-8000-000000000301|||NULL|null
ured-osijek|ocitanja/16/2024||0190a000-0000-7000-8000-000000000303|||NULL|null
== 24 mjeseca, dvije letve
24|["station:letva-b","station:letva-a"]|2024-10-15T09:30:00Z|2026-10-15 09:30:00 +0000 UTC|text
ured-osijek|||||0190a000-0000-7000-8000-000000000301|2026-10-15 09:30:00 +0000 UTC|text
ured-osijek|ocitanja/16/2024||||0190a000-0000-7000-8000-000000000303|2026-10-15 09:30:00 +0000 UTC|text
`
	if b.String() != ocekivano {
		t.Errorf("zapis pravila čuvanja nije isti:\n%s\ntreba:\n%s", b.String(), ocekivano)
	}
}

// zapisiRetke zapiše svaki redak upita kao vrijednosti odvojene s „|”;
// NULL je zapisan kao NULL. Vremena se čitaju kao tekst (CAST), jer
// upravljač stupac DATETIME vrati kao time.Time i zapis u bazi se ne vidi.
func zapisiRetke(t *testing.T, b *strings.Builder, baza *sql.DB, upit string) {
	t.Helper()
	rows, err := baza.Query(upit)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	stupci, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		vrijednosti := make([]sql.NullString, len(stupci))
		polja := make([]any, len(stupci))
		for i := range vrijednosti {
			polja[i] = &vrijednosti[i]
		}
		if err := rows.Scan(polja...); err != nil {
			t.Fatal(err)
		}
		dijelovi := make([]string, len(stupci))
		for i, v := range vrijednosti {
			dijelovi[i] = "NULL"
			if v.Valid {
				dijelovi[i] = v.String
			}
		}
		b.WriteString(strings.Join(dijelovi, "|") + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
