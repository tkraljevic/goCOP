package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/novilanac"
	"gocop/internal/odziv"
	"gocop/internal/prognoza"
	"gocop/internal/zamjena"
)

// Dok proba računa iz istih očitanja, arhive i baze prognoza, naša izdanja izlaze
// kao i bez nje.
func TestProbaRacunaUzNovaIzdanja(t *testing.T) {
	dnevnikTesta(t)
	k, objavljeno := izdavackiKrug(t)
	dir := t.TempDir()
	paramDir := filepath.Join(dir, novilanac.ImeMape)
	if err := os.MkdirAll(paramDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Dvije letve bez kiše.
	rast := make([][]float64, 24)
	for h := range rast {
		rast[h] = []float64{0}
	}
	sati := make([]odziv.RegresijaSata, 24)
	for h := range 24 {
		sati[h] = odziv.RegresijaSata{SatUTC: h, Sredine: []float64{}, Odstupanja: []float64{}, Koeficijenti: rast}
	}
	lanac := &odziv.Parametri{
		Oblik: odziv.Oblik, Inacica: "izmišljeni lanac", UcenoDo: "2024-12-31", DosegSat: 24, RokLetve: 5, RokOstatka: 10,
		Nizovi: []odziv.Niz{
			{Ime: "gornja", Mjera: odziv.MjeraVodostaj, PremostiSat: 4},
			{Ime: "donja", Mjera: odziv.MjeraVodostaj, PremostiSat: 4},
		},
		Osnovice: map[string][][]float64{"sati": {{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}},
		Cvorovi: []odziv.Cvor{{
			Ime: "donja", Letva: "donja",
			Glavni: odziv.Ploha{Niz: "gornja", Razine: []float64{0, 1000}, Osnovica: "sati", Koeficijenti: [][]float64{{0, 0, 0}, {0, 0, 1000}}},
			Filtar: odziv.Filtar{SumPomaka: 0.01, Prigusenje: 0.9, SumBrzog: 0.5, SumMjerenja: 0.1},
		}},
		Lanac:  []odziv.Karika{{Letva: "donja", Cvor: "donja"}},
		Vrhovi: []odziv.Vrh{{Letva: "gornja", Satni: odziv.Regresija{Znacajke: []odziv.Znacajka{}, PoSatu: sati}}},
	}
	zamj := &zamjena.Parametri{
		Oblik: zamjena.Oblik, Inacica: "izmišljene zamjene", UcenoDo: "2024-12-31", PuniOd: "2025-01-01",
		PremostiSat: 6, Prigusenje: 0.5, TrajanjaSat: []int{1, 10},
		Nizovi: []zamjena.Niz{{Ime: "donja"}, {Ime: "gornja"}},
		Letve: []zamjena.Letva{{
			Letva: "donja", Zadrzano: []float64{5, 50},
			Zamjene: []zamjena.Zamjena{{
				Naziv: "gornja", Pogreska: []float64{1, 2},
				Krivulja: &zamjena.Krivulja{
					Nizovi: []string{"gornja"}, KasnjenjaSat: []int{0}, Koljena: []float64{},
					Sredine: []float64{0}, Odstupanja: []float64{1}, Koeficijenti: []float64{0, 1},
				},
			}},
		}},
	}
	spremiGz := func(vrsta string, v any) {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		if err := json.NewEncoder(gz).Encode(v); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(b.Bytes())
		put := filepath.Join(paramDir, vrsta+"-"+hex.EncodeToString(h[:])[:16]+".json.gz")
		if err := os.WriteFile(put, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	spremiGz("lanac", lanac)
	spremiGz("zamjena", zamj)

	arhDB, err := sql.Open("sqlite", filepath.Join(dir, "arhiva.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer arhDB.Close()
	if _, err := arhDB.Exec(`CREATE TABLE spoj (letva TEXT, velicina TEXT, korak TEXT, vrijeme INTEGER, vrijednost REAL);
		CREATE TABLE hq_krivulje (id INTEGER PRIMARY KEY, letva TEXT, vrijedi_od TEXT, vrijedi_do TEXT NOT NULL DEFAULT '');
		CREATE TABLE hq_odsjecci (krivulja INTEGER, od_cm INTEGER, do_cm INTEGER, oblik TEXT, p1 REAL, p2 REAL, p3 REAL, p4 REAL NOT NULL DEFAULT 0);`); err != nil {
		t.Fatal(err)
	}
	k.osvjezivac.Arhiva = arhDB
	k.osvjezivac.Oborine = &prognoza.OborinskiIzvor{
		Satne: func(int64, int64) (map[string]map[int64]float64, error) { return map[string]map[int64]float64{}, nil },
		Snijeg: func(int64, int64) (map[string]map[int64]float64, map[string]map[int64]float64, error) {
			return map[string]map[int64]float64{}, map[string]map[int64]float64{}, nil
		},
	}
	k.proba = probaNovogLanca(context.Background(), k.osvjezivac, arhDB, k.prognoze, filepath.Join(dir, "prognoze.db"))
	for range 3 {
		k.izracunajIIzdaj(prognoza.SIznova(context.Background()))
	}
	if len(*objavljeno) != 3 {
		t.Fatalf("očekivana 3 redovita izdanja, ima ih %d", len(*objavljeno))
	}
	baza, err := novilanac.OtvoriBazu(context.Background(), filepath.Join(dir, novilanac.ImeBaze))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for kraj, n := time.Now().Add(20*time.Second), 0; n == 0; time.Sleep(10 * time.Millisecond) {
		if err := baza.QueryRow(`SELECT count(*) FROM izdanja`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(kraj) {
			t.Fatal("proba nije spremila nijedno izdanje")
		}
	}
}
