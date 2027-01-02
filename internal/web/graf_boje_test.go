package web

import (
	"math"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	webassets "gocop/web"
)

// citajStil vraća tokens.css i style.css.
func citajStil(t *testing.T) (tokeni, stil string) {
	t.Helper()
	for put, cilj := range map[string]*string{"static/css/tokens.css": &tokeni, "static/css/style.css": &stil} {
		b, err := webassets.Files.ReadFile(put)
		if err != nil {
			t.Fatal(err)
		}
		*cilj = string(b)
	}
	return tokeni, stil
}

// Boje prognoza stoje u tokenima, za svijetlu i tamnu temu, a na podlozi
// kartice dovoljno se ističu da se vidi i tanka crta (kontrast barem 3).
func TestBojePrognozaUTokenima(t *testing.T) {
	tokeni, stil := citajStil(t)
	svijetla, tamna := citajVarijableTeme(t, tokeni, stil)
	for ime, zeli := range map[string][2]string{
		"--graf-prognoza": {"#257DE0", "#4D9DF2"}, "--graf-madjarska": {"#E0601F", "#EF7A3C"}, "--graf-srpska": {"#008F73", "#1FB394"}} {
		for i, sloj := range []map[string]string{svijetla, tamna} {
			if sloj[ime] != zeli[i] {
				t.Errorf("%s = %q, želim %s", ime, sloj[ime], zeli[i])
			}
			podloga := razrijesiBoju(t, "--surface", sloj, svijetla)
			if k := models.Kontrast(zeli[i], podloga); k < 3 {
				t.Errorf("%s na podlozi %s ima kontrast %.1f", zeli[i], podloga, k)
			}
		}
	}
}

// HU i RS na kartici prognoze imaju nijansu boje s grafa koja se sitnim slovima
// može čitati na svakoj podlozi termina, u obje teme. AT ima svoju boju.
func TestBojeTudihNaKartici(t *testing.T) {
	tokeni, stil := citajStil(t)
	svijetla, tamna := citajVarijableTeme(t, tokeni, stil)
	for razred, boja := range map[string]string{"hu": "--graf-madjarska-tekst", "rs": "--graf-srpska-tekst", "at": "--tuđa-prognoza"} {
		m := regexp.MustCompile(`(?m)^(?:\.prog-tuda, )?\.prog-tuda-` + razred + `\s*\{([^}]*)\}`).FindStringSubmatch(stil)
		if m == nil || !strings.Contains(m[1], "var("+boja+")") {
			t.Errorf("%s nema boju %s: %v", razred, boja, m)
		}
		if razred == "at" {
			continue
		}
		for tema, slojevi := range map[string][]map[string]string{"svijetla": {svijetla}, "tamna": {tamna, svijetla}} {
			tekst := razrijesiBoju(t, boja, slojevi...)
			for _, podloga := range []string{"--bg", "--surface", "--faza-p-bg", "--faza-r-bg", "--faza-i-bg"} {
				if k := models.Kontrast(tekst, razrijesiBoju(t, podloga, slojevi...)); k < 4.5 {
					t.Errorf("%s tema, %s na %s: kontrast %.2f, treba barem 4,5", tema, boja, podloga, k)
				}
			}
		}
	}
}

// Naša prognoza svugdje gdje se crta uzima istu boju, a narančasta izvanredne
// obrane ostaje samo na pragovima.
func TestPrognozaSvugdjeIstaBoja(t *testing.T) {
	_, stil := citajStil(t)
	for _, izbornik := range []string{`.graf-niza .prognoza-crta`, `.graf-niza .prognoza-pojas`, `.graf-niza .prognoza-tocka`, `.uzd-crta`, `.uzd-pojas`, `.uzd-znak.odabrano`} {
		m := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(izbornik) + `\s*\{([^}]*)\}`).FindStringSubmatch(stil)
		if m == nil || !strings.Contains(m[1], "var(--graf-prognoza)") {
			t.Errorf("%s nema boju naše prognoze: %v", izbornik, m)
		}
	}
	if m := regexp.MustCompile(`\.chart \.thr\.emerg\s*\{([^}]*)\}`).FindStringSubmatch(stil); m == nil || !strings.Contains(m[1], "var(--faza-i-crta)") {
		t.Errorf("prag izvanredne obrane promijenio je boju: %v", m)
	}
	// prozor za ispis uzdužnog profila nema stranicu oko sebe, pa boje uzima iz tokens.css
	ispis := dioDatoteke(t, "../../web/templates/prognoze.html", "var ispis = panel.querySelector('.uzd-ispis')", "w.document.close()")
	if !strings.Contains(ispis, `link[href*="tokens.css"]`) {
		t.Error("ispis uzdužnog profila ne učitava boje iz tokens.css")
	}
}

// Graf s prognozom crta izmjereno bojom teksta i bez ispune, a pragove tanko i
// crtkano; graf bez prognoze ostaje kakav je bio.
func TestGrafSPrognozomIzmjerenoCrnoPragoviCrtkani(t *testing.T) {
	_, stil := citajStil(t)
	for izbornik, zeli := range map[string]string{
		`.graf-s-prognozom .line`: "stroke: var(--text)", `.graf-s-prognozom .area`: "fill: none",
		`.graf-s-prognozom .thr`: "stroke-dasharray", `.graf-s-prognozom .graf-uski .thr`: "stroke-dasharray"} {
		m := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(izbornik) + `\s*\{([^}]*)\}`).FindStringSubmatch(stil)
		if m == nil || !strings.Contains(m[1], zeli) {
			t.Errorf("%s: %v, treba %q", izbornik, m, zeli)
		}
	}
	izdano := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, izdano)
	for _, prog := range []*PrognozaNiza{nil, nizPrognoze(izdano, 48)} {
		c := crtajNizSPrognozom(nizOcitanja(izdano, 48), "vodostaj", nil, nil, prog)
		html := iscrtaj(t, "reading_history.html", ReadingHistoryData{CurrentUser: &models.User{FullName: "Ana Anić"}, GaugeName: "Primjerovo", Chart: c})
		if strings.Contains(html, `class="graf-s-prognozom"`) != (prog != nil) {
			t.Errorf("prognoza na grafu: %v, a okvir grafa s prognozom ne odgovara", prog != nil)
		}
	}
}

// Graf u izvozu u Excel ima iste boje kao graf letve: izmjereno crno, prognoza
// plavo; prag je i dalje crtkan.
func TestBojeGrafaUIzvozu(t *testing.T) {
	n := GrafUnatragSati + GrafNaprijedSati + 1
	x, v := make([]float64, n), make([]float64, n)
	for i := range x {
		x[i], v[i] = 46000+float64(i)/24, 200+10*math.Sin(float64(i)/20)
	}
	cm := 220
	g := grafLetve(letvaGrafa{ime: "Gornji Brod", st: models.Station{Prep: models.Threshold{Cm: &cm}}, izmjereno: v, prognoza: v, dolje: v, gore: v}, x, 1, 0)
	boje := map[string]string{}
	crtkano := false
	for _, niz := range g.Nizovi {
		boje[niz.Naziv] = niz.Boja
		crtkano = crtkano || niz.Crtkano && strings.HasPrefix(niz.Naziv, "P ")
	}
	tokeni, _ := citajStil(t)
	svijetla, _ := citajVarijableTeme(t, tokeni)
	if boje["prognoza"] != strings.TrimPrefix(svijetla["--graf-prognoza"], "#") || boje["izmjereno"] != strings.TrimPrefix(svijetla["--md-sys-color-on-surface"], "#") {
		t.Errorf("boje grafa u izvozu: %v", boje)
	}
	if !crtkano {
		t.Error("prag u izvozu nije crtkan")
	}
}
