package service

import "testing"

// Broje se samo događaji zbog kojih se stranica osvježi, a broj vrijedi uz
// jedno pokretanje programa.
func TestStanjeDogadajaBrojiSamoStoOsvjezavaStranicu(t *testing.T) {
	b := NewSSEBroker()
	pocetak := b.Stanje()
	for _, vrsta := range append([]string{"organization_changed", "duty_updated"}, OsvjezavaStranicu...) {
		b.Broadcast(vrsta, "proba", nil)
	}
	s := b.Stanje()
	if pocetak.Broj != 0 || int(s.Broj) != len(OsvjezavaStranicu) {
		t.Errorf("broj događaja %d, na početku %d", s.Broj, pocetak.Broj)
	}
	if s.Pokretanje == "" || s.Pokretanje != pocetak.Pokretanje || s.Pokretanje == NewSSEBroker().Stanje().Pokretanje {
		t.Errorf("oznaka pokretanja: %q, na početku %q", s.Pokretanje, pocetak.Pokretanje)
	}
}
