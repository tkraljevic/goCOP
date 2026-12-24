package models

import (
	"errors"
	"testing"
)

func TestKontaktPomociProvjera(t *testing.T) {
	for _, s := range []struct {
		opis    string
		kontakt KontaktPomoci
		zeli    error
	}{
		{"prazan", KontaktPomoci{}, nil},
		{"telefon", KontaktPomoci{Ime: "Pero Perić", Telefon: "031/123-456"}, nil},
		{"pozivni za državu", KontaktPomoci{Ime: "Pero Perić", Telefon: "+385 (31) 123 456"}, nil},
		{"e-pošta", KontaktPomoci{Ime: "Služba za pomoć", Eposta: "pomoc@primjer.test"}, nil},
		{"bez imena", KontaktPomoci{Telefon: "031 123 456"}, ErrKontaktBezImena},
		{"samo ime", KontaktPomoci{Ime: "Pero Perić"}, ErrKontaktBezVeze},
		{"dva broja", KontaktPomoci{Ime: "Pero Perić", Telefon: "031 123 456, 098 765 4321"}, ErrKontaktTelefon},
		{"kućni broj", KontaktPomoci{Ime: "Pero Perić", Telefon: "031 123 456 kućni 12"}, ErrKontaktTelefon},
		{"dva broja bez zareza", KontaktPomoci{Ime: "Pero Perić", Telefon: "031 123 456 / 098 765 4321"}, ErrKontaktTelefon},
		{"prekratak", KontaktPomoci{Ime: "Pero Perić", Telefon: "112"}, ErrKontaktTelefon},
		{"kriva adresa", KontaktPomoci{Ime: "Pero Perić", Eposta: "pero.peric"}, ErrKontaktEposta},
		{"adresa s imenom", KontaktPomoci{Ime: "Pero Perić", Eposta: "Pero <pero@primjer.test>"}, ErrKontaktEposta},
	} {
		if err := s.kontakt.Provjeri(); !errors.Is(err, s.zeli) {
			t.Errorf("%s: %v, treba %v", s.opis, err, s.zeli)
		}
	}
	if k := (KontaktPomoci{Ime: " Pero Perić ", Telefon: " 031 123 456", Eposta: "a@primjer.test "}).Uredi(); k != (KontaktPomoci{Ime: "Pero Perić", Telefon: "031 123 456", Eposta: "a@primjer.test"}) || !k.Upisan() {
		t.Errorf("uređen kontakt: %+v", k)
	}
	if (KontaktPomoci{}).Upisan() {
		t.Error("prazan kontakt vrijedi kao upisan")
	}
}
