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

// TestNatragDvaputUNodeu provjerava da slijed pošalji -> Natrag -> promijeni ->
// pošalji -> Natrag vraća zadnje poslano vrijeme i polje „Očitao”, te da u
// zahvatu u skladištu ne nestaje izbor „napunjeno”.
func TestNatragDvaputUNodeu(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	appJS, err := fs.ReadFile(webassets.Files, "static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(appJS)
	pamti := js[strings.Index(js, "const UPISANO ="):]
	pamti = pamti[:strings.Index(pamti, "\nwindow.addEventListener(\"load\", initTekstIzPreglednika);")]

	rfHTML, err := fs.ReadFile(webassets.Files, "templates/reading_form.html")
	if err != nil {
		t.Fatal(err)
	}
	rf := string(rfHTML)
	vStart := strings.Index(rf, "    const polje = document.getElementById('measured_at');")
	vEnd := strings.Index(rf[vStart:], "  const OPISI =")
	if vStart < 0 || vEnd < 0 {
		t.Fatal("reading_form.html: ne mogu izdvojiti skriptu za measured_at")
	}
	vrijemeSkripta := rf[vStart : vStart+vEnd]
	vrijemeSkripta = vrijemeSkripta[:strings.LastIndex(vrijemeSkripta, "})();")]

	pfHTML, err := fs.ReadFile(webassets.Files, "templates/promet_form.html")
	if err != nil {
		t.Fatal(err)
	}
	pf := string(pfHTML)
	zStart := strings.Index(pf, "function zadaniOblik() {")
	zEnd := strings.Index(pf[zStart:], "pokaziPolja();\n}")
	if zStart < 0 || zEnd < 0 {
		t.Fatal("promet_form.html: ne mogu izdvojiti zadaniOblik")
	}
	zadaniOblikSkripta := pf[zStart : zStart+zEnd+len("pokaziPolja();\n}")]

	proba, err := os.ReadFile("testdata/natrag_dvaput_proba.js")
	if err != nil {
		t.Fatal(err)
	}
	sadrzaj := string(proba) +
		"\nfunction SKRIPTA() {\n" + pamti + "\ninitZadrziUpisano();\n}\n" +
		"function VRIJEME() {\n" + vrijemeSkripta + "\n}\n" +
		"function SKLADISTE(vrstaIzbor, oblikEl) {\n" +
		"  function pokaziPolja() {}\n" +
		"  const origGet = document.getElementById;\n" +
		"  document.getElementById = (id) => (id === 'vrsta-izbor' ? vrstaIzbor : id === 'oblik' ? oblikEl : origGet(id));\n" +
		zadaniOblikSkripta + "\n  return zadaniOblik;\n}\n"

	put := filepath.Join(t.TempDir(), "natrag_dvaput.js")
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
