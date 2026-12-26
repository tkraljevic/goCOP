package izvori

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/uvoz/godisnjak"
)

// Uvoz datoteke dopunjuje zatečeni niz istog izvora, a zamijeni ga samo na
// izričit izbor. Prije je letva s mjesecima satnih vrijednosti poslije
// uvoza jednog dana imala samo taj dan. Letve i brojke su izmišljene.

// pegelJSON slaže izvoz PEGELONLINE-a iz parova vrijeme, vrijednost.
func pegelJSON(parovi ...string) []Datoteka {
	var r []string
	for i := 0; i+1 < len(parovi); i += 2 {
		r = append(r, fmt.Sprintf(`{"timestamp":%q,"value":%s}`, parovi[i], parovi[i+1]))
	}
	return []Datoteka{{Ime: "izvoz.json", Sadrzaj: []byte("[" + strings.Join(r, ",") + "]")}}
}

// zateceniSati upiše n satnih vrijednosti od zadanog trenutka.
func zateceniSati(t *testing.T, koren, izvor string, od time.Time, n int) {
	t.Helper()
	var r []arhiva.Redak
	for i := range n {
		r = append(r, arhiva.Redak{Vrijeme: od.Add(time.Duration(i) * time.Hour), Vrijednost: 100})
	}
	if _, err := arhiva.Upisi(koren, "dunav", "primjerovo", izvor, "vodostaj", "satni", r); err != nil {
		t.Fatal(err)
	}
}

// vrijednostiNiza čita niz iz stabla po trenutku (UTC, bez sekundi).
func vrijednostiNiza(t *testing.T, koren, izvor, velicina, vrsta string) map[string]float64 {
	t.Helper()
	r, err := arhiva.PostojeciRedci(koren, "dunav", "primjerovo", izvor, velicina, vrsta)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, x := range r {
		out[x.Vrijeme.UTC().Format("2006-01-02 15:04")] = x.Vrijednost
	}
	return out
}

func uvozPrimjerovo(koren string) Zadatak {
	return Zadatak{Koren: koren, Sliv: "dunav", Letva: "primjerovo"}
}

func TestUvozJednogDanaDopunjujeNiz(t *testing.T) {
	koren := t.TempDir()
	zateceniSati(t, koren, "pegelonline", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 4800)
	kvarovi := filepath.Join(koren, "dunav", "primjerovo", "kvarovi.csv")
	if err := os.WriteFile(kvarovi, []byte("izmišljeni zapis o kvaru\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// isti sat s drugom vrijednošću, isti sat s istom i jedan novi
	dat := pegelJSON("2026-01-05T10:00:00Z", "250", "2026-01-05T11:00:00Z", "100", "2026-08-01T00:00:00Z", "300")
	z := uvozPrimjerovo(koren)
	z.Probno = true
	ishod, _, err := uvezi(t, "pegelonline", dat, z)
	if err != nil {
		t.Fatal(err)
	}
	if len(ishod.Nizovi) != 1 {
		t.Fatalf("pregled nema niza: %+v", ishod)
	}
	n := ishod.Nizovi[0]
	if n.Velicina != "vodostaj" || n.Vrsta != "satni" || n.Zateceno != 4800 || n.Novih != 1 || n.Promijenjenih != 1 || n.Ostaje() != 4799 || n.Nestaje != 4798 {
		t.Errorf("pregled: %+v", n)
	}
	if g := vrijednostiNiza(t, koren, "pegelonline", "vodostaj", "satni"); len(g) != 4800 {
		t.Fatalf("pregled je dirao niz: %d", len(g))
	}

	z.Probno = false
	_, dnevnik, err := uvezi(t, "pegelonline", dat, z)
	if err != nil {
		t.Fatal(err)
	}
	g := vrijednostiNiza(t, koren, "pegelonline", "vodostaj", "satni")
	if len(g) != 4801 {
		t.Fatalf("poslije uvoza je %d vrijednosti, očekivano 4801", len(g))
	}
	if g["2026-01-05 10:00"] != 250 || g["2026-01-05 09:00"] != 100 || g["2026-08-01 00:00"] != 300 {
		t.Errorf("krive vrijednosti: %v %v %v", g["2026-01-05 10:00"], g["2026-01-05 09:00"], g["2026-08-01 00:00"])
	}
	if !strings.Contains(dnevnik, "vodostaj, satni: novih 1, promijenjenih 1, ostaje kako je bilo 4799") {
		t.Errorf("dnevnik:\n%s", dnevnik)
	}
	if b, err := os.ReadFile(kvarovi); err != nil || string(b) != "izmišljeni zapis o kvaru\n" {
		t.Errorf("popis kvarova je diran: %q %v", b, err)
	}
}

func TestUvozZamjenaNaIzricitIzbor(t *testing.T) {
	koren := t.TempDir()
	zateceniSati(t, koren, "pegelonline", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 48)
	z := uvozPrimjerovo(koren)
	z.Zamijeni = true
	ishod, dnevnik, err := uvezi(t, "pegelonline", pegelJSON("2026-01-01T10:00:00Z", "250"), z)
	if err != nil {
		t.Fatal(err)
	}
	if g := vrijednostiNiza(t, koren, "pegelonline", "vodostaj", "satni"); len(g) != 1 || g["2026-01-01 10:00"] != 250 {
		t.Errorf("zamjena je ostavila %v", g)
	}
	if ishod.Nizovi[0].Nestaje != 47 || !strings.Contains(dnevnik, "vodostaj, satni: zamjena, nestaje 47 vrijednosti (01.01.2026. – 03.01.2026.)") {
		t.Errorf("zamjena ne kaže što nestaje: %+v\n%s", ishod.Nizovi[0], dnevnik)
	}
}

// Rupa u zatečenom nizu popuni se, a ona u datoteci ne briše ništa.
func TestUvozPopunjavaRupu(t *testing.T) {
	koren := t.TempDir()
	zateceniSati(t, koren, "pegelonline", time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), 3)
	z := uvozPrimjerovo(koren)
	for _, dat := range [][]Datoteka{
		pegelJSON("2026-03-01T08:00:00Z", "120"),
		pegelJSON("2026-03-01T01:00:00Z", "101", "2026-03-01T05:00:00Z", "110"),
	} {
		if _, _, err := uvezi(t, "pegelonline", dat, z); err != nil {
			t.Fatal(err)
		}
	}
	g := vrijednostiNiza(t, koren, "pegelonline", "vodostaj", "satni")
	want := map[string]float64{"2026-03-01 00:00": 100, "2026-03-01 01:00": 101, "2026-03-01 02:00": 100, "2026-03-01 05:00": 110, "2026-03-01 08:00": 120}
	if fmt.Sprint(g) != fmt.Sprint(want) {
		t.Errorf("niz %v, očekivano %v", g, want)
	}
}

// Isti trenutak zapisan s ljetnim, zimskim i svjetskim pomakom jedan je sat,
// a oko promjene sata susjedni sati ostaju svaki svoj.
func TestUvozLjetnoIZimskoVrijeme(t *testing.T) {
	koren := t.TempDir()
	z := uvozPrimjerovo(koren)
	koraci := [][]Datoteka{
		pegelJSON("2026-07-01T06:00:00Z", "10", "2026-03-29T00:00:00Z", "20", "2026-03-29T01:00:00Z", "21", "2026-10-24T23:00:00Z", "30", "2026-10-25T02:00:00Z", "32"),
		pegelJSON("2026-07-01T08:00:00+02:00", "11", "2026-03-29T03:00:00+02:00", "22", "2026-10-25T03:00:00+01:00", "33"),
	}
	for _, dat := range koraci {
		if _, _, err := uvezi(t, "pegelonline", dat, z); err != nil {
			t.Fatal(err)
		}
	}
	g := vrijednostiNiza(t, koren, "pegelonline", "vodostaj", "satni")
	want := map[string]float64{"2026-07-01 06:00": 11, "2026-03-29 00:00": 20, "2026-03-29 01:00": 22, "2026-10-24 23:00": 30, "2026-10-25 02:00": 33}
	if fmt.Sprint(g) != fmt.Sprint(want) {
		t.Errorf("niz %v, očekivano %v", g, want)
	}
	// ponovljen uvoz iste datoteke ne mijenja ništa
	z.Probno = true
	ishod, _, err := uvezi(t, "pegelonline", koraci[1], z)
	if err != nil || ishod.Nizovi[0].Novih != 0 || ishod.Nizovi[0].Promijenjenih != 0 {
		t.Errorf("ponovljen uvoz: %+v %v", ishod.Nizovi, err)
	}
}

// Isto vrijedi za protok i temperaturu: eHYD, GKD i SEBA.
func TestUvozDopunjujeProtokITemperaturu(t *testing.T) {
	koren := t.TempDir()
	dan := func(d int) time.Time { return time.Date(2023, 12, d, 0, 0, 0, 0, time.UTC) }
	dnevni := []arhiva.Redak{{Vrijeme: dan(30), PoDanu: true, Vrijednost: 5}, {Vrijeme: dan(31), PoDanu: true, Vrijednost: 6}}
	sat := time.Date(2024, 12, 31, 12, 0, 0, 0, time.UTC)
	satni := []arhiva.Redak{{Vrijeme: sat, Vrijednost: 7}}
	for _, n := range []struct {
		izvor, velicina, vrsta string
		redci                  []arhiva.Redak
	}{
		{"ehyd", "protok", "srednjak", dnevni}, {"gkd", "protok", "srednjak", dnevni},
		{"geolux-seba", "vodostaj", "satni", satni}, {"geolux-seba", "temperatura", "satni", satni},
	} {
		if _, err := arhiva.Upisi(koren, "dunav", "primjerovo", n.izvor, n.velicina, n.vrsta, n.redci); err != nil {
			t.Fatal(err)
		}
	}
	z := uvozPrimjerovo(koren)
	z.Velicina = "protok"
	gkdZIP := zipSa(t, map[string]string{"niz.csv": "Messstellen-Name:;Primjer\nMessstellen-Nr.:;1\n\nDatum;Mittelwert;Maximum;Minimum;Prüfstatus\n2024-01-01;328;;;Geprueft\n"})
	for kod, dat := range map[string][]Datoteka{
		"ehyd": {{Ime: "a.csv", Sadrzaj: ehydDatoteka("T")}},
		"gkd":  {{Ime: "a.zip", Sadrzaj: gkdZIP}},
		"seba": {{Ime: "a.csv", Sadrzaj: []byte(sebaGlava + "2025-01-01 12:00,5,1.234,8.2\n")}},
	} {
		if _, _, err := uvezi(t, kod, dat, z); err != nil {
			t.Fatalf("%s: %v", kod, err)
		}
	}
	for _, n := range []struct {
		izvor, velicina, vrsta string
		koliko                 int
	}{{"ehyd", "protok", "srednjak", 4}, {"gkd", "protok", "srednjak", 3}, {"geolux-seba", "vodostaj", "satni", 2}, {"geolux-seba", "temperatura", "satni", 2}} {
		if g := vrijednostiNiza(t, koren, n.izvor, n.velicina, n.vrsta); len(g) != n.koliko {
			t.Errorf("%s %s: %d vrijednosti, očekivano %d: %v", n.izvor, n.velicina, len(g), n.koliko, g)
		}
	}
}

// Niz koji se ne da pročitati do kraja, ili uz vrijednost nosi još nešto
// (oznaku kakvoće), dopuna ne prepisuje. Tada nije zapisan ni prvi od dva
// niza iste datoteke, a pregled kaže što ne valja.
func TestUvozNeDiraNizKojiSeNeDaProcitati(t *testing.T) {
	koren := t.TempDir()
	mapa := filepath.Join(koren, "dunav", "primjerovo")
	if err := os.MkdirAll(mapa, 0o755); err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(mapa, "primjerovo_geolux-seba_temperatura_satni_2024.csv")
	zateceno := "vrijeme_utc;temperatura_c;kakvoca\n2024-05-01 07:00:00;12.5;sumnjivo\n"
	if err := os.WriteFile(put, []byte(zateceno), 0o644); err != nil {
		t.Fatal(err)
	}
	dat := []Datoteka{{Ime: "a.csv", Sadrzaj: []byte(sebaGlava + "2025-01-01 12:00,5,1.234,8.2\n")}}
	z := uvozPrimjerovo(koren)
	if _, _, err := uvezi(t, "seba", dat, z); err == nil || !strings.Contains(err.Error(), "sumnjivo") {
		t.Errorf("dopuna je prošla: %v", err)
	}
	if d := datoteke(t, koren); len(d) != 1 {
		t.Errorf("zapisano je dio uvoza: %v", d)
	}
	if b, err := os.ReadFile(put); err != nil || string(b) != zateceno {
		t.Errorf("niz je promijenjen: %q %v", b, err)
	}
	z.Probno = true
	ishod, _, err := uvezi(t, "seba", dat, z)
	if err != nil || len(ishod.Nizovi) != 2 || !strings.Contains(ishod.Nizovi[1].Greska, "sumnjivo") {
		t.Fatalf("pregled ne kaže što ne valja: %+v %v", ishod.Nizovi, err)
	}
	z.Probno, z.Zamijeni = false, true
	_, dnevnik, err := uvezi(t, "seba", dat, z)
	if err != nil || !strings.Contains(dnevnik, "temperatura, satni: zamjena; koliko vrijednosti nestaje ne zna se") {
		t.Errorf("zamjena: %v\n%s", err, dnevnik)
	}
}

// Pregled godišnjaka nosi iste brojke po letvi kao i pregled ostalih izvora.
func TestIshodGodisnjaka(t *testing.T) {
	g := godisnjak.Ishod{Letve: []string{"primjerovo"}, Zapisano: []string{"put"},
		Nizovi: []godisnjak.Niz{{Letva: "primjerovo", RazlikaUpisa: arhiva.RazlikaUpisa{Zateceno: 3, Novih: 2}, Greska: "krivo"}}}
	i := ishodGodisnjaka(g)
	if len(i.Nizovi) != 1 || strings.Join(i.Letve, ",") != "primjerovo" || strings.Join(i.Zapisano, ",") != "put" {
		t.Fatalf("ishod: %+v", i)
	}
	if n := i.Nizovi[0]; n.Letva != "primjerovo" || n.Velicina != "vodostaj" || n.Vrsta != "srednjak" || n.Zateceno != 3 || n.Novih != 2 || n.Greska != "krivo" {
		t.Errorf("niz: %+v", n)
	}
}

// Kad upis padne na drugom nizu, prvi je zapisan cijeli, drugi ostaje kakav
// je bio, a ponovljen uvoz dovrši posao.
func TestUvozKojiPadneNaPola(t *testing.T) {
	koren := t.TempDir()
	zatecena := []arhiva.Redak{{Vrijeme: time.Date(2025, 1, 1, 6, 0, 0, 0, time.UTC), Vrijednost: 7}}
	put, err := arhiva.Upisi(koren, "dunav", "primjerovo", "geolux-seba", "temperatura", "satni", zatecena)
	if err != nil {
		t.Fatal(err)
	}
	// na mjestu privremene datoteke stoji mapa, pa se niz ne da zapisati
	zapreka := put + ".nova"
	if err := os.MkdirAll(filepath.Join(zapreka, "unutra"), 0o755); err != nil {
		t.Fatal(err)
	}
	dat := []Datoteka{{Ime: "a.csv", Sadrzaj: []byte(sebaGlava + "2025-01-01 12:00,5,1.234,8.2\n")}}
	ishod, _, err := uvezi(t, "seba", dat, uvozPrimjerovo(koren))
	if err == nil || !strings.Contains(err.Error(), "niz „temperatura, satni” nije zapisan i ostao je kakav je bio (zapisano prije njega: 1)") {
		t.Errorf("greška: %v", err)
	}
	if len(ishod.Zapisano) != 1 || len(vrijednostiNiza(t, koren, "geolux-seba", "vodostaj", "satni")) != 1 {
		t.Errorf("zapisano: %v", ishod.Zapisano)
	}
	if g := vrijednostiNiza(t, koren, "geolux-seba", "temperatura", "satni"); len(g) != 1 || g["2025-01-01 06:00"] != 7 {
		t.Errorf("stara temperatura: %v", g)
	}
	if err := os.RemoveAll(zapreka); err != nil {
		t.Fatal(err)
	}
	if _, _, err := uvezi(t, "seba", dat, uvozPrimjerovo(koren)); err != nil {
		t.Fatal(err)
	}
	if g := vrijednostiNiza(t, koren, "geolux-seba", "temperatura", "satni"); len(g) != 2 {
		t.Errorf("poslije ponovljenog uvoza: %v", g)
	}
}
