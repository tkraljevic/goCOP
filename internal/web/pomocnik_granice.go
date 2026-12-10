package web

import "errors"

// errBezRuta: granice se traže prije nego što su rute složene
var errBezRuta = errors.New("rute poslužitelja još nisu složene")

// GranicePomocnika čita datoteku granica s diska čvora (branjena-podrucja,
// sektori) za alat get_geometry, iz iste mape kao Karta
func (s *Server) GranicePomocnika() func(datoteka string) ([]byte, error) {
	return func(datoteka string) ([]byte, error) {
		if s.territoriesH == nil {
			return nil, errBezRuta
		}
		return s.territoriesH.GranicePodrucja(datoteka)
	}
}
