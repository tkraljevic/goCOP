package ulaganje

import (
	"slices"
	"strings"
	"testing"

	"gocop/internal/repository"
)

// Izmjena očitanja briše oznaku izdanja samo kad promijeni stupac s popisa
// repository.StupciArhive. Stupac koji ulaganje čita, a nije na tom popisu,
// mogao bi se promijeniti bez novog ulaganja, pa bi pospremanje obrisalo
// očitanje kojeg nova vrijednost nije u arhivi. Letva se čita uvjetom
// upita, pa je na popisu i ona.
func TestUlaganjeCitaSamoStupceArhive(t *testing.T) {
	arhiva := repository.StupciArhive()
	if !slices.Contains(arhiva, "station_id") {
		t.Error("popis stupaca arhive nema letvu (station_id)")
	}
	for _, s := range strings.Split(stupciUlaganja, ",") {
		s = strings.TrimSpace(s)
		if s == "id" || s == "izdanje" {
			continue
		}
		if !slices.Contains(arhiva, s) {
			t.Errorf("ulaganje čita stupac %s kojeg nema na popisu stupaca arhive", s)
		}
	}
}
