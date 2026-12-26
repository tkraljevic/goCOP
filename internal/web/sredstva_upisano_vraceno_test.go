package web

import (
	"html/template"
	"io/fs"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	webassets "gocop/web"
)

// Obrazac inventure kaže za koje je skladište i dan, pa se nespremljeno
// brojanje vrati i kad je nacrt nastao u međuvremenu. Adresa s koje se
// ponovno otvara tada vodi na upis u nacrt, a kad je inventura zaključena, na
// dokument koji to kaže i po kojem se zna da obrasca više nema.
func TestNespremljenaInventuraSePonovnoOtvara(t *testing.T) {
	o := novaOkolinaSredstava(t)
	nova := "/sredstva/skladista/" + o.sk.ID + novaInventura
	zapis := `data-zadrzi-upisano data-zapis="inventura ` + o.sk.ID + ` 2025-12-31"`
	s := o.stranicaInventure(t, nova)
	if !strings.Contains(s, zapis+` data-novi-zapis `) || !strings.Contains(s, `data-stranica="`+nova+`&amp;uredi=1"`) {
		t.Errorf("nova inventura ne pamti upisano za skladište i dan")
	}
	kamo := func() string {
		return o.zovi(t, upravaSredstava(), http.MethodGet, nova+"&uredi=1", nil).Header().Get("Location")
	}
	if got := kamo(); got != "" {
		t.Errorf("inventure još nema, a vodi na %s", got)
	}
	p, err := o.svc.PredlozakPopisa(t.Context(), o.sk.ID, time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.svc.SpremiPopis(t.Context(), o.osoba, upravaSredstava(), p); err != nil {
		t.Fatal(err)
	}
	nacrt := "/sredstva/popisi/" + p.ID
	if got := kamo(); got != nacrt+"/uredi" {
		t.Errorf("nacrt se ne otvara za upis: %s", got)
	}
	s = o.stranicaInventure(t, nacrt+"/uredi")
	if !strings.Contains(s, zapis+` data-naziv=`) || !strings.Contains(s, `data-stranica="`+nacrt+`/uredi"`) {
		t.Errorf("nacrt nema isti zapis kao nova inventura")
	}
	bezObrasca := `data-bez-obrasca="inventura ` + o.sk.ID + ` 2025-12-31"`
	if strings.Contains(o.stranicaInventure(t, nacrt), bezObrasca) {
		t.Error("nacrt se još može upisivati, a dokument kaže da obrasca nema")
	}
	if err := o.svc.ZakljuciPopis(t.Context(), o.osoba, upravaSredstava(), p.ID); err != nil {
		t.Fatal(err)
	}
	if got := kamo(); got != nacrt+"/uredi" {
		t.Errorf("zaključena inventura ne vodi onamo gdje to piše: %s", got)
	}
	if !strings.Contains(o.stranicaInventure(t, nacrt), bezObrasca) {
		t.Error("dokument zaključene inventure ne kaže da obrasca više nema")
	}
}

// Obrazac inventure koju je u međuvremenu zaključio netko drugi otvori njezin
// dokument s objašnjenjem, a ne golu poruku bez izbornika. Nacrt bez prava na
// upis i dalje se ne otvara.
func TestObrazacZakljuceneInventurePokaziDokument(t *testing.T) {
	o := novaOkolinaSredstava(t)
	o.h.tmpl = func(stranica string) *template.Template { return predlozakStranice(t, stranica) }
	p, err := o.svc.PredlozakPopisa(t.Context(), o.sk.ID, time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.svc.SpremiPopis(t.Context(), o.osoba, upravaSredstava(), p); err != nil {
		t.Fatal(err)
	}
	otvori := func(prava *models.UserPermissions) string {
		w := o.zovi(t, prava, http.MethodGet, "/sredstva/popisi/"+p.ID+"/uredi", nil)
		if w.Code != http.StatusForbidden {
			t.Errorf("odgovor: %d", w.Code)
		}
		return w.Body.String()
	}
	if s := otvori(promatracSredstava()); !strings.Contains(s, "Inventuru vodi uprava") || strings.Contains(s, "zaključena") {
		t.Errorf("nacrt bez prava na upis: %s", s)
	}
	if err := o.svc.ZakljuciPopis(t.Context(), o.osoba, upravaSredstava(), p.ID); err != nil {
		t.Fatal(err)
	}
	for ime, prava := range map[string]*models.UserPermissions{"uprava": upravaSredstava(), "promatrač": promatracSredstava()} {
		s := otvori(prava)
		if !strings.Contains(s, "Ova inventura je zaključena, pa se više ne može mijenjati.") || !strings.Contains(s, "Inventura na dan 31.12.2025.") || strings.Contains(s, "data-zadrzi-upisano") {
			t.Errorf("%s: zaključena inventura ne pokazuje dokument s objašnjenjem", ime)
		}
	}
}

// Polja inventure nose vrstu i oblik sredstva, i u imenu i u opisu, pa vraćeno
// ne može otići uz drugo sredstvo
func TestPoljaInventureKazuSredstvo(t *testing.T) {
	o := novaOkolinaSredstava(t)
	redak := redakStranice(t, o.stranicaInventure(t, "/sredstva/skladista/"+o.sk.ID+novaInventura), `:PUNJENO"`)
	for _, polje := range []string{`name="k:`, `name="u:`, `name="n:`} {
		if !strings.Contains(redak, polje) {
			t.Errorf("redak nema polje %s", polje)
		}
	}
	if !strings.Contains(redak, `, `+models.OblikNaziv(models.OblikPunjeno)+`" class=`) || !strings.Contains(redak, ` data-zadrzi data-ne-vracaj>`) {
		t.Errorf("polje ne kaže oblik ili se knjižno vraća: %s", redak)
	}
}

// Poslije vraćanja redak kojem se knjižno promijenilo i redak kojeg prije nije
// bilo traže ponovno brojanje, istim riječima kao kad obrazac vrati program
func TestOznakaVracenogRetka(t *testing.T) {
	js, err := fs.ReadFile(webassets.Files, "static/js/sredstva-inventura.js")
	if err != nil {
		t.Fatal(err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	_, kod, _ := strings.Cut(string(js), "  function iznos(")
	kod, _, _ = strings.Cut(kod, "  // upisano prije isteka")
	bilo := 1200.5
	izlaz, err := exec.Command(node, "-e", "function iznos("+kod+`
		var p = {'k:v:PRAZNO': '1200.5', 'u:v:PRAZNO': '1200', 'k:l:': '3', 'u:l:': '3'};
		console.log([oznakaVracenog(p, 'v:PRAZNO', 1200.5), oznakaVracenog(p, 'v:PRAZNO', 1100), oznakaVracenog(p, 'v:PUNJENO', 0),
			oznakaVracenog(p, 'x:', 5), oznakaVracenog(p, 'x:', 0), hr(-1200.5), hr(3)].join('|'))`).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	zeli := strings.Join([]string{"", oznakaRetka(models.PopisnaStavka{KnjiznoPrije: &bilo}), oznakaDodano, oznakaDodano, "", "−1\u00a0200,5", "+3"}, "|")
	if got := strings.TrimSpace(string(izlaz)); strings.ReplaceAll(got, "\u00a0", " ") != strings.ReplaceAll(zeli, "\u00a0", " ") {
		t.Errorf("oznake su\n%q, želim\n%q", got, zeli)
	}
}
