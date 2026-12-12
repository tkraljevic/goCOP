// Package ulogecvora drži goCOP-ove uloge računala: preuzima li vodostaje s
// izvora i izdaje li prognozu za cijelu mrežu. goCOP ih pita samo ovdje.
// Razmjena ih pamti i javlja drugima u znanju granice samo za prikaz na
// Stanju razmjene (Odluke (30. 10. 2026.), 13).
//
// Paket uvozi samo peers, a peers ne uvozi njega.
package ulogecvora

import (
	"context"

	"gocop/internal/peers"
)

// Uloge su uloge jednog računala.
//
// PRIVREMENO: isti tip kao u razmjeni, dok razmjena ne bude znala samo
// oznake (N05, PR33).
type Uloge = peers.Uloge

// Oznake uloga kako se javljaju u znanju granice, ovim redom
const (
	OznakaIzdaje   = "izdaje"
	OznakaPreuzima = "preuzima"
)

// Poznate su oznake uloga koje goCOP zna, redom kojim idu u granicu
func Poznate() []string { return []string{OznakaIzdaje, OznakaPreuzima} }

// Izvor je ono što kaže trenutne uloge; pita se pri svakom pozivu, jer se
// uloga mijenja dok program radi
type Izvor interface{ TrenutneUloge() Uloge }

// Prijavi javlja razmjeni koje uloge goCOP zna. Zove se jednom pri
// pokretanju, prije Ucitaj.
//
// PRIVREMENO: zasad ne radi ništa, jer razmjena uloge još zna sama (PR33).
func Prijavi(*peers.Service) error { return nil }

// Ucitaj čita uloge iz baze u memoriju; postavljeno je false dok ih nitko
// nije zapisao (novo računalo ili baza od prije uloga)
func Ucitaj(ctx context.Context, s *peers.Service) (Uloge, bool, error) {
	return s.UcitajUloge(ctx)
}

// Postavi zapisuje uloge i odmah ih primjenjuje: sljedeći satni krug već
// radi po njima
func Postavi(ctx context.Context, s *peers.Service, u Uloge) error {
	return s.PostaviUloge(ctx, u)
}

// NaPromjenu postavlja što se radi kad se uloge promijene
func NaPromjenu(s *peers.Service, f func(Uloge)) { s.NaPromjenuUloga(f) }

// Trenutne vraća uloge iz memorije; prije učitavanja nijednu
func Trenutne(i Izvor) Uloge { return i.TrenutneUloge() }

// Izdaje javlja izdaje li računalo prognozu
func Izdaje(i Izvor) bool { return Trenutne(i).Izdaje }

// Preuzima javlja preuzima li računalo vodostaje s izvora
func Preuzima(i Izvor) bool { return Trenutne(i).Preuzima }
