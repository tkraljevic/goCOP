package main

import (
	"context"
	"time"
)

// pragKoraka je najkraći korak pokretanja koji se upiše u dnevnik. Kraći
// koraci samo bi zatrpali dnevnik, a ukupno vrijeme ih ionako sadrži.
const pragKoraka = 500 * time.Millisecond

// mjeriloPokretanja mjeri korake pokretanja: svaki korak je vrijeme od
// prethodne oznake. U dnevnik ide korak dulji od pragKoraka i, kad web
// počne slušati, ukupno vrijeme od početka. Nil mjerilo ne radi ništa,
// pa ga funkcije koje se zovu i iz testova primaju bez provjere.
type mjeriloPokretanja struct {
	pocetak, zadnje time.Time
	sad             func() time.Time
	javi            func(string, ...any)
}

func novoMjeriloPokretanja(sad func() time.Time, javi func(string, ...any)) *mjeriloPokretanja {
	t := sad()
	return &mjeriloPokretanja{pocetak: t, zadnje: t, sad: sad, javi: javi}
}

// korak završava korak imenovan ovim imenom i počinje sljedeći
func (m *mjeriloPokretanja) korak(ime string) {
	if m == nil {
		return
	}
	t := m.sad()
	if d := t.Sub(m.zadnje); d >= pragKoraka {
		m.javi("Pokretanje: %s %s", ime, d.Round(time.Millisecond))
	}
	m.zadnje = t
}

// cekajSlusanje upiše zadnji korak i ukupno vrijeme kad web počne slušati.
// Kad program stane prije toga, ne upiše ništa.
func (m *mjeriloPokretanja) cekajSlusanje(ctx context.Context, slusa <-chan struct{}) {
	if m == nil {
		return
	}
	select {
	case <-slusa:
	case <-ctx.Done():
		return
	}
	m.korak("do slušanja")
	m.javi("Pokretanje: web sluša nakon %s", m.zadnje.Sub(m.pocetak).Round(time.Millisecond))
}
