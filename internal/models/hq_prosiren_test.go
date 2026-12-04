package models

import (
	"math"
	"testing"
)

// Krivulja se smije produljiti do 20 cm preko krajeva odsječaka, uz oznaku
// da je vodostaj izvan umjerenog raspona; dalje od toga protoka nema.
func TestProtokProsirenIdeMaloPrekoRubaKrivulje(t *testing.T) {
	k := HQKrivulja{Odsjecci: []HQOdsjecak{
		{OdCm: -160, DoCm: 300, Oblik: OblikPolinom, P1: 0.6, P2: 498.2, P3: 1187.3},
		{OdCm: 300, DoCm: 560, Oblik: OblikPolinom, P1: 58.4, P2: 176.9, P3: 1631},
		{OdCm: 560, DoCm: 800, Oblik: OblikPolinom, P1: 204.7, P2: -1318.5, P3: 5417.2},
	}}
	slucajevi := []struct {
		cm      int
		q       float64
		izvan   bool
		ok      bool
		opisano string
	}{
		{-160, 392, false, true, "donji rub, unutar"},
		{-163, 377, true, true, "3 cm ispod ruba"},
		{-180, 292, true, true, "20 cm ispod ruba, još ide"},
		{-181, 0, false, false, "21 cm ispod ruba, ne ide"},
		{810, 8168, true, true, "10 cm iznad vrha"},
		{821, 0, false, false, "21 cm iznad vrha, ne ide"},
	}
	for _, s := range slucajevi {
		q, izvan, ok := k.ProtokProsiren(s.cm)
		if ok != s.ok || izvan != s.izvan || (ok && math.Abs(q-s.q) > 1) {
			t.Errorf("%s (%d cm): q=%.0f izvan=%v ok=%v, očekivano q≈%.0f izvan=%v ok=%v", s.opisano, s.cm, q, izvan, ok, s.q, s.izvan, s.ok)
		}
	}
	// strogi Protok ostaje strog: pragovi i izvješća ne produljuju krivulju
	if _, ok := k.Protok(-163); ok {
		t.Error("Protok ne smije ići izvan raspona")
	}
}

// Potencija nosi zbrojni član. Bez njega protok pri malom vodostaju pada
// prema nuli, a rijeka teče i tada. Na izmišljenoj krivulji ispod pri nuli
// centimetara teče 124 m³/s, od čega gotovo 119 dolazi upravo iz pomaka.
//
// Da su koeficijenti na mjestu, vidi se po tome što se dva susjedna odsječka
// na granici spajaju: potencija odozdo i polinom odozgo moraju na 120 cm dati
// isti protok. Zamijene li se eksponent i pomak, ovo se razilazi.
func TestPotencijaIPolinomSeSpajajuNaGranici(t *testing.T) {
	// izmišljena krivulja istog oblika kakav DHMZ piše za Dravu
	pot := HQOdsjecak{OdCm: 0, DoCm: 120, Oblik: OblikPotencija,
		P1: 64.52, P2: 2.318, P3: 0.35, P4: 118.6}
	pol := HQOdsjecak{OdCm: 120, DoCm: 200, Oblik: OblikPolinom,
		P1: 0, P2: 301.85, P3: -65.43}

	a, ok := pot.Protok(120)
	if !ok {
		t.Fatal("potencija ne daje protok na 120 cm")
	}
	b, ok := pol.Protok(120)
	if !ok {
		t.Fatal("polinom ne daje protok na 120 cm")
	}
	if razlika := a - b; razlika > 1 || razlika < -1 {
		t.Errorf("na granici se odsječci razilaze: potencija %.1f, polinom %.1f — %.1f m³/s razlike", a, b, razlika)
	}

	// Pri nuli centimetara pomak drži gotovo sav protok; bez njega bi ostalo
	// nešto više od pet kubika umjesto sto dvadeset četiri.
	q, _ := pot.Protok(0)
	if q < 120 || q > 128 {
		t.Errorf("pri 0 cm dobiveno %.1f m³/s, očekivano oko 124 — je li p4 izgubljen?", q)
	}
	bez := HQOdsjecak{OdCm: 0, DoCm: 120, Oblik: OblikPotencija,
		P1: 64.52, P2: 2.318, P3: 0.35}
	if q2, _ := bez.Protok(0); q2 > 20 {
		t.Errorf("bez pomaka očekivano ispod 20 m³/s, dobiveno %.1f — test ne mjeri ono što misli", q2)
	}
}

// Rubni odsječak se produljuje samo dok s vodostajem raste. Parabola zna imati
// tjeme malo preko ruba odsječka; iza tjemena protok opet raste, pa bi
// produljena krivulja pri padu vode davala sve veći protok.
func TestProtokProsirenStajeNaTjemenu(t *testing.T) {
	tjemeDolje := HQKrivulja{Odsjecci: []HQOdsjecak{ // tjeme na −5 cm
		{OdCm: 0, DoCm: 100, Oblik: OblikPolinom, P1: 10, P2: 1, P3: 0.5},
	}}
	tjemeGore := HQKrivulja{Odsjecci: []HQOdsjecak{ // tjeme na 105 cm
		{OdCm: 0, DoCm: 100, Oblik: OblikPolinom, P1: -10, P2: 21, P3: 1},
	}}
	slucajevi := []struct {
		opisano string
		k       HQKrivulja
		cm      int
		ok      bool
	}{
		{"na tjemenu ispod ruba", tjemeDolje, -5, true},
		{"centimetar ispod tjemena", tjemeDolje, -6, false},
		{"20 cm ispod ruba, iza tjemena", tjemeDolje, -20, false},
		{"na tjemenu iznad vrha", tjemeGore, 105, true},
		{"centimetar iznad tjemena", tjemeGore, 106, false},
	}
	for _, s := range slucajevi {
		if _, izvan, ok := s.k.ProtokProsiren(s.cm); ok != s.ok || (ok && !izvan) {
			t.Errorf("%s (%d cm): izvan=%v ok=%v, očekivano ok=%v", s.opisano, s.cm, izvan, ok, s.ok)
		}
	}

	// Gdje god produljena krivulja daje protok, on raste s vodostajem.
	for _, k := range []HQKrivulja{tjemeDolje, tjemeGore} {
		prije := math.Inf(-1)
		for cm := -ProsirenjeKrivuljeCm; cm <= 100+ProsirenjeKrivuljeCm; cm++ {
			q, _, ok := k.ProtokProsiren(cm)
			if !ok {
				continue
			}
			if q <= prije {
				t.Fatalf("na %d cm protok pada s %.4f na %.4f", cm, prije, q)
			}
			prije = q
		}
	}
}

// Krajevi produljenja su točno ondje gdje ProtokProsiren prestaje davati
// protok: na kraju ga još daje, centimetar dalje više ne.
func TestRasponProduljenja(t *testing.T) {
	slucajevi := []struct {
		opisano     string
		k           HQKrivulja
		dolje, gore int
	}{
		{"pravac, puno produljenje", HQKrivulja{Odsjecci: []HQOdsjecak{
			{OdCm: 0, DoCm: 100, Oblik: OblikPolinom, P2: 100, P3: 50},
		}}, -20, 120},
		{"tjeme ispod ruba", HQKrivulja{Odsjecci: []HQOdsjecak{
			{OdCm: 0, DoCm: 100, Oblik: OblikPolinom, P1: 10, P2: 1, P3: 0.5},
		}}, -5, 120},
		{"tjeme iznad vrha, dolje protok pada ispod nule", HQKrivulja{Odsjecci: []HQOdsjecak{
			{OdCm: 0, DoCm: 100, Oblik: OblikPolinom, P1: -10, P2: 21, P3: 1},
		}}, -4, 105},
	}
	for _, s := range slucajevi {
		dolje, gore, ok := s.k.RasponProduljenja()
		if !ok || dolje != s.dolje || gore != s.gore {
			t.Errorf("%s: %d do %d (ok %v), očekivano %d do %d", s.opisano, dolje, gore, ok, s.dolje, s.gore)
			continue
		}
		for _, x := range []struct {
			cm int
			ok bool
		}{{dolje, true}, {dolje - 1, false}, {gore, true}, {gore + 1, false}} {
			if _, _, ok := s.k.ProtokProsiren(x.cm); ok != x.ok {
				t.Errorf("%s: protok na %d cm ok=%v, očekivano %v", s.opisano, x.cm, ok, x.ok)
			}
		}
	}
	if _, _, ok := (HQKrivulja{}).RasponProduljenja(); ok {
		t.Error("krivulja bez odsječaka ima raspon produljenja")
	}
}

// Protok 0 uz vodostaj nije pravi kad krivulja ondje daje protok. Krivulja
// velike rijeke na 0 cm daje 158 m³/s, pa ni 50 cm ispod nje rijeka ne stoji;
// potoku čija krivulja na dnu dolazi do nule, nula ispod nje može biti prava.
func TestNulaNijeProtok(t *testing.T) {
	rijeka := HQKrivulja{Odsjecci: []HQOdsjecak{
		{OdCm: 0, DoCm: 370, Oblik: OblikPolinom, P1: 9.87, P2: 213.4, P3: 158.2},
	}}
	potok := HQKrivulja{Odsjecci: []HQOdsjecak{
		{OdCm: 0, DoCm: 300, Oblik: OblikPolinom, P2: 100},
	}}
	for _, s := range []struct {
		opisano string
		k       HQKrivulja
		cm      int
		want    bool
	}{
		{"rijeka u rasponu", rijeka, 100, true},
		{"rijeka malo ispod", rijeka, -3, true},
		{"rijeka daleko ispod", rijeka, -50, true},
		{"potok na dnu", potok, 0, false},
		{"potok ispod dna", potok, -10, false},
		{"potok u rasponu", potok, 50, true},
		{"krivulja bez odsječaka", HQKrivulja{}, 50, false},
	} {
		if got := s.k.NulaNijeProtok(s.cm); got != s.want {
			t.Errorf("%s (%d cm): %v, očekivano %v", s.opisano, s.cm, got, s.want)
		}
	}
}
