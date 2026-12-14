package prognoza

import (
	"testing"
	"time"
)

// Razlika obala za Letvicu je isti račun kao popuna s druge obale: medijan
// na zajedničkim satima zadnjih ObalaSati sati, uz rasap i prvi i zadnji
// sat; s premalo sati nema razlike. Brojevi su izmišljeni.
func TestRazlikaNaSatima(t *testing.T) {
	letva, druga := map[int64]float64{}, map[int64]float64{}
	for h := int64(1000); h < 1030; h++ {
		letva[h], druga[h] = 200, 180
	}
	letva[1029], letva[1028] = 204, 196                       // odstupanja oko medijana
	letva[1000-ObalaSati-5], druga[1000-ObalaSati-5] = 0, 900 // prestaro, ne ulazi
	letva[1100] = 210                                         // zadnji sat letve, bez druge
	r := RazlikaNaSatima(letva, druga)
	if !r.Ima || r.Pomak != 20 || r.Sati != 30 || r.Od != 1000 || r.Do != 1029 || r.Rasap < 1 || r.Rasap > 1.1 {
		t.Errorf("razlika %+v", r)
	}
	if r := RazlikaNaSatima(map[int64]float64{1: 5}, map[int64]float64{1: 3}); r.Ima || r.Sati != 1 || r.Pomak != 0 {
		t.Errorf("premalo sati: %+v", r)
	}
	// neparan broj različitih razlika: medijan je srednja, ne prosjek
	n, m := map[int64]float64{}, map[int64]float64{}
	for h := int64(0); h < 25; h++ {
		n[h], m[h] = float64(h), 0
	}
	n[24] = 100
	if r := RazlikaNaSatima(n, m); r.Pomak != 12 || r.Sati != 25 {
		t.Errorf("neparan broj sati: %+v", r)
	}
	// paran broj sati: medijan je sredina dviju srednjih razlika
	a, b := map[int64]float64{}, map[int64]float64{}
	for h := int64(0); h < 24; h++ {
		a[h], b[h] = float64(10+h%2), 0
	}
	if r := RazlikaNaSatima(a, b); r.Pomak != 11 { // 10,5 zaokruženo
		t.Errorf("paran broj sati: %+v", r)
	}
}

// Očitanja idu na pune sate kao u računu prognoze: 7:20 je 7 h, a 7:40 je 8 h
func TestSatiVodostaja(t *testing.T) {
	sedam := time.Date(2026, 3, 10, 7, 0, 0, 0, time.UTC)
	s := SatiVodostaja([]VodostajUSatu{{Kad: sedam.Add(20 * time.Minute), Cm: 5}, {Kad: sedam.Add(100 * time.Minute), Cm: 9}})
	if s[sedam.Unix()/3600] != 5 || s[sedam.Unix()/3600+2] != 9 || len(s) != 2 {
		t.Errorf("sati %v", s)
	}
}
