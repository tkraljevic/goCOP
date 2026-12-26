package models

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Akt o obrani od leda (Državni plan, XXII.–XXIV.): naslov „… obrane od
// leda na r. …”, isti članak po stupnju, umjesto vodostaja pojava leda za
// stupanj i završna rečenica o ledu
func TestAktObraneOdLeda(t *testing.T) {
	cm := 412
	a := Akt{Sektor: "P", AreaID: 1, Radnja: AktUspostava, StationName: "Primjerovo", Watercourse: "r. Primjerica",
		VodostajCm: &cm, Tendencija: TendencijaPorast, Led: true}
	for _, x := range []struct {
		stupanj DefensePhase
		radnja  string
		naslov  string
		kratki  string
		clanak  string
		okidac  string
	}{
		{PhasePrep, AktUspostava, "OBAVIJEST o uspostavi pripremnog stanja obrane od leda na r. Primjerica",
			"Obavijest o uspostavi pripremnog stanja obrane od leda na r. Primjerica", "XXII ", "ploveći led na 25 % vodne površine"},
		{PhaseRegular, AktUspostava, "RJEŠENJE o uspostavi redovne obrane od leda na r. Primjerica",
			"Rješenje o uspostavi redovne obrane od leda na r. Primjerica", "XXIII ", "ledostaj na vodotoku"},
		{PhaseRegular, AktPrekid, "RJEŠENJE o prekidu redovnih mjera obrane od leda na r. Primjerica",
			"Rješenje o prekidu redovnih mjera obrane od leda na r. Primjerica", "XXIII ", "ledostaj na vodotoku"},
		{PhaseEmergency, AktUspostava, "RJEŠENJE o uspostavi izvanredne obrane od leda na r. Primjerica",
			"Rješenje o uspostavi izvanredne obrane od leda na r. Primjerica", "XXIV ", "ledeni čep u koritu"},
		{PhaseEmergency, AktPrekid, "RJEŠENJE o prekidu izvanrednih mjera obrane od leda na r. Primjerica",
			"Rješenje o prekidu izvanrednih mjera obrane od leda na r. Primjerica", "XXIV ", "ledeni čep u koritu"},
	} {
		a.Stupanj, a.Radnja = x.stupanj, x.radnja
		if g := a.Naslov(); g != x.naslov {
			t.Errorf("naslov %s %s: %q", x.radnja, x.stupanj, g)
		}
		if g := a.KratkiNaslov(); g != x.kratki {
			t.Errorf("kratki naslov %s %s: %q", x.radnja, x.stupanj, g)
		}
		uvod := a.TekstUvoda()
		if !strings.Contains(uvod, "članka "+x.clanak) || !strings.HasSuffix(uvod, ", a vezano na pojavu leda na r. Primjerica: "+x.okidac+", donosim") {
			t.Errorf("uvod %s: %q", x.stupanj, uvod)
		}
		if strings.Contains(uvod, "412 cm") || strings.Contains(uvod, "vodomjeru") {
			t.Errorf("uvod akta o ledu govori o vodostaju: %q", uvod)
		}
		if z := a.TekstZavrsni(); !strings.HasPrefix(z, "Za vrijeme provođenja mjera obrane od leda ") || !strings.Contains(z, "Državnog plana obrane od poplava") {
			t.Errorf("završna rečenica: %q", z)
		}
	}

	// prekid stavlja izvan snage akt o ledu njegovim naslovom
	a.Stupanj, a.Radnja, a.Broj, a.Godina, a.Vrijedi = PhaseRegular, AktUspostava, 3, 2026, time.Date(2026, 1, 12, 7, 0, 0, 0, Zagreb)
	if r := RecenicaIzvanSnage(AktUPrekidu{Akt: a}); r != "Stavlja se izvan snage Rješenje o uspostavi redovne obrane od leda na r. Primjerica oznake P-3/2026 od 12.01.2026. u 07:00 sati." {
		t.Errorf("rečenica izvan snage: %q", r)
	}

	// bez vode: samo „obrane od leda” i „na vodotoku”
	bez := Akt{Radnja: AktUspostava, Stupanj: PhaseRegular, Led: true}
	if bez.Predmet() != "redovne obrane od leda" || bez.OsnovaLeda("") != "a vezano na pojavu leda na vodotoku" {
		t.Errorf("bez vode: %q / %q", bez.Predmet(), bez.OsnovaLeda(""))
	}
}

// Akt bez leda ostaje kakav je bio: naslov, uvod, završna rečenica i
// sažetak za kod ovjere; sažetak akta o ledu je drukčiji
func TestAktBezLedaNepromijenjen(t *testing.T) {
	cm := 412
	a := Akt{Sektor: "P", AreaID: 1, Radnja: AktUspostava, Stupanj: PhaseRegular, StationName: "Primjerovo", Watercourse: "r. Primjerica", VodostajCm: &cm}
	if a.Naslov() != "RJEŠENJE o uspostavi redovne obrane od poplava" || a.KratkiNaslov() != "Rješenje o uspostavi redovne obrane" {
		t.Errorf("naslov: %q / %q", a.Naslov(), a.KratkiNaslov())
	}
	if !strings.Contains(a.TekstUvoda(), "na kojem je zabilježen vodostaj od 412 cm") || !strings.HasPrefix(a.TekstZavrsni(), "Za vrijeme provođenja mjera obrane od poplava") {
		t.Errorf("tekst: %q / %q", a.TekstUvoda(), a.TekstZavrsni())
	}
	if strings.Contains(a.Sazetak(), "led|") {
		t.Errorf("sažetak akta bez leda: %q", a.Sazetak())
	}
	l := a
	l.Led = true
	if l.Sazetak() == a.Sazetak() || l.KodOvjere("x", time.Unix(0, 0)) == a.KodOvjere("x", time.Unix(0, 0)) {
		t.Error("kod ovjere ne razlikuje akt o ledu")
	}
	if b, err := json.Marshal(a); err != nil || strings.Contains(string(b), `"led"`) {
		t.Errorf("akt bez leda nosi polje led: %s", b)
	}
}

// Izvanredno stanje se ne proglašava zbog leda; okidači su po stupnju
func TestStupnjeviIOkidaciLeda(t *testing.T) {
	for _, p := range StupnjeviAkta {
		if LedDopusten(p) != (p != PhaseState) {
			t.Errorf("led uz %s: %v", p, LedDopusten(p))
		}
		if (ZadaniOkidacLeda(p) == "") != (p == PhaseState) {
			t.Errorf("okidač za %s: %q", p, ZadaniOkidacLeda(p))
		}
	}
	sp := ZadanaSpranca("P")
	sp.OkidaciLeda[PhaseRegular] = "ledostaj od Primjerova do ušća"
	sp.OkidaciLeda[PhasePrep] = "  "
	if sp.OkidacLeda(PhaseRegular) != "ledostaj od Primjerova do ušća" || sp.OkidacLeda(PhasePrep) != ZadaniOkidacLeda(PhasePrep) {
		t.Errorf("okidači špranče: %q / %q", sp.OkidacLeda(PhaseRegular), sp.OkidacLeda(PhasePrep))
	}
	sp.ZavrsnoLed = ""
	if sp.ZavrsnoLeda() != ZadanaSpranca("P").ZavrsnoLed {
		t.Errorf("prazna završna rečenica za led: %q", sp.ZavrsnoLeda())
	}
	sp.ZavrsnoLed = "Postupiti prema planu za led."
	if sp.ZavrsnoZa(Akt{Led: true}) != "Postupiti prema planu za led." || sp.ZavrsnoZa(Akt{}) != sp.Zavrsno {
		t.Error("završna rečenica po razlogu akta")
	}
	if !strings.Contains(sp.Uvod(Akt{Stupanj: PhaseRegular, Watercourse: "r. Primjerica", Led: true}), "na r. Primjerica: ledostaj od Primjerova do ušća, donosim") {
		t.Errorf("uvod s okidačem iz špranče: %q", sp.Uvod(Akt{Stupanj: PhaseRegular, Led: true}))
	}
}

// Primatelji samo uz obranu od leda upisuju se u šprancu redak po redak,
// „naziv: adresa”; zadano ih nema
func TestPrimateljiLeda(t *testing.T) {
	if len(ZadanaSpranca("P").PrimateljiLed) != 0 {
		t.Fatal("zadana špranča ima primatelje uz led")
	}
	ps := ProcitajPrimateljeLeda("Lučka kapetanija Primjerovo: kapetanija@primjer.test\n\n  Riječna postaja: Primjerovo  \nIspostava: a@primjer.test; b@primjer.test\n")
	want := []AktPrimatelj{
		{Naziv: "Lučka kapetanija Primjerovo", Email: "kapetanija@primjer.test", Skupina: SkupinaSluzbe},
		{Naziv: "Riječna postaja: Primjerovo", Skupina: SkupinaSluzbe},
		{Naziv: "Ispostava", Email: "a@primjer.test; b@primjer.test", Skupina: SkupinaSluzbe},
	}
	if len(ps) != len(want) {
		t.Fatalf("primatelji: %+v", ps)
	}
	for i := range want {
		if ps[i] != want[i] {
			t.Errorf("primatelj %d: %+v", i, ps[i])
		}
	}
	sp := Spranca{PrimateljiLed: ps}
	if g := sp.PrimateljiLedTekst(); g != "Lučka kapetanija Primjerovo: kapetanija@primjer.test\nRiječna postaja: Primjerovo\nIspostava: a@primjer.test; b@primjer.test" {
		t.Errorf("tekst za obrazac: %q", g)
	}
	if ProcitajPrimateljeLeda(" \n") != nil || (Spranca{}).PrimateljiLedTekst() != "" {
		t.Error("prazan popis")
	}
}
