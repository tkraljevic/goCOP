package peers

// Pitanja o jednom zapisu iz knjige ne smije odlučiti drugi zapis iste
// vrste, a zapisi se spajaju samo kad su im isti svi podaci. Imena su
// izmišljena.

import (
	"errors"
	"slices"
	"testing"
	"time"

	"gocop/internal/ledger"
)

// Novije dodano računalo ne vraća na popis ono koje je maknuto, a novije
// maknuto ne miče ono koje je na popisu
func TestMaknutoSPopisaPoRacunalu(t *testing.T) {
	a := rubnaMreza(t, "ured-a")
	k := rubniCvor(t, "ured-k").node.PublicKey()
	spremi := func(id string) {
		t.Helper()
		if err := a.SavePeer(ctxRub, Peer{NodeID: id, PublicKey: k}); err != nil {
			t.Fatal(err)
		}
	}
	provjeri := func(id string, ziv bool) {
		t.Helper()
		if maknuto := a.maknutoSPopisa(ctxRub, id, time.Now().Add(-time.Hour)); maknuto == ziv {
			t.Errorf("%s: maknuto %v", id, maknuto)
		}
		tx, err := a.db.BeginTx(ctxRub, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if ima, err := zivUKnjizi(ctxRub, tx, id); err != nil || ima != ziv {
			t.Errorf("%s: živ u knjizi %v (%v)", id, ima, err)
		}
	}
	spremi("ured-b")
	if err := a.ForgetPeer(ctxRub, "ured-b"); err != nil {
		t.Fatal(err)
	}
	spremi("ured-c")
	provjeri("ured-b", false)
	provjeri("ured-c", true)
	spremi("ured-d")
	if err := a.ForgetPeer(ctxRub, "ured-d"); err != nil {
		t.Fatal(err)
	}
	provjeri("ured-c", true)
}

// potpisanOpoziv je opoziv članstva potpisan ključem mreže čvora s
func potpisanOpoziv(s *Service, izdano time.Time) Opoziv {
	return Opoziv{Vrsta: OpozivClanstva, NodeID: "ured-b", PublicKey: "a2xqdWM=", IssuedAt: izdano, OpozvanoAt: izdano, Opozvao: s.node.ID}.Potpisi(s.network.Private())
}

// Opoziv je u knjizi samo pod svojom oznakom
func TestOpozivUKnjiziPodSvojomOznakom(t *testing.T) {
	a := rubnaMreza(t, "ured-a")
	op := potpisanOpoziv(a, time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC))
	ima := func(id string) bool {
		t.Helper()
		da, err := a.opozivUKnjizi(ctxRub, id, "1")
		if err != nil {
			t.Fatal(err)
		}
		return da
	}
	if _, err := a.rec.Record(ctxRub, a.db, EntityOpozivi, "druga", op); err != nil {
		t.Fatal(err)
	}
	if ima("druga") || ima(op.ID) {
		t.Error("opoziv pod tuđom oznakom broji se")
	}
	if _, err := a.rec.Record(ctxRub, a.db, EntityOpozivi, op.ID, op); err != nil {
		t.Fatal(err)
	}
	if !ima(op.ID) || ima("druga") {
		t.Error("opoziv pod svojom oznakom ne vidi se")
	}
}

// Opoziv s vremenom koje se ne da zapisati ne vrijedi ni s dobrim potpisom
func TestOpozivSNemogucimVremenom(t *testing.T) {
	a := rubnaMreza(t, "ured-a")
	mreza := a.network.Public
	for godina, treba := range map[int]bool{2026: true, 10000: false} {
		op := potpisanOpoziv(a, time.Date(godina, 3, 10, 8, 0, 0, 0, time.UTC))
		if ima := opozivVrijedi(op, mreza, nil); ima != treba {
			t.Errorf("opoziv iz godine %d vrijedi: %v", godina, ima)
		}
	}
}

// Odbijeno se pribraja samo retku istog dana, vrste, puta, razloga i računala
func TestOdbijenoSamoUzIstiRedak(t *testing.T) {
	kad := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	z := ZapisOdbijenog{"2026-03-10", VrstaVerzija, "lan", RazlogVrijemeIzvan, "ured-b", 2, kad}
	for ime, f := range map[string]func(*ZapisOdbijenog){
		"dan":      func(x *ZapisOdbijenog) { x.Dan = "2026-03-11" },
		"vrsta":    func(x *ZapisOdbijenog) { x.Vrsta = VrstaVrata },
		"put":      func(x *ZapisOdbijenog) { x.Put = "tunel" },
		"razlog":   func(x *ZapisOdbijenog) { x.Razlog = RazlogKrivPotpis },
		"računalo": func(x *ZapisOdbijenog) { x.Racunalo = "ured-c" },
	} {
		drugi := z
		f(&drugi)
		if ima := uzZapis([]ZapisOdbijenog{drugi}, z, "2026-03-01"); !slices.Equal(ima, []ZapisOdbijenog{drugi, z}) {
			t.Errorf("drugi %s: %+v", ime, ima)
		}
	}
}

// Dvije verzije nose isti zapis samo kad im je isto sve što zapis čini
func TestIstiZapisUVerzijama(t *testing.T) {
	a := ledger.Version{VersionID: "1", Entity: "stanice", EntityID: "x", Payload: []byte(`{"n":1}`)}
	b := a
	b.VersionID = "2"
	if !istiZapis(a, b) {
		t.Error("isti zapis u drugoj verziji")
	}
	for ime, f := range map[string]func(*ledger.Version){
		"vrsta":    func(v *ledger.Version) { v.Entity = "dionice" },
		"oznaka":   func(v *ledger.Version) { v.EntityID = "y" },
		"brisanje": func(v *ledger.Version) { v.Archived = true },
		"sadržaj":  func(v *ledger.Version) { v.Payload = []byte(`{"n":2}`) },
	} {
		drugi := a
		f(&drugi)
		if istiZapis(a, drugi) {
			t.Errorf("drugi %s, a zapis je isti", ime)
		}
	}
}

// Nečitljivo vrijeme počinje godinom od barem četiri znamenke i crticom;
// drugi tekst znači da je baza pokvarena
func TestNecitljivoVrijemeIliDrugiTekst(t *testing.T) {
	for tekst, vrijeme := range map[string]bool{
		"10000-01-01 00:00:00+00:00": true, "-0001-01-01 00:00:00+00:00": true,
		"999-01-01": false, "20260310": false, "jučer-01": false, "-": false,
	} {
		err := citljivo("peers", "x", ledger.VrijemeIzBaze{Necitljivo: tekst})
		if err == nil || errors.As(err, new(*necitljivoVrijeme)) != vrijeme {
			t.Errorf("%q: %v", tekst, err)
		}
	}
	if err := citljivo("peers", "x", ledger.VrijemeIzBaze{}); err != nil {
		t.Errorf("čitljivo vrijeme: %v", err)
	}
}
