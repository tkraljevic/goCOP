package arhiva

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Arhiva u mapi s uglatom zagradom u nazivu ne smije izgubiti stare sate:
// PostojeciRedci, Dopuni, Upisi, micanje datoteka niza i gradnja profila i
// krivulja moraju raditi isto kao u običnoj mapi.
func TestArhivaUMapiSUglatomZagradom(t *testing.T) {
	koren := filepath.Join(t.TempDir(), "podaci [2026]")
	if err := os.MkdirAll(koren, 0o755); err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2025, 12, 31, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 12, 31, 11, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	stariPut, err := Upisi(koren, "drava", "bistrica", "letva-hv", "vodostaj", "satni", []Redak{
		{Vrijeme: t1, Vrijednost: 110},
		{Vrijeme: t2, Vrijednost: 120},
	})
	if err != nil {
		t.Fatalf("prvi Upisi: %v", err)
	}

	zateceni, err := PostojeciRedci(koren, "drava", "bistrica", "letva-hv", "vodostaj", "satni")
	if err != nil {
		t.Fatalf("PostojeciRedci: %v", err)
	}
	if len(zateceni) != 2 {
		t.Fatalf("PostojeciRedci našao %d redaka, želim 2", len(zateceni))
	}

	noviPut, err := Dopuni(koren, "drava", "bistrica", "letva-hv", "vodostaj", "satni", []Redak{
		{Vrijeme: t3, Vrijednost: 130},
	})
	if err != nil {
		t.Fatalf("Dopuni: %v", err)
	}
	if noviPut == stariPut {
		t.Fatalf("očekivano novo ime datoteke za 2025-2026, ostalo %q", noviPut)
	}
	if _, err := os.Stat(stariPut); !os.IsNotExist(err) {
		t.Errorf("stara datoteka %s nije uklonjena nakon zamjene novim razdobljem", filepath.Base(stariPut))
	}
	svi, err := PostojeciRedci(koren, "drava", "bistrica", "letva-hv", "vodostaj", "satni")
	if err != nil {
		t.Fatalf("PostojeciRedci nakon Dopuni: %v", err)
	}
	if len(svi) != 3 {
		t.Fatalf("nakon Dopuni ima %d redaka, želim 3 (stari sati izgubljeni)", len(svi))
	}

	// Profil i HQ krivulja u istom korijenu s uglatom zagradom
	mapaLetve := filepath.Join(koren, "drava", "bistrica")
	zapisiDatoteku(t, filepath.Join(mapaLetve, "profil", "bistrica_2025.csv"),
		"# poprečni profil korita, mjereno 2025-05-10, vodostaj pri mjerenju 120 cm, kota nule 80.50 TRST\n"+
			"stacionaza;visina\n0;82.0\n10;79.5\n")
	zapisiDatoteku(t, filepath.Join(mapaLetve, "hq", "bistrica_hq_krivulje.csv"),
		"vrijedi_od;vrijedi_do;od_cm;do_cm;oblik;p1;p2;p3;p4;izvor;napomena\n"+
			"2025-01-01;;0;500;polinom;1;10;0;0;his2000;\n")

	if kriv, err := letveSDatotekomKrivulja(koren); err != nil || !kriv["bistrica"] {
		t.Errorf("letveSDatotekomKrivulja: %v, %v", kriv, err)
	}
	if sn, nec, err := snimkeUStablu(koren, ""); err != nil || len(nec) != 0 || !sn["bistrica|2025-05-10"] {
		t.Errorf("snimkeUStablu: %v, %v, %v", sn, nec, err)
	}

	baza := filepath.Join(t.TempDir(), "arhiva.db")
	var gradnjaErr error
	uhvatiIspis(t, &os.Stdout, func() { _, gradnjaErr = Izgradi(koren, baza, "", io.Discard) })
	if gradnjaErr != nil {
		t.Fatalf("Izgradi: %v", gradnjaErr)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var brProfila, brKrivulja int
	if err := db.QueryRow(`SELECT count(*) FROM profili WHERE letva = 'bistrica'`).Scan(&brProfila); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM hq_krivulje WHERE letva = 'bistrica'`).Scan(&brKrivulja); err != nil {
		t.Fatal(err)
	}
	if brProfila != 1 || brKrivulja != 1 {
		t.Errorf("gradnja u mapi s [: profili=%d, krivulje=%d, želim 1 i 1", brProfila, brKrivulja)
	}

	// Micanje datoteka niza u mapi s uglatom zagradom
	if err := makniDatotekeNiza(mapaLetve, "bistrica", "letva-hv", "vodostaj", "satni"); err != nil {
		t.Fatalf("makniDatotekeNiza: %v", err)
	}
	if _, err := os.Stat(noviPut); !os.IsNotExist(err) {
		t.Errorf("datoteka %s nije uklonjena", filepath.Base(noviPut))
	}
}

// Rubni slučajevi DatotekePoUzorku i datotekePodmape: nepostojeća mapa daje
// prazan popis bez greške, poredak je po nazivu, neispravan uzorak je greška,
// a nečitljiva mapa vraća grešku bez upisa.
func TestDatotekePoUzorkuRubovi(t *testing.T) {
	koren := t.TempDir()
	if got, err := DatotekePoUzorku(filepath.Join(koren, "nema"), "*.csv"); err != nil || got != nil {
		t.Fatalf("nepostojeća mapa: %v, %v", got, err)
	}
	if got, err := datotekePodmape(filepath.Join(koren, "nema"), "profil", "*.csv"); err != nil || got != nil {
		t.Fatalf("datotekePodmape bez korijena: %v, %v", got, err)
	}

	mapa := filepath.Join(koren, "drava", "bistrica")
	zapisiDatoteku(t, filepath.Join(mapa, "b.csv"), "x")
	zapisiDatoteku(t, filepath.Join(mapa, "a.csv"), "x")
	zapisiDatoteku(t, filepath.Join(mapa, "c.txt"), "x")
	got, err := DatotekePoUzorku(mapa, "*.csv")
	if err != nil || len(got) != 2 || filepath.Base(got[0]) != "a.csv" || filepath.Base(got[1]) != "b.csv" {
		t.Fatalf("redoslijed: %v, %v", got, err)
	}
	if _, err := DatotekePoUzorku(mapa, "["); err == nil {
		t.Error("neispravan uzorak nije vratio grešku")
	}

	// Nečitljiva mapa letve: čitanje, dopuna, upis i brisanje vraćaju grešku i
	// ništa ne upisuju.
	zakljucaj := func(p string) {
		t.Helper()
		if err := os.Chmod(p, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(p, 0o755); err != nil {
				t.Logf("chmod %s: %v", p, err)
			}
		})
	}
	zakljucaj(mapa)
	r := []Redak{{Vrijeme: time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC), Vrijednost: 100}}
	if _, err := PostojeciRedci(koren, "drava", "bistrica", "cop", "vodostaj", "satni"); err == nil {
		t.Error("PostojeciRedci na nečitljivoj mapi nije vratio grešku")
	}
	if _, err := Dopuni(koren, "drava", "bistrica", "cop", "vodostaj", "satni", r); err == nil {
		t.Error("Dopuni na nečitljivoj mapi nije vratio grešku")
	}
	if _, err := Upisi(koren, "drava", "bistrica", "cop", "vodostaj", "satni", r); err == nil {
		t.Error("Upisi na nečitljivoj mapi nije vratio grešku")
	}
	if err := makniDatotekeNiza(mapa, "bistrica", "cop", "vodostaj", "satni"); err == nil {
		t.Error("makniDatotekeNiza na nečitljivoj mapi nije vratio grešku")
	}
	if err := os.Chmod(mapa, 0o755); err != nil {
		t.Fatal(err)
	}
	// Provjeri da Upisi i Dopuni nisu ništa zapisali u zaključanu mapu
	unosi, err := os.ReadDir(mapa)
	if err != nil {
		t.Fatal(err)
	}
	if len(unosi) != 3 {
		t.Errorf("nakon odbijenih upisa u mapi ima %d datoteka, želim 3", len(unosi))
	}

	// Nečitljive razine u datotekePodmape: podmapa, sliv, korijen
	profMapa := filepath.Join(mapa, "profil")
	if err := os.MkdirAll(profMapa, 0o755); err != nil {
		t.Fatal(err)
	}
	zakljucaj(profMapa)
	if _, err := datotekePodmape(koren, "profil", "*.csv"); err == nil {
		t.Error("datotekePodmape s nečitljivom podmapom nije vratio grešku")
	}
	if err := os.Chmod(profMapa, 0o755); err != nil {
		t.Fatal(err)
	}
	slivMapa := filepath.Join(koren, "drava")
	zakljucaj(slivMapa)
	if _, err := datotekePodmape(koren, "profil", "*.csv"); err == nil {
		t.Error("datotekePodmape s nečitljivim slivom nije vratio grešku")
	}
	if err := os.Chmod(slivMapa, 0o755); err != nil {
		t.Fatal(err)
	}
	zakljucaj(koren)
	if _, err := datotekePodmape(koren, "profil", "*.csv"); err == nil {
		t.Error("datotekePodmape s nečitljivim korijenom nije vratio grešku")
	}
}
