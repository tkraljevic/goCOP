package propisi

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Odluke (25. 11. 2026.): čitač se provjerava i na stvarnim stranicama
// Narodnih novina, ali one ne idu u javni repozitorij. Ispitni skup je
// izvan njega i test ga čita samo kad je zadan varijablom
// GOCOP_PROPISI_ISPIT; bez nje se preskače, pa pokrivenost daju izmišljeni
// primjeri. U porukama su samo brojke i oznake, nikad tekst propisa.
func TestIspitniSkupNarodnihNovina(t *testing.T) {
	dir := os.Getenv("GOCOP_PROPISI_ISPIT")
	if dir == "" {
		t.Skip("ispitni skup je izvan repozitorija; zadaj GOCOP_PROPISI_ISPIT")
	}
	akti := map[string]*procitanAkt{}
	for _, ime := range []string{"dpop", "2019_07_66_1285", "2021_07_84_1560", "2023_05_47_808", "2021_07_84_1557", "2023_05_47_812"} {
		akti[ime] = procitajIspit(t, filepath.Join(dir, ime+".html"))
	}
	zov := akti["2019_07_66_1285"]
	osnova := &models.Propis{Naziv: zov.p.Naziv, NN: zov.p.NN, ELI: zov.p.ELI, Veze: zov.p.Veze, Dijelovi: zov.d.Dijelovi}

	// Državni plan: dijelovi i rimske točke, bez stavaka s oznakom; potpis
	// je u završetku, pa neprepoznatog nema.
	t.Run("dpop", func(t *testing.T) {
		a := akti["dpop"]
		a.izdanje(t, models.IzdanjeNN{Godina: 2010, Broj: 84, Akt: 2389}, "2010-07-07", "2010-07-07")
		a.vrste(t, map[string]int{models.DioPlana: 10, models.DioTocka: 45, models.DioUvod: 1, models.DioZavrsetak: 1})
		a.stavci(t, 0, 109)
		a.tocke(t, map[string]int{models.TockaPodstavak: 126})
		if a.p.ELI != "" {
			t.Errorf("ELI %q, želi prazno", a.p.ELI)
		}
		if a.d.Dijelovi[2].Oznaka != "i" || a.oznaka(models.DioTocka, 45) != "xlv" {
			t.Errorf("oznake točaka %q … %q, želi i … xlv", a.d.Dijelovi[2].Oznaka, a.oznaka(models.DioTocka, 45))
		}
		a.bezNeprepoznatog(t)
	})

	// Zakon o vodama: glave, odjeljci koji se broje u svakoj glavi, članci
	// s naslovom, stavci, točke, podtočke, slova i podstavci; odluka o
	// proglašenju je odvojena, a jedno ćirilično slovo daje upozorenje.
	t.Run("2019_07_66_1285", func(t *testing.T) {
		a := zov
		a.izdanje(t, models.IzdanjeNN{Godina: 2019, Broj: 66, Akt: 1285}, "2019-07-10", "2019-07-18")
		a.vrste(t, map[string]int{models.DioGlava: 16, models.DioOdjeljak: 33, models.DioClanak: 254})
		bezNaslova := 0
		for _, d := range a.d.Dijelovi {
			if d.Vrsta == models.DioClanak && d.Naslov == "" {
				bezNaslova++
			}
		}
		if bezNaslova != 0 {
			t.Errorf("%d članaka bez naslova", bezNaslova)
		}
		a.stavci(t, 781, -1)
		a.tocke(t, map[string]int{models.TockaBroj: 514, models.TockaPodbroj: 40, models.TockaSlovo: 4, models.TockaPodstavak: 108})
		if !a.d.Proglasenje || a.p.ELI != "/eli/sluzbeni/2019/66/1285" {
			t.Errorf("proglašenje %v, ELI %q", a.d.Proglasenje, a.p.ELI)
		}
		a.veze(t, "/eli/sluzbeni/2021/84/1560", "/eli/sluzbeni/2023/47/808")
		pismo := a.upozorenja(UpozorenjePismo)
		if len(pismo) != 1 || pismo[0] != "clanak-2" {
			t.Errorf("upozorenja o pismu %v, želi [clanak-2]", pismo)
		}
		// čl. 4. st. 1.: rečenica iza slova a) i b) pripada točki 101., a
		// nabrajanje stavka ide dalje do točke 107.
		st := dioPoOznaci(t, a.d.Dijelovi, "clanak-4").Stavci[0]
		i := slices.IndexFunc(st.Tocke, func(x models.TockaPropisa) bool { return x.Oznaka == "101." })
		if i < 0 || st.Tocke[i].Nastavak == "" || st.Nastavak != "" || st.Tocke[len(st.Tocke)-1].Oznaka != "107." {
			t.Errorf("čl. 4. st. 1.: točka 101. na mjestu %d, rečenica iza nabrajanja stavka %d znakova", i, len(st.Nastavak))
		}
		a.bezNeprepoznatog(t)
	})

	t.Run("2021_07_84_1560", func(t *testing.T) {
		a := akti["2021_07_84_1560"]
		a.izdanje(t, models.IzdanjeNN{Godina: 2021, Broj: 84, Akt: 1560}, "2021-07-23", "2021-07-31")
		a.vrste(t, map[string]int{models.DioClanak: 6})
		if a.p.Naziv != "Zakon o izmjenama Zakona o vodama" {
			t.Errorf("naziv %q", a.p.Naziv)
		}
		u := a.upute(t, osnova)
		u.broj(t, 7, 0, 1, 0)
		u.ciljevi(t, []string{"clanak-110", "clanak-141", "clanak-212", "clanak-212", "clanak-212", "clanak-236"}, 1)
		u.stupanjeU(t, "clanak-6")
	})

	t.Run("2023_05_47_808", func(t *testing.T) {
		a := akti["2023_05_47_808"]
		a.izdanje(t, models.IzdanjeNN{Godina: 2023, Broj: 47, Akt: 808}, "2023-05-03", "2023-05-04")
		a.vrste(t, map[string]int{models.DioClanak: 22})
		u := a.upute(t, osnova)
		u.broj(t, 27, 4, 1, 0)
		blago := u.izClanka(func(x models.UputaIzmjene) bool { return x.Blago })
		if len(blago) != 1 || blago[0] != "clanak-17" {
			t.Errorf("blago prepoznate %v, želi [clanak-17]", blago)
		}
		vlastite := u.izClanka(func(x models.UputaIzmjene) bool { return x.Vrsta == models.UputaVlastita })
		if strings.Join(vlastite, ",") != "clanak-18,clanak-19,clanak-20,clanak-21" {
			t.Errorf("vlastite odredbe u %v", vlastite)
		}
		u.stupanjeU(t, "clanak-22")
		zeli := []string{"1", "2", "4", "5", "25", "50", "97", "98", "99", "100", "101", "103", "105", "210", "224", "225", "226"}
		for i, b := range zeli {
			zeli[i] = "clanak-" + b
		}
		sort.Strings(zeli)
		if got := u.razlicitiCiljevi(); strings.Join(got, ",") != strings.Join(zeli, ",") {
			t.Errorf("ciljani članci %v, želi %v", got, zeli)
		}
	})

	t.Run("2021_07_84_1557", func(t *testing.T) {
		a := akti["2021_07_84_1557"]
		a.izdanje(t, models.IzdanjeNN{Godina: 2021, Broj: 84, Akt: 1557}, "2021-07-23", "2021-08-01")
		a.vrste(t, map[string]int{models.DioClanak: 5})
		u := a.upute(t, nil)
		// Plan (iz skripti) kaže 8 uputa koje mijenjaju zakon, ali i skripta
		// i čitač u člancima 1–3 nalaze 7 radnji u 6 rečenica: zamjena broja,
		// dodavanje stavka 5., dva dodavanja riječi u jednoj rečenici,
		// dodavanje stavaka 8. i 9., preoznačavanje i novi članak 99.
		u.broj(t, 7, 1, 1, 0)
	})

	// Pravilnik: prilozi su iza potpisa, s tablicama.
	t.Run("2023_05_47_812", func(t *testing.T) {
		a := akti["2023_05_47_812"]
		a.izdanje(t, models.IzdanjeNN{Godina: 2023, Broj: 47, Akt: 812}, "2023-05-03", "2023-05-11")
		a.vrste(t, map[string]int{models.DioClanak: 16, models.DioPrilog: 4})
		tablica := 0
		for _, d := range a.d.Dijelovi {
			for _, s := range d.Stavci {
				if s.Tablica != nil {
					tablica++
				}
			}
		}
		if tablica != 5 {
			t.Errorf("%d tablica, želi 5", tablica)
		}
		a.stavci(t, 39, -1)
		a.tocke(t, map[string]int{models.TockaBroj: 21, models.TockaZagrada: 65})
		a.bezNeprepoznatog(t)
	})

	// Odluke (25. 11. 2026.): pročišćeni tekst slaže se stanje po stanje.
	// Izmjena NN 84/21 ide na izvorni tekst, a NN 47/23 na to stanje. Zamjenu
	// „u cijelom tekstu … u određenom broju i padežu” program ne radi sam;
	// sve ostale upute se primjenjuju.
	t.Run("stanja Zakona o vodama", func(t *testing.T) {
		stanje1 := primjenaIspita(t, akti["2021_07_84_1560"], osnova, zov.d.Dijelovi, 7, 1)
		stanje2 := primjenaIspita(t, akti["2023_05_47_808"], osnova, stanje1.Dijelovi, 27, 0)
		var clanci []string
		for _, d := range stanje2.Dijelovi {
			if d.Vrsta == models.DioClanak {
				clanci = append(clanci, d.Broj)
			}
		}
		if len(clanci) != 258 {
			t.Errorf("%d članaka nakon NN 47/23, želi 258 (254, šest dodanih, dva brisana)", len(clanci))
		}
		const zeli = " 97. 97.a 100. 100.a 100.b 100.c 100.d 101. 101.a 102. "
		if redom := " " + strings.Join(clanci, " ") + " "; !strings.Contains(redom, zeli) {
			i := strings.Index(redom, " 96. ")
			t.Errorf("članci iza 96. su %q, želi %q", redom[i:min(i+len(zeli)+20, len(redom))], zeli)
		}
		for _, s := range []struct{ clanak, stavci string }{{"clanak-4", "(1) (2) (3) (4)"}, {"clanak-225", "(1) (2) (3) (4)"}, {"clanak-212", "(1) (2) (3) (4) (5) (6) (7)"}} {
			if got := oznakeStavaka(stanje2.Dijelovi, s.clanak); got != s.stavci {
				t.Errorf("stavci u %s: %s, želi %s", s.clanak, got, s.stavci)
			}
		}
		for _, s := range []struct {
			clanak, ima string
			nema        []string
		}{{"clanak-4", "70. 71. 71.a 72.", []string{"95.", "99."}}, {"clanak-225", "15. 15.a 15.b 15.c", []string{"15.d"}}} {
			got := " " + tockePrvogStavka(stanje2.Dijelovi, s.clanak) + " "
			if !strings.Contains(got, " "+s.ima+" ") {
				t.Errorf("točke prvog stavka u %s: nema redom %q", s.clanak, s.ima)
			}
			for _, n := range s.nema {
				if strings.Contains(got, " "+n+" ") {
					t.Errorf("točke prvog stavka u %s: točka %s nije brisana", s.clanak, n)
				}
			}
		}
	})

	// Odluke (29. 11. 2026.): usporedba po riječima od izvornog teksta preko
	// NN 84/21 do NN 47/23. Promjene su samo u člancima koje izmjene diraju,
	// svaka nosi svoju izmjenu, brisani članci su „brisan NN 47/23”, a iz
	// odsječaka se dobije svako od tri stanja.
	t.Run("usporedba Zakona o vodama", func(t *testing.T) {
		a84, a47 := akti["2021_07_84_1560"], akti["2023_05_47_808"]
		stanje1 := Primijeni(zov.d.Dijelovi, a84.upute(t, osnova)).Dijelovi
		stanje2 := Primijeni(stanje1, a47.upute(t, osnova)).Dijelovi
		u := novaUsporedbaIspita(zov.d.Dijelovi, stanje1, stanje2, a84.p.NN, a47.p.NN)
		u.provjeri(t)
		if u.brisani != "clanak-98 clanak-99" || u.dodani != "clanak-97a clanak-100a clanak-100b clanak-100c clanak-100d clanak-101a" {
			t.Errorf("brisani %s, dodani %s", u.brisani, u.dodani)
		}
		if got := u.mijenja[a84.p.NN]; got != "clanak-110 clanak-141 clanak-212 clanak-236" {
			t.Errorf("NN 84/21 mijenja %s", got)
		}
		// Članci 97. i 101. su samo mjesto iza kojeg se dodaju novi članci.
		const zeli47 = "clanak-1 clanak-2 clanak-4 clanak-5 clanak-25 clanak-50 clanak-97a clanak-100 clanak-100a " +
			"clanak-100b clanak-100c clanak-100d clanak-101a clanak-103 clanak-105 clanak-210 clanak-224 clanak-225 clanak-226"
		if got := u.mijenja[a47.p.NN]; got != zeli47 {
			t.Errorf("NN 47/23 mijenja %s, želi %s", got, zeli47)
		}
		if u.dodanoPaIzbrisano != 0 {
			t.Errorf("%d odsječaka koje je dodala NN 84/21 a izbrisala NN 47/23; izmjene ne diraju iste članke", u.dodanoPaIzbrisano)
		}
	})

	// Isti akt kao zalijepljen tekst daje istu podjelu na dijelove.
	for ime, zeli := range map[string]map[string]int{
		"dpop":            {models.DioPlana: 10, models.DioTocka: 45},
		"2019_07_66_1285": {models.DioGlava: 16, models.DioClanak: 254},
	} {
		t.Run(ime+".txt", func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(dir, ime+".txt"))
			if os.IsNotExist(err) {
				t.Skip("u skupu nema teksta akta")
			}
			if err != nil {
				t.Fatal(err)
			}
			a := &procitanAkt{p: ProcitajTekst(string(b))}
			a.d = Podijeli(a.p.Odlomci)
			a.vrste(t, zeli)
		})
	}
}

// Odluke (1. 12. 2026.): ostali propisi o obrani. Narodne novine priloge
// nekih akata stavljaju u drugi i treći stupac stranice, prilog može biti
// bez broja, a obrazac u prilogu ima svoju klasu i potpis koji nisu
// završetak akta. Snimke su u skupu od 1. 12. 2026., uz skup od 25. 11.
func TestIspitniSkupPriloga(t *testing.T) {
	dir := os.Getenv("GOCOP_PROPISI_ISPIT")
	if dir == "" {
		t.Skip("ispitni skup je izvan repozitorija; zadaj GOCOP_PROPISI_ISPIT")
	}
	dir = mapaIspita(dir, "2026-12-01")
	t.Run("popis voda 1. reda", func(t *testing.T) {
		a := procitajIspit(t, filepath.Join(dir, "2010_06_79_2264.html"))
		a.izdanje(t, models.IzdanjeNN{Godina: 2010, Broj: 79, Akt: 2264}, "2010-06-24", "2010-07-02")
		a.vrste(t, map[string]int{models.DioTocka: 4, models.DioUvod: 1, models.DioZavrsetak: 1})
		a.tocke(t, map[string]int{models.TockaBroj: 4, models.TockaPodstavak: 366, models.TockaSlovo: 10})
		a.bezNeprepoznatog(t)
	})
	// Obrasci u prilozima imaju „KLASA:”, potpis i M.P., a centrirani
	// „»OVLASTI” stoji usred članka 12.
	t.Run("pravilnik o ispitu za vodočuvara", func(t *testing.T) {
		a := procitajIspit(t, filepath.Join(dir, "2021_10_116_1990.html"))
		a.izdanje(t, models.IzdanjeNN{Godina: 2021, Broj: 116, Akt: 1990}, "2021-10-27", "2021-11-04")
		a.vrste(t, map[string]int{models.DioGlava: 6, models.DioClanak: 21, models.DioPrilog: 3, models.DioZavrsetak: 1})
		a.prilozi(t, 1, "", "", "")
		a.bezNeprepoznatog(t)
	})
	// Popis građevina po branjenim područjima je u drugom stupcu stranice.
	t.Run("melioracijske građevine", func(t *testing.T) {
		a := procitajIspit(t, filepath.Join(dir, "2024_04_43_744.html"))
		a.izdanje(t, models.IzdanjeNN{Godina: 2024, Broj: 43, Akt: 744}, "2024-04-10", "2024-04-18")
		a.vrste(t, map[string]int{models.DioTocka: 6, models.DioPrilog: 1, models.DioZavrsetak: 1})
		a.prilozi(t, 29, "")
		a.bezNeprepoznatog(t)
	})
	t.Run("granice vodnih područja", func(t *testing.T) {
		a := procitajIspit(t, filepath.Join(dir, "2025_08_116_1671.html"))
		a.izdanje(t, models.IzdanjeNN{Godina: 2025, Broj: 116, Akt: 1671}, "2025-08-29", "2025-09-06")
		a.vrste(t, map[string]int{models.DioClanak: 8, models.DioPrilog: 1, models.DioZavrsetak: 1})
		a.prilozi(t, 0, "KARTOGRAFSKI PRIKAZ GRANICA VODNIH PODRUČJA U REPUBLICI HRVATSKOJ")
		a.bezNeprepoznatog(t)
	})
	// Karte su u drugom, a popis gradova i općina po sektoru u trećem stupcu.
	t.Run("podslivovi, mali slivovi i sektori", func(t *testing.T) {
		a := procitajIspit(t, filepath.Join(dir, "2025_09_121_1735.html"))
		a.izdanje(t, models.IzdanjeNN{Godina: 2025, Broj: 121, Akt: 1735}, "2025-09-17", "2025-09-25")
		a.vrste(t, map[string]int{models.DioClanak: 9, models.DioPrilog: 3, models.DioZavrsetak: 1})
		a.prilozi(t, 0, "KARTOGRAFSKI PRIKAZ GRANICA VODNIH PODRUČJA I PODRUČJA PODSLIVOVA U REPUBLICI HRVATSKOJ",
			"KARTOGRAFSKI PRIKAZ GRANICA PODRUČJA MALIH SLIVOVA I PODRUČJA SEKTORA U REPUBLICI HRVATSKOJ",
			"POPIS JEDINICA PODRUČNE (REGIONALNE) I LOKALNE SAMOUPRAVE KOJE SU U OBUHVATU SEKTORA, ODNOSNO PODRUČJA MALOGA SLIVA")
		a.bezNeprepoznatog(t)
		// u Prilogu 3. točke županija stoje pod podstavkom malog sliva
		a.maliSlivovi(t, "prilog-3", 6, 34)
	})
	// Prilozi s rimskim brojem i slovom; „PRILOG I.” i „II.” imaju klasu
	// „Prilog-39”, a „III.a” i „III.b” klasu „prilog”.
	t.Run("posebni uvjeti za obranu od poplava", func(t *testing.T) {
		a := procitajIspit(t, filepath.Join(mapaIspita(os.Getenv("GOCOP_PROPISI_ISPIT"), "2026-12-23"), "2020_03_26_623.html"))
		a.izdanje(t, models.IzdanjeNN{Godina: 2020, Broj: 26, Akt: 623}, "2020-03-10", "2020-03-18")
		a.vrste(t, map[string]int{models.DioUvod: 1, models.DioOdjeljak: 10, models.DioClanak: 28, models.DioPrilog: 4, models.DioZavrsetak: 1})
		a.prilozi(t, 6, "POSEBNI UVJETI BROJNOSTI I STRUČNOSTI ZAPOSLENIKA U PRAVNIM OSOBAMA ZA OBAVLJANJE POSLOVA PREVENTIVNE OBRANE OD POPLAVA, POSLOVA I MJERA REDOVITE I IZVANREDNE OBRANE OD POPLAVA",
			"POSEBNI UVJETI TEHNIČKE OPREMLJENOSTI PRAVNIH OSOBA ZA OBAVLJANJE POSLOVA PREVENTIVNE OBRANE OD POPLAVA, POSLOVA I MJERA REDOVITE I IZVANREDNE OBRANE OD POPLAVA",
			"POSEBNI UVJETI BROJNOSTI I STRUČNOSTI ZAPOSLENIKA U PRAVNIM OSOBAMA TE TEHNIČKE OPREMLJENOSTI PRAVNIH OSOBA ZA OBAVLJANJE DJELATNOSTI ODRŽAVANJA DETALJNIH GRAĐEVINA ZA MELIORACIJSKU ODVODNJU",
			"POSEBNI UVJETI BROJNOSTI I STRUČNOSTI ZAPOSLENIKA U PRAVNIM OSOBAMA, TE TEHNIČKE OPREMLJENOSTI PRAVNIH OSOBA ZA OBAVLJANJE DJELATNOSTI ODRŽAVANJA GRAĐEVINA ZA NAVODNJAVANJE")
		a.bezNeprepoznatog(t)
	})
}

// mapaIspita je mapa skupa od zadanog dana. GOCOP_PROPISI_ISPIT smije biti
// mapa cijelog skupa ili mapa jednog dana (2026-11-25), kao do sada.
func mapaIspita(dir, dan string) string {
	if uDanu := filepath.Join(filepath.Dir(dir), dan); filepath.Base(dir) != dan && postoji(uDanu) {
		return uDanu
	}
	return filepath.Join(dir, dan)
}

func postoji(put string) bool {
	_, err := os.Stat(put)
	return err == nil
}

// prilozi provjerava broj tablica u prilozima i naslove priloga redom.
func (a *procitanAkt) prilozi(t *testing.T, tablica int, naslovi ...string) {
	t.Helper()
	var got []string
	n := 0
	for _, d := range a.d.Dijelovi {
		if d.Vrsta != models.DioPrilog {
			continue
		}
		got = append(got, d.Naslov)
		for _, s := range d.Stavci {
			if s.Tablica != nil {
				n++
			}
		}
	}
	if n != tablica || !reflect.DeepEqual(got, naslovi) {
		t.Errorf("prilozi: %d tablica, naslovi %q; želi %d, %q", n, got, tablica, naslovi)
	}
}

// maliSlivovi provjerava broj stavaka (sektora) u prilogu i broj
// podstavaka malih slivova: svaki stoji izravno u stavku, a točke ispod
// njega su njegove.
func (a *procitanAkt) maliSlivovi(t *testing.T, oznaka string, stavaka, slivova int) {
	t.Helper()
	for _, d := range a.d.Dijelovi {
		if d.Oznaka != oznaka {
			continue
		}
		n := 0
		for _, st := range d.Stavci {
			for _, tc := range st.Tocke {
				if tc.Vrsta != models.TockaPodstavak {
					t.Errorf("%s %s: u stavku je %s %q, a ne mali sliv", oznaka, st.Oznaka, tc.Vrsta, tc.Oznaka)
				}
				n++
			}
		}
		if len(d.Stavci) != stavaka || n != slivova {
			t.Errorf("%s: %d stavaka i %d malih slivova, želi %d i %d", oznaka, len(d.Stavci), n, stavaka, slivova)
		}
		return
	}
	t.Errorf("nema dijela %s", oznaka)
}

// procitanAkt je akt iz ispitnog skupa, pročitan i podijeljen.
type procitanAkt struct {
	p *Procitano
	d Podjela
}

func procitajIspit(t *testing.T, put string) *procitanAkt {
	t.Helper()
	b, err := os.ReadFile(put)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ProcitajHTML(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("%s: %v", filepath.Base(put), err)
	}
	return &procitanAkt{p: p, d: Podijeli(p.Odlomci)}
}

func (a *procitanAkt) izdanje(t *testing.T, nn models.IzdanjeNN, objava, stupa string) {
	t.Helper()
	if a.p.NN != nn || a.p.DatumObjave != objava {
		t.Errorf("izdanje %+v objava %q, želi %+v %q", a.p.NN, a.p.DatumObjave, nn, objava)
	}
	dan, err := time.Parse("2006-01-02", a.p.DatumObjave)
	if err != nil {
		t.Fatal(err)
	}
	if s, _, ok := StupaNaSnagu(a.d.Dijelovi, dan); !ok || s.Format("2006-01-02") != stupa {
		t.Errorf("stupa na snagu %v (%v), želi %s", s.Format("2006-01-02"), ok, stupa)
	}
}

func (a *procitanAkt) vrste(t *testing.T, zeli map[string]int) {
	t.Helper()
	got := map[string]int{}
	oznake := map[string]bool{}
	for _, d := range a.d.Dijelovi {
		got[d.Vrsta]++
		if oznake[d.Oznaka] {
			t.Errorf("oznaka %q se ponavlja", d.Oznaka)
		}
		oznake[d.Oznaka] = true
	}
	for v, n := range zeli {
		if got[v] != n {
			t.Errorf("%s: %d, želi %d (sve: %v)", v, got[v], n, got)
		}
	}
}

// oznaka je oznaka n-tog dijela zadane vrste.
func (a *procitanAkt) oznaka(vrsta string, n int) string {
	for _, d := range a.d.Dijelovi {
		if d.Vrsta == vrsta {
			if n--; n == 0 {
				return d.Oznaka
			}
		}
	}
	return ""
}

// stavci broji stavke s oznakom i bez nje u člancima, točkama i prilozima;
// -1 znači da se broj ne provjerava.
func (a *procitanAkt) stavci(t *testing.T, sOznakom, bezOznake int) {
	t.Helper()
	s, b := 0, 0
	for _, d := range a.d.Dijelovi {
		if d.Vrsta != models.DioClanak && d.Vrsta != models.DioTocka && d.Vrsta != models.DioPrilog {
			continue
		}
		for _, st := range d.Stavci {
			switch {
			case st.Navod || st.Tablica != nil:
			case st.Oznaka != "":
				s++
			default:
				b++
			}
		}
	}
	if s != sOznakom || (bezOznake >= 0 && b != bezOznake) {
		t.Errorf("stavaka s oznakom %d, bez oznake %d; želi %d i %d", s, b, sOznakom, bezOznake)
	}
}

func (a *procitanAkt) tocke(t *testing.T, zeli map[string]int) {
	t.Helper()
	got := map[string]int{}
	var broji func([]models.TockaPropisa)
	broji = func(tt []models.TockaPropisa) {
		for _, x := range tt {
			got[x.Vrsta]++
			broji(x.Tocke)
		}
	}
	for _, d := range a.d.Dijelovi {
		for _, s := range d.Stavci {
			broji(s.Tocke)
		}
	}
	for v, n := range zeli {
		if got[v] != n {
			t.Errorf("točaka %s: %d, želi %d (sve: %v)", v, got[v], n, got)
		}
	}
}

func (a *procitanAkt) veze(t *testing.T, eli ...string) {
	t.Helper()
	ima := map[string]bool{}
	for _, v := range a.p.Veze {
		ima[v.ELI] = true
	}
	for _, e := range eli {
		if !ima[e] {
			t.Errorf("nema veze na %s", e)
		}
	}
}

func (a *procitanAkt) upozorenja(vrsta string) []string {
	var dio []string
	for _, u := range a.d.Upozorenja {
		if u.Vrsta == vrsta {
			dio = append(dio, u.Dio)
		}
	}
	return dio
}

func (a *procitanAkt) bezNeprepoznatog(t *testing.T) {
	t.Helper()
	if n := a.upozorenja(UpozorenjeNeprepoznato); len(n) != 0 {
		t.Errorf("neprepoznato iza %v", n)
	}
	if n := a.upozorenja(UpozorenjeDvojnik); len(n) != 0 {
		t.Errorf("dvojnici %v", n)
	}
}

type upute []models.UputaIzmjene

// upute prepoznaje upute izmjene i, uz osnovu, povezuje ih s njom: svi
// ciljevi moraju postojati.
func (a *procitanAkt) upute(t *testing.T, osnova *models.Propis) upute {
	t.Helper()
	u := PrepoznajUpute(a.d.Dijelovi)
	if osnova == nil {
		return u
	}
	if !VezeSe(a.p, a.d.Dijelovi, osnova) {
		t.Error("izmjena se ne veže uz osnovu")
	}
	povezane, upozorenja := PoveziSOsnovom(u, osnova)
	for _, up := range upozorenja {
		t.Errorf("povezivanje: %s u %s", up.Sto, up.Dio)
	}
	return povezane
}

// broj provjerava koliko uputa mijenja propis, koliko je odredbi same
// izmjene, stupanja na snagu i neprepoznatih.
func (u upute) broj(t *testing.T, mijenja, vlastite, stupanje, neprepoznate int) {
	t.Helper()
	got := map[string]int{}
	m := 0
	for _, x := range u {
		got[x.Vrsta]++
		if x.MijenjaPropis() {
			m++
		}
	}
	if m != mijenja || got[models.UputaVlastita] != vlastite || got[models.UputaStupanje] != stupanje || got[models.UputaNeprepoznata] != neprepoznate {
		for _, x := range u {
			t.Logf("%s %s %v", x.IzClanka, x.Vrsta, x.Cilj.Clanci)
		}
		t.Errorf("mijenja %d, vlastite %d, stupanje %d, neprepoznate %d (sve: %v); želi %d, %d, %d, %d",
			m, got[models.UputaVlastita], got[models.UputaStupanje], got[models.UputaNeprepoznata], got, mijenja, vlastite, stupanje, neprepoznate)
	}
}

func (u upute) ciljevi(t *testing.T, clanci []string, cijeliTekst int) {
	t.Helper()
	var got []string
	cijeli := 0
	for _, x := range u {
		if x.Vrsta == models.UputaCijeliTekst {
			cijeli++
			continue
		}
		if x.MijenjaPropis() {
			got = append(got, x.Cilj.Clanci...)
		}
	}
	if strings.Join(got, ",") != strings.Join(clanci, ",") || cijeli != cijeliTekst {
		t.Errorf("ciljevi %v i %d u cijelom tekstu, želi %v i %d", got, cijeli, clanci, cijeliTekst)
	}
}

func (u upute) izClanka(uvjet func(models.UputaIzmjene) bool) []string {
	var out []string
	for _, x := range u {
		if uvjet(x) {
			out = append(out, x.IzClanka)
		}
	}
	return out
}

func (u upute) stupanjeU(t *testing.T, clanak string) {
	t.Helper()
	got := u.izClanka(func(x models.UputaIzmjene) bool { return x.Vrsta == models.UputaStupanje })
	if len(got) != 1 || got[0] != clanak {
		t.Errorf("stupanje u %v, želi [%s]", got, clanak)
	}
}

func (u upute) razlicitiCiljevi() []string {
	ima := map[string]bool{}
	for _, x := range u {
		if x.MijenjaPropis() {
			for _, c := range x.Cilj.Clanci {
				ima[c] = true
			}
		}
	}
	var out []string
	for c := range ima {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// primjenaIspita primjenjuje izmjenu na stanje i provjerava koliko je
// uputa koje mijenjaju propis i koliko ih program nije primijenio.
func primjenaIspita(t *testing.T, a *procitanAkt, osnova *models.Propis, stanje []models.DioPropisa, upute, neprimijenjene int) Primjena {
	t.Helper()
	p := Primijeni(stanje, a.upute(t, osnova))
	ne := 0
	for _, x := range p.Ishodi {
		if !x.Primijenjena {
			ne++
			t.Logf("NN %d/%d, uputa %d u %v: %s", a.p.NN.Broj, a.p.NN.Godina, x.Redni, x.Dijelovi, x.Napomena)
		}
	}
	if len(p.Ishodi) != upute || ne != neprimijenjene {
		t.Errorf("NN %d/%d: %d uputa, %d nije primijenjeno; želi %d i %d", a.p.NN.Broj, a.p.NN.Godina, len(p.Ishodi), ne, upute, neprimijenjene)
	}
	return p
}

// oznakeStavaka su oznake stavaka članka, odvojene razmakom.
func oznakeStavaka(d []models.DioPropisa, oznaka string) string {
	var o []string
	for _, x := range d {
		if x.Oznaka != oznaka {
			continue
		}
		for _, s := range x.Stavci {
			o = append(o, s.Oznaka)
		}
	}
	return strings.Join(o, " ")
}

// tockePrvogStavka su oznake točaka prvog stavka članka, odvojene razmakom.
func tockePrvogStavka(d []models.DioPropisa, oznaka string) string {
	var o []string
	for _, x := range d {
		if x.Oznaka != oznaka || len(x.Stavci) == 0 {
			continue
		}
		for _, tocka := range x.Stavci[0].Tocke {
			o = append(o, tocka.Oznaka)
		}
	}
	return strings.Join(o, " ")
}

// usporedbaIspita su usporedbe svih članaka kroz tri stanja, sažete u
// oznake, da u porukama ne bude teksta propisa.
type usporedbaIspita struct {
	stanja            [][]models.DioPropisa
	izmjene           []models.IzdanjeNN
	oznake            []string
	brisani, dodani   string
	mijenja           map[models.IzdanjeNN]string
	dodanoPaIzbrisano int
}

func novaUsporedbaIspita(izvorni, stanje1, stanje2 []models.DioPropisa, nn1, nn2 models.IzdanjeNN) *usporedbaIspita {
	u := &usporedbaIspita{stanja: [][]models.DioPropisa{izvorni, stanje1, stanje2},
		izmjene: []models.IzdanjeNN{{}, nn1, nn2}, mijenja: map[models.IzdanjeNN]string{}}
	ima := map[string]bool{}
	for _, dd := range u.stanja {
		for _, d := range dd {
			if d.Vrsta == models.DioClanak && !ima[d.Oznaka] {
				ima[d.Oznaka] = true
				u.oznake = append(u.oznake, d.Oznaka)
			}
		}
	}
	sort.SliceStable(u.oznake, func(i, j int) bool { return redniClanka(u.oznake[i]) < redniClanka(u.oznake[j]) })
	return u
}

// redniClanka je broj članka za redoslijed: „clanak-100a” iza „clanak-100”.
func redniClanka(oznaka string) int {
	o := strings.TrimPrefix(oznaka, "clanak-")
	broj, slovo := 0, 0
	for _, r := range o {
		if r >= '0' && r <= '9' {
			broj = broj*10 + int(r-'0')
		} else {
			slovo = int(r-'a') + 1
		}
	}
	return broj*100 + slovo
}

// provjeri uspoređuje svaki članak, provjerava da se iz odsječaka dobiju
// sva stanja i da je usporedba ista i drugi put, i sažme promjene.
func (u *usporedbaIspita) provjeri(t *testing.T) {
	t.Helper()
	var brisani, dodani []string
	mijenja := map[models.IzdanjeNN][]string{}
	for _, o := range u.oznake {
		sd, sn, st := u.stanjaClanka(o)
		on, oo := UsporediDio(sd)
		on2, oo2 := UsporediDio(sd)
		if !reflect.DeepEqual(on, on2) || !reflect.DeepEqual(oo, oo2) {
			t.Errorf("%s: druga usporedba je drukčija", o)
		}
		if len(oo) == 1 && oo[0].Vrsta == OdsjecakBrisan {
			brisani = append(brisani, o)
			continue
		}
		if lose := losaStanja(sn, on); len(lose) != 0 {
			t.Errorf("%s: iz odsječaka naslova se ne dobiju stanja %v", o, lose)
		}
		if lose := losaStanja(st, oo); len(lose) != 0 {
			t.Errorf("%s: iz odsječaka se ne dobiju stanja %v", o, lose)
		}
		if sd[0].Dio == nil {
			dodani = append(dodani, o)
		}
		sve := append(append([]Odsjecak(nil), on...), oo...)
		for nn := range izmjeneUOdsjeccima(sve) {
			mijenja[nn] = append(mijenja[nn], o)
		}
		for _, x := range sve {
			if x.Dodala != (models.IzdanjeNN{}) {
				u.dodanoPaIzbrisano++
			}
		}
	}
	u.brisani, u.dodani = strings.Join(brisani, " "), strings.Join(dodani, " ")
	for nn, oo := range mijenja {
		u.mijenja[nn] = strings.Join(oo, " ")
	}
}

// stanjaClanka su tri stanja članka kao dijelovi, naslovi i tekstovi.
func (u *usporedbaIspita) stanjaClanka(oznaka string) ([]StanjeDijela, []StanjeTeksta, []StanjeTeksta) {
	sd := make([]StanjeDijela, len(u.stanja))
	sn := make([]StanjeTeksta, len(u.stanja))
	st := make([]StanjeTeksta, len(u.stanja))
	for k, dd := range u.stanja {
		sd[k], sn[k], st[k] = StanjeDijela{Izmjena: u.izmjene[k]}, StanjeTeksta{Izmjena: u.izmjene[k]}, StanjeTeksta{Izmjena: u.izmjene[k]}
		for i := range dd {
			if dd[i].Oznaka == oznaka {
				sd[k].Dio, sn[k].Tekst, st[k].Tekst = &dd[i], strings.Join(strings.Fields(dd[i].Naslov), " "), tekstZaUsporedbu(dd[i])
			}
		}
	}
	return sd, sn, st
}

func izmjeneUOdsjeccima(oo []Odsjecak) map[models.IzdanjeNN]bool {
	out := map[models.IzdanjeNN]bool{}
	for _, o := range oo {
		if o.Vrsta != OdsjecakIsti {
			out[o.Izmjena] = true
		}
	}
	return out
}
