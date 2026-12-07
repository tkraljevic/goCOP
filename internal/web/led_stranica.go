package web

import (
	"context"
	"fmt"
	"html/template"
	"log"
	"math"
	"net/http"
	"strings"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
)

// Prognoze › Led (crtež od 30. 11. 2026.): za izabranu postaju četiri
// pločice (zbroj danas, najviše u 8 dana, vjerojatnost leda i ledostaja),
// izvješće riječima, grafikon zbroja hladnih dana kroz sezonu s pojasevima
// stanja i tablica dana prognoze. Na stranicu vode retci kartice Led na
// rijekama.

// LedPageData su podaci stranice Prognoze › Led.
type LedPageData struct {
	PrognozePageData
	Postaje  []CipPrognoze
	Poruka   string // zašto prognoze nema: isključena, izvan sezone, greška
	Odabrana *PostajaLeda
}

// PostajaLeda je izabrana postaja na stranici.
type PostajaLeda struct {
	Naziv     string
	Uzvodna   bool
	Ima       bool // ima temperature za danas
	Plocice   []PlocicaLeda
	Poruke    []string // motrenje i uzbuna, kao na kartici
	Uzbuna    bool
	Izvjestaj []string
	Graf      template.HTML
	Razredi   []RazredKljuca // ključ boja ispod grafikona
	Dani      []DanLeda
	// Opazanje je zadnja ledena pojava upisana uz očitanje letve u sezoni,
	// riječima; prazno kad se ne zna (bez očitanja ili uzvodna postaja).
	Opazanje string
	// Voda je rečenica o temperaturi vode i njezinu izvoru; prazna za
	// uzvodnu postaju.
	Voda string
}

// RazredKljuca je stanje iz interpretacijske tablice u ključu grafikona:
// boja pojasa, naziv, raspon zbroja i rečenica za izvješće.
type RazredKljuca struct {
	Razred                  int
	Naziv, Raspon, Recenica string
	Danas                   bool // postaja je danas u tom stanju
}

// PlocicaLeda je jedna od četiri pločice na vrhu.
type PlocicaLeda struct {
	Natpis, Vrijednost, Pod, Klasa string
}

// DanLeda je redak tablice dana od danas do kraja prognoze.
type DanLeda struct {
	Datum, Temp, Zbroj, Stanje, Klasa string
	// Voda je temperatura vode toga dana, a VodaIzvor odakle je i kad
	// („HIS2000, 6. 12.”); prazno kad je nema.
	Voda, VodaIzvor string
	// Topao kaže je li dan brojen kao topao: „topao dan 1 od 2”.
	Topao string
	Danas           bool
}

// LedPrognozaHandler slaže stranicu Prognoze › Led.
type LedPrognozaHandler struct {
	tmpl  *template.Template
	glava func(*http.Request) PrognozePageData
	izvor func() *led.Izvor
	// opazanja daju zadnje očitanje s ledom po šifri letve od trenutka od;
	// nil kad očitanja nema odakle čitati
	opazanja func(ctx context.Context, kodovi []string, od time.Time) (map[string]models.Reading, error)
}

// ShowLed pokazuje stranicu; ?postaja= bira postaju
func (h *LedPrognozaHandler) ShowLed(w http.ResponseWriter, r *http.Request) {
	data := LedPageData{}
	if h.glava != nil {
		data.PrognozePageData = h.glava(r)
	}
	stanja, poruka := h.stanja()
	data.Poruka = poruka
	if len(stanja) > 0 {
		i := odabranaPostajaLeda(stanja, r.URL.Query().Get("postaja"))
		data.Postaje = cipoviLeda(stanja, i)
		p := postajaLeda(stanja[i])
		p.Opazanje = h.opazanjeLeda(r.Context(), stanja[i])
		data.Odabrana = &p
	}
	if err := h.tmpl.ExecuteTemplate(w, "prognoze_led.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// opazanjeLeda je zadnja ledena pojava na letvi postaje od početka čitanja
// temperatura, riječima: „ledohod, 25 % površine, 30. 11. u 7:15 (Ivan
// Horvat)”. Uzvodna postaja i postaja bez očitanja nemaju ništa.
func (h *LedPrognozaHandler) opazanjeLeda(ctx context.Context, s led.Stanje) string {
	if h.opazanja == nil || s.Postaja.Uzvodna || len(s.Put) == 0 {
		return ""
	}
	o, err := h.opazanja(ctx, []string{s.Postaja.Kod}, s.Put[0].Datum)
	if err != nil {
		log.Printf("led: opažanja: %v", err)
		return ""
	}
	rd, ima := o[s.Postaja.Kod]
	if !ima {
		return "U ovoj sezoni led na letvi nije upisan."
	}
	t := rd.MeasuredAt.In(models.Zagreb)
	tekst := fmt.Sprintf("Zadnje opažanje na letvi: %s, %d. %d. u %s", rd.OpisLeda(), t.Day(), t.Month(), t.Format("15:04"))
	if o := strings.TrimSpace(rd.Observer); o != "" {
		tekst += " (" + o + ")"
	}
	return tekst + "."
}

// stanja čita procjenu; bez nje kaže zašto je nema
func (h *LedPrognozaHandler) stanja() ([]led.Stanje, string) {
	var iz *led.Izvor
	if h.izvor != nil {
		iz = h.izvor()
	}
	if iz == nil {
		return nil, "Prognoza leda na ovom računalu još ne radi: čeka prvo preuzimanje temperatura."
	}
	p := iz.Postavke()
	if !p.Ukljucen {
		return nil, "Prognoza leda je isključena u postavkama prognoza."
	}
	stanja, err := iz.Stanja()
	if err != nil {
		log.Printf("led: %v", err)
		return nil, "Temperature za led trenutno se ne mogu pročitati. Pokušaj ponovno za nekoliko minuta."
	}
	if len(stanja) == 0 {
		return nil, fmt.Sprintf("Prognoza leda radi u sezoni leda, od %d. %d. do %d. %d.",
			p.SezonaOd.Dan, p.SezonaOd.Mjesec, p.SezonaDo.Dan, p.SezonaDo.Mjesec)
	}
	return stanja, ""
}

// odabranaPostajaLeda je postaja iz adrese, a bez nje naša postaja s
// najvećim zbrojem u prognozi (prva kad nigdje nije hladno)
func odabranaPostajaLeda(stanja []led.Stanje, kod string) int {
	naj := -1
	for i, s := range stanja {
		if s.Postaja.Kod == kod {
			return i
		}
		if !s.Postaja.Uzvodna && s.Ima && (naj < 0 || s.Najvise > stanja[naj].Najvise) {
			naj = i
		}
	}
	return max(naj, 0)
}

// cipoviLeda su čipovi postaja; uzvodne nose oznaku zemlje
func cipoviLeda(stanja []led.Stanje, odabrana int) []CipPrognoze {
	out := make([]CipPrognoze, 0, len(stanja))
	for i, s := range stanja {
		naziv := s.Postaja.Naziv
		if s.Postaja.Uzvodna {
			naziv += " (HU)"
		}
		out = append(out, CipPrognoze{Oznaka: s.Postaja.Kod, Naziv: naziv, URL: "/prognoze/led?postaja=" + s.Postaja.Kod,
			Odabran: i == odabrana, Prazan: !s.Ima, Napomena: napomenaCipaLeda(s)})
	}
	return out
}

// napomenaCipaLeda: postaja bez temperatura je zasivljena
func napomenaCipaLeda(s led.Stanje) string {
	if s.Ima {
		return ""
	}
	return "Nema temperatura za danas."
}

// postajaLeda slaže sve što stranica pokazuje za postaju
func postajaLeda(s led.Stanje) PostajaLeda {
	p := PostajaLeda{Naziv: s.Postaja.Naziv, Uzvodna: s.Postaja.Uzvodna, Ima: s.Ima}
	if !s.Ima {
		return p
	}
	p.Plocice = plociceLeda(s)
	if m := porukaMotrenja(s); m != "" {
		p.Poruke = append(p.Poruke, m)
	}
	if s.Uzbuna {
		p.Uzbuna = true
		p.Poruke = append([]string{fmt.Sprintf("Prognoza do %s prelazi 100. Ledostaj je vjerojatan.", datumLeda(s.DanNajvise))}, p.Poruke...)
	}
	p.Izvjestaj = izvjestajLeda(s)
	p.Voda = vodaLeda(s)
	p.Graf = crtajLedZaSve(s)
	p.Razredi = razrediKljuca(s)
	p.Dani = daniLeda(s)
	return p
}

// plociceLeda: zbroj danas, najviše u 8 dana, vjerojatnost leda i ledostaja
func plociceLeda(s led.Stanje) []PlocicaLeda {
	rn := s.Postaja.Razred(s.Najvise)
	najvise := PlocicaLeda{Natpis: "Najviši FDD u 8 dana", Vrijednost: brojHRf(math.Round(s.Najvise), 0),
		Pod: led.Razredi[rn].Naziv + ", " + datumLeda(s.DanNajvise), Klasa: klaseLeda[rn]}
	if s.Najvise <= s.FDD+0.5 {
		najvise.Pod = "ne raste u prognozi"
	}
	out := []PlocicaLeda{
		{Natpis: "FDD danas", Vrijednost: brojHRf(math.Round(s.FDD), 0), Pod: led.Razredi[s.Razred].Naziv, Klasa: klaseLeda[s.Razred]},
		najvise,
	}
	if s.Postaja.Uzvodna {
		return append(out, PlocicaLeda{Natpis: "Vjerojatnost leda", Vrijednost: "—", Pod: "samo za naše postaje"},
			PlocicaLeda{Natpis: "Vjerojatnost ledostaja", Vrijednost: "—", Pod: "samo za naše postaje"})
	}
	u := "u stanju " + strings.ToLower(led.Razredi[s.Razred].Naziv)
	return append(out, PlocicaLeda{Natpis: "Vjerojatnost leda", Vrijednost: postoLeda(s.PLed), Pod: u},
		PlocicaLeda{Natpis: "Vjerojatnost ledostaja", Vrijednost: postoLeda(s.PLedostaj), Pod: u})
}

// izvjestajLeda je izvješće riječima: stanje danas i što donosi prognoza
func izvjestajLeda(s led.Stanje) []string {
	danas := fmt.Sprintf("Danas je zbroj hladnih dana %s: %s. %s", brojHRf(math.Round(s.FDD), 0),
		strings.ToLower(led.Razredi[s.Razred].Naziv), s.Postaja.Recenica(s.Razred))
	out := []string{danas}
	rn := s.Postaja.Razred(s.Najvise)
	switch {
	case s.Najvise > s.FDD+0.5 && rn > s.Razred:
		out = append(out, fmt.Sprintf("Do %s zbroj naraste do %s: %s. %s", datumLeda(s.DanNajvise), brojHRf(math.Round(s.Najvise), 0),
			strings.ToLower(led.Razredi[rn].Naziv), s.Postaja.Recenica(rn)))
	case s.Najvise > s.FDD+0.5:
		out = append(out, fmt.Sprintf("Do %s zbroj naraste do %s, a stanje ostaje isto.", datumLeda(s.DanNajvise), brojHRf(math.Round(s.Najvise), 0)))
	case s.Hladno:
		out = append(out, "U prognozi za 8 dana zbroj ne raste.")
	default:
		out = append(out, "U prognozi za 8 dana nema dana ispod 0 °C.")
	}
	return out
}

// daniLeda su dani od danas do kraja prognoze
func daniLeda(s led.Stanje) []DanLeda {
	var out []DanLeda
	for _, t := range s.Put {
		if t.Datum.Before(s.Dan) {
			continue
		}
		r := s.Postaja.Razred(t.FDD)
		// Dvije decimale samo ovdje: dan od 1,96 °C nije topao, a s jednom
		// decimalom piše 2,0 (odluka voditelja 6. 12. 2026.).
		d := DanLeda{Datum: datumLeda(t.Datum), Temp: stupnjeviLeda(t.Temp, 2) + "\u00a0°C", Topao: natpisToplog[t.Topao],
			Zbroj: brojHRf(math.Round(t.FDD), 0), Stanje: led.Razredi[r].Naziv, Klasa: klaseLeda[r], Danas: t.Datum.Equal(s.Dan)}
		v := t.Voda
		if d.Danas {
			v = s.Voda // jutros ili, dok jutarnje nema, jučer
		}
		if v != nil {
			d.Voda = stupnjeviLeda(v.Temp, 1) + "\u00a0°C"
			d.VodaIzvor = v.Izvor + ", " + datumLeda(v.Kad.In(models.Zagreb))
		}
		out = append(out, d)
	}
	return out
}

// natpisToplog kaže uz temperaturu kako pravila broje topao dan.
var natpisToplog = map[led.Topao]string{
	led.TopaoPrvi:  "topao dan 1 od 2",
	led.TopaoDrugi: "topao dan 2 od 2, zbroj se vraća na nulu",
	led.TopaoVrlo:  "4\u00a0°C ili više, zbroj se vraća na nulu",
}

// vodaLeda je rečenica o vodi ispod izvješća: zadnja temperatura s
// izvorom i vremenom. Zbroj računa samo zrak, a topla voda kaže da led
// vjerojatno još kasni (Odluke (7. 12. 2026.)).
func vodaLeda(s led.Stanje) string {
	if s.Postaja.Uzvodna {
		return ""
	}
	if s.Voda == nil {
		return "Temperatura vode nije poznata ni za danas ni za jučer."
	}
	t := s.Voda.Kad.In(models.Zagreb)
	kad := fmt.Sprintf("(%s, %d. %d. u %s)", s.Voda.Izvor, t.Day(), t.Month(), t.Format("15:04"))
	if s.Voda.Temp > led.PragVode {
		return fmt.Sprintf("Voda je još %s\u00a0°C %s; led se obično javlja tek kad padne ispod 1\u00a0°C.",
			stupnjeviLeda(s.Voda.Temp, 1), kad)
	}
	return fmt.Sprintf("Voda je %s\u00a0°C %s.", stupnjeviLeda(s.Voda.Temp, 1), kad)
}

// stupnjeviLeda: temperatura s pravim znakom minus („−6,0”), bez „−0,0”
func stupnjeviLeda(v float64, decimala int) string {
	k := math.Pow(10, float64(decimala))
	v = math.Round(v*k) / k
	if v == 0 {
		v = 0 // i −0
	}
	return strings.Replace(brojHRf(v, decimala), "-", "−", 1)
}

// razrediKljuca su stanja postaje s rasponima zbroja: „ispod 10”,
// „10 do 25”, „100 i više”
func razrediKljuca(s led.Stanje) []RazredKljuca {
	g := s.Postaja.Granice
	out := make([]RazredKljuca, len(led.Razredi))
	for i, r := range led.Razredi {
		var raspon string
		switch {
		case i == 0:
			raspon = "ispod " + brojHRf(g[0], 0)
		case i == len(g):
			raspon = brojHRf(g[i-1], 0) + " i više"
		default:
			raspon = brojHRf(g[i-1], 0) + " do " + brojHRf(g[i], 0)
		}
		out[i] = RazredKljuca{Razred: i, Naziv: r.Naziv, Raspon: raspon, Recenica: s.Postaja.Recenica(i), Danas: i == s.Razred}
	}
	return out
}
