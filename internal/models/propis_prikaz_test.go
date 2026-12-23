package models

import "testing"

// Ime dijela stoji nad tekstom i u putu pogotka pretrage, pa mora biti kako
// piše u Narodnim novinama: s brojem, a glava i dio Plana bez broja s
// naslovom (Odluke (25. 11. 2026.)). Primjeri su izmišljeni.
func TestNazivDijela(t *testing.T) {
	for _, c := range []struct {
		d    DioPropisa
		want string
	}{
		{DioPropisa{Vrsta: DioClanak, Broj: "97.a"}, "Članak 97.a"},
		{DioPropisa{Vrsta: DioTocka, Broj: "XI."}, "Točka XI."},
		{DioPropisa{Vrsta: DioGlava, Broj: "VII.", Naslov: "ČUVANJE NASIPA"}, "Glava VII."},
		{DioPropisa{Vrsta: DioGlava, Naslov: "ZAVRŠNE ODREDBE"}, "ZAVRŠNE ODREDBE"},
		{DioPropisa{Vrsta: DioPlana, Naslov: "UVODNE ODREDBE"}, "UVODNE ODREDBE"},
		{DioPropisa{Vrsta: DioPrilog, Broj: "2"}, "Prilog 2."},
		{DioPropisa{Vrsta: DioPrilog, Broj: "3."}, "Prilog 3."},
		{DioPropisa{Vrsta: DioUvod}, "Uvod"},
		{DioPropisa{Vrsta: DioClanak, Naslov: "Predmet"}, "Članak"},
		{DioPropisa{Vrsta: "nepoznato"}, "Odlomak"},
	} {
		if got := c.d.Naziv(); got != c.want {
			t.Errorf("%+v: %q, a treba %q", c.d, got, c.want)
		}
	}
}

// Naslov iza naziva: prilog bez broja nosi naslov iza riječi „Prilog”, a
// glava bez broja već ga nosi u nazivu, pa ga se ne piše dvaput.
func TestNaslovIzaNaziva(t *testing.T) {
	for _, c := range []struct {
		d    DioPropisa
		want string
	}{
		{DioPropisa{Vrsta: DioPrilog, Naslov: "POPIS PROBNIH VODA"}, "POPIS PROBNIH VODA"},
		{DioPropisa{Vrsta: DioPrilog, Broj: "1", Naslov: "POPIS PROBNIH VODA"}, "POPIS PROBNIH VODA"},
		{DioPropisa{Vrsta: DioPrilog, Broj: "1"}, ""},
		{DioPropisa{Vrsta: DioGlava, Naslov: "ZAVRŠNE ODREDBE"}, ""},
		{DioPropisa{Vrsta: DioGlava, Broj: "VII.", Naslov: "ČUVANJE NASIPA"}, "ČUVANJE NASIPA"},
	} {
		if got := c.d.NaslovIzaNaziva(); got != c.want {
			t.Errorf("%+v: %q, a treba %q", c.d, got, c.want)
		}
	}
}

// Glava, odjeljak, dio Plana i prilog imaju svoju stranicu s dijelovima pod
// sobom; članak, točka, uvod i završetak čitaju se sami
func TestCjelinaPropisa(t *testing.T) {
	for vrsta, want := range map[string]bool{
		DioGlava: true, DioOdjeljak: true, DioPlana: true, DioPrilog: true,
		DioClanak: false, DioTocka: false, DioUvod: false, DioZavrsetak: false, DioOdlomak: false,
	} {
		if got := (DioPropisa{Vrsta: vrsta}).Cjelina(); got != want {
			t.Errorf("%s: %v", vrsta, got)
		}
	}
}

// Stupac „Što se mijenja” piše vrstu upute riječima korisnika, a dodani
// članak s brojem i mjestom (Odluke (25. 11. 2026.), plan Propisa 6.)
func TestOpisVrsteUpute(t *testing.T) {
	for _, c := range []struct {
		u    UputaIzmjene
		want string
	}{
		{UputaIzmjene{Vrsta: UputaZamjenaRijeci}, "Riječi se zamjenjuju drugima."},
		{UputaIzmjene{Vrsta: UputaNoviTekst}, "Mijenja se i glasi."},
		{UputaIzmjene{Vrsta: UputaNeprepoznata}, "Program nije prepoznao odredbu."},
		{UputaIzmjene{Vrsta: "nešto treće"}, "Program nije prepoznao odredbu."},
		{UputaIzmjene{Vrsta: UputaDodavanjeDijela, Iza: "iza članka 5.", NoveOznake: []string{"5.a"}}, "Dodaje se članak 5.a iza članka 5."},
		{UputaIzmjene{Vrsta: UputaDodavanjeDijela, Iza: "iza točke 15.", NoveOznake: []string{"15.a", "15.b", "15.c"}}, "Dodaju se točke 15.a–15.c iza točke 15."},
		{UputaIzmjene{Vrsta: UputaDodavanjeDijela, Iza: "iza stavka 2", NoveOznake: []string{"3", "4"}}, "Dodaju se stavci 3 i 4 iza stavka 2."},
		{UputaIzmjene{Vrsta: UputaDodavanjeDijela, Iza: "iza riječi"}, "Dodaje se novi dio."},
		{UputaIzmjene{Vrsta: UputaDodavanjeDijela}, "Dodaje se novi dio."},
	} {
		if got := c.u.OpisVrste(); got != c.want {
			t.Errorf("%+v: %q, a treba %q", c.u, got, c.want)
		}
	}
	if RasponOznaka(nil) != "" || RasponOznaka([]string{"7.a"}) != "7.a" {
		t.Error("prazan popis ili jedna oznaka")
	}
}

// Akt kojeg nema u Narodnim novinama (pravilnik međudržavne komisije) nosi
// umjesto broja NN mjesto gdje je objavljen ili odobren. Primjer je izmišljen.
func TestIzdanjeAktaIzvanNN(t *testing.T) {
	nn := IzdanjeNN{Godina: 2010, Broj: 84, Akt: 2400}
	uNN := Propis{NN: nn}
	izvan := Propis{IzvanNN: "Stalna komisija, XXII. zasjedanje"}
	if !nn.UNN() || izvan.NN.UNN() {
		t.Error("UNN")
	}
	if uNN.Izdanje() != "NN 84/2010" || izvan.Izdanje() != "Stalna komisija, XXII. zasjedanje" {
		t.Errorf("Izdanje: %q %q", uNN.Izdanje(), izvan.Izdanje())
	}
	if uNN.IzdanjeKratko() != "NN 84/10" || izvan.IzdanjeKratko() != "izvorni tekst" {
		t.Errorf("IzdanjeKratko: %q %q", uNN.IzdanjeKratko(), izvan.IzdanjeKratko())
	}
	if g := IDAktaIzvanNN("pravilnik-o-cuvanju-nasipa", "2019-10-03"); g != "akt-pravilnik-o-cuvanju-nasipa-2019-10-03" {
		t.Errorf("ID s datumom: %q", g)
	}
	if g := IDAktaIzvanNN("pravilnik-o-cuvanju-nasipa", ""); g != "akt-pravilnik-o-cuvanju-nasipa" {
		t.Errorf("ID bez datuma: %q", g)
	}
}

// Mjesto objave upisano s točkom na kraju („… 10. 6. 1994.”) u rečenici ne
// smije dobiti drugu točku; točke unutar teksta ostaju. Primjer je izmišljen.
func TestIzvanNNBezTocke(t *testing.T) {
	for _, c := range []struct{ upisano, want string }{
		{"Sporazum dviju komisija, potpisan u Primjerovu 10. 6. 1994.", "Sporazum dviju komisija, potpisan u Primjerovu 10. 6. 1994"},
		{"Sporazum dviju komisija, potpisan u Primjerovu 10. 6. 1994", "Sporazum dviju komisija, potpisan u Primjerovu 10. 6. 1994"},
		{"Stalna komisija, XXII. zasjedanje. ", "Stalna komisija, XXII. zasjedanje"},
		{"", ""},
	} {
		p := Propis{IzvanNN: c.upisano}
		if got := p.IzvanNNBezTocke(); got != c.want {
			t.Errorf("%q: %q, a treba %q", c.upisano, got, c.want)
		}
		if p.IzvanNN != c.upisano || p.Izdanje() != c.upisano {
			t.Errorf("%q: upisana vrijednost se promijenila", c.upisano)
		}
	}
}
