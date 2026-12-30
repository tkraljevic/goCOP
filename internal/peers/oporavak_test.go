package peers

import (
	"path/filepath"
	"slices"
	"testing"

	"gocop/internal/ledger"
)

// Računalu koje je ostalo bez baze, a novu je već počelo pisati, ponovna
// razmjena ne vrati njegove stare račune i dužnosti: ni potpisane, jer im je
// granica već prijeđena, ni one od prije potpisivanja. Datoteka s njima ih
// vrati, ali je izvoz s drugog računala ne može napraviti: zajednički kanal,
// u kojem su, nije ni u jednom odabiru izvoza. Zato se takvo računalo vraća
// iz kopije baze. Očitanja se vrate i razmjenom, dok u isti kanal ništa nije
// upisano, i izvozom.
func TestOporavakBezKopijeNeVracaPrava(t *testing.T) {
	cv := clanoviMreze(t, false, "cop-osijek", "laptop-baranja")
	drugo, izgubilo := cv[0], cv[1]
	const kanal, drugiKanal = "ocitanja/16/2026", "ocitanja/16/2027"
	stara := zapisKorisnika(t, izgubilo, "u-stari") // od prije potpisivanja
	for _, s := range cv {
		s.SetWantsAll(true)
		s.PostaviStrogePotpise("users")
		s.rec.PostaviPotpisnika(s.node.PotpisnikVerzija(Protocol))
	}
	ocitanje := func(kanal, id string) ledger.Version {
		t.Helper()
		if _, err := izgubilo.rec.RecordIn(ctxRub, izgubilo.db, kanal, entitetProbe, id, map[string]int{"cm": 120}); err != nil {
			t.Fatal(err)
		}
		v, err := izgubilo.rec.Latest(ctxRub, entitetProbe, id)
		if err != nil {
			t.Fatal(err)
		}
		return *v
	}
	potpisana := zapisKorisnika(t, izgubilo, "u-potpisan")
	netaknut, pisan := ocitanje(kanal, "o-1"), ocitanje(drugiKanal, "o-2")
	razgovaraj(t, izgubilo, drugo)

	if _, err := izgubilo.db.Exec(`DELETE FROM record_versions WHERE node_id = ?`, izgubilo.node.ID); err != nil {
		t.Fatal(err)
	}
	zapisKorisnika(t, izgubilo, "u-prvi-u-novoj-bazi")
	ocitanje(drugiKanal, "o-3")
	for range 2 {
		razgovaraj(t, izgubilo, drugo)
	}
	ima := func(kad string, v ledger.Version, treba bool) {
		t.Helper()
		if got := redakKnjige(t, izgubilo, v.VersionID) != nil; got != treba {
			t.Errorf("%s: zapis %s je u knjizi: %v, očekivano %v", kad, v.EntityID, got, treba)
		}
	}
	ima("razmjena", stara, false)
	ima("razmjena", potpisana, false)
	ima("razmjena", netaknut, true)
	ima("razmjena", pisan, false)

	odabir, err := drugo.ChannelsFor(ctxRub, "", 0, 0) // najširi odabir izvoza
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(odabir, "") || !slices.Contains(odabir, kanal) || !slices.Contains(odabir, drugiKanal) {
		t.Errorf("kanali izvoza: %q", odabir)
	}
	_, paket := izvezi(t, drugo, CopObuhvat{}, odabir, false)
	if _, err := izgubilo.UveziCop(ctxRub, paket); err != nil {
		t.Fatal(err)
	}
	ima("izvoz", pisan, true)
	ima("izvoz", stara, false)
	ima("izvoz", potpisana, false)
	arhiva := filepath.Join(t.TempDir(), "arhiva.db")
	if _, err := drugo.ExportFile(ctxRub, arhiva, []string{""}); err != nil {
		t.Fatal(err)
	}
	if _, err := izgubilo.ImportFile(ctxRub, arhiva); err != nil {
		t.Fatal(err)
	}
	ima("datoteka sa zajedničkim kanalom", stara, true)
	ima("datoteka sa zajedničkim kanalom", potpisana, true)
}
