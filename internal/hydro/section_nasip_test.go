package hydro

import (
	"math"
	"strings"
	"testing"
)

// Zapis nasipa: raspon s oznakom rijeke, potoka, bujice ili kanala je uz vodu,
// raspon s „km”, „kmn”, „nkm” ili bez oznake je po nasipu, a duljina je u
// zagradi. Redoslijed dijelova nije bitan; što se ne da pročitati, preskače
// se. Stacionaže su izmišljene.
func TestParseEmbankmentData(t *testing.T) {
	uzVodu := func(vrsta string, od, do float64) EmbankmentData {
		return EmbankmentData{WaterKind: vrsta, WaterFrom: od, WaterTo: do, HasWater: true}
	}
	poNasipu := func(od, do float64) EmbankmentData { return EmbankmentData{EmbFrom: od, EmbTo: do, HasEmb: true} }
	oboje := EmbankmentData{WaterKind: StationingRiver, WaterFrom: 0.235, WaterTo: 0.855, HasWater: true,
		EmbFrom: 0, EmbTo: 0.62, HasEmb: true, LengthKm: 0.62}
	samoDuljina := func(km float64) EmbankmentData { return EmbankmentData{LengthKm: km} }
	prevelik := strings.Repeat("9", 400)

	for _, c := range []struct {
		zapis string
		zeli  EmbankmentData
	}{
		{"rkm 0+235 - 0+855; km 0+000 - 0+620; (0,620 km)", oboje},
		{"km 0+000 - 0+620; rkm 0+235 - 0+855; (0,620 km)", oboje},
		{"(0,620 km); RKM 0+235–0+855 ;  0+000 — 0+620", oboje},

		{"pkm 1+000 – 2+500", uzVodu(StationingStream, 1, 2.5)},
		{"bkm 0+050 - 0+950", uzVodu(StationingTorrent, 0.05, 0.95)},
		{"kkm 5+292 — 7+000", uzVodu(StationingCanal, 5.292, 7)},
		// raspon uz vodu ostaje redom kojim je upisan, i kad ide nizvodno
		{"rkm 14+500 - 12+250", uzVodu(StationingRiver, 14.5, 12.25)},

		{"nkm 0+000 - 1+200", poNasipu(0, 1.2)},
		{"kmn 0+100 - 0+900", poNasipu(0.1, 0.9)},
		{"km 2+000 - 3+400", poNasipu(2, 3.4)},
		{"0+000 - 3+400", poNasipu(0, 3.4)},
		{"nasip uz Primjericu, 0+000-3+400", poNasipu(0, 3.4)},

		// treći raspon se ne čita
		{"rkm 1+000 - 2+000; km 0+000 - 1+000; km 5+000 - 6+000",
			EmbankmentData{WaterKind: StationingRiver, WaterFrom: 1, WaterTo: 2, HasWater: true, EmbFrom: 0, EmbTo: 1, HasEmb: true}},
		// duljina može stajati u istom dijelu kao raspon
		{"kkm 3+000 - 4+000 (1,000 km)",
			EmbankmentData{WaterKind: StationingCanal, WaterFrom: 3, WaterTo: 4, HasWater: true, LengthKm: 1}},

		{"(12,5 km)", samoDuljina(12.5)},
		{"( 1.250,5 km )", samoDuljina(1250.5)},
		{"(., km)", EmbankmentData{}},
		{"(12,5 m)", EmbankmentData{}},

		{"", EmbankmentData{}},
		{"nasip uz Primjericu", EmbankmentData{}},
		{"rkm 3+000", EmbankmentData{}},
		{"rkm 3,000 - 4,000", EmbankmentData{}},
		// broj koji ne stane u zapis preskače se, a sljedeći raspon se čita
		{"rkm " + prevelik + "+000 - 1+000; km 0+000 - 0+500", poNasipu(0, 0.5)},
		{"rkm 1+000 - " + prevelik + "+000; km 0+000 - 0+500", poNasipu(0, 0.5)},
	} {
		dobio := ParseEmbankmentData(c.zapis)
		opis := c.zapis
		if len(opis) > 60 {
			opis = opis[:60] + "…"
		}
		if dobio.WaterKind != c.zeli.WaterKind || dobio.HasWater != c.zeli.HasWater || dobio.HasEmb != c.zeli.HasEmb ||
			!blizu(dobio.WaterFrom, c.zeli.WaterFrom) || !blizu(dobio.WaterTo, c.zeli.WaterTo) ||
			!blizu(dobio.EmbFrom, c.zeli.EmbFrom) || !blizu(dobio.EmbTo, c.zeli.EmbTo) || !blizu(dobio.LengthKm, c.zeli.LengthKm) {
			t.Errorf("%q: %+v, želi %+v", opis, dobio, c.zeli)
		}
	}
}

// blizu uspoređuje kilometre na milimetar, da zbroj kilometara i metara ne
// ovisi o zadnjoj znamenci računala.
func blizu(a, b float64) bool { return math.Abs(a-b) < 1e-6 }
