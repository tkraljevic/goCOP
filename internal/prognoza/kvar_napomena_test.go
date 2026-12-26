package prognoza

import (
	"testing"
	"time"

	"gocop/internal/plato"
)

// kvarUlazaProbe je kvar mjernog uređaja od sata od; prognoza ga ne uzima kad
// ga susjed potvrdi.
func kvarUlazaProbe(letva string, od int64, potvrden bool) KvarMjerila {
	k := KvarMjerila{Letva: letva, Kvar: plato.Kvar{Vrsta: plato.Zaglavljen, Od: time.Unix(od*3600, 0), Traje: true}}
	if potvrden {
		k.Susjed = &plato.Pomak{Letva: "gornja", Cm: 40}
	}
	return k
}

// Karika bez mjerenja jer prognoza njezin kvar ne uzima: upozorenje nosi
// sat od kojega je mjerni uređaj u kvaru.
func TestKarikaUKvaru(t *testing.T) {
	postavi(t, &DnevniCiljevi, nil)
	sada := int64(500000)
	nizovi := nizoviDo(map[string]int64{"gornja": sada, "srednja": sada - 7, "donja": sada, "cetvrta": sada})
	ulaz := func(kvarovi ...KvarMjerila) Upozorenje {
		for _, u := range Upozori(&Ishod{Sada: sada, Kvarovi: kvarovi}, lanacUpozorenja(), nizovi, nil) {
			if u.Vrsta == VrstaUlaz {
				return u
			}
		}
		t.Fatal("nema upozorenja za kariku")
		return Upozorenje{}
	}
	if u := ulaz(kvarUlazaProbe("srednja", sada-4, true), kvarUlazaProbe("srednja", sada-6, true)); u.Letva != "srednja" || u.KvarOd != sada-6 {
		t.Errorf("karika u kvaru: %+v", u)
	}
	for ime, k := range map[string]KvarMjerila{
		"susjed ne potvrđuje":    kvarUlazaProbe("srednja", sada-6, false),
		"prije zadnjeg mjerenja": kvarUlazaProbe("srednja", sada-9, true),
		"kvar druge letve":       kvarUlazaProbe("donja", sada-6, true),
	} {
		if u := ulaz(k); u.KvarOd != 0 {
			t.Errorf("%s: %+v", ime, u)
		}
	}
}

// Kraj kvara dolazi iz samog kvara, a ne iz prvog sata iza rupe: taj može
// dati druga obala dok kvar traje. Kvar se veže uz rupu samo kad je počeo
// odmah iza zadnjeg mjerenja.
func TestKvarUlazaOdDo(t *testing.T) {
	sada := int64(500000)
	zavrsio := func(od, do int64) KvarMjerila {
		k := kvarUlazaProbe("srednja", od, true)
		k.Do, k.Traje = time.Unix(do*3600, 0), false
		return k
	}
	barem := kvarUlazaProbe("srednja", sada-2000, true)
	barem.BaremOd = true
	// zadnje mjerenje prije rupe je ručno, upisano usred kvara
	dalje := kvarUlazaProbe("srednja", sada-36, true)
	dalje.Do = time.Unix(sada*3600, 0)
	rupa := Upozorenje{Letva: "srednja", Zadnje: sada - 30, Sljedece: sada - 10}
	for ime, c := range map[string]struct {
		u       Upozorenje
		k       []KvarMjerila
		od, do  int64
		baremOd bool
	}{
		"kvar završio":          {rupa, []KvarMjerila{zavrsio(sada-29, sada-12)}, sada - 29, sada - 12, false},
		"kvar traje uz sat iza": {rupa, []KvarMjerila{kvarUlazaProbe("srednja", sada-29, true)}, sada - 29, 0, false},
		"jedan od dva traje":    {rupa, []KvarMjerila{zavrsio(sada-29, sada-20), kvarUlazaProbe("srednja", sada-26, true)}, sada - 29, 0, false},
		"oba završila":          {rupa, []KvarMjerila{zavrsio(sada-26, sada-14), zavrsio(sada-29, sada-20)}, sada - 29, sada - 14, false},
		"kvar nakon rupe":       {rupa, []KvarMjerila{kvarUlazaProbe("srednja", sada-5, true)}, 0, 0, false},
		"šutnja prije kvara":    {rupa, []KvarMjerila{kvarUlazaProbe("srednja", sada-30+RekonstrukcijaOd+1, true)}, 0, 0, false},
		"kratka šutnja":         {rupa, []KvarMjerila{kvarUlazaProbe("srednja", sada-30+RekonstrukcijaOd, true)}, sada - 30 + RekonstrukcijaOd, 0, false},
		"ručno usred kvara":     {rupa, []KvarMjerila{dalje}, sada - 36, 0, false},
		"kvar završio s ručnim": {rupa, []KvarMjerila{zavrsio(sada-36, sada-30)}, 0, 0, false},
		"bez mjerenja u nizu":   {Upozorenje{Letva: "srednja"}, []KvarMjerila{barem}, sada - 2000, 0, true},
	} {
		u := c.u
		u.dodajKvar(c.k)
		if u.KvarOd != c.od || u.KvarDo != c.do || u.KvarBaremOd != c.baremOd {
			t.Errorf("%s: od %d do %d barem %v, želim %d, %d, %v", ime, u.KvarOd, u.KvarDo, u.KvarBaremOd, c.od, c.do, c.baremOd)
		}
	}
}
