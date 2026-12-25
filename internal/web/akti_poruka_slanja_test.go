package web

import (
	"errors"
	"testing"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Poruka nakon slanja akta: proba koju poslužitelj ne primi nije uspjeh, uz
// traženu kopiju poruka kaže je li kopija stigla, a adrese koje nisu
// primile pismo i greška nakon predaje stoje u istoj poruci
func TestPorukaSlanja(t *testing.T) {
	nezapisano := errors.New("poslano, ali zapis slanja nije spremljen: baza je zauzeta")
	for _, c := range []struct {
		proba, kopija bool
		ishod         service.IshodSlanja
		greska        error
		poruka        string
		prosla        bool
	}{
		{true, true, service.IshodSlanja{}, nil, "Probno pismo s aktom B-7/2026 nije poslano: poslužitelj pošte ga nije primio. Pokušaj ponovno za koji trenutak; ako ni tada ne prođe, javi to kukcem.", false},
		{true, true, service.IshodSlanja{Kopija: true}, nil, "Probno pismo s aktom B-7/2026 poslano je samo tebi; primateljima nije otišlo ništa. Označeni primatelji i upisane adrese ostali su u obrascu, osim onih koji su akt već dobili ili im slanje nije potvrđeno. Njih po potrebi označi ponovno.", true},
		{false, true, service.IshodSlanja{Poslano: 3, Kopija: true}, nil, "Akt B-7/2026 poslan je na 3 adrese. Kopija je poslana i tebi.", true},
		{true, true, service.IshodSlanja{KopijaNepotvrdjena: true}, nil, "Ne zna se je li probno pismo s aktom B-7/2026 otišlo, jer je veza prekinuta prije potvrde poslužitelja. Pogledaj je li ti stiglo. Primateljima nije otišlo ništa.", false},
		{false, true, service.IshodSlanja{Poslano: 1, KopijaNepotvrdjena: true, Nepotvrdjeno: []string{"dvd@probni.test"}}, nil,
			"Akt B-7/2026 poslan je na 1 adresu. Ne zna se je li otišla kopija tebi. Ne zna se je li akt B-7/2026 otišao na: dvd@probni.test, jer je veza prekinuta prije potvrde poslužitelja. " +
				"Prije ponovnog slanja pitaj primatelja je li ga dobio.", false},
		{false, false, service.IshodSlanja{Nepotvrdjeno: []string{"dvd@probni.test"}}, nil,
			"Ne zna se je li akt B-7/2026 otišao na: dvd@probni.test, jer je veza prekinuta prije potvrde poslužitelja. Prije ponovnog slanja pitaj primatelja je li ga dobio.", false},
		{false, true, service.IshodSlanja{Poslano: 1}, nil, "Akt B-7/2026 poslan je na 1 adresu. Kopija tebi nije poslana: poslužitelj pošte ju nije primio.", true},
		{false, false, service.IshodSlanja{Poslano: 5}, nil, "Akt B-7/2026 poslan je na 5 adresa.", true},
		{false, false, service.IshodSlanja{Poslano: 1, Greske: []string{"dvd@probni.test: poštanski sandučić ne postoji"}}, nil,
			"Akt B-7/2026 poslan je na 1 adresu. Nije prošlo: dvd@probni.test: poštanski sandučić ne postoji. Pokušaj ponovno za te adrese.", false},
		{false, false, service.IshodSlanja{Poslano: 1, Greske: []string{"dvd@probni.test: 550 5.1.3 The address is not valid.", "jvp@probni.test: 550 No such user."}}, nil,
			"Akt B-7/2026 poslan je na 1 adresu. Nije prošlo: dvd@probni.test: 550 5.1.3 The address is not valid; jvp@probni.test: 550 No such user. Pokušaj ponovno za te adrese.", false},
		{false, false, service.IshodSlanja{Poslano: 1, Greske: []string{"dvd@probni.test: odbijeno"}}, nezapisano,
			"Akt B-7/2026 poslan je na 1 adresu. Nije prošlo: dvd@probni.test: odbijeno. Pokušaj ponovno za te adrese. Poslano, ali zapis slanja nije spremljen: baza je zauzeta.", false},
		{false, false, service.IshodSlanja{Poslano: 2}, nezapisano,
			"Akt B-7/2026 poslan je na 2 adrese. Poslano, ali zapis slanja nije spremljen: baza je zauzeta.", false},
	} {
		poruka, prosla := porukaSlanja("B-7/2026", c.proba, c.kopija, &c.ishod, c.greska)
		if poruka != c.poruka || prosla != c.prosla {
			t.Errorf("proba %v, kopija %v, %+v: %q %v", c.proba, c.kopija, c.ishod, poruka, prosla)
		}
	}
}

// Na poništenom aktu piše i kome se ne zna je li akt stigao, osim kad mu je
// drugo pismo potvrđeno
func TestPoslanoPrijePonistenja(t *testing.T) {
	bez := models.SlanjeBezPotvrde
	d := SlanjeData{Slanja: []models.SlanjeAkta{{Adresa: "a", Greska: bez}, {Adresa: "b", Greska: bez}, {Adresa: "b", Greska: bez}, {Adresa: "a", Uspjelo: true}, {Adresa: "c", Greska: "odbijeno"}}}
	p := d.PoslanoPrije()
	if len(p) != 2 || p[0].Adresa != "a" || !p[0].Uspjelo || p[1].Adresa != "b" || !p[1].BezPotvrde() {
		t.Errorf("%+v", p)
	}
}
