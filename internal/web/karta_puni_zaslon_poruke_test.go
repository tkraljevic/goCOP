package web

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	webassets "gocop/web"
)

// izvuciDioToast iz app.js izdvaja funkcije za plutajuće obavijesti kako bi ih
// node mogao izvršiti bez ostatka skripte.
func izvuciDioToast(t *testing.T, src string) string {
	t.Helper()
	kraj := strings.Index(src, "\n// Otvaranje i zatvaranje modala")
	if kraj < 0 {
		t.Fatal("app.js: nije nađen kraj odjeljka showToast")
	}
	poc := strings.Index(src, "\n// Domaćin plutajućih obavijesti")
	if poc < 0 {
		poc = strings.Index(src, "\n// Prikaz plutajuće toast obavijesti")
	}
	if poc < 0 || poc >= kraj {
		t.Fatal("app.js: nije nađen početak odjeljka showToast")
	}
	return src[poc:kraj]
}

// U punom zaslonu preglednik prikazuje samo element u punom zaslonu i njegovu
// djecu. Zato se okvir plutajućih obavijesti (#toast-container) i elementi
// odziva (.odziv-traka, .odziv-poruka) premještaju u trenutnog domaćina, a pri
// izlasku vraćaju u tijelo stranice.
func TestPorukeUPunomZaslonu(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	appJS := procitaj(t, "../../web/static/js/app.js")
	odzivJS := procitaj(t, "../../web/static/js/odziv.js")
	proba := procitaj(t, "testdata/puni_zaslon_poruke_proba.js")

	put := filepath.Join(t.TempDir(), "proba.js")
	sadrzaj := proba +
		"\nfunction SKRIPTA_TOAST() {\n" + izvuciDioToast(t, appJS) + "\nglobalThis.showToast = showToast;\n}\n" +
		"\nfunction SKRIPTA_ODZIV() {\n" + odzivJS + "\n}\n"
	if err := os.WriteFile(put, []byte(sadrzaj), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, put).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	if s := strings.TrimSpace(string(izlaz)); s != "sve u redu" {
		t.Error(s)
	}
}

// Stilovi punog zaslona (i preko Fullscreen API-ja i preko CSS zamjene) drže
// plutajuće obavijesti i traku odziva iznad karte, a ispis karte izlazi iz
// punog zaslona kako traka pripreme ne bi ostala skrivena.
func TestPuniZaslonStiloviIIspis(t *testing.T) {
	cssB, err := fs.ReadFile(webassets.Files, "static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssB)
	for _, trazi := range []string{
		":fullscreen > .toast-container",
		"body.karta-puni-zaslon-otvoren .toast-container",
		"body.uzd-puni-zaslon-otvoren .toast-container",
		":fullscreen > .odziv-traka",
		"body.karta-puni-zaslon-otvoren .odziv-traka",
		":fullscreen > .odziv-poruka",
		"body.karta-puni-zaslon-otvoren .odziv-poruka",
		".karta-stranica:fullscreen:not(.karta-slojevi-zatvoreno) > .toast-container",
	} {
		if !strings.Contains(css, trazi) {
			t.Errorf("style.css nema pravilo %q za puni zaslon", trazi)
		}
	}

	ispisB, err := fs.ReadFile(webassets.Files, "static/js/ispis-karte.js")
	if err != nil {
		t.Fatal(err)
	}
	ispis := string(ispisB)
	if !strings.Contains(ispis, "exitFullscreen") {
		t.Error("ispis-karte.js ne izlazi iz punog zaslona prije pripreme ispisa")
	}
}
