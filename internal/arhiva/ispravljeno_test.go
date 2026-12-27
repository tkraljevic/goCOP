package arhiva

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Svi vodostaji u ovim provjerama su izmišljeni.

func satU(m time.Month, d int) time.Time { return time.Date(2026, m, d, 10, 0, 0, 0, time.UTC) }

// uRazdoblju je uvjet prepisa za sate od od do do.
func uRazdoblju(od, do time.Time) func(time.Time) bool {
	return func(t time.Time) bool { return !t.Before(od) && t.Before(do) }
}

func ispravljeniUStablu(t *testing.T, koren, izvor string) map[time.Time]float64 {
	t.Helper()
	r, err := PostojeciRedci(koren, "dunav", "proba", izvor, "vodostaj", "satni")
	if err != nil {
		t.Fatal(err)
	}
	out := map[time.Time]float64{}
	for _, x := range r {
		out[x.Vrijeme.UTC()] = x.Vrijednost
	}
	return out
}

// Prepis mijenja samo zadane sate, ovdje razdoblje: redak izvan njega ostaje,
// redak u njemu dobije novu vrijednost ili nestane, a ono što je zadano izvan
// razdoblja se ne upisuje. Niz bez ijednog retka nestane iz stabla.
func TestPrepisiSate(t *testing.T) {
	koren := t.TempDir()
	izvor := Ispravljeni("hv-uzivo")
	if _, err := Upisi(koren, "dunav", "proba", izvor, "vodostaj", "satni", []Redak{
		{Vrijeme: satU(11, 1), Vrijednost: 100}, {Vrijeme: satU(11, 20), Vrijednost: 200},
		{Vrijeme: satU(11, 21), Vrijednost: 210}}); err != nil {
		t.Fatal(err)
	}
	od, do := satU(11, 15), satU(11, 25)
	novi := []Redak{{Vrijeme: satU(11, 21), Vrijednost: 215}, {Vrijeme: satU(11, 22), Vrijednost: 220},
		{Vrijeme: satU(11, 26), Vrijednost: 999}}
	for range 2 { // drugi put niz je već takav
		if err := PrepisiSate(koren, "dunav", "proba", izvor, "vodostaj", "satni", uRazdoblju(od, do), novi); err != nil {
			t.Fatal(err)
		}
	}
	got := ispravljeniUStablu(t, koren, izvor)
	want := map[time.Time]float64{satU(11, 1): 100, satU(11, 21): 215, satU(11, 22): 220}
	if len(got) != len(want) {
		t.Fatalf("niz nakon prepisa: %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %v, očekivano %v", k.Format(time.DateOnly), got[k], v)
		}
	}

	for range 2 { // drugi put niza više nema
		if err := PrepisiSate(koren, "dunav", "proba", izvor, "vodostaj", "satni",
			uRazdoblju(satU(10, 1), satU(12, 1)), nil); err != nil {
			t.Fatal(err)
		}
	}
	if puts, err := filepath.Glob(filepath.Join(koren, "dunav", "proba", "*.csv")); err != nil || len(puts) != 0 {
		t.Errorf("niz bez redaka ostao je u stablu: %v %v", puts, err)
	}
}

// Krivi naziv, sliv izvan stabla i nečitljiv niz odbiju prepis; datoteka koja
// se ne da maknuti javi se.
func TestPrepisiSateGreske(t *testing.T) {
	koren := t.TempDir()
	izvor := Ispravljeni("hv-uzivo")
	redak := []Redak{{Vrijeme: satU(11, 20), Vrijednost: 200}}
	if err := PrepisiSate(koren, "dunav", "proba", "hv_uzivo", "vodostaj", "satni",
		uRazdoblju(satU(11, 1), satU(12, 1)), redak); err == nil {
		t.Error("izvor s podvlakom je prošao")
	}
	if err := PrepisiSate(koren, "", "proba", izvor, "vodostaj", "satni",
		uRazdoblju(satU(11, 1), satU(12, 1)), redak); err == nil {
		t.Error("letva bez sliva je prošla")
	}
	mapa := filepath.Join(koren, "dunav", "proba")
	zapisiDatoteku(t, filepath.Join(mapa, "proba_"+izvor+"_vodostaj_satni_2026.csv"),
		"vrijeme_utc;vodostaj_cm\nnije vrijeme;200\n")
	if err := PrepisiSate(koren, "dunav", "proba", izvor, "vodostaj", "satni",
		uRazdoblju(satU(11, 1), satU(12, 1)), redak); err == nil {
		t.Error("nečitljiv niz je prepisan")
	}

	if os.Geteuid() == 0 {
		return // root briše i iz mape bez prava pisanja
	}
	zapisiDatoteku(t, filepath.Join(mapa, "proba_"+izvor+"_vodostaj_satni_2026.csv"),
		"vrijeme_utc;vodostaj_cm\n2026-11-20 11:00:00;200\n")
	if err := os.Chmod(mapa, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(mapa, 0o755); err != nil {
			t.Error(err)
		}
	})
	if err := PrepisiSate(koren, "dunav", "proba", izvor, "vodostaj", "satni",
		uRazdoblju(satU(11, 1), satU(12, 1)), nil); err == nil {
		t.Error("niz koji se nije dao maknuti prošao je bez greške")
	}
}

// Ispravljeni izvor je na popisu izvora isključen i ne da se uključiti, a u
// spoju stoji umjesto vrijednosti uređaja iz istog sata, jednako i kad ga
// netko uključi izravno u tablici. Kad mu datoteka nestane, gradnja ga sama
// makne, a u spoj se vrati vrijednost uređaja.
func TestIspravljeniIzvorUzIzvorni(t *testing.T) {
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	izvor := Ispravljeni("hv-uzivo")
	if _, err := Upisi(koren, "dunav", "proba", "hv-uzivo", "vodostaj", "satni",
		[]Redak{{Vrijeme: satU(11, 20), Vrijednost: 200}, {Vrijeme: satU(11, 21), Vrijednost: 210}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Upisi(koren, "dunav", "proba", izvor, "vodostaj", "satni",
		[]Redak{{Vrijeme: satU(11, 21), Vrijednost: 230}}); err != nil {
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
	if err := db.QueryRow(`SELECT ukljucen, napomena FROM izvori WHERE naziv = ?`, izvor).Scan(&ukljucen, &napomena); err != nil {
		t.Fatal(err)
	}
	if ukljucen || napomena != napomenaIspravljeno {
		t.Errorf("ispravljeni izvor na popisu: uključen %v, napomena %q", ukljucen, napomena)
	}
	if _, err := PostaviIzvor(db, Izvor{Naziv: izvor, Tocnost: 20, Red: 30, Ukljucen: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT ukljucen FROM izvori WHERE naziv = ?`, izvor).Scan(&ukljucen); err != nil || ukljucen {
		t.Errorf("ispravljeni izvor se dao uključiti: %v %v", ukljucen, err)
	}
	ispravljen := []string{"10:00=200 hv-uzivo", "10:00=230 hv-uzivo-ispravljeno"}
	if v := satniSpojen(t, db, "proba", "vodostaj"); !slices.Equal(v, ispravljen) {
		t.Errorf("spoj s ispravkom: %v, želim %v", v, ispravljen)
	}
	if _, err := db.Exec(`UPDATE izvori SET ukljucen = 1 WHERE naziv = ?`, izvor); err != nil {
		t.Fatal(err)
	}
	if _, err := Spoji(db, "proba"); err != nil {
		t.Fatal(err)
	}
	if v := satniSpojen(t, db, "proba", "vodostaj"); !slices.Equal(v, ispravljen) {
		t.Errorf("spoj uz uključen ispravljeni izvor: %v, želim %v", v, ispravljen)
	}

	if err := PrepisiSate(koren, "dunav", "proba", izvor, "vodostaj", "satni",
		uRazdoblju(satU(11, 1), satU(12, 1)), nil); err != nil {
		t.Fatal(err)
	}
	iz, err := Izgradi(koren, baza, "proba", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.Sirotani) != 0 {
		t.Errorf("ispravljeni niz bez datoteke javljen je kao sirotan: %+v", iz.Sirotani)
	}
	var nizova int
	if err := db.QueryRow(`SELECT count(*) FROM nizovi WHERE izvor = ?`, izvor).Scan(&nizova); err != nil {
		t.Fatal(err)
	}
	if nizova != 0 {
		t.Error("ispravljeni niz bez datoteke ostao je u arhivi")
	}
	if v := satniSpojen(t, db, "proba", "vodostaj"); !slices.Equal(v, []string{"10:00=200 hv-uzivo", "10:00=210 hv-uzivo"}) {
		t.Errorf("spoj bez ispravka: %v", v)
	}
}

// Greška baze pri brisanju ispravljenog niza javi se.
func TestMakniIspravljeneBezDatotekeGreska(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "prazna.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ostali, err := makniIspravljeneBezDatoteke(db, []Sirotan{{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj"}})
	if err != nil || len(ostali) != 1 {
		t.Fatalf("obični sirotan: %v, %v", ostali, err)
	}
	if _, err := makniIspravljeneBezDatoteke(db, []Sirotan{{Letva: "proba", Izvor: Ispravljeni("hv-uzivo"),
		Velicina: "vodostaj", Vrsta: "satni"}}); err == nil {
		t.Error("brisanje bez tablica prošlo je bez greške")
	}
}

// Greška baze pri brisanju ispravljenog niza bez datoteke prekida popis
// sirotana; popis izvora bez tablice nizova javlja grešku.
func TestIspravljeniGreskeGradnje(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "krnja.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE nizovi (id INTEGER PRIMARY KEY, letva TEXT, izvor TEXT, velicina TEXT, vrsta TEXT,
			zapisa INTEGER, osvjezeno INTEGER)`,
		`CREATE TABLE primljena_izdanja (letva TEXT, primljeno INTEGER)`,
		`INSERT INTO nizovi VALUES (1, 'proba', 'hv-uzivo-ispravljeno', 'vodostaj', 'satni', 1, 0)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := bezDatoteke(db, t.TempDir(), map[string]*niz{}, "proba", nil); err == nil {
		t.Error("brisanje bez tablice očitanja prošlo je bez greške")
	}
	if _, err := db.Exec(`DROP TABLE nizovi`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE izvori (naziv TEXT PRIMARY KEY, tocnost REAL, red INTEGER, ukljucen INTEGER,
		mapa TEXT, napomena TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := upisiZadaneIzvore(db); err == nil {
		t.Error("popis izvora bez tablice nizova prošao je bez greške")
	}
}

// Niz kvarova ne ulazi u spoj ni kad ga netko uključi, ni na stranici
// izvora ni izravno u tablici: u njemu su vrijednosti mjernog uređaja u
// kvaru. Brojevi su izmišljeni. Nalaz pregleda #1117.
func TestNizKvarovaNeUlaziUSpoj(t *testing.T) {
	db := praznaArhiva(t)
	dan := time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC)
	kvar := Kvarni("hv-uzivo")
	upisiSatniNiz(t, db, "vodograd", "hv-uzivo", "vodostaj", dan, 200, 201)
	upisiSatniNiz(t, db, "vodograd", kvar, "vodostaj", dan, 900, 901, 902, 903)
	if _, err := db.Exec(`INSERT OR IGNORE INTO izvori (naziv, tocnost, red, ukljucen, napomena) VALUES (?, 3, 1, 1, ''), (?, 3, 1, 0, '')`,
		"hv-uzivo", kvar); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE izvori SET ukljucen = 1 WHERE naziv = 'hv-uzivo'`); err != nil {
		t.Fatal(err)
	}
	if _, err := PostaviIzvor(db, Izvor{Naziv: kvar, Tocnost: 3, Red: 1, Ukljucen: true}); err == nil {
		t.Fatal("uključivanje niza kvarova mora biti odbijeno s porukom")
	}
	if n := broj(t, db, `SELECT count(*) FROM izvori WHERE naziv = ? AND ukljucen`, kvar); n != 0 {
		t.Error("niz kvarova se dao uključiti na stranici izvora")
	}
	if _, err := db.Exec(`UPDATE izvori SET ukljucen = 1 WHERE naziv = ?`, kvar); err != nil {
		t.Fatal(err)
	}
	uhvatiIspis(t, &os.Stdout, func() {
		if _, err := Spoji(db, "vodograd"); err != nil {
			t.Fatal(err)
		}
	})
	if n := broj(t, db, `SELECT count(*) FROM spoj WHERE letva = 'vodograd' AND izvor = ?`, kvar); n != 0 {
		t.Errorf("niz kvarova ušao je u spoj s %d vrijednosti", n)
	}
	if n := broj(t, db, `SELECT count(*) FROM spoj WHERE letva = 'vodograd' AND korak = 'satni' AND izvor = 'hv-uzivo'`); n != 2 {
		t.Errorf("iz živog izvora u spoju je %d satnih vrijednosti, želim 2", n)
	}
}

// MakniRetke makne samo zadane trenutke; niza kojeg nema nema ni što
// maknuti, a niz bez ijednog retka nestane iz stabla.
func TestMakniRetke(t *testing.T) {
	koren := t.TempDir()
	if err := MakniRetke(koren, "dunav", "proba", "cop-rucno", "vodostaj", "satni", []time.Time{satU(11, 1)}); err != nil {
		t.Fatalf("niz kojeg nema: %v", err)
	}
	if _, err := Upisi(koren, "dunav", "proba", "cop-rucno", "vodostaj", "satni", []Redak{
		{Vrijeme: satU(11, 1), Vrijednost: 100}, {Vrijeme: satU(11, 2), Vrijednost: 110}}); err != nil {
		t.Fatal(err)
	}
	if err := MakniRetke(koren, "dunav", "proba", "cop-rucno", "vodostaj", "satni",
		[]time.Time{satU(11, 2), satU(11, 3)}); err != nil {
		t.Fatal(err)
	}
	if got := ispravljeniUStablu(t, koren, "cop-rucno"); len(got) != 1 || got[satU(11, 1)] != 100 {
		t.Fatalf("nakon micanja: %v", got)
	}
	if err := MakniRetke(koren, "dunav", "proba", "cop-rucno", "vodostaj", "satni", []time.Time{satU(11, 1)}); err != nil {
		t.Fatal(err)
	}
	if puts, err := filepath.Glob(filepath.Join(koren, "dunav", "proba", "*.csv")); err != nil || len(puts) != 0 {
		t.Errorf("niz bez redaka ostao je u stablu: %v %v", puts, err)
	}
}
