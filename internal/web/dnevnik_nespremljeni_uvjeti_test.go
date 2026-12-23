package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	webassets "gocop/web"
)

// Svaki gumb na listu je zaseban obrazac. Stranica zato učita skriptu koja
// pita prije nego što drugi obrazac odbaci nespremljene uvjete ili novi
// upis, a između uvjeta i novog upisa čuva nespremljeno u pregledniku.
// Potvrda lista nema svoje pitanje u onsubmit, nego ga skripta spoji s
// upozorenjem, da se ne pita dvaput.
func TestListUcitavaSkriptuZaNespremljeno(t *testing.T) {
	p := novaListProba(t)
	w := p.posluzi(t, httptest.NewRequest(http.MethodGet, p.put, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("stranica lista: %d", w.Code)
	}
	b := w.Body.String()
	skripta := regexp.MustCompile(`<script src="[^"]*js/dnevnik-list\.js[^"]*"[^>]*>`).FindString(b)
	if skripta == "" {
		t.Fatal("stranica lista ne učitava dnevnik-list.js")
	}
	for _, dio := range []string{`data-dnevnik="` + p.j.ID + `"`, `data-list="`, `data-korisnik="` + p.osoba.ID.String() + `"`} {
		if !strings.Contains(skripta, dio) {
			t.Errorf("skripta lista nema %s: %s", dio, skripta)
		}
	}
	if !strings.Contains(p.put, regexp.MustCompile(`data-list="([^"]+)"`).FindStringSubmatch(skripta + ` data-list=""`)[1]) {
		t.Errorf("data-list nije list sa stranice %s: %s", p.put, skripta)
	}
	potvrdi := regexp.MustCompile(`<form[^>]*class="lista-potvrdi"[^>]*>`).FindString(b)
	if !strings.Contains(potvrdi, `data-potvrda="Potvrditi list 1 za izvođača?"`) || strings.Contains(potvrdi, "onsubmit") {
		t.Errorf("potvrda lista mora pitati samo kroz skriptu: %s", potvrdi)
	}
}

// Dijelovi skripte o kojima ovisi da korisnik ništa ne izgubi. Ponašanje u
// pregledniku provjereno je ručno; ovaj test pazi da se pri izmjeni ne izgube.
func TestSkriptaListaCuvaNespremljeno(t *testing.T) {
	sadrzaj, err := fs.ReadFile(webassets.Files, "static/js/dnevnik-list.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(sadrzaj)
	for _, dio := range []string{
		"e.value !== e.defaultValue",
		"e.checked !== e.defaultChecked",
		"e.selectedIndex !== izvorniIzbor(e)",
		`e.type === "hidden") return false`,
		// u nacrt idu samo mijenjana polja, s rednim mjestom
		"if (!poljeMijenjano(e)) return;",
		"polja.push([e.name, i,",
		`if (prilike && f.elements.namedItem("weather_edited"))`,
		`!mijenjan(upis) || spremiNacrt("upis", upis) || window.confirm(pitanje(f, false, true))`,
		`!mijenjan(uvjeti) || spremiNacrt("uvjeti", uvjeti) || window.confirm(pitanje(f, true, false))`,
		"return PREFIKS + korisnik + \":\" + list + \":\" + ime;",
		"pocistiNacrte();",
		`if (k.indexOf(PREFIKS + korisnik + ":") !== 0 || !zapis || Date.now() - zapis.kad > ROK_NACRTA)`,
		`if (nacrtUvjeta && uvjeti) vratiNacrt("uvjeti", uvjeti, nacrtUvjeta)`,
		`if (nacrtUpisa && upis) vratiNacrt("upis", upis, nacrtUpisa)`,
		"if (nacrtUpisa && !upis) pokaziTekstUpisa(nacrtUpisa)",
		"if (vraceno) natpis(ime, f);",
		`if (mijenjan(upis)) natpis("upis", upis);`,
		`uvjeti: "Uvjeti još nisu spremljeni."`,
		`upis: "Novi upis još nije spremljen."`,
		"Uvjeti i novi upis nisu spremljeni i izgubit će se.",
		"Uvjeti na listu nisu spremljeni i izgubit će se.",
		"Novi upis nije spremljen i izgubit će se.",
		"e.stopPropagation();\n    }\n  }, true);",
	} {
		if !strings.Contains(s, dio) {
			t.Errorf("dnevnik-list.js nema %q", dio)
		}
	}
}
