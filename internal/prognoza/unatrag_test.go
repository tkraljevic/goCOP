package prognoza

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"
)

// ishodUnatrag je izmišljeno izdanje: lanac Nagybajcsa stoji ravno na 90 cm do
// krajLanca, Komárom raste od 100 cm po 2 cm na sat do 20. sata i ima dva dana
// dnevnog modela. Izbor kaže da je Komárom računat glavnim računom s dnevnim
// modelom.
func ishodUnatrag(sat, krajLanca int64) *Ishod {
	ishod := &Ishod{Sada: sat, Izbor: map[string]Izbor{"cvor:komarom": {Inacica: 1}}}
	satna := func(letva string, ciljni int64, v, h float64) Izdana {
		return Izdana{Letva: letva, Velicina: "vodostaj", Izdano: sat, Ciljni: ciljni, Vrijednost: v, Dolje: v - h, Gore: v + h, Model: ModelLanac}
	}
	for k := int64(0); k <= krajLanca; k++ {
		ishod.Izdane = append(ishod.Izdane, satna("nagybajcs", sat+k, 90, 3))
	}
	for k := int64(0); k <= 20; k++ {
		ishod.Izdane = append(ishod.Izdane, satna("komarom", sat+k, 100+2*float64(k), 4))
	}
	for dan := 1; dan <= 2; dan++ {
		v := 100 + 30*float64(dan)
		ishod.Dnevne = append(ishod.Dnevne, DnevnaIzdana{Letva: "komarom", Izdano: sat, Dan: dan, Ciljni: sat + int64(24*dan),
			Vrijednost: v, Dolje: v - 10, Gore: v + 10, Model: ModelDnevni})
	}
	// dnevna druge letve ne prenosi se na Nagybajcs
	ishod.Dnevne = append(ishod.Dnevne, DnevnaIzdana{Letva: "budapest", Izdano: sat, Dan: 1, Ciljni: sat + 24, Vrijednost: 500, Model: ModelDnevni})
	return ishod
}

// Dalje od 10. sata Nagybajcs se računa unatrag iz Komároma pet sati kasnije,
// pa satna prognoza završava pet sati prije Komároma (20. sat → 15. sat),
// bez ravne crte na kraju. Lanac do 10. sata ostaje, a Komárom i dalje ima
// svoju prognozu.
func TestNagybajcsUnatragIzKomaroma(t *testing.T) {
	const sat = int64(493000)
	sada := time.Unix(sat*3600, 0).UTC()
	od := sada.Add(-48 * time.Hour)
	ocitanja := praznaOcitanjaRacuna(t)
	stalno := func(v int) func(int) int { return func(int) int { return v } }
	dodajSatnaOcitanja(t, ocitanja, "nagybajcs", od, sada, stalno(92))
	dodajSatnaOcitanja(t, ocitanja, "komarom", od, sada, stalno(100))
	podmetniPrijenose(t, map[string]Prijenos{
		"nagybajcs": {Letva: "nagybajcs", Izvori: []string{"komarom"}, Koef: []float64{-10, 1}, Rasap: 5, Dana: 300},
	})
	ishod := ishodUnatrag(sat, 12)
	o := &Osvjezivac{Ocitanja: ocitanja, Model: "proba"}
	o.unatrag(context.Background(), ishod, od)

	nagy := map[int64]Izdana{}
	for _, i := range ishod.Izdane {
		if i.Letva == "nagybajcs" {
			if _, dvaput := nagy[i.Ciljni-sat]; dvaput {
				t.Errorf("dva puta %+d h", i.Ciljni-sat)
			}
			nagy[i.Ciljni-sat] = i
		}
	}
	if len(nagy) != 16 {
		t.Fatalf("Nagybajcs ima %d sati, želim 0–15", len(nagy))
	}
	for k := int64(0); k <= 10; k++ {
		if nagy[k].Vrijednost != 90 || nagy[k].Model != ModelLanac {
			t.Errorf("%+d h: %+v, želim lanac 90", k, nagy[k])
		}
	}
	// Mjereno 92 prema odnosu 100 − 10 = 90: pomak 2 cm drži se do kraja.
	z := math.Sqrt2 * math.Erfinv(UdioURasponu)
	w := math.Sqrt(4*4 + z*z*5*5)
	for k := int64(11); k <= 15; k++ {
		kom := 100 + 2*float64(k+5)
		v := kom - 10 + 2
		if i := nagy[k]; math.Abs(i.Vrijednost-v) > 1e-9 || math.Abs(i.Gore-i.Vrijednost-w) > 1e-9 {
			t.Errorf("%+d h: %+v, želim %v ± %v", k, i, v, w)
		}
	}
	var dnevne int
	for _, d := range ishod.Dnevne {
		if d.Letva != "nagybajcs" {
			continue
		}
		dnevne++
		if v := 100 + 30*float64(d.Dan) - 10 + 2; math.Abs(d.Vrijednost-v) > 1e-9 || d.Model != ModelDnevni {
			t.Errorf("dnevna %+v, želim %v", d, v)
		}
	}
	if dnevne != 2 {
		t.Errorf("%d dnevnih Nagybajcsa, želim 2", dnevne)
	}
	if iz := ishod.Izbor[KljucUnatrag+"nagybajcs"]; iz.Inacica != 1 || iz.Opis != "komarom|5.0|300|2|10|5" {
		t.Errorf("izbor %+v", iz)
	}
	if u := upozorenjaIzbora(ishod, nil, nil); len(u) != 0 {
		t.Errorf("račun unatrag je redovan rad, a dao je upozorenja %+v", u)
	}
}

// Lanac koji ne doseže 10. sat: račun unatrag kreće odmah iza njega.
func TestNagybajcsUnatragOdKrajaKracegLanca(t *testing.T) {
	const sat = int64(493000)
	sada := time.Unix(sat*3600, 0).UTC()
	od := sada.Add(-48 * time.Hour)
	ocitanja := praznaOcitanjaRacuna(t)
	dodajSatnaOcitanja(t, ocitanja, "komarom", od, sada, func(int) int { return 100 })
	podmetniPrijenose(t, map[string]Prijenos{
		"nagybajcs": {Letva: "nagybajcs", Izvori: []string{"komarom"}, Koef: []float64{-10, 1}, Rasap: 5, Dana: 300},
	})
	ishod := ishodUnatrag(sat, 6)
	(&Osvjezivac{Ocitanja: ocitanja}).unatrag(context.Background(), ishod, od)
	sati := map[int64]bool{}
	for _, i := range ishod.Izdane {
		if i.Letva == "nagybajcs" {
			sati[i.Ciljni-sat] = true
		}
	}
	for k := int64(0); k <= 15; k++ {
		if !sati[k] {
			t.Errorf("Nagybajcs nema %+d h", k)
		}
	}
	if len(sati) != 16 {
		t.Errorf("Nagybajcs ima %d sati, želim 0–15", len(sati))
	}
}

// Bez svježeg Komároma iz glavnog računa s dnevnim modelom prognoza
// Nagybajcsa ide samo do 10. sata, a napomena kaže zašto.
func TestNagybajcsBezSvjezegKomaroma(t *testing.T) {
	const sat = int64(493000)
	sada := time.Unix(sat*3600, 0).UTC()
	od := sada.Add(-48 * time.Hour)
	odnos := map[string]Prijenos{
		"nagybajcs": {Letva: "nagybajcs", Izvori: []string{"komarom"}, Koef: []float64{-10, 1}, Rasap: 5, Dana: 300},
	}
	for _, tc := range []struct {
		ime    string
		kasni  time.Duration // koliko je zadnje mjerenje Komároma staro
		izbor  map[string]Izbor
		odnosi map[string]Prijenos
		razlog string
	}{
		{"mjerenje kasni 4 h", 4 * time.Hour, map[string]Izbor{"cvor:komarom": {Inacica: 1}}, odnos,
			"dalje od 10 h nema prognoze: komarom nema svježih mjerenja"},
		{"rezerva", 0, map[string]Izbor{"cvor:komarom": {Inacica: 1}, "komarom": {Inacica: 1}}, odnos,
			"dalje od 10 h nema prognoze: komarom se računa iz rezerve"},
		{"bez dnevnog modela", 0, map[string]Izbor{}, odnos,
			"dalje od 10 h nema prognoze: komarom ovaj put nema dnevni model s kišom"},
		{"bez odnosa", 0, map[string]Izbor{"cvor:komarom": {Inacica: 1}}, map[string]Prijenos{},
			"dalje od 10 h nema prognoze: odnos za račun unatrag nije naučen"},
	} {
		t.Run(tc.ime, func(t *testing.T) {
			ocitanja := praznaOcitanjaRacuna(t)
			dodajSatnaOcitanja(t, ocitanja, "komarom", od, sada.Add(-tc.kasni), func(int) int { return 100 })
			podmetniPrijenose(t, tc.odnosi)
			ishod := ishodUnatrag(sat, 12)
			ishod.Izbor = tc.izbor
			(&Osvjezivac{Ocitanja: ocitanja}).unatrag(context.Background(), ishod, od)
			for _, i := range ishod.Izdane {
				if i.Letva == "nagybajcs" && i.Ciljni > sat+10 {
					t.Errorf("Nagybajcs u %+d h, a dalje od 10 h ne smije biti", i.Ciljni-sat)
				}
			}
			for _, d := range ishod.Dnevne {
				if d.Letva == "nagybajcs" {
					t.Errorf("dnevna Nagybajcsa %+v", d)
				}
			}
			iz := ishod.Izbor[KljucUnatrag+"nagybajcs"]
			if iz.Inacica != -1 || iz.Opis != tc.razlog {
				t.Errorf("izbor %+v, želim razlog %q", iz, tc.razlog)
			}
			u := upozorenjaIzbora(ishod, nil, nil)
			var nasao bool
			for _, x := range u {
				if x.Vrsta == VrstaUnatrag {
					nasao = x.Letva == "nagybajcs" && x.Opis == tc.razlog && x.Tezina == TezinaNapomena
				}
			}
			if !nasao {
				t.Errorf("nema napomene za Nagybajcs: %+v", u)
			}
		})
	}
}

// Letva koje u izdanju nema ostaje bez izbora.
func TestUnatragBezLetveUIzdanju(t *testing.T) {
	podmetniPrijenose(t, map[string]Prijenos{})
	ishod := &Ishod{Sada: 1, Izbor: map[string]Izbor{}}
	(&Osvjezivac{}).unatrag(context.Background(), ishod, time.Time{})
	if len(ishod.Izbor) != 0 || len(ishod.Izdane) != 0 {
		t.Errorf("izdanje bez Nagybajcsa se promijenilo: %+v", ishod)
	}
}

// Rubni slučajevi: mjerenje Nagybajcsa daleko od odnosa ne pomiče račun,
// sat koji Komárom nema ostaje prazan, protok Komároma se ne čita, a
// Komárom bez satne prognoze unaprijed znači prognozu samo do 10. sata.
func TestNagybajcsUnatragRubovi(t *testing.T) {
	const sat = int64(493000)
	sada := time.Unix(sat*3600, 0).UTC()
	od := sada.Add(-48 * time.Hour)
	ocitanja := praznaOcitanjaRacuna(t)
	dodajSatnaOcitanja(t, ocitanja, "nagybajcs", od, sada, func(int) int { return 300 })
	dodajSatnaOcitanja(t, ocitanja, "komarom", od, sada, func(int) int { return 100 })
	podmetniPrijenose(t, map[string]Prijenos{
		"nagybajcs": {Letva: "nagybajcs", Izvori: []string{"komarom"}, Koef: []float64{-10, 1}, Rasap: 5, Dana: 300},
	})
	o := &Osvjezivac{Ocitanja: ocitanja}

	ishod := ishodUnatrag(sat, 10)
	// Komárom nema 18. sat, a protok mu se ne smije čitati kao vodostaj.
	ishod.Izdane = slices.DeleteFunc(ishod.Izdane, func(i Izdana) bool { return i.Letva == "komarom" && i.Ciljni == sat+18 })
	ishod.Izdane = append(ishod.Izdane, Izdana{Letva: "komarom", Velicina: "protok", Izdano: sat, Ciljni: sat + 30, Vrijednost: 900})
	o.unatrag(context.Background(), ishod, od)
	sati := map[int64]float64{}
	for _, i := range ishod.Izdane {
		if i.Letva == "nagybajcs" {
			sati[i.Ciljni-sat] = i.Vrijednost
		}
	}
	if _, ima := sati[13]; ima || len(sati) != 15 {
		t.Errorf("Nagybajcs: %v; 13. sat (Komárom 18.) mora biti prazan, ostalih 0–15 ima", sati)
	}
	// Mjereno 300 prema odnosu 90: 210 cm je više od četiri rasapa, pa pomaka nema.
	if v := sati[11]; v != 100+2*16-10 {
		t.Errorf("11. sat %v, želim %v bez pomaka", v, 100+2*16-10)
	}
	if iz := ishod.Izbor[KljucUnatrag+"nagybajcs"]; iz.Opis != "komarom|5.0|300|0|10|5" {
		t.Errorf("izbor %+v", iz)
	}

	samoSat := ishodUnatrag(sat, 12)
	samoSat.Izdane = slices.DeleteFunc(samoSat.Izdane, func(i Izdana) bool { return i.Letva == "komarom" && i.Ciljni > sat })
	o.unatrag(context.Background(), samoSat, od)
	if iz := samoSat.Izbor[KljucUnatrag+"nagybajcs"]; iz.Inacica != -1 || iz.Opis != "dalje od 10 h nema prognoze: komarom nema satne prognoze" {
		t.Errorf("bez satne Komároma: %+v", iz)
	}
}

// Komárom šuti zadnjih šest sati, a Komárno s druge obale radi. Lanac i
// prenesene letve takvu rupu popune drugom obalom, ali račun unatrag gleda
// samo ono što je Komárom sam izmjerio: Nagybajcs ide samo do 10. sata, a
// napomena kaže zašto.
func TestNagybajcsKomaromUKvaruKomarnoRadi(t *testing.T) {
	const sat = int64(493000)
	sada := time.Unix(sat*3600, 0).UTC()
	od := sada.Add(-48 * time.Hour)
	ocitanja := praznaOcitanjaRacuna(t)
	dodajSatnaOcitanja(t, ocitanja, "komarom", od, sada.Add(-6*time.Hour), func(int) int { return 100 })
	dodajSatnaOcitanja(t, ocitanja, "komarno", od, sada, func(int) int { return 110 })
	podmetniPrijenose(t, map[string]Prijenos{
		"nagybajcs": {Letva: "nagybajcs", Izvori: []string{"komarom"}, Koef: []float64{-10, 1}, Rasap: 5, Dana: 300},
	})
	o := &Osvjezivac{Ocitanja: ocitanja}
	if _, ima := o.mjerenoDo(context.Background(), "komarom", sat, od, true); !ima {
		t.Fatal("proba ne vrijedi: druga obala nije popunila Komárom")
	}
	ishod := ishodUnatrag(sat, 12)
	o.unatrag(context.Background(), ishod, od)
	for _, i := range ishod.Izdane {
		if i.Letva == "nagybajcs" && i.Ciljni > sat+10 {
			t.Errorf("Nagybajcs u %+d h, a Komárom je u kvaru", i.Ciljni-sat)
		}
	}
	if iz := ishod.Izbor[KljucUnatrag+"nagybajcs"]; iz.Inacica != -1 || iz.Opis != "dalje od 10 h nema prognoze: komarom nema svježih mjerenja" {
		t.Errorf("izbor %+v", iz)
	}
}
