package web

import (
	"html"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gocop/internal/models"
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
	pamti = pamti[:strings.Index(pamti, "\nwindow.addEventListener(\"load\", initTekstIzPreglednika);")]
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
	if err := os.WriteFile(put, []byte(string(proba)+"\nfunction SKRIPTA() {\n"+pamti+"\ninitZadrziUpisano();\ninitTekstIzPreglednika();\n}\nfunction PRIJAVA() {\n"+string(prijava)+"\n}\n"), 0o600); err != nil {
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
var obrasciKojiPamte = []struct{ predlozak, trazi string }{
	{"akt.html", `/posalji"`}, {"akt.html", `/sken"`}, {"akt.html", `/tekst" class="form-page" data-zadrzi-upisano data-stranica="/akti/{{$a.ID}}#uredi"`},
	{"prijava_form.html", `action="/prijave"`},
	{"prijava.html", `class="prijava-terena-obrazac" data`}, // urudžba; objava nosi samo lozinku
	{"vodocuvar.html", `action="/vodocuvar/zadatak"`}, {"vodocuvar_kalendar.html", `action="/vodocuvar/zadatak"`},
	{"vodocuvar.html", `action="/vodocuvar/upis"`}, {"vodocuvar_list.html", `action="/vodocuvar/upis"`},
	{"vodocuvar_list.html", `action="/vodocuvar/spremi"`},
	{"section_form.html", `/sections/update{{else}}/sections/create`},
	{"structure_form.html", `/structures/update{{else}}/structures/create`},
	{"watercourse_form.html", `/api/watercourses/update{{else}}/api/watercourses/create`},
	{"station_form.html", `/api/stations/update{{else}}/api/stations/create`},
	{"station_history_form.html", `action="/api/stations/update"`},
	{"sector_form.html", `action="/organizacija/sektori/save"`},
	{"area_form.html", `action="/organizacija/podrucja/save"`},
	{"contractor_form.html", `action="/firme/save"`},
	{"county_form.html", `/territories/county/update{{else}}/territories/county/create`},
	{"promet_form.html", `action="/sredstva/skladista/{{$sk.ID}}/promet"`}, {"popis_form.html", `/sredstva/popisi{{end}}"`},
	{"dnevnik_cop.html", `action="/dnevnici/{{.Journal.ID}}/zapisi"`},
	{"municipality_form.html", `/territories/municipality/update{{else}}/territories/municipality/create`},
}

var rePamceno = regexp.MustCompile(`<input type="hidden"[^>]* id="([^"]+)"[^>]* data-zadrzi>`)

func TestObrasciPamteUpisano(t *testing.T) {
	for _, o := range obrasciKojiPamte {
		predlozak, trazi := o.predlozak, o.trazi
		b, err := fs.ReadFile(webassets.Files, "templates/"+predlozak)
		if err != nil {
			t.Fatal(err)
		}
		ima := false
		for _, redak := range strings.Split(string(b), "\n") { // oznaka obrasca stoji u jednom retku
			ima = ima || strings.Contains(redak, "<form ") && strings.Contains(redak, trazi) && strings.Contains(redak, " data-zadrzi-upisano")
		}
		if !ima {
			t.Errorf("%s: obrazac %s ne pamti upisano", predlozak, trazi)
		}
		// skriveno polje koje se pamti mora na promjenu složiti svoje retke
		for _, m := range rePamceno.FindAllStringSubmatch(string(b), -1) {
			id := m[1]
			if !strings.Contains(string(b), "getElementById('"+id+"').addEventListener('change'") && !strings.Contains(string(b), "vratiRetke('"+id+"'") && id != "notes-prikaz" {
				t.Errorf("%s: vraćeno polje %s nitko ne pročita", predlozak, id)
			}
		}
	}
}

// Obrazac koji se ne da pročitati vraća na nacrt s kojeg je poslan, a ne na
// novu prijavu, jer se upisano vraća samo u isti zapis
func TestOznakaNacrta(t *testing.T) {
	const id = "01a2a75d-e69b-7269-85ce-8533b17d879d"
	const nacrt = "https://primjer.hr/prijave/" + id + "/uredi"
	for referer, zeli := range map[string]string{
		"": "", nacrt: id, nacrt + "?error=x": id, "https://primjer.hr/prijave/nova": "", "https://primjer.hr//zlo.hr/uredi": "", "%zz": "",
	} {
		r := httptest.NewRequest(http.MethodPost, "/prijave", nil)
		r.Header.Set("Referer", referer)
		if got := oznakaNacrta(r); got != zeli {
			t.Errorf("%q: %s, želim %s", referer, got, zeli)
		}
	}
}

// Fotografija koju program ne može pročitati s diska zaustavi spremanje, a ne preskoči se
func TestFotografijaKojaNijeStiglaCijela(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/prijave", nil)
	if f, err := fotografijeIzObrasca(r); err != nil || len(f) != 0 {
		t.Errorf("obrazac bez fotografija: %v %v", f, err)
	}
	r.MultipartForm = &multipart.Form{File: map[string][]*multipart.FileHeader{"slike": {{Filename: "rampa.png"}}}}
	if _, err := fotografijeIzObrasca(r); err == nil || err.Error() != "fotografija rampa.png nije stigla cijela. Pokušaj ponovno." {
		t.Errorf("nečitljiva fotografija: %v", err)
	}
}

// Bilješka uz knjigu vraća na isti izbor, jer bez knjige nema ni obrasca u koji bi se upisano vratilo
func TestBiljeskaUzKnjiguVracaNaIstiIzbor(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	for izbor, zeli := range map[string]string{
		"sektor=P&podrucje=1&godina=2025": "/vodocuvar?sektor=P&podrucje=1&godina=2025",
		"sektor=P&podrucje=&ceka=1":       "/vodocuvar?sektor=P&podrucje=&ceka=1",
	} {
		s := html.UnescapeString(o.zovi(t, o.rukovodi, http.MethodGet, "/vodocuvar?"+izbor, nil).Body.String())
		_, obrazac, _ := strings.Cut(s, `action="/vodocuvar/upis"`)
		if !strings.Contains(obrazac, `name="natrag" value="`+zeli+`"`) {
			t.Errorf("%s: bilješka ne vraća na %s", izbor, zeli)
		}
	}
}

// citajVarijableTeme iz CSS datoteka vadi vrijednosti CSS varijabli za svijetlu
// i tamnu temu, redom kojim ih preglednik učitava (tokens.css pa style.css).
func citajVarijableTeme(t *testing.T, css ...string) (svijetla, tamna map[string]string) {
	t.Helper()
	svijetla, tamna = map[string]string{}, map[string]string{}
	reBlok := regexp.MustCompile(`(?s)([^{}]+)\{([^{}]*)\}`)
	reVar := regexp.MustCompile(`(--[a-zA-Z0-9_-]+)\s*:\s*([^;]+);`)
	for _, s := range css {
		s = cssKomentar.ReplaceAllString(s, "")
		for _, m := range reBlok.FindAllStringSubmatch(s, -1) {
			sel := strings.TrimSpace(m[1])
			jeTamna := strings.Contains(sel, `data-theme="dark"`)
			jeSvijetla := !jeTamna && strings.Contains(sel, ":root")
			if !jeSvijetla && !jeTamna {
				continue
			}
			for _, v := range reVar.FindAllStringSubmatch(m[2], -1) {
				ime, vrij := strings.TrimSpace(v[1]), strings.TrimSpace(v[2])
				if jeSvijetla {
					svijetla[ime] = vrij
				} else {
					tamna[ime] = vrij
				}
			}
		}
	}
	return svijetla, tamna
}

// razrijesiBoju prati var(--ime) dok ne dođe do heksadekadskog zapisa boje.
func razrijesiBoju(t *testing.T, ime string, slojevi ...map[string]string) string {
	t.Helper()
	reRef := regexp.MustCompile(`^var\((--[a-zA-Z0-9_-]+)\)$`)
	trazeno := ime
	for range 10 {
		vrij := ""
		for _, m := range slojevi {
			if v, ok := m[trazeno]; ok {
				vrij = v
				break
			}
		}
		if vrij == "" {
			t.Fatalf("nedostaje CSS varijabla %s", trazeno)
		}
		if m := reRef.FindStringSubmatch(vrij); m != nil {
			trazeno = m[1]
			continue
		}
		boja, err := models.NormalizirajBoju(vrij)
		if err != nil {
			t.Fatalf("varijabla %s = %q nije boja: %v", trazeno, vrij, err)
		}
		return boja
	}
	t.Fatalf("kružna referenca CSS varijable %s", ime)
	return ""
}

// bojaGumbaOdbaci traži CSS varijablu boje teksta koju dobiva gumb s danim
// razredima u style.css (najjače odgovarajuće pravilo bez :hover).
func bojaGumbaOdbaci(css string, razredi []string) string {
	skup := map[string]bool{}
	for _, r := range razredi {
		skup[r] = true
	}
	reBlok := regexp.MustCompile(`(?s)([^{}]+)\{([^{}]*)\}`)
	reColor := regexp.MustCompile(`(?:^|[;\s])color\s*:\s*var\((--[a-zA-Z0-9_-]+)\)`)
	s := cssKomentar.ReplaceAllString(css, "")
	var najboljiVar string
	najboljaSpec := -1
	for _, m := range reBlok.FindAllStringSubmatch(s, -1) {
		cm := reColor.FindStringSubmatch(m[2])
		if cm == nil {
			continue
		}
		for _, sel := range strings.Split(m[1], ",") {
			sel = strings.TrimSpace(sel)
			if sel == "" || strings.ContainsAny(sel, " :>+~[") || !strings.HasPrefix(sel, ".") {
				continue
			}
			dijelovi := strings.Split(sel[1:], ".")
			svi := true
			for _, d := range dijelovi {
				if !skup[d] {
					svi = false
					break
				}
			}
			if svi && len(dijelovi) >= najboljaSpec {
				najboljaSpec = len(dijelovi)
				najboljiVar = cm[1]
			}
		}
	}
	return najboljiVar
}

// Gumb „Odbaci upisano” stoji u crvenoj i žutoj poruci na vrhu obrasca; u obje
// teme tekst mora imati kontrast barem 4,5, a opći .btn-link ostaje netaknut.
func TestGumbOdbaciUpisanoCitljivUObjeTeme(t *testing.T) {
	jsB, err := webassets.Files.ReadFile("static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	tokensB, err := webassets.Files.ReadFile("static/css/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	styleB, err := webassets.Files.ReadFile("static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	style := string(styleB)
	if !strings.Contains(style, ".btn-link { background: none; border-color: transparent; color: var(--primary);") {
		t.Fatal("opći .btn-link ne smije promijeniti boju za druge gumbe")
	}

	reGumb := regexp.MustCompile(`(?s)function gumbOdbaci\([^)]*\)\s*\{[^}]*gumb\.className\s*=\s*"([^"]+)"`)
	gm := reGumb.FindStringSubmatch(string(jsB))
	if gm == nil {
		t.Fatal("u app.js nije nađena funkcija gumbOdbaci s className")
	}
	razredi := strings.Fields(gm[1])
	bojaVar := bojaGumbaOdbaci(style, razredi)
	if bojaVar == "" {
		t.Fatalf("nema CSS pravila za boju teksta razreda %v", razredi)
	}

	svijetla, tamna := citajVarijableTeme(t, string(tokensB), style)
	teme := []struct {
		naziv   string
		slojevi []map[string]string
	}{
		{"svijetla", []map[string]string{svijetla}},
		{"tamna", []map[string]string{tamna, svijetla}},
	}
	podloge := []struct {
		okvir, varijabla string
	}{
		{".alert-danger", "--danger-bg"},
		{".alert-warning", "--tint-yellow-bg"},
	}
	for _, tm := range teme {
		tekst := razrijesiBoju(t, bojaVar, tm.slojevi...)
		for _, p := range podloge {
			pozadina := razrijesiBoju(t, p.varijabla, tm.slojevi...)
			omjer := models.Kontrast(tekst, pozadina)
			t.Logf("%s %s: %s (%s) na %s (%s) = %.2f", tm.naziv, p.okvir, bojaVar, tekst, p.varijabla, pozadina, omjer)
			if omjer < 4.5 {
				t.Errorf("%s %s: kontrast gumba „Odbaci upisano” je %.2f (%s na %s), a treba barem 4.5", tm.naziv, p.okvir, omjer, tekst, pozadina)
			}
		}
	}
}
