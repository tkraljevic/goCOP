package novilanac

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

func praznePrognoze(t *testing.T) *sql.DB {
	t.Helper()
	db, err := prognoza.Otvori(filepath.Join(t.TempDir(), "prognoze.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// danUsporedbe je izmišljeni dan bez pomaka sata.
var danUsporedbe = time.Date(2020, 3, 10, 0, 0, 0, 0, models.Zagreb)

// prognozeZaUsporedbu: Donja je cijelo vrijeme na 200 cm. Nova prognoza uvijek
// griješi 4 cm, a stara 12 cm, na satnoj i na dnevnoj. Pojas stare ne doseže
// izmjereno prvih 10 sati, a pojas nove prvih 48; 50. sat nove pojasa nema.
// Izdanja su u 7 h na dan usporedbe i dva dana prije. Elektrana ima samo protok.
func prognozeZaUsporedbu(t *testing.T) (proba, prognoze *sql.DB, citac *probnaOcitanja) {
	t.Helper()
	proba, prognoze = probnaBaza(t), praznePrognoze(t)
	citac = &probnaOcitanja{vodostaj: map[string]map[int64]float64{"donja": {}}}
	jutro := danUsporedbe.Unix()/3600 + 7
	for h := int64(-40); h < 200; h++ {
		citac.vodostaj["donja"][jutro+h] = 200
	}
	for _, izdano := range []int64{jutro - 48, jutro} {
		izvrsi(t, proba, `INSERT INTO izdanja VALUES (?, 0, '', '', '', '', 0, '')`, izdano)
		izvrsi(t, proba, `INSERT INTO letve VALUES (?, 'donja', 0, '', NULL, 0, '', ''), (?, 'elektrana', 0, '', NULL, 0, 'nema mjerenja', '')`, izdano, izdano)
		izvrsi(t, prognoze, `INSERT INTO izdanja (izdano, verzija, nastalo) VALUES (?, 1, 0), (?, 2, 0)`, izdano, izdano)
		for d := range int64(145) {
			var dolje, gore any = 2000, 199.0
			switch {
			case d == 50:
				dolje = nil
			case d <= 48:
				dolje = 2001
			}
			if d > 10 {
				gore = 200.0
			}
			izvrsi(t, proba, `INSERT INTO vrijednosti (izdano, letva, doseg, vodostaj_mm, dolje_mm, gore_mm, protok, izvor) VALUES (?, 'donja', ?, 2040, ?, 2080, NULL, ''), (?, 'elektrana', ?, NULL, NULL, NULL, 100, '')`, izdano, d, dolje, izdano, d)
			izvrsi(t, prognoze, `INSERT INTO izdane (letva, velicina, izdano, ciljni, vrijednost, dolje, gore, model) VALUES ('donja', 'vodostaj', ?, ?, 188, 176, ?, ''), ('donja', 'protok', ?, ?, 1, 0, 0, '')`, izdano, izdano+d, gore, izdano, izdano+d)
		}
		for d := range int64(7) {
			izvrsi(t, prognoze, `INSERT INTO dnevne (letva, izdano, dan, ciljni, vrijednost, dolje, gore, model) VALUES ('donja', ?, ?, ?, 212, 0, 0, '')`, izdano, d, izdano+24*d)
		}
	}
	return proba, prognoze, citac
}

func TestUsporedbaStareINovePrognoze(t *testing.T) {
	proba, prognoze, citac := prognozeZaUsporedbu(t)
	delete(citac.vodostaj["donja"], danUsporedbe.Unix()/3600+20) // sat bez mjerenja se preskače
	for range 2 {                                                // ponovljena usporedba zamijeni prvu
		if ima, err := usporediDan(context.Background(), proba, prognoze, citac, danUsporedbe.Add(13*time.Hour)); err != nil || !ima {
			t.Fatal(ima, err)
		}
	}
	p, err := ProcitajPregled(context.Background(), proba, prognoze, "2020-03-10", "2020-03-10", true)
	if err != nil {
		t.Fatal(err)
	}
	// Izdanje od 7 h istog dana pokriva 16 sati, a ono od prije dva dana 41. do 64.
	// sat, dakle 8 sati 2. dana i 16 sati 3. dana.
	treba := []string{
		"dana 1; izdanja nove prognoze 1, stare 1; nepotpunih prognoza letve 1; u pojas treba pasti oko 70 % izmjerenog",
		"preskočenih izdanja nove prognoze nema",
		"satna prognoza, 1. dan: promašaj stare 12,0 cm, nove 4,0 cm; do 10 cm stara 0 %, nova 100 %; u pojasu stara 33 %, nova 0 % (usporedbi 15)",
		"satna prognoza, 2. dan: promašaj stare 12,0 cm, nove 4,0 cm; do 10 cm stara 0 %, nova 100 %; u pojasu stara 100 %, nova 0 % (usporedbi 8)",
		"satna prognoza, 3. dan: promašaj stare 12,0 cm, nove 4,0 cm; do 20 cm stara 100 %, nova 100 %; u pojasu stara 100 %, nova 100 % (usporedbi 15, s pojasom 14)",
		"dnevna prognoza, 2. dan: promašaj stare 12,0 cm, nove 4,0 cm; do 10 cm stara 0 %, nova 100 % (usporedbi 1)",
		"donja, satna prognoza, 1. dan: promašaj stare 12,0 cm, nove 4,0 cm; do 10 cm stara 0 %, nova 100 %; u pojasu stara 33 %, nova 0 % (usporedbi 15)",
	}
	if imam := p.Tekst(); len(imam) != 10 || !slices.Equal(imam[:7], treba) {
		t.Errorf("pregled:\n%s", strings.Join(imam, "\n"))
	}
	if p, err := ProcitajPregled(context.Background(), proba, nil, "2020-03-11", "2020-04-01", false); err != nil || !slices.Equal(p.Tekst(), []string{"nema usporedbe ni za jedan dan", "preskočenih izdanja nove prognoze nema"}) {
		t.Errorf("drugi dani: %v, %v", p, err)
	}
}

func TestPrognozaIzvanIzracunatihSati(t *testing.T) {
	nova := []prognozirano{{1, 0, 2}, {5, 3, 6}}
	if p := uDosegu(nova, 1); p != nova[1] {
		t.Errorf("sat 1: %v", p)
	}
	for _, doseg := range []int{-1, 2} {
		var z Zbroj
		if z.dodaj(nova[0], uDosegu(nova, doseg), 1, 10); z != (Zbroj{}) {
			t.Errorf("sat %d nije izračunat, a uspoređen je: %+v", doseg, z)
		}
	}
}

func TestDopusteno(t *testing.T) {
	for dan, treba := range []float64{1: 10, 2: 10, 3: 20, 4: 20, 5: 30, 6: 30} {
		if dan > 0 && Dopusteno(dan) != treba {
			t.Errorf("%d. dan: %v cm, a treba %v", dan, Dopusteno(dan), treba)
		}
	}
}

func TestUsporedbaSamoOnogaStoDanNemaJos(t *testing.T) {
	dnevnik := uhvatiDnevnik(t)
	proba, prognoze, citac := prognozeZaUsporedbu(t)
	izvrsi(t, proba, `INSERT INTO usporedeni_dani VALUES ('2020-03-10', 9, 9, 9)`)
	p := &Proba{prognoze: prognoze, citac: citac}
	for _, x := range []struct {
		sada  time.Time
		dana  string
		zapis int
	}{
		{time.Date(2020, 3, 12, 7, 59, 0, 0, models.Zagreb), "3 2020-03-08 2020-03-10", 1}, // prije 8 h jučer još nije gotovo
		{time.Date(2020, 3, 12, 8, 0, 0, 0, models.Zagreb), "4 2020-03-08 2020-03-11", 1},
		{time.Date(2020, 3, 12, 9, 0, 0, 0, models.Zagreb), "4 2020-03-08 2020-03-11", 1},
	} {
		if err := p.dnevniPoslovi(context.Background(), proba, x.sada); err != nil {
			t.Fatal(err)
		}
		provjeriRed(t, proba, x.dana, `SELECT count(*), min(dan), max(dan) FROM usporedeni_dani`)
	}
	provjeriRed(t, proba, "9", `SELECT izdanja FROM usporedeni_dani WHERE dan = '2020-03-10'`)
	if z := dnevnik.String(); strings.Count(z, "usporedba za 2020-03-11: dana 1;") != 1 || strings.Contains(z, "2020-03-10") {
		t.Errorf("dnevnik: %s", z)
	}
}

func TestUsporedbaJavljaGreske(t *testing.T) {
	danas := danUsporedbe.AddDate(0, 0, 1)
	for ime, pokvari := range map[string]func(proba, prognoze *sql.DB, citac *probnaOcitanja){
		"popis dana":     func(b, _ *sql.DB, _ *probnaOcitanja) { izvrsi(t, b, `DROP TABLE usporedeni_dani`) },
		"nova izdanja":   func(b, _ *sql.DB, _ *probnaOcitanja) { izvrsi(t, b, `DROP TABLE izdanja`) },
		"nova prognoza":  func(b, _ *sql.DB, _ *probnaOcitanja) { izvrsi(t, b, `DROP TABLE vrijednosti`) },
		"očitanja":       func(_, _ *sql.DB, c *probnaOcitanja) { c.greska = errors.New("baza je zauzeta") },
		"stara satna":    func(_, b *sql.DB, _ *probnaOcitanja) { izvrsi(t, b, `DROP TABLE izdane`) },
		"stara dnevna":   func(_, b *sql.DB, _ *probnaOcitanja) { izvrsi(t, b, `DROP TABLE dnevne`) },
		"stara izdanja":  func(_, b *sql.DB, _ *probnaOcitanja) { izvrsi(t, b, `DROP TABLE izdanja`) },
		"zapis ishoda":   func(b, _ *sql.DB, _ *probnaOcitanja) { izvrsi(t, b, `DROP TABLE usporedba`) },
		"zatvorena baza": func(b, _ *sql.DB, _ *probnaOcitanja) { b.Close() },
	} {
		proba, prognoze, citac := prognozeZaUsporedbu(t)
		pokvari(proba, prognoze, citac)
		if err := usporediProtekle(context.Background(), proba, prognoze, citac, danas); err == nil {
			t.Errorf("%s: greška nije javljena", ime)
		}
	}
	proba, prognoze, citac := prognozeZaUsporedbu(t)
	izvrsi(t, prognoze, `DROP TABLE izdane`)
	p := &Proba{prognoze: prognoze, citac: citac}
	if err := p.dnevniPoslovi(context.Background(), proba, danas.Add(9*time.Hour)); err == nil || p.odradjeno != "" {
		t.Errorf("nedovršeni poslovi su upisani kao odrađeni (%v)", err)
	}
	izvrsi(t, proba, `DROP TABLE usporedba`)
	izvrsi(t, proba, `INSERT INTO usporedeni_dani VALUES ('2020-03-10', 9, 9, 9)`)
	for _, dani := range [][2]string{{"2020-03-10", "2020-03-10"}, {"jučer", "2020-03-10"}, {"2020-03-10", "danas"}} {
		if _, err := ProcitajPregled(context.Background(), proba, nil, dani[0], dani[1], false); err == nil {
			t.Errorf("greška čitanja pregleda za %v nije javljena", dani)
		}
	}
}
