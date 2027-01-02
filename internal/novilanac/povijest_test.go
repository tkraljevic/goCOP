package novilanac

import (
	"context"
	"database/sql"
	"math"
	"os"
	"testing"
	"time"

	"gocop/internal/odziv"
	"gocop/internal/prognoza"
)

func TestArhivaSeCitaPonovnoTekKadSePromijeni(t *testing.T) {
	db := probnaArhiva(t)
	a := arhiva{db: db}
	od := int64(satProbe - 1000)
	procitaj := func() *letvaArhive {
		t.Helper()
		a.provjeri(od)
		l, err := a.letva(context.Background(), "gornja", true)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	prva := procitaj()
	if procitaj() != prva {
		t.Error("nepromijenjena arhiva je čitana ponovno")
	}
	if len(prva.vodostaj) != 1000+49 || prva.vodostaj[0] != 200 || len(prva.protok) != len(prva.vodostaj) || !math.IsNaN(prva.protok[0]) {
		t.Errorf("vodostaja %d, protoka %d", len(prva.vodostaj), len(prva.protok))
	}
	izvrsi(t, db, `UPDATE spoj SET vrijednost = 210 WHERE letva = 'gornja'`)
	kasnijeIzmijenjena(t, db)
	if l := procitaj(); l == prva || l.vodostaj[0] != 210 {
		t.Error("promijenjena arhiva nije pročitana ponovno")
	}
	od -= 24
	if l := procitaj(); len(l.vodostaj) != 1024+49 {
		t.Errorf("dulja povijest ima %d sati", len(l.vodostaj))
	}
}

// kasnijeIzmijenjena pomakne vrijeme izmjene datoteke, da ne ovisi o tome koliko
// ga točno disk bilježi.
func kasnijeIzmijenjena(t *testing.T, db *sql.DB) {
	t.Helper()
	var put string
	if err := db.QueryRow(`SELECT file FROM pragma_database_list`).Scan(&put); err != nil {
		t.Fatal(err)
	}
	poslije := time.Now().Add(time.Minute)
	if err := os.Chtimes(put, poslije, poslije); err != nil {
		t.Fatal(err)
	}
}

func TestPocetakPovijesti(t *testing.T) {
	d := &Datoteke{Mapa: mapaParametara(t)}
	p, err := d.Ucitaj()
	if err != nil {
		t.Fatal(err)
	}
	for sat, treba := range map[int64]string{satProbe: "1998-01-01", satProbe + 60*24: "1999-01-01"} {
		if g := time.Unix(pocetakPovijesti(sat, p)*3600, 0).UTC().Format(time.DateOnly); g != treba {
			t.Errorf("povijest počinje %s, a treba %s", g, treba)
		}
	}
}

func TestTloProduljujePovijest(t *testing.T) {
	mapa := t.TempDir()
	lanac := lanacProbe()
	lanac.Tlo = []odziv.Tlo{{Niz: "kisa_X", Kapacitet: 100, Od: "1997-10-01", Zaliha: 50, Isparavanje: jednaka(1, 366, 1)[0]}}
	lanac.Vrhovi[0].Satni.Znacajke[0].Tlo = &odziv.TloZnacajke{Niz: "kisa_X"}
	zapisiParametre(t, mapa, "lanac", lanac)
	zapisiParametre(t, mapa, "zamjena", zamjeneProbe())
	p, err := (&Datoteke{Mapa: mapa}).Ucitaj()
	if err != nil {
		t.Fatal(err)
	}
	if g := time.Unix(pocetakPovijesti(satProbe, p)*3600, 0).UTC().Format(time.DateOnly); g != "1997-10-01" {
		t.Errorf("povijest počinje %s", g)
	}
}

func TestSpojiArhivuIOcitanja(t *testing.T) {
	// Sati 0–5 su iz arhive, granica je u 3. satu, a izdanje u 6.
	y := spoji([]float64{1, 2, 3, 4, 5, 6}, map[int64]float64{2: 20, 3: 30, 5: 50, 7: 70}, 0, 3, 6)
	for i, treba := range []float64{1, 2, 3, 30, math.NaN(), 50, math.NaN()} {
		blizu(t, "sat", y[i], treba, 0)
	}
	if len(y) != 7 {
		t.Errorf("niz ima %d sati", len(y))
	}
	for i, treba := range []float64{math.NaN(), 5, math.NaN()} {
		blizu(t, "protok", bezNule([]float64{0, 5, -1})[i], treba, 0)
	}
}

// Protok elektrane već sadrži i ono što ide preko brane, pa se preljev ne smije
// pribrojiti ni kad ga arhiva i očitanja imaju.
func TestPreljevSeNePribraja(t *testing.T) {
	a := arhiva{db: probnaArhiva(t)}
	izvrsi(t, a.db, `INSERT INTO spoj VALUES ('elektrana', 'protok', 'satni', ?1, 900), ('brana-elektrana', 'protok', 'satni', ?1, 400)`, (satProbe-1000)*3600)
	a.provjeri(satProbe - 1000)
	o := &probnaOcitanja{protok: map[string]map[int64]float64{"elektrana": {satProbe: 800}, "brana-elektrana": {satProbe: 300}}}
	p := &Parametri{nizovi: []niz{{ime: "elektrana", letva: "elektrana", protok: true}}, letve: map[string]bool{"elektrana": true, "brana-elektrana": true}}
	n, err := a.nizovi(context.Background(), o, p, satProbe)
	if err != nil {
		t.Fatal(err)
	}
	y := n["elektrana"]
	blizu(t, "protok iz arhive", y[0], 900, 0)
	blizu(t, "protok iz očitanja", y[len(y)-1], 800, 0)
}

func TestProtociIzArhive(t *testing.T) {
	db := probnaArhiva(t)
	izvrsi(t, db, `INSERT INTO spoj VALUES ('srednja', 'protok', 'satni', ?, 77)`, (satProbe-2)*3600)
	izvrsi(t, db, `DELETE FROM spoj WHERE letva = 'srednja' AND vrijeme = ?`, (satProbe-4)*3600)
	a := arhiva{db: db}
	a.provjeri(satProbe - 5)
	l, err := a.letva(context.Background(), "srednja", true)
	if err != nil {
		t.Fatal(err)
	}
	for i, treba := range []float64{300, math.NaN(), 300, 77, 300} { // 200 cm je po krivulji 300 m³/s
		blizu(t, "protok", l.protok[i], treba, 1e-9)
	}
}

func TestSnijegCekaToplijiDan(t *testing.T) {
	dani := map[int64]prognoza.DanOborine{
		1: {Oborina: 10, Snijeg: 8, Temperatura: -1, ImaSnijega: true},
		2: {Oborina: 5, Temperatura: 1},                   // temperature nema: sve je kiša, a zaliha čeka
		4: {Oborina: 1, Temperatura: 2, ImaSnijega: true}, // topi se 6 mm
		5: {Oborina: 0, Temperatura: 9, ImaSnijega: true}, // ostala su 2 mm
	}
	ulaz, ukupno, bezT := provediSnijeg(dani, 1, 5)
	for d, treba := range map[int64][3]float64{1: {2, 10, 0}, 2: {5, 5, 1}, 4: {7, 1, 0}, 5: {2, 0, 0}} {
		blizu(t, "ulaz", ulaz[d], treba[0], 1e-9)
		blizu(t, "ukupno", ukupno[d], treba[1], 1e-9)
		blizu(t, "bez temperature", bezT[d], treba[2], 0)
	}
	if _, ima := ulaz[3]; ima {
		t.Error("dan bez podatka mora ostati prazan")
	}
}
