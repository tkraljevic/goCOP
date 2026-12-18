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
	// Kvar koji je završio piše se s krajem; kvar koji je počeo nakon rupe nije njezin.
	zavrsena := Upozorenje{Letva: "srednja", Zadnje: sada - 30, Sljedece: sada - 10}
	if od := kvarOdUlaza([]KvarMjerila{kvarUlazaProbe("srednja", sada-29, true)}, zavrsena); od != sada-29 {
		t.Errorf("završen kvar: od %d", od)
	}
	if od := kvarOdUlaza([]KvarMjerila{kvarUlazaProbe("srednja", sada-5, true)}, zavrsena); od != 0 {
		t.Errorf("kvar nakon rupe: od %d", od)
	}
}
