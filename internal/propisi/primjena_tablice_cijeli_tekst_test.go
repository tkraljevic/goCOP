package propisi

import (
	"reflect"
	"strings"
	"testing"

	"gocop/internal/models"
)

// propisSTablicama je izmišljeni zakon iz primjena_test.go s tablicom uz
// članak 4. i prilogom koji je samo tablica. celije su ćelije priloga.
func propisSTablicama(t *testing.T, celije ...string) models.Propis {
	t.Helper()
	p := propisZaStanje(t)
	for i := range p.Dijelovi {
		if p.Dijelovi[i].Oznaka == "clanak-4" {
			p.Dijelovi[i].Stavci = append(p.Dijelovi[i].Stavci, models.StavakPropisa{Tablica: &models.TablicaPropisa{
				Retci: [][]models.CelijaTablice{{{Tekst: "Tko"}, {Tekst: "Gdje"}}, {{Tekst: "Rukovoditelj obrane"}, {Tekst: "nasip"}}}}})
		}
	}
	var redak []models.CelijaTablice
	for _, c := range celije {
		redak = append(redak, models.CelijaTablice{Tekst: c})
	}
	p.Dijelovi = append(p.Dijelovi, models.DioPropisa{Oznaka: "prilog-1", Vrsta: models.DioPrilog, Broj: "1.",
		Stavci: []models.StavakPropisa{{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{redak}}}}})
	return p
}

// celijeDijela su ćelije tablica dijela, redom
func celijeDijela(d models.DioPropisa) []string {
	var out []string
	for _, s := range d.Stavci {
		if s.Tablica == nil {
			continue
		}
		for _, r := range s.Tablica.Retci {
			for _, c := range r {
				out = append(out, c.Tekst)
			}
		}
	}
	return out
}

const napomenaUTablici = "U tablici riječi »rukovoditelj obrane« stoje velikim slovima ili su prelomljene u dva retka ćelije, " +
	"pa ih program ondje nije zamijenio. Ostale su zamijenjene. Provjeri tablicu."

const uputaRukovoditelj = "U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »rukovoditelj« zamjenjuju se riječima: »voditelj«."

// Pregled 23. 12. 2026.: zamjena u cijelom tekstu nije dirala tablice i to
// nije javljala. Sad mijenja i ćelije, istim pravilom kao tekst (cijela
// riječ, veliko početno slovo), a tekst iz kojeg se primjenjuje ostaje isti.
func TestZamjenaUCijelomTekstuMijenjaTablice(t *testing.T) {
	p := propisSTablicama(t, "rukovoditelj", "rukovoditeljica", "zamjenik")
	p2 := p
	p2.Dijelovi = propisSTablicama(t, "rukovoditelj", "rukovoditeljica", "zamjenik").Dijelovi
	pr := primijeniIzmjenu(t, &p2, []string{uputaRukovoditelj})
	sveUputePrimijenjene(t, pr, 1)
	if got := celijeDijela(dioPoOznaci(t, pr.Dijelovi, "prilog-1")); !reflect.DeepEqual(got, []string{"voditelj", "rukovoditeljica", "zamjenik"}) {
		t.Errorf("ćelije priloga: %q", got)
	}
	if got := celijeDijela(dioPoOznaci(t, pr.Dijelovi, "clanak-4")); !reflect.DeepEqual(got, []string{"Tko", "Gdje", "Voditelj obrane", "nasip"}) {
		t.Errorf("ćelije članka 4.: %q", got)
	}
	if !reflect.DeepEqual(p2.Dijelovi, p.Dijelovi) {
		t.Error("primjena je promijenila tablicu u tekstu iz kojeg se primjenjuje")
	}
}

// Kad su riječi samo u tablici, uputa je primijenjena, a ne „nema riječi”.
func TestZamjenaUCijelomTekstuSamoUTablici(t *testing.T) {
	p := propisSTablicama(t, "crpka Probna")
	pr := primijeniIzmjenu(t, &p, []string{"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »crpka« zamjenjuju se riječima: »crpna stanica«."})
	sveUputePrimijenjene(t, pr, 1)
	if got := celijeDijela(dioPoOznaci(t, pr.Dijelovi, "prilog-1")); got[0] != "crpna stanica Probna" {
		t.Errorf("ćelija priloga: %q", got)
	}
}

// Prilog koji je samo tablica dolazi na potvrdu kad se u njemu nešto
// promijeni.
func TestPrilogSamoTablicaCekaPotvrdu(t *testing.T) {
	p := propisSTablicama(t, "rukovoditelj")
	iz := izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "", []string{uputaRukovoditelj})
	s := SloziStanje(p, []models.IzmjenaPropisa{iz}, nil, 1)
	if got := oznakeCekanja(s.Cekaju); !strings.Contains(got, "prilog-1") {
		t.Fatalf("čekaju %s, želi i prilog-1", got)
	}
	for _, c := range s.Cekaju {
		if c.Oznaka == "prilog-1" && (c.Prijedlog == nil || celijeDijela(*c.Prijedlog)[0] != "voditelj") {
			t.Errorf("prijedlog priloga: %+v", c.Prijedlog)
		}
	}
}

// Ćeliju u kojoj riječi stoje velikim slovima ili prelaze u novi redak
// ćelije program ne mijenja. Uputa tada ima napomenu i nije samo
// „primijenjena”, a prilog čeka potvrdu s tom napomenom.
func TestZamjenaUCijelomTekstuNesigurnaCelija(t *testing.T) {
	p := propisSTablicama(t, "RUKOVODITELJ OBRANE", "rukovoditelj\nobrane", "rukovoditelj obrane")
	uputa := "U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »rukovoditelj obrane« zamjenjuju se riječima: »voditelj obrane«."
	pr := primijeniIzmjenu(t, &p, []string{uputa})
	if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || pr.Ishodi[0].Napomena != napomenaUTablici {
		t.Fatalf("ishodi: %+v", pr.Ishodi)
	}
	if got := celijeDijela(dioPoOznaci(t, pr.Dijelovi, "prilog-1")); !reflect.DeepEqual(got, []string{"RUKOVODITELJ OBRANE", "rukovoditelj\nobrane", "voditelj obrane"}) {
		t.Errorf("ćelije priloga: %q", got)
	}
	if got := ispisDijela(dioPoOznaci(t, pr.Dijelovi, "clanak-4")); !strings.Contains(got, "Nadzor provodi voditelj obrane.") {
		t.Errorf("članak 4.:\n%s", got)
	}

	iz := izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "", []string{uputa})
	s := SloziStanje(p, []models.IzmjenaPropisa{iz}, nil, 1)
	nadjen := false
	for _, c := range s.Cekaju {
		if c.Oznaka == "prilog-1" {
			nadjen = true
			if len(c.Napomene) != 1 || c.Napomene[0] != napomenaUTablici {
				t.Errorf("napomene priloga: %v", c.Napomene)
			}
		}
	}
	if !nadjen {
		t.Errorf("prilog ne čeka potvrdu: %s", oznakeCekanja(s.Cekaju))
	}
}

// Propis složen prije popravka: potvrda članka s tablicom ostaje važeća i
// stanje zadržava potvrđeni tekst, s tablicom kakva je bila. Program je ne
// poništava. Prilog koji je samo tablica nije bio na potvrdi, pa sad čeka,
// a stanje nije potvrđeno dok ga administrator ne potvrdi.
func TestPotvrdaPrijePopravkaOstaje(t *testing.T) {
	p := propisSTablicama(t, "rukovoditelj")
	iz := izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "", []string{uputaRukovoditelj})
	s := SloziStanje(p, []models.IzmjenaPropisa{iz}, nil, 1)
	var potvrde []models.PotvrdaClanka
	for _, pt := range prihvati(s.Cekaju, p.ID) {
		if pt.Oznaka == "prilog-1" {
			continue // stari program prilog nije stavio na potvrdu
		}
		if pt.Oznaka == "clanak-4" {
			pt.Dio.Stavci[len(pt.Dio.Stavci)-1].Tablica.Retci[1][0].Tekst = "Rukovoditelj obrane" // stari prijedlog
		}
		potvrde = append(potvrde, pt)
	}
	s = SloziStanje(p, []models.IzmjenaPropisa{iz}, potvrde, 1)
	if s.Potvrdeno || oznakeCekanja(s.Cekaju) != "prilog-1" {
		t.Fatalf("potvrđeno %v, čekaju %s; želi da čeka samo prilog-1", s.Potvrdeno, oznakeCekanja(s.Cekaju))
	}
	for _, d := range s.Dijelovi {
		if d.Dio.Oznaka == "clanak-4" {
			if got := celijeDijela(d.Dio); got[2] != "Rukovoditelj obrane" {
				t.Errorf("članak 4. u stanju: %q, želi potvrđeni tekst", got)
			}
		}
	}
}

// Uputa za cijeli članak mijenja i njegovu tablicu, istim pravilom kao
// zamjena u cijelom tekstu. Isto vrijedi za brisanje i dodavanje riječi.
func TestUputaZaClanakMijenjaTablicu(t *testing.T) {
	slucajevi := []struct{ uputa, tekst, celija string }{
		{"U članku 4. riječ: »rukovoditelj« zamjenjuje se riječju: »voditelj«.", "Nadzor provodi voditelj obrane.", "Voditelj obrane"},
		{"U članku 4. riječ: »obrane« briše se.", "Nadzor provodi rukovoditelj.", "Rukovoditelj"},
		{"U članku 4. iza riječi: »rukovoditelj« dodaju se riječi: »i zamjenik«.", "Nadzor provodi rukovoditelj i zamjenik obrane.", "Rukovoditelj i zamjenik obrane"},
	}
	for _, s := range slucajevi {
		p := propisSTablicama(t, "x")
		pr := primijeniIzmjenu(t, &p, []string{s.uputa})
		sveUputePrimijenjene(t, pr, 1)
		c4 := dioPoOznaci(t, pr.Dijelovi, "clanak-4")
		if got := ispisDijela(c4); !strings.Contains(got, s.tekst) {
			t.Errorf("%s\ntekst:\n%s", s.uputa, got)
		}
		if got := celijeDijela(c4); got[2] != s.celija {
			t.Errorf("%s\nćelija %q, želi %q", s.uputa, got[2], s.celija)
		}
	}
}

// Tablicu uz stavak program ne mijenja kad uputa cilja stavak, ali kaže da
// su riječi i u njoj.
func TestUputaZaStavakJaviTablicuUzNjega(t *testing.T) {
	p := propisSTablicama(t, "x")
	pr := primijeniIzmjenu(t, &p, []string{"U članku 4. stavku 1. riječ: »rukovoditelj« zamjenjuje se riječju: »voditelj«."})
	zeli := "Riječi »rukovoditelj« ima i u tablici uz stavak 1. Tablicu uz stavak ili točku program ne mijenja. Provjeri tablicu."
	if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || pr.Ishodi[0].Napomena != zeli {
		t.Fatalf("ishodi: %+v", pr.Ishodi)
	}
	c4 := dioPoOznaci(t, pr.Dijelovi, "clanak-4")
	if got := ispisDijela(c4); !strings.Contains(got, "Nadzor provodi voditelj obrane.") {
		t.Errorf("članak 4.:\n%s", got)
	}
	if got := celijeDijela(c4); got[2] != "Rukovoditelj obrane" {
		t.Errorf("ćelija %q, želi nepromijenjenu", got[2])
	}
}

// Novi izraz koji sadrži stari s velikim početnim slovom ne zamjenjuje se
// još jednom: oba oblika traže se jednim prolazom.
func TestZamjenaJednimProlazom(t *testing.T) {
	s := "Rukovoditelj i rukovoditelj"
	if n := zamijeniUSvima([]*string{&s}, "rukovoditelj", "glavni Rukovoditelj"); n != 2 || s != "Glavni Rukovoditelj i glavni Rukovoditelj" {
		t.Errorf("%d zamjene, %q", n, s)
	}
}

// Naslov priloga velikim slovima program ne mijenja, nego to kaže.
func TestZamjenaUCijelomTekstuNaslovVelikimSlovima(t *testing.T) {
	p := propisSTablicama(t, "x")
	for i := range p.Dijelovi {
		if p.Dijelovi[i].Oznaka == "prilog-1" {
			p.Dijelovi[i].Naslov = "POPIS RUKOVODITELJA OBRANE"
		}
	}
	pr := primijeniIzmjenu(t, &p, []string{"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »rukovoditelja« zamjenjuju se riječima: »voditelja«."})
	zeli := "U naslovu riječi »rukovoditelja« stoje velikim slovima, pa ih program ondje nije zamijenio. Provjeri naslov."
	if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || pr.Ishodi[0].Napomena != zeli {
		t.Fatalf("ishodi: %+v", pr.Ishodi)
	}
	if got := dioPoOznaci(t, pr.Dijelovi, "prilog-1").Naslov; got != "POPIS RUKOVODITELJA OBRANE" {
		t.Errorf("naslov %q", got)
	}
}

// Kad nijedna zamjena nije napravljena, napomena ne kaže da su ostale
// riječi zamijenjene.
func TestNapomenaBezIjedneZamjene(t *testing.T) {
	p := propisSTablicama(t, "CRPKA")
	pr := primijeniIzmjenu(t, &p, []string{"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »crpka« zamjenjuju se riječima: »stanica«."})
	zeli := "U tablici riječi »crpka« stoje velikim slovima ili su prelomljene u dva retka ćelije, pa ih program ondje nije zamijenio. Provjeri tablicu."
	if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || pr.Ishodi[0].Napomena != zeli {
		t.Fatalf("ishodi: %+v", pr.Ishodi)
	}
}

// Brisanje riječi ne briše riječ s velikim početnim slovom, pa ćelija
// „Rukovoditelj obrane” ostaje ista, a uputa to kaže.
func TestBrisanjeRijeciUTabliciSVelikimSlovom(t *testing.T) {
	p := propisSTablicama(t, "x")
	pr := primijeniIzmjenu(t, &p, []string{"U članku 4. riječ: »rukovoditelj« briše se."})
	zeli := "U tablici riječi »rukovoditelj« počinju velikim slovom, pisane su velikim slovima ili su prelomljene u dva retka, " +
		"pa ih program ondje nije obrisao. Ostale su obrisane. Provjeri tablicu."
	if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || pr.Ishodi[0].Napomena != zeli {
		t.Fatalf("ishodi: %+v", pr.Ishodi)
	}
	if got := celijeDijela(dioPoOznaci(t, pr.Dijelovi, "clanak-4")); got[2] != "Rukovoditelj obrane" {
		t.Errorf("ćelija %q", got[2])
	}
}

// Uputa za prilog ne mijenja naslov priloga, ali kaže da su riječi i u
// njemu.
func TestUputaZaPrilogJaviNaslov(t *testing.T) {
	p := propisSTablicama(t, "rukovoditelj")
	for i := range p.Dijelovi {
		if p.Dijelovi[i].Oznaka == "prilog-1" {
			p.Dijelovi[i].Naslov = "Popis: rukovoditelj obrane"
		}
	}
	pr := Primijeni(p.Dijelovi, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaZamjenaRijeci,
		Cilj: models.CiljUpute{Clanci: []string{"prilog-1"}}, Stari: "rukovoditelj", Novi: "voditelj"}})
	zeli := "Riječi »rukovoditelj« ima i u naslovu priloga, a njega program uz ovu odredbu ne mijenja. Provjeri naslov."
	if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || pr.Ishodi[0].Napomena != zeli {
		t.Fatalf("ishodi: %+v", pr.Ishodi)
	}
	pd := dioPoOznaci(t, pr.Dijelovi, "prilog-1")
	if pd.Naslov != "Popis: rukovoditelj obrane" || celijeDijela(pd)[0] != "voditelj" {
		t.Errorf("prilog: naslov %q, ćelije %q", pd.Naslov, celijeDijela(pd))
	}
}

// Dodavanje riječi kaže da riječi nisu dodane, a ne da nisu zamijenjene.
func TestDodavanjeRijeciUTabliciNapomena(t *testing.T) {
	p := propisSTablicama(t, "RUKOVODITELJ", "rukovoditelj")
	pr := Primijeni(p.Dijelovi, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaDodavanjeRijeci,
		Cilj: models.CiljUpute{Clanci: []string{"prilog-1"}}, Stari: "rukovoditelj", Novi: "obrane"}})
	zeli := "U tablici riječi »rukovoditelj« stoje velikim slovima ili su prelomljene u dva retka ćelije, " +
		"pa program ondje nije dodao riječi. Na ostalim mjestima su dodane. Provjeri tablicu."
	if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || pr.Ishodi[0].Napomena != zeli {
		t.Fatalf("ishodi: %+v", pr.Ishodi)
	}
	if got := celijeDijela(dioPoOznaci(t, pr.Dijelovi, "prilog-1")); got[0] != "RUKOVODITELJ" || got[1] != "rukovoditelj obrane" {
		t.Errorf("ćelije %q", got)
	}
}

// Napomena o naslovu kod brisanja ne spominje dva retka, a kad ništa nije
// obrisano, ne kaže da su ostale obrisane.
func TestBrisanjeRijeciUNaslovuNapomena(t *testing.T) {
	z := zamjenaRijeci{stari: "rukovoditelj", vrsta: models.UputaBrisanjeRijeci}
	naslov := "POPIS: Rukovoditelj"
	z.naslov(&naslov)
	zeli := "U naslovu riječi »rukovoditelj« počinju velikim slovom ili su pisane velikim slovima, " +
		"pa ih program ondje nije obrisao. Provjeri naslov."
	if got := z.napomena(); got != zeli || naslov != "POPIS: Rukovoditelj" {
		t.Errorf("napomena %q, naslov %q", got, naslov)
	}
}

// Kad su riječi nezamijenjene i u tablici i u naslovu, napomena kaže oboje.
func TestNapomenaTabliceINaslova(t *testing.T) {
	z := zamjenaRijeci{stari: "rukovoditelj", novi: "voditelj", vrsta: models.UputaCijeliTekst}
	celija, naslov := "RUKOVODITELJ", "POPIS: RUKOVODITELJ"
	z.celije([]*string{&celija})
	z.naslov(&naslov)
	zeli := "U tablici i naslovu riječi »rukovoditelj« stoje velikim slovima ili su prelomljene u dva retka ćelije, " +
		"pa ih program ondje nije zamijenio. Provjeri tablicu i naslov."
	if got := z.napomena(); got != zeli {
		t.Errorf("napomena %q", got)
	}
}

// Brisanje riječi u cijelom tekstu, članku ili stavku ne briše riječ s
// velikim početnim slovom na početku rečenice i to javlja napomenom.
func TestBrisanjeRijeciNaPocetkuReceniceDajeNapomenu(t *testing.T) {
	dijelovi := []models.DioPropisa{
		{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Stavci: []models.StavakPropisa{
			{Oznaka: "(1)", Tekst: "Čuvar obilazi nasip. Taj čuvar vodi dnevnik."},
		}},
		{Oznaka: "clanak-2", Vrsta: models.DioClanak, Broj: "2.", Stavci: []models.StavakPropisa{
			{Oznaka: "(1)", Tekst: "Nasip čuva čuvar."},
		}},
	}
	zeli := "U tekstu riječi »čuvar« počinju velikim slovom ili su pisane velikim slovima, " +
		"pa ih program ondje nije obrisao. Ostale su obrisane. Provjeri tekst."

	// 1. Cijeli tekst
	pr := Primijeni(dijelovi, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaCijeliTekst,
		Tekst: "U cijelom tekstu briše se riječ »čuvar«.", Stari: "čuvar"}})
	if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || !pr.Ishodi[0].Provjera || pr.Ishodi[0].Napomena != zeli {
		t.Fatalf("cijeli tekst: %+v", pr.Ishodi)
	}
	if got := pr.Dijelovi[0].Stavci[0].Tekst; got != "Čuvar obilazi nasip. Taj vodi dnevnik." {
		t.Errorf("članak 1.: %q", got)
	}

	// 2. Cijeli članak i pojedini stavak
	for _, cilj := range []models.CiljUpute{
		{Clanci: []string{"clanak-1"}},
		{Clanci: []string{"clanak-1"}, Stavci: []string{"1"}},
	} {
		pr = Primijeni(dijelovi, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaBrisanjeRijeci, Cilj: cilj, Stari: "čuvar"}})
		if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || !pr.Ishodi[0].Provjera || pr.Ishodi[0].Napomena != zeli {
			t.Errorf("cilj %+v: %+v", cilj, pr.Ishodi)
		}
	}

	// 3. Riječ postoji samo s velikim početnim slovom (ništa nije obrisano)
	samoVeliko := []models.DioPropisa{{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Stavci: []models.StavakPropisa{
		{Oznaka: "(1)", Tekst: "Čuvar obilazi nasip."},
	}}}
	pr = Primijeni(samoVeliko, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaCijeliTekst, Stari: "čuvar"}})
	zeliBez := "U tekstu riječi »čuvar« počinju velikim slovom ili su pisane velikim slovima, pa ih program ondje nije obrisao. Provjeri tekst."
	if len(pr.Ishodi) != 1 || pr.Ishodi[0].Primijenjena || pr.Ishodi[0].Provjera || pr.Ishodi[0].Napomena != zeliBez {
		t.Errorf("samo veliko slovo: %+v", pr.Ishodi)
	}

	// 4. Tekst, tablica i naslov zajedno
	z := zamjenaRijeci{stari: "čuvar", vrsta: models.UputaCijeliTekst}
	t1, t2, t3 := "Čuvar obilazi.", "ČUVAR", "Čuvar nasipa"
	z.tekstovi([]*string{&t1})
	z.celije([]*string{&t2})
	z.naslov(&t3)
	if got := z.napomena(); !strings.HasPrefix(got, "U tekstu, tablici i naslovu") || !strings.HasSuffix(got, "Provjeri tekst, tablicu i naslov.") {
		t.Errorf("sva tri mjesta: %q", got)
	}
}

// Dodavanje riječi iza ili ispred riječi u cijelom tekstu (i u već
// učitanoj izmjeni) dodaje nove riječi umjesto da obriše postojeće.
func TestDodavanjeRijeciUCijelomTekstu(t *testing.T) {
	osnova := func() *models.Propis {
		return &models.Propis{
			ID: "p-dodaj", NN: models.IzdanjeNN{Godina: 2026, Broj: 12, Akt: 1},
			Dijelovi: []models.DioPropisa{{
				Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.",
				Stavci: []models.StavakPropisa{
					{Oznaka: "(1)", Tekst: "Čuvar obilazi. Taj čuvar vodi dnevnik."},
					{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "ČUVAR"}}}}},
				},
			}},
		}
	}
	for _, c := range []struct {
		ime, uputa, zeli string
	}{
		{"iza riječi",
			"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) iza riječi: »čuvar« dodaju se riječi: »nasipa«.",
			"Čuvar nasipa obilazi. Taj čuvar nasipa vodi dnevnik."},
		{"iza riječi sa zarezom",
			"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) iza riječi: »čuvar« stavlja se zarez i dodaju riječi: »ophodar«.",
			"Čuvar, ophodar obilazi. Taj čuvar, ophodar vodi dnevnik."},
		{"ispred riječi",
			"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) ispred riječi: »čuvar« dodaju se riječi: »glavni«.",
			"Glavni čuvar obilazi. Taj glavni čuvar vodi dnevnik."},
	} {
		t.Run(c.ime, func(t *testing.T) {
			pr := primijeniIzmjenu(t, osnova(), []string{c.uputa})
			if got := pr.Dijelovi[0].Stavci[0].Tekst; got != c.zeli {
				t.Errorf("tekst %q, želi %q", got, c.zeli)
			}
			if len(pr.Ishodi) != 1 || !strings.Contains(pr.Ishodi[0].Napomena, "nije dodao riječi") {
				t.Errorf("ishodi %+v", pr.Ishodi)
			}
		})
	}

	// Radnja koja nije zamjena/brisanje/dodavanje uz riječ ne postaje cijeli tekst.
	for _, s := range []string{
		"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) na kraju rečenice točka se zamjenjuje zarezom i dodaju se riječi: »i ophodar«.",
		"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) članak 5. briše se.",
	} {
		upute := PrepoznajUpute([]models.DioPropisa{{
			Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.",
			Stavci: []models.StavakPropisa{{Tekst: s}},
		}})
		if len(upute) != 1 || upute[0].Vrsta == models.UputaCijeliTekst {
			t.Errorf("%q ne smije biti cijeli tekst: %+v", s, upute)
		}
	}
}
