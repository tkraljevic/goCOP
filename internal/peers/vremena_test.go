package peers

// Potvrde i verzije s vremenom izvan godina od 1. do 9999.: baza ga ne zna
// pročitati, pa ne smije zaustaviti ni čitanje ostalih ni razmjenu.

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// Potvrda s vremenom izvan godina od 1. do 9999. u UTC-u ne upisuje se, a
// redak tablice s takvim vremenom ne zaustavi čitanje ostalih.
func TestVremenaIzvanGodina(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-x", "laptop-y")
	b, x, y := cl[0], cl[1], cl[2]
	daleko := time.Date(10000, 1, 1, 0, 30, 0, 0, time.UTC)

	m := *b.myMembership(ctxRub)
	for ime, upisi := range map[string]func(tx *sql.Tx) error{
		"opoziv": func(tx *sql.Tx) error {
			return b.zapisiOpoziv(ctxRub, tx, osn.network.Private(), OpozivClanstva, "laptop-x", x.node.PublicKey(), daleko, time.Now())
		},
		"članstvo": func(tx *sql.Tx) error {
			m := m
			m.ExpiresAt = daleko
			return b.upisiClanstvo(ctxRub, tx, m)
		},
		"članstvo s ovlašću": func(tx *sql.Tx) error {
			m := m
			m.Primatelj = &razmjena.Ovlast{IssuedAt: m.IssuedAt, ExpiresAt: daleko}
			return b.upisiClanstvo(ctxRub, tx, m)
		},
		"ovlast": func(tx *sql.Tx) error {
			return b.upisiOvlast(ctxRub, tx, razmjena.Ovlast{DeviceID: "x", IssuedAt: m.IssuedAt, ExpiresAt: daleko})
		},
	} {
		if err := b.uTransakciji(ctxRub, upisi); !errors.Is(err, ledger.ErrVrijemeIzvan) {
			t.Errorf("%s: %v", ime, err)
		}
	}

	for _, upit := range []string{
		`UPDATE memberships SET expires_at = ? WHERE node_id = 'laptop-x'`,
		`UPDATE peers SET last_seen = ? WHERE node_id = 'ured-a'`,
		`INSERT INTO ovlasti (node_id, public_key, network, issued_by, issued_at, expires_at, signature, created_at) VALUES ('laptop-x', 'k', 'n', 'i', ?1, ?1, 's', ?1)`,
	} {
		if _, err := osn.db.Exec(upit, daleko); err != nil {
			t.Fatal(err)
		}
	}
	if !pusta(t, osn, x) || !pusta(t, osn, y) {
		t.Error("zbog jednog retka članovi se više ne prepoznaju")
	}
	if svi, err := osn.svaClanstva(ctxRub); err != nil || len(svi) != 3 {
		t.Errorf("članstva iz tablice: %d, %v", len(svi), err)
	}
	if _, err := osn.ListPeers(ctxRub); err != nil {
		t.Errorf("popis računala: %v", err)
	}
	if _, err := osn.IzdajOvlast(ctxRub, "laptop-y"); err != nil {
		t.Errorf("ovlast: %v", err)
	}
	if popis, err := osn.ListOvlasti(ctxRub); err != nil || len(popis) != 1 {
		t.Errorf("popis ovlasti: %d, %v", len(popis), err)
	}
	if _, err := osn.RevokeMembership(ctxRub, "laptop-x"); err != nil {
		t.Errorf("opoziv: %v", err)
	}

	// Nečitljiv redak opoziva preskoči se samo uz ispravan opoziv u knjizi.
	if _, err := osn.db.Exec(`UPDATE opozivi SET opozvano_at = ?`, daleko); err != nil {
		t.Fatal(err)
	}
	if _, err := osn.ListOpozivi(ctxRub); err != nil {
		t.Errorf("popis opoziva: %v", err)
	}
	if pusta(t, osn, x) || !pusta(t, osn, y) {
		t.Error("opoziv iz knjige ne vrijedi samo za svoje računalo")
	}
	// Vrijedi i kad je u knjizi samo u verziji koja ne ide drugima.
	necitljivoU(t, osn, verzijeEntiteta(t, osn, EntityOpozivi)[0].VersionID)
	if _, err := osn.ListOpozivi(ctxRub); err != nil || pusta(t, osn, x) || !pusta(t, osn, y) {
		t.Errorf("opoziv iz verzije koja ne ide drugima: %v", err)
	}
	oznaka := OpozivClanstva + ":" + y.node.PublicKey() + ":proba"
	if _, err := osn.db.Exec(`INSERT INTO opozivi (id, vrsta, node_id, public_key, issued_at, opozvano_at, opozvao)
		VALUES (?, ?, 'laptop-y', ?, ?, ?, 'x')`, oznaka, OpozivClanstva, y.node.PublicKey(), daleko, daleko); err != nil {
		t.Fatal(err)
	}
	if _, err := osn.ListOpozivi(ctxRub); err == nil {
		t.Error("nečitljiv opoziv kojeg nema u knjizi je preskočen")
	}
	if pusta(t, osn, y) {
		t.Error("nečitljiv opoziv kojeg nema u knjizi ne poništava članstvo")
	}
	// Neispravan opoziv iste oznake u knjizi ne zamjenjuje nečitljiv redak.
	bezPotpisa := Opoziv{ID: oznaka, Vrsta: OpozivClanstva, NodeID: "laptop-y", PublicKey: y.node.PublicKey(), IssuedAt: time.Now(), OpozvanoAt: time.Now(), Potpisnik: osn.NetworkInfo().PublicKey}
	if _, err := osn.rec.Record(ctxRub, osn.db, EntityOpozivi, oznaka, bezPotpisa); err != nil {
		t.Fatal(err)
	}
	if _, err := osn.ListOpozivi(ctxRub); err == nil || pusta(t, osn, y) {
		t.Errorf("nečitljiv opoziv zamijenjen je neispravnim iz knjige: %v", err)
	}
}

// Redak članstva kojem se rok ne da pročitati ne zaustavlja
// opoziv drugih, a član kojeg je primio opozvani primatelj i s takvim je
// rokom na popisu za ponovno primanje.
func TestOpozivUzNecitljivoClanstvo(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-prim", "laptop-y")
	prim, y, x := cl[0], cl[1], rubniCvor(t, "laptop-x")
	o, err := osn.IzdajOvlast(ctxRub, "laptop-prim")
	if err != nil {
		t.Fatal(err)
	}
	if err := prim.saveOvlast(ctxRub, o); err != nil {
		t.Fatal(err)
	}
	m, err := prim.izdajClanstvo(ctxRub, "laptop-x", x.javni())
	if err != nil || m.Primatelj == nil {
		t.Fatalf("članstvo nije potpisao primatelj: %+v, %v", m, err)
	}
	if err := osn.saveMembership(ctxRub, m); err != nil {
		t.Fatal(err)
	}
	daleko := time.Date(10000, 1, 1, 0, 30, 0, 0, time.UTC)
	if _, err := osn.db.Exec(`UPDATE memberships SET expires_at = ? WHERE node_id = 'laptop-x'`, daleko); err != nil {
		t.Fatal(err)
	}
	if !pusta(t, osn, x) {
		t.Error("član s nečitljivim retkom, a valjanim članstvom u knjizi, ne ulazi")
	}
	if pogodjeni, err := osn.RevokeMembership(ctxRub, "laptop-y"); err != nil || len(pogodjeni) != 0 {
		t.Errorf("opoziv člana: %v, %v", pogodjeni, err)
	}
	if pusta(t, osn, y) {
		t.Error("opozvani član ulazi")
	}
	if pogodjeni, err := osn.OpozoviOvlast(ctxRub, "laptop-prim"); err != nil || !slices.Equal(pogodjeni, []string{"laptop-x"}) {
		t.Errorf("opoziv ovlasti: %v, %v", pogodjeni, err)
	}
	if _, err := osn.RevokeMembership(ctxRub, "laptop-prim"); err != nil || pusta(t, osn, prim) {
		t.Errorf("opoziv primatelja: %v", err)
	}
}

// Verzija s vremenom nastanka izvan godina od 1. do 9999. ne ulazi ni
// razmjenom ni uvozom arhive, a ona koja je u knjizi od prije ne zaustavi
// razmjenu ni izvoz.
func TestVerzijaIzvanGodinaNeZaustaviRazmjenu(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b", "laptop-c")
	b, c := cl[0], cl[1]
	daleko := time.Date(10000, 1, 1, 0, 30, 0, 0, time.UTC)
	losa := potpisanaProbe(t, osn.node.key, "ured-a", entitetProbe, "losa", `{"a":1}`)
	losa.CreatedAt = daleko.In(time.FixedZone("", -5*3600))
	if n, err := osn.rec.Apply(ctxRub, []ledger.Version{losa}); n != 0 || err != nil {
		t.Errorf("upis: %d, %v", n, err)
	}
	losa.CreatedAt = time.Now().UTC()
	dobra := potpisanaProbe(t, osn.node.key, "ured-a", entitetProbe, "dobra", `{"a":1}`)
	if n, err := osn.rec.Apply(ctxRub, []ledger.Version{losa, dobra}); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	put := filepath.Join(t.TempDir(), "arhiva.db")
	if _, err := osn.ExportFile(ctxRub, put, []string{""}); err != nil {
		t.Fatal(err)
	}
	arhiva, err := sql.Open(upravljacArhive, put)
	if err != nil {
		t.Fatal(err)
	}
	defer arhiva.Close()
	for _, db := range []*sql.DB{osn.db, arhiva} {
		if _, err := db.Exec(`UPDATE record_versions SET created_at = ? WHERE entity_id = 'losa'`, daleko); err != nil {
			t.Fatal(err)
		}
	}
	razgovaraj(t, b, osn)
	if _, err := c.ImportFile(ctxRub, put); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Service{b, c} {
		if v := verzijeEntiteta(t, s, entitetProbe); len(v) != 1 || v[0].EntityID != "dobra" {
			t.Errorf("%s: %d zapisa", s.node.ID, len(v))
		}
	}
	if _, err := osn.ExportFile(ctxRub, filepath.Join(t.TempDir(), "druga.db"), []string{""}); err != nil {
		t.Errorf("izvoz: %v", err)
	}
	if _, err := arhiva.Exec(`UPDATE record_versions SET created_at = 'nije vrijeme' WHERE entity_id = 'losa'`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ImportFile(ctxRub, put); err == nil {
		t.Error("pokvarena arhiva uvezena je bez greške")
	}
}

// Vrijeme čvora koje se ne da pročitati uzima se kao da ga nema, a stupac u
// kojem uopće nije vrijeme je greška
func TestVrijemeCvora(t *testing.T) {
	kad := time.Date(2026, 3, 10, 7, 0, 0, 0, time.UTC)
	for _, x := range []struct {
		ime     string
		stupac  any
		ima, ok bool
	}{
		{"prazno", nil, false, true},
		{"vrijeme", kad, true, true},
		{"izvan godina", "10000-01-01 00:30:00 +0000 UTC", false, true},
		{"nije vrijeme", "jučer", false, false},
		{"broj", int64(7), false, false},
	} {
		v := vrijemeCvora{kad: &kad}
		if err := v.Scan(x.stupac); (err == nil) != x.ok || (v.kad != nil) != x.ima {
			t.Errorf("%s: %v, %v", x.ime, v.kad, err)
		}
	}
}

// Redak opoziva kojem u stupcu vremena stoji nešto drugo je pokvarena baza:
// popis opoziva javi grešku i kad je isti opoziv u knjizi
func TestPokvarenRedakOpoziva(t *testing.T) {
	osn, cl := mrezaPotvrda(t, "laptop-b")
	if _, err := osn.RevokeMembership(ctxRub, "laptop-b"); err != nil {
		t.Fatal(err)
	}
	for _, vrijednost := range []any{"jučer", 7} {
		if _, err := osn.db.Exec(`UPDATE opozivi SET opozvano_at = ?`, vrijednost); err != nil {
			t.Fatal(err)
		}
		if popis, err := osn.ListOpozivi(ctxRub); err == nil || popis != nil {
			t.Errorf("%v: %v, %v", vrijednost, popis, err)
		}
		if pusta(t, osn, cl[0]) {
			t.Errorf("%v: opozvano računalo ulazi", vrijednost)
		}
	}
}

// Članstvo s vremenom koje se ne da pročitati i dalje se da maknuti, i
// brisanje ostavi trag u knjizi
func TestBrisanjeClanstvaSNecitljivimVremenom(t *testing.T) {
	osn, _ := mrezaPotvrda(t, "laptop-x")
	if _, err := osn.db.Exec(`UPDATE memberships SET expires_at = ? WHERE node_id = 'laptop-x'`, time.Date(10000, 1, 1, 0, 30, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if err := osn.uTransakciji(ctxRub, func(tx *sql.Tx) error { return osn.makniClanstva(ctxRub, tx, "laptop-x", nil) }); err != nil {
		t.Fatal(err)
	}
	if n := broj(t, osn.db, `SELECT COUNT(*) FROM memberships WHERE node_id = 'laptop-x'`); n != 0 {
		t.Errorf("članstvo je ostalo u tablici: %d", n)
	}
	if v, err := osn.rec.Latest(ctxRub, EntityMemberships, "laptop-x"); err != nil || !v.Archived {
		t.Errorf("zadnja verzija: %+v, %v", v, err)
	}
}
