package models

import (
	"math"
	"testing"
)

func TestKotaNuleTrst(t *testing.T) {
	trst, balt := 90.25, 95.5
	for _, s := range []struct {
		ime  string
		st   Station
		kota float64
		ok   bool
	}{
		{"akumulacija", Station{Code: "gvb-izmisljena"}, 0, true},
		{"Trst", Station{ZeroDatum: &trst, ZeroDatumBaltic: &balt, ZeroDatumBalticSystem: "mBf"}, trst, true},
		{"baltički mBf", Station{ZeroDatumBaltic: &balt, ZeroDatumBalticSystem: "mBf"}, balt + BaltikUTrst, true},
		{"baltički drugi sustav", Station{ZeroDatumBaltic: &balt, ZeroDatumBalticSystem: "Kronštat"}, 0, false},
		{"samo nova kota", Station{ZeroDatumNew: &trst}, 0, false},
	} {
		kota, ok := s.st.KotaNuleTrst()
		if ok != s.ok || math.Abs(kota-s.kota) > 1e-9 {
			t.Errorf("%s: %v %v", s.ime, kota, ok)
		}
	}
	if (Station{Code: "p-letva"}).JeAkumulacija() || !(Station{Code: "gvb-x"}).JeAkumulacija() {
		t.Error("akumulacija po šifri")
	}
}
