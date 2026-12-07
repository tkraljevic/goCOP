package pomocnik

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// get_rain s punim brojem međuslivova (16), svima na upozorenju, 13 dana
// kiše i 14 letvi s porastom stane u granicu sažetog i s current_time i
// danima koje dodaje razgovor; kisa-01 i kisa-03 dobivali su odrezan JSON.
func TestKisaStaneURazgovor(t *testing.T) {
	sad := izdanoProbe.Add(3 * time.Hour)
	k := KisaSlivova{Izdano: izdanoProbe, Racun: "s kišom", PorastIzdano: izdanoProbe}
	var porast []PorastSliva
	for i := range 15 {
		porast = append(porast, PorastSliva{Letva: fmt.Sprintf("l-%d", i), Naziv: fmt.Sprintf("Terezino Polje %02d", i),
			Ima: i%4 != 0, Cm: 88.4, Dan: 6, Kad: izdanoProbe.Add(6 * 24 * time.Hour)})
	}
	for i := range 16 {
		dani := map[int]float64{}
		for d := -6; d <= 6; d++ {
			dani[d] = 31.64
		}
		ime := fmt.Sprintf("Drava iznad Borla %02d", i)
		k.Izdanja = append(k.Izdanja, KisaIzdanjaSliva{Sliv: fmt.Sprintf("S%02d", i), Naziv: ime, Dani: dani})
		k.Kartica = append(k.Kartica, KisaKartice{Sliv: fmt.Sprintf("S%02d", i), Naziv: ime, Ima: true, Palo24: 12.34,
			Palo72: 30, Dolazi48: 20, Poslije48: new(3.06), Razina: 2, Oznaka: "jaka kiša", Zasto: "palo u zadnja 24 sata",
			Ucestalost: PocetakUcestalosti + "jednom u nekoliko godina", Prag24: [3]float64{10, 20, 30}, Prag72: [3]float64{25, 40, 60}, Godina: 30,
			Porast: porast[i%10 : i%10+5]})
	}
	out := odgovorKise(k, sad)
	if n := znakova(out); n > NajviseZnakovaSazetog {
		t.Errorf("sažeto %d znakova, granica %d", n, NajviseZnakovaSazetog)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(string(uzDane(b, sad)))); n > 12000 {
		t.Errorf("s danima %d znakova, razgovor daje 12000", n)
	}
	if len(out.Card.Rise) != 14 || out.Issue.DaysFell != 7 || out.Issue.Basins[0].DaysFell != 0 {
		t.Errorf("porast %d letvi, dani %d/%d", len(out.Card.Rise), out.Issue.DaysFell, out.Issue.Basins[0].DaysFell)
	}
	// svih 16 na upozorenju: kiša po danima ode, zbrojevi ostaju, a
	// mm_by_day_means kaže kako doći do dana
	if out.Issue.Basins[0].MmByDay != nil || out.Issue.Basins[0].Next6dMm != 189.8 ||
		!strings.Contains(out.Issue.ByDayMeans, "get_rain s basin") {
		t.Errorf("rezerva: %+v, %q", out.Issue.Basins[0], out.Issue.ByDayMeans)
	}
	// jedan međusliv stane s kišom po danima
	k, err = samoSliv(k, "S03")
	if err != nil {
		t.Fatal(err)
	}
	if jedan := odgovorKise(k, sad); len(jedan.Issue.Basins) != 1 || len(jedan.Issue.Basins[0].MmByDay) != 13 {
		t.Errorf("jedan međusliv: %+v", jedan.Issue)
	}
}

// Međusliv s drukčijim brojem dana od ostalih nosi svoj broj; ostali ga
// čitaju s vrha.
func TestNajcesciDani(t *testing.T) {
	b := []SlivIzdanjaJa{{DaysFell: 7, DaysAhead: 6}, {DaysFell: 3, DaysAhead: 6}, {DaysFell: 7, DaysAhead: 6}}
	if f, a := najcesciDani(b); f != 7 || a != 6 {
		t.Errorf("%d %d", f, a)
	}
	if f, a := najcesciDani(nil); f != 0 || a != 0 {
		t.Errorf("prazno: %d %d", f, a)
	}
}

// Kad ni sažet pregled ne stane, pojasi nesigurnosti se skidaju i note kaže
// gdje ih naći; ostale vrijednosti ostaju.
func TestBezRaspona(t *testing.T) {
	out := OdgovorPregledaPrognoza{Note: "Nema letvi.", Waters: []VodaPregleda{{Water: "Ravna", Stations: []PrognozaUkratko{
		{Name: "Ravnica", Screen: redom{{"+24 h", "274 (269–279)"}, {"+48 h", "280"}, {"+72 h", nil}}}}}}}
	bezRaspona(&out)
	s := out.Waters[0].Stations[0].Screen
	if s[0].v != "274" || s[1].v != "280" || s[2].v != nil {
		t.Errorf("zaslon: %+v", s)
	}
	if !strings.HasPrefix(out.Note, "Nema letvi. Pojasi nesigurnosti su izostavljeni") {
		t.Errorf("note: %q", out.Note)
	}
	// staniURazgovor dira samo pregled koji je predug
	kratki := OdgovorPregledaPrognoza{Waters: []VodaPregleda{{Stations: []PrognozaUkratko{{Screen: redom{{"+24 h", "1 (0–2)"}}}}}}}
	staniURazgovor(&kratki)
	if kratki.Waters[0].Stations[0].Screen[0].v != "1 (0–2)" || kratki.Note != "" {
		t.Errorf("kratki: %+v", kratki)
	}
	dugi := OdgovorPregledaPrognoza{Note: strings.Repeat("x", NajviseZnakovaSazetog), Waters: []VodaPregleda{{Stations: []PrognozaUkratko{
		{Screen: redom{{"+24 h", "1 (0–2)"}}}}}}}
	staniURazgovor(&dugi)
	if dugi.Waters[0].Stations[0].Screen[0].v != "1" {
		t.Errorf("dugi: %+v", dugi.Waters)
	}
}

// Letva koja u satu izdanja nije izmjerena: get_forecast daje kad je zadnje
// mjerenje i izračunati broj uz njega, u našem vremenu i zaokružen kao na
// zaslonu; izmjerena letva nema ni jedno ni drugo.
func TestSadaNijeIzmjereno(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	izd := valIzdanja()
	kad := izdanoProbe.Add(-time.Hour)
	izd.SadaKad, izd.SadaRacun = &kad, new(93.6)
	lp := &laznaPrognoza{izd: izd}
	s := o.servisPrognoze(t, lp)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorPrognoze](t, s, k, "get_forecast", `{"station":"p-ravnica"}`)
	if out.NowMeasuredAt == nil || !out.NowMeasuredAt.Equal(kad) || out.NowMeasuredAt.Location() != models.Zagreb ||
		*out.ComputedNowCm != 94 || *out.NowLevelCm != 250 {
		t.Errorf("sada: %v %v %v", out.NowMeasuredAt, out.ComputedNowCm, out.NowLevelCm)
	}
	lp.izd = valIzdanja()
	if out := pozovi[OdgovorPrognoze](t, s, k, "get_forecast", `{"station":"p-ravnica"}`); out.NowMeasuredAt != nil || out.ComputedNowCm != nil {
		t.Errorf("izmjereno: %v %v", out.NowMeasuredAt, out.ComputedNowCm)
	}
}

// Na profilu vrijeme mjerenja i izračunati broj stoje samo u terminu sada.
func TestProfilSadaNijeIzmjereno(t *testing.T) {
	kad := izdanoProbe.Add(-time.Hour)
	l := LetvaUzduznog{Termini: map[int]VrijednostTermina{0: {Cm: 58}, 24: {Cm: 70}}, SadaKad: &kad, SadaRacunCm: new(93.6)}
	sada := letvaProfilaJa(l, 0)
	if sada.MeasuredAt == nil || !sada.MeasuredAt.Equal(kad) || *sada.ComputedCm != 94 {
		t.Errorf("sada: %v %v", sada.MeasuredAt, sada.ComputedCm)
	}
	if za24 := letvaProfilaJa(l, 24); za24.MeasuredAt != nil || za24.ComputedCm != nil {
		t.Errorf("+24 h: %v %v", za24.MeasuredAt, za24.ComputedCm)
	}
	l.SadaRacunCm = nil
	if sada := letvaProfilaJa(l, 0); sada.MeasuredAt == nil || sada.ComputedCm != nil {
		t.Errorf("bez izračunatog: %v %v", sada.MeasuredAt, sada.ComputedCm)
	}
}

// Pojas uz vrijednost samo kad ga ima i kad se razlikuje od nje; JSON koji se
// ne da složiti broji se kao prazan.
func TestVrijednostIZnakovi(t *testing.T) {
	dolje, gore := 211.4, 234.6
	for _, x := range []struct {
		d, g *float64
		hoce string
	}{{&dolje, &gore, "221 (211–235)"}, {nil, &gore, "221"}, {&dolje, &dolje, "221"}} {
		if got := vrijednostSRasponom(221.2, x.d, x.g); got != x.hoce {
			t.Errorf("%q, želim %q", got, x.hoce)
		}
	}
	if n := znakova(make(chan int)); n != 0 {
		t.Errorf("kanal: %d", n)
	}
	if n := znakova(map[string]string{"a": "č"}); n != 9 {
		t.Errorf("znakovi, ne bajtovi: %d", n)
	}
}
