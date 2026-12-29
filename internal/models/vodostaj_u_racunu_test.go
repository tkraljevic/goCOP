package models

import (
	"database/sql"
	"testing"
)

// Vodostaj ide u račun po pravilu lanca: automatsko i uvezeno uvijek, ručno
// samo s pouzdanom kvalitetom i vrstom bilješke i s brojem koji može biti
// vodostaj. Stadij uz to uzima vodu preko letve pouzdane kvalitete, a letvu
// na suhom ne. Očitanje bez vodostaja nije ni u računu ni izvan njega.
func TestVodostajURacunuIZaStadij(t *testing.T) {
	for _, c := range slucajeviStadija() {
		if g := c.r.VodostajURacunu(); g != c.racun {
			t.Errorf("%s: u računu %v, želim %v", c.ime, g, c.racun)
		}
		if g := c.r.VodostajZaStadij(); g != c.stadij {
			t.Errorf("%s: za stadij %v, želim %v", c.ime, g, c.stadij)
		}
		if g := c.r.VodostajIzvanStadija(); g == c.stadij {
			t.Errorf("%s: izvan stadija %v", c.ime, g)
		}
		if g := c.r.VrstaIzvanRacuna(); g != c.vrsta {
			t.Errorf("%s: vrsta %q, želim %q", c.ime, g, c.vrsta)
		}
	}
	bez := Reading{Source: ReadingSourceManual, VrstaBiljeske: BiljeskaIznad}
	if bez.VodostajURacunu() || bez.VodostajZaStadij() || bez.VodostajIzvanStadija() || bez.VrstaIzvanRacuna() != "" {
		t.Error("očitanje bez vodostaja je u računu ili izvan njega")
	}
}

type slucajStadija struct {
	ime           string
	r             Reading
	racun, stadij bool
	vrsta         string
}

func slucajeviStadija() []slucajStadija {
	cm, nemoguc := 300, NajvisiMoguciVodostaj
	rucno := func(vrsta, kvaliteta string, v *int) Reading {
		return Reading{Source: ReadingSourceManual, LevelCm: v, VrstaBiljeske: vrsta, Quality: kvaliteta}
	}
	return []slucajStadija{
		{"ručno", rucno("", "", &cm), true, true, ""},
		{"ručno, vrh", rucno(BiljeskaVrh, QualityMeasured, &cm), true, true, ""},
		{"ručno, nepouzdano", rucno(BiljeskaNepouzdano, "", &cm), false, false, "nepouzdano očitanje"},
		{"ručno, procjena", rucno(BiljeskaProcjena, "", &cm), false, false, "procjena, nije očitano"},
		{"ručno, voda preko letve", rucno(BiljeskaIznad, "", &cm), false, true, "voda preko letve"},
		{"ručno, voda preko letve, izmjereno", rucno(BiljeskaIznad, QualityMeasured, &cm), false, true, "voda preko letve"},
		{"ručno, voda preko letve, sumnjivo", rucno(BiljeskaIznad, QualityUncertain, &cm), false, false, "voda preko letve"},
		{"ručno, voda preko letve, nemoguć broj", rucno(BiljeskaIznad, "", &nemoguc), false, false, "voda preko letve"},
		{"ručno, letva na suhom", rucno(BiljeskaIspod, "", &cm), false, false, "letva na suhom"},
		{"ručno, sumnjivo", rucno("", QualityUncertain, &cm), false, false, ""},
		{"ručno, nemoguć broj", rucno("", "", &nemoguc), false, false, ""},
		{"automatsko uz vrstu", Reading{Source: ReadingSourceAutomatic, LevelCm: &cm, VrstaBiljeske: BiljeskaNepouzdano}, true, true, ""},
		{"uvezeno", Reading{Source: ReadingSourceImport, LevelCm: &cm}, true, true, ""},
	}
}

// Uvjet SQL-a za stadij propušta isto što i VodostajZaStadij.
func TestUvjetVodostajaZaStadijKaoUGou(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE readings (id INTEGER PRIMARY KEY, level_cm INTEGER,
		quality TEXT NOT NULL DEFAULT '', vrsta_biljeske TEXT NOT NULL DEFAULT '', source TEXT NOT NULL,
		kota_cm INTEGER, kota_vrijedi INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	slucajevi := slucajeviStadija()
	for i, c := range slucajevi {
		if _, err := db.Exec(`INSERT INTO readings (id, level_cm, quality, vrsta_biljeske, source) VALUES (?, ?, ?, ?, ?)`,
			i, *c.r.LevelCm, c.r.Quality, c.r.VrstaBiljeske, c.r.Source); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range slucajevi {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM readings o WHERE o.id = ? AND level_cm IS NOT NULL AND `+UvjetVodostajaZaStadij("o"), i).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if (n == 1) != c.stadij {
			t.Errorf("%s: SQL propušta %v, želim %v", c.ime, n == 1, c.stadij)
		}
	}
}

// S5: pravila u Go-u i u SQL-u slažu se za svaku vrstu bilješke, kvalitetu,
// izvor i vodostaj, i za vrstu ili kvalitetu iz novijeg programa.
func TestPravilaUGoUiSQLuJednaka(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE readings (id INTEGER PRIMARY KEY, level_cm INTEGER,
		quality TEXT NOT NULL DEFAULT '', vrsta_biljeske TEXT NOT NULL DEFAULT '', source TEXT NOT NULL,
		kota_cm INTEGER, kota_vrijedi INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	vrste := []string{"", "NOVA_VRSTA"}
	for _, v := range VrsteBiljeske {
		vrste = append(vrste, v.Vrsta)
	}
	kvalitete := []string{"", QualityMeasured, QualityReconstructed, QualityUncertain, "NOVA_KVALITETA"}
	cm := []int{NajniziMoguciVodostaj, NajniziMoguciVodostaj + 1, 300, NajvisiMoguciVodostaj - 1, NajvisiMoguciVodostaj}
	var ocitanja []Reading
	for _, izvor := range ReadingSources {
		for _, v := range vrste {
			for _, k := range kvalitete {
				for _, c := range cm {
					ocitanja = append(ocitanja, Reading{Source: izvor, VrstaBiljeske: v, Quality: k, LevelCm: &c})
				}
				// kota bez kote nule, na letvi koja je vodi i na onoj koja je
				// ne vodi, i kota preračunata na letvu
				kota, naLetvi := 21638, 638
				ocitanja = append(ocitanja, Reading{Source: izvor, VrstaBiljeske: v, Quality: k, LevelCm: &kota, KotaCm: &kota, KotaVrijedi: true},
					Reading{Source: izvor, VrstaBiljeske: v, Quality: k, LevelCm: &kota, KotaCm: &kota},
					Reading{Source: izvor, VrstaBiljeske: v, Quality: k, LevelCm: &naLetvi, KotaCm: &kota})
			}
		}
	}
	for i, r := range ocitanja {
		if _, err := db.Exec(`INSERT INTO readings (id, level_cm, quality, vrsta_biljeske, source, kota_cm, kota_vrijedi) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			i, *r.LevelCm, r.Quality, r.VrstaBiljeske, r.Source, r.KotaCm, r.KotaVrijedi); err != nil {
			t.Fatal(err)
		}
	}
	prolazi := func(uvjet string, i int) bool {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM readings o WHERE o.id = ? AND `+uvjet, i).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	for i, r := range ocitanja {
		if g, s := r.VodostajURacunu(), prolazi(UvjetRucnogZaRacun("o"), i); g != s {
			t.Errorf("u računu %s %q %q %d: Go %v, SQL %v", r.Source, r.VrstaBiljeske, r.Quality, *r.LevelCm, g, s)
		}
		if g, s := r.VodostajZaStadij(), prolazi(UvjetVodostajaZaStadij("o"), i); g != s {
			t.Errorf("za stadij %s %q %q %d: Go %v, SQL %v", r.Source, r.VrstaBiljeske, r.Quality, *r.LevelCm, g, s)
		}
	}
}
