package models

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// Brojevi u ovim provjerama su izmišljeni.

// Stanje ispravka daje čekanje ručnog očitanja: razlika veća od 150 cm i
// nova razlika čekaju od ručnog koje ih je dalo, uz niz prevelikih razlika
// od prvog u nizu, a poslije ispada od kraja prve duge rupe (bez njega od
// kraja zadnjeg ispada). Stanje bez ičega od toga ne čeka.
func TestCekanjeIzStanja(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 19, h, 0, 0, 0, time.UTC) }
	for ime, c := range map[string]struct {
		s    StanjeIspravka
		want CekanjeRucnog
	}{
		"bez ičega":        {StanjeIspravka{PomakCm: -30}, CekanjeRucnog{}},
		"razlika":          {StanjeIspravka{ImaRucno: true, RucnoKad: sat(8), RucnoCm: 400, SirovoCm: 200}, CekanjeRucnog{Od: sat(8), Stanje: RazlikaVecaOd150}},
		"niz razlika":      {StanjeIspravka{ImaRucno: true, RucnoKad: sat(8), RucnoCm: 400, SirovoCm: 200, RazlikaOd: sat(2)}, CekanjeRucnog{Od: sat(2), Stanje: RazlikaVecaOd150}},
		"drugo ručno":      {StanjeIspravka{ImaRucno: true, RucnoKad: sat(8), RucnoCm: 220, SirovoCm: 200}, CekanjeRucnog{Od: sat(8), Stanje: CekaDrugoRucno}},
		"nakon ispada":     {StanjeIspravka{PomakCm: -30, IspadOd: sat(1), IspadDo: sat(9), CekaOd: sat(5)}, CekanjeRucnog{Od: sat(5), Stanje: NakonIspada}},
		"ispad bez prve":   {StanjeIspravka{PomakCm: -30, IspadOd: sat(1), IspadDo: sat(9)}, CekanjeRucnog{Od: sat(9), Stanje: NakonIspada}},
		"ispad bez pomaka": {StanjeIspravka{IspadOd: sat(1), IspadDo: sat(9), CekaOd: sat(5)}, CekanjeRucnog{}},
		"staro, ispad":     {StanjeIspravka{PomakCm: -30, IspadOd: sat(1), IspadDo: sat(9), CekaOd: sat(5), RucnoStaro: true}, CekanjeRucnog{}},
		"staro, drugo":     {StanjeIspravka{ImaRucno: true, RucnoKad: sat(8), RucnoCm: 220, SirovoCm: 200, RucnoStaro: true}, CekanjeRucnog{}},
		"staro, razlika":   {StanjeIspravka{ImaRucno: true, RucnoKad: sat(8), RucnoCm: 400, SirovoCm: 200, RucnoStaro: true}, CekanjeRucnog{Od: sat(8), Stanje: RazlikaVecaOd150}},
	} {
		if got := c.s.Cekanje(); !got.Od.Equal(c.want.Od) || got.Stanje != c.want.Stanje || got.Ceka() != c.want.Ceka() {
			t.Errorf("%s: %+v, želim %+v", ime, got, c.want)
		}
	}
}

// Kad je zadnje ručno očitanje starije od roka, ništa ne čeka, a rečenica
// kaže od kada ručnog nema i uzima li prognoza vrijednosti uređaja s
// ispravkom ili bez njega (izmišljeni brojevi). Bez staroga ručnog i bez
// onoga što bi čekalo rečenice nema.
func TestBezRucnogDulje(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 9, h, 0, 0, 0, time.UTC) }
	kraj := fmt.Sprintf(", više od %d dana, pa prognoza opet uzima vrijednosti uređaja", RokCekanjaRucnogDana)
	for ime, c := range map[string]struct {
		s    StanjeIspravka
		want string
	}{
		"ispad":               {StanjeIspravka{PomakCm: -30, RucnoKad: sat(6), IspadOd: sat(10), IspadDo: sat(20), RucnoStaro: true}, "Ručnog očitanja nema od 9. 12. u 07:00" + kraj + " s dosadašnjim ispravkom. Treba ih provjeriti ručnim očitanjem."},
		"bez ručnog":          {StanjeIspravka{PomakCm: -30, IspadOd: sat(10), IspadDo: sat(20), RucnoStaro: true}, "Ručnog očitanja nema" + kraj + " s dosadašnjim ispravkom. Treba ih provjeriti ručnim očitanjem."},
		"drugo ručno":         {StanjeIspravka{ImaRucno: true, RucnoKad: sat(6), RucnoCm: 220, SirovoCm: 200, RucnoStaro: true}, "Ručnog očitanja nema od 9. 12. u 07:00" + kraj + " bez ispravka. Treba ih provjeriti ručnim očitanjem."},
		"mlado":               {StanjeIspravka{PomakCm: -30, RucnoKad: sat(6), IspadOd: sat(10), IspadDo: sat(20)}, ""},
		"ništa ne bi čekalo":  {StanjeIspravka{PomakCm: -30, RucnoKad: sat(6), RucnoStaro: true}, ""},
		"razlika veća od 150": {StanjeIspravka{ImaRucno: true, RucnoKad: sat(6), RucnoCm: 400, SirovoCm: 200, RucnoStaro: true}, ""},
	} {
		if got := c.s.TekstBezRucnog(); got != c.want || c.s.BezRucnogDulje() != (c.want != "") {
			t.Errorf("%s: %q", ime, got)
		}
		if c.s.RucnoStaro && (c.s.CekaPotvrdu() || c.s.CekaRucnoNakonIspada()) {
			t.Errorf("%s: staro ručno i dalje čeka", ime)
		}
	}
}

// Svako stanje ima svoju napomenu i rečenicu, razlog retka popisa programa
// prepoznaje se kao čekanje, a drugi razlozi ne.
func TestStanjaCekanja(t *testing.T) {
	od := time.Date(2026, 12, 19, 6, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		s                  StanjeCekanja
		napomena, recenica string
	}{
		{NakonIspada, "mjerni uređaj poslije ispada čeka ručno očitanje",
			"Mjerni uređaj javlja se od 19. 12. u 07:00 poslije ispada, a ispravak od prije ispada čeka potvrdu ručnim očitanjem. " +
				"Dok ne stigne ručno očitanje, prognoza ne uzima vrijednosti uređaja."},
		{CekaDrugoRucno, "razlika prema mjernom uređaju čeka drugo ručno očitanje",
			"Zadnje ručno očitanje dalo je novu razliku prema mjernom uređaju, a ona čeka potvrdu drugim ručnim očitanjem. " +
				"Dok ne stigne drugo ručno očitanje, prognoza ne uzima vrijednosti uređaja."},
		{RazlikaVecaOd150, "ručno očitanje i mjerni uređaj razlikuju se za više od 150 cm",
			"Ručno očitanje i mjerni uređaj razlikuju se za više od 150 cm. Dok se opet ne slože, prognoza ne uzima vrijednosti uređaja."},
	} {
		if !JeCekanje(string(c.s)) || c.s.Napomena() != c.napomena {
			t.Errorf("%s: napomena %q", c.s, c.s.Napomena())
		}
		if got := (CekanjeRucnog{Od: od, Stanje: c.s}).Recenica(); got != c.recenica {
			t.Errorf("%s: rečenica %q", c.s, got)
		}
	}
	for _, r := range []string{"oznaka", "susjed", "", "ceka-potvrdu"} {
		if JeCekanje(r) {
			t.Errorf("%q je čekanje", r)
		}
	}
	if (CekanjeRucnog{}).Recenica() != "" || (CekanjeRucnog{}).Ceka() {
		t.Error("čekanje bez početka ipak čeka")
	}
}

// Greška čekanja nabroji letve redom šifre, a errors.Is vidi grešku svake
// letve, pa prekinuto čitanje ostaje prepoznato.
func TestGreskeCekanja(t *testing.T) {
	g := GreskeCekanja{"jezero": context.Canceled, "bara": errors.New("vodostaj nije cijeli broj")}
	want := "čekanje ručnog očitanja se ne da pročitati: bara: vodostaj nije cijeli broj; jezero: context canceled"
	if g.Error() != want {
		t.Errorf("greška %q", g.Error())
	}
	if !errors.Is(g, context.Canceled) {
		t.Error("prekinuto čitanje letve nije prepoznato")
	}
}
