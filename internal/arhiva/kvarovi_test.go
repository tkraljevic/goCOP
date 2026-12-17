package arhiva

import (
	"bytes"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// stablo s jednom letvom: ovjereni niz i telemetrija koja je 1.3.2025. od
// 02 do 03 h nasjela na 91 cm
func stabloSKvarom(t *testing.T, kvarovi string) (koren, baza string) {
	t.Helper()
	koren = t.TempDir()
	baza = filepath.Join(t.TempDir(), "arhiva.db")
	d := filepath.Join(koren, "dunav", "aljmas")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	pisi := func(ime, sadrzaj string) {
		if err := os.WriteFile(filepath.Join(d, ime), []byte(sadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pisi("aljmas_letva-dhmz_vodostaj_satni_2025.csv", "vrijeme_utc;vodostaj_cm\n"+
		"2025-03-01 00:00:00;88\n2025-03-01 01:00:00;87\n2025-03-01 02:00:00;91\n"+
		"2025-03-01 03:00:00;91\n2025-03-01 04:00:00;84\n2025-03-01 23:00:00;79\n"+
		"2025-03-02 00:00:00;77\n2025-03-02 01:00:00;1610\n2025-03-02 02:00:00;1610\n"+
		"2025-03-02 03:00:00;1610\n2025-03-02 04:00:00;76\n2025-03-02 05:00:00;75\n")
	pisi("aljmas_his2000_vodostaj_satni_2025.csv", "vrijeme_utc;vodostaj_cm\n"+
		"2025-03-01 02:00:00;86\n2025-03-01 03:00:00;85\n")
	if kvarovi != "" {
		if err := os.WriteFile(filepath.Join(koren, datotekaKvarova), []byte(kvarovi), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return koren, baza
}

const glavaKvarova = "letva;izvor;velicina;od;do;najmanje;najvise;napomena\n"

func vrijednostiNiza(t *testing.T, db *sql.DB, izvor string) []float64 {
	t.Helper()
	rows, err := db.Query(`SELECT o.vrijednost FROM ocitanja o JOIN nizovi n ON n.id = o.niz
		WHERE n.letva='aljmas' AND n.izvor=? AND n.velicina='vodostaj' ORDER BY o.vrijeme`, izvor)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []float64
	for rows.Next() {
		var v float64
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	return out
}

// Kriv odsječak ostaje u izvornoj datoteci, a gradnja ga odvaja u isključen
// niz -kvar. Tako ga ponovni uvoz telemetrije, koji datoteku napiše iznova,
// više ne može vratiti u spojeni niz.
func TestPopisKvarovaOdvajaKrivOdsjecak(t *testing.T) {
	koren, baza := stabloSKvarom(t, glavaKvarova+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 03:00;;;mjerilo nasjelo na 91 cm\n")
	iz, err := Izgradi(koren, baza, "aljmas", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.Sirotani) != 0 {
		t.Errorf("niz -kvar javljen kao sirotan: %+v", iz.Sirotani)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if v := vrijednostiNiza(t, db, "letva-dhmz"); len(v) != 10 {
		t.Errorf("u telemetriji ostalo %d zapisa, a treba 10: %v", len(v), v)
	}
	if v := vrijednostiNiza(t, db, "letva-dhmz-kvar"); len(v) != 2 || v[0] != 91 || v[1] != 91 {
		t.Errorf("u kvar je odvojeno %v, a treba [91 91]", v)
	}
	var ukljucen bool
	if err := db.QueryRow(`SELECT ukljucen FROM izvori WHERE naziv='letva-dhmz-kvar'`).Scan(&ukljucen); err != nil {
		t.Fatalf("izvor kvara nije upisan: %v", err)
	}
	if ukljucen {
		t.Error("izvor kvara je sam ušao u spoj")
	}
	var uSpoju int
	if err := db.QueryRow(`SELECT count(*) FROM spoj WHERE izvor LIKE '%-kvar'`).Scan(&uSpoju); err != nil {
		t.Fatal(err)
	}
	if uSpoju != 0 {
		t.Errorf("u spojenom nizu je %d vrijednosti iz kvara", uSpoju)
	}
	// u dva kriva sata spoj sad drži ovjereni niz, a ne zaglavljeno mjerilo
	var v float64
	if err := db.QueryRow(`SELECT vrijednost FROM spoj WHERE letva='aljmas' AND korak='satni'
		AND vrijeme = (SELECT min(o.vrijeme) FROM ocitanja o JOIN nizovi n ON n.id=o.niz
		WHERE n.izvor='letva-dhmz-kvar')`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != 86 {
		t.Errorf("spoj u krivom satu drži %v, a ovjereni niz kaže 86", v)
	}

	o, err := Sirotani(db, koren)
	if err != nil {
		t.Fatal(err)
	}
	if len(o) != 0 {
		t.Errorf("provjera bez gradnje javlja niz -kvar kao sirotana: %+v", o)
	}

	// ponovna gradnja s istim popisom daje isto
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	if v := vrijednostiNiza(t, db, "letva-dhmz-kvar"); len(v) != 2 {
		t.Errorf("nakon ponovne gradnje u kvaru je %v", v)
	}

	// pokvaren popis ne smije proći ni provjeru sirotana
	if err := os.WriteFile(filepath.Join(koren, datotekaKvarova), []byte(glavaKvarova+"aljmas;;;;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Sirotani(db, koren); err == nil {
		t.Error("provjera sirotana prošla je s pokvarenim popisom kvarova")
	}
}

// Kad se kvar makne s popisa, retci se vraćaju u svoj niz, a niz -kvar koji
// je nastao samo iz popisa nestaje s njim.
func TestKvarMaknutSPopisaVracaRetke(t *testing.T) {
	koren, baza := stabloSKvarom(t, glavaKvarova+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 03:00;;;\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(koren, datotekaKvarova), []byte(glavaKvarova), 0o644); err != nil {
		t.Fatal(err)
	}
	iz, err := Izgradi(koren, baza, "aljmas", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.Sirotani) != 0 {
		t.Errorf("nakon micanja kvara ostao sirotan: %+v", iz.Sirotani)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if v := vrijednostiNiza(t, db, "letva-dhmz"); len(v) != 12 {
		t.Errorf("telemetrija ima %d zapisa, a treba svih 12", len(v))
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM nizovi WHERE izvor='letva-dhmz-kvar'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("niz -kvar je ostao u arhivi iako ga popis više ne traži")
	}
}

// Datum bez sata u stupcu do uključuje cijeli dan, i to u lokalnom satu
// izvora, kako stoji u datoteci. Raspon vrijednosti hvata ispad koji se
// ponavlja, a ne zna se kada — kao zimski ispad mjerila.
func TestGraniceKvara(t *testing.T) {
	koren, baza := stabloSKvarom(t, glavaKvarova+
		"aljmas;letva-dhmz;vodostaj;2025-03-01;2025-03-01;;;cijeli dan\n"+
		"aljmas;letva-dhmz;vodostaj;;;900;;ispad\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if v := vrijednostiNiza(t, db, "letva-dhmz"); len(v) != 3 || v[0] != 77 || v[1] != 76 || v[2] != 75 {
		t.Errorf("ostalo %v, a treba [77 76 75] — ponoć 2.3. nije dio 1.3., ispad 1610 jest kvar", v)
	}
	ima := map[float64]bool{}
	for _, v := range vrijednostiNiza(t, db, "letva-dhmz-kvar") {
		ima[v] = true
	}
	if !ima[91] || !ima[1610] {
		t.Errorf("u kvaru nema i cijelog dana i ispada: %v", ima)
	}
}

func TestPopisKvarovaOdbijaNejasanRedak(t *testing.T) {
	for opis, redak := range map[string]string{
		"do prije od":        "aljmas;letva-dhmz;vodostaj;2025-03-02;2025-03-01;;;",
		"izvor je već kvar":  "aljmas;letva-dhmz-kvar;vodostaj;2025-03-01;;;;",
		"bez ičega":          "aljmas;letva-dhmz;vodostaj;;;;;",
		"kriv datum":         "aljmas;letva-dhmz;vodostaj;1.3.2025.;;;;",
		"kriva vrijednost":   "aljmas;letva-dhmz;vodostaj;;;mnogo;;",
		"kriv kraj":          "aljmas;letva-dhmz;vodostaj;2025-03-01;sutra;;;",
		"kriva gornja":       "aljmas;letva-dhmz;vodostaj;;;;puno;",
		"neključen navodnik": "aljmas;\"letva-dhmz;vodostaj;2025-03-01;;;;",
		"premalo stupaca":    "aljmas;letva-dhmz;vodostaj",
		"letva nije upisana": ";letva-dhmz;vodostaj;2025-03-01;;;;",
	} {
		if _, err := procitajKvarove(strings.NewReader(glavaKvarova + redak + "\n")); err == nil {
			t.Errorf("%s: redak %q je prošao", opis, redak)
		}
	}
	kv, err := procitajKvarove(strings.NewReader(glavaKvarova + "\n" +
		"ilok;letva-dhmz;vodostaj;2022-07-20;;;;stara letva\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(kv["ilok"]) != 1 || kv["ilok"][0].do != 0 {
		t.Errorf("otvoren kvar bez kraja nije pročitan: %+v", kv)
	}
}

// Ispad na Belišću počinje satom na putu gore: 512, pa 1263, pa 1610. Popis
// hvata samo ono iznad 900 cm. Sat od 512 cm mora ipak otpasti — čišćenje
// ispada ga prepozna tek kad je ostatak ispada već odvojen, pa se kvarovi
// odvajaju prije čišćenja.
func TestKvarSeOdvajaPrijeCiscenjaIspada(t *testing.T) {
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	d := filepath.Join(koren, "drava", "belisce")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "belisce_letva-dhmz_vodostaj_satni_2022.csv"), []byte(
		"vrijeme_utc;vodostaj_cm\n2022-01-24 00:00:00;47\n2022-01-24 01:00:00;48\n"+
			"2022-01-24 02:00:00;512\n2022-01-24 03:00:00;1263\n2022-01-24 04:00:00;1610\n"+
			"2022-01-24 05:00:00;1610\n2022-01-24 06:00:00;49\n2022-01-24 07:00:00;48\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(koren, datotekaKvarova), []byte(glavaKvarova+
		"belisce;letva-dhmz;vodostaj;;;900;;zimski ispad\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "belisce", nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var vrijednosti []float64
	rows, err := db.Query(`SELECT o.vrijednost FROM ocitanja o JOIN nizovi n ON n.id = o.niz
		WHERE n.izvor='letva-dhmz' ORDER BY o.vrijeme`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var v float64
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		vrijednosti = append(vrijednosti, v)
	}
	if len(vrijednosti) != 4 || vrijednosti[2] != 49 {
		t.Errorf("u telemetriji ostalo %v, a treba [47 48 49 48] — sat od 512 cm je početak ispada", vrijednosti)
	}
}

// stabloCijelogKvara je letva aljmas s telemetrijom letva-dhmz od tri sata
// (41, 42 i 43) i dva jutarnja očitanja cop. Niz zz-proba gradi se iza
// telemetrije, pa maknuta telemetrija nema najveći broj niza i taj se broj
// ne dodijeli ponovno nizu -kvar.
func stabloCijelogKvara(t *testing.T) string {
	t.Helper()
	koren := t.TempDir()
	d := filepath.Join(koren, "dunav", "aljmas")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	for ime, sadrzaj := range map[string]string{
		"aljmas_letva-dhmz_vodostaj_satni_2025.csv": "vrijeme_utc;vodostaj_cm\n" +
			"2025-03-01 00:00:00;41\n2025-03-01 01:00:00;42\n2025-03-01 02:00:00;43\n",
		"aljmas_cop_vodostaj_jutarnji_2025.csv":      "datum;vodostaj_cm\n2025-03-01;60\n2025-03-02;61\n",
		"aljmas_zz-proba_vodostaj_jutarnji_2025.csv": "datum;vodostaj_cm\n2025-03-03;70\n",
	} {
		if err := os.WriteFile(filepath.Join(d, ime), []byte(sadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return koren
}

// popisCijeleGodine odvaja svu telemetriju letve aljmas u 2025.
func popisCijeleGodine(t *testing.T, koren string) {
	t.Helper()
	redak := "aljmas;letva-dhmz;vodostaj;2025-01-01;2025-12-31;;;izmišljen kvar\n"
	if err := os.WriteFile(filepath.Join(koren, datotekaKvarova), []byte(glavaKvarova+redak), 0o644); err != nil {
		t.Fatal(err)
	}
}

// telemetrijaUSpoju broji vrijednosti 41–43 u spojenom nizu letve aljmas,
// u svim koracima.
func telemetrijaUSpoju(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM spoj WHERE letva='aljmas' AND vrijednost BETWEEN 41 AND 43`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// nizovaIzvora broji nizove letve aljmas izvora u arhivi.
func nizovaIzvora(t *testing.T, db *sql.DB, izvor string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM nizovi WHERE letva='aljmas' AND izvor=?`, izvor).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Kad popis kvarova odvoji sve retke niza, gradnja ne staje (Odluke
// (17. 12. 2026.)): cijeli niz ide u -kvar, izvornog niza nema u arhivi, a
// u spoju nema nijedne njegove vrijednosti. Ostali nizovi letve se grade.
// Niza u arhivi prije nije bilo, pa ga izvještaj ne javlja kao maknut.
func TestPopisOdvajaCijeliNiz(t *testing.T) {
	koren := stabloCijelogKvara(t)
	popisCijeleGodine(t, koren)
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	var ispis strings.Builder
	iz, err := Izgradi(koren, baza, "aljmas", &ispis)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.CijeliUKvar) != 0 || strings.Contains(ispis.String(), "niz maknut") {
		t.Errorf("niz kojeg u arhivi nije bilo javljen je kao maknut: %+v\n%s", iz.CijeliUKvar, ispis.String())
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if n := nizovaIzvora(t, db, "letva-dhmz"); n != 0 {
		t.Errorf("izvorni niz je ostao u arhivi (%d)", n)
	}
	if v := vrijednostiNiza(t, db, "letva-dhmz-kvar"); !slices.Equal(v, []float64{41, 42, 43}) {
		t.Errorf("u -kvar je %v, želim [41 42 43]", v)
	}
	if v := vrijednostiNiza(t, db, "cop"); !slices.Equal(v, []float64{60, 61}) {
		t.Errorf("cop je %v, želim [60 61]", v)
	}
	if n := telemetrijaUSpoju(t, db); n != 0 {
		t.Errorf("u spoju je %d vrijednosti odvojene telemetrije", n)
	}
}

// Zatečena arhiva: prva gradnja bez popisa upiše telemetriju i u spoj, a
// druga, s popisom, izvorni niz makne i spoj složi bez njega. Paket nakon
// toga nije gubitak za računalo koje još ima staru arhivu, pa ga razmjena
// ne odbija.
func TestPopisOdvajaCijeliZateceniNiz(t *testing.T) {
	koren := stabloCijelogKvara(t)
	prije := filepath.Join(t.TempDir(), "prije.db") // primatelj sa starom arhivom
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	for _, b := range []string{prije, baza} {
		if _, err := Izgradi(koren, b, "aljmas", nil); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if n := telemetrijaUSpoju(t, db); n == 0 {
		t.Fatal("prva gradnja, bez popisa, nije upisala telemetriju u spoj")
	}

	popisCijeleGodine(t, koren)
	var ispis strings.Builder
	iz, err := Izgradi(koren, baza, "aljmas", &ispis)
	if err != nil {
		t.Fatal(err)
	}
	if want := []NizUKvaru{{Letva: "aljmas", Izvor: "letva-dhmz", Velicina: "vodostaj", Vrsta: "satni", Zapisa: 3}}; !slices.Equal(iz.CijeliUKvar, want) {
		t.Errorf("izvještaj: %+v, želim %+v", iz.CijeliUKvar, want)
	}
	if !strings.Contains(ispis.String(), "sve odvojeno po popisu kvarova, niz maknut (3 zapisa)") {
		t.Errorf("ispis gradnje nema redak o maknutom nizu:\n%s", ispis.String())
	}
	if iz, err := Izgradi(koren, baza, "aljmas", nil); err != nil || len(iz.CijeliUKvar) != 0 {
		t.Errorf("treća gradnja ponovno javlja maknut niz: %+v, %v", iz.CijeliUKvar, err)
	}
	if n, k, s := nizovaIzvora(t, db, "letva-dhmz"), len(vrijednostiNiza(t, db, "letva-dhmz-kvar")), telemetrijaUSpoju(t, db); n != 0 || k != 3 || s != 0 {
		t.Errorf("nakon druge gradnje: izvornih nizova %d, u -kvar %d, u spoju %d; želim 0, 3 i 0", n, k, s)
	}
	var bezNiza int
	if err := db.QueryRow(`SELECT count(*) FROM ocitanja WHERE niz NOT IN (SELECT id FROM nizovi)`).Scan(&bezNiza); err != nil {
		t.Fatal(err)
	}
	if bezNiza != 0 {
		t.Errorf("u arhivi je ostalo %d očitanja maknutog niza", bezNiza)
	}

	var b bytes.Buffer
	if _, err := Izvezi(db, "aljmas", 1, "cvor-b", &b); err != nil {
		t.Fatal(err)
	}
	paket, err := Procitaj(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	stara, err := sql.Open("sqlite", prije)
	if err != nil {
		t.Fatal(err)
	}
	defer stara.Close()
	if g, err := GubitakUArhivi(stara, paket); err != nil || g.Ima() {
		t.Errorf("paket s nizom u -kvar javlja gubitak %+v %v", g, err)
	}
}

// Gradnja mora stati, a ne tiho upisati prazno, kad popis ili datoteka ne
// valjaju: kad je datoteka niza prazna, kad se popis ne da pročitati (i kad
// pravilo nema granica), kad se vrijeme ne da pročitati.
func TestGradnjaStajeNaKrivomPopisuIliDatoteci(t *testing.T) {
	koren, baza := stabloSKvarom(t, glavaKvarova+"aljmas;letva-dhmz;vodostaj;;;;;\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err == nil {
		t.Error("nečitljiv popis kvarova prošao je")
	}

	for _, ime := range []string{"aljmas_letva-dhmz-kvar_vodostaj_satni_2025.csv",
		"aljmas_cop_vodostaj_satni_2025.csv"} {
		koren, baza = stabloSKvarom(t, "")
		put := filepath.Join(koren, "dunav", "aljmas", ime)
		if err := os.WriteFile(put, []byte("vrijeme_utc;vodostaj_cm\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Izgradi(koren, baza, "aljmas", nil); err == nil ||
			!strings.Contains(err.Error(), "nijedan čitljiv redak") {
			t.Errorf("%s: prazna datoteka prošla je: %v", ime, err)
		}
	}

	koren, baza = stabloSKvarom(t, "")
	put := filepath.Join(koren, "dunav", "aljmas", "aljmas_cop_vodostaj_satni_2025.csv")
	if err := os.WriteFile(put, []byte("vrijeme_utc;vodostaj_cm\njučer;80\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "aljmas", nil); err == nil {
		t.Error("datoteka s nečitljivim vremenom prošla je")
	}
}

func TestCitanjePopisaKvarova(t *testing.T) {
	koren := t.TempDir()
	if kv, err := citajKvarove(koren); err != nil || kv != nil {
		t.Errorf("bez datoteke popisa: %v, %v", kv, err)
	}
	put := filepath.Join(koren, datotekaKvarova)
	if err := os.WriteFile(put, []byte(glavaKvarova), 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := citajKvarove(koren); err == nil {
		t.Error("popis koji se ne da otvoriti nije javio grešku")
	}
}

func TestKvarPogadaRaspon(t *testing.T) {
	_, k, err := procitajKvar(strings.Split("aljmas;letva-dhmz;vodostaj;2025-03-01;2025-03-01;80;90;", ";"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct {
		v    float64
		sat  int64
		pogo bool
	}{{85, 10, true}, {79, 10, false}, {91, 10, false}, {85, -100, false}, {85, 30, false}} {
		z := zapis{t: k.od + s.sat*3600, v: s.v}
		if k.pogada(z) != s.pogo {
			t.Errorf("%v cm u %d. satu: pogađa %v", s.v, s.sat, !s.pogo)
		}
	}
}

// Greška baze ne smije proći šutke ni pri micanju praznog kvara ni pri
// traženju zatečenih.
func TestKvarJavljaGreskuBaze(t *testing.T) {
	db := praznaArhiva(t)
	db.Close()
	n := &niz{letva: "aljmas", izvor: "letva-dhmz-kvar", velicina: "vodostaj", vrsta: "satni"}
	if err := makniPrazanKvar(db, n, io.Discard); err == nil {
		t.Error("micanje na zatvorenoj bazi nije javilo grešku")
	}
	if err := dodajZateceneKvarne(db, map[string]*niz{}, nil); err == nil {
		t.Error("traženje zatečenih na zatvorenoj bazi nije javilo grešku")
	}

	// i upis niza: datoteka se pročita, a baza ne prima
	koren, _ := stabloSKvarom(t, "")
	n.izvor = "his2000"
	n.datoteke = []string{filepath.Join(koren, "dunav", "aljmas", "aljmas_his2000_vodostaj_satni_2025.csv")}
	if _, _, _, _, err := ubaci(db, n, nil); err == nil {
		t.Error("upis niza u zatvorenu bazu nije javio grešku")
	}
}

// Popis kvarova dira samo izvor koji je u retku naveden. Ručno očitanje usred
// razdoblja krive telemetrije ostaje, a u spojenom nizu ono stoji umjesto nje.
func TestRucnoOcitanjeUKvaruOstaje(t *testing.T) {
	koren, baza := stabloSKvarom(t, glavaKvarova+
		"aljmas;letva-dhmz;vodostaj;2025-03-01;2025-03-01;;;cijeli dan\n")
	d := filepath.Join(koren, "dunav", "aljmas")
	if err := os.Remove(filepath.Join(d, "aljmas_his2000_vodostaj_satni_2025.csv")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "aljmas_cop-rucno_vodostaj_satni_2025.csv"),
		[]byte("vrijeme_utc;vodostaj_cm\n2025-03-01 03:00:00;82\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if v := vrijednostiNiza(t, db, "cop-rucno"); len(v) != 1 || v[0] != 82 {
		t.Errorf("ručno očitanje je %v, a treba [82]", v)
	}
	var v float64
	var izvor string
	if err := db.QueryRow(`SELECT vrijednost, izvor FROM spoj WHERE letva='aljmas' AND korak='satni'
		AND vrijeme = (SELECT min(vrijeme) FROM spoj WHERE izvor='cop-rucno')`).Scan(&v, &izvor); err != nil {
		t.Fatalf("ručno očitanje nije u spojenom nizu: %v", err)
	}
	var iz1Ozujka int
	if err := db.QueryRow(`SELECT count(*) FROM spoj WHERE letva='aljmas' AND korak='satni'
		AND izvor='letva-dhmz' AND vrijeme < strftime('%s','2025-03-01 23:00')`).Scan(&iz1Ozujka); err != nil {
		t.Fatal(err)
	}
	if v != 82 || izvor != "cop-rucno" || iz1Ozujka != 0 {
		t.Errorf("spoj: %v iz %s, a telemetrije iz krivog dana %d", v, izvor, iz1Ozujka)
	}
}

// Krivi retci izvora odvajaju se u izvor s nastavkom -kvar.
func TestKvarni(t *testing.T) {
	if k := Kvarni("hv-uzivo"); k != "hv-uzivo-kvar" || !jeKvar(k) {
		t.Errorf("Kvarni = %q", k)
	}
}

// zatecenaSPopisom je arhiva letve aljmas sagrađena bez popisa kvarova, uz
// stablo kojemu je popis poslije dodan: iduća gradnja maknula bi izvorni
// niz telemetrije.
func zatecenaSPopisom(t *testing.T) (koren, baza string, db *sql.DB) {
	t.Helper()
	koren = stabloCijelogKvara(t)
	baza = filepath.Join(t.TempDir(), "arhiva.db")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	popisCijeleGodine(t, koren)
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return koren, baza, db
}

// Izvorni niz miče se tek kad su prošli svi nizovi letve. Padne li kasniji
// niz, izvorni niz ostaje sa svim očitanjima, jer njegovi retci još nisu u
// nizu -kvar. Prije je nestajao odmah.
func TestOdvojeniNizOstajeKadKasnijiPadne(t *testing.T) {
	koren, baza, db := zatecenaSPopisom(t)
	pokvarena := filepath.Join(koren, "dunav", "aljmas", "aljmas_zz-proba_vodostaj_jutarnji_2025.csv")
	if err := os.WriteFile(pokvarena, []byte("datum;vodostaj_cm\n2025-03-03;\"70\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "aljmas", nil); err == nil {
		t.Fatal("gradnja s pokvarenom datotekom prošla je bez greške")
	}
	if v := vrijednostiNiza(t, db, "letva-dhmz"); !slices.Equal(v, []float64{41, 42, 43}) {
		t.Errorf("izvorni niz nakon pada kasnijeg niza: %v, želim [41 42 43]", v)
	}
}

// Uz maknut niz javlja se broj zapisa upisanih u niz -kvar, ne broj sirovih
// redaka: dvije datoteke s istim satom daju jedan zapis.
func TestCijeliNizUKvarBrojiUpisane(t *testing.T) {
	koren, baza, db := zatecenaSPopisom(t)
	dopuna := filepath.Join(koren, "dunav", "aljmas", "aljmas_letva-dhmz_vodostaj_satni_2025-dopuna.csv")
	if err := os.WriteFile(dopuna, []byte("vrijeme_utc;vodostaj_cm\n2025-03-01 02:00:00;44\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var ispis strings.Builder
	iz, err := Izgradi(koren, baza, "aljmas", &ispis)
	if err != nil {
		t.Fatal(err)
	}
	if want := []NizUKvaru{{Letva: "aljmas", Izvor: "letva-dhmz", Velicina: "vodostaj", Vrsta: "satni", Zapisa: 3}}; !slices.Equal(iz.CijeliUKvar, want) {
		t.Errorf("izvještaj: %+v, želim %+v", iz.CijeliUKvar, want)
	}
	if !strings.Contains(ispis.String(), "niz maknut (3 zapisa)") {
		t.Errorf("ispis gradnje nema redak o maknutom nizu s 3 zapisa:\n%s", ispis.String())
	}
	if k := len(vrijednostiNiza(t, db, "letva-dhmz-kvar")); k != 3 {
		t.Errorf("u -kvar je %d zapisa, želim 3", k)
	}
}

// Kad brisanje izvornog niza ne uspije, gradnja to javi, niz ostaje i ne
// javlja se kao maknut.
func TestOdvojeniNizKojiSeNeDaMaknuti(t *testing.T) {
	koren, baza, db := zatecenaSPopisom(t)
	if _, err := db.Exec(`CREATE TRIGGER ne_brisi BEFORE DELETE ON nizovi WHEN OLD.izvor = 'letva-dhmz'
		BEGIN SELECT RAISE(ABORT, 'brisanje nije dopušteno'); END`); err != nil {
		t.Fatal(err)
	}
	iz, err := Izgradi(koren, baza, "aljmas", nil)
	if err == nil || !strings.Contains(err.Error(), "brisanje nije dopušteno") || len(iz.CijeliUKvar) != 0 {
		t.Errorf("gradnja: %v, izvještaj %+v", err, iz.CijeliUKvar)
	}
	if n := nizovaIzvora(t, db, "letva-dhmz"); n != 1 {
		t.Errorf("izvornih nizova %d, želim 1", n)
	}
}
