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
	// Neprovjereno: slučaj C, provjera kvara trenutno ne radi
	Neprovjereno bool
	// Razlog je kratki razlog malim slovom („mjerni uređaj je u kvaru”)
	Razlog string
	// Dobro je u A zadnje dobro očitanje; nil kad ga nema u zadnjih 14 dana
	Dobro *Reading
	// Faza je u A stadij iz Dobro (PhaseUnknown bez njega), a u B i C
	// stadij zadnjeg očitanja
	Faza DefensePhase
}

// FazaUzKvar je stadij letve za prikaz: bez kvara stadij zadnjeg očitanja,
// u A stadij zadnjeg dobrog.
func (g GaugeSummary) FazaUzKvar() DefensePhase {
	if g.Kvar == nil {
		return g.Phase
	}
	return g.Kvar.Faza
}
