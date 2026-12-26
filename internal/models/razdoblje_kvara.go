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

// PokrivaOcitanje javlja vrijedi li ručna oznaka kvara (razdoblje r) za
// očitanje uređaja izmjereno u t. Oznaka se u obrascu upisuje po punim
// satima, pa vrijedi i za očitanja koja se svode na njezin sat: ona od 7 h
// i za 06:40, a ona do 7 h i za 07:10. „Uređaj opet radi” upisuje trenutak
// klika. Oznaka zatvorena usred sata zato vrijedi do te minute: sve prije
// nje je krivo, a prvo poslije nje je dobro.
func (r RazdobljeKvara) PokrivaOcitanje(t time.Time) bool {
	usredSata := !r.Do.Equal(r.Do.Truncate(time.Hour))
	if usredSata && t.After(r.Do) {
		return false
	}
	return r.Sadrzi(t) || r.Sadrzi(t.Add(30*time.Minute).Truncate(time.Hour))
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
