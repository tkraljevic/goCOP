package models

// StadijUzKvar je stadij letve uz kvar mjernog uređaja njezina zadnjeg
// očitanja (Odluke (23. 12. 2026.), „Stadij obrane kad je mjerni uređaj u
// kvaru”). Slučaj računa service.KvarLetve.Za, isto kao za dokumente.
type StadijUzKvar struct {
	// Oznacen: slučaj A, kvar je označio operater; stadij je tada iz
	// zadnjeg dobrog očitanja
	Oznacen bool
	// Dodatak je u B „nije potvrđeno”, a u C „nije provjereno”
	Dodatak string
	// Neprovjereno: slučaj C, kvar mjernog uređaja nije provjeren
	Neprovjereno bool
	// StadijNepoznat: stadij se nije dao odrediti, jer se zadnje dobro
	// očitanje (B) ili pragovi letve (A i B) nisu dali pročitati. Letva
	// ostaje na popisima uz „nije provjereno”, bez stadija
	StadijNepoznat bool
	// Razlog je kratki razlog malim slovom („mjerni uređaj je u kvaru”)
	Razlog string
	// Dobro je u A zadnje dobro očitanje; nil kad ga nema u zadnjih 14
	// dana. U B je zadano samo kad je njegov stadij viši od stadija zadnjeg
	// očitanja
	Dobro *Reading
	// Faza je u A stadij iz Dobro (PhaseUnknown bez njega), u B viši od
	// dvaju, iz zadnjeg i iz zadnjeg dobrog očitanja, a u C stadij zadnjeg
	// očitanja
	Faza DefensePhase
}

// FazaUzKvar je stadij letve za prikaz: bez kvara stadij zadnjeg očitanja,
// a uz kvar StadijUzKvar.Faza.
func (g GaugeSummary) FazaUzKvar() DefensePhase {
	if g.Kvar == nil {
		return g.Phase
	}
	return g.Kvar.Faza
}
