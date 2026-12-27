package arhiva

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	gocopdb "gocop/internal/db"
)

// Pregled nizova bez datoteke (Sirotani) smije samo čitati: ispravljene
// nizove bez datoteke preskače i na arhivi otvorenoj samo za čitanje, a
// brisanje i ponovno spajanje ostaje slaganju arhive (Izgradi).
func TestSirotaniPreskaceIspravljeneBezPisanja(t *testing.T) {
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	izvor := "hv-uzivo"
	ispr := Ispravljeni(izvor)
	drugi := "drugi-proba"
	t1 := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 2, 8, 0, 0, 0, time.UTC)

	if _, err := Upisi(koren, "sliv", "proba", izvor, "vodostaj", "satni",
		[]Redak{{Vrijeme: t1, Vrijednost: 150}, {Vrijeme: t2, Vrijednost: 160}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Upisi(koren, "sliv", "proba", ispr, "vodostaj", "satni",
		[]Redak{{Vrijeme: t2, Vrijednost: 175}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Upisi(koren, "sliv", "proba", drugi, "vodostaj", "satni",
		[]Redak{{Vrijeme: t1, Vrijednost: 155}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	dbRW, err := sql.Open("sqlite", AdresaZaPisanje(baza))
	if err != nil {
		t.Fatal(err)
	}
	defer dbRW.Close()

	// Makni iz stabla i ispravljeni niz i običan drugi niz
	mapa := filepath.Join(koren, "sliv", "proba")
	for _, f := range []string{
		"proba_" + ispr + "_vodostaj_satni_2026.csv",
		"proba_" + drugi + "_vodostaj_satni_2026.csv",
	} {
		if err := os.Remove(filepath.Join(mapa, f)); err != nil {
			t.Fatal(err)
		}
	}

	// Pregled na arhivi otvorenoj samo za čitanje mora uspjeti i vratiti samo običnog sirotana
	dbRO, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(baza))
	if err != nil {
		t.Fatal(err)
	}
	defer dbRO.Close()
	sirotani, err := Sirotani(dbRO, koren)
	if err != nil {
		t.Fatalf("Sirotani samo za čitanje: %v", err)
	}
	if len(sirotani) != 1 || sirotani[0].Izvor != drugi {
		t.Fatalf("očekivan samo %q, dobiveno: %+v", drugi, sirotani)
	}
	// Pregled nije smio dirnuti arhivu: ispravljeni niz i njegov spoj još su tu
	if n := broj(t, dbRW, `SELECT count(*) FROM nizovi WHERE izvor = ?`, ispr); n != 1 {
		t.Errorf("pregled je obrisao ispravljeni niz: %d", n)
	}
	spojPrije := satniSpojen(t, dbRW, "proba", "vodostaj")
	if !slices.Equal(spojPrije, []string{"08:00=150 hv-uzivo", "08:00=175 hv-uzivo-ispravljeno"}) {
		t.Errorf("spoj prije gradnje: %v", spojPrije)
	}

	// Gradnja i dalje briše ispravljeni niz bez datoteke, vraća spoj i javlja samo običnog sirotana
	iz, err := Izgradi(koren, baza, "proba", io.Discard)
	if err != nil {
		t.Fatalf("Izgradi: %v", err)
	}
	if len(iz.Sirotani) != 1 || iz.Sirotani[0].Izvor != drugi {
		t.Errorf("sirotani nakon gradnje: %+v", iz.Sirotani)
	}
	if n := broj(t, dbRW, `SELECT count(*) FROM nizovi WHERE izvor = ?`, ispr); n != 0 {
		t.Errorf("gradnja nije maknula ispravljeni niz bez datoteke: %d", n)
	}
	spojPoslije := satniSpojen(t, dbRW, "proba", "vodostaj")
	if !slices.Equal(spojPoslije, []string{"08:00=150 hv-uzivo", "08:00=160 hv-uzivo"}) {
		t.Errorf("spoj poslije gradnje: %v", spojPoslije)
	}
}
