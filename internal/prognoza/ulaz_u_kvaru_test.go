package prognoza

import (
	"testing"
	"time"

	"gocop/internal/plato"
)

// Letva s kvarom mjerila u zadnja 24 h nije ulaz drugoj letvi (Odluke
// (7. 12. 2026.)), kao Siga 5. 12. 2026. za Petreš: letva nizvodno prelazi
// na rezervu, a bez nje drži svoje zadnje mjerenje ili ostaje bez prognoze,
// uvijek uz napomenu. Kvar stariji od 24 h i kvar koji vrh drži
// (izbačen i traje) ne smetaju.
func TestUlazUKvaru(t *testing.T) {
	pojas := func(letva string, inacica int, ulazi ...string) []Pojas {
		var u []Ulaz
		for _, x := range ulazi {
			u = append(u, Ulaz{Letva: x, Velicina: "vodostaj", Nagib: 1})
		}
		return []Pojas{{Letva: letva, Velicina: "vodostaj", Od: -1000, Do: 1000, Ulazi: u, Inacica: inacica, R: 0.9, Rasap: 5}}
	}
	niz := func(do int64) Niz { return ravanNiz(do-200, do, 100, 0) }
	iz := func(l string) Izvor { return Izvor{l, "vodostaj"} }
	sat := func(h int64) time.Time { return time.Unix(h*3600, 0) }
	kvar := func(od, do int64, traje bool, susjed *plato.Pomak) []KvarMjerila {
		return []KvarMjerila{{Letva: "siga", Kvar: plato.Kvar{Vrsta: plato.Odskocio, Od: sat(od), Do: sat(do), Traje: traje, Susjed: susjed}}}
	}
	potvrda := &plato.Pomak{Letva: "bezdan", Cm: 2}
	sviSvjezi := map[Izvor]Niz{iz("bezdan"): niz(1000), iz("siga"): niz(1000), iz("batina"): niz(1000), iz("petres"): niz(1000)}
	sRezervom := map[string][][]Pojas{"petres": {pojas("petres", 0, "siga"), pojas("petres", 1, "batina")}}

	// Kvar završio prije 8 h: Petreš prelazi na Batinu i kaže zašto.
	odabrano, izbor := odaberiInacice(sRezervom, sviSvjezi, 0, nil, kvar(983, 992, false, potvrda))
	if odabrano["petres"][0].Inacica != 1 ||
		izbor["petres"].Opis != "rezerva: batina umjesto siga; siga: kvar mjernog uređaja do "+satOpisa(992)+", ne ulazi u račun drugih letvi" {
		t.Errorf("Petreš uz Sigu u kvaru: %+v", izbor["petres"])
	}
	// Kvar koji traje i nije potvrđen (vrijednosti ostaju u Siginu računu)
	// također isključuje Sigu, a opis kaže od kada.
	_, izbor = odaberiInacice(sRezervom, sviSvjezi, 0, nil, kvar(995, 1000, true, nil))
	if izbor["petres"].Inacica != 1 || izbor["petres"].Opis != "rezerva: batina umjesto siga; siga: kvar mjernog uređaja od "+satOpisa(995)+
		", ne ulazi u račun drugih letvi" {
		t.Errorf("kvar koji traje: %+v", izbor["petres"])
	}
	// Kvar stariji od 24 h i kvar koji vrh drži ne smetaju.
	for ime, k := range map[string][]KvarMjerila{"stari": kvar(900, 975, false, potvrda), "drži ga vrh": kvar(990, 1000, true, potvrda)} {
		if odabrano, izbor := odaberiInacice(sRezervom, sviSvjezi, 0, map[string]bool{"siga": true}, k); odabrano["petres"][0].Inacica != 0 || len(izbor) != 0 {
			t.Errorf("%s: %+v", ime, izbor)
		}
	}

	// Bez rezerve: svjež Petreš drži svoje zadnje mjerenje.
	bezRezerve := map[string][][]Pojas{"petres": {pojas("petres", 0, "siga")}}
	odabrano, izbor = odaberiInacice(bezRezerve, sviSvjezi, 0, nil, kvar(983, 992, false, nil))
	if _, ima := odabrano["petres"]; ima || izbor["petres"].Inacica != -1 ||
		izbor["petres"].Opis != "bez svježeg ulaza (siga): drži se zadnje mjerenje; siga: kvar mjernog uređaja do "+satOpisa(992)+
			", ne ulazi u račun drugih letvi" {
		t.Errorf("Petreš bez rezerve: %+v", izbor["petres"])
	}
	// Ni Petreš nije svjež: nema prognoze, a ne čeka Sigu.
	stari := map[Izvor]Niz{iz("siga"): niz(1000), iz("petres"): niz(995)}
	odabrano, izbor = odaberiInacice(bezRezerve, stari, 0, nil, kvar(983, 992, false, nil))
	if _, ima := odabrano["petres"]; ima || izbor["petres"].Opis != "bez ispravnog ulaza (siga) ni svježeg mjerenja na letvi: nema prognoze u ovom izdanju; siga: kvar mjernog uređaja do "+
		satOpisa(992)+", ne ulazi u račun drugih letvi" {
		t.Errorf("Petreš bez ičega: %+v", izbor["petres"])
	}
	// Od dva kvara iste letve vrijedi kasniji.
	dva := append(kvar(983, 992, false, nil), kvar(970, 985, false, nil)...)
	if k := ulaziUKvaru(dva, 1000)["siga"]; !k.Do.Equal(sat(992)) {
		t.Errorf("kasniji kvar: %+v", k)
	}
}

// Dio kvara prije ručne oznake i oznaka koja ga nastavlja (operater je
// označio kvar prije nego ga je program prepoznao, ili je oznaku zatvorio
// prerano, a kvar ide dalje) jedan su kvar: dok traje i svi mu se sati
// izbacuju, Petreš ostaje na glavnoj inačici; kad mu prognoza uzima dio
// sati, Siga nije ulaz, a opis kaže od kada je kvar počeo. Kvar odvojen od
// oznake više od sata ostaje zaseban.
func TestUlazUKvaruSOznakom(t *testing.T) {
	pojas := func(inacica int, ulaz string) Pojas {
		return Pojas{Letva: "petres", Velicina: "vodostaj", Od: -1000, Do: 1000, Ulazi: []Ulaz{{Letva: ulaz, Velicina: "vodostaj", Nagib: 1}},
			Inacica: inacica, R: 0.9, Rasap: 5}
	}
	sRezervom := map[string][][]Pojas{"petres": {{pojas(0, "siga")}, {pojas(1, "batina")}}}
	iz := func(l string) Izvor { return Izvor{l, "vodostaj"} }
	sviSvjezi := map[Izvor]Niz{iz("siga"): ravanNiz(800, 1000, 100, 0), iz("batina"): ravanNiz(800, 1000, 100, 0), iz("petres"): ravanNiz(800, 1000, 100, 0)}
	sat := func(h int64) time.Time { return time.Unix(h*3600, 0) }
	potvrda := &plato.Pomak{Letva: "bezdan", Cm: 2}
	dio := func(od, do int64, traje bool, susjed *plato.Pomak) KvarMjerila {
		return KvarMjerila{Letva: "siga", Kvar: plato.Kvar{Vrsta: plato.Zaglavljen, Od: sat(od), Do: sat(do), Traje: traje, Susjed: susjed}}
	}
	oznaka := func(od, do int64, traje bool) KvarMjerila {
		k := dio(od, do, traje, nil)
		k.Oznaka = &plato.Oznaka{ID: "o", Od: sat(od)}
		return k
	}
	iza := dio(995, 1000, true, potvrda)
	iza.Izvorni = sat(990)
	// „Uređaj opet radi” u 10:20 prerano, pa nova oznaka od 10 h: otvorena
	// oznaka bez novih točaka završava prije zatvorene.
	prerano := oznaka(990, 1000, false)
	prerano.Do = sat(1000).Add(20 * time.Minute)
	vrh := map[string]bool{"siga": true}
	for ime, k := range map[string][]KvarMjerila{
		"potvrđen dio prije otvorene oznake":        {dio(990, 993, false, potvrda), oznaka(994, 1000, true)},
		"potvrđen kvar iza prerano zatvorene":       {oznaka(990, 994, false), iza},
		"uz to i kvar koji je završio prije 2 dana": {dio(900, 950, false, nil), dio(990, 993, false, potvrda), oznaka(994, 1000, true)},
		"nova oznaka u satu prerano zatvorene":      {prerano, oznaka(1000, 1000, true)},
	} {
		if odabrano, izbor := odaberiInacice(sRezervom, sviSvjezi, 0, vrh, k); odabrano["petres"][0].Inacica != 0 || len(izbor) != 0 {
			t.Errorf("%s: %+v", ime, izbor)
		}
	}
	_, izbor := odaberiInacice(sRezervom, sviSvjezi, 0, vrh, []KvarMjerila{dio(990, 993, false, nil), oznaka(994, 1000, true)})
	if izbor["petres"].Inacica != 1 || izbor["petres"].Opis != "rezerva: batina umjesto siga; siga: kvar mjernog uređaja od "+satOpisa(990)+
		", ne ulazi u račun drugih letvi" {
		t.Errorf("nepotvrđen dio prije otvorene oznake: %+v", izbor["petres"])
	}
	_, izbor = odaberiInacice(sRezervom, sviSvjezi, 0, vrh, []KvarMjerila{dio(980, 985, false, potvrda), oznaka(990, 1000, true)})
	if izbor["petres"].Inacica != 1 || izbor["petres"].Opis != "rezerva: batina umjesto siga; siga: kvar mjernog uređaja do "+satOpisa(985)+
		", ne ulazi u račun drugih letvi" {
		t.Errorf("kvar odvojen od oznake: %+v", izbor["petres"])
	}
}
