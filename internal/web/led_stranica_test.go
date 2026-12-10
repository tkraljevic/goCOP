package web

import (
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
	webassets "gocop/web"
)

func predlozakLeda(t *testing.T) *template.Template {
	t.Helper()
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	return template.Must(template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("prognoze_led.html")...))
}

// izvorLedaProba: Batina i Mohács od 1. 11. 2025. do 26. 1. 2026. po +3 °C,
// od 10. 1. po −6 °C, a zadnji dan +5 °C; danas je 18. 1. u 9 h. Zbroj je
// danas 54, do 25. 1. naraste do 96, a 26. 1. pravila ga vraćaju na nulu.
// Ostale postaje nemaju temperature.
func izvorLedaProba(p led.Postavke) *led.Izvor {
	od := time.Date(2025, 11, 1, 0, 0, 0, 0, models.Zagreb)
	sati := map[int64]float64{}
	for d := od; !d.After(time.Date(2026, 1, 26, 0, 0, 0, 0, models.Zagreb)); d = d.AddDate(0, 0, 1) {
		t := 3.0
		if !d.Before(time.Date(2026, 1, 10, 0, 0, 0, 0, models.Zagreb)) {
			t = -6
		}
		if d.Day() == 26 && d.Month() == time.January {
			t = 5
		}
		for h := range 24 {
			sati[d.Add(time.Duration(h)*time.Hour).Unix()/3600] = t
		}
	}
	return &led.Izvor{Postavke: func() led.Postavke { return p }, Lokacija: models.Zagreb,
		Sada: func() time.Time { return time.Date(2026, 1, 18, 9, 0, 0, 0, models.Zagreb) },
		Temperature: func(_, _ int64) (map[string]map[int64]float64, error) {
			return map[string]map[int64]float64{led.KodTocke("batina"): sati, led.KodTocke("mohacs"): sati}, nil
		}}
}

func TestStranicaLeda(t *testing.T) {
	iz := izvorLedaProba(led.ZadanePostavke())
	h := &LedPrognozaHandler{tmpl: predlozakLeda(t), glava: func(*http.Request) PrognozePageData { return PrognozePageData{} },
		izvor: func() *led.Izvor { return iz }}
	w := httptest.NewRecorder()
	h.ShowLed(w, zahtjevAdmina("/prognoze/led"))
	s := w.Body.String()
	for _, zeli := range []string{`href="/prognoze/led" class="prog-odjel" aria-current="page"`, `aria-current="true">Batina</a>`,
		`class="uzd-cip prog-cip prog-cip-prazan" title="Nema temperatura za danas." aria-disabled="true">Vukovar`, ">Mohács (HU)<",
		`<h2 class="led-naslov">Batina</h2>`, "Batina: zbroj hladnih dana je 54. Počni motrenje leda.",
		`<span class="led-plocica-broj">54</span>`, `<span class="led-plocica-broj">96</span>`, "Jak ledohod, moguć ledostaj, 25.\u00a01.",
		"Danas je zbroj hladnih dana 54: obalni led i ledohod.", "Do 25.\u00a01. zbroj naraste do 96: jak ledohod, moguć ledostaj.",
		`class="graf-snijega graf-leda"`, `class="graf-leda-otapanje"`, `class="graf-leda-pojas razred-4"`, ">Ledostaj vjerojatan</text>",
		`<tr class="led-dani-danas">`, "18.\u00a01. (danas)", "−6,00\u00a0°C",
		"5,00\u00a0°C <small class=\"text-muted\">4\u00a0°C ili više, zbroj se vraća na nulu</small>", "ako se led otapa postupno",
		`<li class="led-razred-danas"><span class="kisa-kljuc-boja led-razred-2"></span><span><strong>Obalni led i ledohod</strong> · 25 do 60 (danas)`,
		`led-razred-0"></span><span><strong>Bez leda</strong> · ispod 10<`, `<strong>Ledostaj vjerojatan</strong> · 100 i više<`} {
		if !strings.Contains(s, zeli) {
			t.Errorf("stranica nema %q", zeli)
		}
	}
	if n := strings.Count(s, "<tr>") + strings.Count(s, `<tr class="led-dani-danas">`); n != 10 {
		t.Errorf("redaka u tablici %d, želim zaglavlje i 9 dana (18.–26. 1.)", n)
	}

	w = httptest.NewRecorder()
	h.ShowLed(w, zahtjevAdmina("/prognoze/led?postaja=mohacs"))
	if s := w.Body.String(); !strings.Contains(s, `<h2 class="led-naslov">Mohács</h2>`) || !strings.Contains(s, "samo za naše postaje") ||
		strings.Contains(s, "Počnite motrenje") {
		t.Error("uzvodna postaja: bez vjerojatnosti i bez poruke o motrenju")
	}
	w = httptest.NewRecorder()
	h.ShowLed(w, zahtjevAdmina("/prognoze/led?postaja=vukovar"))
	if s := w.Body.String(); !strings.Contains(s, "Za ovu postaju nema temperatura za danas.") || strings.Contains(s, "led-plocice") {
		t.Error("postaja bez temperatura")
	}
}

func TestStranicaLedaBezProcjene(t *testing.T) {
	isklj := led.ZadanePostavke()
	isklj.Ukljucen = false
	ljeto := izvorLedaProba(led.ZadanePostavke())
	ljeto.Sada = func() time.Time { return time.Date(2026, 7, 1, 9, 0, 0, 0, models.Zagreb) }
	greska := izvorLedaProba(led.ZadanePostavke())
	greska.Temperature = func(_, _ int64) (map[string]map[int64]float64, error) { return nil, errors.New("baza") }
	for _, c := range []struct {
		iz   *led.Izvor
		zeli string
	}{
		{nil, "čeka prvo preuzimanje temperatura"},
		{izvorLedaProba(isklj), "Prognoza leda je isključena"},
		{ljeto, "Prognoza leda radi u sezoni leda, od 1. 12. do 31. 3."},
		{greska, "Temperature za led trenutno se ne mogu pročitati."},
	} {
		h := &LedPrognozaHandler{tmpl: predlozakLeda(t), izvor: func() *led.Izvor { return c.iz }}
		w := httptest.NewRecorder()
		h.ShowLed(w, zahtjevAdmina("/prognoze/led"))
		if s := w.Body.String(); !strings.Contains(s, c.zeli) || strings.Contains(s, "led-plocice") {
			t.Errorf("želim %q", c.zeli)
		}
	}
	h := &LedPrognozaHandler{tmpl: template.Must(template.New("x").Parse(`{{.Nema}}`))}
	w := httptest.NewRecorder()
	h.ShowLed(w, zahtjevAdmina("/prognoze/led"))
	if w.Code != 500 {
		t.Errorf("predložak s greškom: %d", w.Code)
	}
}

func TestIzvjestajLeda(t *testing.T) {
	st := stanjaLedaPrimjer()
	bat := st[1] // 34 → 47,5: raste, a stanje ostaje isto
	if r := izvjestajLeda(bat); len(r) != 2 || r[1] != "Do 22.\u00a01. zbroj naraste do 48, a stanje ostaje isto." {
		t.Errorf("Batina %q", r)
	}
	bat.Najvise = bat.FDD
	if r := izvjestajLeda(bat); r[1] != "U prognozi za 8 dana zbroj ne raste." {
		t.Errorf("bez rasta %q", r)
	}
	bat.Hladno = false
	if r := izvjestajLeda(bat); r[1] != "U prognozi za 8 dana nema dana ispod 0 °C." {
		t.Errorf("toplo %q", r)
	}
	if p := plociceLeda(bat); p[1].Pod != "ne raste u prognozi" {
		t.Errorf("pločica najviše %+v", p[1])
	}
	if crtajLedZaSve(bat) != "" || crtajLed(grafLeda{}) != "" || opisGrafaLeda(bat) != "" {
		t.Error("grafikon bez dana")
	}
	if odDana(nil, bat.Dan) != nil {
		t.Error("odDana bez točaka")
	}
	if i := odabranaPostajaLeda(st, ""); st[i].Postaja.Kod != "osijek" {
		t.Errorf("zadana postaja %s, želim Osijek s najvećim zbrojem", st[i].Postaja.Kod)
	}
	if i := odabranaPostajaLeda([]led.Stanje{{Postaja: st[0].Postaja}}, ""); i != 0 {
		t.Errorf("bez temperatura: %d", i)
	}
}

func TestGrafLeda(t *testing.T) {
	danas := time.Date(2026, 1, 18, 0, 0, 0, 0, models.Zagreb)
	var put []led.TockaPuta
	for i := range 40 {
		d := danas.AddDate(0, 0, i-31)
		put = append(put, led.TockaPuta{Datum: d, FDD: float64(i) * 7, Otapanje: float64(i) * 7, Temp: -20, Prognoza: i > 31})
	}
	g := grafLeda{Put: put, Danas: danas.AddDate(0, 1, 0), Granice: [4]float64{10, 25, 60, 100}, Sirina: 360, Visina: 280}
	s := string(crtajLed(g))
	if strings.Contains(s, "graf-leda-otapanje") || strings.Contains(s, "graf-leda-natpis") {
		t.Error("otapanje jednako zbroju se ne crta, a uski grafikon nema natpise")
	}
	if gornja, korak := osLeda(g); korak != 50 || gornja != 300 {
		t.Errorf("os %v %v, želim do 300 po 50", gornja, korak)
	}
	if !strings.Contains(s, ">15. 1.<") || !strings.Contains(s, ">−20°<") {
		t.Error("uski grafikon piše i 15. u mjesecu, a temperatura −20°")
	}
	if danasNaPutu(g) != len(put)-1 {
		t.Error("bez današnjeg dana: zadnji")
	}
}

func TestKarticaLedaPoveznice(t *testing.T) {
	k := karticaLeda(stanjaLedaPrimjer(), "")
	p := k.Podaci.(LedNaslovne)
	if p.Vise != "" || p.Skupine[1].Retci[0].URL != "" {
		t.Error("bez Prognoza nema poveznica")
	}
	k = karticaLeda(stanjaLedaPrimjer(), "/prognoze/led")
	p = k.Podaci.(LedNaslovne)
	if p.Skupine[1].Retci[0].URL != "/prognoze/led?postaja=batina" || p.Skupine[1].Retci[1].URL != "" {
		t.Errorf("poveznice %+v", p.Skupine[1].Retci)
	}
}

func TestPostajaLedaUzbuna(t *testing.T) {
	osi := stanjaLedaPrimjer()[4] // Osijek: 130, prognoza 140 do 21. 1.
	p := postajaLeda(osi)
	if !p.Uzbuna || len(p.Poruke) != 2 || p.Poruke[0] != "Prognoza do 21. 1. prelazi 100. Ledostaj je vjerojatan." ||
		p.Poruke[1] != "Osijek: zbroj hladnih dana je 130. Počni motrenje leda." {
		t.Errorf("poruke %q", p.Poruke)
	}
	if !p.Razredi[4].Danas || p.Razredi[4].Raspon != "100 i više" {
		t.Errorf("ključ %+v", p.Razredi[4])
	}
}

// Voda na stranici: rečenica ispod izvješća s izvorom i vremenom, a u
// tablici današnji redak s temperaturom vode. Zbroj računa samo zrak; uz
// toplu vodu stranica kaže da se led obično javlja tek ispod 1 °C. Postaja
// bez mjerenja vode to kaže, a uzvodna postaja o vodi ne kaže ništa.
func TestStranicaLedaVoda(t *testing.T) {
	iz := izvorLedaProba(led.ZadanePostavke())
	jutro := func(d int) time.Time { return time.Date(2026, 1, d, 7, 0, 0, 0, models.Zagreb) }
	voda := 1.6
	iz.TemperatureVode = func([]led.Postaja, time.Time) (map[string][]led.MjerenjeVode, error) {
		return map[string][]led.MjerenjeVode{"batina": {
			{Kad: jutro(17), Temp: 1.8, Rang: led.RangHIS2000, Izvor: "HIS2000"},
			{Kad: jutro(18), Temp: voda, Rang: led.RangHIS2000, Izvor: "HIS2000"},
		}}, nil
	}
	h := &LedPrognozaHandler{tmpl: predlozakLeda(t), izvor: func() *led.Izvor { return iz }}
	w := httptest.NewRecorder()
	h.ShowLed(w, zahtjevAdmina("/prognoze/led?postaja=batina"))
	s := w.Body.String()
	for _, zeli := range []string{
		"Voda je još 1,6\u00a0°C (HIS2000, 18. 1. u 07:00); led se obično javlja tek kad padne ispod 1\u00a0°C.",
		"<th>Zrak</th><th>Voda</th>", "1,6\u00a0°C <small class=\"text-muted\">HIS2000, 18.\u00a01.</small>",
		"Danas je zbroj hladnih dana 54",
	} {
		if !strings.Contains(s, zeli) {
			t.Errorf("stranica nema %q", zeli)
		}
	}

	voda = 0.4
	w = httptest.NewRecorder()
	h.ShowLed(w, zahtjevAdmina("/prognoze/led?postaja=batina"))
	if s := w.Body.String(); !strings.Contains(s, "Voda je 0,4\u00a0°C (HIS2000, 18. 1. u 07:00).") {
		t.Error("hladna voda bez napomene o kašnjenju leda")
	}
	iz.TemperatureVode = nil
	w = httptest.NewRecorder()
	h.ShowLed(w, zahtjevAdmina("/prognoze/led?postaja=batina"))
	if s := w.Body.String(); !strings.Contains(s, "Temperatura vode nije poznata ni za danas ni za jučer.") {
		t.Error("bez vode stranica to mora reći")
	}
	w = httptest.NewRecorder()
	h.ShowLed(w, zahtjevAdmina("/prognoze/led?postaja=mohacs"))
	if strings.Contains(w.Body.String(), "Temperatura vode") {
		t.Error("uzvodna postaja ne govori o vodi")
	}
}
