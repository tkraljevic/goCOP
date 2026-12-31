package propisi

import (
	"strings"
	"testing"

	"gocop/internal/models"
)

// izmisljeniPopis je izmišljen članak s nabrajanjem u stavku (1) i dva
// stavka iza njega. Tablicu u tekst stavlja osnovaSTablicom.
const izmisljeniPopis = `PRAVILNIK O PROBNIM VODAMA
Članak 1.
(1) Popis voda:
1. rijeka Primjerica
2. potok Ogledni
3. kanal Probni
(2) Popis vodi čuvar.
(3) Popis se predaje svake godine.
Članak 2.
Ovaj Pravilnik stupa na snagu osmoga dana od dana objave.`

// osnovaSTablicom slaže stavke članka 1. onako kako ih čitač složi kad
// tablica stoji u nabrajanju stavka (1): tablica je zaseban stavak, a
// točke iza nje otvaraju novi stavak bez oznake. ispred je broj točaka
// ispred tablice, a tablica broj tablica zaredom.
func osnovaSTablicom(t *testing.T, ispred, tablica int) *models.Propis {
	t.Helper()
	p := Podijeli(ProcitajTekst(izmisljeniPopis).Odlomci)
	if len(p.Upozorenja) != 0 {
		t.Fatalf("upozorenja podjele: %+v", p.Upozorenja)
	}
	cl := &p.Dijelovi[0]
	if cl.Oznaka != "clanak-1" || len(cl.Stavci) != 3 || len(cl.Stavci[0].Tocke) != 3 {
		t.Fatalf("članak 1.: %+v", cl)
	}
	tocke := cl.Stavci[0].Tocke
	stavci := []models.StavakPropisa{{Oznaka: cl.Stavci[0].Oznaka, Tekst: cl.Stavci[0].Tekst, Tocke: tocke[:ispred]}}
	for range tablica {
		stavci = append(stavci, models.StavakPropisa{Tablica: &models.TablicaPropisa{
			Retci: [][]models.CelijaTablice{{{Tekst: "voda"}, {Tekst: "duljina"}}}}})
	}
	stavci = append(stavci, models.StavakPropisa{Tocke: tocke[ispred:]})
	cl.Stavci = append(stavci, cl.Stavci[1:]...)
	return &models.Propis{Naziv: "Pravilnik o probnim vodama", Dijelovi: p.Dijelovi}
}

// Pregled 23. 12. 2026.: uputa za „stavak 2.” pogađala je točke iza
// tablice u stavku (1), a ne stavak (2), i javljala da je primijenjena.
// Tablica i točke iza nje dio su stavka (1), pa ih uputa za stavak ne
// pogađa, ni kad tablica stoji ispred prve točke ni kad su dvije zaredom.
func TestUputaZaStavakNePogadjaTockeIzaTablice(t *testing.T) {
	osnove := []struct {
		ime             string
		ispred, tablica int
	}{
		{"tablica usred nabrajanja", 1, 1},
		{"tablica ispred prve točke", 0, 1},
		{"dvije tablice zaredom", 1, 2},
	}
	slucajevi := []struct {
		ime   string
		retci []string
		zeli  []string
		nema  []string
	}{
		{"brisanje stavka",
			[]string{"U članku 1. stavak 2. briše se."},
			[]string{"  2. potok Ogledni\n  3. kanal Probni\n(3) Popis se predaje"},
			[]string{"Popis vodi čuvar"}},
		{"novi tekst stavka",
			[]string{"U članku 1. stavak 2. mijenja se i glasi:", "»(2) Popis vodi rukovoditelj.«."},
			[]string{"  3. kanal Probni\n(2) Popis vodi rukovoditelj.\n(3) Popis se predaje"},
			[]string{"Popis vodi čuvar"}},
		{"zamjena riječi u stavku",
			[]string{"U članku 1. stavku 2. riječ: »čuvar« zamjenjuje se riječju: »rukovoditelj«."},
			[]string{"  3. kanal Probni\n(2) Popis vodi rukovoditelj.\n(3)"},
			nil},
		{"novi stavak iza stavka",
			[]string{"U članku 1. iza stavka 2. dodaje se novi stavak 2.a koji glasi:", "»(2.a) Čuvar ima zamjenika.«."},
			[]string{"  3. kanal Probni\n(2) Popis vodi čuvar.\n(2.a) Čuvar ima zamjenika.\n(3) Popis se predaje"},
			nil},
		{"dosadašnji stavak dobiva novi broj",
			[]string{"U članku 1. stavku 3. riječ: »svake« zamjenjuje se riječima: »svake druge«.",
				"Dosadašnji stavak 3. postaje stavak 6.", "Dosadašnji stavak 2. postaje stavak 5."},
			[]string{"  3. kanal Probni\n(5) Popis vodi čuvar.\n(6) Popis se predaje svake druge godine."},
			nil},
	}
	for _, o := range osnove {
		for _, s := range slucajevi {
			t.Run(o.ime+"/"+s.ime, func(t *testing.T) {
				p := primijeniIzmjenu(t, osnovaSTablicom(t, o.ispred, o.tablica), s.retci)
				sveUputePrimijenjene(t, p, len(p.Ishodi))
				got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-1"))
				for _, zeli := range s.zeli {
					if !strings.Contains(got, zeli) {
						t.Errorf("članak 1.:\n%s\nželi da sadrži:\n%s", got, zeli)
					}
				}
				for _, nema := range s.nema {
					if strings.Contains(got, nema) {
						t.Errorf("članak 1.:\n%s\nne smije sadržavati %q", got, nema)
					}
				}
				if n := strings.Count(got, "\n  2. potok Ogledni"); n != 1 {
					t.Errorf("točka 2. stoji %d puta:\n%s", n, got)
				}
			})
		}
	}
}

// Uputa za točku stavka (2) ne smije obrisati točku iz stavka (1) koja
// stoji iza tablice; stavak (2) nema točaka, pa program to javi.
func TestUputaZaTockuStavkaIzaTabliceSeNePrimjenjuje(t *testing.T) {
	p := primijeniIzmjenu(t, osnovaSTablicom(t, 1, 1), []string{"U članku 1. stavku 2. točka 2. briše se."})
	if len(p.Ishodi) != 1 || p.Ishodi[0].Primijenjena {
		t.Fatalf("ishodi: %+v", p.Ishodi)
	}
	if got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-1")); !strings.Contains(got, "  2. potok Ogledni") {
		t.Errorf("točka 2. je obrisana:\n%s", got)
	}
}

// Brisanje i novi tekst stavka uz koji stoji tablica: program tablicu ne
// premješta, nego kaže da je treba provjeriti, pa članak čeka potvrdu.
func TestIzmjenaStavkaSTablicomDajeNapomenu(t *testing.T) {
	upute := [][]string{
		{"U članku 1. stavak 1. briše se."},
		{"U članku 1. stavak 1. mijenja se i glasi:", "»(1) Popis voda vodi čuvar.«."},
	}
	for _, osnova := range []struct{ ispred, tablica int }{{1, 1}, {0, 1}, {1, 2}} {
		for _, retci := range upute {
			p := primijeniIzmjenu(t, osnovaSTablicom(t, osnova.ispred, osnova.tablica), retci)
			if len(p.Ishodi) != 1 || p.Ishodi[0].Primijenjena || p.Ishodi[0].Napomena != napomenaTablicaUzStavak {
				t.Errorf("%v %s: ishodi %+v", osnova, retci[0], p.Ishodi)
			}
		}
	}
}

// „Iza stavka 1. dodaje se” stavlja novi stavak iza tablice i točaka iza
// nje, jer su dio stavka (1).
func TestNoviStavakIdeIzaTabliceStavka(t *testing.T) {
	for _, osnova := range []struct{ ispred, tablica int }{{1, 1}, {0, 1}, {1, 2}} {
		p := primijeniIzmjenu(t, osnovaSTablicom(t, osnova.ispred, osnova.tablica),
			[]string{"U članku 1. iza stavka 1. dodaje se novi stavak 1.a koji glasi:", "»(1.a) Čuvar ima zamjenika.«."})
		sveUputePrimijenjene(t, p, 1)
		cl := dioPoOznaci(t, p.Dijelovi, "clanak-1")
		if got := ispisDijela(cl); !strings.Contains(got, "  3. kanal Probni\n(1.a) Čuvar ima zamjenika.\n(2) Popis vodi čuvar.") {
			t.Errorf("%v:\n%s", osnova, got)
		}
		zadnjaTablica, novi := -1, -1
		for i, s := range cl.Stavci {
			if s.Tablica != nil {
				zadnjaTablica = i
			}
			if strings.Contains(s.Tekst, "Čuvar ima zamjenika") {
				novi = i
			}
		}
		if novi < zadnjaTablica {
			t.Errorf("%v: novi stavak je %d., tablica %d.", osnova, novi, zadnjaTablica)
		}
	}
}

// clanakBezOznaka je članak 1. kojem nijedan stavak nema oznaku, sa
// stavcima zadanima redom.
func clanakBezOznaka(stavci ...models.StavakPropisa) []models.DioPropisa {
	return []models.DioPropisa{{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Stavci: stavci}}
}

func tablicaZaBrojanje() *models.TablicaPropisa {
	return &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "voda"}, {Tekst: "duljina"}}}}
}

// tekstoviStavaka su tekstovi stavaka redom; tablica je „#”, a stavak bez
// teksta s točkama „1.”, „2.”… po oznakama točaka.
func tekstoviStavaka(d models.DioPropisa) string {
	var out []string
	for _, s := range d.Stavci {
		switch {
		case s.Tablica != nil:
			out = append(out, "#")
		case s.Tekst == "":
			var tt []string
			for _, t := range s.Tocke {
				tt = append(tt, t.Oznaka)
			}
			out = append(out, strings.Join(tt, ","))
		default:
			out = append(out, s.Tekst)
		}
	}
	return strings.Join(out, " | ")
}

// Pregled popravaka 23. 12. 2026.: brojanje stavaka u članku bez oznaka.
// Tablica i točke iza nje dio su stavka iznad, a tablica kojom članak
// počinje nema broja, pa „stavak 1.” nije tablica.
func TestBrojanjeStavakaBezOznaka(t *testing.T) {
	tocka := func(o, tekst string) []models.TockaPropisa {
		return []models.TockaPropisa{{Vrsta: models.TockaBroj, Oznaka: o, Tekst: tekst}}
	}
	osnova := clanakBezOznaka(
		models.StavakPropisa{Tekst: "Popis voda:", Tocke: tocka("1.", "rijeka Primjerica")},
		models.StavakPropisa{Tablica: tablicaZaBrojanje()},
		models.StavakPropisa{Tocke: tocka("2.", "potok Ogledni")},
		models.StavakPropisa{Tekst: "Popis vodi čuvar."},
		models.StavakPropisa{Tablica: tablicaZaBrojanje()},
		models.StavakPropisa{Tekst: "Popis se predaje svake godine."},
	)
	pocinjeTablicom := clanakBezOznaka(
		models.StavakPropisa{Tablica: tablicaZaBrojanje()},
		models.StavakPropisa{Tekst: "Popis vodi čuvar."},
		models.StavakPropisa{Tekst: "Popis se predaje svake godine."},
	)
	for _, s := range []struct {
		ime      string
		osnova   []models.DioPropisa
		stavak   string
		zeli     string
		napomena string // stavak 2. ima tablicu iza sebe, pa uputa traži provjeru
	}{
		{"brisanje stavka 2.", osnova, "2", "Popis voda: | # | 2. | # | Popis se predaje svake godine.", napomenaTablicaUzStavak},
		{"brisanje stavka 3.", osnova, "3", "Popis voda: | # | 2. | Popis vodi čuvar. | #", ""},
		{"članak počinje tablicom", pocinjeTablicom, "1", "# | Popis se predaje svake godine.", ""},
	} {
		p := Primijeni(s.osnova, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaBrisanjeDijela,
			Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, Stavci: []string{s.stavak}}}})
		if len(p.Ishodi) != 1 || p.Ishodi[0].Napomena != s.napomena {
			t.Errorf("%s: ishodi %+v", s.ime, p.Ishodi)
		}
		if got := tekstoviStavaka(p.Dijelovi[0]); got != s.zeli {
			t.Errorf("%s:\n%s\nželi\n%s", s.ime, got, s.zeli)
		}
	}
}

// Točke iza tablice dio su stavka iznad, pa uputa za takvu točku gleda
// tablicu cijelog stavka: i tablicu ispred točke, i onu između točaka. Broj
// u napomeni je broj stavka, a članak koji počinje tablicom broja nema.
func TestTablicaUzTockuIzaTablice(t *testing.T) {
	tocka := func(o, tekst string) []models.TockaPropisa {
		return []models.TockaPropisa{{Vrsta: models.TockaBroj, Oznaka: o, Tekst: tekst}}
	}
	tablica := func(celija string) models.StavakPropisa {
		return models.StavakPropisa{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: celija}}}}}
	}
	jednaTablica := clanakBezOznaka(
		models.StavakPropisa{Oznaka: "(1)", Tekst: "Popis voda:", Tocke: tocka("1.", "rijeka Primjerica")},
		tablica("voda i potok"),
		models.StavakPropisa{Tocke: tocka("2.", "potok Ogledni")},
		models.StavakPropisa{Oznaka: "(2)", Tekst: "Popis vodi čuvar."},
	)
	dvijeTablice := clanakBezOznaka(
		models.StavakPropisa{Oznaka: "(1)", Tekst: "Popis voda:", Tocke: tocka("1.", "rijeka Primjerica")},
		tablica("voda"),
		models.StavakPropisa{Tocke: tocka("2.", "potok Ogledni")},
		tablica("voda i potok"),
		models.StavakPropisa{Tocke: tocka("3.", "kanal Probni")},
		models.StavakPropisa{Oznaka: "(2)", Tekst: "Popis vodi čuvar."},
	)
	pocinjeTablicom := clanakBezOznaka(
		tablica("voda i potok"),
		models.StavakPropisa{Tocke: tocka("2.", "potok Ogledni")},
		models.StavakPropisa{Tekst: "Popis vodi čuvar."},
	)
	uzStavak1 := "Riječi »potok« ima i u tablici uz stavak 1. Tablicu uz stavak ili točku program ne mijenja. Provjeri tablicu."
	for _, s := range []struct {
		ime    string
		osnova []models.DioPropisa
		zeli   string
	}{
		{"točka iza tablice", jednaTablica, uzStavak1},
		{"dvije tablice s točkama između", dvijeTablice, uzStavak1},
		{"članak počinje tablicom", pocinjeTablicom,
			"Riječi »potok« ima i u tablici. Tablicu uz stavak ili točku program ne mijenja. Provjeri tablicu."},
	} {
		p := Primijeni(s.osnova, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaZamjenaRijeci,
			Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, Tocka: "2"}, Stari: "potok", Novi: "kanal"}})
		if len(p.Ishodi) != 1 || p.Ishodi[0].Primijenjena || p.Ishodi[0].Napomena != s.zeli {
			t.Errorf("%s: ishodi %+v", s.ime, p.Ishodi)
		}
		if got := ispisDijela(p.Dijelovi[0]); !strings.Contains(got, "2. kanal Ogledni") {
			t.Errorf("%s: točka nije zamijenjena:\n%s", s.ime, got)
		}
	}
}

// Točke iza tablice dio su stavka iznad, pa ih upute za stavak i točku
// nalaze i mijenjaju (brisanje, novi tekst, zamjena riječi i dodavanje),
// kako s jednom tako i s dvjema tablicama te kad je tablica ispred prve točke.
func TestUputaZaTockuIzaTabliceUStavku(t *testing.T) {
	osnove := []struct {
		ime             string
		ispred, tablica int
	}{
		{"tablica usred nabrajanja", 1, 1},
		{"tablica ispred prve točke", 0, 1},
		{"dvije tablice zaredom", 1, 2},
	}
	slucajevi := []struct {
		ime   string
		retci []string
		zeli  string
		nema  string
	}{
		{"brisanje točke",
			[]string{"U članku 1. stavku 1. točka 2. briše se."},
			"  3. kanal Probni", "potok Ogledni"},
		{"novi tekst točke",
			[]string{"U članku 1. stavku 1. točka 2. mijenja se i glasi:", "»2. potok Novi«."},
			"  2. potok Novi", "potok Ogledni"},
		{"zamjena riječi u točki",
			[]string{"U članku 1. stavku 1. točki 2. riječ: »Ogledni« zamjenjuje se riječju: »Novi«."},
			"  2. potok Novi", "potok Ogledni"},
		{"dodavanje točke iza točke",
			[]string{"U članku 1. stavku 1. iza točke 2. dodaje se točka 2.a koja glasi:", "»2.a potok Dodani«."},
			"  2. potok Ogledni\n  2.a potok Dodani\n  3. kanal Probni", ""},
		{"zamjena riječi u stavku pogađa i točku iza tablice",
			[]string{"U članku 1. stavku 1. riječ: »Ogledni« zamjenjuje se riječju: »Novi«."},
			"  2. potok Novi", "potok Ogledni"},
	}
	for _, o := range osnove {
		for _, s := range slucajevi {
			t.Run(o.ime+"/"+s.ime, func(t *testing.T) {
				p := primijeniIzmjenu(t, osnovaSTablicom(t, o.ispred, o.tablica), s.retci)
				sveUputePrimijenjene(t, p, 1)
				got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-1"))
				if !strings.Contains(got, s.zeli) {
					t.Errorf("članak 1.:\n%s\nželi %q", got, s.zeli)
				}
				if s.nema != "" && strings.Contains(got, s.nema) {
					t.Errorf("članak 1. ne smije sadržavati %q:\n%s", s.nema, got)
				}
			})
		}
	}
}

// Kad u članku samo dio stavaka ima oznaku „(1)”, uputa za stavak čiji broj
// nije označen daje napomenu umjesto da tiho pogodi neoznačeni stavak.
// Označeni stavak u takvom članku i dalje se pogađa, kao i stavci u članku
// bez ikakvih oznaka.
func TestMijesaniOznaceniINeoznaceniStavci(t *testing.T) {
	mijesani := clanakBezOznaka(
		models.StavakPropisa{Oznaka: "(1)", Tekst: "Prvi stavak."},
		models.StavakPropisa{Tablica: tablicaZaBrojanje()},
		models.StavakPropisa{Tekst: "Prvi bez broja."},
		models.StavakPropisa{Tekst: "Drugi bez broja."},
	)
	p := Primijeni(mijesani, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaBrisanjeDijela,
		Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, Stavci: []string{"2"}}}})
	if len(p.Ishodi) != 1 || p.Ishodi[0].Primijenjena || p.Ishodi[0].Provjera ||
		!strings.Contains(p.Ishodi[0].Napomena, "Samo dio stavaka ima broj") {
		t.Fatalf("miješani stavak 2.: ishodi %+v", p.Ishodi)
	}
	if got := tekstoviStavaka(p.Dijelovi[0]); !strings.Contains(got, "Drugi bez broja.") {
		t.Errorf("neoznačeni stavak je obrisan: %s", got)
	}

	// Označeni stavak (1) u istom članku i dalje se mijenja bez napomene.
	p = Primijeni(mijesani, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaNoviTekst,
		Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, Stavci: []string{"1"}},
		Blok: []string{"»(1) Novi prvi stavak.«."}}})
	if len(p.Ishodi) != 1 || p.Ishodi[0].Napomena != napomenaTablicaUzStavak || !p.Ishodi[0].Provjera {
		t.Errorf("označeni stavak 1.: ishodi %+v", p.Ishodi)
	}

	// Članak bez ikakvih oznaka za nepostojeći stavak javlja da ga nema.
	bezOznaka := clanakBezOznaka(models.StavakPropisa{Tekst: "Jedini stavak."})
	p = Primijeni(bezOznaka, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaBrisanjeDijela,
		Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, Stavci: []string{"5"}}}})
	if len(p.Ishodi) != 1 || p.Ishodi[0].Napomena != "U tekstu nema stavka 5." {
		t.Errorf("bez oznaka stavak 5.: ishodi %+v", p.Ishodi)
	}
}

// Kad je između uvodne rečenice i točaka tablica, izmjena uvodne rečenice
// mijenja stavak iznad tablice umjesto da doda drugi uvod uz točke iza nje.
// Članak koji počinje tablicom nema uvod iznad tablice pa daje napomenu.
func TestNoviUvodUzTablicu(t *testing.T) {
	for _, c := range []struct {
		ime    string
		ispred int
		uputa  string
	}{
		{"tablica ispred prve točke bez stavka", 0, "U članku 1. uvodna rečenica mijenja se i glasi:"},
		{"tablica ispred prve točke sa stavkom", 0, "U članku 1. stavku 1. uvodna rečenica mijenja se i glasi:"},
		{"tablica usred točaka bez stavka", 1, "U članku 1. uvodna rečenica mijenja se i glasi:"},
	} {
		t.Run(c.ime, func(t *testing.T) {
			p := primijeniIzmjenu(t, osnovaSTablicom(t, c.ispred, 1), []string{c.uputa, "»Novi popis voda:«."})
			sveUputePrimijenjene(t, p, 1)
			cl := dioPoOznaci(t, p.Dijelovi, "clanak-1")
			if cl.Stavci[0].Tekst != "Novi popis voda:" {
				t.Errorf("stavak 0 tekst %q, želi %q", cl.Stavci[0].Tekst, "Novi popis voda:")
			}
			if cl.Stavci[2].Tekst != "" {
				t.Errorf("pomoćni stavak iza tablice dobio je tekst %q", cl.Stavci[2].Tekst)
			}
		})
	}

	// Članak počinje tablicom ispred točaka: nema uvodne rečenice iznad tablice.
	pocinjeTablicom := clanakBezOznaka(
		models.StavakPropisa{Tablica: tablicaZaBrojanje()},
		models.StavakPropisa{Tocke: []models.TockaPropisa{{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "prva"}}},
	)
	p := Primijeni(pocinjeTablicom, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaNoviTekst,
		Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, UvodnaRecenica: true},
		Blok: []string{"»Novi uvod:«."}}})
	if len(p.Ishodi) != 1 || p.Ishodi[0].Napomena != napomenaUvod || p.Dijelovi[0].Stavci[1].Tekst != "" {
		t.Errorf("članak počinje tablicom: ishodi %+v, stavci %+v", p.Ishodi, p.Dijelovi[0].Stavci)
	}

	// Uvodna rečenica točke s podtočkama i dalje se mijenja.
	sPodtockom := clanakBezOznaka(models.StavakPropisa{Oznaka: "(1)", Tekst: "Popis:", Tocke: []models.TockaPropisa{
		{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "stari uvod točke:", Tocke: []models.TockaPropisa{
			{Vrsta: models.TockaSlovo, Oznaka: "a)", Tekst: "prva podtočka"},
		}},
	}})
	p = Primijeni(sPodtockom, []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaNoviTekst,
		Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, Stavci: []string{"1"}, Tocka: "1", UvodnaRecenica: true},
		Blok: []string{"»novi uvod točke:«."}}})
	sveUputePrimijenjene(t, p, 1)
	if got := p.Dijelovi[0].Stavci[0].Tocke[0].Tekst; got != "novi uvod točke:" {
		t.Errorf("uvod točke %q", got)
	}
}
