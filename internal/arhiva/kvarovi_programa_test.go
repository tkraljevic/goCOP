package arhiva

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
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

// Redak bilješke pokriva jednu minutu (početak je i kraj) i izdvaja samo
// vrijednost iz te minute.
func TestRedakBiljeskeIzdvajaJednuVrijednost(t *testing.T) {
	koren, baza := stabloSKvarom(t, "")
	pisiPopisPrograma(t, koren, glavaPrograma+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 02:00;;;očitanje u bazi: procjena;"+RazlogBiljeska+"\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	db := otvoriArhivu(t, baza)
	if v := vrijednostiNiza(t, db, "letva-dhmz-kvar"); !slices.Equal(v, []float64{91}) {
		t.Errorf("u kvar je odvojeno %v, a treba [91]", v)
	}
	if v := vrijednostiNiza(t, db, "letva-dhmz"); len(v) != 11 {
		t.Errorf("u nizu je ostalo %d zapisa, a treba 11", len(v))
	}
}

// VrsteNiza su vrste u kojima niz letve ima datoteku, poredane i bez
// ponavljanja; stablo koje se ne da pročitati javi grešku.
func TestVrsteNiza(t *testing.T) {
	koren := t.TempDir()
	d := filepath.Join(koren, "dunav", "proba")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, ime := range []string{"proba_cop-rucno_vodostaj_satni_2025.csv", "proba_cop-rucno_vodostaj_satni_2026.csv",
		"proba_cop-rucno_vodostaj_dnevni_2026.csv", "proba_cop-rucno_protok_tjedni_2026.csv", "proba_cop_vodostaj_mjesecni_2026.csv"} {
		if err := os.WriteFile(filepath.Join(d, ime), []byte("vrijeme;vrijednost\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if v, err := VrsteNiza(koren, "proba", "cop-rucno", "vodostaj"); err != nil || !slices.Equal(v, []string{"dnevni", "satni"}) {
		t.Errorf("vrste %v, greška %v", v, err)
	}
	if v, err := VrsteNiza(koren, "proba", "rhmz", "vodostaj"); err != nil || len(v) != 0 {
		t.Errorf("niz bez datoteke: %v %v", v, err)
	}
	if _, err := VrsteNiza(filepath.Join(koren, "nema"), "proba", "cop-rucno", "vodostaj"); err == nil {
		t.Error("stablo kojeg nema bez greške")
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
	db := otvoriArhivu(t, baza)
	if v := vrijednostiNiza(t, db, "letva-dhmz-kvar"); !slices.Equal(v, []float64{91, 91}) {
		t.Fatalf("prije micanja u kvar je odvojeno %v, a treba [91 91]", v)
	}
	pisiPopisPrograma(t, koren, glavaPrograma)
	iz, err := Izgradi(koren, baza, "aljmas", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.Sirotani) != 0 {
		t.Errorf("nakon micanja retka ostao sirotan: %+v", iz.Sirotani)
	}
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

// Pokvaren popis zaustavi gradnju i provjeru sirotana, a greška kaže koja je
// datoteka kriva. Nije greška stabla, pa se gradnja ponavlja idući krug.
func TestPokvarenPopisPrograma(t *testing.T) {
	koren, baza := stabloSKvarom(t, "")
	pisiPopisPrograma(t, koren, glavaPrograma+"aljmas;letva-dhmz;vodostaj;;;;;;oznaka\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err == nil || !strings.Contains(err.Error(), datotekaKvarovaPrograma) || jeGreskaStabla(err) {
		t.Errorf("pokvaren popis programa: %v", err)
	}
	if _, err := Sirotani(otvoriArhivu(t, baza), koren); err == nil || !strings.Contains(err.Error(), datotekaKvarovaPrograma) {
		t.Errorf("provjera sirotana s pokvarenim popisom programa: %v", err)
	}
	pisiPopisPrograma(t, koren, glavaPrograma)
	if err := os.WriteFile(filepath.Join(koren, datotekaKvarova), []byte(glavaKvarova+"aljmas;letva-dhmz;vodostaj;;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "aljmas", nil); err == nil || !strings.HasPrefix(err.Error(), datotekaKvarova+": ") || jeGreskaStabla(err) {
		t.Errorf("pokvaren ručni popis: %v", err)
	}
}

func TestCitanjePopisaPrograma(t *testing.T) {
	koren := t.TempDir()
	pisiPopisPrograma(t, koren, glavaPrograma+"aljmas;letva-dhmz;vodostaj;2025-03-01;;;;;susjed\n")
	kv, err := citajKvarove(koren)
	if err != nil || len(kv["aljmas"]) != 1 {
		t.Errorf("samo popis programa: %v, %v", kv, err)
	}
	bezPrava(t, filepath.Join(koren, datotekaKvarovaPrograma), 0o000)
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
			natrag[i].Napomena != kvarovi[i].KaoUPopisu().Napomena || natrag[i].Razlog != kvarovi[i].Razlog {
			t.Errorf("redak %d: napisano %+v, pročitano %+v", i, kvarovi[i], natrag[i])
		}
	}
	if !natrag[0].Do.Equal(do) || natrag[0].Napomena != "potvrdila susjedna letva, zapis" || natrag[0].Susjed() != "" {
		t.Errorf("kraj kvara %v, želim %v", natrag[0].Do, do)
	}
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	if v := vrijednostiNiza(t, otvoriArhivu(t, baza), "letva-dhmz-kvar"); !slices.Equal(v, []float64{91, 91}) {
		t.Errorf("gradnja je po napisanom popisu odvojila %v, a treba [91 91]", v)
	}
}

// Šifru susjeda ima samo redak s razlogom susjed i napomenom programa.
func TestSusjedKvaraPrograma(t *testing.T) {
	for _, k := range []struct {
		k    KvarPrograma
		want string
	}{
		{KvarPrograma{Napomena: NapomenaSusjeda + "gornji-brod", Razlog: RazlogSusjed}, "gornji-brod"},
		{KvarPrograma{Napomena: NapomenaSusjeda + "gornji-brod", Razlog: RazlogOznaka}, ""},
		{KvarPrograma{Napomena: "ručno", Razlog: RazlogSusjed}, ""},
	} {
		if got := k.k.Susjed(); got != k.want {
			t.Errorf("susjed %+v: %q, želim %q", k.k, got, k.want)
		}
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
	if ostalo, err := filepath.Glob(filepath.Join(koren, "."+datotekaKvarovaPrograma+"-*")); err != nil || len(ostalo) != 0 {
		t.Errorf("privremeni popis ostao je na disku: %v %v", ostalo, err)
	}
}

// Popis koji gradnja ne bi primila ne upisuje se, a stari ostaje. Novi
// popis zadrži prava zatečenog, a napomena ne smije pokvariti stupce.
func TestPisanjePopisaProvjeraIPrava(t *testing.T) {
	koren := t.TempDir()
	put := filepath.Join(koren, datotekaKvarovaPrograma)
	staro := glavaPrograma + "aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;;;;;oznaka\n"
	pisiPopisPrograma(t, koren, staro)
	if err := os.Chmod(put, 0o600); err != nil {
		t.Fatal(err)
	}
	od := time.Date(2025, 3, 1, 5, 0, 0, 0, time.UTC)
	prije := od.Add(-time.Hour)
	krivi := KvarPrograma{Letva: "aljmas", Izvor: "letva-dhmz", Velicina: "vodostaj", Od: od, Do: &prije, Razlog: RazlogSusjed}
	if err := PisiKvarovePrograma(koren, []KvarPrograma{krivi}); err == nil || !strings.Contains(err.Error(), "ostaje stari") {
		t.Errorf("popis s krajem prije početka: %v", err)
	}
	if b, err := os.ReadFile(put); err != nil || string(b) != staro {
		t.Errorf("stari popis nije ostao: %q %v", b, err)
	}
	if k := krivi.KaoUPopisu(); k.Do == nil || !k.Do.Equal(k.Od) {
		t.Errorf("kraj prije početka kao u popisu: %+v", k)
	}
	napomena := KvarPrograma{Letva: "aljmas", Izvor: "letva-dhmz", Velicina: "vodostaj", Od: od,
		Napomena: "uređaj \"zaglavio\"; javio Ivo\r\nnovi red", Razlog: RazlogOznaka}
	if err := PisiKvarovePrograma(koren, []KvarPrograma{napomena}); err != nil {
		t.Fatal(err)
	}
	natrag, err := CitajKvarovePrograma(koren)
	if err != nil || len(natrag) != 1 || natrag[0].Napomena != "uređaj 'zaglavio', javio Ivo novi red" {
		t.Errorf("napomena %+v %v", natrag, err)
	}
	if fi, err := os.Stat(put); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Errorf("prava novog popisa: %v %v", fi.Mode(), err)
	}
}

// Pokvaren popis programa CitajKvarovePrograma javlja s brojem retka.
func TestCitajKvarovePrograma(t *testing.T) {
	koren := t.TempDir()
	if kv, err := CitajKvarovePrograma(koren); err != nil || kv != nil {
		t.Errorf("bez popisa: %v %v", kv, err)
	}
	for _, redak := range []string{
		"aljmas;letva-dhmz;vodostaj\n",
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
	// Ručno uređen popis čita se kao u gradnji: prazni retci, osam stupaca,
	// sekunde i sam datum (do do kraja dana).
	pisiPopisPrograma(t, koren, glavaPrograma+"\n;;\n\ufeffaljmas ; letva-dhmz ;vodostaj;2025-03-01 02:00:30;2025-03-01;;;rukom\n")
	kv, err := CitajKvarovePrograma(koren)
	if err != nil || len(kv) != 1 || kv[0].Letva != "aljmas" || kv[0].Izvor != "letva-dhmz" || kv[0].Razlog != "" ||
		!kv[0].Od.Equal(time.Date(2025, 3, 1, 2, 0, 30, 0, Zagreb)) || !kv[0].Do.Equal(time.Date(2025, 3, 1, 23, 59, 59, 0, Zagreb)) {
		t.Errorf("ručno uređen popis: %+v %v", kv, err)
	}
	bezPrava(t, filepath.Join(koren, datotekaKvarovaPrograma), 0o000)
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

// Pogada drži zapis kao gradnja: isti izvor, od i do uključeni, bez početka
// ili kraja nema granice, a raspon suzuje na vrijednosti u njemu.
func TestPogada(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2025, 3, 1, h, 0, 0, 0, time.UTC) }
	do := sat(12)
	dolje, gore := 300.0, 400.0
	k := KvarPrograma{Izvor: "letva-hv", Od: sat(10), Do: &do, Najmanje: &dolje, Najvise: &gore}
	for _, s := range []struct {
		izvor string
		kad   time.Time
		v     float64
		drzi  bool
	}{
		{"letva-hv", sat(10), 300, true}, {"letva-hv", sat(12), 400, true}, {"letva-hv", sat(9), 350, false},
		{"letva-hv", sat(13), 350, false}, {"letva-hv", sat(11), 299, false}, {"letva-hv", sat(11), 401, false},
		{"hv-uzivo", sat(11), 350, false},
	} {
		if g := k.Pogada(s.izvor, s.kad, s.v); g != s.drzi {
			t.Errorf("%s u %v s %v: %v, želim %v", s.izvor, s.kad, s.v, g, s.drzi)
		}
	}
	if !(KvarPrograma{Izvor: "letva-hv"}).Pogada("letva-hv", sat(1), 1e6) {
		t.Error("redak bez granica ne drži zapis")
	}
}

// Ručni popis čita se kao popis programa, bez razloga; bez datoteke je
// prazan, a pokvaren javlja grešku s imenom datoteke.
func TestCitajRucneKvarove(t *testing.T) {
	koren := t.TempDir()
	if kv, err := CitajRucneKvarove(koren); err != nil || kv != nil {
		t.Errorf("bez popisa: %v %v", kv, err)
	}
	put := filepath.Join(koren, datotekaKvarova)
	if err := os.WriteFile(put, []byte(glavaPrograma+"aljmas;letva-dhmz;vodostaj;;2025-03-01 02:00;;;ručno;oznaka\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	kv, err := CitajRucneKvarove(koren)
	if err != nil || len(kv) != 1 || !kv[0].Od.IsZero() || kv[0].Razlog != "" || kv[0].Napomena != "ručno" {
		t.Errorf("ručni popis %+v %v", kv, err)
	}
	if err := os.WriteFile(put, []byte(glavaPrograma+"aljmas\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := CitajRucneKvarove(koren); err == nil || !strings.Contains(err.Error(), datotekaKvarova) {
		t.Errorf("pokvaren ručni popis: %v", err)
	}
}

// Dva retka su ista u popisu kad bi u datoteci stajala jednako: sekunde i
// znakovi koje napomena ne smije imati ne mijenjaju ništa, a drugi početak,
// kraj ili raspon mijenjaju.
func TestIstiUPopisu(t *testing.T) {
	od, do := time.Date(2026, 11, 20, 6, 0, 0, 0, time.UTC), time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	dolje, gore, vise := 349.0, 351.0, 356.0
	a := KvarPrograma{Letva: "proba", Izvor: "letva-hv", Velicina: "vodostaj", Od: od, Do: &do, Najmanje: &dolje, Najvise: &gore,
		Napomena: "kvar; provjera", Razlog: RazlogOznaka}
	b := a
	b.Od, b.Napomena = od.Add(20*time.Second), "kvar, provjera"
	if !a.IstiUPopisu(b) {
		t.Error("isti redak u popisu razlikuje se")
	}
	kasnije := od.Add(time.Hour)
	for ime, izmijeni := range map[string]func(*KvarPrograma){
		"početak":     func(k *KvarPrograma) { k.Od = kasnije },
		"kraj":        func(k *KvarPrograma) { k.Do = nil },
		"raspon":      func(k *KvarPrograma) { k.Najvise = &vise },
		"bez raspona": func(k *KvarPrograma) { k.Najmanje, k.Najvise = nil, nil },
		"razlog":      func(k *KvarPrograma) { k.Razlog = RazlogSusjed },
	} {
		c := a
		izmijeni(&c)
		if a.IstiUPopisu(c) {
			t.Errorf("%s: drukčiji redak je isti u popisu", ime)
		}
	}
}

// KakoUStablu daje točno onu vrijednost koju gradnja poslije upisa pročita,
// pa raspon retka popisa pogodi i protok s više od šest decimala.
func TestKakoUStablu(t *testing.T) {
	koren := t.TempDir()
	kad := time.Date(2026, 11, 20, 5, 0, 0, 0, time.UTC)
	for _, v := range []float64{-200, 0, 950.12345678, 1.0 / 3} {
		if _, err := Upisi(koren, "dunav", "proba", "vituki", "protok", "satni", []Redak{{Vrijeme: kad, Vrijednost: v}}); err != nil {
			t.Fatal(err)
		}
		r, err := PostojeciRedci(koren, "dunav", "proba", "vituki", "protok", "satni")
		if err != nil || len(r) != 1 || r[0].Vrijednost != KakoUStablu(v) {
			t.Errorf("%v: u stablu %+v (%v), KakoUStablu %v", v, r, err, KakoUStablu(v))
		}
	}
}
