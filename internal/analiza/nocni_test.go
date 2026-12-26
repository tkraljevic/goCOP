package analiza

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Sve vrijednosti u ovim provjerama su izmišljene.

// sadaNocnog je trenutak noćnog slaganja u testovima: 28. 9. 2026. u 2 h
// po našem vremenu, dva dana nakon prvog dana izdanja.
var sadaNocnog = pocetakIzdanih.Add(48 * time.Hour)

// nocniUlaz je ulaz s prognozama, uz letvu zeta s podacima u arhivi, a bez
// uloge, i dva dnevna srednjaka bete na kraju rujna 2026.
func nocniUlaz(t *testing.T) Ulaz {
	t.Helper()
	u := ulazSPrognozama(t)
	dan := pocetakIzdanih.Unix() + 86400
	u.Arhiva = novaArhiva(t, punjenje+punjenjeTocaka+satiAlfe()+fmt.Sprintf(`
INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost) VALUES
	('zeta', 'vodostaj', 'satni', %d, 50, 'geolux', 'trenutna', 99),
	('beta', 'vodostaj', 'dnevni', %d, 140, 'his2000', 'srednjak', 0),
	('beta', 'vodostaj', 'dnevni', %d, 141, 'his2000', 'srednjak', 0);`, dan, dan, dan+86400))
	u.Letve = append(u.Letve, Letva{Sifra: "zeta", Naziv: "Zeta", Rijeka: "Sava", Drzava: "HR"})
	return u
}

// sadrzajZipa su datoteke ZIP-a redom kojim su upisane, sa sadržajem i
// načinom sažimanja.
type sadrzajZipa struct {
	imena    []string
	datoteke map[string][]byte
	metode   map[string]uint16
}

func raspakiraj(t *testing.T, put string) sadrzajZipa {
	t.Helper()
	z, err := zip.OpenReader(put)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	s := sadrzajZipa{datoteke: map[string][]byte{}, metode: map[string]uint16{}}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		s.imena = append(s.imena, f.Name)
		s.datoteke[f.Name], s.metode[f.Name] = b, f.Method
	}
	return s
}

// otpakiraj je sadržaj datoteke sažete gzipom.
func otpakiraj(t *testing.T, b []byte) string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func imenaMape(t *testing.T, mapa string) []string {
	t.Helper()
	ulazi, err := os.ReadDir(mapa)
	if err != nil {
		t.Fatal(err)
	}
	var imena []string
	for _, u := range ulazi {
		imena = append(imena, u.Name())
	}
	return imena
}

// provjeriKazalo uspoređuje kazalo.sha256 s datotekama paketa: svaka osim
// kazala ima redak s pravim otiskom.
func provjeriKazalo(t *testing.T, paket string) {
	t.Helper()
	kazalo, err := os.ReadFile(filepath.Join(paket, "kazalo.sha256"))
	if err != nil {
		t.Fatal(err)
	}
	var zeli strings.Builder
	for _, ime := range imenaMape(t, paket) {
		if ime == "kazalo.sha256" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(paket, ime))
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(b)
		fmt.Fprintf(&zeli, "%s  %s\n", hex.EncodeToString(h[:]), ime)
	}
	if string(kazalo) != zeli.String() {
		t.Errorf("kazalo.sha256:\n%s\nželim:\n%s", kazalo, zeli.String())
	}
}

// Noćni paket nosi iste datoteke kao paket letava s ulogom bez otisaka,
// osim izdanih, koje su po mjesecu izdanja. Uz njega su svježi ZIP s
// prozorom od 30 dana do ponoći i kazalo. U prvom dijelu su procitaj_me,
// dnevnik slaganja i R skripte. Iduće slaganje zamijeni paket i počisti
// radnu mapu slaganja koje je puklo.
func TestSloziNocni(t *testing.T) {
	u := nocniUlaz(t)
	var dnevnik strings.Builder
	u.Dnevnik = &dnevnik
	rMapa := t.TempDir()
	for ime, sadrzaj := range map[string]string{"podaci.R": "x <- 1\n", "opis.txt": "nije skripta"} {
		if err := os.WriteFile(filepath.Join(rMapa, ime), []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(rMapa, "mapa.R"), 0o700); err != nil {
		t.Fatal(err)
	}
	mapa := filepath.Join(t.TempDir(), "noćni")
	sazetak, err := SloziNocni(context.Background(), u, mapa, Nocni{Sada: sadaNocnog, Verzija: "9.9.9-proba", RSkripte: rMapa})
	if err != nil {
		t.Fatal(err)
	}
	if sazetak[KljucDijelova] != 1 || sazetak[KljucBezUloge] != 1 || sazetak[KljucIzvanRegistra] != 1 {
		t.Errorf("sažetak %v", sazetak)
	}
	paket := filepath.Join(mapa, MapaNocnog)
	if got := imenaMape(t, mapa); !slices.Equal(got, []string{MapaNocnog}) {
		t.Errorf("u mapi je %v", got)
	}
	if got := imenaMape(t, paket); !slices.Equal(got, []string{"analiza_2026-09-28_01.zip", "kazalo.sha256", "svjeze_2026-09-28.zip"}) {
		t.Errorf("u paketu je %v", got)
	}
	provjeriPrava(t, paket)
	provjeriKazalo(t, paket)

	ref := t.TempDir()
	u.Dnevnik, u.SamoSUlogom, u.BezOtisaka = nil, true, true
	if _, err := Slozi(context.Background(), u, ref); err != nil {
		t.Fatal(err)
	}
	dio := raspakiraj(t, filepath.Join(paket, "analiza_2026-09-28_01.zip"))
	for _, ime := range imenaMape(t, ref) {
		b, err := os.ReadFile(filepath.Join(ref, ime))
		if err != nil {
			t.Fatal(err)
		}
		if ime == "izdane.csv.gz" {
			if got := otpakiraj(t, dio.datoteke["izdane_2026-09.csv.gz"]); got != otpakiraj(t, b) {
				t.Errorf("izdane_2026-09.csv.gz:\n%s\nželim:\n%s", got, otpakiraj(t, b))
			}
			continue
		}
		if !bytes.Equal(dio.datoteke[ime], b) {
			t.Errorf("%s u dijelu nije kao u paketu:\n%s", ime, dio.datoteke[ime])
		}
		if zeli := map[bool]uint16{false: zip.Deflate, true: zip.Store}[sazeto(ime)]; dio.metode[ime] != zeli {
			t.Errorf("%s: sažimanje %d, želim %d", ime, dio.metode[ime], zeli)
		}
	}
	for _, ime := range []string{"otisci.csv", "izdane.csv.gz", "R/opis.txt", "R/mapa.R"} {
		if _, ima := dio.datoteke[ime]; ima {
			t.Errorf("u dijelu je %s", ime)
		}
	}
	if string(dio.datoteke["R/podaci.R"]) != "x <- 1\n" || !slices.Equal(dio.imena[:3], []string{"procitaj_me.txt", "dnevnik_slaganja.txt", "R/podaci.R"}) {
		t.Errorf("početak prvog dijela %v", dio.imena)
	}
	if string(dio.datoteke["dnevnik_slaganja.txt"]) != dnevnik.String() || !strings.Contains(dnevnik.String(), "model ne uzima zapis letve") {
		t.Errorf("dnevnik slaganja:\n%s\nželim:\n%s", dio.datoteke["dnevnik_slaganja.txt"], dnevnik.String())
	}
	if strings.Contains(string(dio.datoteke["letve.csv"]), "zeta") {
		t.Errorf("letva bez uloge je u paketu:\n%s", dio.datoteke["letve.csv"])
	}
	procitajMe := string(dio.datoteke["procitaj_me.txt"])
	for _, mora := range []string{"Složen 28. 9. 2026. u 02:00 (naše vrijeme), program goCOP 9.9.9-proba.",
		"\nanaliza_2026-09-28_01.zip\n  procitaj_me.txt\n  dnevnik_slaganja.txt\n  R/podaci.R\n",
		"svjeze_2026-09-28.zip je mali ZIP sa zadnjih 30 dana: od 2026-08-28T22:00:00Z do 2026-09-27T22:00:00Z",
		"od 29. 8. do 27. 9. 2026. po našem vremenu", "R skripte su u mapi R/", "prozor dira redak popisa kvarova"} {
		if !strings.Contains(procitajMe, mora) {
			t.Errorf("u procitaj_me nema %q:\n%s", mora, procitajMe)
		}
	}

	svjezi := raspakiraj(t, filepath.Join(paket, "svjeze_2026-09-28.zip"))
	if !slices.Equal(svjezi.imena, []string{"satni_svjeze.csv.gz", "dnevni_svjeze.csv.gz", "kvarovi.csv", "prozor.csv"}) {
		t.Errorf("u svježem ZIP-u je %v", svjezi.imena)
	}
	satni := otpakiraj(t, svjezi.datoteke["satni_svjeze.csv.gz"])
	if strings.Contains(satni, "1970-") || !strings.Contains(satni, ",2026-09-25T03:00:00Z,") || strings.Count(satni, "\n") < 5 {
		t.Errorf("satni_svjeze.csv.gz:\n%s", satni)
	}
	if dnevni := otpakiraj(t, svjezi.datoteke["dnevni_svjeze.csv.gz"]); dnevni !=
		"letva,velicina,datum,dan_po,vrijednost,izvor,vrsta,tocnost,kakvoca\nbeta,vodostaj,2026-09-27,utc,140,his2000,srednjak,0,ovjereno\n" {
		t.Errorf("dnevni_svjeze.csv.gz:\n%s", dnevni)
	}
	if kvarovi, err := os.ReadFile(filepath.Join(ref, "kvarovi.csv")); err != nil || !bytes.Equal(svjezi.datoteke["kvarovi.csv"], kvarovi) {
		t.Errorf("kvarovi.csv svježeg ZIP-a:\n%s", svjezi.datoteke["kvarovi.csv"])
	}
	if got := string(svjezi.datoteke["prozor.csv"]); got != "od_utc,do_utc,datum_od,datum_do\n2026-08-28T22:00:00Z,2026-09-27T22:00:00Z,2026-08-29,2026-09-28\n" {
		t.Errorf("prozor.csv %q", got)
	}

	// iduće slaganje: novi paket zamijeni stari, zaostala radna mapa se briše
	if err := os.MkdirAll(filepath.Join(mapa, ".slaganje-123", "sirovo"), 0o700); err != nil {
		t.Fatal(err)
	}
	u.Dnevnik = nil
	if _, err := SloziNocni(context.Background(), u, mapa, Nocni{Sada: sadaNocnog.Add(24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if got := imenaMape(t, mapa); !slices.Equal(got, []string{MapaNocnog}) {
		t.Errorf("nakon drugog slaganja u mapi je %v", got)
	}
	if got := imenaMape(t, paket); !slices.Equal(got, []string{"analiza_2026-09-29_01.zip", "kazalo.sha256", "svjeze_2026-09-29.zip"}) {
		t.Errorf("nakon drugog slaganja u paketu je %v", got)
	}
	drugi := raspakiraj(t, filepath.Join(paket, "analiza_2026-09-29_01.zip"))
	if !strings.Contains(string(drugi.datoteke["procitaj_me.txt"]), "R skripti nema") {
		t.Errorf("procitaj_me bez R skripti:\n%s", drugi.datoteke["procitaj_me.txt"])
	}
}

// provjeriPrava: mapa paketa je samo za vlasnika (0700), a datoteke 0600.
func provjeriPrava(t *testing.T, paket string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	if fi, err := os.Stat(paket); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("prava mape paketa: %v %v", fi.Mode(), err)
	}
	for _, ime := range imenaMape(t, paket) {
		if fi, err := os.Stat(filepath.Join(paket, ime)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("prava %s: %v %v", ime, fi.Mode(), err)
		}
	}
}

// Uz malu granicu svaka veća datoteka ide u svoj dio, a dnevnik to kaže.
// Svaka datoteka je u točno jednom dijelu, procitaj_me nabraja dijelove
// kakvi jesu, a mapa R skripti koja se ne da pročitati ne zaustavlja paket.
func TestSloziNocniDijelovi(t *testing.T) {
	staro := granicaDijela
	granicaDijela = 300
	t.Cleanup(func() { granicaDijela = staro })
	mapa := t.TempDir()
	if _, err := SloziNocni(context.Background(), nocniUlaz(t), mapa,
		Nocni{Sada: sadaNocnog, RSkripte: filepath.Join(t.TempDir(), "nema")}); err != nil {
		t.Fatal(err)
	}
	paket := filepath.Join(mapa, MapaNocnog)
	provjeriKazalo(t, paket)
	imena := imenaMape(t, paket)
	if len(imena) < 5 {
		t.Fatalf("u paketu je %v", imena)
	}
	prvi := raspakiraj(t, filepath.Join(paket, imena[0]))
	var popis strings.Builder
	vidjeno := map[string]int{}
	for _, ime := range imena[:len(imena)-2] {
		d := raspakiraj(t, filepath.Join(paket, ime))
		fmt.Fprintf(&popis, "\n%s\n", ime)
		for _, f := range d.imena {
			fmt.Fprintf(&popis, "  %s\n", f)
			vidjeno[f]++
		}
	}
	procitajMe := string(prvi.datoteke["procitaj_me.txt"])
	if !strings.Contains(procitajMe, popis.String()) || !strings.Contains(procitajMe, "R skripti nema") {
		t.Errorf("procitaj_me ne nabraja dijelove:\n%s\nželim:\n%s", procitajMe, popis.String())
	}
	for f, n := range vidjeno {
		if n != 1 {
			t.Errorf("%s je u %d dijelova", f, n)
		}
	}
	dnevnik := string(prvi.datoteke["dnevnik_slaganja.txt"])
	if !strings.Contains(dnevnik, "izvori.csv (0 MB) veća je od dijela, pa ide sama u svoj dio") ||
		!strings.Contains(dnevnik, "R skripte se ne daju pročitati") || vidjeno["izdane_2026-09.csv.gz"] != 1 {
		t.Errorf("dnevnik slaganja:\n%s", dnevnik)
	}
}

// Datoteke se raspoređuju od najveće prema manjoj u prvi dio u koji stanu;
// prve ostaju u prvom dijelu, a veća od granice ide sama u svoj dio.
func TestRasporedi(t *testing.T) {
	st := func(ime string, v int64) stavka { return stavka{ime: ime, velicina: v} }
	got := rasporedi([]stavka{st("p", 10)}, []stavka{st("e", 5), st("a", 50), st("c", 25), st("d", 200), st("b", 30), st("f", 5)}, 100)
	var imena []string
	for _, d := range got {
		var dio []string
		for _, s := range d {
			dio = append(dio, s.ime)
		}
		imena = append(imena, strings.Join(dio, ","))
	}
	if want := []string{"p,a,b,e,f", "d", "c"}; !slices.Equal(imena, want) {
		t.Errorf("raspored %v, želim %v", imena, want)
	}
}

// zapisiGz piše sadržaj u datoteku sažetu gzipom.
func zapisiGz(t *testing.T, put, sadrzaj string) {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	if _, err := gz.Write([]byte(sadrzaj)); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(put, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// zamijeniSlozi zamijeni slaganje paketa onim koji u mapu piše zadane
// datoteke (.gz sažete).
func zamijeniSlozi(t *testing.T, datoteke map[string]string) {
	t.Helper()
	staro := slozi
	slozi = func(_ context.Context, _ Ulaz, mapa string) (Sazetak, error) {
		if err := os.Mkdir(mapa, 0o700); err != nil {
			return nil, err
		}
		for ime, sadrzaj := range datoteke {
			if sazeto(ime) {
				zapisiGz(t, filepath.Join(mapa, ime), sadrzaj)
			} else if err := os.WriteFile(filepath.Join(mapa, ime), []byte(sadrzaj), 0o600); err != nil {
				return nil, err
			}
		}
		return Sazetak{}, nil
	}
	t.Cleanup(func() { slozi = staro })
}

// datotekeProbe su izmišljene datoteke paketa oko granica svježeg prozora i
// s izdanjima u dva mjeseca.
func datotekeProbe() map[string]string {
	return map[string]string{
		"satni.csv.gz": "letva,velicina,vrijeme_utc,vrijednost\n" +
			"a,vodostaj,2026-08-28T21:59:59Z,1\n" +
			"a,vodostaj,2026-08-28T22:00:00Z,2\n" +
			"a,vodostaj,2026-09-27T21:59:59Z,3\n" +
			"a,vodostaj,2026-09-27T22:00:00Z,4\n",
		"dnevni.csv.gz": "letva,datum,vrijednost\na,2026-08-28,1\na,2026-08-29,2\na,2026-09-27,3\na,2026-09-28,4\n",
		"izdane.csv.gz": "izdano_utc,letva\n2026-08-31T23:00:00Z,a\n2026-09-01T00:00:00Z,a\n2026-08-01T00:00:00Z,b\n",
		"kvarovi.csv":   "letva\n",
	}
}

// Svježi ZIP uzima retke od početka prozora do kraja, bez kraja; izdane idu
// po mjesecu izdanja u UTC-u.
func TestSloziNocniGranice(t *testing.T) {
	zamijeniSlozi(t, datotekeProbe())
	mapa := t.TempDir()
	sazetak, err := SloziNocni(context.Background(), Ulaz{}, mapa, Nocni{Sada: sadaNocnog})
	if err != nil || sazetak[KljucDijelova] != 1 {
		t.Fatalf("%v %v", sazetak, err)
	}
	paket := filepath.Join(mapa, MapaNocnog)
	svjezi := raspakiraj(t, filepath.Join(paket, "svjeze_2026-09-28.zip"))
	if got := otpakiraj(t, svjezi.datoteke["satni_svjeze.csv.gz"]); got !=
		"letva,velicina,vrijeme_utc,vrijednost\na,vodostaj,2026-08-28T22:00:00Z,2\na,vodostaj,2026-09-27T21:59:59Z,3\n" {
		t.Errorf("satni_svjeze.csv.gz:\n%s", got)
	}
	if got := otpakiraj(t, svjezi.datoteke["dnevni_svjeze.csv.gz"]); got != "letva,datum,vrijednost\na,2026-08-29,2\na,2026-09-27,3\n" {
		t.Errorf("dnevni_svjeze.csv.gz:\n%s", got)
	}
	dio := raspakiraj(t, filepath.Join(paket, "analiza_2026-09-28_01.zip"))
	if got := otpakiraj(t, dio.datoteke["izdane_2026-08.csv.gz"]); got != "izdano_utc,letva\n2026-08-31T23:00:00Z,a\n2026-08-01T00:00:00Z,b\n" {
		t.Errorf("izdane_2026-08.csv.gz:\n%s", got)
	}
	if got := otpakiraj(t, dio.datoteke["izdane_2026-09.csv.gz"]); got != "izdano_utc,letva\n2026-09-01T00:00:00Z,a\n" {
		t.Errorf("izdane_2026-09.csv.gz:\n%s", got)
	}
}

// Kad slaganje pukne, stari paket ostaje, a radne mape nema.
func TestSloziNocniGreske(t *testing.T) {
	ctx := context.Background()
	if _, err := SloziNocni(ctx, Ulaz{}, "noćni", Nocni{}); err == nil || !strings.Contains(err.Error(), "nije puna staza") {
		t.Errorf("relativna mapa: %v", err)
	}
	u := noviUlaz(t)
	if _, err := SloziNocni(ctx, u, filepath.Join(u.Stablo, "noćni"), Nocni{}); err == nil || !strings.Contains(err.Error(), "u mapi podataka") {
		t.Errorf("mapa u stablu: %v", err)
	}
	if _, err := os.Stat(filepath.Join(u.Stablo, "noćni")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("u stablu je napravljena mapa: %v", err)
	}
	u.Snijeg = nil
	mapa := t.TempDir()
	if _, err := SloziNocni(ctx, u, mapa, Nocni{}); !errors.Is(err, ErrNemaSnijega) {
		t.Errorf("bez snijega: %v", err)
	}
	if got := imenaMape(t, mapa); len(got) != 0 {
		t.Errorf("nakon greške u mapi je %v", got)
	}

	for ime, izmjena := range map[string]func(map[string]string){
		"bez satnog":        func(d map[string]string) { delete(d, "satni.csv.gz") },
		"dnevni bez datuma": func(d map[string]string) { d["dnevni.csv.gz"] = "letva\n" },
		"krivo izdanje":     func(d map[string]string) { d["izdane.csv.gz"] = "izdano_utc\njučer\n" },
	} {
		d := datotekeProbe()
		izmjena(d)
		zamijeniSlozi(t, d)
		mapa := t.TempDir()
		if _, err := SloziNocni(ctx, Ulaz{}, mapa, Nocni{Sada: sadaNocnog}); err == nil {
			t.Errorf("%s: bez greške", ime)
		}
		if got := imenaMape(t, mapa); len(got) != 0 {
			t.Errorf("%s: nakon greške u mapi je %v", ime, got)
		}
	}
}

// Stari paket koji se ne da maknuti ostaje, a slaganje javlja grešku.
func TestSloziNocniStariSeNeMice(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("prava mape ovdje ne priječe premještanje")
	}
	zamijeniSlozi(t, datotekeProbe())
	mapa := t.TempDir()
	stari := filepath.Join(mapa, MapaNocnog)
	if err := os.MkdirAll(filepath.Join(stari, "stari.zip"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stari, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(stari, 0o700) // da TempDir može počistiti
	})
	if _, err := SloziNocni(context.Background(), Ulaz{}, mapa, Nocni{Sada: sadaNocnog}); err == nil {
		t.Error("stari paket koji se ne da maknuti nije zaustavio slaganje")
	}
	if got := imenaMape(t, stari); !slices.Equal(got, []string{"stari.zip"}) {
		t.Errorf("u starom paketu je %v", got)
	}
}

// Datoteka paketa koja se ne da pročitati zaustavlja slaganje.
func TestSloziNocniNecitljivaDatoteka(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("prava datoteke ovdje ne priječe čitanje")
	}
	staro := slozi
	slozi = func(ctx context.Context, u Ulaz, mapa string) (Sazetak, error) {
		zamijeniSlozi(t, datotekeProbe())
		sazetak, err := slozi(ctx, u, mapa)
		slozi = staro
		if err == nil {
			err = os.WriteFile(filepath.Join(mapa, "zakljucana.csv"), nil, 0o000)
		}
		return sazetak, err
	}
	t.Cleanup(func() { slozi = staro })
	if _, err := SloziNocni(context.Background(), Ulaz{}, t.TempDir(), Nocni{Sada: sadaNocnog}); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("nečitljiva datoteka: %v", err)
	}
}

// Radna mapa nastaje u mapi koja se da napraviti, a slaganje koje je puklo
// ostavlja radnu mapu koja se mora dati obrisati.
func TestPripremiNocnu(t *testing.T) {
	datoteka := filepath.Join(t.TempDir(), "datoteka")
	if err := os.WriteFile(datoteka, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := pripremiNocnu("", filepath.Join(datoteka, "noćni")); err == nil {
		t.Error("mapa ispod datoteke prošla je")
	}
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		return
	}
	zakljucana := t.TempDir()
	if err := os.MkdirAll(filepath.Join(zakljucana, ".slaganje-7", "pod"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{filepath.Join(zakljucana, ".slaganje-7"), zakljucana} {
		if err := os.Chmod(m, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(m, 0o700) // da TempDir može počistiti
		})
		if _, err := pripremiNocnu("", zakljucana); err == nil {
			t.Errorf("zaključana %s prošla je", m)
		}
	}
}

// Greške čitanja i pisanja datoteka paketa.
func TestNocniDatotekeGreske(t *testing.T) {
	ctx := context.Background()
	mapa := t.TempDir()
	put := func(ime string) string { return filepath.Join(mapa, ime) }
	zapisiGz(t, put("satni.csv.gz"), "letva,vrijeme_utc\na,1\nb,2,3\n")
	zapisiGz(t, put("prazna.csv.gz"), "")
	if err := os.WriteFile(put("gola.csv"), []byte("letva\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	izdane := func(sadrzaj string, gz bool, postoji ...string) string {
		m := t.TempDir()
		if gz {
			zapisiGz(t, filepath.Join(m, "izdane.csv.gz"), sadrzaj)
		} else if err := os.WriteFile(filepath.Join(m, "izdane.csv.gz"), []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, ime := range postoji {
			if err := os.WriteFile(filepath.Join(m, ime), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return m
	}
	zip := func(put string, stavke ...stavka) error {
		_, err := zapisiZip(ctx, put, stavke, time.Time{})
		return err
	}
	for ime, err := range map[string]error{
		"nema datoteke":         izdvoji(ctx, put("nema.csv.gz"), mapa, "a.csv.gz", "vrijeme_utc", "", ""),
		"nije gzip":             izdvoji(ctx, put("gola.csv"), mapa, "b.csv.gz", "vrijeme_utc", "", ""),
		"prazna":                izdvoji(ctx, put("prazna.csv.gz"), mapa, "c.csv.gz", "vrijeme_utc", "", ""),
		"nema stupca":           izdvoji(ctx, put("satni.csv.gz"), mapa, "d.csv.gz", "datum", "", ""),
		"cilj postoji":          izdvoji(ctx, put("satni.csv.gz"), mapa, "gola.csv", "vrijeme_utc", "", ""),
		"pokvaren redak":        izdvoji(ctx, put("satni.csv.gz"), mapa, "e.csv.gz", "vrijeme_utc", "0", "9"),
		"prozor postoji":        zapisiProzor(izdane("", true, "prozor.csv"), "a"),
		"izdane nisu gzip":      podijeliIzdane(ctx, izdane("izdano_utc\n", false)),
		"izdane bez stupca":     podijeliIzdane(ctx, izdane("letva\na\n", true)),
		"mjesec postoji":        podijeliIzdane(ctx, izdane("izdano_utc\n2026-09-01T00:00:00Z\n", true, "izdane_2026-09.csv.gz")),
		"datoteka postoji":      zapisiDatoteku(put("gola.csv"), nil),
		"ZIP postoji":           zip(put("gola.csv")),
		"stavke nema":           zip(put("f.zip"), stavka{ime: "x", put: put("nema")}),
		"veličina bez datoteke": func() error { _, err := velicinaUZipu("x", put("nema")); return err }(),
		"raspored bez paketa":   func() error { _, err := (&nocni{sirovo: put("nema")}).rasporedi(); return err }(),
		"korak":                 redom(func() error { return nil }, func() error { return io.ErrUnexpectedEOF }, nil),
	} {
		if err == nil {
			t.Errorf("%s: bez greške", ime)
		}
	}
	prekinut, prekini := context.WithCancel(ctx)
	prekini()
	if err := izdvoji(prekinut, put("satni.csv.gz"), mapa, "g.csv.gz", "vrijeme_utc", "", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("prekid: %v", err)
	}
	if err := podijeliIzdane(ctx, put("nema")); err != nil {
		t.Errorf("bez izdanih: %v", err)
	}
}

// Novi paket sjeda na mjesto starog; kad ne sjedne, stari se vrati, a stari
// koji se ne da maknuti ostaje.
func TestZamijeni(t *testing.T) {
	mapa := t.TempDir()
	put := func(ime string) string { return filepath.Join(mapa, ime) }
	for _, m := range []string{"novi/n", "cilj/c", "radna/staro/s"} {
		if err := os.MkdirAll(put(m), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := zamijeni(put("novi"), put("cilj"), put("radna")); err == nil || !slices.Equal(imenaMape(t, put("cilj")), []string{"c"}) {
		t.Errorf("staro zauzeto: %v", err)
	}
	if err := os.RemoveAll(put("radna/staro")); err != nil {
		t.Fatal(err)
	}
	if err := zamijeni(put("nema"), put("cilj"), put("radna")); err == nil || !slices.Equal(imenaMape(t, put("cilj")), []string{"c"}) {
		t.Errorf("novog nema: %v", err)
	}
	if err := zamijeni(put("novi"), put("cilj"), put("radna")); err != nil || !slices.Equal(imenaMape(t, put("cilj")), []string{"n"}) ||
		!slices.Equal(imenaMape(t, put("radna/staro")), []string{"c"}) {
		t.Errorf("zamjena: %v", err)
	}
	if err := zamijeni(put("cilj"), put("drugi"), put("prazna")); err != nil || !slices.Equal(imenaMape(t, put("drugi")), []string{"n"}) {
		t.Errorf("bez starog: %v", err)
	}
}
