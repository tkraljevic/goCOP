package plato

import "context"

// Naucenost kaže koliko procjenitelj zna o letvi, za popise letava koji ne
// čekaju učenje (Stanje).
type Naucenost int

const (
	// Naucena: svojstva letve su naučena i kvar se prepoznaje
	Naucena Naucenost = iota
	// Nenaucena: svojstva letve još nisu naučena (uče se u pozadini) ili
	// se arhiva ne da čitati, pa se kvar ne da provjeriti
	Nenaucena
	// BezArhive: računalo nema datoteke arhive i kvar ne prepoznaje
	BezArhive
)

// Naucenost je stanje znanja o letvi sifra. Nenaučenu letvu počne učiti u
// pozadini, kao Stanje; ne čeka.
func (p *Procjenitelj) Naucenost(ctx context.Context, sifra string) Naucenost {
	if _, ima := p.zapamcena(p.svojstva, sifra); ima {
		return Naucena
	}
	if p.bezDatotekeArhive(ctx) {
		return BezArhive
	}
	p.uciUPozadini(sifra)
	return Nenaucena
}

// bezDatotekeArhive javlja da se datoteka arhive ne da otvoriti: nema je.
// Arhiva koja postoji, a ne da se čitati (npr. bez tablice), nije takva.
func (p *Procjenitelj) bezDatotekeArhive(ctx context.Context) bool {
	if p.arhiva == nil {
		return true
	}
	var n int
	err := p.arhiva.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master`).Scan(&n)
	return bezArhive(err)
}
