package models

import (
	"strings"
	"testing"
	"time"
)

// Ispravljeno očitanje kaže što je pokazao uređaj i za koliko je ispravljeno;
// neispravljeno ne kaže ništa.
func TestIspravakOcitanja(t *testing.T) {
	cm, sirovo := 312, 355
	r := Reading{LevelCm: &cm, SirovoCm: &sirovo}
	if r.IspravakPoRucnom(Umjerenje{}) != -43 || r.OpisIspravka(Umjerenje{}) != "uređaj 355 cm, ispravljeno -43 cm po ručnom očitanju" {
		t.Errorf("ispravak %d, opis %q", r.IspravakPoRucnom(Umjerenje{}), r.OpisIspravka(Umjerenje{}))
	}
	for _, bez := range []Reading{{LevelCm: &cm}, {SirovoCm: &sirovo}, {LevelCm: &cm, SirovoCm: &cm}} {
		if bez.IspravakPoRucnom(Umjerenje{}) != 0 || bez.OpisIspravka(Umjerenje{}) != "" {
			t.Errorf("neispravljeno očitanje: %d, %q", bez.IspravakPoRucnom(Umjerenje{}), bez.OpisIspravka(Umjerenje{}))
		}
	}
	if u := (UpisanoOcitanje{Cm: 312, SirovoCm: &sirovo}); u.Sirovo() != 355 {
		t.Errorf("sirovo ispravljenog: %d", u.Sirovo())
	}
	if u := (UpisanoOcitanje{Cm: 312}); u.Sirovo() != 312 {
		t.Errorf("sirovo neispravljenog: %d", u.Sirovo())
	}
}

// Teren treba kad je ispravak velik; potvrda se čeka kad zadnje ručno
// očitanje odstupa, a ispravak ga ne prati.
func TestStanjeIspravka(t *testing.T) {
	for _, s := range []struct {
		ime         string
		s           StanjeIspravka
		teren, ceka bool
	}{
		{"bez ispravka i bez ručnog", StanjeIspravka{}, false, false},
		{"velik ispravak, u plusu", StanjeIspravka{PomakCm: 12}, true, false},
		{"velik ispravak, potvrđen", StanjeIspravka{PomakCm: -43, ImaRucno: true, RucnoCm: 312, SirovoCm: 355}, true, false},
		{"mali ispravak", StanjeIspravka{PomakCm: -7, ImaRucno: true, RucnoCm: 100, SirovoCm: 107}, false, false},
		{"ručno odstupa, ispravka nema", StanjeIspravka{ImaRucno: true, RucnoCm: 312, SirovoCm: 355}, false, true},
		{"ručno unutar točnosti", StanjeIspravka{ImaRucno: true, RucnoCm: 100, SirovoCm: 104}, false, false},
		{"ručno odstupa od ispravka koji vrijedi", StanjeIspravka{PomakCm: -43, ImaRucno: true, RucnoCm: 335, SirovoCm: 355}, true, true},
		{"razlika prevelika za ispravak", StanjeIspravka{ImaRucno: true, RucnoCm: 160, SirovoCm: 640}, false, false},
	} {
		if s.s.TrebaTeren() != s.teren || s.s.CekaPotvrdu() != s.ceka {
			t.Errorf("%s: teren %v, čeka %v", s.ime, s.s.TrebaTeren(), s.s.CekaPotvrdu())
		}
	}
	// razlika veća od NajveciIspravak je kvar uređaja: ne ispravlja se i ne
	// čeka potvrdu; do te granice se još ispravlja
	kvar := StanjeIspravka{ImaRucno: true, RucnoCm: 160, SirovoCm: 640}
	if !kvar.PrevelikaRazlika() || kvar.PrevelikIspravak() || (StanjeIspravka{RucnoCm: 160, SirovoCm: 640}).PrevelikaRazlika() {
		t.Errorf("prevelika razlika: %+v", kvar)
	}
	rub := StanjeIspravka{PomakCm: -NajveciIspravak, ImaRucno: true, RucnoCm: 100, SirovoCm: 100 + NajveciIspravak}
	if rub.PrevelikaRazlika() || rub.PrevelikIspravak() || !(StanjeIspravka{PomakCm: NajveciIspravak + 1}).PrevelikIspravak() {
		t.Errorf("na granici: %+v", rub)
	}
	// ispravak od prije ispada čeka ručno poslije ispada (izmišljeni brojevi)
	od, do := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC), time.Date(2026, 12, 8, 4, 0, 0, 0, time.UTC)
	ispad := StanjeIspravka{PomakCm: -30, IspadOd: od, IspadDo: do}
	if !ispad.CekaRucnoNakonIspada() || ispad.TekstNakonIspada() != "Uređaj nije javljao od 7. 12. u 22:00 do 8. 12. u 05:00, "+
		"pa ispravak od prije ispada čeka potvrdu. Prvo ručno očitanje poslije ispada odmah postavlja novi ispravak. "+
		"Do tada prognoza ne uzima vrijednosti uređaja." {
		t.Errorf("nakon ispada: %q", ispad.TekstNakonIspada())
	}
	for _, s := range []StanjeIspravka{{PomakCm: -30}, {IspadOd: od, IspadDo: do}, {PomakCm: -NajveciIspravak - 1, IspadOd: od, IspadDo: do}} {
		if s.CekaRucnoNakonIspada() || s.TekstNakonIspada() != "" {
			t.Errorf("ne čeka ručno nakon ispada: %+v", s)
		}
	}
}

// Od dva stanja iste letve vrijedi ono po kojem se čeka dulje: ono koje
// čeka, a kad čekaju oba, ono od ranije. Inače ostaje prvo.
func TestStanjeKojeCekaDulje(t *testing.T) {
	kad := time.Date(2026, 12, 8, 4, 0, 0, 0, time.UTC)
	razlika := func(h int) StanjeIspravka {
		return StanjeIspravka{ImaRucno: true, RucnoKad: kad.Add(time.Duration(h) * time.Hour), RucnoCm: 312, SirovoCm: 355}
	}
	nista := StanjeIspravka{RucnoKad: kad}
	for _, s := range []struct {
		ime               string
		prvo, drugo, htio StanjeIspravka
	}{
		{"čeka samo prvo", razlika(0), nista, razlika(0)},
		{"čeka samo drugo", nista, razlika(0), razlika(0)},
		{"drugo čeka od ranije", razlika(5), razlika(2), razlika(2)},
		{"prvo čeka od ranije", razlika(2), razlika(5), razlika(2)},
		{"ne čeka nijedno", nista, StanjeIspravka{}, nista},
	} {
		if got := s.prvo.IliDulje(s.drugo); got != s.htio {
			t.Errorf("%s: %+v, želim %+v", s.ime, got, s.htio)
		}
	}
}

// Ručna iz vremena kvara se ne računaju: pamti se najnovije, a rečenica o
// njemu stoji dok je novije od zadnjeg koje se računa. Letva kojoj su sva
// ručna iz kvara nije letva bez ručnih.
func TestRucnoIzKvaraUStanju(t *testing.T) {
	kad := time.Date(2026, 12, 8, 4, 0, 0, 0, time.UTC)
	s := StanjeIspravka{PomakCm: -30, IspadOd: kad.Add(-30 * time.Hour), IspadDo: kad.Add(-20 * time.Hour), RucnoStaro: true}
	if s.TekstUKvaru() != "" || !strings.Contains(s.TekstBezRucnog(), "a ručnog očitanja nema.") {
		t.Errorf("bez ručnog: %q %q", s.TekstUKvaru(), s.TekstBezRucnog())
	}
	s.PreskociRucno(kad)
	s.PreskociRucno(kad.Add(-time.Hour))
	if s.TekstUKvaru() != " Ručno očitanje od 8. 12. u 05:00 ne računa se, jer je uređaj tada bio u kvaru." ||
		!strings.Contains(s.TekstBezRucnog(), "a ručnog očitanja izvan kvara nema.") {
		t.Errorf("sva ručna iz kvara: %q %q", s.TekstUKvaru(), s.TekstBezRucnog())
	}
	s.RucnoKad = kad.Add(time.Hour)
	if s.TekstUKvaru() != "" {
		t.Errorf("novije ručno se računa: %q", s.TekstUKvaru())
	}
}

// Rupa od 7 h do 8 h idućeg dana je ispad samo kad je ovo računalo u njoj,
// nakon šest sati šutnje i najkasnije u 8 h, preuzelo letvu, a izvor nije
// dao ništa novije od 7 h.
func TestDokazanIspad(t *testing.T) {
	a := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	b := a.Add(25 * time.Hour)
	for _, s := range []struct {
		ime  string
		p    []Preuzimanje
		htio bool
	}{
		{"nijedno preuzimanje", nil, false},
		{"preuzeto u rupi, izvor šuti", []Preuzimanje{{Kad: a.Add(7 * time.Hour), Zadnje: a}}, true},
		{"preuzeto u rupi, izvor bez ijednog očitanja", []Preuzimanje{{Kad: a.Add(7 * time.Hour)}}, true},
		{"preuzeto prerano", []Preuzimanje{{Kad: a.Add(5 * time.Hour), Zadnje: a}}, false},
		{"preuzeto poslije rupe", []Preuzimanje{{Kad: b.Add(time.Hour), Zadnje: a}}, false},
		{"izvor dao novije", []Preuzimanje{{Kad: a.Add(7 * time.Hour), Zadnje: a.Add(time.Hour)}}, false},
		{"u samom kraju rupe", []Preuzimanje{{Kad: b, Zadnje: a}}, true},
	} {
		if got := DokazanIspad(a, b, s.p); got != s.htio {
			t.Errorf("%s: %v, želim %v", s.ime, got, s.htio)
		}
	}
}

// Rupa od 7 h do 8 h idućeg dana: preuzimanje u rupi koje je dalo novije
// očitanje znači da je uređaj radio; bez preuzimanja u rupi računalo ne zna.
func TestStanjeRupe(t *testing.T) {
	a := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	b := a.Add(25 * time.Hour)
	for _, s := range []struct {
		ime  string
		p    []Preuzimanje
		htio Rupa
	}{
		{"nijedno preuzimanje", nil, RupaNepoznata},
		{"samo prije i poslije rupe", []Preuzimanje{{Kad: a, Zadnje: a}, {Kad: b.Add(time.Minute), Zadnje: b}}, RupaNepoznata},
		{"izvor je dao novije", []Preuzimanje{{Kad: a.Add(2 * time.Hour), Zadnje: a.Add(time.Hour)}}, RupaUredjajRadio},
		{"šutio je", []Preuzimanje{{Kad: a.Add(8 * time.Hour), Zadnje: a}}, RupaIspad},
		{"šutio je prekratko", []Preuzimanje{{Kad: a.Add(5 * time.Hour), Zadnje: a}}, RupaNepoznata},
		{"javio još jedan sat, pa šutio", []Preuzimanje{{Kad: a.Add(2 * time.Hour), Zadnje: a.Add(time.Hour)}, {Kad: a.Add(8 * time.Hour), Zadnje: a.Add(time.Hour)}}, RupaIspad},
		{"prvo preuzimanje tek poslije šutnje", []Preuzimanje{{Kad: a.Add(8 * time.Hour), Zadnje: a.Add(time.Hour)}, {Kad: b, Zadnje: b}}, RupaIspad},
		{"prvo preuzimanje poslije kratke šutnje", []Preuzimanje{{Kad: a.Add(7 * time.Hour), Zadnje: a.Add(time.Hour)}}, RupaUredjajRadio},
		{"javlja se cijelo vrijeme", []Preuzimanje{{Kad: a.Add(8 * time.Hour), Zadnje: a.Add(7 * time.Hour)}, {Kad: a.Add(24 * time.Hour), Zadnje: a.Add(23 * time.Hour)}}, RupaUredjajRadio},
	} {
		if got := StanjeRupe(a, b, s.p); got != s.htio {
			t.Errorf("%s: %d, želim %d", s.ime, got, s.htio)
		}
	}
}

// Pomak ispravka je ono što se dodaje uređaju: negativan znači da uređaj
// pokazuje više od ručnog očitanja. Brojke su izmišljene.
func TestOdstupanjeUredjaja(t *testing.T) {
	for pomak, zelim := range map[int]string{
		-40: "Mjerni uređaj pokazuje 40 cm više od ručnog očitanja.",
		25:  "Mjerni uređaj pokazuje 25 cm manje od ručnog očitanja.",
	} {
		if g := OdstupanjeUredjaja(pomak); g != zelim {
			t.Errorf("%d: %q", pomak, g)
		}
	}
}

// Natpis kvara: označio operater, vjerojatni kvar i voda ispod dosega; isti
// natpis koriste stranica Očitanja i alati
func TestNatpisKvara(t *testing.T) {
	if NatpisKvara(true, true) != NatpisKvaraOperatera || NatpisKvara(false, true) != NatpisVodeIspodDosega ||
		NatpisKvara(false, false) != NatpisVjerojatnogKvara {
		t.Error("natpisi kvara")
	}
}

// Uz umjerenje letve ispravak po ručnom je samo ono što ostaje poslije
// preračunavanja: uređaj koji stalno pokazuje 220 cm više nema ispravka.
// Očitanje iz arhive nosi već preračunatu vrijednost uređaja.
func TestIspravakUzUmjerenje(t *testing.T) {
	letva := func(odsjecak, nagib float64) Umjerenje {
		return Station{UmjerenjeOdsjecak: &odsjecak, UmjerenjeNagib: &nagib}.Umjerenje()
	}
	for _, s := range []struct {
		ime      string
		u        Umjerenje
		o        Reading
		naLetvi  int
		ispravak int
		opis     string
	}{
		{"odmak veći od najvećeg ispravka", letva(220, 1), Reading{LevelCm: new(300), SirovoCm: new(520)}, 300, 0, "uređaj 520 cm, preračunato po umjerenju"},
		{"nagib", letva(20, 0.5), Reading{LevelCm: new(280), SirovoCm: new(160)}, 280, 0, "uređaj 160 cm, preračunato po umjerenju"},
		{"umjerenje i ispravak", letva(220, 1), Reading{LevelCm: new(288), SirovoCm: new(520)}, 300, -12, "uređaj 520 cm, preračunato po umjerenju i ispravljeno -12 cm po ručnom očitanju"},
		{"preračunato na isti broj", letva(100, 0.5), Reading{LevelCm: new(200), SirovoCm: new(200)}, 200, 0, "uređaj 200 cm, preračunato po umjerenju"},
		{"iz arhive bez ispravka", letva(220, 1), Reading{IzArhive: true, LevelCm: new(300)}, 300, 0, ""},
		{"iz arhive s ispravkom", letva(220, 1), Reading{IzArhive: true, LevelCm: new(288), SirovoCm: new(300)}, 300, -12, "uređaj 300 cm, ispravljeno -12 cm po ručnom očitanju"},
		{"upisano prije umjerenja", letva(220, 1), Reading{LevelCm: new(520)}, 300, 0, ""},
		{"nagib izvan granica se ne računa", letva(220, 0.1), Reading{LevelCm: new(500), SirovoCm: new(520)}, 520, -20, "uređaj 520 cm, ispravljeno -20 cm po ručnom očitanju"},
	} {
		if n, i, o := s.o.UredjajNaLetvi(s.u), s.o.IspravakPoRucnom(s.u), s.o.OpisIspravka(s.u); n != s.naLetvi || i != s.ispravak || o != s.opis {
			t.Errorf("%s: na letvi %d, ispravak %d, %q; želim %d, %d, %q", s.ime, n, i, o, s.naLetvi, s.ispravak, s.opis)
		}
	}
}
