package models

import (
	"testing"

	"github.com/google/uuid"
)

// Isti obrazac iste osobe uvijek daje istu oznaku zapisa, na svakom računalu i
// poslije svake nadogradnje. Drugi obrazac, druga osoba i druga vrsta zapisa
// daju drugu.
func TestZapisIzObrasca(t *testing.T) {
	const osoba, oznaka = "7d444840-9dc0-11d1-b245-5ffdce74fad2", "0f7afb8e-8df1-4d92-9d15-6d9db5a50e4b"
	prvi := ZapisIzObrasca("ocitanje", osoba, oznaka)
	if zeli := uuid.MustParse("1fa3a1aa-1e8e-5be3-a680-9ce280fca62e"); prvi != zeli {
		t.Errorf("oznaka zapisa: %s, želim %s", prvi, zeli)
	}
	vidjeno := map[uuid.UUID]string{prvi: "prvi"}
	for ime, id := range map[string]uuid.UUID{
		"drugi obrazac": ZapisIzObrasca("ocitanje", osoba, "1f7afb8e-8df1-4d92-9d15-6d9db5a50e4b"),
		"druga osoba":   ZapisIzObrasca("ocitanje", "8d444840-9dc0-11d1-b245-5ffdce74fad2", oznaka),
		"druga vrsta":   ZapisIzObrasca("prijava", osoba, oznaka),
	} {
		if isti := vidjeno[id]; isti != "" {
			t.Errorf("%s ima istu oznaku kao %s: %s", ime, isti, id)
		}
		vidjeno[id] = ime
	}
}
