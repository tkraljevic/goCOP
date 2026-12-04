package web

import (
	"testing"

	"gocop/internal/service"
)

// Poruka nakon slanja akta: proba koju poslužitelj ne primi nije uspjeh, a
// uz traženu kopiju poruka kaže je li kopija stigla
func TestPorukaSlanja(t *testing.T) {
	for _, c := range []struct {
		proba, kopija bool
		ishod         service.IshodSlanja
		poruka        string
		prosla        bool
	}{
		{true, true, service.IshodSlanja{}, "Probno pismo s aktom B-7/2026 nije poslano: poslužitelj pošte ga nije primio. Pokušaj ponovno za koji trenutak; ako ni tada ne prođe, javi to kukcem.", false},
		{true, true, service.IshodSlanja{Kopija: true}, "Probno pismo s aktom B-7/2026 poslano je samo tebi; primateljima nije otišlo ništa.", true},
		{false, true, service.IshodSlanja{Poslano: 3, Kopija: true}, "Akt B-7/2026 poslan je na 3 adrese. Kopija je poslana i tebi.", true},
		{false, true, service.IshodSlanja{Poslano: 1}, "Akt B-7/2026 poslan je na 1 adresu. Kopija tebi nije poslana: poslužitelj pošte ju nije primio.", true},
		{false, false, service.IshodSlanja{Poslano: 5}, "Akt B-7/2026 poslan je na 5 adresa.", true},
	} {
		poruka, prosla := porukaSlanja("B-7/2026", c.proba, c.kopija, &c.ishod)
		if poruka != c.poruka || prosla != c.prosla {
			t.Errorf("proba %v, kopija %v, %+v: %q %v", c.proba, c.kopija, c.ishod, poruka, prosla)
		}
	}
}
