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
