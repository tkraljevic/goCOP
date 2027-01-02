package novilanac

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gocop/internal/odziv"
)

func TestDatotekeSePamteDokSeNePromijene(t *testing.T) {
	mapa := mapaParametara(t)
	d := &Datoteke{Mapa: mapa}
	prvi, err := d.Ucitaj()
	if err != nil {
		t.Fatal(err)
	}
	if drugi, err := d.Ucitaj(); err != nil || drugi != prvi {
		t.Errorf("nepromijenjena datoteka je čitana ponovno (%v)", err)
	}
	if len(prvi.OtisakLanca) != 64 || len(prvi.OtisakZamjene) != 64 || prvi.OtisakLanca == prvi.OtisakZamjene {
		t.Errorf("otisci: %q i %q", prvi.OtisakLanca, prvi.OtisakZamjene)
	}
	if err := os.Remove(datotekaVrste(t, mapa, "lanac")); err != nil {
		t.Fatal(err)
	}
	novi := lanacProbe()
	novi.Inacica = "nova inačica"
	zapisiParametre(t, mapa, "lanac", novi)
	if drugi, err := d.Ucitaj(); err != nil || drugi.Lanac.Inacica() != "nova inačica" {
		t.Errorf("nova datoteka nije učitana (%v)", err)
	}
}

func TestDatotekeKojeSeNeSmijuUzeti(t *testing.T) {
	for ime, x := range map[string]struct {
		kvari  func(mapa, lanac string) error
		poruka string
	}{
		"nema zamjena": {func(mapa, _ string) error { return os.Remove(datotekaVrste(t, mapa, "zamjena")) }, "treba i datoteka lanca i datoteka zamjena"},
		"dvije datoteke lanca": {func(mapa, lanac string) error {
			return os.Link(lanac, filepath.Join(mapa, "lanac-drugi.json.gz"))
		}, "više datoteka lanac"},
		"prekinut prijenos": {func(_, lanac string) error { return os.Truncate(lanac, 100) }, "ne odgovara otisku"},
		"prekratak otisak": {func(mapa, lanac string) error {
			return os.Rename(lanac, filepath.Join(mapa, "lanac-.json.gz"))
		}, "ne odgovara otisku"},
	} {
		mapa := t.TempDir()
		lanac := zapisiParametre(t, mapa, "lanac", lanacProbe())
		zapisiParametre(t, mapa, "zamjena", zamjeneProbe())
		if err := x.kvari(mapa, lanac); err != nil {
			t.Fatal(err)
		}
		if _, err := (&Datoteke{Mapa: mapa}).Ucitaj(); err == nil || !strings.Contains(err.Error(), x.poruka) {
			t.Errorf("%s: greška %v, a treba spomenuti %q", ime, err, x.poruka)
		}
	}
}

// Mapa koju program ne smije čitati nije isto što i mapa bez datoteka: greška se
// mora vidjeti, a ne da novi lanac šuti.
func TestMapaParametaraKojaSeNeDaProcitati(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows za datoteku umjesto mape javlja da mape nema")
	}
	mapa := filepath.Join(t.TempDir(), "datoteka")
	if err := os.WriteFile(mapa, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d := Datoteke{Mapa: mapa}
	if _, err := d.Ucitaj(); err == nil || !strings.Contains(err.Error(), "mapa parametara") || !d.ima() {
		t.Errorf("greška %v, ima datoteka: %v", err, d.ima())
	}
}

func TestDatotekaKojaNijeSazeta(t *testing.T) {
	mapa := t.TempDir()
	zbroj := sha256.Sum256([]byte("{}"))
	if err := os.WriteFile(filepath.Join(mapa, "lanac-"+hex.EncodeToString(zbroj[:])+".json.gz"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Datoteke{Mapa: mapa}).Ucitaj(); err == nil {
		t.Error("datoteka koja nije sažeta mora biti greška")
	}
}

func TestNeispravniParametri(t *testing.T) {
	losLanac := lanacProbe()
	losLanac.Oblik = 99
	loseZamjene := zamjeneProbe()
	loseZamjene.Nizovi[1].Ime = "nasuprotna"
	loseZamjene.Letve[0].Zamjene[0].Krivulja.Nizovi[0] = "nasuprotna"
	for ime, x := range map[string][2]any{
		"lanac drugog oblika":   {losLanac, zamjeneProbe()},
		"zamjena nije zamjena":  {lanacProbe(), "tekst"},
		"nepoznata mjera letve": {lanacProbe(), loseZamjene},
	} {
		mapa := t.TempDir()
		zapisiParametre(t, mapa, "lanac", x[0])
		zapisiParametre(t, mapa, "zamjena", x[1])
		if _, err := (&Datoteke{Mapa: mapa}).Ucitaj(); err == nil {
			t.Errorf("%s: greške nema", ime)
		}
	}
}

func TestRazvrstaj(t *testing.T) {
	var p Parametri
	err := p.razvrstaj([]odziv.NizUlaza{{Ime: "a", Mjera: odziv.MjeraProtok}, {Ime: "a:cm", Mjera: odziv.MjeraVodostaj}, {Ime: "b", Mjera: odziv.MjeraVodostaj}, {Ime: "kisa_X", Mjera: odziv.MjeraKisa}},
		[]string{"b", "b:m3s", "c:cm"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.nizovi) != 5 || len(p.letve) != 3 || !p.letve["a"] || !p.letve["b"] || p.letve["c"] || len(p.slivovi) != 1 || p.slivovi[0] != "X" {
		t.Errorf("nizovi %v, letve %v, slivovi %v", p.nizovi, p.letve, p.slivovi)
	}
	if err := (&Parametri{}).razvrstaj([]odziv.NizUlaza{{Ime: "oborina", Mjera: odziv.MjeraKisa}}, nil); err == nil {
		t.Error("niz kiše bez sliva mora biti greška")
	}
}
