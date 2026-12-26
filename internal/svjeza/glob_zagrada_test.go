package svjeza

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/arhiva"
)

// Traženje datoteka niza u stablu mora raditi i kad staza do stabla ima
// uglate zagrade (filepath.Glob bi ih čitao kao znakovni razred).
func TestSvjezaUMapiSUglatomZagradom(t *testing.T) {
	koren := filepath.Join(t.TempDir(), "stablo [2026]")
	t1 := time.Date(2026, 3, 10, 10, 0, 0, 0, time.UTC)
	if _, err := arhiva.Upisi(koren, "drava", "bistrica", "hv-uzivo", "vodostaj", "satni", []arhiva.Redak{
		{Vrijeme: t1, Vrijednost: 150},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Upisi(koren, "drava", "bistrica", IzvorRucnog, "vodostaj", "jutarnji", []arhiva.Redak{
		{Vrijeme: t1, Vrijednost: 151},
	}); err != nil {
		t.Fatal(err)
	}

	ima, err := imaDatoteku(koren, "drava", niz{letva: "bistrica", izvor: "hv-uzivo", velicina: "vodostaj"})
	if err != nil || !ima {
		t.Errorf("imaDatoteku u mapi s [: %v, %v", ima, err)
	}

	vrste, err := vrsteUStablu(koren, "drava", "bistrica", IzvorRucnog)
	if err != nil || !slices.Equal(vrste, []string{"jutarnji"}) {
		t.Errorf("vrsteUStablu u mapi s [: %v, %v", vrste, err)
	}

	krajevi, err := krajeviPrije(koren, "drava", "bistrica", t1.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("krajeviPrije: %v", err)
	}
	kljuc := niz{letva: "bistrica", izvor: "hv-uzivo", velicina: "vodostaj"}
	if got, ok := krajevi[kljuc]; !ok || !got.Equal(t1) {
		t.Errorf("krajeviPrije u mapi s [: %v, želim %v", krajevi, t1)
	}

	// Nečitljiva mapa letve je greška, ne „nema datoteka”
	mapa := filepath.Join(koren, "drava", "bistrica")
	if err := os.Chmod(mapa, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(mapa, 0o755); err != nil {
			t.Logf("chmod: %v", err)
		}
	})
	if _, err := imaDatoteku(koren, "drava", kljuc); err == nil {
		t.Error("imaDatoteku na nečitljivoj mapi nije vratio grešku")
	}
	if _, err := vrsteUStablu(koren, "drava", "bistrica", IzvorRucnog); err == nil {
		t.Error("vrsteUStablu na nečitljivoj mapi nije vratio grešku")
	}
	if _, err := krajeviPrije(koren, "drava", "bistrica", t1.Add(24*time.Hour)); err == nil {
		t.Error("krajeviPrije na nečitljivoj mapi nije vratio grešku")
	}
}
