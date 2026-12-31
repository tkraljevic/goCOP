package main

import (
	"database/sql"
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
// dnevnik jednim retkom kaže koja nije uložena i zašto. Letva bez mape
// dobije novu i javi se svojim retkom, a letva bez mape čiji niz arhiva
// već drži javi se drugim, posebno brojena i sa šifrom. Novi niz koji
// arhiva već drži, a u stablu nema datoteku, javi se trećim. Ostale letve
// ulože se i idu na gradnju. Brojevi su izmišljeni.
func TestSvjezaArhivaJaviPreskoceneLetve(t *testing.T) {
	baza, _, _ := cvorZaTest(t, "kucni-server")
	upisiLetvuIOcitanja(t, baza)
	podaci := upisiDruguLetvu(t, baza)
	for _, l := range []string{"bez-mape", "nova"} {
		if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
			VALUES (?, ?, 'Letva bez mape', datetime('now'), datetime('now'))`, "st-"+l, l); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
			VALUES (?, ?, ?, 80, ?, ?, datetime('now'), datetime('now'))`, "r-"+l, "st-"+l,
			time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC), models.ReadingSourceImport, javnivodostaji.Podrijetlo); err != nil {
			t.Fatal(err)
		}
	}
	// letvi „bez-mape” niz je stigao s drugog računala, a arhiva drži i niz radara letve
	// „druga”, koji u stablu nema datoteku
	if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
		VALUES ('r-druga-radar', 'st-druga', ?, 91, ?, ?, datetime('now'), datetime('now'))`,
		time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC), models.ReadingSourceImport, javnivodostaji.PodrijetloHidroView); err != nil {
		t.Fatal(err)
	}
	arh, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "vodostaji.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { arh.Close() })
	if _, err := arh.Exec(`CREATE TABLE nizovi (sliv TEXT, letva TEXT, izvor TEXT, velicina TEXT, vrsta TEXT, primljen TEXT NOT NULL DEFAULT '');
		CREATE TABLE primljena_izdanja (letva TEXT PRIMARY KEY);
		INSERT INTO nizovi VALUES ('dunav', 'bez-mape', 'his2000', 'vodostaj', 'satni', '2026-11-20T00:00:00Z');
		INSERT INTO nizovi VALUES ('dunav', 'druga', 'geolux-uzivo', 'vodostaj', 'satni', '')`); err != nil {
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
	s.ulagac.Arhiva = arh

	ulaze, gotovo, ulozene := s.ulozi(time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb))
	if !ulaze || !gotovo || !slices.Equal(ulozene, []string{"druga", "nova"}) {
		t.Errorf("ulaže %v, gotovo %v, uložene %v", ulaze, gotovo, ulozene)
	}
	zapis := dnevnik.String()
	for _, zeli := range []string{"1 letvi i točaka nije uloženo zbog greške, pokušat će se sutra: proba (",
		"napravljena je mapa u stablu za 1 letvi i 0 točaka: nova",
		"1 letvi i 0 točaka nema mapu u stablu, a nova se ne pravi jer su im podaci stigli s drugog računala, pa se ne ulažu: bez-mape",
		"1 nizova nije uloženo, jer u stablu nemaju datoteku, a arhiva ih već drži, pa bi ih gradnja svela na nove dane: druga geolux-uzivo/vodostaj"} {
		if !strings.Contains(zapis, zeli) {
			t.Errorf("dnevnik nema %q:\n%s", zeli, zapis)
		}
	}
	if strings.Count(zapis, "ne da pročitati") != 1 {
		t.Errorf("razlog nije u jednom retku:\n%s", zapis)
	}
}
