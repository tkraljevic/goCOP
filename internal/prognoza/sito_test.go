package prognoza

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// donjiBrodUKvaru: Donji Brod 22. 10. automatski raste od 400 cm po centimetar
// na sat; u 3 h jedan sat odskoči na 900 cm, a od 10 do 15 h uređaj se drži
// oko 1500 cm. U 12:10 letvu je očitao čovjek.
func donjiBrodUKvaru(t *testing.T, k PrepoznavacKvarova) *Sito {
	t.Helper()
	db := praznaOcitanjaRacuna(t)
	if _, err := db.Exec(`INSERT INTO stations VALUES ('d', 'donji-brod')`); err != nil {
		t.Fatal(err)
	}
	upisi := func(kad time.Time, cm int, izvor string) {
		// u bazi čvora vrijeme očitanja stoji u UTC-u
		if _, err := db.Exec(`INSERT INTO readings (station_id, measured_at, level_cm, source) VALUES ('d', ?, ?, ?)`, kad.UTC(), cm, izvor); err != nil {
			t.Fatal(err)
		}
	}
	for h := range 24 {
		cm := 400 + h
		switch {
		case h == 3:
			cm = 900
		case h >= 10 && h <= 15:
			cm = 1500 + h
		}
		upisi(satDB(h), cm, models.ReadingSourceImport)
	}
	upisi(satDB(12).Add(10*time.Minute), 405, models.ReadingSourceManual)
	return NovoSito(db, nil, k)
}

func satiSita(p Prosijano) []int64 { return slices.Sorted(maps.Keys(p.izbaceni)) }

// Sito izbaci ono što i lanac: lažni skok i sate kvara koji potvrđuje susjedna
// letva. Bez prepoznavača kvarova ostaje samo skok, a razdoblje se poštuje.
func TestSitoIzbaciSkokIKvar(t *testing.T) {
	ctx := context.Background()
	k := &kvaroviZadani{kvarovi: []plato.Kvar{{Vrsta: plato.Odskocio, Od: satDB(10), Do: satDB(15), Cm: 1512, ImaPrije: true, Prije: 409,
		Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 2}}}}
	izbaceni, err := donjiBrodUKvaru(t, k).Prosij(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{satOd(satDB(3))}
	for h := 10; h <= 15; h++ {
		want = append(want, satOd(satDB(h)))
	}
	if !slices.Equal(satiSita(izbaceni), want) {
		t.Errorf("izbačeni sati %v, želim %v", satiSita(izbaceni), want)
	}
	// očitanje pripada najbližem punom satu, kao u lancu
	if !izbaceni.Izbaceno(satDB(3).Add(20*time.Minute)) || izbaceni.Izbaceno(satDB(3).Add(40*time.Minute)) {
		t.Error("sat očitanja nije najbliži puni sat")
	}
	if !izbaceni.Gledano(satDB(23)) || izbaceni.Gledano(satDB(24)) || izbaceni.Izbacenih() != 7 {
		t.Errorf("sito je gledalo sate 0–23 h, a izbacilo 7: %d", izbaceni.Izbacenih())
	}
	samoSkok, err := donjiBrodUKvaru(t, nil).Prosij(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil || !slices.Equal(satiSita(samoSkok), want[:1]) {
		t.Errorf("bez prepoznavača kvarova %v %v", satiSita(samoSkok), err)
	}
	doDevet, err := donjiBrodUKvaru(t, k).Prosij(ctx, "donji-brod", satDB(0), satDB(9))
	if err != nil || !slices.Equal(satiSita(doDevet), want[:1]) || len(k.dobio) != 9 {
		t.Errorf("do 9 h: %v %v, prepoznavač je dobio %d točaka", satiSita(doDevet), err, len(k.dobio))
	}
}

// Kvar koji susjedna letva ne potvrđuje lanac uzima, pa ga ne izbaci ni sito;
// baza koja se ne da čitati daje grešku.
func TestSitoKaoLanac(t *testing.T) {
	ctx := context.Background()
	k := &kvaroviZadani{kvarovi: []plato.Kvar{{Vrsta: plato.Odskocio, Od: satDB(10), Do: satDB(15), Cm: 1512, Skokom: true}}}
	s := donjiBrodUKvaru(t, k)
	izbaceni, err := s.Prosij(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil || izbaceni.Izbacenih() != 1 || !izbaceni.Izbaceno(satDB(3)) {
		t.Errorf("bez potvrde susjeda %v %v", satiSita(izbaceni), err)
	}
	sati, err := s.o.ucitajSirovo(ctx, "donji-brod", satDB(0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	for h := range 24 {
		if _, uLancu := sati[satOd(satDB(h))]; uLancu == izbaceni.Izbaceno(satDB(h)) {
			t.Errorf("sat %d h: lanac ga uzima %v, sito ga izbacuje %v", h, uLancu, izbaceni.Izbaceno(satDB(h)))
		}
	}
	_ = s.o.Ocitanja.Close() // namjerno zatvorena: čitanje mora javiti grešku
	if _, err := s.Prosij(ctx, "donji-brod", satDB(0), satDB(23)); err == nil {
		t.Error("zatvorena baza nije javila grešku")
	}
}

// Sito uz gornju granicu letve (najviši zabilježeni 700 cm) izbaci sate u
// kojima je uređaj iznad nje i bez prepoznavača kvarova, kao lanac.
func TestSitoIzbaciIznadGraniceLetve(t *testing.T) {
	s := donjiBrodUKvaru(t, nil).SGranicom(func(_ context.Context, letva string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm}, letva == "donji-brod"
	})
	izbaceni, err := s.Prosij(context.Background(), "donji-brod", satDB(0), satDB(23))
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{satOd(satDB(3))}
	for h := 10; h <= 15; h++ {
		want = append(want, satOd(satDB(h)))
	}
	if !slices.Equal(satiSita(izbaceni), want) {
		t.Errorf("izbačeni sati %v, želim %v", satiSita(izbaceni), want)
	}
}

// Kvar koji lanac uzima (susjedna letva ga ne potvrđuje, ili je uređaj
// vjerojatno na dnu mjerila) sito ne izbaci, ali mu sate javi kao sate u
// kvaru, za srednjak dana. Lažni skok nije kvar, a sito bez prepoznavača
// kvarova ne javlja ni jedan sat u kvaru.
func TestSitoJavljaSateSvakogKvara(t *testing.T) {
	ctx := context.Background()
	k := &kvaroviZadani{kvarovi: []plato.Kvar{
		{Vrsta: plato.Zaglavljen, Od: satDB(10), Do: satDB(12), Cm: 1510, Skokom: true},
		{Vrsta: plato.Zaglavljen, Od: satDB(13), Do: satDB(15), Cm: 1513, NaDnu: true, Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 30}},
	}}
	p, err := donjiBrodUKvaru(t, k).Prosij(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil {
		t.Fatal(err)
	}
	if p.Izbacenih() != 1 || !p.Izbaceno(satDB(3)) {
		t.Errorf("izbačeni sati %v, želim samo lažni skok", satiSita(p))
	}
	for h := range 24 {
		if u := h >= 10 && h <= 15; p.UKvaru(satDB(h)) != u {
			t.Errorf("sat %d h: u kvaru %v, želim %v", h, p.UKvaru(satDB(h)), u)
		}
	}
	bez, err := donjiBrodUKvaru(t, nil).Prosij(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil || bez.UKvaru(satDB(12)) {
		t.Errorf("bez prepoznavača kvarova sat 12 h u kvaru %v %v", bez.UKvaru(satDB(12)), err)
	}
}

// Svježa arhiva dobiva samo kvarove čije sate lanac ne uzima jer ih je
// potvrdila susjedna letva: bez nepotvrđenog, bez „dna mjerila” i bez ručne
// oznake. Baza koja se ne da čitati daje grešku.
func TestSitoPotvrdjeniKvarovi(t *testing.T) {
	ctx := context.Background()
	susjed := &plato.Pomak{Letva: "gornji-brod", Cm: 2}
	potvrdjen := plato.Kvar{Vrsta: plato.Odskocio, Od: satDB(10), Do: satDB(12), Cm: 1511, Susjed: susjed}
	k := &kvaroviZadani{kvarovi: []plato.Kvar{
		potvrdjen,
		{Vrsta: plato.Zaglavljen, Od: satDB(13), Do: satDB(14), Cm: 1513, Skokom: true},
		{Vrsta: plato.Zaglavljen, Od: satDB(15), Do: satDB(15), Cm: 1515, NaDnu: true, Susjed: susjed},
		{Vrsta: plato.Zaglavljen, Od: satDB(16), Do: satDB(18), Oznaka: &plato.Oznaka{}},
	}}
	sito := donjiBrodUKvaru(t, k)
	kvarovi, err := sito.PotvrdjeniKvarovi(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil || len(kvarovi) != 1 || !kvarovi[0].Od.Equal(potvrdjen.Od) || !kvarovi[0].Do.Equal(potvrdjen.Do) {
		t.Errorf("potvrđeni kvarovi %+v %v, želim samo onaj od 10 do 12 h", kvarovi, err)
	}
	// lažni skok u 3 h prepoznavač kvarova ne vidi, kao u lancu
	for _, tocka := range k.dobio {
		if tocka.Kad.Equal(satDB(3)) {
			t.Error("prepoznavač kvarova dobio je i lažni skok")
		}
	}
	if _, err := NovoSito(zatvorenaArhiva(t), nil, k).PotvrdjeniKvarovi(ctx, "donji-brod", satDB(0), satDB(23)); err == nil {
		t.Error("baza koja se ne da čitati prošla je bez greške")
	}
	// greška prepoznavanja se vraća: svježa arhiva ne smije misliti da kvara nema
	k.greska = errors.New("arhiva zauzeta")
	if kvarovi, err := sito.PotvrdjeniKvarovi(ctx, "donji-brod", satDB(0), satDB(23)); err == nil || kvarovi != nil {
		t.Errorf("greška prepoznavanja: %+v %v", kvarovi, err)
	}
	if kvarovi, err := NovoSito(zatvorenaArhiva(t), nil, nil).PotvrdjeniKvarovi(ctx, "donji-brod", satDB(0), satDB(23)); err != nil || kvarovi != nil {
		t.Errorf("bez prepoznavača: %+v %v", kvarovi, err)
	}
}

// kvaroviUzUcenje su zadani kvarovi prepoznavača koji ne čeka učenje.
type kvaroviUzUcenje struct {
	*kvaroviZadani
	naucena bool
}

func (k kvaroviUzUcenje) Naucena(string) bool { return k.naucena }

// Dok letva nije naučena, prepoznavač stranice zna samo ručne oznake, pa
// potvrđenih kvarova nema, a baza se i ne čita. Naučena letva čita se kao
// i inače.
func TestSitoPotvrdjeniKvaroviPrijeUcenja(t *testing.T) {
	ctx := context.Background()
	k := &kvaroviZadani{kvarovi: []plato.Kvar{{Vrsta: plato.Odskocio, Od: satDB(10), Do: satDB(12), Cm: 1511, Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 2}}}}
	if kvarovi, err := NovoSito(zatvorenaArhiva(t), nil, kvaroviUzUcenje{k, false}).PotvrdjeniKvarovi(ctx, "donji-brod", satDB(0), satDB(23)); err != nil || kvarovi != nil {
		t.Errorf("nenaučena letva: %+v %v", kvarovi, err)
	}
	if _, err := NovoSito(zatvorenaArhiva(t), nil, kvaroviUzUcenje{k, true}).PotvrdjeniKvarovi(ctx, "donji-brod", satDB(0), satDB(23)); err == nil {
		t.Error("naučena letva: baza se nije čitala")
	}
}

// OznacenKvar javlja pokriva li neka ručna oznaka kvara zadani trenutak,
// razlikujući otvorenu oznaku, zatvorenu oznaku i vrijeme izvan nje.
func TestProsijanoOznacenKvar(t *testing.T) {
	ctx := context.Background()
	zatvorena := plato.Oznaka{ID: "z1", Od: satDB(10), Do: satDB(12)}
	otvorena := plato.Oznaka{ID: "o1", Od: satDB(18)}
	k := &kvaroviZadani{kvarovi: []plato.Kvar{
		{Vrsta: plato.Zaglavljen, Od: satDB(10), Do: satDB(12), Oznaka: &zatvorena},
		{Vrsta: plato.Zaglavljen, Od: satDB(18), Do: satDB(23), Traje: true, Oznaka: &otvorena},
	}}
	p, err := donjiBrodUKvaru(t, k).Prosij(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil {
		t.Fatalf("Prosij: %v", err)
	}
	if p.OznacenKvar(satDB(8)) || !p.OznacenKvar(satDB(11)) || p.OznacenKvar(satDB(14)) || !p.OznacenKvar(satDB(20)) {
		t.Errorf("OznacenKvar: 8=%v 11=%v 14=%v 20=%v",
			p.OznacenKvar(satDB(8)), p.OznacenKvar(satDB(11)), p.OznacenKvar(satDB(14)), p.OznacenKvar(satDB(20)))
	}
	if _, ima := p.OznakaKvaraOd(satDB(14)); ima {
		t.Error("između oznaka nema kvara")
	}
	if od, ima := p.OznakaKvaraOd(satDB(20)); !ima || !od.Equal(satDB(18)) {
		t.Errorf("otvorena oznaka od %v %v, želim 18 h", od, ima)
	}
}

// ocitanjaDonjegBroda su očitanja Donjeg Broda iz donjiBrodUKvaru kao popis
// kakav vraća ReadingRepository.List.
func ocitanjaDonjegBroda() []models.Reading {
	var rs []models.Reading
	for h := range 24 {
		cm := 400 + h
		switch {
		case h == 3:
			cm = 900
		case h >= 10 && h <= 15:
			cm = 1500 + h
		}
		rs = append(rs, models.Reading{MeasuredAt: satDB(h).UTC(), LevelCm: &cm, Source: models.ReadingSourceImport})
	}
	rucno := 405
	return append(rs, models.Reading{MeasuredAt: satDB(12).Add(10 * time.Minute).UTC(), LevelCm: &rucno, Source: models.ReadingSourceManual})
}

// Sito nad zadanim očitanjima kaže isto što i nad živom tablicom, i kad tih
// očitanja u tablici nema (stara očitanja su u arhivi). Greška prepoznavanja
// kvarova vraća se iz oba.
func TestSitoProsijOcitanjaKaoProsij(t *testing.T) {
	ctx := context.Background()
	k := &kvaroviZadani{kvarovi: []plato.Kvar{
		{Vrsta: plato.Odskocio, Od: satDB(10), Do: satDB(12), Cm: 1511, ImaPrije: true, Prije: 409, Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 2}},
		{Vrsta: plato.Zaglavljen, Od: satDB(13), Do: satDB(15), Cm: 1513, Skokom: true},
	}}
	izTablice, err := donjiBrodUKvaru(t, k).Prosij(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil {
		t.Fatal(err)
	}
	prazna := NovoSito(praznaOcitanjaRacuna(t), nil, k)
	izPopisa, err := prazna.ProsijOcitanja(ctx, "donji-brod", ocitanjaDonjegBroda())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(satiSita(izPopisa), satiSita(izTablice)) || izPopisa.Izbacenih() != 4 {
		t.Errorf("izbačeni iz popisa %v, iz tablice %v", satiSita(izPopisa), satiSita(izTablice))
	}
	for h := range 25 {
		if izPopisa.UKvaru(satDB(h)) != izTablice.UKvaru(satDB(h)) || izPopisa.Gledano(satDB(h)) != izTablice.Gledano(satDB(h)) {
			t.Errorf("sat %d h: u kvaru %v/%v, gledano %v/%v", h, izPopisa.UKvaru(satDB(h)), izTablice.UKvaru(satDB(h)),
				izPopisa.Gledano(satDB(h)), izTablice.Gledano(satDB(h)))
		}
	}
	// očitanje samo s protokom sito vidi, a ono bez ijedne vrijednosti ne
	protok := 312.5
	samoProtok, err := prazna.ProsijOcitanja(ctx, "donji-brod", append(ocitanjaDonjegBroda(),
		models.Reading{MeasuredAt: satDB(25).UTC(), FlowM3s: &protok, Source: models.ReadingSourceImport},
		models.Reading{MeasuredAt: satDB(26).UTC(), Source: models.ReadingSourceImport}))
	if err != nil || !samoProtok.Gledano(satDB(25)) || samoProtok.Izbaceno(satDB(25)) || samoProtok.Gledano(satDB(26)) {
		t.Errorf("samo protok gledan %v, izbačen %v; bez vrijednosti gledan %v (%v)",
			samoProtok.Gledano(satDB(25)), samoProtok.Izbaceno(satDB(25)), samoProtok.Gledano(satDB(26)), err)
	}
	k.greska = errors.New("arhiva zauzeta")
	if _, err := prazna.ProsijOcitanja(ctx, "donji-brod", ocitanjaDonjegBroda()); err == nil {
		t.Error("greška prepoznavanja nije vraćena")
	}
	if _, err := donjiBrodUKvaru(t, k).Prosij(ctx, "donji-brod", satDB(0), satDB(23)); err == nil {
		t.Error("Prosij grešku prepoznavanja nije vratio")
	}
}

// Sito nad zadanim očitanjima ručno uzima kao citajSate: procjena i
// preračunato ručno nisu očitanje, a pouzdani ručni protok jest. Brojevi su
// izmišljeni.
func TestSitoProsijOcitanjaRucnoKaoCitajSate(t *testing.T) {
	procjena, pouzdano, protok := 1800, 410, 312.5
	rucno := func(h int, cm *int, q *float64, kvaliteta, vrsta string) models.Reading {
		return models.Reading{MeasuredAt: satDB(h).UTC(), LevelCm: cm, FlowM3s: q, Quality: kvaliteta,
			VrstaBiljeske: vrsta, Source: models.ReadingSourceManual}
	}
	p, err := NovoSito(praznaOcitanjaRacuna(t), nil, &kvaroviZadani{}).ProsijOcitanja(context.Background(), "donji-brod",
		append(ocitanjaDonjegBroda(), rucno(30, &procjena, nil, "", models.BiljeskaProcjena),
			rucno(31, nil, &protok, models.QualityReconstructed, ""), rucno(32, nil, &protok, "", ""),
			rucno(33, &pouzdano, nil, "", "")))
	if err != nil {
		t.Fatal(err)
	}
	for h, gledano := range map[int]bool{30: false, 31: false, 32: true, 33: true} {
		if p.Gledano(satDB(h)) != gledano {
			t.Errorf("sat %d h: gledano %v, želim %v", h, p.Gledano(satDB(h)), gledano)
		}
	}
}

// Lanac uz prepoznavač kvarova koji pada računa isto kao bez prepoznavača:
// greška stoji uz izdanje, a izbačen je samo lažni skok.
func TestLanacIstiUzPrepoznavacKojiPada(t *testing.T) {
	ctx := context.Background()
	pada := &kvaroviZadani{greska: errors.New("arhiva zauzeta"), kvarovi: []plato.Kvar{
		{Vrsta: plato.Odskocio, Od: satDB(10), Do: satDB(15), Cm: 1512, Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 2}}}}
	sPadom, err := donjiBrodUKvaru(t, pada).o.ucitajSirovo(ctx, "donji-brod", satDB(0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	bez, err := donjiBrodUKvaru(t, nil).o.ucitajSirovo(ctx, "donji-brod", satDB(0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(sPadom, bez) || len(bez) != 23 {
		t.Errorf("lanac uz prepoznavač koji pada: %d sati, bez prepoznavača %d", len(sPadom), len(bez))
	}
}

// odbaceniSati su sati od od nadalje čiji vodostaj, po redu iz cm, sud ne
// uzima.
func odbaceniSati(sud *SudSkoka, od int, cm []int) []int {
	var out []int
	for i, v := range cm {
		if sud.Odbacuje(satDB(od+i), float64(v)) {
			out = append(out, od+i)
		}
	}
	return out
}

// Svježa arhiva dobiva sud o vodostajima koje pravilo skoka ne pušta u
// lanac. Skok u prvom satu razdoblja mjeri se od razine prije njega.
func TestSitoSkokovi(t *testing.T) {
	ctx := context.Background()
	sito := donjiBrodUKvaru(t, nil).SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm}, true
	})
	// u 9 h uređaj je već na putu u kvar; bez razine prije njega to se ne vidi
	if _, err := sito.o.Ocitanja.Exec(`UPDATE readings SET level_cm = 650 WHERE measured_at = ?`, satDB(9).UTC()); err != nil {
		t.Fatal(err)
	}
	uredjaj := make([]int, 24) // kao u donjiBrodUKvaru
	for h := range uredjaj {
		uredjaj[h] = 400 + h
		if h >= 10 && h <= 15 {
			uredjaj[h] = 1500 + h
		}
	}
	uredjaj[3], uredjaj[9] = 900, 650
	for od, want := range map[int][]int{0: {3, 9, 10, 11, 12, 13, 14, 15}, 4: {9, 10, 11, 12, 13, 14, 15}, 9: {9, 10, 11, 12, 13, 14, 15}, 12: {12, 13, 14, 15}, 16: nil} {
		sud, err := sito.Skokovi(ctx, "donji-brod", satDB(od), satDB(23))
		if err != nil {
			t.Fatal(err)
		}
		if got := odbaceniSati(sud, od, uredjaj[od:]); !slices.Equal(got, want) {
			t.Errorf("od %d h: %v, želim %v", od, got, want)
		}
	}
	if _, err := NovoSito(zatvorenaArhiva(t), nil, nil).Skokovi(ctx, "donji-brod", satDB(0), satDB(23)); err == nil {
		t.Error("baza koja se ne da čitati prošla je bez greške")
	}
}

// Sito sa strogim mjerama skoka radi po njima, a kad se ne daju pročitati,
// ni skokovi ni potvrđeni kvarovi se ne računaju, nego se vrati greška.
func TestSitoStrogeMjere(t *testing.T) {
	ctx := context.Background()
	var greska error
	sito := donjiBrodUKvaru(t, &kvaroviZadani{}).SaStrogimMjerama(func(context.Context, string) (plato.MjereSkoka, error) {
		return plato.MjereSkoka{Prag: 100, Granica: &models.GranicaLetve{Cm: 800}}, greska
	})
	sud, err := sito.Skokovi(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil || !sud.Odbacuje(satDB(20), 801) || sud.Odbacuje(satDB(20), 420) {
		t.Errorf("po strogim mjerama: %+v %v", sud, err)
	}
	if _, err := sito.PotvrdjeniKvarovi(ctx, "donji-brod", satDB(0), satDB(23)); err != nil {
		t.Errorf("kvarovi: %v", err)
	}
	greska = errors.New("registar zauzet")
	if _, err := sito.Skokovi(ctx, "donji-brod", satDB(0), satDB(23)); !errors.Is(err, greska) {
		t.Errorf("skokovi uz grešku mjera: %v", err)
	}
	if _, err := sito.PotvrdjeniKvarovi(ctx, "donji-brod", satDB(0), satDB(23)); !errors.Is(err, greska) {
		t.Errorf("kvarovi uz grešku mjera: %v", err)
	}
}
