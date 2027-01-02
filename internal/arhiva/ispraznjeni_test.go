package arhiva

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Brojevi u ovim provjerama su izmišljeni.

// nizUArhivi javlja drži li arhiva niz letve vodograd i izvora.
func nizUArhivi(t *testing.T, baza, izvor string) bool {
	t.Helper()
	db := novaArhiva(t, baza, false)
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM nizovi WHERE letva = 'vodograd' AND izvor = ?`, izvor).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

// Nalaz pregleda #1113: kad program iz ručnog niza makne zadnju vrijednost,
// niz nestane iz stabla, a gradnja ga makne i iz arhive, iz spoja i stavi
// ga na popis maknutih. Niz izgrađen poslije pražnjenja, kojem datoteka
// nestane drugim putem, ostaje kao sirotan, i miče ga čovjek.
func TestIspraznjeniNizUGradnji(t *testing.T) {
	for _, o := range oblici {
		t.Run(o.ime, func(t *testing.T) {
			koren, baza := t.TempDir(), filepath.Join(t.TempDir(), "arhiva.db")
			db := novaArhiva(t, baza, o.sifre)
			kad := time.Date(2026, 9, 11, 7, 0, 0, 0, time.UTC)
			if _, err := Upisi(koren, "dunav", "vodograd", "letva-hv", "vodostaj", "satni",
				[]Redak{{Vrijeme: kad.Add(time.Hour), Vrijednost: 124}}); err != nil {
				t.Fatal(err)
			}
			if _, err := Upisi(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []Redak{{Vrijeme: kad, Vrijednost: 555}}); err != nil {
				t.Fatal(err)
			}
			if _, err := Izgradi(koren, baza, "vodograd", nil); err != nil {
				t.Fatal(err)
			}
			oblik, _ := OblikSpoja(db) // oblik je upravo provjeren pri gradnji
			if uSpoju(db, oblik, "vodograd", "cop-rucno", "vodostaj") != 1 {
				t.Fatal("ručno nije u spoju prije micanja")
			}
			if err := MakniRetke(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []time.Time{kad}); err != nil {
				t.Fatal(err)
			}
			var ispis bytes.Buffer
			iz, err := Izgradi(koren, baza, "vodograd", &ispis)
			if err != nil {
				t.Fatal(err)
			}
			if nizUArhivi(t, baza, "cop-rucno") || uSpoju(db, oblik, "vodograd", "cop-rucno", "vodostaj") != 0 || len(iz.Sirotani) != 0 {
				t.Errorf("ispražnjeni niz ostao je u arhivi: sirotani %+v", iz.Sirotani)
			}
			if !strings.Contains(ispis.String(), "program je iz njega maknuo zadnju vrijednost") {
				t.Errorf("ispis gradnje:\n%s", ispis.String())
			}
			var maknuta int
			if err := db.QueryRow(`SELECT count(*) FROM maknute_skupine WHERE letva = 'vodograd' AND izvor = 'cop-rucno'`).Scan(&maknuta); err != nil || maknuta != 1 {
				t.Errorf("ispražnjeni niz nije na popisu maknutih: %d %v", maknuta, err)
			}

			// niz opet nastane i izgradi se, pa mu datoteku makne netko drugi;
			// pražnjenje je bilo sat prije te gradnje
			put, err := Upisi(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []Redak{{Vrijeme: kad, Vrijednost: 212}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Izgradi(koren, baza, "vodograd", nil); err != nil {
				t.Fatal(err)
			}
			if err := zabiljeziIspraznjen(koren, ispraznjen{"vodograd", "cop-rucno", "vodostaj", "satni"}, time.Now().Add(-time.Hour)); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(put); err != nil {
				t.Fatal(err)
			}
			iz, err = Izgradi(koren, baza, "vodograd", nil)
			if err != nil || !nizUArhivi(t, baza, "cop-rucno") || len(iz.Sirotani) != 1 || iz.Sirotani[0].Izvor != "cop-rucno" {
				t.Errorf("niz izgrađen poslije pražnjenja: sirotani %+v %v", iz.Sirotani, err)
			}
		})
	}
}

// Letva koja je imala samo ručna očitanja: kad ode zadnje, gradnja nema
// nijedan niz, ali nije greška; letva ostane bez niza i bez spoja. Nije
// greška ni iduća gradnja, kad ni stablo ni arhiva nemaju nijedan niz letve,
// da letva ne ostane na redu (nalaz ponovnog pregleda #1113), a izdavanje
// javlja da nema što izdati. Stablo bez nizova dok ih arhiva ima i dalje je
// greška.
func TestIspraznjenaJedinaRucnaLetva(t *testing.T) {
	koren, baza := t.TempDir(), filepath.Join(t.TempDir(), "arhiva.db")
	db := novaArhiva(t, baza, true)
	kad := time.Date(2026, 9, 11, 7, 0, 0, 0, time.UTC)
	if _, err := Upisi(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []Redak{{Vrijeme: kad, Vrijednost: 555}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "vodograd", nil); err != nil {
		t.Fatal(err)
	}
	if err := MakniRetke(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []time.Time{kad}); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "vodograd", nil); err != nil {
		t.Fatalf("gradnja letve bez ijednog niza nakon pražnjenja: %v", err)
	}
	if nizUArhivi(t, baza, "cop-rucno") || len(spojVelicine(t, db, "vodograd", "vodostaj")) != 0 {
		t.Errorf("letva bez nizova zadržala je niz ili spoj:\n%s", strings.Join(spojKaoTekst(t, db), "\n"))
	}
	if _, err := Izgradi(koren, baza, "vodograd", nil); err != nil {
		t.Errorf("iduća gradnja letve bez ijednog niza u stablu i arhivi: %v", err)
	}
	if _, err := Izdaj(db, t.TempDir(), "cvor-proba", "vodograd", false, nil, nil); !errors.Is(err, ErrNemaLetve) {
		t.Errorf("izdavanje letve bez nizova: %v", err)
	}

	// druga letva: niz je u arhivi, a datoteke nema bez pražnjenja
	if _, err := Upisi(koren, "dunav", "drugigrad", "cop-rucno", "vodostaj", "satni", []Redak{{Vrijeme: kad, Vrijednost: 555}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "drugigrad", nil); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(koren, "dunav", "drugigrad")); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "drugigrad", nil); err == nil || !strings.Contains(err.Error(), "nema nijednog niza") {
		t.Errorf("stablo bez nizova dok ih arhiva ima: %v", err)
	}
}

// Nalaz pregleda #1113: letva kojoj je maknuto jedino ručno očitanje, a u
// stablu ima krivulje protoka, i dalje ih dobiva u arhivu. Gradnja prazne
// letve ide dalje do krivulja, a ne završi odmah. Letva koje nema na popisu
// ispražnjenih i bez nizova ostaje greška (krivo upisana šifra).
func TestPraznaLetvaDobivaKrivulje(t *testing.T) {
	koren, baza := t.TempDir(), filepath.Join(t.TempDir(), "arhiva.db")
	db := novaArhiva(t, baza, true)
	kad := time.Date(2026, 9, 11, 7, 0, 0, 0, time.UTC)
	if _, err := Upisi(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []Redak{{Vrijeme: kad, Vrijednost: 555}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "vodograd", nil); err != nil {
		t.Fatal(err)
	}
	if err := MakniRetke(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []time.Time{kad}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := Izgradi(koren, baza, "vodograd", nil); err != nil {
			t.Fatal(err)
		}
	}
	zapisiDatoteku(t, putKrivulja(koren, "dunav", "vodograd"),
		"vrijedi_od;vrijedi_do;od_cm;do_cm;oblik;p1;p2;p3;p4;izvor;napomena\n"+
			"2001-01-01;2010-12-31;-100;600;polinom;0,1;2,5;30;;DHMZ;izmišljena\n")
	if _, err := Izgradi(koren, baza, "vodograd", nil); err != nil {
		t.Fatalf("gradnja prazne letve s krivuljom: %v", err)
	}
	if k := odsjecciIzBaze(t, db, "vodograd"); len(k) != 1 {
		t.Errorf("krivulja prazne letve nije ušla u arhivu: %+v", k)
	}
	zapisiDatoteku(t, putKrivulja(koren, "dunav", "krivograd"),
		"vrijedi_od;vrijedi_do;od_cm;do_cm;oblik;p1;p2;p3;p4;izvor;napomena\n"+
			"2001-01-01;2010-12-31;-100;600;polinom;0,1;2,5;30;;DHMZ;izmišljena\n")
	if _, err := Izgradi(koren, baza, "krivograd", nil); err == nil || !strings.Contains(err.Error(), "nema nijednog niza") {
		t.Errorf("letva bez nizova koje nema na popisu ispražnjenih: %v", err)
	}
	// popis koji se ne da pročitati: letva nije prazna
	necitljiv := t.TempDir()
	if err := os.Mkdir(filepath.Join(necitljiv, datotekaIspraznjenih), 0o755); err != nil {
		t.Fatal(err)
	}
	if naPopisuIspraznjenih(necitljiv, "vodograd") || !naPopisuIspraznjenih(koren, "vodograd") {
		t.Error("popis ispražnjenih krivo pročitan")
	}
}

// Popis ispražnjenih koji se ne da pročitati: niz se ne isprazni, nego
// ostane kakav jest, a gradnja javi grešku i ne miče ništa.
func TestPopisIspraznjenihGreske(t *testing.T) {
	koren := t.TempDir()
	put := filepath.Join(koren, datotekaIspraznjenih)
	for _, c := range []struct{ ime, sadrzaj string }{
		{"glava", "letva;izvor\n"},
		{"redak", glavaIspraznjenih + "\nvodograd;cop-rucno;vodostaj;satni\n"},
		{"prazno", glavaIspraznjenih + "\nvodograd;;vodostaj;satni;2026-09-11T07:00:00Z\n"},
		{"vrijeme", glavaIspraznjenih + "\nvodograd;cop-rucno;vodostaj;satni;jučer\n"},
		{"windows", glavaIspraznjenih + "\r\nvodograd;cop-rucno;vodostaj;satni;2026-09-11T07:00:00Z\r\n"},
	} {
		if err := os.WriteFile(put, []byte(c.sadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
		popis, err := citajIspraznjene(koren)
		if dobar := c.ime == "windows"; dobar != (err == nil) || (dobar && len(popis) != 1) {
			t.Errorf("%s: %v %v", c.ime, popis, err)
		}
	}
	if err := os.Remove(put); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(put, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := citajIspraznjene(koren); err == nil {
		t.Error("popis koji je mapa pročitan je bez greške")
	}

	// popis je mapa, pa se ne da ni pročitati ni napisati
	kad := time.Date(2026, 9, 11, 7, 0, 0, 0, time.UTC)
	if _, err := Upisi(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []Redak{{Vrijeme: kad, Vrijednost: 555}}); err != nil {
		t.Fatal(err)
	}
	if err := MakniRetke(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []time.Time{kad}); err == nil {
		t.Error("niz je ispražnjen iako popis nije zapisan")
	}
	if puts, err := filepath.Glob(filepath.Join(koren, "dunav", "vodograd", "*cop-rucno*.csv")); err != nil || len(puts) != 1 {
		t.Errorf("niz bez upisa u popis nestao je iz stabla: %v %v", puts, err)
	}
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	novaArhiva(t, baza, false)
	if _, err := Izgradi(koren, baza, "vodograd", nil); err == nil || !strings.Contains(err.Error(), "popis ispražnjenih nizova") {
		t.Errorf("gradnja uz necitljiv popis: %v", err)
	}
}

// Niz bez čitljivog vremena gradnje miče se kao izgrađen prije pražnjenja;
// greška baze zaustavi micanje.
func TestMicanjeIspraznjenihBaza(t *testing.T) {
	koren := t.TempDir()
	n := ispraznjen{"vodograd", "cop-rucno", "vodostaj", "satni"}
	if err := zabiljeziIspraznjen(koren, n, time.Now()); err != nil {
		t.Fatal(err)
	}
	db := novaArhiva(t, filepath.Join(t.TempDir(), "arhiva.db"), false)
	if _, err := db.Exec(`INSERT INTO nizovi (sliv, letva, izvor, velicina, vrsta, osvjezeno) VALUES ('dunav', 'vodograd', 'cop-rucno', 'vodostaj', 'satni', '')`); err != nil {
		t.Fatal(err)
	}
	if m, err := makniIspraznjene(db, koren, nil, "", nil, &bytes.Buffer{}); err != nil || m != 1 {
		t.Errorf("niz bez vremena gradnje: %d %v", m, err)
	}
	if m, err := makniIspraznjene(db, koren, nil, "druga", nil, &bytes.Buffer{}); err != nil || m != 0 {
		t.Errorf("gradnja druge letve: %d %v", m, err)
	}
	if err := zabiljeziIspraznjen(koren, ispraznjen{"vodograd", "cop-dojava", "vodostaj", "satni"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, izvor := range []string{"cop-rucno", "cop-dojava"} {
		if _, err := db.Exec(`INSERT INTO nizovi (sliv, letva, izvor, velicina, vrsta, osvjezeno) VALUES ('dunav', 'vodograd', ?, 'vodostaj', 'satni', '')`, izvor); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`CREATE TRIGGER bez_brisanja BEFORE DELETE ON nizovi BEGIN SELECT RAISE(ABORT, 'ne'); END`); err != nil {
		t.Fatal(err)
	}
	if m, err := makniIspraznjene(db, koren, nil, "", nil, &bytes.Buffer{}); err == nil || m != 0 {
		t.Errorf("brisanje koje baza odbije: %d %v", m, err)
	}
	if _, err := db.Exec(`DROP TABLE nizovi`); err != nil {
		t.Fatal(err)
	}
	if _, err := makniIspraznjene(db, koren, nil, "", nil, &bytes.Buffer{}); err == nil {
		t.Error("micanje bez tablice nizova prošlo je bez greške")
	}
}

// Nalaz ponovnog pregleda #1113: niz koji je ispražnjen, a prije gradnje
// opet dobio datoteku (ručno je upisano iznova), gradnja ne miče iz arhive i
// ne stavlja na popis maknutih; ostaje s novom vrijednošću.
func TestIspraznjeniNizSDatotekomOstaje(t *testing.T) {
	koren, baza := t.TempDir(), filepath.Join(t.TempDir(), "arhiva.db")
	db := novaArhiva(t, baza, true)
	kad := time.Date(2026, 9, 11, 7, 0, 0, 0, time.UTC)
	if _, err := Upisi(koren, "dunav", "vodograd", "letva-hv", "vodostaj", "satni",
		[]Redak{{Vrijeme: kad.Add(time.Hour), Vrijednost: 124}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Upisi(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []Redak{{Vrijeme: kad, Vrijednost: 555}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "vodograd", nil); err != nil {
		t.Fatal(err)
	}
	if err := MakniRetke(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []time.Time{kad}); err != nil {
		t.Fatal(err)
	}
	if _, err := Upisi(koren, "dunav", "vodograd", "cop-rucno", "vodostaj", "satni", []Redak{{Vrijeme: kad, Vrijednost: 212}}); err != nil {
		t.Fatal(err)
	}
	var ispis bytes.Buffer
	if _, err := Izgradi(koren, baza, "vodograd", &ispis); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ispis.String(), "maknuo zadnju vrijednost") {
		t.Errorf("niz s datotekom maknut je kao ispražnjen:\n%s", ispis.String())
	}
	var maknuta int
	if err := db.QueryRow(`SELECT count(*) FROM maknute_skupine WHERE letva = 'vodograd' AND izvor = 'cop-rucno'`).Scan(&maknuta); err != nil || maknuta != 0 {
		t.Errorf("niz s datotekom na popisu maknutih: %d %v", maknuta, err)
	}
	if !nizUArhivi(t, baza, "cop-rucno") {
		t.Error("niz s novom vrijednošću nije u arhivi")
	}
}
