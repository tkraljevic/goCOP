package models

import "time"

// RazdobljeKvara je vrijeme u kojem je mjerni uređaj letve u kvaru, pa
// njegove vrijednosti nisu mjerenje: kvar je označio operater (KvarUredjaja)
// ili ga je prepoznao program, a potvrdila susjedna letva.
type RazdobljeKvara struct {
	Od time.Time
	Do time.Time // nula dok kvar traje
}

// Sadrzi javlja je li trenutak t u kvaru; početak i kraj su u kvaru.
func (r RazdobljeKvara) Sadrzi(t time.Time) bool {
	return !t.Before(r.Od) && (r.Do.IsZero() || !t.After(r.Do))
}

// RazdobljaKvara su kvarovi mjernog uređaja jedne letve, bilo kojim redom;
// smiju se preklapati.
type RazdobljaKvara []RazdobljeKvara

// Pocetak je početak kvara u kojem je trenutak t, a od više njih najraniji;
// netočno kad t nije u kvaru.
func (r RazdobljaKvara) Pocetak(t time.Time) (time.Time, bool) {
	var od time.Time
	ima := false
	for _, k := range r {
		if k.Sadrzi(t) && (!ima || k.Od.Before(od)) {
			od, ima = k.Od, true
		}
	}
	return od, ima
}
