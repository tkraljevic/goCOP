package propisi

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"gocop/internal/models"
)

// izmisljeniZakon je izmišljen tekst, nije propis: zakon s glavama,
// člancima s naslovima, stavcima, točkama, podtočkama i rečenicom iza
// nabrajanja, na kojem se primjenjuju izmišljene izmjene.
const izmisljeniZakon = `ZAKON O ČUVANJU NASIPA
I. OPĆE ODREDBE
Predmet zakona
Članak 1.
(1) Ovim se Zakonom uređuje čuvanje nasipa uz rijeku Primjericu.
(2) Zakon se ne odnosi na kanale.
Pojmovi
Članak 2.
U smislu ovoga Zakona pojmovi imaju sljedeća značenja:
1. nasip je zemljani bedem uz rijeku
2. čuvar je osoba koja obilazi nasip
3. ustava je građevina na kanalu
II. ČUVARI
Dužnosti čuvara
Članak 3.
(1) Čuvar obilazi nasip svaki dan i noću.
(2) Čuvar nasipa piše izvješće:
1. o stanju nasipa
2. o vodostaju, i to:
2.1. ujutro
2.2. navečer
3. o kvarovima.
Izvješće ima jednu stranicu.
(3) Izvješće se predaje rukovoditelju u roku od 9 dana.
(4) Kazna je od 100,00 do 500,00 kuna.
Nadzor
Članak 4.
Nadzor provodi rukovoditelj obrane.
Članak 5.
Ovaj Zakon stupa na snagu osmoga dana od dana objave u »Narodnim novinama«.`

// osnovaZaPrimjenu je izmišljeni zakon podijeljen kao zalijepljen tekst.
func osnovaZaPrimjenu(t *testing.T) *models.Propis {
	t.Helper()
	p := Podijeli(ProcitajTekst(izmisljeniZakon).Odlomci)
	if len(p.Upozorenja) != 0 {
		t.Fatalf("upozorenja podjele: %+v", p.Upozorenja)
	}
	return &models.Propis{Naziv: "Zakon o čuvanju nasipa", Dijelovi: p.Dijelovi}
}

// primijeniIzmjenu slaže zalijepljen tekst izmjene od zadanih članaka,
// dijeli ga kao i pravu izmjenu, prepoznaje upute, veže ih uz osnovu i
// primjenjuje.
func primijeniIzmjenu(t *testing.T, osnova *models.Propis, clanci ...[]string) Primjena {
	t.Helper()
	var tekst []string
	for i, retci := range clanci {
		tekst = append(append(tekst, fmt.Sprintf("Članak %d.", i+1)), retci...)
	}
	d := Podijeli(ProcitajTekst(strings.Join(tekst, "\n")).Odlomci).Dijelovi
	u, upozorenja := PoveziSOsnovom(PrepoznajUpute(d), osnova)
	if len(upozorenja) != 0 {
		t.Fatalf("povezivanje: %+v", upozorenja)
	}
	return Primijeni(osnova.Dijelovi, u)
}

// ispisDijela je dio u recima: naslov, pa stavci s oznakom i točke
// uvučene po razini, a rečenica iza nabrajanja s „=”.
func ispisDijela(d models.DioPropisa) string {
	retci := []string{"# " + d.Naslov}
	for _, s := range d.Stavci {
		retci = append(retci, strings.TrimSpace(s.Oznaka+" "+s.Tekst))
		retci = ispisTocaka(retci, s.Tocke, "  ")
		if s.Nastavak != "" {
			retci = append(retci, "= "+s.Nastavak)
		}
	}
	return strings.Join(retci, "\n")
}

func ispisTocaka(retci []string, tt []models.TockaPropisa, uvlaka string) []string {
	for _, x := range tt {
		retci = append(retci, uvlaka+strings.TrimSpace(x.Oznaka+" "+x.Tekst))
		retci = ispisTocaka(retci, x.Tocke, uvlaka+"  ")
	}
	return retci
}

func dioPoOznaci(t *testing.T, d []models.DioPropisa, oznaka string) models.DioPropisa {
	t.Helper()
	for _, x := range d {
		if x.Oznaka == oznaka {
			return x
		}
	}
	t.Fatalf("nema dijela %s", oznaka)
	return models.DioPropisa{}
}

func oznakeDijelova(d []models.DioPropisa) string {
	var o []string
	for _, x := range d {
		o = append(o, x.Oznaka)
	}
	return strings.Join(o, " ")
}

// sveUputePrimijenjene javlja grešku za svaku uputu koja nije primijenjena.
func sveUputePrimijenjene(t *testing.T, p Primjena, broj int) {
	t.Helper()
	if len(p.Ishodi) != broj {
		t.Errorf("%d ishoda, želi %d: %+v", len(p.Ishodi), broj, p.Ishodi)
	}
	for _, x := range p.Ishodi {
		if !x.Primijenjena || x.Napomena != "" {
			t.Errorf("uputa %d nije primijenjena: %s", x.Redni, x.Napomena)
		}
	}
}

// Odluke (25. 11. 2026.): program predlaže novi tekst članka iz svake vrste
// upute, a administrator ga poslije potvrđuje. Svaki slučaj je jedan
// članak izmjene i tekst jednog članka nakon nje.
func TestPrimjenaPoVrstiUpute(t *testing.T) {
	for _, s := range []struct {
		ime    string
		retci  []string
		clanak string
		zeli   string
	}{
		{"zamjena riječi",
			[]string{"U članku 1. stavku 1. riječi: »rijeku Primjericu« zamjenjuju se riječima: »rijeke Primjericu i Oglednicu«."},
			"clanak-1", "# Predmet zakona\n(1) Ovim se Zakonom uređuje čuvanje nasipa uz rijeke Primjericu i Oglednicu.\n(2) Zakon se ne odnosi na kanale."},
		{"zamjena broja",
			[]string{"U članku 3. stavku 3. broj: »9« zamjenjuje se brojem: »15«."},
			"clanak-3", "(3) Izvješće se predaje rukovoditelju u roku od 15 dana."},
		{"brisanje riječi",
			[]string{"U članku 3. stavku 1. riječi: »i noću« brišu se."},
			"clanak-3", "(1) Čuvar obilazi nasip svaki dan."},
		{"dodavanje iza riječi sa zarezom",
			[]string{"U članku 1. stavku 1. iza riječi: »nasipa« stavlja se zarez i dodaju riječi: »ustava«."},
			"clanak-1", "(1) Ovim se Zakonom uređuje čuvanje nasipa, ustava uz rijeku Primjericu."},
		{"dodavanje iza riječi",
			[]string{"U članku 3. stavku 1. iza riječi: »nasip« dodaje se riječ: »pješice«."},
			"clanak-3", "(1) Čuvar obilazi nasip pješice svaki dan i noću."},
		{"dodavanje ispred riječi",
			[]string{"U članku 4. ispred riječi: »rukovoditelj« dodaje se riječ: »glavni«."},
			"clanak-4", "Nadzor provodi glavni rukovoditelj obrane."},
		{"dodavanje na kraju rečenice",
			[]string{"U članku 1. stavku 2. na kraju rečenice točka se zamjenjuje zarezom i dodaju se riječi: »osim kanala uz nasip«."},
			"clanak-1", "(2) Zakon se ne odnosi na kanale, osim kanala uz nasip."},
		{"zamjena u podtočki",
			[]string{"U članku 3. stavku 2. točki 2. podtočki 2.1. riječ: »ujutro« zamjenjuje se riječima: »u sedam sati«."},
			"clanak-3", "    2.1. u sedam sati\n    2.2. navečer"},
		{"zamjena u uvodnoj rečenici",
			[]string{"U članku 3. stavku 2. u uvodnoj rečenici riječ: »nasipa« zamjenjuje se riječima: »nasipa i ustave«."},
			"clanak-3", "(2) Čuvar nasipa i ustave piše izvješće:\n  1. o stanju nasipa"},
		{"zamjena u rečenici iza nabrajanja",
			[]string{"U članku 3. stavku 2. riječi: »jednu stranicu« zamjenjuju se riječima: »dvije stranice«."},
			"clanak-3", "= Izvješće ima dvije stranice."},
		{"novi tekst stavka",
			[]string{"U članku 3. stavak 3. mijenja se i glasi:", "»(3) Izvješće se predaje rukovoditelju odmah.«."},
			"clanak-3", "  3. o kvarovima.\n= Izvješće ima jednu stranicu.\n(3) Izvješće se predaje rukovoditelju odmah.\n(4) Kazna"},
		{"novi tekst točke",
			[]string{"U članku 2. točka 3. mijenja se i glasi:", "»3. ustava je građevina na nasipu«."},
			"clanak-2", "  2. čuvar je osoba koja obilazi nasip\n  3. ustava je građevina na nasipu"},
		{"novi tekst članka",
			[]string{"Članak 4. mijenja se i glasi:", "»(1) Nadzor provodi rukovoditelj obrane.", "(2) Rukovoditelja zamjenjuje zamjenik.«."},
			"clanak-4", "# Nadzor\n(1) Nadzor provodi rukovoditelj obrane.\n(2) Rukovoditelja zamjenjuje zamjenik."},
		{"novi tekst članka s oznakom članka u bloku",
			[]string{"Članak 4. mijenja se i glasi:", "»Članak 4.", "Nadzor provodi zamjenik.«."},
			"clanak-4", "# Nadzor\nNadzor provodi zamjenik."},
		{"novi naslov iznad članka",
			[]string{"Naslov iznad članka 4. mijenja se i glasi:", "»Nadzor nad čuvarima«."},
			"clanak-4", "# Nadzor nad čuvarima\nNadzor provodi rukovoditelj obrane."},
		{"dodavanje točke",
			[]string{"U članku 2. iza točke 2. dodaje se točka 2.a koja glasi:", "»2.a ustavljač je osoba koja zatvara ustavu«."},
			"clanak-2", "  2. čuvar je osoba koja obilazi nasip\n  2.a ustavljač je osoba koja zatvara ustavu\n  3. ustava"},
		{"brisanje točke",
			[]string{"U članku 3. stavku 2. točka 3. briše se."},
			"clanak-3", "    2.2. navečer\n= Izvješće ima jednu stranicu."},
		{"brisanje stavka bez novih brojeva",
			[]string{"U članku 3. stavak 3. briše se."},
			"clanak-3", "= Izvješće ima jednu stranicu.\n(4) Kazna"},
	} {
		t.Run(s.ime, func(t *testing.T) {
			p := primijeniIzmjenu(t, osnovaZaPrimjenu(t), s.retci)
			sveUputePrimijenjene(t, p, 1)
			if got := ispisDijela(dioPoOznaci(t, p.Dijelovi, s.clanak)); !strings.Contains(got, s.zeli) {
				t.Errorf("%s:\n%s\nželi da sadrži:\n%s", s.clanak, got, s.zeli)
			}
		})
	}
}

// Odluke (25. 11. 2026.): brojevi u uputama odnose se na tekst prije
// izmjene. Novi stavak 2. ne pogađa se kao „stavak 2.”, a dosadašnji
// stavak 3. ostaje isti stavak i kad dobije broj 4., i kad mu se u istoj
// rečenici mijenjaju riječi.
func TestBrojeviIzTekstaPrijeIzmjene(t *testing.T) {
	p := primijeniIzmjenu(t, osnovaZaPrimjenu(t), []string{
		"U članku 3. iza stavka 1. dodaje se novi stavak 2. koji glasi:", "»(2) Čuvar nosi prsluk.«.",
		"U stavku 2. riječ: »piše« zamjenjuje se riječju: »predaje«.",
		"U dosadašnjem stavku 3., koji postaje stavak 4., broj: »9« zamjenjuje se brojem: »15«.",
		"Dosadašnji stavak 4. postaje stavak 5.",
		"Dosadašnji stavak 2. postaje stavak 3.",
	}, []string{
		"U članku 2. iza točke 2. dodaje se točka 2.a koja glasi:", "»2.a ustavljač je osoba koja zatvara ustavu«.",
		"Iza točke 2. dodaje se točka 2.b koja glasi:", "»2.b strojar je osoba koja pazi crpku«.",
	})
	sveUputePrimijenjene(t, p, 7)
	if got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-2")); !strings.Contains(got, "  2. čuvar je osoba koja obilazi nasip\n  2.a ustavljač je osoba koja zatvara ustavu\n  2.b strojar je osoba koja pazi crpku\n  3. ustava") {
		t.Errorf("članak 2:\n%s", got)
	}
	got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-3"))
	for _, zeli := range []string{"(1) Čuvar obilazi", "(2) Čuvar nosi prsluk.", "(3) Čuvar nasipa predaje izvješće:",
		"(4) Izvješće se predaje rukovoditelju u roku od 15 dana.", "(5) Kazna"} {
		if !strings.Contains(got, zeli) {
			t.Errorf("članak 3:\n%s\nnema %q", got, zeli)
		}
	}
}

// Novi članak s naslovom dolazi iza svog sidra, u istoj glavi, a dva
// članka dodana iza istog sidra ostaju redom kojim su dodana. Brisan
// članak nestaje iz teksta, a odredbe same izmjene i stupanje na snagu
// nisu upute koje mijenjaju propis.
func TestDodavanjeIBrisanjeClanaka(t *testing.T) {
	p := primijeniIzmjenu(t, osnovaZaPrimjenu(t),
		[]string{"Iza članka 3. dodaju se naslov iznad članka i članak 3.a koji glase:", "»Izvješće čuvara", "Članak 3.a", "Čuvar nasipa jednom tjedno piše izvješće.«."},
		[]string{"Iza članka 3. dodaje se članak 3.b koji glasi:", "»Članak 3.b", "(1) Čuvar čuva ključ ustave.", "(2) Ključ se ne posuđuje.«."},
		[]string{"Članak 4. briše se."},
		[]string{"Čuvari zatečeni na dužnosti nastavljaju raditi."},
		[]string{"Ovaj Zakon stupa na snagu osmoga dana od dana objave u »Narodnim novinama«."},
	)
	sveUputePrimijenjene(t, p, 3)
	if got := oznakeDijelova(p.Dijelovi); got != "glava-i clanak-1 clanak-2 glava-ii clanak-3 clanak-3a clanak-3b clanak-5" {
		t.Errorf("dijelovi %s", got)
	}
	a := dioPoOznaci(t, p.Dijelovi, "clanak-3a")
	if a.Roditelj != "glava-ii" || a.Broj != "3.a" || ispisDijela(a) != "# Izvješće čuvara\nČuvar nasipa jednom tjedno piše izvješće." {
		t.Errorf("članak 3.a: roditelj %q broj %q\n%s", a.Roditelj, a.Broj, ispisDijela(a))
	}
	if got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-3b")); got != "# \n(1) Čuvar čuva ključ ustave.\n(2) Ključ se ne posuđuje." {
		t.Errorf("članak 3.b:\n%s", got)
	}
}

// „U cijelom tekstu” riječi se zamjenjuju u svim člancima i naslovima, i
// to samo cijele riječi. Kad uputa kaže i „u određenom broju i padežu”,
// program tekst ne dira, jer drugi padež ne zna složiti.
func TestZamjenaUCijelomTekstu(t *testing.T) {
	osnova := osnovaZaPrimjenu(t)
	p := primijeniIzmjenu(t, osnova, []string{"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »Nadzor« zamjenjuju se riječima: »Pregled«."})
	sveUputePrimijenjene(t, p, 1)
	if got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-4")); got != "# Pregled\nPregled provodi rukovoditelj obrane." {
		t.Errorf("članak 4:\n%s", got)
	}
	if got := p.Ishodi[0].Dijelovi; len(got) != 0 {
		t.Errorf("dijelovi ishoda %v, želi prazno za cijeli tekst", got)
	}

	p = primijeniIzmjenu(t, osnova, []string{"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »rukovoditelj« u određenom broju i padežu zamjenjuju se riječima: »voditelj«."})
	if len(p.Ishodi) != 1 || p.Ishodi[0].Primijenjena || p.Ishodi[0].Napomena != napomenaPadezi {
		t.Errorf("ishodi %+v, želi napomenu o padežima", p.Ishodi)
	}
	if !reflect.DeepEqual(p.Dijelovi, osnova.Dijelovi) {
		t.Error("tekst se promijenio, a uputa nije primijenjena")
	}

	p = primijeniIzmjenu(t, osnova, []string{"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »pristanište« zamjenjuju se riječima: »luka«."})
	if len(p.Ishodi) != 1 || p.Ishodi[0].Napomena != nemaRijeci("pristanište") {
		t.Errorf("ishodi %+v, želi napomenu da riječi nema", p.Ishodi)
	}
}

// Uputa koja se ne da primijeniti ostavlja tekst kakav je i kaže zašto, a
// administrator članak uredi rukom.
func TestUputaKojaSeNeDaPrimijeniti(t *testing.T) {
	for _, s := range []struct {
		ime   string
		retci []string
		zeli  string
	}{
		{"nema riječi", []string{"U članku 1. stavku 1. riječi: »uz more« zamjenjuju se riječima: »uz rijeku«."}, nemaRijeci("uz more")},
		{"riječ samo kao dio druge riječi", []string{"U članku 3. stavku 3. riječ: »rukovoditelj« zamjenjuje se riječju: »voditelj«."}, nemaRijeci("rukovoditelj")},
		{"nema stavka", []string{"U članku 1. stavku 5. riječi: »nasipa« brišu se."}, "U tekstu nema stavka 5."},
		{"nema točke", []string{"U članku 2. točka 9. briše se."}, "U tekstu nema točke 9."},
		{"novi tekst stavka kojeg nema", []string{"U članku 1. stavak 7. mijenja se i glasi:", "»(7) Novi stavak.«."}, "U tekstu nema stavka 7."},
		{"dodavanje iza stavka kojeg nema", []string{"U članku 1. iza stavka 7. dodaje se stavak 8. koji glasi:", "»(8) Novi stavak.«."}, "U tekstu nema stavka 7."},
		{"na kraju stavka kojeg nema", []string{"U članku 1. stavku 7. na kraju rečenice točka se zamjenjuje zarezom i dodaju se riječi: »i kanal«."}, "U tekstu nema stavka 7."},
		{"brisanje rečenice", []string{"U članku 3. stavku 1. druga rečenica briše se."}, napomenaRecenica},
		{"tekst bez točke na kraju", []string{"U članku 2. točki 1. na kraju rečenice točka se zamjenjuje zarezom i dodaju se riječi: »i kanal«."}, napomenaNaKraju},
		{"stavak umjesto točke", []string{"U članku 2. točka 3. mijenja se i glasi:", "»(3) Ustava je građevina.«."}, napomenaBlok},
		{"točka umjesto stavka", []string{"U članku 1. iza stavka 1. dodaje se stavak 2.a koji glasi:", "»1. točka umjesto stavka«."}, napomenaBlok},
		{"novi tekst članka bez teksta", []string{"Članak 4. mijenja se i glasi:", "»Članak 4.«."}, napomenaBlok},
		{"članak koji već postoji", []string{"Iza članka 2. dodaje se članak 3. koji glasi:", "»Članak 3.", "Tekst.«."}, napomenaPostoji},
		{"novi članak bez oznake članka", []string{"Iza članka 2. dodaje se članak 2.a koji glasi:", "»Čuvar ima pravo na odmor.«."}, napomenaBlok},
		{"novi broj članka", []string{"Dosadašnji članak 4. postaje članak 6."}, napomenaPreoznaka},
	} {
		t.Run(s.ime, func(t *testing.T) {
			osnova := osnovaZaPrimjenu(t)
			p := primijeniIzmjenu(t, osnova, s.retci)
			if len(p.Ishodi) != 1 || p.Ishodi[0].Primijenjena || p.Ishodi[0].Napomena != s.zeli {
				t.Errorf("ishodi %+v, želi napomenu %q", p.Ishodi, s.zeli)
			}
		})
	}
}

// Upute koje čitač nije složio iz teksta, nego ih je povezao administrator
// ili im nedostaje dio, daju napomenu i ne mijenjaju tekst.
func TestNepotpunaUputa(t *testing.T) {
	osnova := osnovaZaPrimjenu(t)
	cilj := func(clanci ...string) models.CiljUpute { return models.CiljUpute{Clanci: clanci} }
	for _, s := range []struct {
		ime  string
		u    models.UputaIzmjene
		zeli string
	}{
		{"povezao administrator", models.UputaIzmjene{Vrsta: models.UputaNeprepoznata, Cilj: cilj("clanak-1"), Rucno: true}, napomenaNeprepoznata},
		{"članka nema u tekstu", models.UputaIzmjene{Vrsta: models.UputaZamjenaRijeci, Cilj: cilj("clanak-30"), Stari: "a", Novi: "b"}, napomenaNemaDijela},
		{"bez cilja", models.UputaIzmjene{Vrsta: models.UputaBrisanjeRijeci, Stari: "a"}, napomenaNemaDijela},
		{"novi tekst bez bloka", models.UputaIzmjene{Vrsta: models.UputaNoviTekst, Cilj: cilj("clanak-4")}, napomenaBlok},
		{"dodavanje bez bloka", models.UputaIzmjene{Vrsta: models.UputaDodavanjeDijela, Cilj: cilj("clanak-4")}, napomenaBlok},
		{"na kraju bez riječi", models.UputaIzmjene{Vrsta: models.UputaDodavanjeRijeci, Cilj: cilj("clanak-4"), Iza: "na kraju rečenice"}, napomenaBlok},
		{"novi brojevi bez para", models.UputaIzmjene{Vrsta: models.UputaPreoznacavanje,
			Cilj: models.CiljUpute{Clanci: []string{"clanak-3"}, Stavci: []string{"3", "4"}}, NoveOznake: []string{"4"}}, napomenaNeprepoznata},
		{"novi broj stavka kojeg nema", models.UputaIzmjene{Vrsta: models.UputaPreoznacavanje,
			Cilj: models.CiljUpute{Clanci: []string{"clanak-3"}, Stavci: []string{"9"}}, NoveOznake: []string{"10"}}, "U tekstu nema stavka 9."},
		{"na kraju dijela bez teksta", models.UputaIzmjene{Vrsta: models.UputaDodavanjeRijeci, Cilj: cilj("glava-i"), Iza: "na kraju stavka", Novi: "x"}, napomenaNaKraju},
		{"blok koji je samo navodnik", models.UputaIzmjene{Vrsta: models.UputaDodavanjeDijela, Cilj: cilj("clanak-4"), Blok: []string{"»«."}}, napomenaBlok},
		{"blok u kojem nema dijela", models.UputaIzmjene{Vrsta: models.UputaDodavanjeDijela, Cilj: cilj("clanak-4"), Blok: []string{"»ZAKON O NASIPIMA«."}}, napomenaBlok},
	} {
		t.Run(s.ime, func(t *testing.T) {
			p := Primijeni(osnova.Dijelovi, []models.UputaIzmjene{s.u})
			if len(p.Ishodi) != 1 || p.Ishodi[0].Primijenjena || p.Ishodi[0].Napomena != s.zeli {
				t.Errorf("ishodi %+v, želi napomenu %q", p.Ishodi, s.zeli)
			}
			if !reflect.DeepEqual(p.Dijelovi, osnova.Dijelovi) {
				t.Error("tekst se promijenio, a uputa nije primijenjena")
			}
		})
	}
}

// Primjena ne dira ulazni tekst: osnova ostaje ista, pa se isto stanje
// može složiti ponovno. Tekst bez ijedne upute izlazi kakav je ušao.
func TestPrimjenaNeDiraUlaz(t *testing.T) {
	osnova := osnovaZaPrimjenu(t)
	prije := Podijeli(ProcitajTekst(izmisljeniZakon).Odlomci).Dijelovi
	tablica := &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "Nasip"}, {Tekst: "km"}}}}
	osnova.Dijelovi = append(osnova.Dijelovi, models.DioPropisa{Oznaka: "prilog-1", Vrsta: models.DioPrilog,
		Stavci: []models.StavakPropisa{{Tablica: tablica}, {Tekst: "»navod«", Navod: true}}})
	prije = append(prije, osnova.Dijelovi[len(osnova.Dijelovi)-1])

	if got := Primijeni(osnova.Dijelovi, nil); !reflect.DeepEqual(got.Dijelovi, prije) || got.Ishodi != nil {
		t.Errorf("bez uputa tekst se promijenio ili ima ishoda: %+v", got.Ishodi)
	}
	primijeniIzmjenu(t, osnova,
		[]string{"U članku 3. stavak 2. mijenja se i glasi:", "»(2) Čuvar piše izvješće.«."},
		[]string{"Članak 1. briše se."},
		[]string{"U članku 2. iza točke 1. dodaje se točka 1.a koja glasi:", "»1.a kanal je iskopano korito«."})
	if !reflect.DeepEqual(osnova.Dijelovi, prije) {
		t.Error("primjena je promijenila ulazni tekst")
	}
}

// Dva stavka iz jedne upute: prvi dobiva novi tekst, a drugi se briše;
// brisanje dva članka jednom uputom miče oba.
func TestViseCiljevaJedneUpute(t *testing.T) {
	osnova := osnovaZaPrimjenu(t)
	p := Primijeni(osnova.Dijelovi, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaNoviTekst,
		Cilj: models.CiljUpute{Clanci: []string{"clanak-3"}, Stavci: []string{"3", "4"}}, Blok: []string{"»(3) Kazna se ne plaća.«."}}})
	sveUputePrimijenjene(t, p, 1)
	if got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-3")); !strings.HasSuffix(got, "= Izvješće ima jednu stranicu.\n(3) Kazna se ne plaća.") {
		t.Errorf("članak 3:\n%s", got)
	}

	p = primijeniIzmjenu(t, osnova, []string{"Članci 1. i 2. brišu se."})
	sveUputePrimijenjene(t, p, 1)
	if got := oznakeDijelova(p.Dijelovi); got != "glava-i glava-ii clanak-3 clanak-4 clanak-5" {
		t.Errorf("dijelovi %s", got)
	}
}

// Državni plan ima točke s rimskim brojem i stavke bez oznake, a podstavke
// s crticom: stavak bez oznake i podstavak pogađaju se rednim brojem.
// Novi brojevi zadržavaju oblik oznake: „(3)”, „3.” i „3)”.
func TestStavciBezOznakeINoviBrojevi(t *testing.T) {
	plan := []models.DioPropisa{{Oznaka: "xii", Vrsta: models.DioTocka, Broj: "XII.", Stavci: []models.StavakPropisa{
		{Tekst: "Prvi odlomak."},
		{Tekst: "Drugi odlomak ima podstavke:", Tocke: []models.TockaPropisa{
			{Vrsta: models.TockaPodstavak, Tekst: "prvi"}, {Vrsta: models.TockaPodstavak, Tekst: "drugi"}}},
	}}}
	p := Primijeni(plan, []models.UputaIzmjene{
		{Redni: 1, Vrsta: models.UputaZamjenaRijeci, Cilj: models.CiljUpute{Clanci: []string{"xii"}, Stavci: []string{"2"}, Podtocka: "2"}, Stari: "drugi", Novi: "zadnji"},
		{Redni: 2, Vrsta: models.UputaBrisanjeRijeci, Cilj: models.CiljUpute{Clanci: []string{"xii"}, Stavci: []string{"1"}}, Stari: "Prvi"},
	})
	sveUputePrimijenjene(t, p, 2)
	if got := ispisDijela(p.Dijelovi[0]); got != "# \nodlomak.\nDrugi odlomak ima podstavke:\n  prvi\n  zadnji" {
		t.Errorf("točka XII.:\n%s", got)
	}

	c := []*cvor{{oznaka: "(3)"}, {oznaka: "3."}, {oznaka: "3)"}}
	preoznaci([]mjesto{{c: c[0]}, {c: c[1]}, {c: c[2]}}, []string{"4", "4", "4"})
	if c[0].oznaka != "(4)" || c[1].oznaka != "4." || c[2].oznaka != "4)" {
		t.Errorf("nove oznake %q %q %q", c[0].oznaka, c[1].oznaka, c[2].oznaka)
	}
}

// Zamjena pogađa samo cijele riječi i brojeve, i s kvačicama; razmak koji
// ostane iza brisanja se uredi.
func TestZamjenaCijelihRijeci(t *testing.T) {
	for _, s := range []struct{ tekst, stari, novi, zeli string }{
		{"voda i vodama", "voda", "rijeka", "rijeka i vodama"},
		{"stavka 9. i 19.", "9.", "13.", "stavka 13. i 19."},
		{"čvor čvorovi čvor", "čvor", "uzao", "uzao čvorovi uzao"},
		{"nadčuvar čuvar", "čuvar", "stražar", "nadčuvar stražar"},
		{"(9)", "9", "10", "(10)"},
		{"nema ništa", "", "x", "nema ništa"},
	} {
		if got, _ := zamijeni(s.tekst, s.stari, s.novi); got != s.zeli {
			t.Errorf("zamijeni(%q, %q, %q) = %q, želi %q", s.tekst, s.stari, s.novi, got, s.zeli)
		}
	}
	for _, s := range []struct{ tekst, zeli string }{
		{"riječi  ostaju", "riječi ostaju"},
		{"upravljanjem .", "upravljanjem."},
		{"a , b ; c : ( d )", "a, b; c: (d)"},
		{" rub ", "rub"},
	} {
		if got := urediRazmake(s.tekst); got != s.zeli {
			t.Errorf("urediRazmake(%q) = %q, želi %q", s.tekst, got, s.zeli)
		}
	}
}

// Rečenica iza nabrajanja točke ostaje na točki kad izmjena dira članak, a
// zamjena u cijelom tekstu mijenja i nju
func TestPrimjenaNastavkaTocke(t *testing.T) {
	p := Podijeli(ProcitajTekst(strings.Join([]string{"ZAKON O ČUVANJU NASIPA", "Članak 1.", "(1) Pojmovi:",
		"1. čuvar obilazi:", "a) nasip", "b) ustavu.", "Čuvar obilazi i kanal.", "2. ophodar pomaže čuvaru.",
		"Članak 2.", "Ovaj Zakon stupa na snagu osmoga dana od dana objave u »Narodnim novinama«."}, "\n")).Odlomci)
	osnova := &models.Propis{Naziv: "Zakon o čuvanju nasipa", Dijelovi: p.Dijelovi}
	if got := dioPoOznaci(t, osnova.Dijelovi, "clanak-1").Stavci[0].Tocke[0].Nastavak; got != "Čuvar obilazi i kanal." {
		t.Fatalf("podjela: nastavak točke 1. %q", got)
	}
	pr := primijeniIzmjenu(t, osnova, []string{"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »kanal« zamjenjuju se riječima: »odvodni kanal«."})
	sveUputePrimijenjene(t, pr, 1)
	st := dioPoOznaci(t, pr.Dijelovi, "clanak-1").Stavci[0]
	if len(st.Tocke) != 2 || st.Tocke[0].Nastavak != "Čuvar obilazi i odvodni kanal." || st.Nastavak != "" {
		t.Errorf("stavak nakon izmjene %+v", st)
	}
}
