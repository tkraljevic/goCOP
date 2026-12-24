package web

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// stranicaInventure otvara stranicu s pravim predloškom i vraća njezin tekst
func (o *okolinaSredstava) stranicaInventure(t *testing.T, adresa string) string {
	t.Helper()
	o.h.tmpl = func(stranica string) *template.Template { return predlozakStranice(t, stranica) }
	w := o.zovi(t, upravaSredstava(), http.MethodGet, adresa, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d", adresa, w.Code)
	}
	return w.Body.String()
}

// posaljiInventuru šalje obrazac i vraća adresu i poruku o grešci
func (o *okolinaSredstava) posaljiInventuru(t *testing.T, adresa string, obrazac url.Values) (string, string) {
	t.Helper()
	return preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, adresa, obrazac), "error")
}

// upisiPromet upisuje primke ili otpise s danom inventure, 31. 12. 2025.
func (o *okolinaSredstava) upisiPromet(t *testing.T, zahvati ...service.Zahvat) {
	t.Helper()
	for _, z := range zahvati {
		z.SkladisteID, z.Datum = o.sk.ID, time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb)
		if _, err := o.svc.Provedi(context.Background(), o.osoba, upravaSredstava(), z); err != nil {
			t.Fatal(err)
		}
	}
}

const novaInventura = "/popis?dan=2025-12-31"

// redakStranice je redak tablice u kojem je zadani tekst
func redakStranice(t *testing.T, tijelo, tekst string) string {
	t.Helper()
	for _, r := range strings.Split(tijelo, "<tr")[1:] {
		if strings.Contains(r, tekst) {
			return r
		}
	}
	t.Fatalf("nema retka s %q", tekst)
	return ""
}

// Poslije spremanja nacrta stigle su lopate, a otpisane su sve prazne vreće.
// Nacrt, obrazac i Excel pokazuju sadašnje knjižno stanje i uz ta dva retka
// kažu koliko je bilo. Prebrojano ostaje kako je upisano. Redak kojem je
// knjižno sada nula vidi se i pod „ima u knjizi”. Kad se retci prebroje i
// spreme, inventura se zaključi.
func TestNacrtInventurePoslijePrometa(t *testing.T) {
	o := novaOkolinaSredstava(t)
	obrazac := poljaInventure(o.stranicaInventure(t, "/sredstva/skladista/"+o.sk.ID+novaInventura))
	obrazac.Set("u:vrece-50x80:PRAZNO", "")
	obrazac.Set("n:lopata:", "dvije slomljene")
	nacrt, g := o.posaljiInventuru(t, "/sredstva/popisi", obrazac)
	if g != "" {
		t.Fatal(g)
	}
	o.upisiPromet(t, service.Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 30},
		service.Zahvat{Vrsta: models.PrometOtpis, VrstaID: "vrece-50x80", Oblik: models.OblikPrazno, Kolicina: 100})

	uredi := o.stranicaInventure(t, nacrt+"/uredi")
	for ime, tijelo := range map[string]string{"nacrt": o.stranicaInventure(t, nacrt), "obrazac": uredi} {
		lopata := redakStranice(t, tijelo, `Lopata<span class="reg-card-sub">knjižno je bilo 12, prebroji ponovno</span>`)
		vrece := redakStranice(t, tijelo, `Vreće 50x80 cm<span class="reg-card-sub">prazno</span><span class="reg-card-sub">knjižno je bilo 100, prebroji ponovno</span>`)
		if !strings.Contains(lopata, ">−30<") || !strings.Contains(lopata, ">42<") {
			t.Errorf("%s: razlika nije računata prema sadašnjem knjižnom: %s", ime, lopata)
		}
		if !strings.Contains(lopata, `data-ima="1"`) || !strings.Contains(vrece, `data-ima="1"`) || strings.Contains(vrece, "mts-prazno") {
			t.Errorf("%s: promijenjeni redak nije vidljiv pod „ima”", ime)
		}
		if n := strings.Count(tijelo, "prebroji ponovno"); n != 2 {
			t.Errorf("%s: označenih redaka %d, očekivano 2", ime, n)
		}
	}
	for _, d := range []string{"S razlikom: 1 redak (manjak 1, višak 0).", "ima u knjizi · 2<"} {
		if !strings.Contains(uredi, d) {
			t.Errorf("obrazac: nema %q", d)
		}
	}
	if excel := o.redciExcela(t, nacrt+"/inventura.xlsx"); !strings.Contains(excel, "|Lopata|kom||42|12|-30|||knjižno je bilo 12, prebroji ponovno; dvije slomljene") {
		t.Errorf("Excel nacrta:\n%s", excel)
	}
	const poruka = "Otkad je nacrt spremljen, promijenilo se knjižno stanje: Lopata bilo 12, sada 42 kom; Vreće 50x80 cm (prazno) bilo 100, sada 0 kom. " +
		"Klikni „Uredi”, prebroji te retke i spremi, pa inventuru zaključi ponovno."
	if _, g := o.posaljiInventuru(t, nacrt+"/zakljuci", url.Values{}); g != poruka {
		t.Errorf("zaključenje: %q, očekivano %q", g, poruka)
	}

	obrazac = poljaInventure(uredi)
	if obrazac.Get("u:lopata:") != "12" || obrazac.Get("k:lopata:") != "42" || obrazac.Get("k:vrece-50x80:PRAZNO") != "0" {
		t.Errorf("polja nacrta: %v", obrazac)
	}
	obrazac.Set("u:lopata:", "41")
	obrazac.Set("zakljuci", "1")
	if _, g := o.posaljiInventuru(t, nacrt, obrazac); g != "" {
		t.Fatal(g)
	}
	if l, v := o.zaliha(t, "lopata")[models.OblikOsnovni], o.zaliha(t, "vrece-50x80")[models.OblikPrazno]; l != 41 || v != 0 {
		t.Errorf("zaključeno: lopata %v, praznih vreća %v; prebrojano 41 i 0", l, v)
	}
}

// Dok je obrazac otvoren stigla je roba. „Spremi i zaključi” tada spremi nacrt,
// a ne zaključi ga. Spremanje pamti stanje koje je obrazac pokazao, pa se
// promjena ne sakrije ni kad se stari obrazac pošalje još jednom.
func TestInventuraPromjenaDokJeObrazacOtvoren(t *testing.T) {
	o := novaOkolinaSredstava(t)
	obrazac := poljaInventure(o.stranicaInventure(t, "/sredstva/skladista/"+o.sk.ID+novaInventura))
	obrazac.Set("u:lopata:", "11")
	o.upisiPromet(t, service.Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 30})

	const promjena = "Otkad je nacrt spremljen, promijenilo se knjižno stanje: Lopata bilo 12, sada 42 kom. Klikni „Uredi”"
	obrazac.Set("zakljuci", "1")
	nacrt, g := o.posaljiInventuru(t, "/sredstva/popisi", obrazac)
	if !strings.HasPrefix(g, "Inventura je spremljena, ali nije zaključena: "+promjena) {
		t.Fatalf("spremi i zaključi: %q", g)
	}
	obrazac.Del("zakljuci")
	if _, g := o.posaljiInventuru(t, nacrt, obrazac); g != "" {
		t.Fatal(g)
	}
	if _, g := o.posaljiInventuru(t, nacrt+"/zakljuci", url.Values{}); !strings.HasPrefix(g, promjena) {
		t.Fatalf("zaključenje poslije ponovnog spremanja starog obrasca: %q", g)
	}
	if k := o.zaliha(t, "lopata")[models.OblikOsnovni]; k != 42 {
		t.Fatalf("odbijeno, a lopata je %v", k)
	}

	obrazac = poljaInventure(o.stranicaInventure(t, nacrt+"/uredi"))
	if obrazac.Get("u:lopata:") != "11" {
		t.Errorf("prebrojano se promijenilo: %q", obrazac.Get("u:lopata:"))
	}
	obrazac.Set("u:lopata:", "41")
	obrazac.Set("zakljuci", "1")
	if _, g := o.posaljiInventuru(t, nacrt, obrazac); g != "" {
		t.Fatal(g)
	}
	if k := o.zaliha(t, "lopata")[models.OblikOsnovni]; k != 41 {
		t.Errorf("zaključeno: lopata %v, prebrojano 41", k)
	}
}

// Obrazac se vrati zbog krivog broja, a u međuvremenu je stigla roba. Vraćeni
// obrazac nosi novo knjižno stanje, pa uz redak i u poruci piše što se
// promijenilo. Nacrtu koji je promjenu već pokazao oznaka ostaje.
func TestVraceniObrazacInventureJavljaPromjenu(t *testing.T) {
	const krivo, uzRedak = "u:vrece-50x80:PRAZNO", `Lopata<span class="reg-card-sub">knjižno je bilo 12, prebroji ponovno</span>`
	for _, sl := range []struct {
		ime      string
		nacrt    bool // roba je stigla prije otvaranja spremljenog nacrta
		recenica string
	}{
		{"nova inventura", false, " Knjižno stanje se u međuvremenu promijenilo: Lopata bilo 12, sada 42 kom. Prebroji te retke ponovno."},
		{"nacrt s oznakom", true, ""},
	} {
		o := novaOkolinaSredstava(t)
		put := "/sredstva/popisi"
		obrazac := poljaInventure(o.stranicaInventure(t, "/sredstva/skladista/"+o.sk.ID+novaInventura))
		primka := service.Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 30}
		if sl.nacrt {
			put, _ = o.posaljiInventuru(t, put, obrazac)
			o.upisiPromet(t, primka)
			obrazac = poljaInventure(o.stranicaInventure(t, put+"/uredi"))
		} else {
			o.upisiPromet(t, primka)
		}
		obrazac.Set(krivo, "1oo")
		obrazac.Set("zakljuci", "1")
		w := o.zovi(t, upravaSredstava(), http.MethodPost, put, obrazac)
		tijelo := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(tijelo, uzRedak) || strings.Count(tijelo, "prebroji ponovno") != 1 {
			t.Errorf("%s: vraćeni obrazac (%d) ne označava samo lopatu", sl.ime, w.Code)
		}
		if n := strings.Count(tijelo, "u međuvremenu promijenilo"); sl.recenica != "" && !strings.Contains(tijelo, sl.recenica) || sl.recenica == "" && n != 0 {
			t.Errorf("%s: u poruci treba pisati %q, a rečenica o promjeni je u njoj %d puta", sl.ime, sl.recenica, n)
		}
		vraceno := poljaInventure(tijelo)
		if vraceno.Get("u:lopata:") != "12" || vraceno.Get("k:lopata:") != "42" {
			t.Errorf("%s: vraćena polja: prebrojano %q, knjižno %q", sl.ime, vraceno.Get("u:lopata:"), vraceno.Get("k:lopata:"))
		}
		vraceno.Set(krivo, "100")
		vraceno.Set("u:lopata:", "42")
		vraceno.Set("zakljuci", "1")
		if _, g := o.posaljiInventuru(t, put, vraceno); g != "" {
			t.Errorf("%s: %s", sl.ime, g)
		}
	}
}

// Knjižno koje je obrazac pokazao uspoređuje se po recima kakvi su sada: kad se
// u međuvremenu uključi podjela, pokazano bez oblika je prazno, a kad se
// isključi, prazno i napunjeno se zbrajaju. Redak koji je već označen i redak
// kojeg u obrascu nije bilo preskaču se.
func TestPromijenjenoKnjizno(t *testing.T) {
	const prazno, napunjeno = models.OblikPrazno, models.OblikPunjeno
	odvojeno, zajedno := []string{prazno, napunjeno}, []string{models.OblikOsnovni}
	for _, sl := range []struct {
		ime      string
		pokazano map[string]string
		oblici   []string
		sada     []float64
		oznake   map[string]string
		prije    map[string]float64 // koliko je bilo, po obliku retka
		recenica string
	}{
		{"bez promjene", map[string]string{"k:v:PRAZNO": "0.30000000000000004", "k:v:PUNJENO": "-4"}, odvojeno, []float64{0.3, -4}, nil, map[string]float64{}, ""},
		{"promijenjena oba", map[string]string{"k:v:PRAZNO": "1200", "k:v:PUNJENO": "0"}, odvojeno, []float64{1100, 100.5}, nil, map[string]float64{prazno: 1200, napunjeno: 0},
			"Probne vreće (prazno) bilo 1\u00a0200, sada 1\u00a0100 kom; Probne vreće (napunjeno) bilo 0, sada 100,5 kom"},
		{"uključena podjela, ista količina", map[string]string{"k:v:": "12"}, odvojeno, []float64{12, 0}, nil, map[string]float64{}, ""},
		{"uključena podjela i primka", map[string]string{"k:v:": "12"}, odvojeno, []float64{20, 0}, nil, map[string]float64{prazno: 12}, "Probne vreće (prazno) bilo 12, sada 20 kom"},
		{"isključena podjela, ista količina", map[string]string{"k:v:PRAZNO": "7", "k:v:PUNJENO": "5"}, zajedno, []float64{12}, nil, map[string]float64{}, ""},
		{"isključena podjela i izdavanje", map[string]string{"k:v:PRAZNO": "7", "k:v:PUNJENO": "5"}, zajedno, []float64{3}, nil, map[string]float64{models.OblikOsnovni: 12}, "Probne vreće bilo 12, sada 3 kom"},
		{"redak je već označen", map[string]string{"k:v:": "12"}, odvojeno, []float64{7, 5}, map[string]string{"v:PRAZNO": "x", "v:PUNJENO": "y"}, map[string]float64{}, ""},
		{"retka nije bilo", map[string]string{"k:v:PRAZNO": "7"}, odvojeno, []float64{7, 5}, nil, map[string]float64{}, ""},
	} {
		r := &http.Request{Form: url.Values{}}
		for polje, v := range sl.pokazano {
			r.Form.Set(polje, v)
		}
		stavke := stavkeVrste("v", sl.oblici...)
		for i, k := range sl.sada {
			stavke[i].Knjizno = k
		}
		recenica := noviUpisaniBrojevi(r).promijenjenoKnjizno(stavke, sl.oznake)
		ocekivano := ""
		if sl.recenica != "" {
			ocekivano = " Knjižno stanje se u međuvremenu promijenilo: " + sl.recenica + ". Prebroji te retke ponovno."
		}
		if recenica != ocekivano {
			t.Errorf("%s: %q, očekivano %q", sl.ime, recenica, ocekivano)
		}
		prije := map[string]float64{}
		for i, st := range stavke {
			if st.KnjiznoPrije != nil {
				prije[st.Oblik] = *st.KnjiznoPrije
			}
			if st.Knjizno != sl.sada[i] {
				t.Errorf("%s: sadašnje knjižno (%s) promijenjeno u %v", sl.ime, st.Oblik, st.Knjizno)
			}
		}
		if !reflect.DeepEqual(prije, sl.prije) {
			t.Errorf("%s: bilo je %v, očekivano %v", sl.ime, prije, sl.prije)
		}
	}
}

// Napomena u Excelu prvo kaže zašto redak treba prebrojati, pa što je upisano
func TestNapomenaStavke(t *testing.T) {
	bilo := 1200.5
	for ocekivano, st := range map[string]models.PopisnaStavka{
		"":            {},
		"jedna mokra": {Napomena: "jedna mokra"},
		oznakaDodano:  {Dodano: true},
		"knjižno je bilo 1\u00a0200,5, prebroji ponovno":              {KnjiznoPrije: &bilo},
		"knjižno je bilo 1\u00a0200,5, prebroji ponovno; jedna mokra": {KnjiznoPrije: &bilo, Napomena: "jedna mokra"},
	} {
		if ima := napomenaStavke(st); ima != ocekivano {
			t.Errorf("%q, očekivano %q", ima, ocekivano)
		}
	}
}
