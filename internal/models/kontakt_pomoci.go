package models

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
)

// KontaktPomoci je osoba kojoj se korisnici javljaju kad im treba pomoć.
// Upisuje je administrator na stranici Nazivi. Kad nije upisana, program
// pokazuje administratora iz registra djelatnika.
type KontaktPomoci struct {
	Ime     string `json:"ime,omitempty"`
	Telefon string `json:"telefon,omitempty"`
	Eposta  string `json:"eposta,omitempty"`
}

var (
	ErrKontaktBezImena = errors.New("Ništa nije spremljeno: u kontaktu za pomoć upiši ime osobe ili službe, ili isprazni sva tri polja.")
	ErrKontaktBezVeze  = errors.New("Ništa nije spremljeno: u kontaktu za pomoć uz ime upiši telefon ili e-poštu.")
	ErrKontaktTelefon  = errors.New("Ništa nije spremljeno: telefon za pomoć nije ispravan. Upiši samo jedan broj, npr. 031 123 456.")
	ErrKontaktEposta   = errors.New("Ništa nije spremljeno: e-pošta za pomoć nije ispravna. Upiši jednu adresu, npr. ime.prezime@primjer.hr.")
)

// reTelefonPomoci: jedan broj, sa ili bez pozivnog za državu; iz njega se
// slaže poveznica za poziv, pa kućni broj i drugi broj ne smiju biti u polju
var reTelefonPomoci = regexp.MustCompile(`^(\+|00)?[0-9][0-9 /().-]*$`)

// Upisan javlja je li administrator upisao kontakt
func (k KontaktPomoci) Upisan() bool { return k.Ime != "" }

// Uredi miče razmake s krajeva
func (k KontaktPomoci) Uredi() KontaktPomoci {
	return KontaktPomoci{Ime: strings.TrimSpace(k.Ime), Telefon: strings.TrimSpace(k.Telefon), Eposta: strings.TrimSpace(k.Eposta)}
}

// Provjeri javlja zašto se kontakt ne može spremiti. Prazan kontakt je u redu.
func (k KontaktPomoci) Provjeri() error {
	if k == (KontaktPomoci{}) {
		return nil
	}
	switch {
	case k.Ime == "":
		return ErrKontaktBezImena
	case k.Telefon == "" && k.Eposta == "":
		return ErrKontaktBezVeze
	case k.Telefon != "" && !telefonPomoci(k.Telefon):
		return ErrKontaktTelefon
	case k.Eposta != "" && !adresaPomoci(k.Eposta):
		return ErrKontaktEposta
	}
	return nil
}

func telefonPomoci(s string) bool {
	znamenki := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			znamenki++
		}
	}
	return reTelefonPomoci.MatchString(s) && znamenki >= 6 && znamenki <= 15
}

func adresaPomoci(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}
