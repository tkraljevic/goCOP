package web

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/snijeg"
)

// Brojevi snijega u testovima su izmišljeni.

// stanjaSnijega su četiri alpska međusliva: A na razini 5 zima, B ispod
// praga, K na 10 zima, L na 3 zime (crtež „snijeg”).
func stanjaSnijega(zadnji int64) []snijeg.StanjeSliva {
	st := func(oznaka string, mm float64, p snijeg.Pragovi, razina int, trend string) snijeg.StanjeSliva {
		s, _ := snijeg.AlpskiSliv(oznaka)
		return snijeg.StanjeSliva{Sliv: s, Ima: true, Dan: zadnji, Mm: mm, Pragovi: p, ImaPragove: true, Razina: razina,
			Ukljucen: razina > 0, Trend: trend,
			Sezona:   []snijeg.TockaKrivulje{{Dan: zadnji - 2, Mm: mm - 20}, {Dan: zadnji, Mm: mm}},
			Procjena: []snijeg.TockaKrivulje{{Dan: zadnji, Mm: mm}, {Dan: zadnji + 3, Mm: mm + 5}}}
	}
	return []snijeg.StanjeSliva{
		st("A", 170, snijeg.Pragovi{130, 160, 220}, 2, "raste"),
		st("B", 50, snijeg.Pragovi{65, 70, 110}, 0, "raste"),
		st("K", 315, snijeg.Pragovi{205, 275, 310}, 3, "miruje"),
		st("L", 95, snijeg.Pragovi{90, 110, 130}, 1, "topi se"),
	}
}

// Kartica: retci po rijekama, razina, traka s crticama, trend i podnožje;
// alarm se zasad ne prikazuje.
func TestKarticaSnijega(t *testing.T) {
	sad := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	zadnji := sad.Unix()/86400 - 1
	k := karticaSnijega(stanjaSnijega(zadnji), sad, "/prognoze/vrijeme")
	p := k.Podaci.(SnijegNaslovne)
	if k.ID != kSnijeg || k.Naslov != "Snijeg u Alpama" || len(p.Skupine) != 2 || p.Skupine[0].Rijeka != "Drava" || len(p.Skupine[1].Retci) != 2 {
		t.Fatalf("kartica %+v", k)
	}
	a, b := p.Skupine[0].Retci[0], p.Skupine[0].Retci[1]
	if a.Klasa != "kisa-narancasto" || a.Rijetko != "jednom u 5 zima" || a.Mm != "170 mm vode" || a.Trend != "raste" ||
		a.Popuna != 61.8 || len(a.Crtice) != 3 || a.Crtice[2].Lijevo != 80 || a.URL != "/slivovi#sliv-A" {
		t.Errorf("Gornja Drava %+v", a)
	}
	if b.Klasa != "" || b.Rijetko != "" {
		t.Errorf("Mura ispod praga %+v", b)
	}
	if l := p.Skupine[1].Retci[1]; l.Rijetko != "jednom u 3 zime" || l.Klasa != "kisa-zuto" {
		t.Errorf("Traun i Enns %+v", l)
	}
	if k := p.Skupine[1].Retci[0]; k.Rijetko != "jednom u 10 zima" || k.Popuna != 81.3 {
		t.Errorf("Inn i Salzach %+v", k)
	}
	if p.Kasni != "" || p.Alarm != nil {
		t.Errorf("kasni %q, alarm %v", p.Kasni, p.Alarm)
	}

	o := novaOkolinaNaslovne(t)
	var b2 bytes.Buffer
	if err := o.h.tmpl.ExecuteTemplate(&b2, "karticaNaslovne", k); err != nil {
		t.Fatal(err)
	}
	html := b2.String()
	for _, zeli := range []string{`id="kartica-snijeg-u-alpama"`, "Snijeg u Alpama", "Na tlu je puno snijega.", ">Drava<", ">Dunav<",
		"Južni i Istočni Tirol, Koruška, slovenska Drava do Borla", `class="kisa-redak snijeg-redak snijeg-ispod"`,
		`<span class="badge kisa-crveno">jednom u 10 zima</span>`, `style="width: 61.8%"`, "topi se",
		"Crtice: toliko snijega bude jednom u 3, 5 i 10 zima.", "Kartica nestane kad snijeg u svim slivovima padne ispod pola praga za 3 zime i bude kao obično za ovo doba.",
		"Snijeg na tlu: SNOWGRID, GeoSphere Austria (austrijski dio sliva, kasni 1–2 dana).",
		"Prognoza vodostaja računa s topljenjem snijega.", `href="/prognoze/vrijeme"`, "Više na Prognoze › Vrijeme"} {
		if !strings.Contains(html, zeli) {
			t.Errorf("kartica nema %q", zeli)
		}
	}
	if strings.Contains(html, "snijeg-alarm") || strings.Contains(html, "Ovako je bilo") {
		t.Error("alarm se prikazuje")
	}

}

// Upozorenje za Dunav: okvir iznad glave kartice s rečenicom i crveni redak
// ispod zadnjeg sliva Dunava; Drava ga nema.
func TestKarticaSnijegaUpozorenje(t *testing.T) {
	sad := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	sa := stanjaSnijega(sad.Unix()/86400 - 1)
	a := &snijeg.AlarmRijeke{Rijeka: "Dunav", Mm: 81.4, Topljenje: 52.6, Godina: 2}
	sa[2].Alarm, sa[3].Alarm = a, a
	k := karticaSnijega(sa, sad, "")
	p := k.Podaci.(SnijegNaslovne)
	zeli := "U idućih 5 dana s Alpa u Dunav stiže oko 81 mm vode (kiša i otopljeni snijeg), toliko bude jednom u 2 godine."
	if p.Alarm == nil || p.Alarm.Naslov != "Kiša i topljenje na puno snijega!" || p.Alarm.Tekst != zeli {
		t.Fatalf("upozorenje %+v", p.Alarm)
	}
	if p.Skupine[0].Alarm != "" || p.Skupine[1].Alarm != "idućih 5 dana stiže 81 mm vode, od toga 53 mm otopljeni snijeg" {
		t.Errorf("retci upozorenja %q / %q", p.Skupine[0].Alarm, p.Skupine[1].Alarm)
	}
	o := novaOkolinaNaslovne(t)
	var b bytes.Buffer
	if err := o.h.tmpl.ExecuteTemplate(&b, "karticaNaslovne", k); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	okvir, glava := strings.Index(html, `class="snijeg-alarm" role="alert"`), strings.Index(html, `class="kartica-glava"`)
	savjet := "<p class=\"snijeg-alarm-tekst\">Ovako je bilo 7–11 dana prije velikih voda 1965., 1975. i 2006. Prati prognozu vodostaja i pripremi obranu.</p>"
	if okvir < 0 || glava < okvir || !strings.Contains(html, zeli) || !strings.Contains(html, savjet) {
		t.Errorf("okvir upozorenja nije iznad glave (%d, %d)", okvir, glava)
	}
	redak := strings.Index(html, `<p class="snijeg-redak-alarm">`)
	if redak < strings.Index(html, "Traun i Enns") || !strings.Contains(html, "idućih 5 dana stiže 81 mm vode, od toga 53 mm otopljeni snijeg") ||
		strings.Count(html, "snijeg-redak-alarm") != 1 {
		t.Errorf("crveni redak nije ispod Trauna i Ennsa: %d", redak)
	}

	// obje rijeke: jedna rečenica
	d := &snijeg.AlarmRijeke{Rijeka: "Drava", Mm: 80.6, Topljenje: 8, Godina: 5}
	sa[0].Alarm, sa[1].Alarm = d, d
	a.Mm = 91
	p = karticaSnijega(sa, sad, "").Podaci.(SnijegNaslovne)
	zeli = "U idućih 5 dana s Alpa u Dravu stiže oko 81 mm vode (toliko bude jednom u 5 godina), a u Dunav oko 91 mm (jednom u 2 godine); to su kiša i otopljeni snijeg."
	if p.Alarm == nil || p.Alarm.Tekst != zeli {
		t.Errorf("obje rijeke: %+v", p.Alarm)
	}
	if p.Skupine[0].Alarm != "idućih 5 dana stiže 81 mm vode, od toga 8 mm otopljeni snijeg" {
		t.Errorf("Drava: %q", p.Skupine[0].Alarm)
	}
	if r := rijetkoVode(10); r != "jednom u 10 godina" {
		t.Errorf("rijetko %q", r)
	}
}

// Sliv ispod praga za 3 zime, ali s neobično puno snijega za ovo doba:
// kartica je tu, a natpis je „za ovo doba” narančasto.
func TestKarticaSnijegaZaOvoDoba(t *testing.T) {
	sad := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	sa := stanjaSnijega(sad.Unix()/86400 - 1)
	for i := range sa {
		sa[i].Ukljucen, sa[i].Razina = false, 0
	}
	if snijegUkljucen(sa) {
		t.Fatal("kartica bez ijednog sliva")
	}
	sa[1].PunoZaDoba = true
	if !snijegUkljucen(sa) {
		t.Fatal("kartice nema, a Mura ima puno snijega za ovo doba")
	}
	p := karticaSnijega(sa, sad, "").Podaci.(SnijegNaslovne)
	if r := p.Skupine[0].Retci[1]; r.Rijetko != "za ovo doba: više nego u 9 od 10 godina" || r.Klasa != "kisa-narancasto" {
		t.Errorf("Mura %+v", r)
	}
	if r := p.Skupine[0].Retci[0]; r.Rijetko != "" || r.Klasa != "" {
		t.Errorf("Gornja Drava %+v", r)
	}
	// prag za zime ima prednost
	sa[1].Razina = 1
	if r := redakSnijega(sa[1]); r.Rijetko != "jednom u 3 zime" || r.Klasa != "kisa-zuto" {
		t.Errorf("Mura na pragu %+v", r)
	}
	if p.Alarm != nil {
		t.Error("upozorenje bez vode")
	}
}

// Kad upozorenje na topljenje nije provjereno, obavijest se vidi uz sliv na
// kartici na Naslovnoj i na stranici Slivovi, bez okvira prave opasnosti.
func TestKarticaSnijegaNeprovjereno(t *testing.T) {
	sad := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	sa := stanjaSnijega(sad.Unix()/86400 - 1)
	const tekst = "Upozorenje na topljenje nije provjereno. Na ovom računalu nema dovoljno dugog niza kiše."
	sa[0].PunoZaDoba = true
	sa[0].AlarmNeprovjeren = tekst

	k := karticaSnijega(sa, sad, "")
	o := novaOkolinaNaslovne(t)
	var b bytes.Buffer
	if err := o.h.tmpl.ExecuteTemplate(&b, "karticaNaslovne", k); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	if strings.Count(html, tekst) != 1 {
		t.Errorf("Naslovna: obavijest se pojavljuje %d puta, želim 1", strings.Count(html, tekst))
	}
	if strings.Contains(html, "snijeg-alarm") {
		t.Error("neprovjereno ne smije paliti okvir prave opasnosti")
	}

	sk := SkupinaKisomjera{
		Sliv:   models.Sliv{Oznaka: "A", Naziv: "Drava iznad Borla"},
		Snijeg: snijegSliva(sa[0], "Drava iznad Borla", sad),
	}
	skB := SkupinaKisomjera{
		Sliv:   models.Sliv{Oznaka: "B", Naziv: "Mura"},
		Snijeg: snijegSliva(sa[1], "Mura", sad),
	}
	htmlSlivovi := iscrtaj(t, "slivovi.html", SlivoviPageData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{},
		Skupine:     []SkupinaKisomjera{sk, skB},
	})
	if strings.Count(htmlSlivovi, tekst) != 1 {
		t.Errorf("Slivovi: obavijest se pojavljuje %d puta, želim 1", strings.Count(htmlSlivovi, tekst))
	}
}

// Redak bez podataka, bez pragova i bez snijega; SNOWGRID koji kasni.
func TestRedakSnijegaRubovi(t *testing.T) {
	s, _ := snijeg.AlpskiSliv("B")
	if r := redakSnijega(snijeg.StanjeSliva{Sliv: s}); r.Mm != "—" || r.Popuna != 0 || r.Opis != "nema podataka o snijegu" {
		t.Errorf("bez podataka %+v", r)
	}
	if r := redakSnijega(snijeg.StanjeSliva{Sliv: s, Ima: true, Mm: 40}); r.Popuna != 80 || len(r.Crtice) != 0 || r.Opis != "40 mm vode" {
		t.Errorf("bez pragova %+v", r)
	}
	if r := redakSnijega(snijeg.StanjeSliva{Sliv: s, Ima: true}); r.Popuna != 0 || r.Crtice != nil {
		t.Errorf("bez snijega %+v", r)
	}
	sad := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	if k := kasniSnijeg(stanjaSnijega(sad.Unix()/86400-5), sad); k != "Podaci o snijegu kasne: zadnji je od 19. 11., pa se prikazuje on." {
		t.Errorf("kasni: %q", k)
	}
}

// Na Naslovnoj: kartica je tu dok je ijedan sliv uključen, a nema je kad
// snijeg nije rijedak, kad izvora nema i kad se ne da pročitati.
func TestNaslovnaSnijeg(t *testing.T) {
	o := novaOkolinaNaslovne(t)
	admin := &models.UserPermissions{IsGlobalAdmin: true, User: models.User{IsGlobalAdmin: true}}
	zadnji := time.Now().Unix()/86400 - 1
	stanja, greska := stanjaSnijega(zadnji), error(nil)
	o.h.SetIzvori(IzvoriNaslovne{Snijeg: func() ([]snijeg.StanjeSliva, error) { return stanja, greska }})
	if s := o.zovi("/", admin).Body.String(); !strings.Contains(s, `id="kartica-snijeg-u-alpama"`) || !strings.Contains(s, "jednom u 5 zima") {
		t.Error("kartice snijega nema, a snijeg je rijedak")
	}
	for i := range stanja {
		stanja[i].Ukljucen = false
	}
	if s := o.zovi("/", admin).Body.String(); strings.Contains(s, "kartica-snijeg-u-alpama") {
		t.Error("kartica snijega je tu, a nijedan sliv nije uključen")
	}
	greska = errors.New("baza")
	if s := o.zovi("/", admin).Body.String(); strings.Contains(s, "kartica-snijeg-u-alpama") {
		t.Error("kartica snijega je tu uz grešku")
	}
	o.h.SetIzvori(IzvoriNaslovne{})
	if s := o.zovi("/", admin).Body.String(); strings.Contains(s, "kartica-snijeg-u-alpama") {
		t.Error("kartica snijega je tu bez izvora")
	}
	// račun koji ne vidi Prognoze nema poveznicu „Više”
	stanja, greska = stanjaSnijega(zadnji), nil
	o.h.SetIzvori(IzvoriNaslovne{Snijeg: func() ([]snijeg.StanjeSliva, error) { return stanja, greska }})
	if k, ima := o.h.karticaSnijega(models.Visibility{models.ModuleJournals: true}); !ima || k.Podaci.(SnijegNaslovne).Vise != "" {
		t.Errorf("poveznica bez Prognoza: %+v", k.Podaci)
	}
	if s, err := (&Server{}).snijegSlivova(); s != nil || err != nil {
		t.Errorf("poslužitelj bez snijega: %v %v", s, err)
	}
}

// Krivulja: os, mjeseci, danas, puna i crtkana crta i pragovi s natpisima.
func TestCrtajSnijegNaTlu(t *testing.T) {
	danas := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC).Unix() / 86400
	od := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC).Unix() / 86400
	p := snijeg.Pragovi{130, 160, 220}
	g := string(crtajSnijegNaTlu(grafSnijega{Sezona: []snijeg.TockaKrivulje{{Dan: od, Mm: 0}, {Dan: danas - 1, Mm: 170}},
		Procjena: []snijeg.TockaKrivulje{{Dan: danas - 1, Mm: 170}, {Dan: danas + 5, Mm: 160}}, Pragovi: &p, Od: od, Danas: danas,
		Sirina: 960, Visina: 260, Opis: "Snijeg <A>"}))
	for _, zeli := range []string{`<svg class="graf-snijega" viewBox="0 0 960 260" role="img" aria-label="Snijeg &lt;A&gt;">`,
		">1. 9.<", ">1. 11.<", ">danas<", `class="graf-snijega-snowgrid"`, `class="graf-snijega-procjena"`,
		`class="graf-snijega-prag kisa-crveno"`, ">3 zime 130<", ">5 zima 160<", ">10 zima 220<", `class="graf-snijega-zadnji"`, ">250<"} {
		if !strings.Contains(g, zeli) {
			t.Errorf("krivulja nema %q", zeli)
		}
	}
	if !strings.Contains(g, ">1. 8.<") {
		t.Error("nema 1. 8.")
	}
	if crtajSnijegNaTlu(grafSnijega{}) != "" || crtajSnijegNaTluZaSve(grafSnijega{}, 960, 260) != "" {
		t.Error("prazna krivulja")
	}
	// za računalo i za mobitel
	if g := string(crtajSnijegNaTluZaSve(grafSnijega{Sezona: []snijeg.TockaKrivulje{{Dan: od, Mm: 5}}, Pragovi: &p, Od: od, Danas: danas}, 960, 260)); !strings.Contains(g, `viewBox="0 0 960 260"`) ||
		!strings.Contains(g, `<div class="graf-snijega-usko"><svg class="graf-snijega" viewBox="0 0 360 220"`) {
		t.Errorf("dvije krivulje: %.300s", g)
	}
	// bez pragova os je po snijegu, a velik snijeg dobije veći korak
	g = string(crtajSnijegNaTlu(grafSnijega{Sezona: []snijeg.TockaKrivulje{{Dan: od, Mm: 900}}, Od: od, Danas: danas, Sirina: 640, Visina: 190}))
	if !strings.Contains(g, ">1.000<") || strings.Contains(g, "graf-snijega-prag") {
		t.Errorf("os bez pragova: %s", g)
	}
}
