package models

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func mK(v float64) *float64 { return &v }
func cmK(v int) *int        { return &v }

// letva na izmišljenoj akumulaciji Jezerce; nula 210,00 m n. J. m.
func jezerce(uredi ...func(*Station)) Station {
	st := Station{Code: "jezerce", Name: "Jezerce", ZeroDatumSystem: ZeroDatumSystemOld, AkumulacijaRetencija: true}
	for _, f := range uredi {
		f(&st)
	}
	return st
}

func sNulom(kota float64) func(*Station) { return func(s *Station) { s.ZeroDatum = &kota } }
func sUredjajem(s *Station)              { s.JavniUvoz = true }
func bezOznake(s *Station)               { s.AkumulacijaRetencija = false }
func sPragom(cm int) func(*Station)      { return func(s *Station) { s.Prep = Threshold{Cm: &cm} } }
func samoHVRS(s *Station)                { s.ZeroDatumNew, s.ZeroDatumNewSystem = mK(209.7), ZeroDatumSystemNew }

func TestJediniceUpisaPoLetvi(t *testing.T) {
	oboje, metri, centimetri := []string{JedinicaCm, JedinicaM}, []string{JedinicaM}, []string{JedinicaCm}
	for _, c := range []struct {
		opis     string
		st       Station
		jedinice []string
		vodiKotu bool
		napomena string
	}{
		{"akumulacija s nulom", jezerce(sNulom(210)), oboje, false, ""},
		{"akumulacija s nulom i uređajem", jezerce(sNulom(210), sUredjajem), oboje, false, ""},
		{"akumulacija bez nule", jezerce(), metri, true, "Letva nema kotu nule. Da možeš upisivati i centimetre"},
		{"akumulacija bez nule, a s uređajem", jezerce(sUredjajem), centimetri, true, "Da možeš upisivati i kotu vode"},
		{"akumulacija s nulom samo u HVRS71", jezerce(samoHVRS), metri, true, "samo u HVRS71. Da možeš upisivati i centimetre na letvi, uz letvu upiši kotu nule u Trstu."},
		{"privremena nula bez oznake", jezerce(bezOznake, sNulom(0)), metri, true, "Letva nema kotu nule"},
		{"pragovi kao kota bez oznake", jezerce(bezOznake, sPragom(21350)), metri, true, "Letva nema kotu nule"},
		{"kanal, ustava ili crpna stanica bez nule", jezerce(bezOznake), centimetri, false, ""},
		{"obična letva s nulom", jezerce(bezOznake, sNulom(80), sPragom(400)), centimetri, false, ""},
		{"nula u HVRS71 bez oznake sustava", jezerce(func(s *Station) { s.ZeroDatumNew = mK(209.7) }), metri, true, "Letva ima kotu nule samo u HVRS71."},
		{"letva HEP-a", Station{Code: "gvb-izmisljena", KotaNM: true, AkumulacijaRetencija: true}, centimetri, false, ""},
	} {
		if j := c.st.JediniceUpisa(); !slices.Equal(j, c.jedinice) {
			t.Errorf("%s: jedinice %v, a trebaju biti %v", c.opis, j, c.jedinice)
		}
		if v := c.st.VodiKotuBezNule(); v != c.vodiKotu {
			t.Errorf("%s: vodi kotu %v", c.opis, v)
		}
		if n := c.st.NapomenaJedinice(); !strings.Contains(n, c.napomena) || (c.napomena == "") != (n == "") {
			t.Errorf("%s: napomena %q", c.opis, n)
		}
	}
}

// Preračun ide samo s nulom u Trstu, a kota koja bi dala nemoguć vodostaj
// ostaje kota.
func TestNaLetvuSamoTrst(t *testing.T) {
	for _, c := range []struct {
		opis   string
		st     Station
		cm, na int
	}{
		{"nula u Trstu", jezerce(sNulom(210)), 21638, 638},
		{"nula na milimetar", jezerce(sNulom(210.004)), 21638, 638},
		{"ispod nule", jezerce(sNulom(210)), 20988, -12},
		{"vodostaj ostaje", jezerce(sNulom(210)), 638, 638},
		{"privremena nula", jezerce(sNulom(0)), 21638, 21638},
		{"samo HVRS71", jezerce(samoHVRS), 21638, 21638},
		{"nula druge oznake", jezerce(sNulom(210), func(s *Station) { s.ZeroDatumSystem = "HVRS71" }), 21638, 21638},
		{"kriva nula", jezerce(sNulom(110)), 21638, 21638},
		{"letva HEP-a", Station{KotaNM: true, ZeroDatum: mK(210)}, 21638, 21638},
	} {
		if na := c.st.NaLetvu(c.cm); na != c.na {
			t.Errorf("%s: %d je na letvi %d, a treba %d", c.opis, c.cm, na, c.na)
		}
	}
}

func TestRazinaIzUnosa(t *testing.T) {
	sNulomSt, bezNuleSt, sUredjajemSt := jezerce(sNulom(210)), jezerce(), jezerce(sUredjajem)
	for _, c := range []struct {
		opis     string
		st       Station
		v        float64
		decimala int
		jedinica string
		cm       int
		greska   string
	}{
		{"cm", sNulomSt, 638, 0, JedinicaCm, 638, ""},
		{"negativan cm", sNulomSt, -12, 0, JedinicaCm, -12, ""},
		{"kota s nulom", sNulomSt, 216.38, 2, JedinicaM, 21638, ""},
		{"kota bez nule", bezNuleSt, 216.38, 2, JedinicaM, 21638, ""},
		{"kota s jednom decimalom", bezNuleSt, 216.9, 1, JedinicaM, 21690, ""},
		{"najniža kota", bezNuleSt, 50, 2, JedinicaM, 5000, ""},
		{"najviša kota", bezNuleSt, 400, 2, JedinicaM, 40000, ""},
		{"cijela kota s decimalama", sNulomSt, 216, 2, JedinicaM, 21600, ""},
		{"kota upisana kao cm", sNulomSt, 216.38, 2, JedinicaCm, 0, "216,38 cm izgleda kao kota vode. Ako je to kota, odaberi m n. J. m. i upiši 216,38."},
		{"kota u cm upisana kao cm", sNulomSt, 21638, 0, JedinicaCm, 0, "odaberi m n. J. m. i upiši 216,38."},
		{"decimale u cm", sNulomSt, 12.5, 1, JedinicaCm, 0, "bez decimala, a upisano je 12,5."},
		{"cm upisan kao kota", sNulomSt, 638, 0, JedinicaM, 0, "kota 638 m n. J. m. je izvan raspona: program prima od 50 do 400 m. Ako su to centimetri, odaberi „cm na letvi”."},
		{"cm u rasponu kote", sNulomSt, 230, 0, JedinicaM, 0, "Ako je to kota vode, upiši 230,00. Ako su to centimetri, odaberi „cm na letvi”."},
		{"cijeli broj bez nule", bezNuleSt, 230, 0, JedinicaM, 0, "Ako je to kota vode, upiši 230,00."},
		{"preniska kota", bezNuleSt, 49.99, 2, JedinicaM, 0, "izvan raspona: program prima od 50 do 400 m. Provjeri broj."},
		{"previsoka kota", bezNuleSt, 400.01, 2, JedinicaM, 0, "izvan raspona"},
		{"kota na milimetar", bezNuleSt, 216.383, 3, JedinicaM, 0, "najviše dvije decimale"},
		{"kota daleko od nule", sNulomSt, 112.5, 2, JedinicaM, 0, "bila bi −9750 cm na letvi"},
		{"kota na letvi s uređajem bez nule", sUredjajemSt, 216.38, 2, JedinicaM, 0, "na ovoj letvi vodostaj se upisuje u cm. Letva nema kotu nule."},
		{"cm bez nule", bezNuleSt, 638, 0, JedinicaCm, 0, "na ovoj letvi vodostaj se upisuje kao kota u m n. J. m., npr. 112,50. Letva nema kotu nule. Da možeš upisivati i centimetre na letvi"},
		{"cm bez nule, a prag upisan", jezerce(sPragom(21350)), 638, 0, JedinicaCm, 0, "kao kota u m n. J. m., npr. 213,50."},
		{"cm uz privremenu nulu", jezerce(bezOznake, sNulom(0)), 638, 0, JedinicaCm, 0, "vodostaj se upisuje kao kota u m n. J. m."},
		{"kota na običnoj letvi", jezerce(bezOznake, sNulom(210)), 216.38, 2, JedinicaM, 0, "vodostaj se upisuje u cm. Kotu prima samo letva s uključenom kvačicom „Akumulacija ili retencija”."},
		{"kota na letvi HEP-a", jezerce(letvaHEP), 216.38, 2, JedinicaM, 0, "na ovoj letvi vodostaj se upisuje u cm."},
		{"decimale na letvi s uređajem bez nule", sUredjajemSt, 216.38, 2, JedinicaCm, 0, "samo centimetri na letvi, bez decimala, jer nema kotu nule u Trstu."},
	} {
		cm, err := c.st.RazinaIzUnosa(c.v, c.decimala, c.jedinica)
		switch {
		case c.greska == "" && (err != nil || cm != c.cm):
			t.Errorf("%s: %d, %v; treba %d", c.opis, cm, err, c.cm)
		case c.greska != "" && (err == nil || !strings.Contains(err.Error(), c.greska)):
			t.Errorf("%s: greška %v, a treba reći %q", c.opis, err, c.greska)
		}
	}
}

// Cijeli broj koji može biti vodostaj uvijek prolazi kao cm, i kad bi mogao
// biti kota: ručni se upis ne odbija ni ne mijenja.
func TestValjanVodostajUvijekProlazi(t *testing.T) {
	for _, cm := range []int{-500, 0, 112, 216, 3000} {
		if dobio, err := jezerce(sNulom(210)).RazinaIzUnosa(float64(cm), 0, JedinicaCm); err != nil || dobio != cm {
			t.Errorf("%d cm: %d, %v", cm, dobio, err)
		}
	}
}

func TestDrugaJedinica(t *testing.T) {
	st := jezerce(sNulom(210))
	for jedinica, treba := range map[string]string{JedinicaCm: "= 216,38 m n. J. m.", JedinicaM: "= 638 cm na letvi"} {
		if d := st.DrugaJedinica(638, jedinica); d != treba {
			t.Errorf("%s: %q, a treba %q", jedinica, d, treba)
		}
	}
	if d := jezerce().DrugaJedinica(21638, JedinicaM); d != "" {
		t.Errorf("bez kote nule nema drugog broja, a piše %q", d)
	}
}

// Obrazac za ispravak kotu piše u metrima, na dvije decimale. Vodostaj u cm na
// letvi bez kote nule nema svoje kote, pa ostaje u cm.
func TestVodostajUMetrima(t *testing.T) {
	for _, c := range []struct {
		opis  string
		st    Station
		cm    int
		metri string
		ima   bool
	}{
		{"vodostaj uz nulu", jezerce(sNulom(210)), 638, "216,38", true},
		{"vodostaj ispod nule", jezerce(sNulom(210)), -10, "209,90", true},
		{"kota bez nule", jezerce(), 21630, "216,30", true},
		{"najniža kota", jezerce(), 5000, "50,00", true},
		{"vodostaj bez nule", jezerce(), 638, "", false},
		{"vodostaj uz privremenu nulu", jezerce(sNulom(0)), 638, "", false},
	} {
		if m, ima := c.st.UMetrima(c.cm); m != c.metri || ima != c.ima {
			t.Errorf("%s: %q, %v; treba %q, %v", c.opis, m, ima, c.metri, c.ima)
		}
	}
}

// Vodostaj se svugdje piše sa svojom jedinicom, a kota u metrima.
func TestVodostajSJedinicom(t *testing.T) {
	kota := Reading{LevelCm: cmK(21638), Jedinica: JedinicaM}
	kota.NaPovrsinu(jezerce())
	uCm := Reading{LevelCm: cmK(638)}
	for _, c := range []struct{ opis, tekst, treba string }{
		{"bez vodostaja", Reading{}.VodostajTekst(), ""},
		{"vodostaj", uCm.VodostajTekst(), "638 cm"},
		{"kota", kota.VodostajTekst(), "216,38 m n. J. m."},
		{"druga strana bez vodostaja", Reading{}.Vodostaj2Tekst(), ""},
		{"druga strana", Reading{Level2Cm: cmK(-12)}.Vodostaj2Tekst(), "-12 cm"},
		{"druga strana kao kota", Reading{Level2Cm: cmK(21590), Jedinica2: JedinicaM}.Vodostaj2Tekst(), "215,90 m n. J. m."},
		{"kvar uređaja na drugoj strani", Reading{Level2Cm: cmK(21590)}.Vodostaj2Tekst(), "21590 cm"},
		{"akt bez vodostaja", Akt{}.VodostajTekst(), ""},
		{"akt", Akt{VodostajCm: cmK(638)}.VodostajTekst(), "638 cm"},
		{"akt s kotom", Akt{VodostajCm: cmK(21638)}.VodostajTekst(), "216,38 m n. J. m."},
		{"najviši vodostaj", VodostajIliKota(3000), "3000 cm"},
		{"ispod najniže kote", VodostajIliKota(4999), "4999 cm"},
		{"najniža kota", VodostajIliKota(5000), "50,00 m n. J. m."},
	} {
		if c.tekst != c.treba {
			t.Errorf("%s: %q, a treba %q", c.opis, c.tekst, c.treba)
		}
	}
	if m := kota.KotaVode(); m == nil || *m != 216.38 {
		t.Errorf("kota vode u metrima: %v", m)
	}
	if m := uCm.KotaVode(); m != nil {
		t.Errorf("vodostaj u cm nije kota, a daje %v m", *m)
	}
}

// Prag upisan kao kota ostaje takav u knjizi, a stadij i natpis idu s
// centimetrima čim letva dobije nulu.
func TestPragoviKaoKota(t *testing.T) {
	letva := func(nula *float64) Station {
		st := Station{Name: "Jezerce", ZeroDatum: nula, Prep: Threshold{Cm: cmK(21700)}, Regular: Threshold{Cm: cmK(21800)}}
		st.PreracunajPragove()
		return st
	}
	bez := letva(mK(0))
	if bez.Prep.Label() != "217,00 m n. J. m." || *bez.Prep.UKnjizi() != 21700 {
		t.Errorf("bez nule: %q, u knjigu %d", bez.Prep.Label(), *bez.Prep.UKnjizi())
	}
	if f := bez.CalculateDefensePhase(21750); f != PhasePrep {
		t.Errorf("kota 217,50 bez nule: %s", f)
	}
	sada := letva(mK(210))
	if sada.Prep.Label() != "+700 cm" || *sada.Prep.UKnjizi() != 21700 || *sada.Regular.UKnjizi() != 21800 {
		t.Errorf("s nulom: %q, u knjigu %d i %d", sada.Prep.Label(), *sada.Prep.UKnjizi(), *sada.Regular.UKnjizi())
	}
	if f := sada.CalculateDefensePhase(810); f != PhaseRegular {
		t.Errorf("810 cm s nulom: %s", f)
	}
	if !slices.Equal(sada.JediniceUpisa(), []string{JedinicaCm, JedinicaM}) {
		t.Errorf("s nulom letva i dalje prima kotu, a nudi %v", sada.JediniceUpisa())
	}
}

// Kota se ne uspoređuje s pragom u centimetrima, ni vodostaj s pragom koji je
// kota: bez nule bi svaka kota bila iznad svakog praga.
func TestStadijNeMijesaKotuICm(t *testing.T) {
	uCm := jezerce(sPragom(300))
	if f := uCm.CalculateDefensePhase(21638); f != PhaseUnknown {
		t.Errorf("kota uz prag u cm: %s", f)
	}
	kota := jezerce(sPragom(21700))
	if f := kota.CalculateDefensePhase(230); f != PhaseUnknown {
		t.Errorf("vodostaj uz prag kao kotu: %s", f)
	}
	if f := kota.CalculateDefensePhase(21705); f != PhasePrep {
		t.Errorf("kota uz prag kao kotu: %s", f)
	}
}

func TestOcitanjeNaPovrsini(t *testing.T) {
	kota := func(kvaliteta, vrsta, izvor string) Reading {
		return Reading{LevelCm: cmK(21638), Jedinica: JedinicaM, Quality: kvaliteta, VrstaBiljeske: vrsta, Source: izvor}
	}
	bez, s, obicna := jezerce(), jezerce(sNulom(210)), jezerce(bezOznake)
	for _, c := range []struct {
		opis                string
		rd                  Reading
		st                  Station
		cm                  int
		racun, stadij, graf bool
		tekst               string
	}{
		{"kota bez nule", kota("", "", ReadingSourceManual), bez, 21638, false, true, true, "216,38 m n. J. m."},
		{"kota s nulom", kota("", "", ReadingSourceManual), s, 638, true, true, true, "638 cm"},
		{"uvezena kota bez nule", kota("", "", ReadingSourceImport), bez, 21638, false, true, true, "216,38 m n. J. m."},
		{"procjena kote", kota("", BiljeskaProcjena, ReadingSourceManual), bez, 21638, false, false, false, "216,38 m n. J. m."},
		{"voda preko letve", kota("", BiljeskaIznad, ReadingSourceManual), bez, 21638, false, true, false, "216,38 m n. J. m."},
		{"sumnjiva kota", kota(QualityUncertain, "", ReadingSourceManual), bez, 21638, false, false, false, "216,38 m n. J. m."},
		{"kota na letvi koja kotu ne vodi", kota("", "", ReadingSourceManual), obicna, 21638, false, false, false, "216,38 m n. J. m."},
		{"kvar uređaja u rasponu kote", Reading{LevelCm: cmK(21638), Source: ReadingSourceImport}, s, 21638, true, true, true, "21638 cm"},
		{"vodostaj u cm", Reading{LevelCm: cmK(230), Source: ReadingSourceManual}, bez, 230, true, true, true, "230 cm"},
	} {
		rd := c.rd
		rd.NaPovrsinu(c.st)
		if *rd.LevelCm != c.cm || rd.VodostajURacunu() != c.racun || rd.VodostajZaStadij() != c.stadij || rd.VodostajZaGraf() != c.graf || rd.VodostajTekst() != c.tekst {
			t.Errorf("%s: %d, račun %v, stadij %v, graf %v, %q", c.opis, *rd.LevelCm, rd.VodostajURacunu(), rd.VodostajZaStadij(), rd.VodostajZaGraf(), rd.VodostajTekst())
		}
		if u := rd.ZaKnjigu(); *u.LevelCm != *c.rd.LevelCm {
			t.Errorf("%s: u knjigu bi išlo %d, a upisano je %d", c.opis, *u.LevelCm, *c.rd.LevelCm)
		}
	}
	hep := kota("", "", ReadingSourceImport)
	hep.NaPovrsinu(Station{Code: "gvb-izmisljena", KotaNM: true})
	if hep.KotaCm != nil || !hep.VodostajURacunu() || hep.VodostajTekst() != "21638 cm" {
		t.Errorf("letva HEP-a se ne mijenja, a sada je %q", hep.VodostajTekst())
	}
}

// Izmjena vodostaja na letvi s nulom 210: isti vodostaj ostavlja upisanu kotu,
// druga kota je zamijeni, a vodostaj u cm zamijeni i nju i jedinicu. Oba
// vodostaja objekta čitaju se jednako, a drugi prolaz ne mijenja ništa.
func TestIzmjenaVodostajaSKotom(t *testing.T) {
	st := jezerce(sNulom(210))
	for _, c := range []struct {
		opis             string
		kota             *int
		vodostaj         int
		jedinica         string
		naLetvi, uKnjigu int
		upisano          string
	}{
		{"nova kota", nil, 21638, JedinicaM, 638, 21638, JedinicaM},
		{"isti vodostaj", cmK(21638), 638, JedinicaM, 638, 21638, JedinicaM},
		{"isti vodostaj bez jedinice", cmK(21638), 638, "", 638, 21638, JedinicaM},
		{"druga kota", cmK(21638), 21640, JedinicaM, 640, 21640, JedinicaM},
		{"drugi vodostaj u cm", cmK(21638), 640, JedinicaM, 640, 640, JedinicaCm},
		{"odabrani centimetri", cmK(21638), 638, JedinicaCm, 638, 638, JedinicaCm},
	} {
		prvi := Reading{LevelCm: cmK(c.vodostaj), KotaCm: c.kota, Jedinica: c.jedinica}
		drugi := Reading{Level2Cm: cmK(c.vodostaj), Kota2Cm: c.kota, Jedinica2: c.jedinica}
		for range 2 {
			prvi.NaPovrsinu(st)
			drugi.NaPovrsinu2(st)
			if *prvi.LevelCm != c.naLetvi || *prvi.ZaKnjigu().LevelCm != c.uKnjigu || prvi.Jedinica != c.upisano {
				t.Errorf("%s: na letvi %d, u knjizi %d, jedinica %q", c.opis, *prvi.LevelCm, *prvi.ZaKnjigu().LevelCm, prvi.Jedinica)
			}
			if *drugi.Level2Cm != *prvi.LevelCm || (drugi.Kota2Cm == nil) != (prvi.KotaCm == nil) || drugi.Jedinica2 != prvi.Jedinica || drugi.LevelCm != nil {
				t.Errorf("%s: drugi vodostaj %d, jedinica %q", c.opis, *drugi.Level2Cm, drugi.Jedinica2)
			}
		}
	}
}

// Ono što vrijedi samo na površini ne smije u knjigu ni u razmjenu, a nova
// polja prazna ne smiju mijenjati zapis ostalih letava.
func TestKotaNePutuje(t *testing.T) {
	rd := Reading{LevelCm: cmK(638), KotaCm: cmK(21638), KotaVrijedi: true}
	b, err := json.Marshal(rd)
	if err != nil {
		t.Fatal(err)
	}
	for _, polje := range []string{"Kota", "kota", "jedinica"} {
		if strings.Contains(string(b), polje) {
			t.Errorf("u zapisu očitanja stoji %q: %s", polje, b)
		}
	}
	b, err = json.Marshal(Station{Prep: Threshold{Cm: cmK(1), kota: cmK(2)}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "akumulacija_retencija") || strings.Contains(string(b), "kota\"") {
		t.Errorf("zapis letve: %s", b)
	}
}

func TestRasponKoteSamoGdjeSeUpisuje(t *testing.T) {
	kota := Reading{LevelCm: cmK(21638)}
	if o := jezerce().VrijednostiIzvanRaspona(kota); len(o) != 0 {
		t.Errorf("akumulacija ne prima kotu: %v", o)
	}
	if o := jezerce(bezOznake).VrijednostiIzvanRaspona(kota); len(o) != 1 {
		t.Error("obična letva bez kote nule primila je 21638 cm")
	}
	if o := jezerce().VrijednostiIzvanRaspona(Reading{LevelCm: cmK(3001)}); len(o) != 1 {
		t.Error("akumulacija je primila 3001 cm")
	}
}

func TestKoteVodeBezNule(t *testing.T) {
	k := jezerce(samoHVRS).Kote(21638)
	if len(k) != 1 || k[0].Kota != 216.38 || k[0].Sustav != ZeroDatumSystemOld {
		t.Errorf("kota vode bez nule u Trstu: %+v", k)
	}
	if k := jezerce(sNulom(210)).Kote(638); len(k) != 1 || k[0].Kota != 216.38 {
		t.Errorf("kota vode s nulom: %+v", k)
	}
}
