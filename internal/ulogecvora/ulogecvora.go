// Package ulogecvora drži goCOP-ove uloge računala: preuzima li vodostaje s
// izvora i izdaje li prognozu za cijelu mrežu. goCOP ih pita samo ovdje.
// Razmjena ih pamti i javlja drugima u znanju granice samo za prikaz na
// Stanju razmjene (Odluke (30. 10. 2026.), 13).
//
// Paket uvozi samo peers, a peers ne uvozi njega.
package ulogecvora

import (
	"context"
	"slices"

	"gocop/internal/peers"
)

// Uloge su poslovi koje jedno računalo radi za cijelu mrežu. Vodostaje s
// vodostaji.voda.hr, mađarskih, austrijskih i ostalih izvora dovoljno je da
// preuzima jedan čvor: očitanja putuju razmjenom kao i sva druga. Prognozu
// izdaje jedan čvor, a izdanje stiže ostalima razmjenom; inače dva računala
// izdaju dvije malo različite prognoze za isti sat i stranice izvora dobivaju
// isti upit od svakog čvora. Uloge se mijenjaju samo na samom računalu.
type Uloge struct {
	Preuzima bool // preuzima vodostaje s izvora
	Izdaje   bool // izdaje prognozu: tuđe prognoze, kiša, izračun
}

// Oznake uloga kako se javljaju u znanju granice, ovim redom
const (
	OznakaIzdaje   = "izdaje"
	OznakaPreuzima = "preuzima"
)

// Poznate su oznake uloga koje goCOP zna, redom kojim idu u granicu
func Poznate() []string { return []string{OznakaIzdaje, OznakaPreuzima} }

// Oznake su uključene uloge kako se javljaju u znanju granice, redom
// Poznate; bez ijedne nil, pa granica ostaje bajt po bajt kakva je bila
func (u Uloge) Oznake() []string {
	var out []string
	if u.Izdaje {
		out = append(out, OznakaIzdaje)
	}
	if u.Preuzima {
		out = append(out, OznakaPreuzima)
	}
	return out
}

// izOznaka su uloge iz oznaka koje vrati razmjena
func izOznaka(oznake []string) Uloge {
	return Uloge{Izdaje: slices.Contains(oznake, OznakaIzdaje), Preuzima: slices.Contains(oznake, OznakaPreuzima)}
}

// Izvor je ono što kaže trenutne uloge (oznake); pita se pri svakom
// pozivu, jer se uloga mijenja dok program radi
type Izvor interface{ TrenutneUloge() []string }

// Prijavi javlja razmjeni koje uloge goCOP zna. Zove se jednom pri
// pokretanju, prije Ucitaj; bez toga računalo nema uloga.
func Prijavi(s *peers.Service) error { return s.PrijaviUloge(Poznate()) }

// Ucitaj čita uloge iz baze u memoriju; postavljeno je false dok ih nitko
// nije zapisao (novo računalo ili baza od prije uloga)
func Ucitaj(ctx context.Context, s *peers.Service) (Uloge, bool, error) {
	o, postavljeno, err := s.UcitajUloge(ctx)
	return izOznaka(o), postavljeno, err
}

// Postavi zapisuje uloge i odmah ih primjenjuje: sljedeći satni krug već
// radi po njima
func Postavi(ctx context.Context, s *peers.Service, u Uloge) error {
	return s.PostaviUloge(ctx, u.Oznake())
}

// NaPromjenu postavlja što se radi kad se uloge promijene
func NaPromjenu(s *peers.Service, f func(Uloge)) {
	s.NaPromjenuUloga(func(o []string) { f(izOznaka(o)) })
}

// Trenutne vraća uloge iz memorije; prije učitavanja nijednu
func Trenutne(i Izvor) Uloge { return izOznaka(i.TrenutneUloge()) }

// Izdaje javlja izdaje li računalo prognozu
func Izdaje(i Izvor) bool { return Trenutne(i).Izdaje }

// Preuzima javlja preuzima li računalo vodostaje s izvora
func Preuzima(i Izvor) bool { return Trenutne(i).Preuzima }
