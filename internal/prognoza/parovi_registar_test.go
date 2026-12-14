package prognoza

import (
	"database/sql"
	"os"
	"slices"
	"testing"
)

// Svaka letva iz parova obala i iz rekonstrukcije rupe mora biti u registru
// čvora. Par se drži šifre letve, a šifra se u registru zna promijeniti
// (slovačke šifre su 9. 12. 2026. ispravljene, pa „st-rovo-slovacka” može
// postati „sturovo-slovacka”). Tada popuna s druge obale i provjera kvara
// tiho ostanu bez susjeda. Baza čvora je stvarna i ne čita se sama od sebe:
// test se pokreće uz GOCOP_STVARNA_BAZA, koju postavlja make
// provjera-registara, i otvara je samo za čitanje.
func TestParoviObalaURegistru(t *testing.T) {
	put := os.Getenv("GOCOP_STVARNA_BAZA")
	if put == "" {
		t.Skip("parovi obala prema registru trebaju bazu čvora: GOCOP_STVARNA_BAZA=<apsolutna putanja do gocop.db>; " +
			"make provjera-registara ga postavlja kad je baza čvora u data/")
	}
	if _, err := os.Stat(put); err != nil {
		t.Fatal(err)
	}
	baza, err := sql.Open("sqlite", "file:"+put+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, letva := range sifreSusjeda() {
		var n int
		if err := baza.QueryRow(`SELECT COUNT(*) FROM stations WHERE code = ?`, letva).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			t.Errorf("letve %q nema u registru čvora: ako je preimenovana, ispravi šifru u ParoviObala ili Rekonstrukcije", letva)
		}
	}
}

// sifreSusjeda su sve šifre iz parova obala i rekonstrukcije, poredane
func sifreSusjeda() []string {
	var out []string
	for letva, susjedi := range SusjediKvara() {
		out = append(out, letva)
		out = append(out, susjedi...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}
