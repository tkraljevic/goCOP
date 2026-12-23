package plato

import (
	"context"
	"errors"
	"fmt"
)

// PostaviArhivu kaže kako se zna postoji li datoteka arhive. Računalo koje
// arhivu nema radi sa zadanim svojstvima, i uz Strogo.
func (p *Procjenitelj) PostaviArhivu(ima func() bool) { p.imaArhivu = ima }

// Strogo prepoznaje kvarove kao Procjenitelj, ali vraća grešku kad se
// arhiva ne da pročitati. Uz zadana svojstva susjedna letva ne može
// potvrditi kvar, pa bi popis bio prazan kao da kvara nema. Stranici i
// prognozi to smije proći, a ispravak po ručnom očitanju bi u jednom krugu
// prepisao već upisane sate (Odluke (23. 12. 2026.)).
type Strogo struct{ P *Procjenitelj }

// Kvarovi su Procjenitelj.Kvarovi uz svojstva naučena iz arhive.
func (s Strogo) Kvarovi(ctx context.Context, sifra string, tocke []Tocka) ([]Kvar, error) {
	return s.P.kvaroviUz(ctx, sifra, tocke, s.svojstva)
}

func (s Strogo) svojstva(ctx context.Context, sifra string) (Svojstva, error) {
	out, ucenje, err := s.P.svojstvaIUcenje(ctx, sifra)
	if err != nil || ucenje == nil || s.P.nemaArhive() {
		return out, err
	}
	return out, fmt.Errorf("svojstva letve %s se ne daju naučiti iz arhive: %w", sifra, ucenje)
}

// MjereSkoka su prag skoka i gornja granica letve. Kad se arhiva ili registar
// ne daju pročitati, vraća grešku, a ne zadani prag i letvu bez granice: svježa
// arhiva bi po njima iz popisa kvarova maknula retke koji vrijede.
func (s Strogo) MjereSkoka(ctx context.Context, sifra string) (MjereSkoka, error) {
	prag, err := s.P.pragovi.IzArhive(sifra)
	if s.P.nemaArhive() {
		err = nil
	}
	st, errRegistra := s.P.stanica(ctx, sifra)
	if err = errors.Join(err, errRegistra); err != nil {
		return MjereSkoka{}, fmt.Errorf("prag i gornja granica letve %s se ne daju pročitati: %w", sifra, err)
	}
	m := MjereSkoka{Prag: prag}
	if g, ima := st.GornjaGranica(); ima {
		m.Granica = &g
	}
	return m, nil
}

func (p *Procjenitelj) nemaArhive() bool { return p.imaArhivu != nil && !p.imaArhivu() }
