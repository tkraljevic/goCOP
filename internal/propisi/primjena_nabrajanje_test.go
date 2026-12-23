package propisi

import (
	"strings"
	"testing"

	"gocop/internal/models"
)

// zakonSNabrajanjem je izmišljeni zakon s podstavcima pisanim na sva tri
// načina koja se nađu u Narodnim novinama: crticom „–”, znakom minus „−” i
// spojnicom „-”.
const zakonSNabrajanjem = `ZAKON O ČUVANJU NASIPA
Članak 1.
(1) Poslove obavlja Ured Uprave za nasipe, a odluke donosi čelnik Uprave za nasipe.
(2) Čelnik Uprave za nasipe podnosi izvješće.
(3) Sjedište Uprave za nasipe je u Primjerovu.
Članak 2.
Uprava za nasipe nadležna je za sljedeće poslove:
− vodi popis nasipa
− donosi plan obrane
− obavlja i druge poslove.
Članak 3.
Pojedini izrazi imaju sljedeće značenje:
1) Nasip je bedem.
2) Ustava je građevina.
3) Čuvar je osoba.
Članak 4.
(1) Prvi stavak.
(2) Drugi stavak.
(3) Treći stavak.
(4) Četvrti stavak.
Članak 5.
(1) Kazna je od 100,00 do 500,00 kuna.
(2) Čuvar se kažnjava:
- ako ne obiđe nasip (članak 4. stavak 3.)
- ako ne javi kvar (članak 4. stavak 4.).
(3) Za prekršaj se kažnjava i čuvar kaznom od 10,00 do 50,00 kuna.
Članak 6.
Uprava vodi:
– popis čuvara
– popis ustava
– popis nasipa.`

// Podstavak pisan znakom minus ili spojnicom je podstavak, a ne novi
// stavak bez oznake koji bi pomaknuo brojeve stavaka.
func TestPodstavciSvimCrticama(t *testing.T) {
	p := Podijeli(ProcitajTekst(zakonSNabrajanjem).Odlomci)
	for _, oz := range []string{"clanak-2", "clanak-5", "clanak-6"} {
		d := dioPoOznaci(t, p.Dijelovi, oz)
		zadnji := d.Stavci[len(d.Stavci)-1]
		if oz == "clanak-5" {
			zadnji = d.Stavci[1]
		}
		if len(zadnji.Tocke) == 0 || zadnji.Tocke[0].Vrsta != models.TockaPodstavak {
			t.Errorf("%s: podstavci nisu prepoznati\n%s", oz, ispisDijela(d))
		}
	}
	if n := len(dioPoOznaci(t, p.Dijelovi, "clanak-5").Stavci); n != 3 {
		t.Errorf("članak 5. ima %d stavaka, želi 3", n)
	}
}

// Upute koje se odnose na podstavke, uvodnu rečenicu nabrajanja i točke sa
// slovom, kako ih pišu zakoni o izmjenama.
func TestPrimjenaNaNabrajanje(t *testing.T) {
	slucajevi := []struct {
		ime     string
		izmjena []string
		clanak  string
		zeli    string
	}{
		{"duži izraz prije kraćeg iz iste rečenice",
			[]string{"U Zakonu o čuvanju nasipa (»Narodne novine«, br. 1/20.) u članku 1. stavku 1. riječi: »Uprave za nasipe« zamjenjuju se riječju: »Ministarstva«, a riječi: »čelnik Uprave za nasipe« zamjenjuju se riječju: »ministar«."},
			"clanak-1", "(1) Poslove obavlja Ured Ministarstva, a odluke donosi ministar."},
		{"veliko slovo na početku rečenice",
			[]string{"U članku 1. stavku 2. riječi: »čelnik Uprave za nasipe« zamjenjuju se riječju: »ministar«."},
			"clanak-1", "(2) Ministar podnosi izvješće."},
		{"druga radnja bez glagola",
			[]string{"U članku 1. stavku 3. riječi: »Uprave za nasipe« zamjenjuju se riječju: »Ministarstva«, a riječi: »u Primjerovu« riječima: »u Zagrebu«."},
			"clanak-1", "(3) Sjedište Ministarstva je u Zagrebu."},
		{"uvodna rečenica nabrajanja",
			[]string{"U članku 2. uvodna rečenica mijenja se i glasi:", "»Ministarstvo je nadležno za sljedeće poslove:«."},
			"clanak-2", "Ministarstvo je nadležno za sljedeće poslove:\n  vodi popis nasipa"},
		{"novi tekst podstavka",
			[]string{"U članku 2. podstavak 2. mijenja se i glasi:", "»– donosi plan obrane od leda«."},
			"clanak-2", "  vodi popis nasipa\n  donosi plan obrane od leda\n  obavlja i druge poslove."},
		{"novi tekst podstavka bez crtice",
			[]string{"U članku 6. podstavak 1. mijenja se i glasi:", "»popis čuvara i ophodara«."},
			"clanak-6", "  popis čuvara i ophodara\n  popis ustava"},
		{"točka sa slovom",
			[]string{"U članku 3. iza točke 1. dodaje se točka 1a) koja glasi:", "»1a) Kanal je jarak.«."},
			"clanak-3", "  1) Nasip je bedem.\n  1a) Kanal je jarak.\n  2) Ustava je građevina."},
		{"dodavanje iza stavka koji je izmjena upravo promijenila",
			[]string{"U članku 4. stavak 2. mijenja se i glasi:", "»Novi drugi.«.",
				"Iza stavka 2. dodaju se novi stavci 3. i 4. koji glase:", "»(3) Novi treći.", "(4) Novi četvrti.«.",
				"Dosadašnji stavci 3. i 4. postaju stavci 5. i 6."},
			"clanak-4", "(1) Prvi stavak.\n(2) Novi drugi.\n(3) Novi treći.\n(4) Novi četvrti.\n(5) Treći stavak.\n(6) Četvrti stavak."},
		{"podstavci: novi i preoznačeni",
			[]string{"U članku 6. iza podstavka 1. dodaje se novi podstavak 2. koji glasi:", "»– popis kanala«.",
				"Dosadašnji podstavci 2. i 3. postaju podstavci 3. i 4."},
			"clanak-6", "  popis čuvara\n  popis kanala\n  popis ustava\n  popis nasipa."},
		{"popis stavaka sa zarezom",
			[]string{"U članku 4. iza stavka 1. dodaje se novi stavak 2. koji glasi:", "»(2) Umetnuti.«.",
				"Dosadašnji stavci 2., 3. i 4. postaju stavci 3., 4. i 5."},
			"clanak-4", "(1) Prvi stavak.\n(2) Umetnuti.\n(3) Drugi stavak.\n(4) Treći stavak.\n(5) Četvrti stavak."},
		{"podstavak u stavku",
			[]string{"U članku 5. stavku 2. podstavku 1. riječi: »(članak 4. stavak 3.)« zamjenjuju se riječima: »(članak 4. stavak 5.)«."},
			"clanak-5", "  ako ne obiđe nasip (članak 4. stavak 5.)\n  ako ne javi kvar (članak 4. stavak 4.)."},
		{"mjesto u drugoj radnji",
			[]string{"U članku 5. stavku 2. uvodnoj rečenici riječi: »Čuvar« zamjenjuju se riječju: »Ophodar«, a u podstavku 2. riječi: »kvar« zamjenjuju se riječju: »štetu«."},
			"clanak-5", "(2) Ophodar se kažnjava:\n  ako ne obiđe nasip (članak 4. stavak 3.)\n  ako ne javi štetu (članak 4. stavak 4.)."},
	}
	for _, s := range slucajevi {
		t.Run(s.ime, func(t *testing.T) {
			osnova := &models.Propis{Naziv: "Zakon o čuvanju nasipa", Dijelovi: Podijeli(ProcitajTekst(zakonSNabrajanjem).Odlomci).Dijelovi}
			p := primijeniIzmjenu(t, osnova, s.izmjena)
			for _, x := range p.Ishodi {
				if !x.Primijenjena {
					t.Errorf("uputa %d nije primijenjena: %s", x.Redni, x.Napomena)
				}
			}
			if got := ispisDijela(dioPoOznaci(t, p.Dijelovi, s.clanak)); !strings.Contains(got, s.zeli) {
				t.Errorf("dobiveno:\n%s\nželi da sadrži:\n%s", got, s.zeli)
			}
		})
	}
}

// Uputa koja navodi više stavaka primijeni se gdje može, a napomena kaže u
// kojem stavku izraza nema, da administrator pogleda odredbu.
func TestZamjenaKojeNemaUSvimStavcima(t *testing.T) {
	osnova := &models.Propis{Naziv: "Zakon o čuvanju nasipa", Dijelovi: Podijeli(ProcitajTekst(zakonSNabrajanjem).Odlomci).Dijelovi}
	p := primijeniIzmjenu(t, osnova, []string{"U članku 1. stavcima 1., 2. i 3. riječi: »čelnik Uprave za nasipe« zamjenjuju se riječju: »ministar«."})
	want := "Riječi »čelnik Uprave za nasipe« nema u stavku 3., pa ondje nisu zamijenjene. Provjeri odredbu."
	if len(p.Ishodi) != 1 || p.Ishodi[0].Primijenjena || p.Ishodi[0].Napomena != want {
		t.Fatalf("ishodi %+v", p.Ishodi)
	}
	if got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-1")); !strings.Contains(got, "(2) Ministar podnosi izvješće.") {
		t.Errorf("u stavku 2. nije zamijenjeno:\n%s", got)
	}
}

func TestDijeloviNapomene(t *testing.T) {
	if got := popisZaNapomenu([]string{"2", "3", "5"}); got != "2., 3. i 5." {
		t.Errorf("popis %q", got)
	}
	for c, zeli := range map[*cvor]string{
		{}: "stavku",
		{tocka: true, vrsta: models.TockaZagrada}:   "točki",
		{tocka: true, vrsta: models.TockaPodstavak}: "podstavku",
	} {
		if got := nazivRazine(c); got != zeli {
			t.Errorf("razina %+v: %q, želi %q", c, got, zeli)
		}
	}
	if velikoPrvo("") != "" || velikoPrvo("čelnik") != "Čelnik" {
		t.Error("velikoPrvo")
	}
}

// Uvodna rečenica u članku bez nabrajanja ne mijenja ništa, uz napomenu.
func TestUvodnaRecenicaBezNabrajanja(t *testing.T) {
	osnova := &models.Propis{Naziv: "Zakon o čuvanju nasipa", Dijelovi: Podijeli(ProcitajTekst(zakonSNabrajanjem).Odlomci).Dijelovi}
	p := primijeniIzmjenu(t, osnova, []string{"U članku 4. uvodna rečenica mijenja se i glasi:", "»Nova uvodna:«."})
	if len(p.Ishodi) != 1 || p.Ishodi[0].Napomena != napomenaUvod {
		t.Fatalf("ishodi %+v", p.Ishodi)
	}
	p = primijeniIzmjenu(t, osnova, []string{"U članku 4. stavku 7. uvodna rečenica mijenja se i glasi:", "»Nova uvodna:«."})
	if len(p.Ishodi) != 1 || p.Ishodi[0].Primijenjena {
		t.Fatalf("ishodi %+v", p.Ishodi)
	}
}

// Uputa „točka 2. briše se” traži samo točke s oznakom. Kad su točke pod
// podstavkom, na vrhu stavka su samo podstavci, pa uputa ne smije obrisati
// drugi podstavak, nego javlja da točke nema. Primjer je izmišljen.
func TestUputaZaTockuNePogadjaPodstavak(t *testing.T) {
	osnova := &models.Propis{Naziv: "Pravilnik o probnim slivovima", Dijelovi: Podijeli(ProcitajTekst(`PRAVILNIK O PROBNIM SLIVOVIMA
Članak 5.
(1) Probni slivovi su:
– sliv A koji obuhvaća:
1. prva
2. druga
– sliv B
– sliv C`).Odlomci).Dijelovi}
	p := primijeniIzmjenu(t, osnova, []string{"U članku 5. stavku 1. točka 2. briše se."})
	if len(p.Ishodi) != 1 || p.Ishodi[0].Primijenjena || p.Ishodi[0].Napomena != "U tekstu nema točke 2." {
		t.Errorf("ishodi %+v", p.Ishodi)
	}
	if got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-5")); !strings.Contains(got, "sliv B") || !strings.Contains(got, "druga") {
		t.Errorf("uputa je nešto obrisala:\n%s", got)
	}
}

// Točka koja nakon izmjene počinje crticom zadrži oznaku, pa je sljedeća
// uputa iste izmjene i dalje nađe kao točku. Primjer je izmišljen.
func TestTockaSCrticomOstajeTocka(t *testing.T) {
	osnova := &models.Propis{Naziv: "Zakon o čuvanju nasipa", Dijelovi: Podijeli(ProcitajTekst(zakonSNabrajanjem).Odlomci).Dijelovi}
	p := primijeniIzmjenu(t, osnova, []string{"U članku 3. točka 2. mijenja se i glasi:", "»– Ustava je građevina.«.",
		"U članku 3. točki 2. riječ: »građevina« zamjenjuje se riječju: »zgrada«."})
	for _, x := range p.Ishodi {
		if !x.Primijenjena {
			t.Errorf("uputa %d nije primijenjena: %s", x.Redni, x.Napomena)
		}
	}
	if got := ispisDijela(dioPoOznaci(t, p.Dijelovi, "clanak-3")); !strings.Contains(got, "zgrada") {
		t.Errorf("dobiveno:\n%s", got)
	}
}
