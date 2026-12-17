package web

import (
	"testing"

	"gocop/internal/arhiva"
)

func TestCijeliUKvarRijecima(t *testing.T) {
	if s := cijeliUKvarRijecima(nil); s != "" {
		t.Errorf("bez nizova u kvaru: %q", s)
	}
	s := cijeliUKvarRijecima([]arhiva.NizUKvaru{{Letva: "proba", Izvor: "hv-uzivo", Velicina: "protok", Vrsta: "satni", Zapisa: 7}})
	if want := " Na letvi proba popis kvarova odvaja sve retke niza hv-uzivo · protok, pa je cijeli niz (7 zapisa) premješten među kvarove."; s != want {
		t.Errorf("rečenica:\n%q\nželim\n%q", s, want)
	}
}
