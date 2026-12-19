package arhiva

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// glavaPrograma je zaglavlje popisa koji piše program: uz stupce ručnog
// popisa ima i razlog, koji gradnja ne čita.
const glavaPrograma = "letva;izvor;velicina;od;do;najmanje;najvise;napomena;razlog\n"

func pisiPopisPrograma(t *testing.T, koren, sadrzaj string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(koren, datotekaKvarovaPrograma), []byte(sadrzaj), 0o644); err != nil {
		t.Fatal(err)
	}
}

func otvoriArhivu(t *testing.T, baza string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// Popis koji piše program odvaja retke kao i ručni: u isključen niz -kvar,
// a izvorna datoteka ostaje kakva jest (Odluke (19. 12. 2026.)).
func TestPopisProgramaOdvajaKaoRucni(t *testing.T) {
	koren, baza := stabloSKvarom(t, "")
	pisiPopisPrograma(t, koren, glavaPrograma+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 03:00;;;kvar je označio operater;oznaka\n")
	iz, err := Izgradi(koren, baza, "aljmas", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.Sirotani) != 0 {
		t.Errorf("niz -kvar javljen kao sirotan: %+v", iz.Sirotani)
	}
	db := otvoriArhivu(t, baza)
	if v := vrijednostiNiza(t, db, "letva-dhmz"); len(v) != 10 {
		t.Errorf("u telemetriji ostalo %d zapisa, a treba 10: %v", len(v), v)
	}
	if v := vrijednostiNiza(t, db, "letva-dhmz-kvar"); !slices.Equal(v, []float64{91, 91}) {
		t.Errorf("u kvar je odvojeno %v, a treba [91 91]", v)
	}
	var uSpoju int
	if err := db.QueryRow(`SELECT count(*) FROM spoj WHERE izvor LIKE '%-kvar'`).Scan(&uSpoju); err != nil {
		t.Fatal(err)
	}
	if uSpoju != 0 {
		t.Errorf("u spojenom nizu je %d vrijednosti iz kvara", uSpoju)
	}
	if o, err := Sirotani(db, koren); err != nil || len(o) != 0 {
		t.Errorf("provjera bez gradnje: %+v, %v", o, err)
	}
	b, err := os.ReadFile(filepath.Join(koren, "dunav", "aljmas", "aljmas_letva-dhmz_vodostaj_satni_2025.csv"))
	if err != nil || strings.Count(string(b), ";91\n") != 2 {
		t.Errorf("izvorna datoteka se promijenila: %v", err)
	}
}

// Ručni popis i popis programa vrijede zajedno; nijedan ne potiskuje drugi.
func TestRucniPopisIPopisProgramaZajedno(t *testing.T) {
	koren, baza := stabloSKvarom(t, glavaKvarova+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 03:00;;;ručno\n")
	pisiPopisPrograma(t, koren, glavaPrograma+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 23:00;2025-03-02 00:00;;;potvrdila susjedna letva;susjed\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	db := otvoriArhivu(t, baza)
	if v := vrijednostiNiza(t, db, "letva-dhmz-kvar"); !slices.Equal(v, []float64{91, 91, 79, 77}) {
		t.Errorf("u kvar je odvojeno %v, a treba [91 91 79 77]", v)
	}
	if v := vrijednostiNiza(t, db, "letva-dhmz"); len(v) != 8 {
		t.Errorf("u telemetriji ostalo %d zapisa, a treba 8: %v", len(v), v)
	}
}

// Kad program redak makne (operater je oznaku obrisao kao pogrešnu), iduća
// gradnja vraća retke u izvorni niz, a niz -kvar nestaje.
func TestPopisProgramaMaknutVracaRetke(t *testing.T) {
	koren, baza := stabloSKvarom(t, "")
	pisiPopisPrograma(t, koren, glavaPrograma+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 03:00;;;;oznaka\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	pisiPopisPrograma(t, koren, glavaPrograma)
	iz, err := Izgradi(koren, baza, "aljmas", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.Sirotani) != 0 {
		t.Errorf("nakon micanja retka ostao sirotan: %+v", iz.Sirotani)
	}
	db := otvoriArhivu(t, baza)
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

// Pokvaren popis programa zaustavi gradnju i provjeru sirotana kao i ručni,
// a greška kaže koja je datoteka kriva.
func TestPokvarenPopisPrograma(t *testing.T) {
	koren, baza := stabloSKvarom(t, "")
	pisiPopisPrograma(t, koren, glavaPrograma+"aljmas;letva-dhmz;vodostaj;;;;;;oznaka\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err == nil || !strings.Contains(err.Error(), datotekaKvarovaPrograma) {
		t.Errorf("pokvaren popis programa: %v", err)
	}
	if _, err := Sirotani(nil, koren); err == nil || !strings.Contains(err.Error(), datotekaKvarovaPrograma) {
		t.Errorf("provjera sirotana s pokvarenim popisom programa: %v", err)
	}
}

func TestCitanjePopisaPrograma(t *testing.T) {
	koren := t.TempDir()
	pisiPopisPrograma(t, koren, glavaPrograma+"aljmas;letva-dhmz;vodostaj;2025-03-01;;;;;susjed\n")
	kv, err := citajKvarove(koren)
	if err != nil || len(kv["aljmas"]) != 1 {
		t.Errorf("samo popis programa: %v, %v", kv, err)
	}
	if err := os.Chmod(filepath.Join(koren, datotekaKvarovaPrograma), 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := citajKvarove(koren); err == nil {
		t.Error("popis programa koji se ne da otvoriti nije javio grešku")
	}
}

// Što program napiše, gradnja pročita i odvoji, a CitajKvarovePrograma
// pročita natrag isto: hrvatski izvor u lokalnom satu, mađarski u UTC-u,
// oznaka koja traje bez kraja.
func TestPisanjePopisaPrograma(t *testing.T) {
	koren, baza := stabloSKvarom(t, "")
	do := time.Date(2025, 3, 1, 2, 0, 0, 0, time.UTC) // 3 h po zagrebačkom
	kvarovi := []KvarPrograma{
		{Letva: "aljmas", Izvor: "vituki", Velicina: "vodostaj", Od: time.Date(2025, 3, 1, 5, 0, 0, 0, time.UTC), Razlog: RazlogOznaka},
		{Letva: "aljmas", Izvor: "letva-dhmz", Velicina: "vodostaj", Od: time.Date(2025, 3, 1, 1, 0, 0, 0, time.UTC), Do: &do,
			Napomena: "potvrdila susjedna letva; zapis", Razlog: RazlogSusjed},
	}
	if err := PisiKvarovePrograma(koren, kvarovi); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(koren, datotekaKvarovaPrograma))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 03:00;;;") ||
		!strings.Contains(string(b), "aljmas;vituki;vodostaj;2025-03-01 05:00;;;;") || !strings.Contains(string(b), "ne uređuje se ručno") {
		t.Errorf("popis programa:\n%s", b)
	}
	natrag, err := CitajKvarovePrograma(koren)
	if err != nil || len(natrag) != 2 {
		t.Fatalf("pročitano natrag %+v %v", natrag, err)
	}
	PoredajKvarovePrograma(kvarovi)
	for i := range kvarovi {
		if !natrag[i].Od.Equal(kvarovi[i].Od) || (natrag[i].Do == nil) != (kvarovi[i].Do == nil) ||
			natrag[i].Napomena != kvarovi[i].Napomena || natrag[i].Razlog != kvarovi[i].Razlog {
			t.Errorf("redak %d: napisano %+v, pročitano %+v", i, kvarovi[i], natrag[i])
		}
	}
	if !natrag[0].Do.Equal(do) {
		t.Errorf("kraj kvara %v, želim %v", natrag[0].Do, do)
	}
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	if v := vrijednostiNiza(t, otvoriArhivu(t, baza), "letva-dhmz-kvar"); !slices.Equal(v, []float64{91, 91}) {
		t.Errorf("gradnja je po napisanom popisu odvojila %v, a treba [91 91]", v)
	}
}

// KaoUPopisu odreže sekunde, kao što ih odreže i datoteka.
func TestKvarKaoUPopisu(t *testing.T) {
	od := time.Date(2025, 3, 1, 14, 23, 41, 0, time.UTC)
	k := KvarPrograma{Letva: "aljmas", Izvor: "letva-dhmz", Velicina: "vodostaj", Od: od, Razlog: RazlogOznaka}.KaoUPopisu()
	if !k.Od.Equal(od.Truncate(time.Minute)) || k.Do != nil {
		t.Errorf("kao u popisu: %+v", k)
	}
}

// Pisanje odbija redak bez letve i redak s izvorom kvara, a ne ostavi pola
// popisa kad se datoteka ne da napisati.
func TestPisanjePopisaProgramaOdbija(t *testing.T) {
	koren := t.TempDir()
	od := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, k := range []KvarPrograma{
		{Izvor: "letva-dhmz", Velicina: "vodostaj", Od: od},
		{Letva: "aljmas", Izvor: "letva-dhmz-kvar", Velicina: "vodostaj", Od: od},
	} {
		if err := PisiKvarovePrograma(koren, []KvarPrograma{k}); err == nil {
			t.Errorf("napisan je redak %+v", k)
		}
	}
	if _, err := os.Stat(filepath.Join(koren, datotekaKvarovaPrograma)); !os.IsNotExist(err) {
		t.Errorf("odbijen popis ostao je na disku: %v", err)
	}
	if err := PisiKvarovePrograma(filepath.Join(koren, "nema"), nil); err == nil {
		t.Error("popis u mapu koje nema napisan je bez greške")
	}
	// mapa na mjestu popisa: privremena se napiše, a zamjena ne uspije
	if err := os.Mkdir(filepath.Join(koren, datotekaKvarovaPrograma), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(koren, datotekaKvarovaPrograma, "x"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := PisiKvarovePrograma(koren, nil); err == nil {
		t.Error("zamjena popisa koja ne uspije prošla je bez greške")
	}
	if _, err := os.Stat(filepath.Join(koren, datotekaKvarovaPrograma+".nova")); !os.IsNotExist(err) {
		t.Errorf("privremeni popis ostao je na disku: %v", err)
	}
}

// Pokvaren popis programa CitajKvarovePrograma javlja s brojem retka.
func TestCitajKvarovePrograma(t *testing.T) {
	koren := t.TempDir()
	if kv, err := CitajKvarovePrograma(koren); err != nil || kv != nil {
		t.Errorf("bez popisa: %v %v", kv, err)
	}
	for _, redak := range []string{
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;\n",
		"aljmas;letva-dhmz;vodostaj;jučer;;;;;susjed\n",
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;sutra;;;;susjed\n",
		"aljmas;\"letva-dhmz;vodostaj\n",
	} {
		pisiPopisPrograma(t, koren, glavaPrograma+redak)
		if _, err := CitajKvarovePrograma(koren); err == nil || !strings.Contains(err.Error(), datotekaKvarovaPrograma) {
			t.Errorf("redak %q: %v", redak, err)
		}
	}
	pisiPopisPrograma(t, koren, "")
	if kv, err := CitajKvarovePrograma(koren); err != nil || len(kv) != 0 {
		t.Errorf("prazan popis: %v %v", kv, err)
	}
	if err := os.Chmod(filepath.Join(koren, datotekaKvarovaPrograma), 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := CitajKvarovePrograma(koren); err == nil {
		t.Error("popis koji se ne da otvoriti prošao je")
	}
}

// Satni nizovi letve su iz stabla, bez nizova kvara i bez dnevnih.
func TestSatniNizoviLetve(t *testing.T) {
	koren, _ := stabloSKvarom(t, "")
	d := filepath.Join(koren, "dunav", "aljmas")
	for _, ime := range []string{"aljmas_letva-dhmz-kvar_vodostaj_satni_2025.csv", "aljmas_letva-dhmz_vodostaj_dnevni_2025.csv"} {
		if err := os.WriteFile(filepath.Join(d, ime), []byte("vrijeme_utc;vodostaj_cm\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	n, err := SatniNizoviLetve(koren, "aljmas")
	want := []NizLetve{{"his2000", "vodostaj"}, {"letva-dhmz", "vodostaj"}}
	if err != nil || !slices.Equal(n, want) {
		t.Errorf("satni nizovi %v %v, želim %v", n, err, want)
	}
	if _, err := SatniNizoviLetve(filepath.Join(koren, "nema"), "aljmas"); err == nil {
		t.Error("stablo kojeg nema prošlo je bez greške")
	}
}
