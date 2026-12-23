package web

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// stavkeVrste su stavke inventure jedne vrste u zadanim oblicima
func stavkeVrste(vrsta string, oblici ...string) []models.PopisnaStavka {
	var out []models.PopisnaStavka
	for _, o := range oblici {
		out = append(out, models.PopisnaStavka{VrstaID: vrsta, Oblik: o, Grupa: models.GrupaMaterijal, VrstaNaziv: "Probne vreće", Jedinica: "kom"})
	}
	return out
}

// Upisano u obrazac otvoren prije izmjene kataloga seli se u polja kakva su
// sada, i broj i napomena i oznaka da je polje neispravno
func TestUpisanoSeSeliURetkeInventure(t *testing.T) {
	zajedno := stavkeVrste("v", models.OblikOsnovni)
	odvojeno := stavkeVrste("v", models.OblikPrazno, models.OblikPunjeno)
	type polja = map[string]string
	for _, sl := range []struct {
		ime        string
		stavke     []models.PopisnaStavka
		upisano    polja
		neispravno []string
		ocekivano  polja
		oznaceno   []string
	}{
		{"podjela uključena", odvojeno, polja{"u:v:": "11", "n:v:": "jedna slomljena", "napomena": "brojao Ivo"}, nil,
			polja{"u:v:PRAZNO": "11", "n:v:PRAZNO": "jedna slomljena", "napomena": "brojao Ivo"}, nil},
		{"podjela uključena, krivi broj", odvojeno, polja{"u:v:": "1o"}, []string{"u:v:"}, polja{"u:v:PRAZNO": "1o"}, []string{"u:v:PRAZNO"}},
		{"podjela isključena", zajedno, polja{"u:v:PRAZNO": "1 100,5", "u:v:PUNJENO": "20", "n:v:PRAZNO": "a", "n:v:PUNJENO": "b"}, nil,
			polja{"u:v:": kolicinaHR(1120.5), "n:v:": "a; b"}, nil},
		{"podjela isključena, isti brojevi i napomene", zajedno, polja{"u:v:PRAZNO": "5", "u:v:PUNJENO": "5", "n:v:PRAZNO": "a", "n:v:PUNJENO": "a"}, nil,
			polja{"u:v:": "10", "n:v:": "a"}, nil},
		{"podjela isključena, samo napunjeno", zajedno, polja{"u:v:PRAZNO": "", "u:v:PUNJENO": "7"}, nil, polja{"u:v:PRAZNO": "", "u:v:": "7"}, nil},
		{"podjela isključena, krivi broj", zajedno, polja{"u:v:PRAZNO": "1oo", "u:v:PUNJENO": "20"}, []string{"u:v:PRAZNO"},
			polja{"u:v:": "1oo + 20"}, []string{"u:v:"}},
		{"podjela isključena, manje od nule", zajedno, polja{"u:v:PRAZNO": "20", "u:v:PUNJENO": "-3"}, []string{"u:v:PUNJENO"},
			polja{"u:v:": "20 + -3"}, []string{"u:v:"}},
		{"ništa se nije promijenilo", odvojeno, polja{"u:v:PRAZNO": "3", "u:v:PUNJENO": "x"}, []string{"u:v:PUNJENO"},
			polja{"u:v:PRAZNO": "3", "u:v:PUNJENO": "x"}, []string{"u:v:PUNJENO"}},
	} {
		oznake := func(polja []string) map[string]bool {
			out := map[string]bool{}
			for _, p := range polja {
				out[p] = true
			}
			return out
		}
		u := &upisaniBrojevi{Upisano: sl.upisano, Neispravno: oznake(sl.neispravno)}
		u.uRetkeInventure(sl.stavke)
		if !reflect.DeepEqual(u.Upisano, sl.ocekivano) || !reflect.DeepEqual(u.Neispravno, oznake(sl.oznaceno)) {
			t.Errorf("%s: %v, neispravno %v; očekivano %v, %v", sl.ime, u.Upisano, u.Neispravno, sl.ocekivano, sl.oznaceno)
		}
	}
}

// Obrazac se vrati zbog krivog broja, a u međuvremenu je u katalogu uključena
// podjela. Kad se ispravi samo označeno polje i inventura zaključi, vrijedi
// ono što je bilo prebrojano.
func TestVraceniObrazacInventureCuvaPrebrojano(t *testing.T) {
	o := novaOkolinaSredstava(t)
	o.h.tmpl = func(stranica string) *template.Template { return predlozakStranice(t, stranica) }
	if g := o.uKatalogu(t, "lopata", true); g != "" {
		t.Fatal(g)
	}
	obrazac := url.Values{"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "zakljuci": {"1"},
		"u:lopata:": {"11"}, "k:lopata:": {"12"}, "n:lopata:": {"jedna slomljena"}, "u:vrece-50x80:PRAZNO": {"1oo"}, "u:vrece-50x80:PUNJENO": {""}}
	w := o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/popisi", obrazac)
	if w.Code != http.StatusOK {
		t.Fatalf("obrazac nije vraćen: %d", w.Code)
	}
	vraceno := url.Values{"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "zakljuci": {"1"}}
	for _, m := range regexp.MustCompile(`name="([un]:[^"]*)"[^>]*value="([^"]*)"`).FindAllStringSubmatch(w.Body.String(), -1) {
		vraceno.Set(m[1], m[2])
	}
	if vraceno.Get("n:lopata:PRAZNO") != "jedna slomljena" || vraceno.Get("u:vrece-50x80:PRAZNO") != "1oo" {
		t.Errorf("vraćena polja: %v", vraceno)
	}
	vraceno.Set("u:vrece-50x80:PRAZNO", "100")
	if _, g := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/popisi", vraceno), "error"); g != "" {
		t.Fatal(g)
	}
	if z := o.zaliha(t, "lopata"); z[models.OblikPrazno] != 11 || z[models.OblikPunjeno] != 0 {
		t.Errorf("lopate poslije zaključenja: %v, prebrojano 11", z)
	}
}

// Redak kojeg u poslanom obrascu nije bilo, a po knjizi ima robu, dobije
// količinu po knjizi i oznaku. Polje koje je bilo u obrascu ne dira se, ni kad
// je ostavljeno prazno.
func TestDopuniRetkeVracenogObrasca(t *testing.T) {
	const prazno, napunjeno, neispravno = models.OblikPrazno, models.OblikPunjeno, models.OblikNeispravno
	type polja = map[string]string
	for _, sl := range []struct {
		ime       string
		poslano   polja
		stavke    []models.PopisnaStavka
		knjizno   map[string]float64
		upisano   polja
		oznake    polja
		vidljivo  map[string]float64 // knjižno u retku; po njemu se redak pokazuje
		uRecenici string
	}{
		{"stigla neispravna", polja{"u:v:PRAZNO": "100", "u:v:PUNJENO": ""}, stavkeVrste("v", prazno, napunjeno, neispravno), map[string]float64{prazno: 100, neispravno: 1200.5},
			polja{"u:v:PRAZNO": "100", "u:v:PUNJENO": "", "u:v:NEISPRAVNO": "1200,5"}, polja{"v:NEISPRAVNO": oznakaDodano}, map[string]float64{neispravno: 1200.5}, "Probne vreće (neispravno)."},
		{"vrste nije bilo", polja{}, stavkeVrste("v", models.OblikOsnovni), map[string]float64{models.OblikOsnovni: 7},
			polja{"u:v:": "7"}, polja{"v:": oznakaDodano}, map[string]float64{models.OblikOsnovni: 7}, "Probne vreće."},
		{"brojano zajedno, a ima napunjenih", polja{"u:v:": "12"}, stavkeVrste("v", prazno, napunjeno), map[string]float64{prazno: 7, napunjeno: 5},
			polja{"u:v:PRAZNO": "7", "u:v:PUNJENO": "5"}, polja{"v:PRAZNO": "prije prebrojano zajedno 12, odbijeno 5 iz dodanih redaka; provjeri", "v:PUNJENO": oznakaDodano},
			map[string]float64{napunjeno: 5}, "Probne vreće (napunjeno)."},
		{"brojano zajedno, sve je napunjeno", polja{"u:v:": "5"}, stavkeVrste("v", prazno, napunjeno), map[string]float64{napunjeno: 5},
			polja{"u:v:PRAZNO": "0", "u:v:PUNJENO": "5"}, polja{"v:PRAZNO": "prije prebrojano zajedno 5, odbijeno 5 iz dodanih redaka; provjeri", "v:PUNJENO": oznakaDodano},
			map[string]float64{napunjeno: 5}, "Probne vreće (napunjeno)."},
		{"brojano zajedno manje nego što je napunjenih", polja{"u:v:": "3"}, stavkeVrste("v", prazno, napunjeno), map[string]float64{prazno: 7, napunjeno: 5.5},
			polja{"u:v:PRAZNO": "0", "u:v:PUNJENO": "5,5"}, polja{"v:PRAZNO": "prije prebrojano zajedno 3, a u dodanim recima po knjizi ima 5,5; provjeri oba broja", "v:PUNJENO": oznakaDodano},
			map[string]float64{napunjeno: 5.5}, "Probne vreće (napunjeno)."},
		{"brojano zajedno, polje prazno", polja{"u:v:": ""}, stavkeVrste("v", prazno, napunjeno), map[string]float64{napunjeno: 5},
			polja{"u:v:": "", "u:v:PRAZNO": "0", "u:v:PUNJENO": "5"}, polja{"v:PRAZNO": "prije prebrojano zajedno 0, a u dodanim recima po knjizi ima 5; provjeri oba broja", "v:PUNJENO": oznakaDodano},
			map[string]float64{napunjeno: 5}, "Probne vreće (napunjeno)."},
		{"brojano zajedno, ima i neispravnih", polja{"u:v:": "12"}, stavkeVrste("v", prazno, napunjeno, neispravno), map[string]float64{prazno: 5, napunjeno: 4, neispravno: 3},
			polja{"u:v:PRAZNO": "5", "u:v:PUNJENO": "4", "u:v:NEISPRAVNO": "3"},
			polja{"v:PRAZNO": "prije prebrojano zajedno 12, odbijeno 7 iz dodanih redaka; provjeri", "v:PUNJENO": oznakaDodano, "v:NEISPRAVNO": oznakaDodano},
			map[string]float64{napunjeno: 4, neispravno: 3}, "Probne vreće (napunjeno), Probne vreće (neispravno)."},
		{"brojano zajedno, napunjenih manje od nule, a neispravnih ima", polja{"u:v:": "12"}, stavkeVrste("v", prazno, napunjeno, neispravno), map[string]float64{prazno: 13, napunjeno: -4, neispravno: 3},
			polja{"u:v:PRAZNO": "9", "u:v:NEISPRAVNO": "3"}, polja{"v:PRAZNO": "prije prebrojano zajedno 12, odbijeno 3 iz dodanih redaka; provjeri", "v:PUNJENO": oznakaDodano, "v:NEISPRAVNO": oznakaDodano},
			map[string]float64{napunjeno: -4, neispravno: 3}, "Probne vreće (napunjeno), Probne vreće (neispravno)."},
		{"brojano zajedno, napunjeno manje od nule", polja{"u:v:": "12"}, stavkeVrste("v", prazno, napunjeno), map[string]float64{prazno: 16, napunjeno: -4},
			polja{"u:v:PRAZNO": "12"}, polja{"v:PUNJENO": oznakaDodano}, map[string]float64{napunjeno: -4}, "Probne vreće (napunjeno)."},
		{"brojano zajedno, napunjenih nema", polja{"u:v:": "12"}, stavkeVrste("v", prazno, napunjeno), map[string]float64{prazno: 12, napunjeno: 0},
			polja{"u:v:PRAZNO": "12"}, polja{}, nil, ""},
		{"brojano odvojeno, sada zajedno", polja{"u:v:PRAZNO": "", "u:v:PUNJENO": ""}, stavkeVrste("v", models.OblikOsnovni), map[string]float64{models.OblikOsnovni: 9},
			polja{"u:v:PRAZNO": "", "u:v:PUNJENO": ""}, polja{}, nil, ""},
		{"polje ostavljeno prazno", polja{"u:v:PRAZNO": "", "u:v:PUNJENO": "", "u:v:NEISPRAVNO": ""}, stavkeVrste("v", prazno, napunjeno, neispravno), map[string]float64{prazno: 9, neispravno: 3},
			polja{"u:v:PRAZNO": "", "u:v:PUNJENO": "", "u:v:NEISPRAVNO": ""}, polja{}, nil, ""},
		{"manje od nule", polja{"u:v:PRAZNO": "1", "u:v:PUNJENO": ""}, stavkeVrste("v", prazno, napunjeno, neispravno), map[string]float64{neispravno: -4},
			polja{"u:v:PRAZNO": "1", "u:v:PUNJENO": ""}, polja{"v:NEISPRAVNO": oznakaDodano}, map[string]float64{neispravno: -4}, "Probne vreće (neispravno)."},
	} {
		r := &http.Request{Form: url.Values{}}
		u := noviUpisaniBrojevi(r)
		for polje, v := range sl.poslano {
			r.Form.Set(polje, v)
			u.Upisano[polje] = v
		}
		u.uRetkeInventure(sl.stavke)
		oznake, recenica := u.dopuniRetke(sl.stavke, []models.StanjeVrste{{Vrsta: models.VrstaSredstva{ID: "v"}, PoOblicima: sl.knjizno}})
		if !reflect.DeepEqual(u.Upisano, sl.upisano) || !reflect.DeepEqual(oznake, sl.oznake) {
			t.Errorf("%s: %v, oznake %v; očekivano %v, %v", sl.ime, u.Upisano, oznake, sl.upisano, sl.oznake)
		}
		for _, st := range sl.stavke {
			if st.Knjizno != sl.vidljivo[st.Oblik] {
				t.Errorf("%s: knjižno (%s) %v, očekivano %v", sl.ime, st.Oblik, st.Knjizno, sl.vidljivo[st.Oblik])
			}
		}
		ocekivano := ""
		if sl.uRecenici != "" {
			ocekivano = " U obrazac je u međuvremenu dodano, s količinom po knjizi: " + sl.uRecenici + " Prebroji i to."
		}
		if recenica != ocekivano {
			t.Errorf("%s: %q, očekivano %q", sl.ime, recenica, ocekivano)
		}
	}
}

// Obrazac inventure vrati se zbog krivog broja, a u međuvremenu je stigla roba
// za koju u njemu nije bilo polja. Kad se ispravi samo označeno polje i
// inventura zaključi, ta roba ostaje. Što je stiglo poslije dana inventure u
// obrazac ne ulazi.
func TestVraceniObrazacInventureCuvaPristiglo(t *testing.T) {
	dan := time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb)
	for _, nacrt := range []bool{false, true} {
		o := novaOkolinaSredstava(t)
		o.h.tmpl = func(stranica string) *template.Template { return predlozakStranice(t, stranica) }
		put := "/sredstva/popisi"
		obrazac := url.Values{"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "u:lopata:": {"12"}, "u:vrece-50x80:PRAZNO": {"100"}, "u:vrece-50x80:PUNJENO": {""}}
		if nacrt { // nacrt spremljen prije nego što je roba stigla
			spremljen, g := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, put, obrazac), "error")
			if g != "" {
				t.Fatal(g)
			}
			put = spremljen
		}
		for _, z := range []service.Zahvat{
			{VrstaID: "vrece-50x80", Oblik: models.OblikNeispravno, Kolicina: 10, Datum: dan.AddDate(0, 0, -3)},
			{VrstaID: "vrece-50x80", Oblik: models.OblikNeispravno, Kolicina: 4, Datum: dan.AddDate(0, 0, 3)},
		} {
			z.Vrsta, z.SkladisteID = models.PrometPrimka, o.sk.ID
			if _, err := o.svc.Provedi(context.Background(), o.osoba, upravaSredstava(), z); err != nil {
				t.Fatal(err)
			}
		}
		if g := o.uKatalogu(t, "lopata", true); g != "" {
			t.Fatal(g)
		}
		if _, err := o.svc.Provedi(context.Background(), o.osoba, upravaSredstava(), service.Zahvat{Vrsta: models.PrometPunjenje, SkladisteID: o.sk.ID, VrstaID: "lopata", Kolicina: 5, Datum: dan}); err != nil {
			t.Fatal(err)
		}
		obrazac.Set("zakljuci", "1")
		obrazac.Set("u:vrece-50x80:PRAZNO", "1oo")
		stranica := o.zovi(t, upravaSredstava(), http.MethodPost, put, obrazac).Body.String()
		for _, d := range []string{
			`Vreće 50x80 cm<span class="reg-card-sub">neispravno</span><span class="reg-card-sub">` + oznakaDodano + `</span>`,
			`Lopata<span class="reg-card-sub">prazno</span><span class="reg-card-sub">prije prebrojano zajedno 12, odbijeno 5 iz dodanih redaka; provjeri</span>`,
			`Lopata<span class="reg-card-sub">napunjeno</span><span class="reg-card-sub">` + oznakaDodano + `</span>`,
			"U obrazac je u međuvremenu dodano, s količinom po knjizi: Lopata (napunjeno), Vreće 50x80 cm (neispravno). Prebroji i to.",
			`name="k:lopata:PUNJENO" value="5"`,
		} {
			if !strings.Contains(stranica, d) {
				t.Errorf("nacrt %v: u vraćenom obrascu nema %q", nacrt, d)
			}
		}
		if n := strings.Count(stranica, oznakaDodano); n != 2 {
			t.Errorf("nacrt %v: dodanih redaka %d, očekivano 2", nacrt, n)
		}
		vraceno := url.Values{"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "zakljuci": {"1"}}
		for _, m := range regexp.MustCompile(`name="([un]:[^"]*)"[^>]*value="([^"]*)"`).FindAllStringSubmatch(stranica, -1) {
			vraceno.Set(m[1], m[2])
		}
		vraceno.Set("u:vrece-50x80:PRAZNO", "100")
		if _, g := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, put, vraceno), "error"); g != "" {
			t.Fatal(g)
		}
		if z := o.zaliha(t, "vrece-50x80"); z[models.OblikPrazno] != 100 || z[models.OblikNeispravno] != 14 {
			t.Errorf("nacrt %v: vreće poslije inventure %v, očekivano 100 praznih i 14 neispravnih", nacrt, z)
		}
		if z := o.zaliha(t, "lopata"); z[models.OblikPrazno] != 7 || z[models.OblikPunjeno] != 5 {
			t.Errorf("nacrt %v: lopate poslije inventure %v, očekivano 7 praznih i 5 napunjenih", nacrt, z)
		}
	}
}

// Kad se stanje ne da pročitati, obrazac se ne vraća s praznim poljima koja bi
// se pročitala kao nula, nego se javi greška i ništa se ne spremi
func TestObrazacInventureBezStanja(t *testing.T) {
	o := novaOkolinaSredstava(t)
	if _, err := o.baza.Exec(`ALTER TABLE mts_promet RENAME COLUMN kolicina TO drugo`); err != nil {
		t.Fatal(err)
	}
	obrazac := url.Values{"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "zakljuci": {"1"}, "u:lopata:": {"1o"}}
	natrag, g := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/popisi", obrazac), "error")
	if !strings.Contains(natrag, "/sredstva/skladista/"+o.sk.ID+"/popis") || !strings.Contains(g, "mora biti broj") {
		t.Errorf("vraća na %q s porukom %q", natrag, g)
	}
	var n int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM mts_popisi`).Scan(&n); err != nil || n != 0 {
		t.Errorf("spremljenih inventura %d, %v", n, err)
	}
}

// Vrsta je dodana u katalog i zaprimljena dok je obrazac inventure otvoren, pa
// za nju u obrascu nema polja. Inventura se ne zaključi, nego kaže što nedostaje;
// nacrt tada ima i njezin redak, s količinom po knjizi i oznakom.
func TestInventuraVrstaKojeNijeBiloUObrascu(t *testing.T) {
	o := novaOkolinaSredstava(t)
	o.h.tmpl = func(stranica string) *template.Template { return predlozakStranice(t, stranica) }
	stranica := func(adresa string) string {
		t.Helper()
		w := o.zovi(t, upravaSredstava(), http.MethodGet, adresa, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", adresa, w.Code)
		}
		return w.Body.String()
	}
	obrazac := poljaInventure(stranica("/sredstva/skladista/" + o.sk.ID + "/popis?dan=2025-12-31"))
	obrazac.Set("u:lopata:", "11")
	obrazac.Set("zakljuci", "1")
	nova := &models.VrstaSredstva{Naziv: "Probna cerada", Jedinica: "kom", Grupa: models.GrupaMaterijal, Aktivna: true}
	if err := o.svc.SpremiVrstu(context.Background(), nova); err != nil {
		t.Fatal(err)
	}
	if _, err := o.svc.Provedi(context.Background(), o.osoba, upravaSredstava(), service.Zahvat{Vrsta: models.PrometPrimka, SkladisteID: o.sk.ID, VrstaID: nova.ID, Kolicina: 6,
		Datum: time.Date(2025, 12, 30, 0, 0, 0, 0, models.Zagreb)}); err != nil {
		t.Fatal(err)
	}
	nacrt, g := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/popisi", obrazac), "error")
	if !strings.HasPrefix(g, "Inventura je spremljena, ali nije zaključena: U nacrtu nisu upisane vrste kojih po knjizi ima: Probna cerada 6 kom. Klikni „Uredi”") {
		t.Fatalf("zaključenje bez vrste: %q", g)
	}
	zaliha := func(kad string, cerada, lopata float64) {
		t.Helper()
		if c, l := o.zaliha(t, nova.ID)[models.OblikOsnovni], o.zaliha(t, "lopata")[models.OblikOsnovni]; c != cerada || l != lopata {
			t.Errorf("%s: cerada %v i lopata %v, očekivano %v i %v", kad, c, l, cerada, lopata)
		}
	}
	zaliha("nije zaključeno", 6, 12)

	const uzRedak = `Probna cerada<span class="reg-card-sub">` + oznakaDodano + `</span>`
	uredi := stranica(nacrt + "/uredi")
	for ime, tijelo := range map[string]string{"nacrt": stranica(nacrt), "obrazac": uredi} {
		if !strings.Contains(tijelo, uzRedak) || strings.Count(tijelo, oznakaDodano) != 1 {
			t.Errorf("%s: dodani redak nije označen, ili je označen i koji drugi", ime)
		}
	}
	if excel := o.redciExcela(t, nacrt+"/inventura.xlsx"); !strings.Contains(excel, "|Probna cerada|kom||6|6||||"+oznakaDodano) {
		t.Errorf("Excel nacrta:\n%s", excel)
	}
	obrazac = poljaInventure(uredi)
	if obrazac.Get("u:"+nova.ID+":") != "6" || obrazac.Get("u:lopata:") != "11" {
		t.Errorf("polja nacrta: cerada %q, lopata %q", obrazac.Get("u:"+nova.ID+":"), obrazac.Get("u:lopata:"))
	}
	obrazac.Set("u:"+nova.ID+":", "5")
	obrazac.Set("zakljuci", "1")
	if _, g := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, nacrt, obrazac), "error"); g != "" {
		t.Fatal(g)
	}
	zaliha("zaključeno", 5, 11)
	if tijelo := stranica(nacrt); !strings.Contains(tijelo, "Probna cerada") || strings.Contains(tijelo, oznakaDodano) {
		t.Error("zaključena inventura nema ceradu ili još ima oznaku")
	}
}

// poljaInventure su polja obrasca inventure s vrijednostima, kako bi ih poslao
// preglednik
func poljaInventure(tijelo string) url.Values {
	out := url.Values{}
	for _, m := range regexp.MustCompile(`name="([ukn]:[^"]*|skladiste|dan|napomena)"[^>]*value="([^"]*)"`).FindAllStringSubmatch(tijelo, -1) {
		out.Set(m[1], m[2])
	}
	return out
}

// Krivo upisan broj prebrojan zajedno ne može se umanjiti, pa ostaje kako je
// upisan, a oznaka kaže da se upiše samo prazno
func TestOdbijDodanoKriviBroj(t *testing.T) {
	u := &upisaniBrojevi{Upisano: map[string]string{"u:v:PRAZNO": "1o"}, Neispravno: map[string]bool{"u:v:PRAZNO": true}}
	if oznaka := u.odbijDodano("u:v:PRAZNO", 5); oznaka != "prije brojano zajedno s dodanim recima, upiši samo prazno" || u.Upisano["u:v:PRAZNO"] != "1o" {
		t.Errorf("%q, polje %q", oznaka, u.Upisano["u:v:PRAZNO"])
	}
}

// Prethodna inventura uspoređuje se po recima ove: prebrojano bez oblika je
// prazno, a prebrojano po oblicima zbraja se kad se vrsta sada vodi zajedno.
// Dvije inventure koje su obje vođene zajedno uspoređuju se izravno.
func TestInventuraPrethodnaPoRecimaOve(t *testing.T) {
	inventura := func(kolicine ...models.PopisnaStavka) *models.Popis {
		return &models.Popis{Dan: time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb), Stavke: kolicine}
	}
	s := func(oblik string, k float64) models.PopisnaStavka {
		st := stavkeVrste("v", oblik)[0]
		st.Utvrdjeno, st.Knjizno = k, k
		return st
	}
	type redak struct {
		oblik          string
		prije, razlika float64
	}
	for _, sl := range []struct {
		ime       string
		prosla    *models.Popis
		ova       *models.Popis
		ocekivano []redak
	}{
		{"sada odvojeno", inventura(s("", 12)), inventura(s(models.OblikPrazno, 10), s(models.OblikPunjeno, 5)), []redak{{"prazno", 12, -2}, {"napunjeno", 0, 5}}},
		{"sada zajedno", inventura(s(models.OblikPrazno, 8), s(models.OblikPunjeno, 4)), inventura(s("", 15)), []redak{{"", 12, 3}}},
		{"obje zajedno", inventura(s("", 12)), inventura(s("", 15)), []redak{{"", 12, 3}}},
		{"prošle nema", nil, inventura(s("", 15)), []redak{{"", 0, 0}}},
	} {
		knjiga := KnjigaInventure(sl.ova, &models.Skladiste{Naziv: "Skladište Bilje"}, sl.prosla, ZaglavljeIzvoza{})
		var ima []redak
		for _, r := range knjiga.Listovi[0].Redci {
			if len(r) > 8 && r[1].Tekst == "Probne vreće" {
				ima = append(ima, redak{r[3].Tekst, r[7].Broj, r[8].Broj})
			}
		}
		if !reflect.DeepEqual(ima, sl.ocekivano) {
			t.Errorf("%s: %v, očekivano %v", sl.ime, ima, sl.ocekivano)
		}
	}
}

// Neispravna roba ima svoj redak u obrascu inventure, na ispisu i u Excelu.
// Upisano u njega se i pročita, i kad se obrazac vrati zbog krivog broja.
func TestInventuraIspisujeICitaNeispravno(t *testing.T) {
	o := novaOkolinaSredstava(t)
	o.h.tmpl = func(stranica string) *template.Template { return predlozakStranice(t, stranica) }
	if _, err := o.svc.Provedi(context.Background(), o.osoba, upravaSredstava(), service.Zahvat{Vrsta: models.PrometPrimka, SkladisteID: o.sk.ID, VrstaID: "vrece-50x80",
		Oblik: models.OblikNeispravno, Kolicina: 10, Datum: time.Date(2025, 5, 1, 0, 0, 0, 0, models.Zagreb)}); err != nil {
		t.Fatal(err)
	}
	stranica := func(adresa string, dijelovi ...string) {
		t.Helper()
		w := o.zovi(t, upravaSredstava(), http.MethodGet, adresa, nil)
		for _, d := range dijelovi {
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), d) {
				t.Errorf("%s: %d, nema %q", adresa, w.Code, d)
			}
		}
	}
	const polje = `name="u:vrece-50x80:NEISPRAVNO"`
	stranica("/sredstva/skladista/"+o.sk.ID+"/popis?dan=2025-12-31", polje, `<span class="reg-card-sub">neispravno</span>`)

	obrazac := url.Values{"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "u:lopata:": {"12"},
		"u:vrece-50x80:PRAZNO": {"104"}, "u:vrece-50x80:PUNJENO": {""}, "u:vrece-50x80:NEISPRAVNO": {"6 kom"}}
	if w := o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/popisi", obrazac); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "Vreće 50x80 cm (neispravno)") || !strings.Contains(w.Body.String(), `value="6 kom"`) {
		t.Errorf("krivi broj neispravnih: %d", w.Code)
	}
	obrazac.Set("u:vrece-50x80:NEISPRAVNO", "6")
	nacrt, g := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/popisi", obrazac), "error")
	if g != "" {
		t.Fatal(g)
	}
	stranica(nacrt+"/uredi", polje)
	if _, g := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, nacrt+"/zakljuci", url.Values{}), "error"); g != "" {
		t.Fatal(g)
	}
	if z := o.zaliha(t, "vrece-50x80"); z[models.OblikPrazno] != 104 || z[models.OblikNeispravno] != 6 {
		t.Errorf("poslije inventure: %v, prebrojano 104 prazne i 6 neispravnih", z)
	}
	stranica(nacrt, `<span class="reg-card-sub">neispravno</span>`)
	if excel := o.redciExcela(t, nacrt+"/inventura.xlsx"); !strings.Contains(excel, "|Vreće 50x80 cm|kom|neispravno|10|6|-4|") {
		t.Errorf("Excel inventure:\n%s", excel)
	}
}
