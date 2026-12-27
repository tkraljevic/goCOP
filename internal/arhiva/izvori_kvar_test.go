package arhiva

import (
	"database/sql"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Izvor s nastavkom -kvar dobije jasnu napomenu, zamjenjuje samo staru
// programovu napomenu (tuđu čuva), odbija izravno uključivanje s porukom,
// a razlika u napomeni ili kvačici paketa nije razlika za javljanje.
func TestIzvorKvaraNapomenaIZabrana(t *testing.T) {
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	kvar := Kvarni("mjerilo-proba")
	dan := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	if _, err := Upisi(koren, "sliv", "letva-proba", kvar, "vodostaj", "satni",
		[]Redak{{Vrijeme: dan, Vrijednost: 500}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "", io.Discard); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var ukljucen bool
	var napomena string
	if err := db.QueryRow(`SELECT ukljucen, napomena FROM izvori WHERE naziv = ?`, kvar).Scan(&ukljucen, &napomena); err != nil {
		t.Fatal(err)
	}
	const zeliNapomena = "sati mjernog uređaja u kvaru; ne ulazi u račun"
	if ukljucen || napomena != zeliNapomena {
		t.Fatalf("novi -kvar: uključen=%v napomena=%q, želim %q", ukljucen, napomena, zeliNapomena)
	}

	// Stara programova napomena zamjenjuje se pri idućoj gradnji; tuđa ostaje,
	// a izvor bez -kvar ostaje nedirnut.
	if _, err := db.Exec(`INSERT INTO izvori (naziv, tocnost, red, ukljucen, napomena) VALUES
		('stari-kvar', 20, 20, 0, 'novi izvor — uključiti ručno'),
		('rucni-kvar', 20, 20, 0, 'ručno upisano objašnjenje'),
		('obicni-novi', 20, 20, 0, 'novi izvor — uključiti ručno')`); err != nil {
		t.Fatal(err)
	}
	if err := upisiZadaneIzvore(db); err != nil {
		t.Fatal(err)
	}
	for naziv, zeli := range map[string]string{
		"stari-kvar":  zeliNapomena,
		"rucni-kvar":  "ručno upisano objašnjenje",
		"obicni-novi": "novi izvor — uključiti ručno",
	} {
		var got string
		if err := db.QueryRow(`SELECT napomena FROM izvori WHERE naziv = ?`, naziv).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != zeli {
			t.Errorf("%s: napomena=%q, želim %q", naziv, got, zeli)
		}
	}

	// Izravno uključivanje odbija se s porukom zašto; izmjena napomene prolazi
	if _, err := PostaviIzvor(db, Izvor{Naziv: kvar, Tocnost: 20, Red: 20, Ukljucen: true, Napomena: "pokušaj"}); err == nil || !strings.Contains(err.Error(), "kvar") {
		t.Errorf("izravno uključivanje -kvar izvora mora vratiti grešku s razlogom, dobiveno: %v", err)
	}
	if _, err := PostaviIzvor(db, Izvor{Naziv: kvar, Tocnost: 20, Red: 20, Ukljucen: false, Napomena: "moja napomena"}); err != nil {
		t.Fatalf("spremanje napomene na -kvar: %v", err)
	}
	if err := db.QueryRow(`SELECT ukljucen, napomena FROM izvori WHERE naziv = ?`, kvar).Scan(&ukljucen, &napomena); err != nil {
		t.Fatal(err)
	}
	if ukljucen || napomena != "moja napomena" {
		t.Errorf("nakon spremanja napomene: uključen=%v napomena=%q", ukljucen, napomena)
	}

	// Paket sa starom napomenom (ili uključenom kvačicom) nije razlika za javljanje
	r, err := RazlikeIzvora(db, &Sadrzaj{Izvori: []izvorUPaketu{
		{Naziv: "stari-kvar", Tocnost: 20, Red: 20, Ukljucen: false, Napomena: "novi izvor — uključiti ručno"},
		{Naziv: "stari-kvar", Tocnost: 20, Red: 20, Ukljucen: true, Napomena: "novi izvor — uključiti ručno"},
	}})
	if err != nil || len(r) != 0 {
		t.Errorf("razlika samo u napomeni/kvačici -kvar izvora: %+v %v", r, err)
	}
}

func TestUpisiKvarIzvoreGreske(t *testing.T) {
	db := praznaArhiva(t)
	if _, err := db.Exec(`DROP TABLE nizovi`); err != nil {
		t.Fatal(err)
	}
	if err := upisiKvarIzvore(db); err == nil {
		t.Error("očekivana greška bez tablice nizovi")
	}
	if !JeKvar("a-kvar") || JeKvar("a") {
		t.Error("JeKvar ne prepoznaje nastavak")
	}

	db2 := praznaArhiva(t)
	if _, err := db2.Exec(`INSERT INTO izvori (naziv, tocnost, red, ukljucen, napomena)
		VALUES ('stari-kvar', 20, 20, 0, 'novi izvor — uključiti ručno')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db2.Exec(`CREATE TRIGGER zabrani_update BEFORE UPDATE ON izvori
		BEGIN SELECT RAISE(ABORT, 'zabrana'); END`); err != nil {
		t.Fatal(err)
	}
	if err := upisiZadaneIzvore(db2); err == nil {
		t.Error("očekivana greška pri ažuriranju napomene izvora u kvaru")
	}
}
