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
// kaže na što bi vrijednosti čekale (ispad ili potvrdu razlike), od kada
// je ručno i uzima li ih prognoza s ispravkom ili bez njega (izmišljeni
// brojevi). Bez staroga ručnog i bez onoga što bi čekalo rečenice nema.
func TestBezRucnogDulje(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 9, h, 0, 0, 0, time.UTC) }
	zato := " Zato vrijednosti uređaja ne čekaju ručno očitanje, nego ih prognoza uzima "
	provjeri := ". Treba ih provjeriti ručnim očitanjem."
	staro := fmt.Sprintf(", starije od %d dana.", RokCekanjaRucnogDana)
	for ime, c := range map[string]struct {
		s    StanjeIspravka
		want string
	}{
		"ispad": {StanjeIspravka{PomakCm: -30, RucnoKad: sat(6), IspadOd: sat(10), IspadDo: sat(20), RucnoStaro: true},
			"Uređaj nije javljao od 9. 12. u 11:00 do 9. 12. u 21:00, a zadnje ručno očitanje je od 9. 12. u 07:00" + staro + zato + "s dosadašnjim ispravkom" + provjeri},
		"bez ručnog": {StanjeIspravka{PomakCm: -30, IspadOd: sat(10), IspadDo: sat(20), RucnoStaro: true},
			"Uređaj nije javljao od 9. 12. u 11:00 do 9. 12. u 21:00, a ručnog očitanja nema." + zato + "s dosadašnjim ispravkom" + provjeri},
		"drugo ručno": {StanjeIspravka{ImaRucno: true, RucnoKad: sat(6), RucnoCm: 220, SirovoCm: 200, RucnoStaro: true},
			fmt.Sprintf("Ručno očitanje od 9. 12. u 07:00 je 220 cm, a uređaj je tada pokazivao 200 cm. Tu razliku nije potvrdilo drugo ručno očitanje u %d dana.", RokCekanjaRucnogDana) +
				zato + "bez ispravka" + provjeri},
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
				"Dok ne stigne drugo ručno očitanje, prognoza ne uzima vrijednosti uređaja. Čekanje završava i kad se označi da je uređaj tada bio u kvaru."},
		{RazlikaVecaOd150, "ručno očitanje i mjerni uređaj razlikuju se za više od 150 cm",
			"Ručno očitanje i mjerni uređaj razlikuju se za više od 150 cm. Dok se opet ne slože, prognoza ne uzima vrijednosti uređaja. Čekanje završava i kad se označi da je uređaj tada bio u kvaru."},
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

// Niz ručnih koja se s uređajem ne slažu počinje najkasnije onim od kojega se
// čeka, a čekanje poslije ispada nije razlika.
func TestPrvoRucno(t *testing.T) {
	od, prije := time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	if g := (CekanjeRucnog{Od: od}).PrvoRucno(); !g.Equal(od) {
		t.Errorf("bez ranijih %v", g)
	}
	if g := (CekanjeRucnog{Od: od, NeSlazuSeOd: prije}).PrvoRucno(); !g.Equal(prije) {
		t.Errorf("uz ranije %v", g)
	}
	for stanje, zelim := range map[StanjeCekanja]bool{NakonIspada: false, CekaDrugoRucno: true, RazlikaVecaOd150: true, "": false} {
		if g := (CekanjeRucnog{Od: od, Stanje: stanje}).CekaRazliku(); g != zelim {
			t.Errorf("%q: %v", stanje, g)
		}
	}
}

// Ručno se s uređajem ne slaže kad ispravak ne prati razliku, bilo da ona
// čeka potvrdu ili je veća od najvećeg ispravka.
func TestNeSlazeSe(t *testing.T) {
	for ime, x := range map[string]struct {
		s     StanjeIspravka
		zelim bool
	}{
		"slaže se":             {StanjeIspravka{RucnoCm: 301, SirovoCm: 300, ImaRucno: true}, false},
		"nova razlika":         {StanjeIspravka{RucnoCm: 340, SirovoCm: 300, ImaRucno: true}, true},
		"potvrđena razlika":    {StanjeIspravka{RucnoCm: 340, SirovoCm: 300, PomakCm: 40, ImaRucno: true}, false},
		"velika razlika":       {StanjeIspravka{RucnoCm: 301 + NajveciIspravak, SirovoCm: 300, ImaRucno: true}, true},
		"velika prema dolje":   {StanjeIspravka{RucnoCm: 299 - NajveciIspravak, SirovoCm: 300, PomakCm: 40, ImaRucno: true}, true},
		"bez uređaja uz ručno": {StanjeIspravka{RucnoCm: 340}, false},
	} {
		if g := x.s.NeSlazeSe(); g != x.zelim {
			t.Errorf("%s: %v", ime, g)
		}
	}
}
