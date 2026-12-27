package prognoza

import (
	"reflect"
	"testing"
	"time"
)

// Pragovi su koliko padne u prosjeku tri puta, jednom godišnje i jednom u
// pet godina; razina se bira po najvišem pragu koji je prijeđen.
func TestKisaSlivova(t *testing.T) {
	n := DnevniNiz{}
	// 20 godina: svaki dan 1 mm, a 3., 1. i 0,2 puta godišnje sve jače kiše
	for d := int64(0); d < 20*365; d++ {
		n[d] = 1
	}
	for g := int64(0); g < 20; g++ {
		n[g*365+100] = 30 // 20 dana
		n[g*365+200] = 30
		n[g*365+300] = 30
		n[g*365+50] = 60 // jednom godišnje
	}
	for g := int64(0); g < 4; g++ {
		n[g*5*365+150] = 120 // jednom u pet godina
	}
	p, ok := PragoviIzNiza(n)
	if !ok {
		t.Fatal("niz od 20 godina mora dati pragove")
	}
	if p.Dan1[0] < 25 || p.Dan1[1] < 55 || p.Dan1[2] < 100 {
		t.Errorf("pragovi jednog dana %v", p.Dan1)
	}
	if _, ok := PragoviIzNiza(DnevniNiz{1: 1}); ok {
		t.Error("kratki niz ne smije dati pragove")
	}

	pragovi := map[string]PragoviKise{"A": p}
	slucaj := func(n DnevniNiz) StanjeSliva {
		for _, st := range StanjeSlivova(map[string]DnevniNiz{OborinaKljuc("A"): n}, pragovi) {
			if st.Sliv == "A" {
				return st
			}
		}
		t.Fatal("nema međusliva A")
		return StanjeSliva{}
	}
	if st := slucaj(DnevniNiz{0: 2, -1: 1, -2: 0, 1: 3, 2: 1}); st.Razina != 0 || st.Palo72 != 3 || st.Dolazi48 != 4 {
		t.Errorf("obična kiša: %+v", st)
	}
	if st := slucaj(DnevniNiz{0: 70, -1: 1, -2: 0, 1: 0, 2: 0}); st.Razina != 2 || st.Zasto != "palo u zadnja 24 sata" {
		t.Errorf("jaka pala kiša: razina %d, %q", st.Razina, st.Zasto)
	}
	// ništa još nije palo, ali dolazi: upozorenje unaprijed
	if st := slucaj(DnevniNiz{0: 5, -1: 0, -2: 0, 1: 60, 2: 70}); st.Razina == 0 || st.Zasto != "palo i očekuje se u 72 sata" {
		t.Errorf("kiša koja dolazi: razina %d, %q", st.Razina, st.Zasto)
	}
	if st := slucaj(DnevniNiz{}); st.Ima || st.Razina != 0 {
		t.Errorf("bez podataka nema upozorenja: %+v", st)
	}
	if len(slucaj(DnevniNiz{0: 1}).Letve) == 0 {
		t.Error("međusliv A mora imati letve u prognozi")
	}
}

// ocistiPragove počinje test s praznom zalihom pragova i vraća zatečenu kad
// test završi.
func ocistiPragove(t *testing.T) {
	t.Helper()
	z := &pragoviPredmemorija
	z.Lock()
	dan, pragovi, praznoDo := z.dan, z.pragovi, z.praznoDo
	z.dan, z.pragovi, z.praznoDo = "", nil, time.Time{}
	z.Unlock()
	t.Cleanup(func() {
		z.Lock()
		z.dan, z.pragovi, z.praznoDo = dan, pragovi, praznoDo
		z.Unlock()
	})
}

// Pragovi se računaju iz dnevne kiše točaka međusliva u arhivi, samo za
// međuslivove s dovoljno dugim nizom i samo jednom na dan: drugi poziv istog
// dana vraća već izračunate i ne dira arhivu. Arhiva koja se ne da pročitati
// je greška.
func TestPragoviSlivovaJednomNaDan(t *testing.T) {
	ocistiPragove(t)
	arhiva, _ := arhivaUDatoteci(t)
	upisiDnevne(t, arhiva, "tocka-a", "oborina", 11*365, kisaIzmisljena)
	upisiDnevne(t, arhiva, "tocka-b", "oborina", 100, kisaIzmisljena) // prekratko
	tocke := []OborinskaTocka{{Code: "tocka-a", Sliv: "A", Tezina: 1}, {Code: "tocka-b", Sliv: "B", Tezina: 1}}

	pragovi, err := PragoviSlivova(arhiva, tocke)
	if err != nil {
		t.Fatal(err)
	}
	ob, err := DnevneOborine(arhiva, tocke)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := PragoviIzNiza(ob[OborinaKljuc("A")])
	if len(pragovi) != 1 || !reflect.DeepEqual(pragovi["A"], want) {
		t.Errorf("pragovi %+v, želim samo A: %+v", pragovi, want)
	}

	danas := time.Now().Format("2006-01-02")
	arhiva.Close()
	ponovo, err := PragoviSlivova(arhiva, tocke)
	if time.Now().Format("2006-01-02") != danas {
		t.Skip("ponoć je prošla usred testa")
	}
	if err != nil || !reflect.DeepEqual(ponovo, pragovi) {
		t.Errorf("drugi poziv istog dana: %+v, %v — želim zapamćene pragove", ponovo, err)
	}

	ocistiPragove(t)
	if p, err := PragoviSlivova(arhiva, tocke); err == nil {
		t.Errorf("zatvorena arhiva bez greške: %+v", p)
	}
}

// Kiša po danima: od prekjučer do prekosutra, a dan koji niz nema ostaje
// označen kao nepoznat (ne kao 0 mm)
func TestKisaSlivaPoDanima(t *testing.T) {
	st := kisaSliva(DnevniNiz{-2: 18.04, -1: 33, 0: 0.96, 2: 15})
	if st.Dani != [5]float64{18, 33, 1, 0, 15} || st.ImaDan != [5]bool{true, true, true, false, true} {
		t.Errorf("dani %v, ima %v", st.Dani, st.ImaDan)
	}
	if st.Palo72 != 52 || st.Dolazi48 != 0 {
		t.Errorf("bez sutrašnjeg dana očekivano se ne zbraja: 72 h %v, 48 h %v", st.Palo72, st.Dolazi48)
	}
}

// Kiša za 6 dana zbraja dane 1–6; kad izdanju fali neki dan, zbroja nema
// (ne piše se zbroj manje dana kao da je 6)
func TestKisaSlivaSestDana(t *testing.T) {
	n := DnevniNiz{-1: 9, 0: 9, 1: 1, 2: 2, 3: 3, 4: 4, 5: 5, 6: 6.04, 7: 50}
	if st := kisaSliva(n); !st.ImaDolazi6 || st.Dolazi6 != 21 {
		t.Errorf("6 dana: %v (%v)", st.Dolazi6, st.ImaDolazi6)
	}
	delete(n, 4)
	if st := kisaSliva(n); st.ImaDolazi6 || st.Dolazi6 != 0 {
		t.Errorf("bez četvrtog dana: %v (%v)", st.Dolazi6, st.ImaDolazi6)
	}
	if DaniKiseUnaprijed != 6 {
		t.Errorf("dana unaprijed: %d", DaniKiseUnaprijed)
	}
}

// Treći dan unaprijed ne ulazi u očekivanih 48 h ni u razinu, ali se pamti,
// da kartica može reći da kiša dolazi odmah iza 48 sati
func TestKisaSlivaPoslije48(t *testing.T) {
	st := kisaSliva(DnevniNiz{-2: 1, -1: 0, 0: 24, 1: 0, 2: 0, 3: 25.04})
	if st.Dolazi48 != 0 || st.Poslije48 != 25 || !st.ImaPoslije48 {
		t.Errorf("48 h %v, poslije %v (%v)", st.Dolazi48, st.Poslije48, st.ImaPoslije48)
	}
	if st := kisaSliva(DnevniNiz{0: 1, 1: 2}); st.ImaPoslije48 {
		t.Error("bez trećeg dana nema ni kiše poslije 48 h")
	}
}

// Nepotpun zbroj za 72 h ili 48 h nije 0 mm niti djelomični zbroj: zastavice
// ImaPalo72 i ImaDolazi48 su false, razina se računa samo iz potpunih zbrojeva,
// a NepotpunaOcjena javlja kad rupa ne dopušta isključiti višu razinu.
func TestKisaSlivaNepotpuniZbrojevi(t *testing.T) {
	p := PragoviKise{Dan1: [3]float64{30, 50, 80}, Dan3: [3]float64{40, 60, 100}, Godina: 30}
	sliv := func(n DnevniNiz, prag PragoviKise) StanjeSliva {
		for _, st := range StanjeSlivova(map[string]DnevniNiz{OborinaKljuc("A"): n}, map[string]PragoviKise{"A": prag}) {
			if st.Sliv == "A" {
				return st
			}
		}
		t.Fatal("nema međusliva A")
		return StanjeSliva{}
	}

	// Pravih 0 mm: oba zbroja su poznata, razina 0, ocjena potpuna
	nula := sliv(DnevniNiz{-2: 0, -1: 0, 0: 0, 1: 0, 2: 0}, p)
	if !nula.Ima || !nula.ImaPalo72 || !nula.ImaDolazi48 || nula.Palo72 != 0 || nula.Dolazi48 != 0 || nula.Razina != 0 || nula.NepotpunaOcjena() {
		t.Errorf("pravih 0 mm: %+v", nula)
	}

	// Sutra 60 mm, a prekosutra (2) nedostaje: poznati dani (danas 5 + sutra 60 = 65 >= 60)
	// dižu narančasto (razina 2, isto kao kad prekosutra vrijedi 0), dok je 48 h nepotpun
	sutraJako := sliv(DnevniNiz{-2: 0, -1: 0, 0: 5, 1: 60}, p)
	if sutraJako.ImaDolazi48 || sutraJako.Dolazi48 != 0 || !sutraJako.ImaPalo72 {
		t.Errorf("sutra 60 mm bez prekosutra (zbrojevi): %+v", sutraJako)
	}
	if sutraJako.Razina != 2 || sutraJako.Zasto != "palo i očekuje se u 72 sata" || sutraJako.Ucestalost == "" || !sutraJako.NepotpunaOcjena() {
		t.Errorf("sutra 60 mm bez prekosutra (razina): %+v", sutraJako)
	}

	// Jučer (-1) nedostaje, a danas (25) i prekjučer (35) zajedno prelaze prag 60 mm:
	// diže narančasto (razina 2), dok je 72 h nepotpun
	bezJucerJako := sliv(DnevniNiz{-2: 35, 0: 25, 1: 0, 2: 0}, p)
	if bezJucerJako.ImaPalo72 || bezJucerJako.Palo72 != 0 || !bezJucerJako.ImaDolazi48 {
		t.Errorf("bez jučer s jakom kišom (zbrojevi): %+v", bezJucerJako)
	}
	if bezJucerJako.Razina != 2 || bezJucerJako.Zasto != "palo u zadnja 72 sata" || bezJucerJako.Ucestalost == "" || !bezJucerJako.NepotpunaOcjena() {
		t.Errorf("bez jučer s jakom kišom (razina): %+v", bezJucerJako)
	}

	// Nedostaju dani (-2 i 2), a poznati dani ne prelaze nijedan prag: razina 0 i napomena
	rupa := sliv(DnevniNiz{-1: 10, 0: 10, 1: 10}, p)
	if rupa.ImaPalo72 || rupa.ImaDolazi48 || rupa.Palo72 != 0 || rupa.Dolazi48 != 0 {
		t.Errorf("nepotpuni zbrojevi: %+v", rupa)
	}
	if rupa.Razina != 0 || rupa.Zasto != "" || !rupa.NepotpunaOcjena() {
		t.Errorf("razina ispod praga s rupom: razina=%d zasto=%q nepotpuna=%v", rupa.Razina, rupa.Zasto, rupa.NepotpunaOcjena())
	}

	// Svi dani poznati: zbrojevi i razina jednaki kao na osnovici
	potpuno := sliv(DnevniNiz{-2: 15, -1: 20, 0: 10, 1: 15, 2: 10}, p)
	if !potpuno.ImaPalo72 || !potpuno.ImaDolazi48 || potpuno.Palo72 != 45 || potpuno.Dolazi48 != 25 ||
		potpuno.Razina != 1 || potpuno.Zasto != "palo u zadnja 72 sata" || potpuno.NepotpunaOcjena() {
		t.Errorf("svi dani poznati: %+v", potpuno)
	}

	// 24 h diže na crveno (najviša razina): unatoč rupi u -2 viša razina ne postoji
	crveno := sliv(DnevniNiz{-1: 5, 0: 90, 1: 5, 2: 5}, p)
	if crveno.Razina != 3 || crveno.ImaPalo72 || !crveno.ImaDolazi48 || crveno.NepotpunaOcjena() {
		t.Errorf("crveno s rupom u -2: %+v", crveno)
	}

	// Samo pragovi za 1 dan (Dan3 su 0): rupa u 72 h ne utječe na razinu
	samoDan1 := sliv(DnevniNiz{0: 10}, PragoviKise{Dan1: [3]float64{30, 50, 80}, Godina: 30})
	if samoDan1.NepotpunaOcjena() {
		t.Errorf("bez Dan3 pragova ne treba označiti nepotpunu ocjenu: %+v", samoDan1)
	}

	// Bez podataka uživo (!Ima): nije nepotpuna ocjena nego nema podataka
	if sliv(DnevniNiz{}, p).NepotpunaOcjena() {
		t.Error("bez podataka uživo NepotpunaOcjena mora biti false")
	}
}

// Kiša sljedeća 72 sata daje razinu pragovima triju dana. Boja međusliva je
// i dalje od 48 h, a rečenica za karticu piše se samo kad bi 72 h dalo
// višu razinu od boje. Brojke su izmišljene.
func TestDolazi72(t *testing.T) {
	p := PragoviKise{Dan1: [3]float64{30, 45, 70}, Dan3: [3]float64{40, 60, 90}}
	sliv := func(n DnevniNiz, razina int) StanjeSliva {
		st := kisaSliva(n)
		st.Pragovi = p
		st.Razina, _, _ = razinaKise(p, st.Palo24, st.Palo72, st.Palo24+st.Dolazi48)
		if razina > st.Razina {
			st.Razina = razina // razina koja se drži iz ranijih izdanja
		}
		return st
	}
	for _, c := range []struct {
		ime      string
		n        DnevniNiz
		razina   int // zadržana razina, 0 kad je nema
		zeli     int
		mm       float64
		recenica string
	}{
		{"treći dan diže preko žutog", DnevniNiz{-2: 0, -1: 0, 0: 2, 1: 10, 2: 12, 3: 25.04}, 0, 1, 47, "U sljedeća 72 h dolazi 47 mm, više nego što ondje prosječno padne tri puta godišnje."},
		{"preko narančastog", DnevniNiz{-2: 0, -1: 0, 0: 2, 1: 10, 2: 12, 3: 45}, 0, 2, 67, "U sljedeća 72 h dolazi 67 mm, više nego što ondje prosječno padne jednom godišnje."},
		{"preko crvenog, a boja je žuta", DnevniNiz{-2: 0, -1: 0, 0: 2, 1: 30, 2: 20, 3: 45}, 0, 3, 95, "U sljedeća 72 h dolazi 95 mm, više nego što ondje prosječno padne jednom u pet godina."},
		{"ista razina kao boja", DnevniNiz{-2: 0, -1: 0, 0: 2, 1: 30, 2: 10, 3: 5}, 0, 1, 45, ""},
		{"boja se drži na višoj", DnevniNiz{-2: 0, -1: 0, 0: 2, 1: 10, 2: 12, 3: 45}, 2, 2, 67, ""},
		{"ispod žutog", DnevniNiz{-2: 0, -1: 0, 0: 2, 1: 10, 2: 12, 3: 10}, 0, 0, 32, ""},
		{"bez trećeg dana", DnevniNiz{-2: 0, -1: 0, 0: 2, 1: 30, 2: 30}, 0, 0, 0, ""},
		{"bez drugog dana", DnevniNiz{-2: 0, -1: 0, 0: 2, 1: 30, 3: 30}, 0, 0, 0, ""},
	} {
		st := sliv(c.n, c.razina)
		if r, mm := Dolazi72(st); r != c.zeli || mm != c.mm {
			t.Errorf("%s: razina %d, %v mm; želim %d, %v mm", c.ime, r, mm, c.zeli, c.mm)
		}
		if got := NapomenaDolazi72(st); got != c.recenica {
			t.Errorf("%s: %q", c.ime, got)
		}
	}
	bez := kisaSliva(DnevniNiz{0: 2, 1: 30, 2: 30, 3: 30}) // pragova nema
	if r, _ := Dolazi72(bez); r != 0 || NapomenaDolazi72(bez) != "" {
		t.Errorf("bez pragova: razina %d", r)
	}
}
