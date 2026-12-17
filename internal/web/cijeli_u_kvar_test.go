package web

import (
	"testing"

	"gocop/internal/arhiva"
)

func TestCijeliUKvarRijecima(t *testing.T) {
	if s := CijeliUKvarRijecima(nil); s != "" {
		t.Errorf("bez nizova u kvaru: %q", s)
	}
	s := CijeliUKvarRijecima([]arhiva.NizUKvaru{
		{Letva: "proba", Izvor: "hv-uzivo", Velicina: "protok", Vrsta: "satni", Zapisa: 7},
		{Letva: "proba", Izvor: "cop", Velicina: "vodostaj", Vrsta: "jutarnji", Zapisa: 21},
	})
	want := " Na letvi proba popis kvarova odvaja sve retke niza hv-uzivo · protok · satni, pa je cijeli niz (7 zapisa) premješten među kvarove." +
		" Na letvi proba popis kvarova odvaja sve retke niza cop · vodostaj · jutarnji, pa je cijeli niz (21 zapis) premješten među kvarove."
	if s != want {
		t.Errorf("rečenica:\n%q\nželim\n%q", s, want)
	}
}
