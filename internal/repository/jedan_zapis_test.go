package repository

// Upit o jednom zapisu iz knjige ne smije odgovoriti podacima drugog zapisa
// iste vrste, a popis popravljenih zapisa svakom daje njegovo stanje. Imena
// su izmišljena.

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// uKnjiziOd je verzija n zapisa id, nastala n minuta poslije istog trenutka
func uKnjiziOd(t *testing.T, entitet, id string, n int, sadrzaj any) ledger.Version {
	t.Helper()
	v := verzijaZa(t, entitet, id, vid(n), sadrzaj)
	v.CreatedAt = time.Date(2026, 3, 10, 8, n, 0, 0, time.UTC)
	return v
}

// Zaporka računa vrijedi od verzije tog računa, i kad je drugi račun isti
// sažetak imao prije
func TestZaporkaVrijediOdSvogRacuna(t *testing.T) {
	c := noviCvor(t, "ured")
	izravnoUKnjigu(t, c.db,
		uKnjiziOd(t, EntityUsers, "drugi", 1, map[string]string{"password_hash": "h"}),
		uKnjiziOd(t, EntityUsers, "ana", 2, map[string]string{"password_hash": "ranija"}),
		uKnjiziOd(t, EntityUsers, "ana", 3, map[string]string{"password_hash": "h"}),
		uKnjiziOd(t, EntityUsers, "ana", 4, map[string]string{"password_hash": "h"}))
	od, ima, err := NewAktiRepository(c.db, c.rec).sazetakVrijediOd(ctxRaz, "ana", "h")
	if err != nil || !ima || od.Minute() != 3 {
		t.Errorf("vrijedi od %v (%v, %v)", od, ima, err)
	}
	if _, ima, err := NewAktiRepository(c.db, c.rec).sazetakVrijediOd(ctxRaz, "drugi", "ranija"); err != nil || ima {
		t.Errorf("sažetak drugog računa: %v (%v)", ima, err)
	}
}

func TestUpitiOJednomZapisu(t *testing.T) {
	c := noviCvor(t, "ured")
	izravnoUKnjigu(t, c.db,
		uKnjiziOd(t, EntityCounties, "77", 1, models.County{ID: 77}),
		spomenikOd(uKnjiziOd(t, EntityCounties, "78", 2, models.County{ID: 78})),
		uKnjiziOd(t, EntitySections, "P.1.1", 3, models.Section{Code: "P.1.1"}),
		spomenikOd(uKnjiziOd(t, EntitySections, "P.1.2", 4, models.Section{Code: "P.1.2"})),
		uKnjiziOd(t, EntityVodocuvarski, "l1", 5, models.VodocuvarskiList{ID: "l1"}),
		uKnjiziOd(t, EntityVodocuvarski, "l2", 6, models.VodocuvarskiList{ID: "l2"}))
	nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
		for id, treba := range map[string]bool{"77": false, "78": true} {
			if ima, err := imaSpomenik(ctxRaz, tx, EntityCounties, id); err != nil || ima != treba {
				t.Errorf("spomenik županije %s: %v (%v)", id, ima, err)
			}
		}
		for code, treba := range map[string]bool{"P.1.1": false, "P.1.2": true} {
			if ima, err := dionicaObrisana(ctxRaz, tx, code, vid(9)); err != nil || ima != treba {
				t.Errorf("dionica %s obrisana: %v (%v)", code, ima, err)
			}
		}
		if p, err := povijestTx(ctxRaz, tx, EntityCounties, "77"); err != nil || len(p) != 1 || p[0].VersionID != vid(1) {
			t.Errorf("povijest županije: %+v (%v)", p, err)
		}
		if l, err := verzijeListaTx(ctxRaz, tx, "l1"); err != nil || len(l) != 1 || l[0].list.ID != "l1" {
			t.Errorf("verzije lista: %+v (%v)", l, err)
		}
		return nil
	}))
}

// Izdavatelj obrisan pa ponovno objavljen je na popisu, a onaj čiji je
// zapis poslije obrisan nije
func TestIzdavateljPonovnoObjavljen(t *testing.T) {
	c := noviCvor(t, "ured")
	iz := models.IzdavateljPotpisa{Cvor: "ured", Cert: []byte("prvi")}
	novi := iz
	novi.Cert = []byte("drugi")
	izravnoUKnjigu(t, c.db, uKnjiziOd(t, EntityPotpisniIzdavatelji, "ured", 1, iz),
		spomenikOd(uKnjiziOd(t, EntityPotpisniIzdavatelji, "ured", 2, iz)),
		uKnjiziOd(t, EntityPotpisniIzdavatelji, "ured", 3, novi))
	ima, err := NewPotpisRepository(c.db, c.rec).IzdavateljiIzKnjige(ctxRaz)
	if err != nil || len(ima) != 1 || string(ima[0].Cert) != "drugi" {
		t.Errorf("izdavatelji: %+v (%v)", ima, err)
	}
}

// Ista odluka upisana dvaput računa se od ranije oznake, bez obzira na
// redoslijed upisa u knjigu
func TestOdlukaUpisanaDvaput(t *testing.T) {
	m := novaMreza(t)
	p, ok := m.potpis.PotpisiPotvrdu(razmjena.PotvrdaPrava{Odluka: razmjena.OdlukaPotvrdeno, VersionID: vid(1),
		Entitet: EntityUsers, Zapis: "ana", Nacin: razmjena.NacinOdluka})
	if !ok {
		t.Fatal("odluka nije potpisana")
	}
	kasnija, ranija := uKnjiziOd(t, EntityPotvrdePrava, p.ID, 5, p), uKnjiziOd(t, EntityPotvrdePrava, p.ID, 4, p)
	izravnoUKnjigu(t, m.kljucem.db, kasnija, ranija, uKnjiziOd(t, EntityPotvrdePrava, p.ID, 6, p))
	nuzno(t, uTransakciji(t, m.kljucem, func(tx *sql.Tx) error {
		kljuc, err := kljucMreze(ctxRaz, tx)
		nuzno(t, err)
		o, err := valjaneOdluke(ctxRaz, tx, kljuc, EntityUsers, "ana")
		if err != nil || len(o.potvrde) != 1 || !maps.Equal(o.upisane, map[string]string{p.Potpis: vid(4)}) {
			t.Errorf("odluka: %+v (%v)", o, err)
		}
		return nil
	}))
}

// Vlastite verzije i oznaka da ih je potpisao ključ mreže vode se po zapisu
func TestVlastiteVerzijePoZapisu(t *testing.T) {
	c := noviCvor(t, "ured")
	izravnoUKnjigu(t, c.db, uKnjiziOd(t, EntityUsers, "ana", 1, 0), uKnjiziOd(t, EntityUsers, "ana", 2, 0), uKnjiziOd(t, EntityUsers, "iva", 3, 0))
	nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
		nuzno(t, zapamtiVlastitu(ctxRaz, tx, vid(1), true))
		nuzno(t, zapamtiVlastitu(ctxRaz, tx, vid(2), false))
		nuzno(t, zapamtiVlastitu(ctxRaz, tx, vid(3), false))
		provjeri := func(kada, id string, citaj func(context.Context, *sql.Tx, string, string) (map[string]bool, error), treba ...string) {
			t.Helper()
			ima, err := citaj(ctxRaz, tx, EntityUsers, id)
			if err != nil || !slices.Equal(slices.Sorted(maps.Keys(ima)), treba) {
				t.Errorf("%s, %s: %v (%v), a treba %v", kada, id, ima, err, treba)
			}
		}
		provjeri("vlastite", "ana", vlastiteVerzije, vid(1), vid(2))
		provjeri("bez ključa", "ana", vlastiteBezKljuca, vid(2))
		for _, treba := range []bool{true, false} {
			if ima, err := odluceneKljucem(ctxRaz, tx, EntityUsers, "ana"); err != nil || ima != treba {
				t.Errorf("potpisano ključem: %v (%v), a treba %v", ima, err, treba)
			}
		}
		provjeri("poslije potpisa", "ana", vlastiteBezKljuca)
		provjeri("poslije potpisa", "iva", vlastiteBezKljuca, vid(3))
		return nil
	}))
}

// naPopis upisuje promjenu prava verzije id u stanju stanje
func naPopis(t *testing.T, tx *sql.Tx, id, entitet, zapis, stanje string) {
	t.Helper()
	_, err := tx.Exec(`INSERT INTO prava_na_potvrdi (version_id, entity, entity_id, node_id, promjene, otisak, stanje, stiglo) VALUES (?, ?, ?, 'laptop', '', '', ?, ?)`,
		id, entitet, zapis, stanje, time.Now().UTC())
	nuzno(t, err)
}

// S popisa promjena uz obrisanu verziju odlazi samo ona koja čeka, a uz onu
// koja sad odlučuje samo zamijenjena; već donesene odluke ostaju
func TestPopisPromjenaUzObrisanuVerziju(t *testing.T) {
	c := noviCvor(t, "ured")
	u := noviRacun("ana")
	id := u.ID.String()
	izravnoUKnjigu(t, c.db, uKnjiziOd(t, EntityUsers, id, 1, versionOfUser(u)))
	for _, x := range []struct {
		vazece, obrisane string
		ostaje           int
	}{
		{PravaZamijenjeno, PravaCeka, 0}, {PravaOdbijeno, PravaCeka, 1},
		{PravaZamijenjeno, PravaOdbijeno, 1}, {PravaPotvrdeno, PravaPotvrdeno, 2},
	} {
		nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
			naPopis(t, tx, vid(1), EntityUsers, id, x.vazece)
			naPopis(t, tx, vid(2), EntityUsers, id, x.obrisane)
			nuzno(t, makniPotvrduObrisane(ctxRaz, tx, uKnjiziOd(t, EntityUsers, id, 2, versionOfUser(u))))
			var n int
			nuzno(t, tx.QueryRow(`SELECT COUNT(*) FROM prava_na_potvrdi`).Scan(&n))
			if n != x.ostaje {
				t.Errorf("važeća %s, obrisana %s: na popisu ostaje %d, a treba %d", x.vazece, x.obrisane, n, x.ostaje)
			}
			return nil
		}))
	}
}

// Obnova javlja samo zapise čija promjena još čeka potvrdu
func TestNaPotvrdiSamoStoCeka(t *testing.T) {
	c := noviCvor(t, "ured")
	tx, err := c.db.Begin()
	nuzno(t, err)
	naPopis(t, tx, vid(1), EntityUsers, "ceka", PravaCeka)
	naPopis(t, tx, vid(2), EntityUsers, "odbijen", PravaOdbijeno)
	nuzno(t, tx.Commit())
	n, err := naPotvrdi(ctxRaz, c.db, []zapisKnjige{{EntityUsers, "ceka"}, {EntityUsers, "odbijen"}, {EntityCounties, "77"}})
	if err != nil || n != 1 {
		t.Errorf("čeka %d zapisa (%v)", n, err)
	}
}

// Svaki popravljeni zapis na popisu ima svoje stanje, i kad ih je više iste
// vrste
func TestStanjaPopravljenihZapisa(t *testing.T) {
	c := noviCvor(t, "ured")
	r := NewUserRepository(c.db, c.rec)
	ana, iva := noviRacun("ana.anic"), noviRacun("iva.ivic")
	nuzno(t, r.CreateUser(&ana, nil))
	nuzno(t, r.CreateUser(&iva, nil))
	dodaj := func(do *time.Time) string {
		d := upravaZa(ana.ID)
		d.Role, d.ExpiresAt = models.RoleGuest, do
		nuzno(t, r.AddDuty(&d))
		return d.ID.String()
	}
	proslo := time.Now().Add(-time.Hour)
	vrijedi, istekla, opozvana := dodaj(nil), dodaj(&proslo), dodaj(nil)
	_, err := c.db.Exec(`UPDATE duties SET is_active = 0 WHERE id = ?`, opozvana)
	nuzno(t, err)
	for id, do := range map[string]any{"otvoren": nil, "zatvoren": proslo.UTC()} {
		_, err := c.db.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, created_at, updated_at) VALUES (?, 'x', ?, ?, ?, ?)`, id, proslo.UTC(), do, proslo.UTC(), proslo.UTC())
		nuzno(t, err)
	}
	tx, err := c.db.Begin()
	nuzno(t, err)
	naPopis(t, tx, vid(1), EntityUsers, iva.ID.String(), PravaCeka)
	naPopis(t, tx, vid(2), EntityUsers, ana.ID.String(), PravaOdbijeno)
	nuzno(t, tx.Commit())
	treba := map[string]string{ana.ID.String(): PopravljenoVrijedi, iva.ID.String(): PopravljenoCeka, uuid.NewString(): PopravljenoNema,
		vrijedi: PopravljenoVrijedi, istekla: PopravljenoIsteklo, opozvana: PopravljenoNema,
		"otvoren": PopravljenoBezKraja, "zatvoren": PopravljenoVrijedi}
	for id := range treba {
		tablica := EntityUsers
		switch id {
		case vrijedi, istekla, opozvana:
			tablica = EntityDuties
		case "otvoren", "zatvoren":
			tablica = EntityKvaroviUredjaja
		}
		_, err := c.db.Exec(`INSERT INTO popravljena_vremena (tablica, zapis, letva, vrijednost, tko, vrijeme, kad) VALUES (?, ?, '', '', '', '', ?)`, tablica, id, proslo.UTC())
		nuzno(t, err)
	}
	popis, err := PopravljenaVremena(ctxRaz, c.db)
	nuzno(t, err)
	ima := map[string]string{}
	for _, p := range popis {
		ima[p.Zapis] = p.Stanje
		if p.PravaIsta != (p.Zapis == ana.ID.String()) || p.Drugdje {
			t.Errorf("%s: prava ista %v, vrijedi drugdje %v", p.Zapis, p.PravaIsta, p.Drugdje)
		}
	}
	if len(popis) != len(treba) || !maps.Equal(ima, treba) {
		t.Errorf("stanja: %v\na treba %v", ima, treba)
	}
}

// Usporedba dviju verzija zapisa: prazno je isto što i nema, a isto vrijeme
// smije biti u drugoj zoni
func TestIstaVrijednostZapisa(t *testing.T) {
	for _, x := range []struct {
		a, b  any
		treba bool
	}{
		{nil, "", true}, {nil, []any{}, true}, {nil, map[string]any{}, true}, {"", 0.0, true},
		{nil, "x", false}, {"x", nil, false}, {nil, []any{1.0}, false}, {nil, map[string]any{"a": 1.0}, false},
		{"2026-03-10T08:00:00Z", "2026-03-10T09:00:00+01:00", true},
		{"2026-03-10T08:00:00Z", "2026-03-10T09:00:00Z", false},
		{"2026-03-10T08:00:00Z", 5.0, false}, {"x", "y", false},
	} {
		if ima := istaVrijednost(x.a, x.b); ima != x.treba {
			t.Errorf("%v i %v: %v", x.a, x.b, ima)
		}
	}
	ziva := ledger.Version{Payload: json.RawMessage(`{"a":1}`)}
	if istiZapis(ziva, spomenikOd(ziva)) || istiZapis(spomenikOd(ziva), ziva) || !istiZapis(spomenikOd(ziva), spomenikOd(ledger.Version{})) {
		t.Error("brisanje je isti zapis samo kao drugo brisanje")
	}
}

// Izvornik lista ide na površinu samo pod oznakom svog lista i s vremenima
// koja se daju zapisati
func TestIzvornikZaPovrsinu(t *testing.T) {
	iz := models.IzvornikLista{ListID: "l1", UpdatedAt: time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)}
	if !ispravnaZaPovrsinu(verzijaZa(t, EntityVodocuvarskiIzvornici, "l1", vid(1), iz)) {
		t.Error("ispravan izvornik")
	}
	if ispravnaZaPovrsinu(verzijaZa(t, EntityVodocuvarskiIzvornici, "l2", vid(1), iz)) {
		t.Error("izvornik drugog lista")
	}
	losa := verzijaZa(t, EntityVodocuvarskiIzvornici, "l1", vid(1), iz)
	losa.Payload = json.RawMessage(`{"list_id":"l1","updated_at":5}`)
	if ispravnaZaPovrsinu(losa) {
		t.Error("izvornik koji se ne da pročitati")
	}
	losa.Payload = json.RawMessage(`{"list_id":"l1","updated_at":"2026-03-10T08:00:00Z","predano_at":"0000-01-01T00:00:00Z"}`)
	if ispravnaZaPovrsinu(losa) {
		t.Error("izvornik s nemogućim vremenom")
	}
}
