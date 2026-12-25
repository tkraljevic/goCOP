package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Letve i vodostaji u ovom testu su izmišljeni.

// Okvir o ispravku telemetrije: velik ispravak traži teren, mali samo kaže da
// se ispravlja, a ručno očitanje koje odstupa čeka potvrdu. Bez ičega okvira
// nema.
func TestOkvirIspravkaTelemetrije(t *testing.T) {
	kad := time.Date(2026, 11, 19, 6, 0, 0, 0, time.UTC)
	for _, s := range []struct {
		ime    string
		s      models.StanjeIspravka
		naslov string
		tekst  []string
	}{
		{"teren", models.StanjeIspravka{PomakCm: -43}, "Mjerni uređaj treba ispraviti na terenu.",
			[]string{"Mjerni uređaj pokazuje 43 cm više od ručnog očitanja.", "ispravlja za -43 cm", "Ispravak prestaje sam"}},
		{"teren, uređaj pokazuje manje", models.StanjeIspravka{PomakCm: 96}, "Mjerni uređaj treba ispraviti na terenu.",
			[]string{"Mjerni uređaj pokazuje 96 cm manje od ručnog očitanja.", "ispravlja za +96 cm"}},
		{"mali ispravak", models.StanjeIspravka{PomakCm: -7}, "Očitanja mjernog uređaja se ispravljaju.",
			[]string{"Mjerni uređaj pokazuje 7 cm više od ručnog očitanja.", "ispravlja za -7 cm"}},
		{"čeka potvrdu", models.StanjeIspravka{ImaRucno: true, RucnoKad: kad, RucnoCm: 312, SirovoCm: 355}, "Ručno očitanje odstupa od mjernog uređaja.",
			[]string{"Ručno očitanje od 19. 11. u 07:00 je 312 cm, a uređaj je tada pokazivao 355 cm.", "kad razliku potvrdi sljedeće ručno očitanje"}},
		{"prevelika razlika", models.StanjeIspravka{ImaRucno: true, RucnoKad: kad, RucnoCm: 160, SirovoCm: 640}, "Ručno očitanje i mjerni uređaj jako se razlikuju.",
			[]string{"Ručno očitanje od 19. 11. u 07:00 je 160 cm, a uređaj je tada pokazivao 640 cm.", "Razliku veću od 150 cm program ne ispravlja", "vrijedi ručno očitanje"}},
		{"prevelika razlika uz stari ispravak", models.StanjeIspravka{PomakCm: -480, ImaRucno: true, RucnoKad: kad, RucnoCm: 160, SirovoCm: 640}, "Ručno očitanje i mjerni uređaj jako se razlikuju.",
			[]string{"program ne ispravlja"}},
		{"stari preveliki ispravak", models.StanjeIspravka{PomakCm: -480}, "Mjerni uređaj je vjerojatno u kvaru.",
			[]string{"upisano je uz ispravak od -480 cm", "veću od 150 cm program više ne ispravlja", "treba provjeriti"}},
	} {
		o := ispravakLetve(s.s)
		if o == nil || o.Naslov != s.naslov {
			t.Errorf("%s: okvir %+v", s.ime, o)
			continue
		}
		for _, dio := range s.tekst {
			if !strings.Contains(o.Tekst, dio) {
				t.Errorf("%s: u tekstu nema %q: %q", s.ime, dio, o.Tekst)
			}
		}
	}
	if o := ispravakLetve(models.StanjeIspravka{ImaRucno: true, RucnoCm: 100, SirovoCm: 103}); o != nil {
		t.Errorf("ručno unutar točnosti dalo je okvir: %+v", o)
	}
}

// Kad ispravak vrijedi, a zadnje ručno očitanje ga ne potvrđuje, okvir uz
// svoju poruku kaže i da drukčija razlika čeka potvrdu. Ručno koje potvrđuje
// ispravak (u granici SlicanIspravak) to ne dodaje.
func TestOkvirIspravkaKojegRucnoNePotvrduje(t *testing.T) {
	kad := time.Date(2026, 11, 19, 6, 0, 0, 0, time.UTC)
	ceka := "Zadnje ručno očitanje od 19. 11. u 07:00 je 335 cm, a uređaj je tada pokazivao 355 cm. " +
		"Ta razlika čeka potvrdu sljedećeg ručnog očitanja, a do tada vrijedi dosadašnji ispravak."
	for _, s := range []struct {
		ime    string
		s      models.StanjeIspravka
		naslov string
		tekst  string // dio postojeće poruke, mora ostati
		ceka   bool
	}{
		{"teren, ručno ne potvrđuje", models.StanjeIspravka{PomakCm: -43, ImaRucno: true, RucnoKad: kad, RucnoCm: 335, SirovoCm: 355},
			"Mjerni uređaj treba ispraviti na terenu.", "ispravlja za -43 cm", true},
		{"mali ispravak, ručno ne potvrđuje", models.StanjeIspravka{PomakCm: -7, ImaRucno: true, RucnoKad: kad, RucnoCm: 335, SirovoCm: 355},
			"Očitanja mjernog uređaja se ispravljaju.", "ispravlja za -7 cm", true},
		{"teren, ručno potvrđuje", models.StanjeIspravka{PomakCm: -43, ImaRucno: true, RucnoKad: kad, RucnoCm: 312, SirovoCm: 355},
			"Mjerni uređaj treba ispraviti na terenu.", "ispravlja za -43 cm", false},
		{"teren, ručno blizu ispravka", models.StanjeIspravka{PomakCm: -43, ImaRucno: true, RucnoKad: kad, RucnoCm: 320, SirovoCm: 355},
			"Mjerni uređaj treba ispraviti na terenu.", "ispravlja za -43 cm", false},
	} {
		o := ispravakLetve(s.s)
		if o == nil || o.Naslov != s.naslov || !strings.Contains(o.Tekst, s.tekst) {
			t.Errorf("%s: okvir %+v", s.ime, o)
			continue
		}
		if o.Ceka != s.ceka || strings.Contains(o.Tekst, ceka) != s.ceka || strings.Contains(o.Tekst, "čeka potvrdu") != s.ceka {
			t.Errorf("%s: čeka %v, tekst %q", s.ime, o.Ceka, o.Tekst)
		}
	}
}

// Ispravak od prije ispada mjernog uređaja (izmišljeni brojevi): okvir kaže
// koliko uređaj odstupa, za koliko se ispravlja i rečenicu o ispadu, uz
// oznaku „čeka potvrdu”. Prevelik ispravak i ispravak bez ispada je nemaju.
func TestOkvirIspravkaNakonIspada(t *testing.T) {
	od, do := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC), time.Date(2026, 12, 8, 4, 0, 0, 0, time.UTC)
	o := ispravakLetve(models.StanjeIspravka{PomakCm: -30, IspadOd: od, IspadDo: do})
	htio := "Mjerni uređaj pokazuje 30 cm više od ručnog očitanja. Dok se ne ispravi, program njegova očitanja ispravlja za -30 cm, " +
		"a uz svako čuva i vrijednost uređaja. Ispravak prestaje sam kad se ručno očitanje i uređaj opet slože. " +
		"Uređaj nije javljao od 7. 12. u 22:00 do 8. 12. u 05:00, pa ispravak od prije ispada čeka potvrdu. " +
		"Prvo ručno očitanje poslije ispada odmah postavlja novi ispravak. Do tada prognoza ne uzima vrijednosti uređaja."
	if o == nil || !o.Ceka || o.Tekst != htio {
		t.Errorf("okvir nakon ispada: %+v", o)
	}
	if o := ispravakLetve(models.StanjeIspravka{PomakCm: -7, IspadOd: od, IspadDo: do}); o == nil || !o.Ceka || !strings.HasPrefix(o.Tekst, "Mjerni uređaj pokazuje 7 cm više") {
		t.Errorf("mali ispravak nakon ispada: %+v", o)
	}
	// zadnje ručno od prije ispada ne potvrđuje ispravak: rečenica o
	// potvrdi sljedećim ručnim izostaje, jer poslije ispada odlučuje prvo novo
	stari := models.StanjeIspravka{PomakCm: -30, ImaRucno: true, RucnoKad: od.Add(-time.Hour), RucnoCm: 340, SirovoCm: 355, IspadOd: od, IspadDo: do}
	if o := ispravakLetve(stari); o == nil || !o.Ceka || !strings.Contains(o.Tekst, "nije javljao") || strings.Contains(o.Tekst, "sljedećeg ručnog") {
		t.Errorf("ispad uz nepotvrđeno ručno: %+v", o)
	}
	for _, s := range []models.StanjeIspravka{{PomakCm: -30}, {PomakCm: -200, IspadOd: od, IspadDo: do}, {IspadOd: od, IspadDo: do}} {
		if o := ispravakLetve(s); o != nil && (o.Ceka || strings.Contains(o.Tekst, "nije javljao")) {
			t.Errorf("%+v: okvir %+v", s, o)
		}
	}
}

// Kad je zadnje ručno očitanje starije od roka, okvir ne čeka potvrdu, nego
// kaže zašto bi vrijednosti čekale i s kojim ih ispravkom prognoza uzima:
// uz ispad i dalje od kada do kada uređaj nije javljao, a uz nepotvrđenu
// prvu razliku ne obećava potvrdu sljedećim ručnim (izmišljeni brojevi).
func TestOkvirBezRucnogDulje(t *testing.T) {
	od, do := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC), time.Date(2026, 12, 8, 4, 0, 0, 0, time.UTC)
	ispad := models.StanjeIspravka{PomakCm: -30, RucnoKad: od.Add(-time.Hour), IspadOd: od, IspadDo: do, RucnoStaro: true}
	if o := ispravakLetve(ispad); o == nil || o.Ceka || !strings.Contains(o.Tekst, "Uređaj nije javljao od 7. 12. u 22:00 do 8. 12. u 05:00") ||
		!strings.HasSuffix(o.Tekst, " "+ispad.TekstBezRucnog()) {
		t.Errorf("ispad uz staro ručno: %+v", o)
	}
	prva := models.StanjeIspravka{ImaRucno: true, RucnoKad: od, RucnoCm: 312, SirovoCm: 355, RucnoStaro: true}
	o := ispravakLetve(prva)
	if o == nil || o.Ceka || o.Naslov != "Ručno očitanje odstupa od mjernog uređaja." || o.Tekst != prva.TekstBezRucnog() ||
		strings.Contains(o.Tekst, "sljedeće ručno") || strings.Contains(o.Tekst, "opet") {
		t.Errorf("prva razlika uz staro ručno: %+v", o)
	}
	prva.RucnoStaro = false
	if o := ispravakLetve(prva); o == nil || !o.Ceka || !strings.HasSuffix(o.Tekst, "sljedeće ručno očitanje. Do tada prognoza ne uzima vrijednosti uređaja. Čekanje završava i kad se označi da je uređaj tada bio u kvaru.") {
		t.Errorf("prva razlika: %+v", o)
	}
}

// Ručno očitanje iz vremena kvara se ne računa, ali ga okvir i dalje
// spominje, dok ne stigne novije koje se računa. Kad se nema što reći o
// ispravku, okvira nema ni zbog njega (izmišljeni brojevi).
func TestOkvirSpominjeRucnoIzKvara(t *testing.T) {
	kad := time.Date(2026, 12, 8, 4, 0, 0, 0, time.UTC)
	const recenica = " Ručno očitanje od 8. 12. u 05:00 ne računa se, jer je uređaj tada bio u kvaru."
	velika := models.StanjeIspravka{ImaRucno: true, RucnoKad: kad.Add(-24 * time.Hour), RucnoCm: 100, SirovoCm: 400, RucnoUKvaru: kad}
	if o := ispravakLetve(velika); o == nil || !strings.HasSuffix(o.Tekst, recenica) {
		t.Errorf("velika razlika prije kvara: %+v", o)
	}
	velika.RucnoKad = kad.Add(24 * time.Hour)
	if o := ispravakLetve(velika); o == nil || strings.Contains(o.Tekst, "ne računa se") {
		t.Errorf("novije ručno poslije kvara: %+v", o)
	}
	if o := ispravakLetve(models.StanjeIspravka{RucnoUKvaru: kad}); o != nil {
		t.Errorf("letva bez ispravka i razlike: %+v", o)
	}
}

// Na stranici letve stoji okvir i uz očitanje vrijednost uređaja, a u popisu
// znak uz letvu čiji uređaj treba ispraviti na terenu. Letva bez ispravka nema
// ni jedno ni drugo.
func TestIspravakNaStraniciIUPopisu(t *testing.T) {
	// letva je izuzeta iz provjere kvara, kao akumulacija; ispravak vrijedi i za nju
	mux, donji, srednji, repo := stranicaKvara(t, kvaroviZadani{izuzete: map[string]bool{"donji-brod": true}})
	cm, sirovo := 312, 355
	if _, err := repo.ImportBatch(context.Background(), []models.Reading{{ID: uuid.New(), StationID: donji.ID.String(),
		MeasuredAt: time.Now().Add(-10 * time.Minute).Truncate(time.Minute), LevelCm: &cm, SirovoCm: &sirovo,
		Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}}); err != nil {
		t.Fatal(err)
	}
	html := zoviKao(t, mux, "/readings/station/"+donji.ID.String())
	for _, dio := range []string{"data-ispravak-telemetrije", "Mjerni uređaj treba ispraviti na terenu.", "Mjerni uređaj pokazuje 43 cm više od ručnog očitanja.",
		"uređaj 355 cm, ispravljeno -43 cm po ručnom očitanju"} {
		if !strings.Contains(html, dio) {
			t.Errorf("stranica letve nema %q", dio)
		}
	}
	if html := zoviKao(t, mux, "/readings/station/"+srednji.ID.String()); strings.Contains(html, "data-ispravak-telemetrije") {
		t.Error("letva bez ispravka ima okvir")
	}
	popis := zoviKao(t, mux, "/readings")
	if n := strings.Count(popis, "data-znak-terena"); n != 1 {
		t.Errorf("znakova terena u popisu: %d, želim 1", n)
	}
	if !strings.Contains(popis, `title="Mjerni uređaj pokazuje 43 cm više od ručnog očitanja."`) {
		t.Error("znak u popisu ne kaže koliko uređaj odstupa")
	}
}
