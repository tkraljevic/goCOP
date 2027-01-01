package arhiva

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// Ponovna gradnja preko postojeće arhive gurala je točke korita pod tuđi broj.
// Upsert profila koji ode u UPDATE ne dira last_insert_rowid, pa je LastInsertId
// vraćao broj zadnjeg upisa na toj vezi — a to je bila promjena kote nule, iz
// druge tablice. Bez provjere stranih ključeva točke su odlazile u siročad
// (zatečeno ih je bilo 164), a s provjerom gradnja pada na FOREIGN KEY.
func TestProfilTockeNeIduPodTudiBroj(t *testing.T) {
	koren := t.TempDir()
	mapa := filepath.Join(koren, "dunav", "vodograd", "profil")
	if err := os.MkdirAll(mapa, 0o755); err != nil {
		t.Fatal(err)
	}
	csv := "# poprečni profil korita, mjereno 2009-11-17, vodostaj pri mjerenju 263 cm, kota nule 71.93\n" +
		"stacionaza_m;visina_m\n0,0;92,846\n5,38;88,217\n12,61;86,904\n"
	if err := os.WriteFile(filepath.Join(mapa, "vodograd_profil_2009-11-17.csv"), []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		t.Fatal(err)
	}
	if err := PripremiPraznu(db); err != nil {
		t.Fatal(err)
	}

	// Prva gradnja: profil se upisuje, sve je uredu i bez ispravka.
	if err := profili(db, koren, "", nil, nil); err != nil {
		t.Fatalf("prva gradnja: %v", err)
	}

	// Druga gradnja, s upisom u drugu tablicu prije nje — točno onaj slijed
	// koji ima prava gradnja: promjene kote nule pa profili.
	if _, err := db.Exec(`INSERT INTO promjene_kote (letva, datum, pomak_cm) VALUES
		('baja','1943-01-01',-200), ('mohacs','1943-01-01',-200)`); err != nil {
		t.Fatal(err)
	}
	if err := profili(db, koren, "", nil, nil); err != nil {
		t.Fatalf("druga gradnja preko postojećeg profila: %v", err)
	}

	var profila, tocaka, sirotista int
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM profili),
		(SELECT count(*) FROM profil_tocke),
		(SELECT count(*) FROM profil_tocke WHERE profil NOT IN (SELECT id FROM profili))`).
		Scan(&profila, &tocaka, &sirotista); err != nil {
		t.Fatal(err)
	}
	if profila != 1 {
		t.Errorf("profila %d, očekivan jedan — druga gradnja ne smije stvoriti novi", profila)
	}
	if tocaka != 3 {
		t.Errorf("točaka %d, očekivane tri", tocaka)
	}
	if sirotista != 0 {
		t.Errorf("%d točaka pokazuje na profil kojeg nema", sirotista)
	}
}
