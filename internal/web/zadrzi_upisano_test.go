package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	webassets "gocop/web"
)

// Kad spremanje kontakata na Profilu ne prođe (npr. nova e-pošta bez
// lozinke), upisani telefoni i adresa ne smiju nestati: obrazac je označen
// za pamćenje, a skripta vraća upisano samo uz grešku i nikad ne pamti lozinku.
func TestKontaktiZadrzavajuUpisanoNakonGreske(t *testing.T) {
	profil, err := fs.ReadFile(webassets.Files, "templates/profile.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(profil), `action="/profile/update" data-zadrzi-upisano>`) {
		t.Error("obrazac Kontakti na Profilu mora imati data-zadrzi-upisano")
	}
	b, err := fs.ReadFile(webassets.Files, "static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	i := strings.Index(js, "function initZadrziUpisano(")
	if i < 0 || !strings.Contains(js, "  initZadrziUpisano();\n") {
		t.Fatal("app.js mora imati i pokretati initZadrziUpisano")
	}
	// karta na početku upiše spremljenu točku; vraćanje mora doći poslije nje
	if strings.LastIndex(js, "  initZadrziUpisano();\n") < strings.Index(js, "uLat.addEventListener('change'") {
		t.Error("upisano se vraća prije nego što se karta pokrene")
	}
	pamti := js[strings.Index(js, "const UPISANO ="):]
	pamti = pamti[:strings.Index(pamti, "\n// Obrazac zaduženja pokazuje")]
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	proba, err := os.ReadFile("testdata/zadrzi_upisano_proba.js")
	if err != nil {
		t.Fatal(err)
	}
	prijava, err := fs.ReadFile(webassets.Files, "static/js/prijava.js")
	if err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(t.TempDir(), "proba.js")
	if err := os.WriteFile(put, []byte(string(proba)+"\nfunction SKRIPTA() {\n"+pamti+"\ninitZadrziUpisano();\n}\nfunction PRIJAVA() {\n"+string(prijava)+"\n}\n"), 0o600); err != nil {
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

// obrasciKojiPamte su obrasci koji poslije odbijenog spremanja vrate upisano
var obrasciKojiPamte = map[string]string{
	"prijava_form.html": `action="/prijave"`,
}

func TestObrasciPamteUpisano(t *testing.T) {
	for predlozak, trazi := range obrasciKojiPamte {
		b, err := fs.ReadFile(webassets.Files, "templates/"+predlozak)
		if err != nil {
			t.Fatal(err)
		}
		ima := false
		for _, dio := range strings.Split(string(b), "<form ")[1:] {
			zaglavlje, _, _ := strings.Cut(dio, "data-zadrzi-upisano>")
			ima = ima || len(zaglavlje) < len(dio) && strings.Contains(zaglavlje, trazi) && !strings.Contains(zaglavlje, "\n")
		}
		if !ima {
			t.Errorf("%s: obrazac %s ne pamti upisano", predlozak, trazi)
		}
	}
}

// Obrazac koji se ne da pročitati vraća na nacrt s kojeg je poslan, a ne na
// novu prijavu, jer se upisano vraća samo u isti zapis
func TestObrazacNacrta(t *testing.T) {
	const nacrt = "/prijave/01a2a75d-e69b-7269-85ce-8533b17d879d/uredi"
	for referer, zeli := range map[string]string{
		"": "/prijave/nova", "https://primjer.hr" + nacrt: nacrt, "https://primjer.hr" + nacrt + "?error=x": nacrt,
		"https://primjer.hr/prijave/nova": "/prijave/nova", "https://primjer.hr//zlo.hr/uredi": "/prijave/nova", "%zz": "/prijave/nova",
	} {
		r := httptest.NewRequest(http.MethodPost, "/prijave", nil)
		r.Header.Set("Referer", referer)
		if got := obrazacNacrta(r); got != zeli {
			t.Errorf("%q: %s, želim %s", referer, got, zeli)
		}
	}
}
