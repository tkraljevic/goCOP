package svjeza

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
)

// Letve i brojevi u ovim provjerama su izmišljeni.

// upisiNiz zapiše satni niz letve proba u stablo.
func upisiNiz(t *testing.T, koren, izvor, velicina string, redci ...arhiva.Redak) {
	t.Helper()
	if _, err := arhiva.Upisi(koren, "dunav", "proba", izvor, velicina, "satni", redci); err != nil {
		t.Fatal(err)
	}
}

// Niz kojemu datoteka u stablu završava prije onoga što je letva već
// uložila, a baza ima njegova očitanja, dobiva propuštene dane. Tako je kad
// se stablo vrati iz starije kopije ili kad je niz neko vrijeme preskočen.
func TestZaostaliNizDobivaPropusteneDane(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 20, 10), 120, nil, nil, "")
	if _, err := u.Ulozi(zg(2026, 11, 21, 1), true, false); err != nil {
		t.Fatal(err)
	}
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 22, 10), 122, nil, nil, "")
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 25, 10), 125, nil, nil, "")
	if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
		t.Fatal(err)
	}
	// stablo vraćeno iz kopije od 21. 11.: niz ima samo prvi dan
	upisiNiz(t, koren, "hv-uzivo", "vodostaj", arhiva.Redak{Vrijeme: zg(2026, 11, 20, 10).UTC(), Vrijednost: 120})
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 26, 10), 126, nil, nil, "")

	iz, err := u.Ulozi(zg(2026, 11, 27, 1), true, false)
	if err != nil || len(iz.Preskocene) != 0 {
		t.Fatalf("treća noć: %v, preskočene %v", err, iz.Preskocene)
	}
	var v []float64
	for _, r := range redci(t, koren, "dunav", "proba", "hv-uzivo", "vodostaj") {
		v = append(v, r.Vrijednost)
	}
	if !slices.Equal(v, []float64{120, 122, 125, 126}) {
		t.Errorf("niz u stablu %v, želim [120 122 125 126]", v)
	}
}

// Početak ulaganja pomiče samo niz za koji baza ima očitanja poslije kraja
// datoteke. Niz kojemu je izvor prestao javljati, veličina koje izvor više
// nema i izvor koji nije živ ostavljaju početak kakav jest.
func TestZaostaliSamoSOcitanjima(t *testing.T) {
	u, koren := cvor(t)
	stari := arhiva.Redak{Vrijeme: zg(2026, 11, 1, 10).UTC(), Vrijednost: 300}
	upisiNiz(t, koren, "geolux-uzivo", "vodostaj", stari)
	upisiNiz(t, koren, "hv-uzivo", "protok", stari)
	upisiNiz(t, koren, "letva-dhmz", "vodostaj", stari)
	upisiNiz(t, koren, "hv-uzivo", "vodostaj", arhiva.Redak{Vrijeme: zg(2026, 11, 20, 10).UTC(), Vrijednost: 120})
	// ostatak istog niza pod starim razdobljem u imenu
	ostatak := filepath.Join(koren, "dunav", "proba", "proba_geolux-uzivo_vodostaj_satni_2025.csv")
	if err := os.WriteFile(ostatak, []byte("vrijeme_utc;vodostaj_cm\n2025-11-01 10:00:00;290\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 22, 10), 122, nil, nil, "")

	od := zg(2026, 11, 24, 1)
	if p, err := u.odZaostalih("dunav", "proba", od); err != nil || !p.Equal(zg(2026, 11, 18, 10)) {
		t.Errorf("početak %v (%v), želim 18. 11. u 10 h", p, err)
	}
	if err := os.Remove(filepath.Join(koren, "dunav", "proba", "proba_hv-uzivo_vodostaj_satni_2026.csv")); err != nil {
		t.Fatal(err)
	}
	if p, err := u.odZaostalih("dunav", "proba", od); err != nil || !p.Equal(od) {
		t.Errorf("bez zaostalog niza početak %v (%v), želim %v", p, err, od)
	}
	// letva bez mape u stablu: mapu joj tek daje slivZa, pa nema što zaostaje
	if p, err := u.odZaostalih("", "proba", od); err != nil || !p.Equal(od) {
		t.Errorf("letva bez mape: početak %v (%v), želim %v", p, err, od)
	}
}

// Datoteka koja se ne da pročitati preskoči letvu, kao i kad se ne da
// dopuniti; isto vrijedi za mapu izvan stabla i bazu koja se ne čita.
func TestZaostaliGreske(t *testing.T) {
	u, koren := cvor(t)
	od := zg(2026, 11, 24, 1)
	if _, err := u.odZaostalih("../van", "proba", od); err == nil {
		t.Error("mapa izvan stabla prošla je bez greške")
	}

	upisiNiz(t, koren, "hv-uzivo", "vodostaj", arhiva.Redak{Vrijeme: zg(2026, 11, 20, 10).UTC(), Vrijednost: 120})
	zatvorena, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = zatvorena.Close() // baza koja se ne čita
	baza := u.Baza
	u.Baza = zatvorena
	if _, err := u.odZaostalih("dunav", "proba", od); err == nil {
		t.Error("baza koja se ne čita prošla je bez greške")
	}
	u.Baza = baza

	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 20, 11), 121, nil, nil, "")
	if _, err := u.Ulozi(zg(2026, 11, 21, 1), true, false); err != nil {
		t.Fatal(err)
	}
	pokvarena := filepath.Join(koren, "dunav", "proba", "proba_geolux-uzivo_vodostaj_satni_2026.csv")
	if err := os.WriteFile(pokvarena, []byte("vrijeme_utc;vodostaj_cm\n2026-11-01 10:00:00;\"80\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	iz, err := u.Ulozi(zg(2026, 11, 22, 1), true, false)
	if err != nil || len(iz.Preskocene) != 1 || iz.Preskocene[0].Kljuc != "proba" || !strings.Contains(iz.Preskocene[0].Greska.Error(), "redak 2") {
		t.Errorf("pokvarena datoteka: %v, preskočene %v", err, iz.Preskocene)
	}
}

// Niz koji se ne da zapisati preskoči letvu. Provjera zaostalih nizova čita
// stablo prije dopune, pa datoteka koja se ne da pročitati pada već ondje;
// dopuna pada tek kad se novi niz ne da zapisati.
func TestNizKojiSeNeDaZapisati(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 20, 11), 121, nil, nil, "")
	if _, err := u.Ulozi(zg(2026, 11, 21, 1), true, false); err != nil {
		t.Fatal(err)
	}
	niz := filepath.Join(koren, "dunav", "proba", "proba_hv-uzivo_vodostaj_satni_2026.csv")
	prije, err := os.ReadFile(niz)
	if err != nil {
		t.Fatal(err)
	}
	// mapa na mjestu privremene datoteke: novi niz se ne da zapisati
	if err := os.MkdirAll(filepath.Join(niz+".nova", "zapreka"), 0o755); err != nil {
		t.Fatal(err)
	}
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 21, 11), 122, nil, nil, "")
	iz, err := u.Ulozi(zg(2026, 11, 22, 1), true, false)
	if err != nil || len(iz.Preskocene) != 1 || iz.Preskocene[0].Kljuc != "proba" ||
		!strings.Contains(iz.Preskocene[0].Greska.Error(), "hv-uzivo/vodostaj") {
		t.Errorf("niz koji se ne da zapisati: %v, preskočene %v", err, iz.Preskocene)
	}
	if sad, err := os.ReadFile(niz); err != nil || string(sad) != string(prije) {
		t.Errorf("zatečeni niz se promijenio: %v", err)
	}
}
