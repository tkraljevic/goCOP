package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/ulogecvora"
)

// Letva kojoj se niz u stablu ne da pročitati ne zaustavlja ulaganje:
// dnevnik jednim retkom kaže koja nije uložena i zašto, letva bez mape
// javi se svojim retkom, posebno brojena i sa šifrom, a ostala letva uloži
// se i ide na gradnju. Brojevi su izmišljeni.
func TestSvjezaArhivaJaviPreskoceneLetve(t *testing.T) {
	baza, _, _ := cvorZaTest(t, "kucni-server")
	upisiLetvuIOcitanja(t, baza)
	podaci := upisiDruguLetvu(t, baza)
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES ('st-bez', 'bez-mape', 'Letva bez mape', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
		VALUES ('r-bez', 'st-bez', ?, 80, ?, ?, datetime('now'), datetime('now'))`,
		time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC), models.ReadingSourceImport, javnivodostaji.Podrijetlo); err != nil {
		t.Fatal(err)
	}
	pokvaren := filepath.Join(podaci, "dunav", "proba", "proba_hv-uzivo_vodostaj_satni_2026.csv")
	if err := os.WriteFile(pokvaren, []byte("vrijeme_utc;vodostaj_cm\nnije-datum;1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dnevnik := zapisDnevnika(t)
	s := novaSvjezaArhiva(baza, nil, podaci, nil, nil, nil)
	s.uloge = func() ulogecvora.Uloge { return ulogecvora.Uloge{Preuzima: true} }
	s.arh = &laznaArhiva{}

	ulaze, gotovo, ulozene := s.ulozi(time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb))
	if !ulaze || !gotovo || !slices.Equal(ulozene, []string{"druga"}) {
		t.Errorf("ulaže %v, gotovo %v, uložene %v", ulaze, gotovo, ulozene)
	}
	zapis := dnevnik.String()
	for _, zeli := range []string{"1 letvi i točaka nije uloženo zbog greške, pokušat će se sutra: proba (",
		"1 letvi i 0 točaka sa živim podacima nema mapu u stablu, pa se ne ulažu: bez-mape"} {
		if !strings.Contains(zapis, zeli) {
			t.Errorf("dnevnik nema %q:\n%s", zeli, zapis)
		}
	}
	if strings.Count(zapis, "ne da pročitati") != 1 {
		t.Errorf("razlog nije u jednom retku:\n%s", zapis)
	}
}
