package web

import (
	"errors"
	"testing"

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
		{true, true, service.IshodSlanja{Kopija: true}, nil, "Probno pismo s aktom B-7/2026 poslano je samo tebi; primateljima nije otišlo ništa. Označeni primatelji i upisane adrese ostali su u obrascu.", true},
		{false, true, service.IshodSlanja{Poslano: 3, Kopija: true}, nil, "Akt B-7/2026 poslan je na 3 adrese. Kopija je poslana i tebi.", true},
		{false, true, service.IshodSlanja{Poslano: 1}, nil, "Akt B-7/2026 poslan je na 1 adresu. Kopija tebi nije poslana: poslužitelj pošte ju nije primio.", true},
		{false, false, service.IshodSlanja{Poslano: 5}, nil, "Akt B-7/2026 poslan je na 5 adresa.", true},
		{false, false, service.IshodSlanja{Poslano: 1, Greske: []string{"dvd@probni.test: poštanski sandučić ne postoji"}}, nil,
			"Akt B-7/2026 poslan je na 1 adresu. Nije prošlo: dvd@probni.test: poštanski sandučić ne postoji. Pokušaj ponovno za te adrese.", false},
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
