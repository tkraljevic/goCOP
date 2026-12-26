package repository

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// arhivaSVrhom slaže malenu arhivu: spojeni niz koji na kulminaciji stoji
// ravan, i izvorne nizove koji o istom satu govore svaki svoje.
func arhivaSVrhom(t *testing.T, dojave map[string][]float64, spojni []float64) *ArhivaRepository {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`
		CREATE TABLE nizovi (id INTEGER PRIMARY KEY, sliv TEXT NOT NULL DEFAULT 'dunav',
			letva TEXT NOT NULL, izvor TEXT NOT NULL, velicina TEXT NOT NULL, vrsta TEXT NOT NULL);
		CREATE TABLE ocitanja (niz INTEGER NOT NULL, vrijeme INTEGER NOT NULL,
			vrijednost REAL NOT NULL, PRIMARY KEY (niz, vrijeme)) WITHOUT ROWID;
		CREATE TABLE spoj (letva TEXT NOT NULL, velicina TEXT NOT NULL, korak TEXT NOT NULL,
			vrijeme INTEGER NOT NULL, vrijednost REAL NOT NULL, izvor TEXT NOT NULL,
			vrsta TEXT NOT NULL DEFAULT 'trenutna', tocnost REAL NOT NULL DEFAULT 0,
			PRIMARY KEY (letva, velicina, korak, vrijeme)) WITHOUT ROWID;`); err != nil {
		t.Fatal(err)
	}
	pocetak := time.Date(2019, 4, 9, 0, 0, 0, 0, time.UTC).Unix()
	for i, v := range spojni {
		if _, err := db.Exec(`INSERT INTO spoj (letva,velicina,korak,vrijeme,vrijednost,izvor)
			VALUES ('primjer','vodostaj','satni',?,?,'his2000')`, pocetak+int64(i)*3600, v); err != nil {
			t.Fatal(err)
		}
	}
	niz := 0
	for izvor, v := range dojave {
		niz++
		if _, err := db.Exec(`INSERT INTO nizovi (id,letva,izvor,velicina,vrsta)
			VALUES (?,'primjer',?,'vodostaj','satni')`, niz, izvor); err != nil {
			t.Fatal(err)
		}
		for i, x := range v {
			if _, err := db.Exec(`INSERT INTO ocitanja (niz,vrijeme,vrijednost) VALUES (?,?,?)`,
				niz, pocetak+int64(i)*3600, x); err != nil {
				t.Fatal(err)
			}
		}
	}
	return &ArhivaRepository{db: db}
}

// Ono zbog čega je sve i nastalo: dojava jedne letve drži vrh osam sati, dok
// ovjereni niz kroz cijelu kulminaciju stoji niže i ravno.
func TestVisiVrhNadeZagladenuKulminaciju(t *testing.T) {
	r := arhivaSVrhom(t,
		map[string][]float64{"letva-hv": {642, 645, 649, 652, 654, 651, 647, 644}},
		[]float64{636, 637, 639, 640, 640, 640, 639, 638})
	v := r.visiVrh(context.Background(), "primjer", "vodostaj", "2019-04-09", 640)
	if v == nil {
		t.Fatal("zaglađena kulminacija nije nađena")
	}
	if v.Vrijednost != 654 || v.Izvor != "letva-hv" || v.Sati != 8 {
		t.Errorf("očekivano 654 cm iz letva-hv kroz 8 sati, dobiveno %+v", v)
	}
	// niz počinje u ponoć UTC-a, pa je peti sat 4 h UTC, a 6 h po našem
	if v.Kad != "2019-04-09 06:00" {
		t.Errorf("vrh je bio u 6 h po našem vremenu, a javljeno je %q", v.Kad)
	}
}

// Uređaj koji pokazuje previše nije vrh: u satima u kojima spoj drži
// vodostaj ispravljen po ručnom očitanju njegova se viša vrijednost ne gleda.
func TestVisiVrhNeGledaIspravljeneSate(t *testing.T) {
	r := arhivaSVrhom(t,
		map[string][]float64{"hv-uzivo": {642, 645, 649, 652, 654, 651, 647, 644}},
		[]float64{636, 637, 639, 640, 640, 640, 639, 638})
	if _, err := r.db.Exec(`UPDATE spoj SET izvor = 'hv-uzivo-ispravljeno'`); err != nil {
		t.Fatal(err)
	}
	if v := r.visiVrh(context.Background(), "primjer", "vodostaj", "2019-04-09", 640); v != nil {
		t.Errorf("neispravljena vrijednost uređaja javljena je kao vrh: %+v", v)
	}
}

// Kratak skok jednog mjerila: dva sata iznad, susjedni sati ga ne
// potvrđuju. To je šum mjerila i ne smije podići rekord.
func TestVisiVrhOdbijaKratakSkok(t *testing.T) {
	r := arhivaSVrhom(t,
		map[string][]float64{"letva-dhmz": {631, 643, 646, 636, 634, 635, 633, 632}},
		[]float64{630, 631, 632, 633, 633, 634, 633, 632})
	if v := r.visiVrh(context.Background(), "primjer", "vodostaj", "2019-04-09", 640); v != nil {
		t.Errorf("dvosatni skok nije kulminacija, a prihvaćen je: %+v", v)
	}
}

// Zimi se dojava zna popeti više od metra iznad ovjerenog niza koji stoji oko
// nule. Zaleđeno mjerilo, ne voda — i drži se satima, pa ga trajanje samo ne
// odbija. Odbija ga udaljenost od spojenog niza.
func TestVisiVrhOdbijaZaledenoMjerilo(t *testing.T) {
	r := arhivaSVrhom(t,
		map[string][]float64{"letva-dhmz": {982, 1004, 1031, 1059, 1086, 1102, 1117, 1117}},
		[]float64{1, 0, 0, -2, -3, -1, 0, 1})
	if v := r.visiVrh(context.Background(), "primjer", "vodostaj", "2019-04-09", 640); v != nil {
		t.Errorf("kvar mjerila prihvaćen kao vrh: %+v", v)
	}
}

// Kad se dojave slažu sa spojenim nizom, nema što javiti — a to je pravilo,
// ne iznimka: osam od devet letava u arhivi nema nijedan takav vrh.
func TestVisiVrhSutiKadSeIzvoriSlazu(t *testing.T) {
	r := arhivaSVrhom(t,
		map[string][]float64{"letva-hv": {634, 636, 638, 640, 640, 639, 637, 635}},
		[]float64{634, 636, 638, 640, 640, 639, 637, 635})
	if v := r.visiVrh(context.Background(), "primjer", "vodostaj", "2019-04-09", 640); v != nil {
		t.Errorf("nema višeg vrha, a javljen je %+v", v)
	}
}

// Prekid u nizu prekida i kulminaciju: tri sata s rupom u sredini nisu tri
// sata zaredom.
func TestVisiVrhNePremoscujeRupu(t *testing.T) {
	r := arhivaSVrhom(t, map[string][]float64{"letva-hv": {646, 649, 651, 648}},
		[]float64{637, 639, 640, 638})
	// izbaci srednji sat iz dojave: ostaju dva odsječka po dva sata
	rupa := time.Date(2019, 4, 9, 1, 0, 0, 0, time.UTC).Unix()
	if _, err := r.db.Exec(`DELETE FROM ocitanja WHERE vrijeme=?`, rupa); err != nil {
		t.Fatal(err)
	}
	if v := r.visiVrh(context.Background(), "primjer", "vodostaj", "2019-04-09", 640); v != nil {
		t.Errorf("rupa u nizu premoštena: %+v", v)
	}
}

// Niz kvarova ne daje viši vrh: u njemu su vrijednosti mjernog uređaja u
// kvaru, i kad su blizu spojenog niza. Nalaz pregleda #1117.
func TestVisiVrhBezNizaKvarova(t *testing.T) {
	r := arhivaSVrhom(t,
		map[string][]float64{"letva-hv-kvar": {642, 645, 649, 652, 654, 651, 647, 644}},
		[]float64{636, 637, 639, 640, 640, 640, 639, 638})
	if v := r.visiVrh(context.Background(), "primjer", "vodostaj", "2019-04-09", 640); v != nil {
		t.Errorf("niz kvarova dao je viši vrh: %+v", v)
	}
}
