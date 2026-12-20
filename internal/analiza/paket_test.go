package analiza

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gocop/internal/arhiva"
)

// Mapa u koju paket ne smije ići odbija se prije ičega, a stablo ostaje
// netaknuto.
func TestSloziArhivuOdbijaMapu(t *testing.T) {
	u := noviUlaz(t)
	puna := t.TempDir()
	if err := os.WriteFile(filepath.Join(puna, "stari.csv"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	datoteka := filepath.Join(t.TempDir(), "datoteka")
	if err := os.WriteFile(datoteka, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ ime, mapa, zeli string }{
		{"prazna", "", "nije puna staza"},
		{"relativna", "paket", "nije puna staza"},
		{"stablo", u.Stablo, "u mapi podataka"},
		{"u stablu", filepath.Join(u.Stablo, "paket"), "u mapi podataka"},
		{"u stablu, ..", filepath.Join(u.Stablo, "drava", "..", "paket"), "u mapi podataka"},
		{"nije prazna", puna, "nije prazna"},
		{"nije mapa", datoteka, "datoteka"},
	} {
		if _, err := SloziArhivu(context.Background(), u, c.mapa); err == nil || !strings.Contains(err.Error(), c.zeli) {
			t.Errorf("%s: mapa %q: %v", c.ime, c.mapa, err)
		}
	}
	if _, err := SloziArhivu(context.Background(), u, filepath.Join(t.TempDir(), "a", "b")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("nema mape iznad: %v", err)
	}
	for ime, mapa := range drugiPutovi(t, u.Stablo) {
		if _, err := SloziArhivu(context.Background(), u, filepath.Join(mapa, "paket")); err == nil || !strings.Contains(err.Error(), "u mapi podataka") {
			t.Errorf("%s: %v", ime, err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(u.Stablo, "kvarovi.csv")); err != nil || !strings.Contains(string(b), "kriv uređaj") {
		t.Errorf("popis kvarova u stablu se promijenio: %v", err)
	}
	if uMapi(filepath.Join(u.Stablo, "nema"), u.Stablo) {
		t.Error("mapa koje nema sadrži stablo")
	}
	if got := bezPoveznica("/nema/takve/mape"); got != "/nema/takve/mape" {
		t.Errorf("bezPoveznica %q", got)
	}
}

// drugiPutovi su drugi putovi do mape podataka i do mape u njoj: poveznica,
// a gdje disk to dopušta i druga velika i mala slova i put kroz
// /System/Volumes/Data.
func drugiPutovi(t *testing.T, stablo string) map[string]string {
	t.Helper()
	putovi := map[string]string{
		"poveznica na stablo":      filepath.Join(t.TempDir(), "veza"),
		"poveznica na mapu stabla": filepath.Join(t.TempDir(), "veza"),
	}
	if err := os.Symlink(stablo, putovi["poveznica na stablo"]); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(stablo, "drava"), putovi["poveznica na mapu stabla"]); err != nil {
		t.Fatal(err)
	}
	stvarno, err := filepath.EvalSymlinks(stablo)
	if err != nil {
		t.Fatal(err)
	}
	for ime, put := range map[string]string{
		"velika slova":         strings.ToUpper(stvarno),
		"/System/Volumes/Data": filepath.Join("/System/Volumes/Data", stvarno),
	} {
		if istaMapa(put, stablo) {
			putovi[ime] = put
		} else {
			t.Logf("%s: disk ne daje drugi put do iste mape", ime)
		}
	}
	return putovi
}

func istaMapa(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	return err == nil && os.SameFile(fa, fb)
}

// Relativna mapa podataka čita se iz radne mape u trenutku poziva: paket u
// njoj se odbija, a paket izvan nje nosi njezine popise kvarova.
func TestSloziArhivuRelativnoStablo(t *testing.T) {
	u := noviUlaz(t)
	t.Chdir(filepath.Dir(u.Stablo))
	puno := u.Stablo
	u.Stablo = filepath.Base(puno)
	if _, err := SloziArhivu(context.Background(), u, filepath.Join(puno, "paket")); err == nil || !strings.Contains(err.Error(), "u mapi podataka") {
		t.Errorf("paket u relativnoj mapi podataka: %v", err)
	}
	sazetak, err := SloziArhivu(context.Background(), u, filepath.Join(t.TempDir(), "paket"))
	if err != nil || sazetak["kvarovi.csv"] != 5 || sazetak["satni.csv.gz"] != 2 {
		t.Errorf("%v %v", sazetak, err)
	}
}

// Paket nastaje pod svojim imenom tek kad je cijeli složen: mapa koje nije
// bilo nastane i kad joj ime završava kosom crtom, privremene mape koje je
// ostavilo slaganje koje je puklo nestanu, a kad slaganje padne, ne ostaje
// ni paket ni privremena mapa.
func TestSloziArhivuCijeliIliNista(t *testing.T) {
	iznad := t.TempDir()
	for _, ime := range []string{".paket-123/x", ".paket-moje/x"} {
		if err := os.MkdirAll(filepath.Join(iznad, ime), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(iznad, ".paket-456"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	mapa := filepath.Join(iznad, "paket")
	if _, err := SloziArhivu(context.Background(), noviUlaz(t), mapa+string(filepath.Separator)); err != nil {
		t.Fatal(err)
	}
	if ulazi, err := os.ReadDir(mapa); err != nil || len(ulazi) != 9 {
		t.Errorf("paket ima %d datoteka: %v", len(ulazi), err)
	}
	if fi, err := os.Stat(filepath.Join(mapa, "satni.csv.gz")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("prava datoteke: %v %v", fi, err)
	}
	u := noviUlaz(t)
	u.Arhiva = novaArhiva(t, punjenje+"DROP TABLE izvori;")
	if _, err := SloziArhivu(context.Background(), u, filepath.Join(iznad, "drugi")); err == nil {
		t.Fatal("arhiva bez izvora prošla")
	}
	ulazi, err := os.ReadDir(iznad)
	var imena []string
	for _, u := range ulazi {
		imena = append(imena, u.Name())
	}
	if err != nil || strings.Join(imena, " ") != ".paket-456 .paket-moje paket" {
		t.Errorf("u mapi iznad: %v %v", imena, err)
	}
	for ime, zeli := range map[string]bool{".paket-1": true, ".paket-": false, ".paket-1a": false, ".paketi-1": false, "paket-1": false} {
		if zaostala(ime, "paket") != zeli {
			t.Errorf("zaostala(%q)", ime)
		}
	}
}

// Privremena mapa koja se ne da obrisati zaustavlja slaganje.
func TestSloziArhivuZaostalaSeNeBrise(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("prava mape ovdje ne priječe brisanje")
	}
	iznad := t.TempDir()
	zakljucana := filepath.Join(iznad, ".paket-7")
	if err := os.MkdirAll(filepath.Join(zakljucana, "pod"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(zakljucana, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(zakljucana, 0o700) // da TempDir može počistiti
	})
	if _, err := SloziArhivu(context.Background(), noviUlaz(t), filepath.Join(iznad, "paket")); err == nil {
		t.Error("zaključana privremena mapa nije zaustavila slaganje")
	}
}

// Letva koju arhiva ima, a registar nema, broji se u sažetku; dvostruka
// šifra u registru daje jedan redak.
func TestSloziArhivuRegistar(t *testing.T) {
	u := noviUlaz(t)
	u.Letve = []Letva{{Sifra: "beta", Naziv: "Beta"}, {Sifra: "beta", Naziv: "Beta druga"}}
	mapa := t.TempDir()
	sazetak, err := SloziArhivu(context.Background(), u, mapa)
	if err != nil {
		t.Fatal(err)
	}
	if sazetak[KljucIzvanRegistra] != 1 || sazetak["letve.csv"] != 1 {
		t.Errorf("sažetak %v", sazetak)
	}
	if letve := procitaj(t, mapa, "letve.csv"); !strings.Contains(letve, "\nbeta,Beta,") || strings.Contains(letve, "druga") {
		t.Errorf("letve.csv:\n%s", letve)
	}
}

func TestNapomeneRucnogPopisa(t *testing.T) {
	if n, err := napomeneRucnih(filepath.Join(t.TempDir(), "nema.csv")); n != nil || err != nil {
		t.Errorf("popis koji nema: %v %v", n, err)
	}
	put := filepath.Join(t.TempDir(), "kvarovi.csv")
	if err := os.WriteFile(put, []byte("glava\n\"a;b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := napomeneRucnih(put); err == nil {
		t.Error("pokvaren popis")
	}
	if err := spojiNapomene([]arhiva.KvarPrograma{{}}, nil); err == nil {
		t.Error("različit broj napomena")
	}
	if got := napomenaRetka([]string{"a", "b", "c", "d", "e", "", "", " prvo", "drugo;", ""}); got != "prvo;drugo" {
		t.Errorf("napomena %q", got)
	}
	if got := napomenaRetka([]string{"a", "b", "c", "d", "e"}); got != "" {
		t.Errorf("redak bez napomene %q", got)
	}
}

// Vodomjerenja: stupac kojeg nema, broj koji nije broj i mapa koja se ne
// da pročitati zaustavljaju slaganje.
func TestVodomjerenjaGreske(t *testing.T) {
	for ime, sadrzaj := range map[string]string{
		"nema stupca metoda":          "datum;vodostaj_cm;srednja_brzina_ms;protok_m3s\n2020-01-01;1;;2\n",
		"protok_m3s: \"x\" nije broj": "datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n2020-01-01;1;;x;krila\n",
	} {
		u := noviUlaz(t)
		put := filepath.Join(u.Stablo, "drava/alfa/hq/alfa_vodomjerenja_2022.csv")
		if err := os.WriteFile(put, []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := SloziArhivu(context.Background(), u, t.TempDir()); err == nil || !strings.Contains(err.Error(), ime) {
			t.Errorf("%s: %v", ime, err)
		}
	}
	u := noviUlaz(t)
	hq := filepath.Join(u.Stablo, "drava/beta/hq")
	if err := os.WriteFile(hq, []byte("nije mapa"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SloziArhivu(context.Background(), u, t.TempDir()); err == nil || !strings.Contains(err.Error(), "vodomjerenja.csv") {
		t.Errorf("hq koji nije mapa: %v", err)
	}
	if _, err := redVodomjerenja("a", []string{"2020-01-01"}, []int{0, 1, 2, 3, 4}); err != nil {
		t.Errorf("kratak redak: %v", err)
	}
}

// Pisač broji samo upisane retke.
func TestPisacBrojiUpisane(t *testing.T) {
	p, err := noviPisac(t.TempDir(), "a.csv", "x")
	if err != nil {
		t.Fatal(err)
	}
	p.red("1")
	p.err = os.ErrClosed
	p.red("2")
	if n, err := p.zatvori(); n != 1 || err == nil {
		t.Errorf("%d %v", n, err)
	}
}

// Na mjesto paketa ne ide ništa kad tamo stoji mapa koja nije prazna ili
// kad privremene mape nema.
func TestPredajNePrepisuje(t *testing.T) {
	iznad := t.TempDir()
	mapa := filepath.Join(iznad, "paket")
	if err := os.MkdirAll(filepath.Join(mapa, "pod"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := predaj(t.TempDir(), mapa); err == nil {
		t.Error("prepisana mapa koja nije prazna")
	}
	if err := predaj(filepath.Join(iznad, "nema"), filepath.Join(iznad, "drugi")); err == nil {
		t.Error("predana mapa koje nema")
	}
}
