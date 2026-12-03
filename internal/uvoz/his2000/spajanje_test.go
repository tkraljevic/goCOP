package his2000

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Zaključava spajanje krivulja iz izvoza s datotekom koju letva već ima:
// razdoblja iz izvoza dodaju se ili zamijene isto razdoblje, a ostala
// ostaju. Brojke i postaja su izmišljene; razdoblja prate stvarni slučaj gdje izvoz
// spojene postaje ima krivulje 1926.–2016., a izvoz nove 1993.–2026.

// krivuljaTesta je jedno razdoblje s jednim polinomskim odsječkom.
type krivuljaTesta struct {
	od, do time.Time
	p1     string
}

func izvozKrivulja(sifra string, krivulje ...krivuljaTesta) *Sadrzaj {
	s := &Sadrzaj{Ime: "izvoz/krivulje.csv", Postaja: Postaja{Sifra: sifra}}
	for _, k := range krivulje {
		s.Krivulje = append(s.Krivulje, Krivulja{Od: k.od, Do: k.do, Odsjecci: []Odsjecak{
			{OdCm: -100, DoCm: 600, Oblik: models.OblikPolinom, P1: k.p1, P2: "200", P3: "300"},
		}})
	}
	return s
}

func godina(od, do int, p1 string) krivuljaTesta {
	return krivuljaTesta{od: dan(od, 1, 1), do: dan(do, 12, 31), p1: p1}
}

// redakKrivulje je redak datoteke za krivulju iz izvozKrivulja.
func redakKrivulje(od, do, p1 string) string {
	return od + ";" + do + ";-100;600;polinom;" + p1 + ";200;300;;DHMZ, HIS-2000;\n"
}

// Stari izvoz 1926.–2016. pa novi 1993.–2026. daju krivulje 1926.–2026.:
// starije koje novi nema ostaju, zajednička razdoblja uzimaju se iz novog,
// a zadnja ostaje otvorena. Dnevnik kaže što se razlikuje i što ostaje.
// Izvornik novog izvoza ne gazi stari, a isti izvoz drugi put ne mijenja ni
// datoteku ni izvornike.
func TestPosaoKrivuljeSpajaSaStarijima(t *testing.T) {
	cilj := t.TempDir()
	stari := izvozKrivulja("5555", godina(1926, 1965, "10"), godina(1993, 1993, "20"), godina(2016, 2016, "30"))
	novi := izvozKrivulja("9150", godina(1993, 1993, "21"), godina(2016, 2016, "30"), godina(2025, 2026, "40"))
	put := filepath.Join(cilj, "hq", "primjerovo_hq_krivulje.csv")

	p := &Posao{Cilj: cilj, Letva: "primjerovo"}
	if err := p.Krivulje(stari, []byte("izvoz 5555")); err != nil {
		t.Fatal(err)
	}
	if got := procitajDatoteku(t, put); got != string(KrivuljeCSV(stari)) {
		t.Fatalf("prvi uvoz:\n%s", got)
	}

	var dnevnik strings.Builder
	p = &Posao{Cilj: cilj, Letva: "primjerovo", Dnevnik: &dnevnik}
	if err := p.Krivulje(novi, []byte("izvoz 9150")); err != nil {
		t.Fatal(err)
	}
	spojeno := ZaglavljeKrivulja + "\n" +
		redakKrivulje("1926-01-01", "1965-12-31", "10") +
		redakKrivulje("1993-01-01", "1993-12-31", "21") +
		redakKrivulje("2016-01-01", "2016-12-31", "30") +
		redakKrivulje("2025-01-01", "", "40")
	if got := procitajDatoteku(t, put); got != spojeno {
		t.Errorf("spojene krivulje:\n%s", got)
	}
	for _, dio := range []string{
		"razlikuje se: 1993-01-01, upisuje se krivulja iz izvoza\n",
		"ostaje iz zatečene datoteke: 1 krivulja koje u izvozu nema\n",
		"nakon spajanja: 4 krivulje\n",
	} {
		if !strings.Contains(dnevnik.String(), dio) {
			t.Errorf("u dnevniku nema %q:\n%s", dio, dnevnik.String())
		}
	}
	if strings.Contains(dnevnik.String(), "razlikuje se: 2016-01-01") {
		t.Errorf("ista krivulja otvorenog kraja javljena je kao razlika:\n%s", dnevnik.String())
	}
	izvornik := filepath.Join(cilj, "hq", "izvornik")
	if procitajDatoteku(t, filepath.Join(izvornik, "krivulje.csv")) != "izvoz 5555" ||
		procitajDatoteku(t, filepath.Join(izvornik, "krivulje-9150.csv")) != "izvoz 9150" {
		t.Error("izvornik novog izvoza nije spremljen uz stari")
	}

	if err := p.Krivulje(novi, []byte("izvoz 9150")); err != nil {
		t.Fatal(err)
	}
	if got := procitajDatoteku(t, put); got != spojeno {
		t.Errorf("isti izvoz promijenio je datoteku:\n%s", got)
	}
	if stavke, _ := os.ReadDir(izvornik); len(stavke) != 2 {
		t.Errorf("isti izvoz spremljen je ponovno: %d izvornika", len(stavke))
	}

	// Proba starog izvoza kaže da bi vratio 1993. kakva je bila, a ne
	// zapisuje ništa.
	dnevnik.Reset()
	p = &Posao{Cilj: cilj, Letva: "primjerovo", Probno: true, Dnevnik: &dnevnik}
	if err := p.Krivulje(stari, []byte("izvoz 5555")); err != nil {
		t.Fatal(err)
	}
	if got := procitajDatoteku(t, put); got != spojeno || p.Zapisano != 1 {
		t.Errorf("proba je zapisala, ili nije izbrojila (%d):\n%s", p.Zapisano, got)
	}
	if !strings.Contains(dnevnik.String(), "razlikuje se: 1993-01-01") ||
		!strings.Contains(dnevnik.String(), "ostaje iz zatečene datoteke: 1 krivulja koje u izvozu nema") {
		t.Errorf("dnevnik probe:\n%s", dnevnik.String())
	}
	// Krivulja 2016. u starom izvozu je zadnja, pa joj kraj nije stvaran:
	// ostaje kraj koji je donio novi izvoz.
	if strings.Contains(dnevnik.String(), "razlikuje se: 2016-01-01") {
		t.Errorf("kraj razdoblja starog izvoza javljen je kao razlika:\n%s", dnevnik.String())
	}
}

// Datoteka koju je zapisao uvoz istog izvoza ostaje bajt za bajt ista, i
// ništa se ne javlja kao razlika.
func TestSpojiKrivuljeIstiIzvozNeMijenjaDatoteku(t *testing.T) {
	s := krivuljeUzorak()
	sp, err := SpojiKrivulje(KrivuljeCSV(s), s)
	if err != nil {
		t.Fatal(err)
	}
	if string(sp.CSV) != string(KrivuljeCSV(s)) || sp.Razlikuju != nil || sp.Ostaju != nil ||
		sp.Krivulja != 2 || sp.Zatecenih != 2 || sp.ZatecenihOdsjecaka != 3 {
		t.Errorf("isti izvoz: %+v\n%s", sp, sp.CSV)
	}
	prazno, err := SpojiKrivulje(nil, s)
	if err != nil || string(prazno.CSV) != string(KrivuljeCSV(s)) || prazno.Zatecenih != 0 {
		t.Errorf("bez zatečenih: %+v, %v", prazno, err)
	}
}

// Zatečena krivulja otvorenog kraja koja više nije zadnja dobiva kraj dan
// prije sljedeće. Kad izvoz donosi starije krivulje, zadnja zatečena ostaje
// otvorena, a zadnja iz izvoza vrijedi do dana prije prve zatečene, kao da
// je uvezena prva. Promijenjen zatvoren kraj je razlika.
func TestSpojiKrivuljeKrajevi(t *testing.T) {
	zateceno := ZaglavljeKrivulja + "\n" +
		redakKrivulje("2005-01-01", "2008-12-31", "5") +
		redakKrivulje("2010-03-01", "", "10")
	sp, err := SpojiKrivulje([]byte(zateceno), izvozKrivulja("1", godina(2005, 2006, "5"), godina(2020, 2021, "20")))
	if err != nil {
		t.Fatal(err)
	}
	zeli := ZaglavljeKrivulja + "\n" +
		redakKrivulje("2005-01-01", "2006-12-31", "5") +
		redakKrivulje("2010-03-01", "2019-12-31", "10") +
		redakKrivulje("2020-01-01", "", "20")
	if string(sp.CSV) != zeli || strings.Join(sp.Razlikuju, ",") != "2005-01-01" || strings.Join(sp.Ostaju, ",") != "2010-03-01" {
		t.Errorf("novija krivulja iz izvoza: %v %v\n%s", sp.Razlikuju, sp.Ostaju, sp.CSV)
	}

	sp, err = SpojiKrivulje([]byte(zateceno), izvozKrivulja("1", godina(1990, 2000, "1")))
	if err != nil {
		t.Fatal(err)
	}
	zeli = ZaglavljeKrivulja + "\n" +
		redakKrivulje("1990-01-01", "2004-12-31", "1") +
		redakKrivulje("2005-01-01", "2008-12-31", "5") +
		redakKrivulje("2010-03-01", "", "10")
	if string(sp.CSV) != zeli || sp.Razlikuju != nil || strings.Join(sp.Ostaju, ",") != "2005-01-01,2010-03-01" || sp.Krivulja != 3 {
		t.Errorf("starija krivulja iz izvoza: %+v\n%s", sp, sp.CSV)
	}
}

// Redoslijed uvoza nije važan. Zadnja krivulja izvoza nosi kraj razdoblja
// izvoza, a ne kraj valjanosti, pa vrijedi do sljedeće krivulje u datoteci,
// a zatečena krivulja istog početka zadrži svoj kraj. Stariji izvoz uvezen
// poslije novijeg zato ne ostavlja rupu, a izvoz koji je već uvezen ne
// mijenja datoteku i ne javlja razliku.
func TestSpojiKrivuljeRedoslijedUvoza(t *testing.T) {
	stari := izvozKrivulja("1", godina(2005, 2009, "5"), godina(2010, 2012, "10")) // izvoz iz 2012.
	novi := izvozKrivulja("2", godina(2015, 2026, "15"))
	uvezi := func(izvozi ...*Sadrzaj) []byte {
		t.Helper()
		var csv []byte
		for _, s := range izvozi {
			sp, err := SpojiKrivulje(csv, s)
			if err != nil {
				t.Fatal(err)
			}
			csv = sp.CSV
		}
		return csv
	}
	zeli := ZaglavljeKrivulja + "\n" +
		redakKrivulje("2005-01-01", "2009-12-31", "5") +
		redakKrivulje("2010-01-01", "2014-12-31", "10") +
		redakKrivulje("2015-01-01", "", "15")
	if got := string(uvezi(stari, novi)); got != zeli {
		t.Errorf("stari pa novi:\n%s", got)
	}
	if got := string(uvezi(novi, stari)); got != zeli {
		t.Errorf("novi pa stari:\n%s", got)
	}
	for _, s := range []*Sadrzaj{stari, novi} {
		sp, err := SpojiKrivulje([]byte(zeli), s)
		if err != nil || string(sp.CSV) != zeli || sp.Razlikuju != nil {
			t.Errorf("ponovni uvoz %s: %v, razlikuju %v\n%s", s.Postaja.Sifra, err, sp.Razlikuju, sp.CSV)
		}
	}
}

// Zatečena krivulja kojoj u izvozu nema početka, a počinje usred krivulje iz
// izvoza, ostaje kao i ostale, ali se posebno javlja: od svog početka ona
// vrijedi umjesto krivulje iz izvoza. Kraj usred kojeg se gleda je onaj koji
// je upisao DHMZ, i kod zadnje krivulje izvoza. Dnevnik uvoza to kaže.
func TestSpojiKrivuljeUsredIzvoza(t *testing.T) {
	zateceno := ZaglavljeKrivulja + "\n" +
		redakKrivulje("2005-01-01", "2009-12-31", "5") +
		redakKrivulje("2011-01-01", "2013-12-31", "11") +
		redakKrivulje("2013-12-31", "2013-12-31", "12") +
		redakKrivulje("2014-01-01", "2016-12-31", "14") +
		redakKrivulje("2020-01-01", "", "20") +
		redakKrivulje("2021-01-01", "", "21")
	izvoz := izvozKrivulja("1", godina(2010, 2013, "10"), godina(2014, 2020, "15"))
	sp, err := SpojiKrivulje([]byte(zateceno), izvoz)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sp.Usred, ","); got != "2011-01-01,2013-12-31,2020-01-01" {
		t.Errorf("usred izvoza: %s", got)
	}
	if got := strings.Join(sp.Ostaju, ","); got != "2005-01-01,2011-01-01,2013-12-31,2020-01-01,2021-01-01" {
		t.Errorf("ostaju: %s", got)
	}

	cilj := t.TempDir()
	put := filepath.Join(cilj, "hq", "letva_hq_krivulje.csv")
	if err := os.MkdirAll(filepath.Dir(put), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(put, []byte(zateceno), 0o644); err != nil {
		t.Fatal(err)
	}
	var dnevnik strings.Builder
	p := &Posao{Cilj: cilj, Letva: "letva", Probno: true, Dnevnik: &dnevnik}
	if err := p.Krivulje(izvoz, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dnevnik.String(), "počinje usred krivulje iz izvoza: 2011-01-01, od tog dana vrijedi zatečena krivulja\n") ||
		strings.Count(dnevnik.String(), "počinje usred krivulje iz izvoza") != 3 {
		t.Errorf("dnevnik:\n%s", dnevnik.String())
	}
}

// Zatečena datoteka čita se kao u gradnji arhive: razdoblje iz prva dva
// stupca, ostalo po zaglavlju, i uz oznaku BOM, odsječci istog početka
// zajedno. Starija datoteka bez stupca p4 prepiše se pod današnjim
// zaglavljem, a napomena s točkom-zarezom ostaje cijela. Redak sa samo
// razmacima i razdjelnicima gradnja preskače, pa ga preskače i spajanje;
// prije je spajanje takvu datoteku odbilo.
func TestSpojiKrivuljeCitaKaoGradnja(t *testing.T) {
	zateceno := "\ufeffvrijedi_od;vrijedi_do;od_cm;do_cm;oblik;p1;p2;p3;izvor;napomena\r\n" +
		"1976-01-01;1978-12-31;350;600;polinom;0;612,47;-845;DHMZ, HIS-2000;\r\n" +
		"   \r\n" +
		"1983-01-01;1983-12-31; -120 ;150;polinom;6,38;227,05;398,61;DHMZ;\"ručno; provjereno\"\r\n" +
		" ; ;\r\n" +
		"1976-01-01;1978-12-31;-50;350;polinom;1;2;3;DHMZ;\r\n" +
		";;;;;;;;;;\r\n"
	sp, err := SpojiKrivulje([]byte(zateceno), izvozKrivulja("1", godina(2001, 2001, "7")))
	if err != nil {
		t.Fatal(err)
	}
	zeli := ZaglavljeKrivulja + "\n" +
		"1976-01-01;1978-12-31;350;600;polinom;0;612,47;-845;;DHMZ, HIS-2000;\n" +
		"1976-01-01;1978-12-31;-50;350;polinom;1;2;3;;DHMZ;\n" +
		"1983-01-01;1983-12-31;-120;150;polinom;6,38;227,05;398,61;;DHMZ;\"ručno; provjereno\"\n" +
		redakKrivulje("2001-01-01", "", "7")
	if string(sp.CSV) != zeli || sp.Zatecenih != 2 || sp.ZatecenihOdsjecaka != 3 {
		t.Errorf("starija datoteka:\n%s", sp.CSV)
	}
}

// Točka-zarez na kraju zaglavlja i redaka, kakav zapišu Excel i
// LibreOffice, ne mijenja spajanje, kao ni gradnju: prazno ime stupca nije
// nepoznat stupac.
func TestSpojiKrivuljeTockaZarezNaKrajuZaglavlja(t *testing.T) {
	s := izvozKrivulja("1", godina(2001, 2001, "7"))
	redci := redakKrivulje("1990-01-01", "2000-12-31", "9") + redakKrivulje("2001-01-01", "", "1")
	ocekivano, err := SpojiKrivulje([]byte(ZaglavljeKrivulja+"\n"+redci), s)
	if err != nil {
		t.Fatal(err)
	}
	sp, err := SpojiKrivulje([]byte(ZaglavljeKrivulja+";\n"+strings.ReplaceAll(redci, ";\n", ";;\n")), s)
	if err != nil || string(sp.CSV) != string(ocekivano.CSV) || sp.Zatecenih != 2 {
		t.Errorf("zaglavlje sa ; na kraju: %v\n%s", err, sp.CSV)
	}
}

// Izvoz se čita kao i zatečena datoteka: dvije krivulje istog početka su
// jedna, sa svim odsječcima i krajem prve, a razdoblje bez odsječaka nije
// krivulja, pa zatečena krivulja istog početka ostaje. Otvorena ostaje
// krivulja najkasnijeg početka, i kad izvoz nije poredan.
func TestSpojiKrivuljeIzvozKaoGradnja(t *testing.T) {
	odsjecak := func(od, do int, p1 string) []Odsjecak {
		return []Odsjecak{{OdCm: od, DoCm: do, Oblik: models.OblikPolinom, P1: p1, P2: "200", P3: "300"}}
	}
	s := &Sadrzaj{Krivulje: []Krivulja{
		{Od: dan(2004, 1, 1), Do: dan(2004, 12, 31), Odsjecci: odsjecak(100, 500, "7")},
		{Od: dan(2001, 1, 1), Do: dan(2001, 12, 31), Odsjecci: odsjecak(-100, 100, "1")},
		{Od: dan(2001, 1, 1), Do: dan(2003, 12, 31), Odsjecci: odsjecak(100, 500, "4")},
		{Od: dan(1990, 1, 1), Do: dan(1990, 12, 31)},
	}}
	sp, err := SpojiKrivulje([]byte(ZaglavljeKrivulja+"\n"+redakKrivulje("1990-01-01", "2000-12-31", "9")), s)
	if err != nil {
		t.Fatal(err)
	}
	zeli := ZaglavljeKrivulja + "\n" +
		redakKrivulje("1990-01-01", "2000-12-31", "9") +
		"2001-01-01;2001-12-31;-100;100;polinom;1;200;300;;DHMZ, HIS-2000;\n" +
		"2001-01-01;2001-12-31;100;500;polinom;4;200;300;;DHMZ, HIS-2000;\n" +
		"2004-01-01;;100;500;polinom;7;200;300;;DHMZ, HIS-2000;\n"
	if string(sp.CSV) != zeli || sp.Krivulja != 3 || sp.Razlikuju != nil || strings.Join(sp.Ostaju, ",") != "1990-01-01" {
		t.Errorf("izvoz s dvostrukim i praznim razdobljem: %v %v\n%s", sp.Razlikuju, sp.Ostaju, sp.CSV)
	}
	if got := string(KrivuljeCSV(s)); got != strings.Replace(zeli, redakKrivulje("1990-01-01", "2000-12-31", "9"), "", 1) {
		t.Errorf("KrivuljeCSV:\n%s", got)
	}
}

// Redak koji gradnja ne bi pročitala, datum koji nije datum, broj koji nije
// broj, prvi redak koji nije zaglavlje i datoteka koja nije tablica
// zaustavljaju spajanje, a greška kaže koji je to redak u datoteci, i kad su
// prije njega prazni retci, i zašto. Datoteka koja retke dijeli samo znakom
// CR je jedan redak, pa poruka navodi samo njegov početak, i kad su ispod
// zaglavlja samo prazni redci. Redak koji završi samim CR-om spojio bi se sa
// sljedećim, pa i on zaustavlja spajanje. Kad se zatečena datoteka ne da
// pročitati, greška nosi njezin put.
func TestSpojiKrivuljeOdbija(t *testing.T) {
	s := izvozKrivulja("1", godina(2001, 2001, "7"))
	const (
		nijeZaglavlje = "nije zaglavlje kakvo treba („"
		moraImati     = "”). Prvi redak mora imati imena stupaca, npr. " + ZaglavljeKrivulja +
			", a svaki redak mora biti u svom retku datoteke"
		redak = "2000-01-01;;-100;600;polinom;1;200;300;;DHMZ, HIS-2000;"
	)
	for _, sl := range []struct {
		opis, zateceno, greska string
		redak                  int
	}{
		{"samo CR", strings.ReplaceAll(ZaglavljeKrivulja+"\n"+redakKrivulje("2000-01-01", "", "1"), "\n", "\r"),
			"redak 1: " + nijeZaglavlje + ZaglavljeKrivulja + " 2000-01-01;;-…" + moraImati, 1},
		{"samo CR, ispod samo prazni redci", strings.ReplaceAll(ZaglavljeKrivulja+"\n;;;;;;;;;;\n", "\n", "\r"),
			"redak 1: " + nijeZaglavlje + ZaglavljeKrivulja + " ;;;;;;;;;;" + moraImati, 1},
		{"redak sa samim CR-om", ZaglavljeKrivulja + "\n" + redak + "\r" + redakKrivulje("2001-01-01", "", "1"),
			"redak 2: „" + redak + " 2001-01-01;;-100;600;polinom;1;200;300;;DHMZ, HIS-2000;” u sebi ima znak CR, " +
				"pa je u jednom retku datoteke više redaka krivulje. Svaki redak mora biti u svom retku", 2},
		{"bez zaglavlja", redakKrivulje("2000-01-01", "", "1"), "redak 1: " + nijeZaglavlje + redak + moraImati, 1},
		{"nepoznat stupac", strings.Replace(ZaglavljeKrivulja, "izvor", "izvori", 1) + "\n" + redakKrivulje("2000-01-01", "", "1"),
			"redak 1: " + nijeZaglavlje + strings.Replace(ZaglavljeKrivulja, "izvor", "izvori", 1) + moraImati, 1},
		{"bez stupca p2", strings.Replace(ZaglavljeKrivulja, ";p2", "", 1) + "\n",
			"redak 1: " + nijeZaglavlje + strings.Replace(ZaglavljeKrivulja, ";p2", "", 1) + moraImati, 1},
		{"naslov iza praznog retka", "\nKrivulje protoka\n" + ZaglavljeKrivulja + "\n",
			"redak 2: " + nijeZaglavlje + "Krivulje protoka" + moraImati, 2},
		{"zarez među granicama", ZaglavljeKrivulja + "\n2001-01-01;;-100,600;polinom;4;5;6;;DHMZ;\n",
			"redak 2: „2001-01-01;;-100,600;polinom;4;5;6;;DHMZ;” u stupcu od_cm nema cijelog broja, nego „-100,600”, " +
				"npr. zbog zareza umjesto točke-zareza", 2},
		{"zarez među p-stupcima", ZaglavljeKrivulja + "\n\n2001-01-01;;-100;600;polinom;4,5;6;;DHMZ;\n",
			"redak 3: „2001-01-01;;-100;600;polinom;4,5;6;;DHMZ;” u stupcu p4 nema broja, nego „DHMZ”, " +
				"npr. zbog zareza umjesto točke-zareza", 3},
		{"kratak redak", ZaglavljeKrivulja + "\nkratak-redak\n",
			"redak 2: „kratak-redak” ima 1 stupac, a redak krivulje ih ima barem 8", 2},
		{"tri stupca", ZaglavljeKrivulja + "\n" + redakKrivulje("2000-01-01", "", "1") + "\n\na;b;c\n",
			"redak 5: „a;b;c” ima 3 stupca, a redak krivulje ih ima barem 8", 5},
		{"datum", ZaglavljeKrivulja + "\n2001-1-1;;0;100;polinom;1;2;3;;DHMZ;\n",
			"redak 2: „2001-1-1;;0;100;polinom;1;2;3;;DHMZ;” ne počinje datumom oblika 2001-01-01", 2},
		{"nije tablica", ZaglavljeKrivulja + "\n\n2001-01-01;\"x\"y;0\n", "redak 3: ne čita se kao tablica: ", 3},
	} {
		_, err := SpojiKrivulje([]byte(sl.zateceno), s)
		var nr *NecitljivRedak
		if !errors.As(err, &nr) || nr.Redak != sl.redak || !strings.HasPrefix(err.Error(), sl.greska) {
			t.Errorf("%s: %v", sl.opis, err)
		}
	}

	mapa := t.TempDir()
	put := filepath.Join(mapa, "letva_hq_krivulje.csv")
	if sp, err := SpojiSDatotekom(put, s); err != nil || string(sp.CSV) != string(KrivuljeCSV(s)) {
		t.Errorf("bez datoteke: %v\n%s", err, sp.CSV)
	}
	if err := os.WriteFile(put, []byte(ZaglavljeKrivulja+"\nkratak-redak\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SpojiSDatotekom(put, s); err == nil || !strings.HasPrefix(err.Error(), put+": redak 2: „kratak-redak”") {
		t.Errorf("nečitljiv redak: %v", err)
	}
	if _, err := SpojiSDatotekom(mapa, s); err == nil || !strings.Contains(err.Error(), mapa) {
		t.Errorf("mapa umjesto datoteke: %v", err)
	}
}

// Izvornik ide pod svojim imenom. Kad pod njim stoji drugi izvoz, dobiva
// šifru postaje (bez znakova koji bi izašli iz mape), pa redni broj; isti
// izvoz ostaje pod imenom pod kojim već stoji.
func TestImeIzvornika(t *testing.T) {
	mapa := t.TempDir()
	zapisi := func(ime, sadrzaj string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(mapa, ime), []byte(sadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, sl := range []struct {
		opis, ime, sifra, sadrzaj, zeli string
		prije                           func()
	}{
		{"prazna mapa", "izvoz/krivulje.csv", "9150", "A", "krivulje.csv", func() {}},
		{"isti izvoz", "krivulje.csv", "9150", "A", "krivulje.csv", func() { zapisi("krivulje.csv", "A") }},
		{"drugi izvoz", "krivulje.csv", " ../91/50 ", "B", "krivulje-9150.csv", func() {}},
		{"drugi izvoz iste postaje", "krivulje.csv", "9150", "C", "krivulje-9150-2.csv", func() { zapisi("krivulje-9150.csv", "B") }},
		{"bez šifre", "krivulje.csv", "", "D", "krivulje-2.csv", func() {}},
	} {
		sl.prije()
		if got, err := imeIzvornika(mapa, sl.ime, sl.sifra, []byte(sl.sadrzaj)); err != nil || got != sl.zeli {
			t.Errorf("%s: %q, %v", sl.opis, got, err)
		}
	}

	mapaNaMjestu(t, mapa, "profil.csv")
	if _, err := imeIzvornika(mapa, "profil.csv", "", nil); err == nil {
		t.Error("mapa na mjestu izvornika je prošla")
	}
	puna := t.TempDir()
	for _, ime := range kandidatiImena("k.csv", "") {
		if err := os.WriteFile(filepath.Join(puna, ime), []byte("drugi"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := imeIzvornika(puna, "k.csv", "", []byte("novi")); err == nil ||
		err.Error() != "u mapi "+puna+" već je 99 drugih izvoza pod imenima od k.csv do k-99.csv" {
		t.Errorf("puna mapa: %v", err)
	}
}

// Zapis krivulja: izvornik se sprema prvi, pa datoteka; svaki neuspio korak
// kaže što nije uspjelo.
func TestZapisiKrivulje(t *testing.T) {
	s := izvozKrivulja("9150", godina(2001, 2001, "7"))
	s.Ime = "krivulje.csv"
	hq := filepath.Join(t.TempDir(), "hq")
	put := filepath.Join(hq, "letva_hq_krivulje.csv")
	if ime, err := ZapisiKrivulje(put, []byte("csv"), s, []byte("izvoz")); err != nil || ime != "krivulje.csv" ||
		procitajDatoteku(t, put) != "csv" || procitajDatoteku(t, filepath.Join(hq, "izvornik", "krivulje.csv")) != "izvoz" {
		t.Errorf("zapis: %q, %v", ime, err)
	}

	if _, err := ZapisiKrivulje(filepath.Join(ciljDatoteka(t), "x.csv"), nil, s, nil); err == nil {
		t.Error("mapa izvornika pod datotekom je prošla")
	}
	c := t.TempDir()
	mapaNaMjestu(t, c, "izvornik", "krivulje.csv")
	if _, err := ZapisiKrivulje(filepath.Join(c, "x.csv"), nil, s, nil); err == nil ||
		!strings.HasPrefix(err.Error(), "izvornik se nije spremio: ") {
		t.Errorf("mapa na mjestu izvornika: %v", err)
	}
	c = t.TempDir()
	mapaNaMjestu(t, c, "x.csv")
	if _, err := ZapisiKrivulje(filepath.Join(c, "x.csv"), nil, s, []byte("izvoz")); err == nil ||
		!strings.HasPrefix(err.Error(), "upis nije uspio: ") {
		t.Errorf("mapa na mjestu krivulja: %v", err)
	}
	if procitajDatoteku(t, filepath.Join(c, "izvornik", "krivulje.csv")) != "izvoz" {
		t.Error("izvornik nije spremljen prije datoteke krivulja")
	}

	if os.Geteuid() == 0 {
		t.Skip("pod rootom prava nad mapom ne vrijede")
	}
	c = t.TempDir()
	mapaNaMjestu(t, c, "izvornik")
	if err := os.Chmod(filepath.Join(c, "izvornik"), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(c, "izvornik"), 0o755) })
	if _, err := ZapisiKrivulje(filepath.Join(c, "x.csv"), nil, s, []byte("izvoz")); err == nil ||
		!strings.HasPrefix(err.Error(), "izvornik se nije spremio: ") {
		t.Errorf("izvornik u mapu samo za čitanje: %v", err)
	}
	if _, err := os.Stat(filepath.Join(c, "x.csv")); !os.IsNotExist(err) {
		t.Errorf("krivulje su zapisane iako izvornik nije: %v", err)
	}
}
