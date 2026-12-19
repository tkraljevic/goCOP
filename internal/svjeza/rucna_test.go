package svjeza

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/ulaganje"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// rucno upiše ručno očitanje letve „proba” s kvalitetom i oznakom izdanja.
func rucno(t *testing.T, u *Ulagac, id string, kad time.Time, cm int, kvaliteta, izdanje string) {
	t.Helper()
	if _, err := u.Baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, quality, izdanje,
		source, origin, created_at, updated_at) VALUES (?, 'st-proba', ?, ?, ?, ?, ?, '', datetime('now'), datetime('now'))`,
		id, kad.UTC(), cm, kvaliteta, izdanje, models.ReadingSourceManual); err != nil {
		t.Fatal(err)
	}
}

// vrijednosti su vrijeme i vrijednost redaka niza, redom.
func vrijednosti(r []arhiva.Redak) map[time.Time]float64 {
	out := map[time.Time]float64{}
	for _, x := range r {
		out[x.Vrijeme.UTC()] = x.Vrijednost
	}
	return out
}

// Odluke (19. 12. 2026.): ručna očitanja letve idu u arhivu pod cop-rucno,
// onakva kakva su očitana. Prvo ulaganje uzme sva, i već uložena, a poslije
// se svake noći iznova upiše zadnjih dvanaest dana, pa u arhivu stigne i
// ispravak i brisanje. Sumnjivo, preračunato i današnje ne ide.
func TestRucnaUArhivi(t *testing.T) {
	if IzvorRucnog != ulaganje.IzvorRucnog {
		t.Fatalf("svježa ulaže pod %q, a pospremanje pod %q", IzvorRucnog, ulaganje.IzvorRucnog)
	}
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "staro", zg(2025, 3, 1, 7), 150, "", "2025-03-02")
	rucno(t, u, "mjereno", zg(2026, 11, 20, 7), 205, models.QualityMeasured, "")
	rucno(t, u, "brise-se", zg(2026, 11, 21, 7), 206, "", "")
	rucno(t, u, "sumnjivo", zg(2026, 11, 22, 7), 999, models.QualityUncertain, "")
	rucno(t, u, "preracunato", zg(2026, 11, 23, 7), 998, models.QualityReconstructed, "")
	rucno(t, u, "danas", zg(2026, 11, 25, 7), 211, "", "")

	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	prva := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))
	if len(prva) != 3 || prva[zg(2025, 3, 1, 7).UTC()] != 150 || prva[zg(2026, 11, 20, 7).UTC()] != 205 ||
		prva[zg(2026, 11, 21, 7).UTC()] != 206 {
		t.Fatalf("prvo ulaganje: %v", prva)
	}

	// Operater ispravi jedno ručno i obriše drugo; ručno upisano s
	// zakašnjenjem, starije od dvanaest dana, čeka pospremanje.
	if _, err := u.Baza.Exec(`UPDATE readings SET level_cm = 204 WHERE id = 'mjereno'`); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Baza.Exec(`DELETE FROM readings WHERE id = 'brise-se'`); err != nil {
		t.Fatal(err)
	}
	rucno(t, u, "zakasnilo", zg(2026, 11, 1, 7), 190, "", "")
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 25, 10), 212, nil, nil, "")
	if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
		t.Fatal(err)
	}
	druga := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))
	if len(druga) != 3 || druga[zg(2026, 11, 20, 7).UTC()] != 204 || druga[zg(2026, 11, 25, 7).UTC()] != 211 ||
		druga[zg(2025, 3, 1, 7).UTC()] != 150 {
		t.Errorf("druga noć: %v", druga)
	}
}

// Ručni niz koji arhiva drži, a u stablu nema datoteku, ne dira se, kao ni
// drugi zatečeni nizovi.
func TestRucnaZatecenaUArhivi(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
	u.Arhiva = primljenaArhiva(t, map[string]string{
		"dunav/proba/proba_cop-rucno_vodostaj_satni_2025.csv": dvaSata,
	}, "proba")
	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(iz.Zateceni, "proba cop-rucno/vodostaj") {
		t.Errorf("zatečeni: %v", iz.Zateceni)
	}
	if r := redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"); len(r) != 0 {
		t.Errorf("zatečeni ručni niz dobio je datoteku: %+v", r)
	}
}

// Ručno očitanje iz baze ide u stablo kako je očitano na letvi, a na
// današnju kotu nule svodi ga gradnja arhive, jednom: baza ručna očitanja
// pri promjeni kote ne preračunava (promjena kote letve u registru ne dira
// očitanja). Očitanje od dana promjene ostaje kakvo je.
func TestRucnoNaKotuJednom(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "prije", zg(2026, 11, 2, 7), 150, "", "")
	rucno(t, u, "poslije", zg(2026, 11, 4, 7), 140, "", "")
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	stablo := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))
	if stablo[zg(2026, 11, 2, 7).UTC()] != 150 || stablo[zg(2026, 11, 4, 7).UTC()] != 140 {
		t.Fatalf("u stablu: %v", stablo)
	}
	if err := os.WriteFile(filepath.Join(koren, "promjene-kote.csv"),
		[]byte("letva;datum;pomak_cm\nproba;2026-11-03;12\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	baza := filepath.Join(t.TempDir(), "vodostaji.db")
	nula, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = nula // gradnja piše napredak na izlaz
	_, err = arhiva.Izgradi(koren, baza, "proba", io.Discard)
	os.Stdout = stdout
	_ = nula.Close() // prazan izlaz, ništa se ne gubi
	if err != nil {
		t.Fatal(err)
	}
	a, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() }) // arhiva samo za čitanje u testu
	for kad, ocekivano := range map[time.Time]float64{zg(2026, 11, 2, 7): 162, zg(2026, 11, 4, 7): 140} {
		var v float64
		if err := a.QueryRow(`SELECT o.vrijednost FROM ocitanja o JOIN nizovi n ON n.id = o.niz
			WHERE n.letva = 'proba' AND n.izvor = ? AND o.vrijeme = ?`, IzvorRucnog, kad.Unix()).Scan(&v); err != nil {
			t.Fatalf("%v: %v", kad, err)
		}
		if v != ocekivano {
			t.Errorf("%v: u arhivi %v, želim %v", kad, v, ocekivano)
		}
	}
}

// Ručni niz u stablu koji se ne da pročitati ne pušta upis: letva se
// preskoči s razlogom i uloži se idući put, a ni starija ručna nisu
// zabilježena kao uložena.
func TestRucnaPokvarenNizUStablu(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	for _, s := range []struct {
		ime string
		kad time.Time
	}{{"starije", zg(2026, 10, 1, 7)}, {"zadnje", zg(2026, 11, 24, 7)}} {
		t.Run(s.ime, func(t *testing.T) {
			rucno(t, u, s.ime, s.kad, 205, "", "")
			pokvaren := filepath.Join(koren, "dunav", "proba", "proba_cop-rucno_vodostaj_satni_2026.csv")
			if err := os.WriteFile(pokvaren, []byte("vrijeme_utc;vodostaj_cm\nnije-datum;1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
			if err != nil || !preskocenaSamo(iz, "proba") {
				t.Fatalf("pokvaren ručni niz: %+v (%v)", iz, err)
			}
			var n int
			if err := u.Baza.QueryRow(`SELECT count(*) FROM svjeza_starije WHERE kljuc = 'proba/cop-rucno'`).Scan(&n); err != nil || n != 0 {
				t.Errorf("ručna zabilježena kao uložena: %d (%v)", n, err)
			}
			if _, err := u.Baza.Exec(`DELETE FROM readings WHERE id = ?`, s.ime); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Kvar baze pri čitanju ručnih očitanja ili pri bilježenju uloženog ne
// prolazi tiho: letva ide među preskočene.
func TestRucnaKvarBaze(t *testing.T) {
	for ime, kvar := range map[string]string{
		"ručno koje nije broj": `INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
			VALUES ('kvar', 'st-proba', '2026-11-20 06:00:00', 'nije-broj', 'RUČNO', '', datetime('now'), datetime('now'))`,
		"tablica uloženog bez ključa": `CREATE TABLE svjeza_starije (drugo TEXT)`,
		"upis uloženog odbijen": `CREATE TABLE svjeza_starije (kljuc TEXT PRIMARY KEY, ulozeno INTEGER NOT NULL);
			CREATE TRIGGER odbij BEFORE INSERT ON svjeza_starije WHEN NEW.kljuc LIKE '%/cop-rucno'
			BEGIN SELECT RAISE(ABORT, 'odbijeno'); END`,
	} {
		t.Run(ime, func(t *testing.T) {
			u, _ := cvor(t)
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
			if _, err := u.Baza.Exec(kvar); err != nil {
				t.Fatal(err)
			}
			iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
			if err != nil || !preskocenaSamo(iz, "proba") {
				t.Errorf("%s: %+v (%v)", ime, iz, err)
			}
		})
	}
}

// Pokvaren ispravljeni niz u stablu preskoči letvu prije ručnih očitanja:
// ništa od nje nije zabilježeno kao uloženo.
func TestPokvarenIspravljeniPrijeRucnih(t *testing.T) {
	u, koren := cvor(t)
	sirovo := 205
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, &sirovo, nil, "")
	rucno(t, u, "r1", zg(2026, 11, 24, 7), 209, "", "")
	pokvaren := filepath.Join(koren, "dunav", "proba", "proba_hv-uzivo-ispravljeno_vodostaj_satni_2026.csv")
	if err := os.WriteFile(pokvaren, []byte("vrijeme_utc;vodostaj_cm\nnije-datum;1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil || !preskocenaSamo(iz, "proba") {
		t.Fatalf("pokvaren ispravljeni niz: %+v (%v)", iz, err)
	}
	if r := redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"); len(r) != 0 {
		t.Errorf("ručna su uložena iza pokvarenog niza: %+v", r)
	}
}
