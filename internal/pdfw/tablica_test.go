package pdfw

import (
	"strings"
	"testing"
)

// Ćelije s rasponom zauzimaju mjesta u mreži, pa ćelija ispod raspona
// redaka ide u prvi slobodan stupac; raspon preko kraja tablice se skraćuje
func TestRasporediCelije(t *testing.T) {
	retci := [][]Celija{
		{{Tekst: "Stupanj"}, {Tekst: "Vodostaj", Stupaca: 2}},
		{{Tekst: "pripremno", Redaka: 2}, {Tekst: "300 cm"}, {Tekst: "< 400"}},
		{{Tekst: "redovna", Redaka: 5}, {Tekst: "500"}},
	}
	mjesta, stupaca := rasporediCelije(retci)
	if stupaca != 3 {
		t.Fatalf("stupaca %d", stupaca)
	}
	gdje := map[string][4]int{}
	for _, m := range mjesta {
		gdje[m.Tekst] = [4]int{m.redak, m.stupac, m.Redaka, m.Stupaca}
	}
	for tekst, ocekivano := range map[string][4]int{
		"Vodostaj": {0, 1, 1, 2}, "pripremno": {1, 0, 2, 1}, "< 400": {1, 2, 1, 1},
		"redovna": {2, 1, 1, 1}, "500": {2, 2, 1, 1},
	} {
		if gdje[tekst] != ocekivano {
			t.Errorf("%s: %v, očekivano %v", tekst, gdje[tekst], ocekivano)
		}
	}
	if sk := skupineRedaka(mjesta, len(retci)); len(sk) != 2 || sk[0] != [2]int{0, 1} || sk[1] != [2]int{1, 3} {
		t.Errorf("skupine redaka %v", sk)
	}
}

// Tablica se crta kao mreža: rubovi ćelija i tekst; ćelija preko dvaju
// redaka produži zadnji redak kad joj tekst treba više mjesta
func TestTablicaCrtaMrezu(t *testing.T) {
	d := Novi("Probni propis", "goCOP")
	prije := d.Y
	const dugi = "pripremno stanje obrane od poplava na nasipu uz potok Primjericu kod sela"
	dugiRetci := len(Prelomi(dugi, 100-2*unutarCelije, 8, false))
	ok := d.Tablica(56, 200, [][]Celija{
		{{Tekst: "Stupanj", Podebljano: true}, {Tekst: "Vodostaj", Podebljano: true}},
		{{Tekst: dugi, Redaka: 2}, {Tekst: "300"}},
		{{Tekst: "400"}},
		{},
	}, 8)
	if !ok {
		t.Fatal("tablica nije nacrtana")
	}
	s := d.stranice[0].String()
	if n := strings.Count(s, " Tj "); dugiRetci < 3 || n != 4+dugiRetci {
		t.Errorf("redaka teksta %d:\n%s", n, s)
	}
	if n := strings.Count(s, "0.5 w"); n != 5*4 {
		t.Errorf("crta ruba %d", n)
	}
	if visina := d.Y - prije; !blizu(visina, 8*1.25+2*unutarCelije+float64(dugiRetci)*8*1.25+2*unutarCelije) {
		t.Errorf("tablica visoka %.1f", visina)
	}
	if !d.Tablica(56, 300, nil, 8) {
		t.Error("prazna tablica nije u redu")
	}
}

// Kad riječ ne stane u ćeliju ili je skupina redaka viša od stranice,
// tablica se ne crta, a skupina koja ne stane na kraj stranice prelazi na
// novu stranicu cijela
func TestTablicaKojaNeStane(t *testing.T) {
	d := Novi("Probni propis", "goCOP")
	prije := d.stranice[0].Len()
	if d.Tablica(56, 60, [][]Celija{{{Tekst: "a"}, {Tekst: "melioracijskagrađevina"}}}, 8) {
		t.Error("preuska tablica je nacrtana")
	}
	visoka := strings.Repeat("riječ ", 400)
	if d.Tablica(56, 60, [][]Celija{{{Tekst: visoka}}}, 8) {
		t.Error("tablica viša od stranice je nacrtana")
	}
	if d.stranice[0].Len() != prije {
		t.Error("tablica koja ne stane ipak je nešto nacrtala")
	}

	d.Y = d.H - d.Dolje - 20
	if !d.Tablica(56, 300, [][]Celija{{{Tekst: "prvi", Redaka: 2}, {Tekst: "a"}}, {{Tekst: "b"}}}, 8) {
		t.Fatal("tablica nije nacrtana")
	}
	if len(d.stranice) != 2 || strings.Contains(d.stranice[0].String()[prije:], "Tj") {
		t.Errorf("skupina redaka razdvojena: stranica %d", len(d.stranice))
	}
}
