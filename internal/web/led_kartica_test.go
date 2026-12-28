package web

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
)

// stanjaLedaPrimjer: Mohács uzvodno, Batina na 34 s prognozom do 48 i
// motrenjem danas, Vukovar bez temperatura, Osijek na 130 s uzbunom i
// Donji Miholjac kojem motrenje stiže za dva dana. Brojevi su izmišljeni.
func stanjaLedaPrimjer() []led.Stanje {
	p := led.ZadanePostavke().Postaje
	po := func(kod string) led.Postaja {
		for _, x := range p {
			if x.Kod == kod {
				return x
			}
		}
		panic(kod)
	}
	danas := time.Date(2026, 1, 18, 0, 0, 0, 0, models.Zagreb)
	s := func(kod string, fdd, najvise float64, dana int) led.Stanje {
		x := po(kod)
		r := x.Razred(fdd)
		st := led.Stanje{Postaja: x, Ima: true, Dan: danas, FDD: fdd, Razred: r, Najvise: najvise,
			DanNajvise: danas.AddDate(0, 0, dana), Hladno: true, Uzbuna: najvise >= 100}
		if !x.Uzvodna {
			st.PLed, st.PLedostaj = x.Led[r], x.Ledostaj[r]
		}
		if fdd >= 20 {
			st.Motrenje, st.DanMotrenja = true, danas
		}
		return st
	}
	miholjac := s("donji-miholjac", 12, 12, 0)
	miholjac.Motrenje, miholjac.DanMotrenja = true, danas.AddDate(0, 0, 2)
	return []led.Stanje{s("mohacs", 40, 55, 4), s("batina", 34.1, 47.5, 4), {Postaja: po("vukovar")},
		miholjac, s("osijek", 130, 140, 3)}
}

func TestKarticaLeda(t *testing.T) {
	k := karticaLeda(stanjaLedaPrimjer(), "/prognoze/led")
	p := k.Podaci.(LedNaslovne)
	if k.ID != kLed || k.Naslov != "Led na rijekama" || k.Tijelo != "led" || len(p.Skupine) != 3 {
		t.Fatalf("kartica %+v", k)
	}
	if p.Skupine[0].Naziv != "Dunav uzvodno (Mađarska)" || p.Skupine[1].Naziv != "Dunav" || p.Skupine[2].Naziv != "Drava" {
		t.Errorf("skupine %+v", p.Skupine)
	}
	moh, bat, vuk := p.Skupine[0].Retci[0], p.Skupine[1].Retci[0], p.Skupine[1].Retci[1]
	if moh.Vjerojatnost != "" || moh.Stanje != "Obalni led i ledohod" {
		t.Errorf("Mohács %+v", moh)
	}
	if bat.Klasa != "kisa-zuto" || bat.Stanje != "Obalni led i ledohod" || bat.Zbroj != "Zbroj hladnih dana: 34, najviše\u00a048\u00a0do\u00a022.\u00a01." ||
		bat.Vjerojatnost != "Vjerojatnost: led 45\u00a0%, ledostaj 3\u00a0%" || len(bat.Dijelovi) != 2 || bat.Dijelovi[0].Sirina != 34.1 ||
		!bat.Dijelovi[1].Ocekivano || bat.Dijelovi[1].Lijevo != 34.1 || bat.Dijelovi[1].Sirina != 13.4 || len(bat.Crtice) != 4 {
		t.Errorf("Batina %+v", bat)
	}
	if vuk.Klasa != "snijeg-ispod" || vuk.Zbroj != "nema temperatura" || vuk.Dijelovi != nil {
		t.Errorf("Vukovar bez temperatura %+v", vuk)
	}
	if osi := p.Skupine[2].Retci[1]; osi.Klasa != "kisa-crveno" || osi.Stanje != "Ledostaj vjerojatan" || osi.Dijelovi[0].Sirina != 100 || len(osi.Dijelovi) != 1 {
		t.Errorf("Osijek %+v", osi)
	}
	if len(p.Motrenje) != 3 || p.Motrenje[0] != "Batina: zbroj hladnih dana je 34. Počni motrenje leda." ||
		p.Motrenje[1] != "Donji Miholjac: oko 20.\u00a01. zbroj hladnih dana doći će do 20. Pripremi motrenje leda." {
		t.Errorf("motrenje %q", p.Motrenje)
	}
	if len(p.Uzbune) != 1 || p.Uzbune[0] != "Osijek: prognoza do 21.\u00a01. prelazi 100. Ledostaj je vjerojatan." {
		t.Errorf("uzbune %q", p.Uzbune)
	}

	o := novaOkolinaNaslovne(t)
	var b bytes.Buffer
	if err := o.h.tmpl.ExecuteTemplate(&b, "karticaNaslovne", k); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	for _, zeli := range []string{`id="kartica-led-na-rijekama"`, "Led na rijekama", `class="led-poruke"`, `class="led-uzbuna"`,
		"Batina: zbroj hladnih dana je 34. Počni motrenje leda.", ">Dunav uzvodno (Mađarska)<", ">Drava<",
		`<span class="badge kisa-zuto">Obalni led i ledohod</span>`, `style="left: 34.1%; width: 13.4%"`, "Vjerojatnost: led 45\u00a0%, ledostaj 3\u00a0%",
		"Motrenje leda počinje pri 20, a iznad 100 ledostaj je vjerojatan.", "opažaju se na rijeci"} {
		if !strings.Contains(html, zeli) {
			t.Errorf("kartica nema %q", zeli)
		}
	}
}

// Uz zbroj 0 nema postotaka: stoji samo „Zbroj hladnih dana: 0”.
func TestRedakLedaBezZbroja(t *testing.T) {
	st := stanjaLedaPrimjer()[1]
	st.FDD, st.Najvise = 0.3, 0.3
	if r := redakLeda(st); r.Zbroj != "Zbroj hladnih dana: 0" || r.Vjerojatnost != "" {
		t.Errorf("zbroj 0: %q, %q", r.Zbroj, r.Vjerojatnost)
	}
}

func TestNaslovnaLed(t *testing.T) {
	o := novaOkolinaNaslovne(t)
	admin := &models.UserPermissions{IsGlobalAdmin: true, User: models.User{IsGlobalAdmin: true}}
	stanja, greska := stanjaLedaPrimjer(), error(nil)
	o.h.SetIzvori(IzvoriNaslovne{Led: func() ([]led.Stanje, error) { return stanja, greska }})
	if s := o.zovi("/", admin).Body.String(); !strings.Contains(s, `id="kartica-led-na-rijekama"`) {
		t.Error("kartice leda nema, a Batina ima zbroj")
	}
	toplo := []led.Stanje{{Postaja: led.ZadanePostavke().Postaje[2], Ima: true}}
	stanja = toplo
	if s := o.zovi("/", admin).Body.String(); strings.Contains(s, "kartica-led-na-rijekama") {
		t.Error("kartica leda je tu, a nigdje nije hladno")
	}
	stanja = []led.Stanje{{Postaja: led.ZadanePostavke().Postaje[2], Ima: true, Hladno: true}}
	if s := o.zovi("/", admin).Body.String(); strings.Contains(s, "kartica-led-na-rijekama") {
		t.Error("kartica leda je tu zbog jednog dana ispod nule, a zbroj je 0")
	}
	stanja, greska = stanjaLedaPrimjer(), errors.New("baza")
	if s := o.zovi("/", admin).Body.String(); strings.Contains(s, "kartica-led-na-rijekama") {
		t.Error("kartica leda je tu uz grešku")
	}
	o.h.SetIzvori(IzvoriNaslovne{})
	if s := o.zovi("/", admin).Body.String(); strings.Contains(s, "kartica-led-na-rijekama") {
		t.Error("kartica leda je tu bez izvora")
	}
	if s, err := (&Server{}).stanjaLeda(); s != nil || err != nil {
		t.Errorf("poslužitelj bez leda: %v %v", s, err)
	}
	srv := &Server{}
	srv.SetLed(&led.Izvor{Postavke: func() led.Postavke { return led.Postavke{} }, Lokacija: models.Zagreb})
	if s, err := srv.stanjaLeda(); s != nil || err != nil {
		t.Errorf("isključen led: %v %v", s, err)
	}
}
