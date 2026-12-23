package svjeza

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"

	_ "modernc.org/sqlite"
)

// Brojevi u ovim provjerama su izmišljeni.

func praznaBaza(t *testing.T, upiti ...string) *sql.DB {
	t.Helper()
	d, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	for _, q := range upiti {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	return d
}

// Kvar baze, stabla ili tablice prekida ulaganje greškom, a ne tiho. Kvar
// jedne letve ili točke ne prekida ulaganje, nego ona ide među preskočene.
func TestUlaganjeJaviKvar(t *testing.T) {
	sada := zg(2026, 11, 25, 1)
	zatvorena := praznaBaza(t)
	_ = zatvorena.Close() // baza je namjerno zatvorena prije ulaganja
	if _, err := (&Ulagac{Baza: zatvorena}).Ulozi(sada, true, true); err == nil {
		t.Error("zatvorena baza bez greške")
	}
	if _, err := NaRedu(zatvorena, sada); err == nil {
		t.Error("na redu iz zatvorene baze bez greške")
	}
	if err := Izdano(zatvorena, []string{"a"}, 1, sada); err == nil {
		t.Error("izdano u zatvorenu bazu bez greške")
	}
	if err := Izdano(zatvorena, nil, 0, sada); err != nil {
		t.Error("prazno izdavanje ne dira bazu")
	}
	if err := BezPaketa(zatvorena, []string{"a"}); err == nil {
		t.Error("letva bez paketa u zatvorenu bazu bez greške")
	}

	u, koren := cvor(t)
	datoteka := filepath.Join(t.TempDir(), "datoteka")
	if err := os.WriteFile(datoteka, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Ulagac{Baza: u.Baza, Koren: datoteka}).Ulozi(sada, true, false); err == nil {
		t.Error("stablo koje je datoteka bez greške")
	}

	// zatečeni niz u stablu koji se ne da pročitati: dopuna odbije upis, a
	// letva se preskoči
	dani(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 20, 0), 100)
	pokvaren := filepath.Join(koren, "dunav", "proba", "proba_hv-uzivo_vodostaj_satni_2026.csv")
	if err := os.WriteFile(pokvaren, []byte("vrijeme_utc;vodostaj_cm\nnije-datum;1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if iz, err := u.Ulozi(sada, true, false); err != nil || !preskocenaSamo(iz, "proba") {
		t.Errorf("pokvaren niz: %+v %v", iz, err)
	}

	// točka: pokvaren zatečeni niz isto tako, točka se preskoči
	if _, err := u.Oborine.Exec(`INSERT INTO satne (kisomjer, sat, oborina, snijeg, temperatura, prognoza, preuzeto)
		VALUES ('k-proba-1', ?, 1, 0, 3, 0, 0)`, zg(2026, 11, 24, 10).Unix()/3600); err != nil {
		t.Fatal(err)
	}
	pokvarena := filepath.Join(koren, "drava", "k-proba-1", "k-proba-1_openmeteo_oborina_satni_2026.csv")
	if err := os.WriteFile(pokvarena, []byte("vrijeme_utc;oborina_mm\nnije-datum;1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if iz, err := u.Ulozi(sada, false, true); err != nil || !preskocenaSamo(iz, "k-proba-1") {
		t.Errorf("pokvaren niz točke: %+v %v", iz, err)
	}
}

// preskocenaSamo javlja je li u ulaganju preskočena samo letva ili točka
// kljuc, s razlogom.
func preskocenaSamo(iz Ishod, kljuc string) bool {
	return len(iz.Preskocene) == 1 && iz.Preskocene[0].Kljuc == kljuc && iz.Preskocene[0].Greska != nil
}

// Tablice koje nisu kakve ulaganje očekuje javljaju se greškom.
func TestUlaganjeTabliceSKvarom(t *testing.T) {
	sada := zg(2026, 11, 25, 1)
	koren := t.TempDir()
	if err := os.MkdirAll(filepath.Join(koren, "dunav", "proba"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(koren, "drava", "k-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	ocitanja := []string{
		`CREATE TABLE stations (id TEXT, code TEXT)`,
		`INSERT INTO stations VALUES ('s1', 'proba')`,
		`CREATE TABLE readings (id TEXT, station_id TEXT, source TEXT, origin TEXT, measured_at TEXT, level_cm INTEGER,
			quality TEXT NOT NULL DEFAULT '', vrsta_biljeske TEXT NOT NULL DEFAULT '', updated_at TEXT)`,
		`INSERT INTO readings (station_id, source, origin, measured_at, level_cm) VALUES ('s1', 'UVOZ', 'vodostaji.voda.hr', '2026-11-24', NULL)`,
		`CREATE TABLE kvarovi_uredjaja (letva TEXT, od DATETIME, do_ DATETIME, razlog TEXT)`,
		`CREATE TABLE arhiva_biljeske (letva TEXT, velicina TEXT, korak TEXT, vrijeme DATETIME, vrsta TEXT)`,
	}
	// bez tablice očitanja
	if _, err := (&Ulagac{Baza: praznaBaza(t), Koren: koren}).Ulozi(sada, true, false); err == nil {
		t.Error("bez tablice očitanja bez greške")
	}
	// očitanja bez stupaca vrijednosti: letva se preskoči s razlogom, a javi
	// se i da se obrisana očitanja ne daju pročitati
	samoObrisana := func(err error) bool {
		return err != nil && strings.HasPrefix(err.Error(), "popis kvarova programa: obrisana očitanja: ")
	}
	if iz, err := (&Ulagac{Baza: praznaBaza(t, ocitanja...), Koren: koren}).Ulozi(sada, true, false); !samoObrisana(err) || !preskocenaSamo(iz, "proba") {
		t.Errorf("očitanja bez stupaca: %+v %v", iz, err)
	}
	// evidencija ulaganja s drugim stupcima: isto
	staraEvidencija := `CREATE TABLE svjeza_arhiva (kljuc TEXT)`
	if iz, err := (&Ulagac{Baza: praznaBaza(t, append(ocitanja, staraEvidencija)...), Koren: koren}).Ulozi(sada, true, false); !samoObrisana(err) || !preskocenaSamo(iz, "proba") {
		t.Errorf("kriva evidencija: %+v %v", iz, err)
	}
	// točke: bez tablice sati, sati bez stupaca, kriva evidencija
	bezSati := praznaBaza(t)
	if _, err := (&Ulagac{Baza: praznaBaza(t), Oborine: bezSati, Koren: koren}).Ulozi(sada, false, true); err == nil {
		t.Error("bez tablice sati bez greške")
	}
	satiBezStupaca := praznaBaza(t, `CREATE TABLE satne (kisomjer TEXT, sat INTEGER, prognoza INTEGER)`,
		`INSERT INTO satne VALUES ('k-1', 1, 0)`)
	if iz, err := (&Ulagac{Baza: praznaBaza(t), Oborine: satiBezStupaca, Koren: koren}).Ulozi(sada, false, true); err != nil || !preskocenaSamo(iz, "k-1") {
		t.Errorf("sati bez stupaca: %+v %v", iz, err)
	}
	if iz, err := (&Ulagac{Baza: praznaBaza(t, staraEvidencija), Oborine: satiBezStupaca, Koren: koren}).Ulozi(sada, false, true); err != nil || !preskocenaSamo(iz, "k-1") {
		t.Errorf("kriva evidencija točke: %+v %v", iz, err)
	}
	// točka bez mape u stablu, a arhiva se ne da pročitati: mapa se ne
	// pravi naslijepo, nego se točka preskoči s razlogom
	tockaBezMape := praznaBaza(t, `CREATE TABLE satne (kisomjer TEXT, sat INTEGER, oborina REAL, snijeg REAL,
		temperatura REAL, prognoza INTEGER)`, `INSERT INTO satne VALUES ('k-2', 1, 1, 0, 3, 0)`)
	iz, err := (&Ulagac{Baza: praznaBaza(t), Oborine: tockaBezMape, Koren: koren, Arhiva: praznaBaza(t)}).Ulozi(sada, false, true)
	if err != nil || !preskocenaSamo(iz, "k-2") || len(iz.NoveMape) != 0 {
		t.Errorf("točka bez mape uz nečitljivu arhivu: %+v %v", iz, err)
	}
	if _, err := os.Stat(filepath.Join(koren, "drava", "k-2")); !os.IsNotExist(err) {
		t.Errorf("mapa napravljena uz nečitljivu arhivu: %v", err)
	}
	// izdavanje u evidenciju bez tablica
	if err := Izdano(praznaBaza(t), []string{"a"}, 1, sada); err == nil {
		t.Error("izdano bez evidencije bez greške")
	}
	if err := Izdano(praznaBaza(t, `CREATE TABLE svjeza_arhiva (kljuc TEXT, izdano INTEGER, ceka INTEGER, velika INTEGER)`),
		[]string{"a"}, 1, sada); err == nil {
		t.Error("izdano bez sažetka bez greške")
	}
	// sažetak bez tablice je prazan, a ne greška
	if s, err := ProcitajStanje(praznaBaza(t)); err != nil || !s.Ulozeno.IsZero() {
		t.Errorf("stanje bez tablice: %+v %v", s, err)
	}
}

// Letva kojoj je sve već uloženo ručno nema što uložiti i ne bilježi se.
func TestLetvaBezNovogaSePreskace(t *testing.T) {
	u, _ := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	if _, err := u.Baza.Exec(`UPDATE readings SET izdanje = '2026-11-24'`); err != nil {
		t.Fatal(err)
	}
	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil || len(iz.Letve) != 0 {
		t.Errorf("uloženo %v %v", iz.Letve, err)
	}
}

// Točke temperature za led stoje u istoj tablici kao točke Open-Meteo, ali
// u stablo ne idu, pa nisu ni uložene ni „bez mape”, i ne dobivaju mapu.
// Točka Open-Meteo bez mape dobije mapu u slivu meteoroloških postaja.
func TestTockeLedaNisuBezMape(t *testing.T) {
	u, koren := cvor(t)
	if err := os.MkdirAll(filepath.Join(koren, "drava", "k-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	sat := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC).Unix() / 3600
	for _, k := range []string{"k-1", "k-2", "led-batina"} {
		if _, err := u.Oborine.Exec(`INSERT INTO satne (kisomjer, sat, oborina, snijeg, temperatura, prognoza, preuzeto)
			VALUES (?, ?, 0.4, 0, 3, 0, 0)`, k, sat); err != nil {
			t.Fatal(err)
		}
	}
	iz, err := u.Ulozi(time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb), false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(iz.Tocke, []string{"k-1", "k-2"}) || !slices.Equal(iz.NoveMape, []string{"k-2"}) ||
		len(iz.BezMape) != 0 || len(iz.Preskocene) != 0 {
		t.Errorf("uložene %v, nove mape %v, bez mape %v, preskočene %v; želim [k-1 k-2], [k-2] i nijednu bez mape ni preskočenu",
			iz.Tocke, iz.NoveMape, iz.BezMape, iz.Preskocene)
	}
	stablo, err := arhiva.Letve(koren)
	if err != nil {
		t.Fatal(err)
	}
	if stablo["k-2"] != "drava" || stablo["led-batina"] != "" {
		t.Errorf("mape u stablu: k-2 u %q, led-batina u %q; želim drava i nijednu", stablo["k-2"], stablo["led-batina"])
	}
}
