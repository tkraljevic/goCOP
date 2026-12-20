package analiza

import (
	"context"
	"os"
	"path/filepath"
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
	for ime, mapa := range map[string]string{
		"prazna":          "",
		"relativna":       "paket",
		"stablo":          u.Stablo,
		"u stablu":        filepath.Join(u.Stablo, "paket"),
		"u stablu, ..":    filepath.Join(u.Stablo, "drava", "..", "paket"),
		"nije prazna":     puna,
		"nije mapa":       datoteka,
		"nema mape iznad": filepath.Join(t.TempDir(), "a", "b"),
	} {
		if _, err := SloziArhivu(context.Background(), u, mapa); err == nil {
			t.Errorf("%s: mapa %q prošla", ime, mapa)
		}
	}
	if b, err := os.ReadFile(filepath.Join(u.Stablo, "kvarovi.csv")); err != nil || !strings.Contains(string(b), "kriv uređaj") {
		t.Errorf("popis kvarova u stablu se promijenio: %v", err)
	}
	if !uMapi("/a/b", "/a/b/c") || uMapi("/a/b", "/a/bc") || uMapi("/a/b", "/a") {
		t.Error("uMapi")
	}
	if got := stvarnaStaza("/nema/takve/mape/paket"); got != "/nema/takve/mape/paket" {
		t.Errorf("stvarnaStaza %q", got)
	}
}

// Paket nastaje pod svojim imenom tek kad je cijeli složen: mapa koje nije
// bilo nastane, a kad slaganje padne, ne ostaje ni ona ni privremena mapa.
func TestSloziArhivuCijeliIliNista(t *testing.T) {
	iznad := t.TempDir()
	mapa := filepath.Join(iznad, "paket")
	if _, err := SloziArhivu(context.Background(), noviUlaz(t), mapa); err != nil {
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
	drugi := filepath.Join(iznad, "drugi")
	if _, err := SloziArhivu(context.Background(), u, drugi); err == nil {
		t.Fatal("arhiva bez izvora prošla")
	}
	ulazi, err := os.ReadDir(iznad)
	if err != nil || len(ulazi) != 1 || ulazi[0].Name() != "paket" {
		t.Errorf("iza pada ostalo: %v %v", ulazi, err)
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

// Na mjesto paketa ne ide ništa kad tamo stoji mapa koja nije prazna.
func TestPreimenujNePrepisuje(t *testing.T) {
	iznad := t.TempDir()
	mapa := filepath.Join(iznad, "paket")
	if err := os.MkdirAll(filepath.Join(mapa, "pod"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := preimenuj(t.TempDir(), mapa); err == nil {
		t.Error("prepisana mapa koja nije prazna")
	}
}
