package models

// Sektori i branjena područja koji objekt prate uz matično područje
// (Structure.PrateSektori i Structure.PratePodrucja; Odluke (29. 11. 2026.),
// 3). Ista pravila kao kod letve (Pracenje, pracenje_letve.go).

// Pracenje su sektori i područja koji objekt prate
func (s Structure) Pracenje() Pracenje {
	return Pracenje{Sektori: s.PrateSektori, Podrucja: s.PratePodrucja}
}

// ImaPracenje javlja ima li objekt upisan ijedan sektor ili područje koje
// ga prati
func (s Structure) ImaPracenje() bool { return s.Pracenje().Ima() }

// SektoriPracenja su upisani sektori i sektori upisanih područja
// (sektorPodrucja: područje → sektor), bez praznih i dvojnika, poredani;
// matični sektor objekta tu je samo kad je i upisan
func (s Structure) SektoriPracenja(sektorPodrucja map[int]string) []string {
	return s.Pracenje().SviSektori(sektorPodrucja)
}

// PratiSektor javlja je li sektor upisan među one koji objekt prate
func (s Structure) PratiSektor(sektor string) bool { return sadrzi(s.PrateSektori, sektor) }

// PratiPodrucje javlja je li branjeno područje upisano među ona koja objekt
// prate
func (s Structure) PratiPodrucje(podrucje int) bool { return sadrzi(s.PratePodrucja, podrucje) }

// UPodrucju javlja je li objekt u branjenom području: matičnom ili onom koje
// ga prati
func (s Structure) UPodrucju(podrucje int) bool {
	return s.AreaID == podrucje || s.PratiPodrucje(podrucje)
}

// UrediPracenje sređuje sektore i područja koji objekt prate: bez praznih i
// dvojnika, poredane; prazan popis je nil, pa ga JSON izostavi
func (s *Structure) UrediPracenje() {
	u := s.Pracenje().Uredjeno()
	s.PrateSektori, s.PratePodrucja = u.Sektori, u.Podrucja
}

// NovoPracenje su sektori i područja praćenja kojih na starom objektu nema;
// bez starog (novi objekt) to je sve upisano
func (s Structure) NovoPracenje(staro *Structure) ([]string, []int) {
	if staro == nil {
		return s.Pracenje().Novo(nil)
	}
	p := staro.Pracenje()
	return s.Pracenje().Novo(&p)
}
