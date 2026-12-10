package hydro

import (
	"math"
	"testing"
)

func TestRijecniKm(t *testing.T) {
	if _, ok := RijecniKm("nkm 19,55"); ok {
		t.Error("nkm kanala nije riječni kilometar")
	}
	if _, ok := RijecniKm(""); ok {
		t.Error("prazna stacionaža")
	}
	if km, ok := RijecniKm("RKM 12+300"); !ok || math.Abs(km-12.3) > 1e-9 {
		t.Errorf("rkm: %v %v", km, ok)
	}
}
