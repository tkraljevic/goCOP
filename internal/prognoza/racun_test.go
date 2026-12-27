package prognoza

import (
	"math"
	"testing"
	"time"

	"gocop/internal/models"
)

// lanac slaže dvije letve: gornja je ulaz, donja se računa iz nje s kašnjenjem.
func lanac(nagib, odsjecak float64, pomak int, rasap float64) map[string][]Pojas {
	return map[string][]Pojas{
		"donja": {{
			Letva: "donja", Velicina: "vodostaj", Od: -1000, Do: 1000,
			Ulazi: []Ulaz{{Letva: "gornja", Velicina: "vodostaj",
				PomakH: pomak, Nagib: nagib}},
			Odsjecak: odsjecak, Rasap: rasap, R: 0.99, Sati: 10000,
		}},
	}
}

func ravanNiz(od, do int64, pocetak, korak float64) Niz {
	v := map[int64]float64{}
	for t := od; t <= do; t++ {
		v[t] = pocetak + korak*float64(t-od)
	}
	return NoviNiz(v)
}

// Vrh lanca nema svoj račun, pa se za sate koji dolaze drži njegova zadnja
// vrijednost. Prije toga lanac je na tom satu jednostavno stao — a stao bi
// prerano: doseg određuje najranija voda koja stigne, ne prosječna, pa je
// prigušenje prozorom doseg prepolovilo. Dokle pretpostavka vrijedi ne
// postavlja se ovdje nego se mjeri provjerom.
func TestVrhLancaSeDrziZadnjeVrijednosti(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 0)
	sada := int64(1000)
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	nizovi := map[Izvor]Niz{gornja: ravanNiz(900, sada, 100, 1)}
	r := NovoRacunalo(lanac(1, 0, 5, 3), nizovi, sada)
	izdane, err := r.Prognoziraj("donja", 12, "proba")
	if err != nil {
		t.Fatal(err)
	}
	// Niz nosi i sat izdavanja, pa ih je trinaest.
	if len(izdane) != 13 {
		t.Fatalf("doseg %d sati umjesto 13", len(izdane))
	}
	if izdane[0].Ciljni != sada {
		t.Errorf("niz počinje u %d umjesto u satu izdavanja %d", izdane[0].Ciljni, sada)
	}
	zadnja, _ := nizovi[gornja].U(sada)
	// Dok ima izmjerenog, prognoza ga slijedi.
	if d := math.Abs(izdane[1].Vrijednost - (zadnja - 4)); d > 1e-9 {
		t.Errorf("na +1 h %g umjesto %g", izdane[1].Vrijednost, zadnja-4)
	}
	// Od +5 h nadalje gornja letva stoji, pa stoji i donja.
	for i := 5; i < len(izdane); i++ {
		if d := math.Abs(izdane[i].Vrijednost - zadnja); d > 1e-9 {
			t.Fatalf("na +%d h %g umjesto %g", i, izdane[i].Vrijednost, zadnja)
		}
	}
}

// Raspon mora rasti kroz lanac: rasap dionice i promašaj onoga što u nju ulazi
// nisu isti promašaj, pa se zbrajaju kvadratno.
func TestRasponNosiNagib(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 0)
	sada := int64(1000)
	nizovi := map[Izvor]Niz{
		{Letva: "gornja", Velicina: "vodostaj"}: ravanNiz(900, sada, 100, 0),
		{Letva: "donja", Velicina: "vodostaj"}:  ravanNiz(900, sada, 100, 0),
	}
	r := NovoRacunalo(lanac(1, 0, 5, 4), nizovi, sada)
	izdane, _ := r.Prognoziraj("donja", 96, "proba")
	if len(izdane) == 0 {
		t.Fatal("nijedan sat")
	}
	// U satu izdavanja cilj je izmjeren, pa granice padaju na samu vrijednost.
	if izdane[0].Raspon() != 0 {
		t.Errorf("u satu izdavanja raspon %g", izdane[0].Raspon())
	}
	// Sat poslije ulaz je još izmjeren, pa raspon nosi samo rasap same dionice.
	if d := math.Abs(izdane[1].Raspon() - 4); d > 1e-9 {
		t.Errorf("raspon %g umjesto 4", izdane[1].Raspon())
	}
	// Granice moraju stajati oko vrijednosti, ne bilo gdje.
	if g, v, d := izdane[1].Gore, izdane[1].Vrijednost, izdane[1].Dolje; g <= v || v <= d {
		t.Errorf("granice %g … %g ne obuhvaćaju %g", d, g, v)
	}
}

// Model koji je u trenutku izdavanja bio prenizak bit će prenizak i poslije,
// pa se ta razlika nosi naprijed — sve slabije.
func TestIspravakNosiRazlikuPremaMjerenju(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 24)
	postavi(t, &StalniIspravakSati, 0) // staro pravilo: sav ispravak blijedi
	sada := int64(1000)
	nizovi := map[Izvor]Niz{
		{Letva: "gornja", Velicina: "vodostaj"}: ravanNiz(900, sada, 100, 0),
		// Donja stoji 30 cm više nego što model kaže.
		{Letva: "donja", Velicina: "vodostaj"}: ravanNiz(900, sada, 130, 0),
	}
	r := NovoRacunalo(lanac(1, 0, 5, 3), nizovi, sada)
	izdane, _ := r.Prognoziraj("donja", 96, "proba")
	if len(izdane) < 6 {
		t.Fatalf("doseg %d sati", len(izdane))
	}
	// Na +1 h ispravak je gotovo cijeli, na +24 h upravo polovica.
	if d := math.Abs(izdane[1].Vrijednost - (100 + 30*math.Exp2(-1.0/24))); d > 1e-9 {
		t.Errorf("na +1 h %g", izdane[1].Vrijednost)
	}
	if d := math.Abs(izdane[5].Vrijednost - (100 + 30*math.Exp2(-5.0/24))); d > 1e-9 {
		t.Errorf("na +5 h %g", izdane[5].Vrijednost)
	}
}

// Stalna pogreška modela ostaje cijelim dosegom, a prolazna blijedi. Donja
// letva koja danima stoji 30 cm iznad modela stajat će i dalje ondje — da
// ispravak blijedi, prognoza bi od mirne vode napravila val od 30 cm.
func TestStalniIspravakNeBlijedi(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 24)
	sada := int64(1000)
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	donja := Izvor{Letva: "donja", Velicina: "vodostaj"}
	r := NovoRacunalo(lanac(1, 0, 5, 3), map[Izvor]Niz{
		gornja: ravanNiz(900, sada, 100, 0),
		donja:  ravanNiz(900, sada, 130, 0),
	}, sada)
	izdane, _ := r.Prognoziraj("donja", 96, "proba")
	for _, i := range []int{1, 24, 96} {
		if math.Abs(izdane[i].Vrijednost-130) > 1e-9 {
			t.Errorf("stalna pogreška na +%d h: %g, želim 130", i, izdane[i].Vrijednost)
		}
	}
	// Prolazna: model je do jučer pogađao, a u izdanju donja skoči 30 cm.
	m := map[int64]float64{}
	for tt := int64(900); tt < sada; tt++ {
		m[tt] = 100
	}
	m[sada] = 130
	r = NovoRacunalo(lanac(1, 0, 5, 3), map[Izvor]Niz{gornja: ravanNiz(900, sada, 100, 0), donja: NoviNiz(m)}, sada)
	izdane, _ = r.Prognoziraj("donja", 96, "proba")
	if x := izdane[24].Vrijednost; math.Abs(x-(100+30*math.Exp2(-1))) > 1e-9 {
		t.Errorf("prolazna pogreška na +24 h: %g, želim %g", x, 100+30*math.Exp2(-1))
	}
}

// Rupa dulja od dopuštene ne premošćuje se: u međuvremenu val može i doći i
// otići, pa bi pravac kroz nju bio izmišljen.
func TestPrevelikaRupaSeNePremoscuje(t *testing.T) {
	n := NoviNiz(map[int64]float64{100: 10, 100 + NajveciRazmak: 20,
		200: 30, 200 + NajveciRazmak + 1: 40})
	if v, ima := n.U(100 + NajveciRazmak/2); !ima || math.Abs(v-15) > 1e-9 {
		t.Errorf("kratka rupa: %g, %v", v, ima)
	}
	if _, ima := n.U(200 + NajveciRazmak/2); ima {
		t.Error("duga rupa je premoštena")
	}
}

// Račun smije posegnuti samo za onim što je u trenutku izdavanja bilo poznato.
// Kad se prognoza pušta unatrag po arhivi, niz ima i kasnija očitanja — i ako
// se uzme zadnje od njih, čita se iz budućnosti. Aljmašu je tako ispao pomak od
// 287 cm, a izgledalo je kao da produžetak uzvodne letve ne valja.
func TestVrhLancaNeCitaIzBuducnosti(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 0)
	sada := int64(1000)
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	// Niz ide i daleko poslije sata izdavanja, i ondje je posve drugačiji.
	n := ravanNiz(900, sada+500, 100, 1)
	r := NovoRacunalo(lanac(1, 0, 5, 3), map[Izvor]Niz{gornja: n}, sada)
	izdane, err := r.Prognoziraj("donja", 12, "proba")
	if err != nil || len(izdane) != 13 {
		t.Fatalf("doseg %d, %v", len(izdane), err)
	}
	uIzdanju, _ := n.U(sada)
	for i := 5; i < len(izdane); i++ {
		if izdane[i].Vrijednost > uIzdanju+1e-9 {
			t.Fatalf("na +%d h %g, iznad %g poznatog u trenutku izdavanja",
				i, izdane[i].Vrijednost, uIzdanju)
		}
	}
}

// Letva kojoj mjerenje otkaže ne smije zaustaviti lanac: račun je izračuna iz
// njezinih uzvodnih i nastavi dalje. Zato gusti lanac nije samo doseg nego i
// zaliha — kad jedna letva stane, susjedna je pokriva.
func TestLetvaBezMjerenjaNeZaustavljaLanac(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 0)
	sada := int64(1000)
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	srednja := Izvor{Letva: "srednja", Velicina: "vodostaj"}
	donja := Izvor{Letva: "donja", Velicina: "vodostaj"}

	pojasi := map[string][]Pojas{
		"srednja": {{Letva: "srednja", Velicina: "vodostaj", Od: -1000, Do: 1000, Rasap: 2,
			Ulazi: []Ulaz{{Letva: "gornja", Velicina: "vodostaj", PomakH: 3, Sirina: 1, Nagib: 1}}}},
		"donja": {{Letva: "donja", Velicina: "vodostaj", Od: -1000, Do: 1000, Rasap: 3,
			Ulazi: []Ulaz{{Letva: "srednja", Velicina: "vodostaj", PomakH: 4, Sirina: 1, Nagib: 1}}}},
	}
	// Srednja letva ne šalje ništa — telemetrija joj je stala.
	nizovi := map[Izvor]Niz{
		gornja: ravanNiz(900, sada, 100, 1),
		donja:  ravanNiz(900, sada, 100, 1),
	}
	r := NovoRacunalo(pojasi, nizovi, sada)
	izdane, err := r.Prognoziraj("donja", 12, "proba")
	if err != nil {
		t.Fatal(err)
	}
	// Doseg je zbroj kašnjenja obiju karika, iako srednja ne mjeri ništa.
	if len(izdane) < 8 {
		t.Fatalf("doseg %d sati; srednja letva je zaustavila lanac", len(izdane))
	}
	if _, ok := nizovi[srednja]; ok {
		t.Fatal("proba je pogrešno postavljena: srednja letva ipak ima niz")
	}
	// I sama srednja letva mora dati vrijednost, računatu iz gornje.
	v, ok := r.U(srednja, sada)
	if !ok {
		t.Fatal("srednja letva bez mjerenja nije izračunata")
	}
	uGornjoj, _ := nizovi[gornja].U(sada - 3)
	if math.Abs(v.Iznos-uGornjoj) > 1e-9 {
		t.Errorf("srednja izračunata %g, a gornja prije tri sata je %g", v.Iznos, uGornjoj)
	}
	if !v.Prognoza {
		t.Error("izračunata vrijednost nije označena kao računata")
	}
}

// Vrh koji kasni do ZaostatakVrha ne vuče izdanje unatrag: prognoza se izda
// za sat najsvježijeg vrha, a vrhu koji kasni drži se zadnja vrijednost. Vrh
// koji kasni više od toga i dalje određuje sat izdanja.
func TestVrhKojiKasniNeVuceIzdanje(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 0)
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	druga := Izvor{Letva: "druga", Velicina: "vodostaj"}
	vrhovi := map[Izvor]bool{gornja: true, druga: true}
	nizovi := map[Izvor]Niz{gornja: ravanNiz(900, 998, 100, 1), druga: ravanNiz(900, 1000, 50, 0)}
	sada, ok := ZadnjiZajednicki(nizovi, vrhovi, time.Unix(1000*3600, 0))
	if !ok || sada != 1000 {
		t.Fatalf("izdano za %d umjesto 1000", sada)
	}
	r := NovoRacunalo(lanac(1, 0, 1, 3), nizovi, sada)
	izdane, err := r.Prognoziraj("donja", 6, "proba")
	if err != nil || len(izdane) != 7 {
		t.Fatalf("doseg %d, %v", len(izdane), err)
	}
	zadnja, _ := nizovi[gornja].U(998)
	if d := math.Abs(izdane[0].Vrijednost - zadnja); d > 1e-9 {
		t.Errorf("u satu izdanja %g umjesto zadnje javljene %g", izdane[0].Vrijednost, zadnja)
	}

	nizovi[gornja] = ravanNiz(900, 990, 100, 1)
	if sada, _ := ZadnjiZajednicki(nizovi, vrhovi, time.Unix(1000*3600, 0)); sada != 990+ZaostatakVrha {
		t.Errorf("s vrhom deset sati iza izdano za %d umjesto %d", sada, 990+ZaostatakVrha)
	}
}

// ZadnjiZajednicki uzima zadnji sat do sadašnjeg (zaokruženog na puni sat
// kao očitanja): očitanja iz prošlosti daju isti rezultat kao dosad, jedno
// sutrašnje ne pomiče sat izdanja, sva u budućnosti ne daju izdanje, očitanje
// u 9:40 pripada satu 10 i u 9:45 je prihvaćeno, a pomak sata ne smeta.
func TestZadnjiZajednickiDoSadasnjegSata(t *testing.T) {
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	druga := Izvor{Letva: "druga", Velicina: "vodostaj"}
	oba := map[Izvor]bool{gornja: true, druga: true}
	jedan := map[Izvor]bool{gornja: true}

	t.Run("sva u prošlosti", func(t *testing.T) {
		sat := time.Date(2026, 10, 14, 10, 0, 0, 0, time.UTC)
		h := sat.Unix() / 3600
		nizovi := map[Izvor]Niz{gornja: ravanNiz(h-10, h-2, 100, 0), druga: ravanNiz(h-10, h, 80, 0)}
		if got, ok := ZadnjiZajednicki(nizovi, oba, sat.Add(15*time.Minute)); !ok || got != h {
			t.Errorf("got=(%d, %v), želim (%d, true)", got, ok, h)
		}
	})

	t.Run("jedno sutrašnje očitanje", func(t *testing.T) {
		sat := time.Date(2026, 10, 14, 10, 5, 0, 0, time.UTC)
		h := sat.Truncate(time.Hour).Unix() / 3600
		nGornja := NoviNiz(map[int64]float64{h - 1: 100, h: 102, h + 24: 150})
		nDruga := ravanNiz(h-10, h, 80, 0)
		if got, ok := ZadnjiZajednicki(map[Izvor]Niz{gornja: nGornja, druga: nDruga}, oba, sat); !ok || got != h {
			t.Errorf("dva vrha: got=(%d, %v), želim (%d, true)", got, ok, h)
		}
		if got, ok := ZadnjiZajednicki(map[Izvor]Niz{gornja: nGornja}, jedan, sat); !ok || got != h {
			t.Errorf("jedan vrh: got=(%d, %v), želim (%d, true)", got, ok, h)
		}
	})

	t.Run("sva u budućnosti", func(t *testing.T) {
		sat := time.Date(2026, 10, 14, 10, 5, 0, 0, time.UTC)
		h := sat.Truncate(time.Hour).Unix() / 3600
		nizovi := map[Izvor]Niz{gornja: NoviNiz(map[int64]float64{h + 1: 100, h + 24: 110})}
		if got, ok := ZadnjiZajednicki(nizovi, jedan, sat); ok || got != 0 {
			t.Errorf("sva u budućnosti: got=(%d, %v), želim (0, false)", got, ok)
		}
	})

	t.Run("9:40 pripada satu 10 u 9:45, ali ne u 9:25", func(t *testing.T) {
		dan := time.Date(2026, 10, 14, 0, 0, 0, 0, models.Zagreb)
		t0900 := dan.Add(9 * time.Hour)
		t0940 := dan.Add(9*time.Hour + 40*time.Minute)
		sat9 := satOcitanja(t0900.Unix())
		sat10 := satOcitanja(t0940.Unix())
		if sat10 != sat9+1 {
			t.Fatalf("satOcitanja(9:40) = %d, želim %d", sat10, sat9+1)
		}
		nizovi := map[Izvor]Niz{gornja: NoviNiz(map[int64]float64{sat9: 100, sat10: 104})}
		if got, ok := ZadnjiZajednicki(nizovi, jedan, dan.Add(9*time.Hour+45*time.Minute)); !ok || got != sat10 {
			t.Errorf("u 9:45: got=(%d, %v), želim (%d, true)", got, ok, sat10)
		}
		if got, ok := ZadnjiZajednicki(nizovi, jedan, dan.Add(9*time.Hour+25*time.Minute)); !ok || got != sat9 {
			t.Errorf("u 9:25: got=(%d, %v), želim (%d, true)", got, ok, sat9)
		}
	})

	t.Run("pomak sata proljeće i jesen", func(t *testing.T) {
		// Proljetni pomak 29. 3. 2026.: 01:40 CET = 00:40 UTC → sat 01:00 UTC;
		// 04:00 CEST = 02:00 UTC (sat u budućnosti u 01:45 CET).
		pr0140 := time.Date(2026, 3, 29, 0, 40, 0, 0, time.UTC).In(models.Zagreb)
		pr0145 := time.Date(2026, 3, 29, 0, 45, 0, 0, time.UTC).In(models.Zagreb)
		pr0400 := time.Date(2026, 3, 29, 2, 0, 0, 0, time.UTC).In(models.Zagreb)
		h1, h2 := satOcitanja(pr0140.Unix()), satOcitanja(pr0400.Unix())
		nizProljece := map[Izvor]Niz{gornja: NoviNiz(map[int64]float64{h1: 100, h2: 110})}
		if got, ok := ZadnjiZajednicki(nizProljece, jedan, pr0145); !ok || got != h1 {
			t.Errorf("proljeće 01:45 CET: got=(%d, %v), želim (%d, true)", got, ok, h1)
		}

		// Jesenski pomak 25. 10. 2026.: 02:40 CEST (00:40 UTC) i sat kasnije
		// 02:40 CET (01:40 UTC) dva su različita UTC sata.
		jePrvi0240 := time.Date(2026, 10, 25, 0, 40, 0, 0, time.UTC).In(models.Zagreb)
		jePrvi0245 := time.Date(2026, 10, 25, 0, 45, 0, 0, time.UTC).In(models.Zagreb)
		jeDrugi0240 := time.Date(2026, 10, 25, 1, 40, 0, 0, time.UTC).In(models.Zagreb)
		jeDrugi0245 := time.Date(2026, 10, 25, 1, 45, 0, 0, time.UTC).In(models.Zagreb)
		sA, sB := satOcitanja(jePrvi0240.Unix()), satOcitanja(jeDrugi0240.Unix())
		nizJesen := map[Izvor]Niz{gornja: NoviNiz(map[int64]float64{sA: 100, sB: 105})}
		if got, ok := ZadnjiZajednicki(nizJesen, jedan, jePrvi0245); !ok || got != sA {
			t.Errorf("jesen 02:45 CEST: got=(%d, %v), želim (%d, true)", got, ok, sA)
		}
		if got, ok := ZadnjiZajednicki(nizJesen, jedan, jeDrugi0245); !ok || got != sB {
			t.Errorf("jesen 02:45 CET: got=(%d, %v), želim (%d, true)", got, ok, sB)
		}
	})
}

// Vrh s tuđom prognozom ne stoji na zadnjem mjerenju: zadnjem mjerenju dodaje
// se hod tuđe prognoze od sata izdavanja, a njezina razina ne smeta.
func TestVrhSlijediTuduPrognozu(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 0)
	sada := int64(1000)
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	nizovi := map[Izvor]Niz{gornja: ravanNiz(900, sada, 100, 0)} // stoji na 100
	r := NovoRacunalo(lanac(1, 0, 2, 3), nizovi, sada)
	// Tuđa prognoza je 40 cm viša od našeg mjerenja i raste 2 cm na sat.
	r.PostaviBuducnostVrha(gornja, NizIzTocaka(map[int64]float64{sada - 2: 136, sada + 24: 188}))
	izdane, err := r.Prognoziraj("donja", 12, "proba")
	if err != nil {
		t.Fatal(err)
	}
	// donja(t) = gornja(t-2); gornja(sada+k) = 100 + 2k
	for _, i := range izdane {
		k := i.Ciljni - 2 - sada
		treba := 100.0
		if k > 0 {
			treba += 2 * float64(k)
		}
		if math.Abs(i.Vrijednost-treba) > 1e-9 {
			t.Fatalf("u %+d h %g umjesto %g", i.Ciljni-sada, i.Vrijednost, treba)
		}
	}
}

// Letva u lancu koja kasni sat za satom izdavanja ispravlja se od svog zadnjeg
// mjerenja. Bez toga bi u satu izdavanja ostao goli model.
func TestIspravakOdZadnjegMjerenjaKadLetvaKasni(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 48)
	sada := int64(1000)
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	donja := Izvor{Letva: "donja", Velicina: "vodostaj"}
	nizovi := map[Izvor]Niz{
		gornja: ravanNiz(900, sada, 100, 0),  // model donje daje 100
		donja:  ravanNiz(900, sada-1, 60, 0), // a donja stoji na 60 i kasni sat
	}
	r := NovoRacunalo(lanac(1, 0, 1, 3), nizovi, sada)
	izdane, err := r.Prognoziraj("donja", 6, "proba")
	if err != nil {
		t.Fatal(err)
	}
	if v := izdane[0].Vrijednost; math.Abs(v-60) > 1 {
		t.Errorf("u satu izdavanja %g, a letva stoji na 60 — ispravak nije uzet", v)
	}
}

// U nepovezanom pojasu prognoze nema: Tikveš pri maloj vodi ne slijedi Dunav,
// pa se ne smije ni nagađati iz susjednog pojasa. Kad voda naraste u povezani
// pojas, prognoza se izdaje.
func TestNepovezanPojasNeDajePrognozu(t *testing.T) {
	pojasi := map[string][]Pojas{
		"donja": {
			{Letva: "donja", Velicina: "vodostaj", Od: -1000, Do: 100, Nepovezan: true,
				Ulazi: []Ulaz{{Letva: "gornja", Velicina: "vodostaj", PomakH: 1, Nagib: 1}}, R: 0.1, Rasap: 20, Sati: 5000},
			{Letva: "donja", Velicina: "vodostaj", Od: 100, Do: 1000,
				Ulazi: []Ulaz{{Letva: "gornja", Velicina: "vodostaj", PomakH: 1, Nagib: 1}}, R: 0.95, Rasap: 5, Sati: 5000},
		},
	}
	gornja := Izvor{"gornja", "vodostaj"}
	donja := Izvor{"donja", "vodostaj"}
	// Gornja stoji na 50 cm: nepovezano.
	r := NovoRacunalo(pojasi, map[Izvor]Niz{gornja: ravanNiz(0, 100, 50, 0), donja: ravanNiz(0, 100, 30, 0)}, 100)
	izdane, err := r.Prognoziraj("donja", 24, "proba")
	if err != nil {
		t.Fatal(err)
	}
	if len(izdane) != 1 {
		t.Errorf("nepovezana letva dobila je %d sati prognoze, a smije samo sat izdanja", len(izdane))
	}
	// Nepovezano, a donja se očitava rijetko: zadnje očitanje dva dana staro
	// stoji kao sidro, sedam dana staro više ne.
	r = NovoRacunalo(pojasi, map[Izvor]Niz{gornja: ravanNiz(0, 100, 50, 0), donja: ravanNiz(0, 52, 30, 0)}, 100)
	izdane, _ = r.Prognoziraj("donja", 24, "proba")
	if len(izdane) != 1 || izdane[0].Ciljni != 100 || izdane[0].Vrijednost != 30 {
		t.Errorf("rijetko očitavana nepovezana letva: %+v, želim jedno sidro od 30 cm u satu izdanja", izdane)
	}
	r = NovoRacunalo(pojasi, map[Izvor]Niz{gornja: ravanNiz(0, 100, 50, 0), donja: ravanNiz(0, 100-ZaostatakSidra-1, 30, 0)}, 100)
	if izdane, _ = r.Prognoziraj("donja", 24, "proba"); len(izdane) != 0 {
		t.Errorf("prestaro očitanje dalo je sidro: %+v", izdane)
	}
	// Gornja na 300 cm: povezano, prognoza ide.
	r = NovoRacunalo(pojasi, map[Izvor]Niz{gornja: ravanNiz(0, 100, 300, 0), donja: ravanNiz(0, 100, 300, 0)}, 100)
	if izdane, _ = r.Prognoziraj("donja", 24, "proba"); len(izdane) < 10 {
		t.Errorf("povezana letva dobila je samo %d sati prognoze", len(izdane))
	}
}

// Kad letva raste, dolazi val: stalni dio se ne nosi, nego sav ispravak
// blijedi, jer pogreška od prije vala u valu više ne vrijedi.
func TestStalniIspravakNeUValu(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 24)
	sada := int64(1000)
	m := map[int64]float64{}
	g := map[int64]float64{}
	for tt := int64(900); tt <= sada; tt++ {
		g[tt] = 100
		m[tt] = 130 // stalno 30 cm iznad modela
		if tt > sada-24 {
			m[tt] = 130 + float64(tt-(sada-24))*2 // zadnji dan raste 2 cm na sat
		}
	}
	r := NovoRacunalo(lanac(1, 0, 5, 3), map[Izvor]Niz{
		{Letva: "gornja", Velicina: "vodostaj"}: NoviNiz(g),
		{Letva: "donja", Velicina: "vodostaj"}:  NoviNiz(m),
	}, sada)
	izdane, _ := r.Prognoziraj("donja", 96, "proba")
	r0 := m[sada] - 100
	if x := izdane[24].Vrijednost; math.Abs(x-(100+r0*math.Exp2(-1))) > 1e-9 {
		t.Errorf("u valu na +24 h %g, želim %g (sav ispravak blijedi)", x, 100+r0*math.Exp2(-1))
	}
}

// Kašnjenje koje nije cijeli broj sati čita ulaz između dva susjedna sata,
// pravocrtno. Kad ijedan od ta dva sata nema vrijednosti, nema ni ulaza.
func TestUlazUPomakuIzmeduSati(t *testing.T) {
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	r := NovoRacunalo(lanac(1, 0, 5, 3), map[Izvor]Niz{gornja: ravanNiz(900, 1000, 100, 1)}, 1000)
	for _, s := range []struct {
		t     int64
		pomak float64
		want  float64
		ima   bool
	}{
		{950, 2, 148, true},
		{950, 2.5, 147.5, true},
		{950, 2.25, 147.75, true},
		{901, 2.5, 0, false}, // ni bliži sat nema vrijednosti
		{902, 2.5, 0, false}, // bliži ima, dalji ne
	} {
		v, ima := r.uPomaku(gornja, s.t, s.pomak, 1)
		if ima != s.ima || math.Abs(v.Iznos-s.want) > 1e-9 {
			t.Errorf("sat %d, pomak %g: %+v %v, želim %g %v", s.t, s.pomak, v, ima, s.want, s.ima)
		}
	}
}
