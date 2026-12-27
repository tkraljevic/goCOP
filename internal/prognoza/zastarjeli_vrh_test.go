package prognoza

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// Karika kojoj nijedan ulaz nije svjež, a ni sama nema svježe mjerenje, nekad
// je ostajala na glavnoj inačici. Njezin zastarjeli ulaz tada je bio vrh lanca
// i držao sat izdanja svih letvi, i na drugim rijekama, dok vrh šuti; nakon dva
// tjedna bez očitanja vrha krug je javljao grešku. Letve su izmišljene.

// odaberiInacicePrijePopravka je OdaberiInacice kakva je bila prije popravka,
// prepisana bez izmjene: po njoj se provjerava da je za sve ostale slučajeve
// izlaz ostao isti.
func odaberiInacicePrijePopravka(inacice map[string][][]Pojas, nizovi map[Izvor]Niz, sada int64) (map[string][]Pojas, map[string]Izbor) {
	glavne := map[string][]Pojas{}
	for letva, in := range inacice {
		if len(in) > 0 {
			glavne[letva] = in[0]
		}
	}
	if sada == 0 {
		for _, n := range nizovi {
			if z, ima := n.Zadnji(); ima && z > sada {
				sada = z
			}
		}
	}
	svjez := func(iz Izvor) bool {
		z, ima := nizovi[iz].ZadnjiSatDo(sada)
		return ima && z+ZaostatakVrha >= sada
	}
	odabrano := map[string][]Pojas{}
	izbor := map[string]Izbor{}
	for _, letva := range Redom(glavne) {
		in := inacice[letva]
		uzeta := -1
		for i, ps := range in {
			if len(ps) == 0 || len(ps[0].Ulazi) == 0 {
				continue
			}
			prolazi := true
			for _, u := range ps[0].Ulazi {
				_, racunata := odabrano[u.Letva]
				if !racunata && !svjez(Izvor{Letva: u.Letva, Velicina: u.Velicina}) {
					prolazi = false
					break
				}
			}
			if prolazi {
				uzeta = i
				break
			}
		}
		switch {
		case uzeta > 0:
			odabrano[letva] = in[uzeta]
			izbor[letva] = Izbor{Inacica: uzeta, Opis: "rezerva: " + imenaUlaza(in[uzeta]) + " umjesto " + imenaUlaza(in[0])}
		case uzeta == 0:
			odabrano[letva] = in[0]
		case svjez(Izvor{Letva: letva, Velicina: in[0][0].Velicina}):
			izbor[letva] = Izbor{Inacica: -1, Opis: "bez svježeg ulaza (" + imenaUlaza(in[0]) + "): drži se zadnje mjerenje"}
		default:
			odabrano[letva] = in[0]
		}
	}
	return odabrano, izbor
}

// dvijeRijeke su karike dviju nepovezanih rijeka. Na rijeci A a-prva ide iz
// a-vrh, a rezerva joj je a-pricuvna; a-druga ide iz a-prve. Na rijeci B
// b-prva ide iz b-vrh, a b-druga iz b-prve i pritoka b-pritok.
func dvijeRijeke() map[string][][]Pojas {
	rezerva := pojasIz("a-prva", "a-pricuvna", 2, -1000, 1000)
	rezerva.Inacica = 1
	sPritokom := pojasIz("b-druga", "b-prva", 2, -1000, 1000)
	sPritokom.Ulazi = append(sPritokom.Ulazi, Ulaz{Letva: "b-pritok", Velicina: "vodostaj", PomakH: 5, Sirina: 1, Nagib: 0.5})
	return map[string][][]Pojas{
		"a-prva":  {{pojasIz("a-prva", "a-vrh", 3, -1000, 1000)}, {rezerva}},
		"a-druga": {{pojasIz("a-druga", "a-prva", 4, -1000, 1000)}},
		"b-prva":  {{pojasIz("b-prva", "b-vrh", 3, -1000, 1000)}},
		"b-druga": {{sPritokom}},
	}
}

var letveDvijuRijeka = []string{"a-vrh", "a-pricuvna", "a-prva", "a-druga", "b-vrh", "b-pritok", "b-prva", "b-druga"}

// satRijeka je sat najsvježijih očitanja u testovima izbora.
const satRijeka = int64(1000)

// nizRijeke je izmišljeni niz i-te letve koji kasni zaostatak sati za
// satRijeka: svaka letva ima svoju razinu i nagib, da prognoza ne bude ravna.
func nizRijeke(i int, zaostatak int64) Niz {
	do := satRijeka - zaostatak
	return ravanNiz(do-300, do, 100+10*float64(i), 0.5+0.1*float64(i))
}

// nizoviRijeka slaže nizove svih letvi; letva koje nema u zaostatku je svježa.
func nizoviRijeka(zaostatak map[string]int64) map[Izvor]Niz {
	out := map[Izvor]Niz{}
	for i, l := range letveDvijuRijeka {
		out[Izvor{Letva: l, Velicina: "vodostaj"}] = nizRijeke(i, zaostatak[l])
	}
	return out
}

// izlazLanca je sve što iz izbora inačica ide dalje u izdanje, zapisano kao
// tekst: odabrani pojasi, izbor, sat izdanja i satna prognoza svake karike.
func izlazLanca(t *testing.T, odabrano map[string][]Pojas, izbor map[string]Izbor, nizovi map[Izvor]Niz) []byte {
	t.Helper()
	var b bytes.Buffer
	for _, l := range slices.Sorted(maps.Keys(odabrano)) {
		fmt.Fprintf(&b, "pojasi %s %#v\n", l, odabrano[l])
	}
	for _, k := range slices.Sorted(maps.Keys(izbor)) {
		fmt.Fprintf(&b, "izbor %s %#v\n", k, izbor[k])
	}
	_, vrhovi := TrebaniIzvori(odabrano)
	sada, ok := ZadnjiZajednicki(nizovi, vrhovi, time.Unix(satRijeka*3600, 0))
	fmt.Fprintf(&b, "sat izdanja %d %v\n", sada, ok)
	if !ok {
		return b.Bytes()
	}
	r := NovoRacunalo(odabrano, nizovi, sada)
	for _, l := range Redom(odabrano) {
		izdane, err := r.Prognoziraj(l, 24, "proba")
		fmt.Fprintf(&b, "prognoza %s %v %#v\n", l, err, izdane)
	}
	return b.Bytes()
}

// istoKaoPrije usporedi izlaz popravljenog izbora s izlazom izbora prije
// popravka na istim nizovima, bajt po bajt, i vraća izbor popravljenog.
func istoKaoPrije(t *testing.T, zaostatak map[string]int64) (map[string][]Pojas, map[string]Izbor) {
	t.Helper()
	odabrano, izbor := OdaberiInacice(dvijeRijeke(), nizoviRijeka(zaostatak), 0)
	sad := izlazLanca(t, odabrano, izbor, nizoviRijeka(zaostatak))
	staroOd, staroIz := odaberiInacicePrijePopravka(dvijeRijeke(), nizoviRijeka(zaostatak), 0)
	prije := izlazLanca(t, staroOd, staroIz, nizoviRijeka(zaostatak))
	if !bytes.Equal(sad, prije) {
		t.Errorf("zaostatak %v: izlaz se promijenio\nprije:\n%s\nsad:\n%s", zaostatak, prije, sad)
	}
	if !bytes.Contains(sad, []byte("prognoza b-druga <nil>")) {
		t.Errorf("zaostatak %v: b-druga nije prognozirana:\n%s", zaostatak, sad)
	}
	return odabrano, izbor
}

// Kad su svi ulazi svježi, i kad kasne najviše ZaostatakVrha, izlaz je isti kao
// prije popravka, bajt po bajt.
func TestZastarjeliVrhSvjeziUlaziIstiKaoPrije(t *testing.T) {
	bezIspravka(t)
	for _, zaostatak := range []map[string]int64{
		{},
		{"a-vrh": 1, "b-vrh": 2, "b-pritok": 3},
		{"a-vrh": 3, "a-pricuvna": 3, "a-prva": 2, "a-druga": 1, "b-vrh": 3, "b-pritok": 3, "b-prva": 3, "b-druga": 3},
	} {
		_, izbor := istoKaoPrije(t, zaostatak)
		if len(izbor) != 0 {
			t.Errorf("zaostatak %v: svi ulazi svježi, a izbor je %+v", zaostatak, izbor)
		}
	}
}

// Vrh star, karika svježa: karika za to izdanje postaje vrh, kao i prije; kad
// je rezerva svježa, karika ide iz nje, kao i prije.
func TestZastarjeliVrhSvjezaKarikaPostajeVrh(t *testing.T) {
	bezIspravka(t)
	odabrano, izbor := istoKaoPrije(t, map[string]int64{"a-vrh": 50, "a-pricuvna": 50})
	if _, ima := odabrano["a-prva"]; ima || izbor["a-prva"] != (Izbor{Inacica: -1, Opis: "bez svježeg ulaza (a-vrh): drži se zadnje mjerenje"}) {
		t.Errorf("a-prva: %+v", izbor["a-prva"])
	}
	if odabrano["a-druga"][0].Inacica != 0 {
		t.Errorf("a-druga nije ostala na glavnoj: %+v", izbor)
	}
	odabrano, izbor = istoKaoPrije(t, map[string]int64{"a-vrh": 50})
	if odabrano["a-prva"][0].Inacica != 1 || izbor["a-prva"].Inacica != 1 {
		t.Errorf("a-prva nije prešla na rezervu: %+v", izbor)
	}
}

// Vrh i karika kasne najviše ZaostatakVrha: ništa se ne mijenja, izdaje se za
// sat najsvježijih.
func TestZastarjeliVrhKasniManjeOdDopustenog(t *testing.T) {
	bezIspravka(t)
	for z := int64(1); z <= ZaostatakVrha; z++ {
		zaostatak := map[string]int64{"a-vrh": z, "a-pricuvna": z, "a-prva": z}
		odabrano, izbor := istoKaoPrije(t, zaostatak)
		if odabrano["a-prva"][0].Inacica != 0 || len(izbor) != 0 {
			t.Errorf("vrh kasni %d h: izbor %+v", z, izbor)
		}
		_, vrhovi := TrebaniIzvori(odabrano)
		if sada, _ := ZadnjiZajednicki(nizoviRijeka(zaostatak), vrhovi, time.Unix(satRijeka*3600, 0)); sada != satRijeka {
			t.Errorf("vrh kasni %d h: izdano za %d, želim %d", z, sada, satRijeka)
		}
	}
}

// Na svim rasporedima zaostataka izbor je isti kao prije, osim kad karika nema
// ni svjež ulaz ni svoje svježe mjerenje, a ulaz kasni više od
// ZaostatakBezPrognoze; tada nema prognoze, a nijedan vrh koji ostane ne kasni
// više od ZaostatakBezPrognoze, pa sat izdanja ne stoji dulje od toga.
func TestZastarjeliVrhRazlikaSamoBezSvjezih(t *testing.T) {
	zaostaci := []int64{0, ZaostatakVrha, ZaostatakBezPrognoze, ZaostatakBezPrognoze + 1}
	nizovi := make([][]Niz, len(letveDvijuRijeka))
	for i := range letveDvijuRijeka {
		for _, z := range zaostaci {
			nizovi[i] = append(nizovi[i], nizRijeke(i, z))
		}
	}
	inacice := dvijeRijeke()
	razlika := 0
	n := 1
	for range letveDvijuRijeka {
		n *= len(zaostaci)
	}
	for k := 0; k < n; k++ {
		ulaz := map[Izvor]Niz{}
		for i, l := range letveDvijuRijeka {
			ulaz[Izvor{Letva: l, Velicina: "vodostaj"}] = nizovi[i][k/pow(len(zaostaci), i)%len(zaostaci)]
		}
		odabrano, izbor := OdaberiInacice(inacice, ulaz, 0)
		staroOd, staroIz := odaberiInacicePrijePopravka(inacice, ulaz, 0)
		bezSvjezih := false
		for l, iz := range izbor {
			if strings.HasPrefix(iz.Opis, "bez svježih podataka") {
				bezSvjezih = true
				if _, ima := odabrano[l]; ima || iz.Inacica != -1 {
					t.Fatalf("raspored %d: %s bez svježih ostala u računu: %+v", k, l, iz)
				}
			}
		}
		if bezSvjezih {
			razlika++
		} else if !reflect.DeepEqual(odabrano, staroOd) || !reflect.DeepEqual(izbor, staroIz) {
			t.Fatalf("raspored %d: izbor se promijenio\nprije %+v\nsad %+v", k, staroIz, izbor)
		}
		_, vrhovi := TrebaniIzvori(odabrano)
		sada, ok := ZadnjiZajednicki(ulaz, vrhovi, time.Unix(satRijeka*3600, 0))
		var najsvjeziji int64
		for iz := range vrhovi {
			z, _ := ulaz[iz].Zadnji()
			najsvjeziji = max(najsvjeziji, z)
		}
		if ok && najsvjeziji-sada > ZaostatakBezPrognoze {
			t.Fatalf("raspored %d: izdano za %d, a najsvježiji vrh je u %d", k, sada, najsvjeziji)
		}
	}
	if razlika == 0 {
		t.Fatal("nijedan raspored nije imao kariku bez svježih podataka")
	}
}

func pow(a, b int) int {
	out := 1
	for range b {
		out *= a
	}
	return out
}

// Dvije rijeke: na rijeci A vrh i prva karika stoje 50 sati. Izdanje ide za
// sat najsvježijih očitanja, prva karika te rijeke nema prognozu, a nizvodna
// svježa letva postaje vrh. Vrh koji šuti dulje od dva tjedna ne ruši krug.
func TestOsvjeziZastarjeliVrhNeDrziSatIzdanja(t *testing.T) {
	for _, slucaj := range []struct {
		ime          string
		vrhOd, vrhDo time.Duration // a-vrh javlja od … do …, unatrag od zadnjeg sata
		zadnje       string        // kad su a-vrh i a-prva zadnji put izmjereni
	}{
		{"vrh i karika stoje 50 sati", 100 * time.Hour, 50 * time.Hour, "a-vrh %[1]s, a-prva %[1]s"},
		{"vrh šuti dva tjedna", 20 * 24 * time.Hour, 16 * 24 * time.Hour, "a-vrh nema, a-prva %[1]s"},
	} {
		t.Run(slucaj.ime, func(t *testing.T) {
			bezIspravka(t)
			zadnji := time.Now().UTC().Truncate(time.Hour)
			sat := zadnji.Unix() / 3600
			ocitanja := praznaOcitanjaRacuna(t)
			raste := func(pocetak int) func(int) int { return func(h int) int { return pocetak + h%7 } }
			dodajSatnaOcitanja(t, ocitanja, "a-vrh", zadnji.Add(-slucaj.vrhOd), zadnji.Add(-slucaj.vrhDo), raste(200))
			dodajSatnaOcitanja(t, ocitanja, "a-prva", zadnji.Add(-100*time.Hour), zadnji.Add(-50*time.Hour), raste(180))
			for letva, pocetak := range map[string]int{"a-druga": 160, "a-treca": 140, "b-vrh": 300, "b-prva": 280} {
				dodajSatnaOcitanja(t, ocitanja, letva, zadnji.Add(-100*time.Hour), zadnji, raste(pocetak))
			}
			baza := praznaBazaPrognoza(t)
			if err := Spremi(baza, []Pojas{pojasIz("a-prva", "a-vrh", 3, -1000, 1000), pojasIz("a-druga", "a-prva", 3, -1000, 1000),
				pojasIz("a-treca", "a-druga", 3, -1000, 1000), pojasIz("b-prva", "b-vrh", 3, -1000, 1000)}, "proba"); err != nil {
				t.Fatal(err)
			}
			o := &Osvjezivac{Baza: baza, Ocitanja: ocitanja, Najdalje: 12, Model: ModelLanac}
			ishod, err := o.Osvjezi(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if ishod.Sada != sat {
				t.Errorf("izdano za %d, želim %d (sat najsvježijih)", ishod.Sada, sat)
			}
			if len(ishod.Ceka) != 0 {
				t.Errorf("izdanje čeka %v", ishod.Ceka)
			}
			want := Izbor{Inacica: -1, Opis: "bez svježih podataka ni na ulazu (a-vrh) ni na letvi: nema prognoze u ovom izdanju" +
				"; zadnje mjerenje: " + fmt.Sprintf(slucaj.zadnje, satOpisa(sat-50))}
			if ishod.Izbor["a-prva"] != want {
				t.Errorf("izbor a-prve: %+v, želim %+v", ishod.Izbor["a-prva"], want)
			}
			if iz := ishod.Izbor["a-druga"]; iz.Inacica != -1 || iz.Opis != "bez svježeg ulaza (a-prva): drži se zadnje mjerenje" {
				t.Errorf("a-druga nije postala vrh: %+v", iz)
			}
			for _, x := range ishod.Izdane {
				if x.Letva == "a-prva" || x.Letva == "a-vrh" {
					t.Errorf("letva bez svježih podataka u izdanju: %+v", x)
				}
			}
			for _, letva := range []string{"b-prva", "a-treca"} {
				if d := naDosegu(ishod, letva, 3); d == nil || d.Izdano != sat {
					t.Errorf("%s za 3 h: %+v", letva, d)
				}
			}
			napomena := slices.IndexFunc(ishod.Upozorenja, func(u Upozorenje) bool { return u.Letva == "a-prva" && u.Opis == want.Opis })
			if napomena < 0 {
				t.Errorf("uz izdanje nema napomene za a-prvu: %+v", ishod.Upozorenja)
			}
			if err := o.Zapisi(ishod); err != nil {
				t.Fatal(err)
			}
			if izbor, err := IzborIzdanja(o.Baza, ishod.Sada); err != nil || izbor["a-prva"] != want {
				t.Errorf("zapisani izbor a-prve: %+v, %v", izbor["a-prva"], err)
			}
		})
	}
}

// Vrh i prva karika rijeke A kasne: četiri sata je manje od
// ZaostatakBezPrognoze, pa karika ostaje u računu, a izdanje čeka kao dosad;
// trinaest sati je više, pa karika nema prognoze, a napomena kaže od kada nema
// mjerenja.
func TestOsvjeziZaostatakBezPrognoze(t *testing.T) {
	for _, kasni := range []int64{4, 13} {
		t.Run(fmt.Sprintf("kasni %d h", kasni), func(t *testing.T) {
			bezIspravka(t)
			zadnji := time.Now().UTC().Truncate(time.Hour)
			sat := zadnji.Unix() / 3600
			do := zadnji.Add(-time.Duration(kasni) * time.Hour)
			ocitanja := praznaOcitanjaRacuna(t)
			raste := func(pocetak int) func(int) int { return func(h int) int { return pocetak + h%7 } }
			dodajSatnaOcitanja(t, ocitanja, "a-vrh", zadnji.Add(-100*time.Hour), do, raste(200))
			dodajSatnaOcitanja(t, ocitanja, "a-prva", zadnji.Add(-100*time.Hour), do, raste(180))
			for letva, pocetak := range map[string]int{"a-druga": 160, "b-vrh": 300, "b-prva": 280} {
				dodajSatnaOcitanja(t, ocitanja, letva, zadnji.Add(-100*time.Hour), zadnji, raste(pocetak))
			}
			baza := praznaBazaPrognoza(t)
			if err := Spremi(baza, []Pojas{pojasIz("a-prva", "a-vrh", 3, -1000, 1000), pojasIz("a-druga", "a-prva", 3, -1000, 1000),
				pojasIz("b-prva", "b-vrh", 3, -1000, 1000)}, "proba"); err != nil {
				t.Fatal(err)
			}
			o := &Osvjezivac{Baza: baza, Ocitanja: ocitanja, Najdalje: 12, Model: ModelLanac}
			ishod, err := o.Osvjezi(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			n, _ := izdanihLetve(ishod, "a-prva")
			if kasni < ZaostatakBezPrognoze {
				// izdanje čeka vrh, kao dosad: ide za njegov zadnji sat uz ZaostatakVrha
				if _, ceka := ishod.Ceka["a-vrh"]; !ceka || ishod.Sada != sat-kasni+ZaostatakVrha {
					t.Errorf("izdano za %d, želim %d, čeka %v", ishod.Sada, sat-kasni+ZaostatakVrha, ishod.Ceka)
				}
				if _, ima := ishod.Izbor["a-prva"]; ima || n == 0 {
					t.Errorf("a-prva nije ostala na glavnoj: %+v, izdanih %d", ishod.Izbor["a-prva"], n)
				}
				return
			}
			if ishod.Sada != sat || len(ishod.Ceka) != 0 {
				t.Errorf("izdano za %d, želim %d, čeka %v", ishod.Sada, sat, ishod.Ceka)
			}
			z := satOpisa(sat - kasni)
			want := Izbor{Inacica: -1, Opis: "bez svježih podataka ni na ulazu (a-vrh) ni na letvi: nema prognoze u ovom izdanju" +
				"; zadnje mjerenje: a-vrh " + z + ", a-prva " + z}
			if ishod.Izbor["a-prva"] != want || n != 0 {
				t.Errorf("a-prva: %+v, izdanih %d; želim %+v", ishod.Izbor["a-prva"], n, want)
			}
		})
	}
}

// Letva koju izdanje nije računalo jer joj ulaz kasni dulje od
// ZaostatakBezPrognoze nema prognoze, kao i letva čiji račun nije dao nijedan
// sat; vrh lanca bez svježeg ulaza ima.
func TestNemaPrognoze(t *testing.T) {
	i := &Ishod{BezPrognoze: map[string]error{"pala": errors.New("nema ulaza za nijedan sat unaprijed")},
		Izbor: map[string]Izbor{
			"stara": {Inacica: -1, Opis: opisBezPodataka + "gornja) ni na letvi: nema prognoze u ovom izdanju"},
			"vrh":   {Inacica: -1, Opis: "bez svježeg ulaza (gornja): drži se zadnje mjerenje"},
		}}
	for letva, bez := range map[string]bool{"pala": true, "stara": true, "vrh": false, "obicna": false} {
		if err := i.NemaPrognoze(letva); (err != nil) != bez {
			t.Errorf("%s: %v", letva, err)
		}
	}
}

// Očitanje iz budućnosti (krivi sat izvora) ne pomiče sat prema kojem se
// mjeri svježina: s njim bi svi ulazi izgledali zastarjelo, a karika bi
// ostala bez prognoze.
func TestOcitanjeIzBuducnostiNePomiceSvjezinu(t *testing.T) {
	sad := time.Now().Unix() / 3600
	inacice := map[string][][]Pojas{"donja": {{{Letva: "donja", Velicina: "vodostaj", Od: -1000, Do: 1000,
		Ulazi: []Ulaz{{Letva: "gornja", Velicina: "vodostaj", Nagib: 1}}, R: 0.9, Rasap: 5}}}}
	nizovi := map[Izvor]Niz{
		{Letva: "gornja", Velicina: "vodostaj"}: ravanNiz(sad-48, sad, 100, 0),
		{Letva: "donja", Velicina: "vodostaj"}:  ravanNiz(sad-48, sad, 100, 0),
		{Letva: "treca", Velicina: "vodostaj"}:  ravanNiz(sad+20, sad+20, 100, 0),
	}
	odabrano, izbor := OdaberiInacice(inacice, nizovi, 0)
	if _, ima := odabrano["donja"]; !ima || len(izbor) != 0 {
		t.Errorf("očitanje iz budućnosti izbacilo je kariku: %+v", izbor)
	}
}
