package prognoza

import (
	"fmt"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Brojevi i letve u ovoj datoteci su izmišljeni.

// uOkviru i ravno su dva oblika dana u tablici: broj i raspon u zasebnoj
// tablici unutar ćelije, ili svaki u svojoj ćeliji
func uOkviru(broj, raspon string) string {
	return `<td align="center"><table border=0><tr><td><b>` + broj + `</b></td><td><b> ` + raspon + `</b></td></tr></table></td>`
}

func ravno(broj, raspon string) string { return `<td>` + broj + `</td><td>` + raspon + `</td>` }

// madjarskaTablica je tablica za 22., 23. i 24. 9. s redom za svaki zadani
// niz ćelija; svaki se redak piše i bez zatvorenog </tr>
func madjarskaTablica(redovi ...string) string {
	var b strings.Builder
	b.WriteString(`<table><tr><td>River</td><td>Today <br>morning</td><td>22.09. 07h</td><td>23.09. 07h</td><td>24.09. 07h</td></tr>`)
	for i, r := range redovi {
		fmt.Fprintf(&b, "\n<tr><td><div>Drava<br><b>Letva %d</b><br><i>(21.09.2026 08:59)</i></div></td>%s</tr>", i+1, r)
	}
	b.WriteString(`</table><table><tr><td>Issued by 1234</td></tr></table>`)
	return b.String()
}

// opisLetve je letva kao „jutro | dan: cm±raspon …”; bez jutra „nema”
func opisLetve(l Letva) string {
	s := "nema"
	if l.ImaDanas {
		s = fmt.Sprint(l.Danas)
	}
	for _, d := range l.Dani {
		s += fmt.Sprintf(" | %s %d±%d", d.Kad.In(models.Zagreb).Format("2."), d.Cm, d.PlusMin)
	}
	return s
}

// Kad jutrošnje vrijednosti ili kojeg dana nema, ostali dani ostaju na svojem
// mjestu, a jutro je „nema”. Prije se prognoza za sutra čitala kao jutrošnji
// vodostaj, a svi su dani bili pomaknuti za jedan.
func TestCitajMadjarskuPoStupcima(t *testing.T) {
	const r6, r11, r12 = "&plusmn; 6", "&plusmn; 11", "&plusmn; 12"
	for oblik, dan := range map[string]func(string, string) string{"okvir": uOkviru, "ravno": ravno} {
		jutro := func(v string) string { return `<td><b>` + v + `</b></td>` }
		cijeli := dan("100", r6) + dan("200", r11) + dan("300", r12)
		potpuna := jutro("50") + cijeli
		for ime, c := range map[string]struct{ red, zelim string }{
			"sve":                      {potpuna, "50 | 22. 100±6 | 23. 200±11 | 24. 300±12"},
			"jutro je crtica":          {jutro("-") + cijeli, "nema | 22. 100±6 | 23. 200±11 | 24. 300±12"},
			"jutro je prazno":          {jutro("&nbsp;") + cijeli, "nema | 22. 100±6 | 23. 200±11 | 24. 300±12"},
			"ćelije za jutro nema":     {cijeli, "nema | 22. 100±6 | 23. 200±11 | 24. 300±12"},
			"nema prvog dana":          {jutro("50") + dan("-", "") + dan("200", r11) + dan("300", r12), "50 | 23. 200±11 | 24. 300±12"},
			"nema srednjeg dana":       {jutro("50") + dan("100", r6) + dan("", "") + dan("300", r12), "50 | 22. 100±6 | 24. 300±12"},
			"nema jutra ni prvog dana": {jutro("-") + dan("-", "") + dan("200", r11) + dan("300", r12), "nema | 23. 200±11 | 24. 300±12"},
			"nema zadnjeg dana":        {jutro("50") + dan("100", r6) + dan("200", r11), "50 | 22. 100±6 | 23. 200±11"},
			"samo jutro":               {jutro("50"), "50"},
			"ispod nule":               {jutro("-50") + dan("-100", r6) + dan("-200", r11) + dan("0", r12), "-50 | 22. -100±6 | 23. -200±11 | 24. 0±12"},
			"raspona uz letvu nema":    {jutro("50") + `<td>100</td><td>200</td><td>300</td>`, "50 | 22. 100±0 | 23. 200±0 | 24. 300±0"},
			"bez raspona i bez jutra":  {jutro("-") + `<td>100</td><td>200</td><td>300</td>`, "nema | 22. 100±0 | 23. 200±0 | 24. 300±0"},
			"iza dana još stupaca":     {potpuna + `<td>700</td><td>800</td>`, "50 | 22. 100±6 | 23. 200±11 | 24. 300±12"},
		} {
			l, err := Citaj(madjarskaTablica(potpuna, c.red, potpuna))
			if err != nil || len(l) != 3 || l[1].Naziv != "Letva 2" {
				t.Fatalf("%s, %s: %+v %v", oblik, ime, l, err)
			}
			if got := opisLetve(l[1]); got != c.zelim {
				t.Errorf("%s, %s:\n%s\nželim\n%s", oblik, ime, got, c.zelim)
			}
			if a, b := opisLetve(l[0]), opisLetve(l[2]); a != b || a != "50 | 22. 100±6 | 23. 200±11 | 24. 300±12" {
				t.Errorf("%s, %s: susjedne letve %s i %s", oblik, ime, a, b)
			}
		}
	}
}

// Jutra nema, a uz prvi broj ne stoji raspon: ni tada prognoza za sutra nije
// jutrošnji vodostaj. Letve kojima raspon nije naveden ni za jedan dan ne
// odlučuju u kojem je stupcu jutro, koliko god ih bilo i gdje god stajale.
func TestCitajMadjarskuBezJutraIBezRaspona(t *testing.T) {
	const r11, r12 = "&plusmn; 11", "&plusmn; 12"
	for oblik, dan := range map[string]func(string, string) string{"okvir": uOkviru, "ravno": ravno} {
		dani := dan("100", "&plusmn; 6") + dan("200", r11) + dan("300", r12)
		redovi := map[rune]struct{ red, zelim string }{
			'p': {`<td>50</td>` + dani, "50 | 22. 100±6 | 23. 200±11 | 24. 300±12"},
			'j': {`<td>-</td>` + dani, "nema | 22. 100±6 | 23. 200±11 | 24. 300±12"},
			'b': {`<td>-</td><td>100</td><td>200</td><td>300</td>`, "nema | 22. 100±0 | 23. 200±0 | 24. 300±0"},
			'1': {`<td>-</td>` + dan("100", "") + dan("200", r11) + dan("300", r12), "nema | 22. 100±0 | 23. 200±11 | 24. 300±12"},
		}
		// svako slovo je jedan redak tablice
		for _, tablica := range []string{"bbp", "bp", "pb", "bj", "jb", "p1p", "pb1p"} {
			var stranica []string
			for _, r := range tablica {
				stranica = append(stranica, redovi[r].red)
			}
			l, err := Citaj(madjarskaTablica(stranica...))
			if err != nil || len(l) != len(tablica) {
				t.Fatalf("%s, %s: %+v %v", oblik, tablica, l, err)
			}
			for i, r := range tablica {
				if got := opisLetve(l[i]); got != redovi[r].zelim {
					t.Errorf("%s, %s, %d. letva:\n%s\nželim\n%s", oblik, tablica, i+1, got, redovi[r].zelim)
				}
			}
		}
		// i kad zadnji datum zaglavlja nije ispravan, pa se zadnji dan ne upisuje
		l, err := Citaj(strings.Replace(madjarskaTablica(redovi['p'].red, redovi['1'].red), "24.09.", "23.09.", 1))
		if len(NeuredneIz(err)) != 1 || len(l) != 2 || opisLetve(l[1]) != "nema | 22. 100±0 | 23. 200±11" {
			t.Errorf("%s, neuredno zaglavlje: %+v %v", oblik, l, err)
		}
	}
}

// Dan kojem uz crticu stoji samo raspon ostaje svoj stupac, i kad u cijeloj
// tablici jutrošnjih vrijednosti nema.
func TestCitajMadjarskuBezJutraUCijelojTablici(t *testing.T) {
	red := `<td>-</td>` + uOkviru("-", "&plusmn; 6") + uOkviru("200", "&plusmn; 11") + `<td>300 &plusmn; 12</td>`
	l, err := Citaj(madjarskaTablica(red, red))
	if err != nil || len(l) != 2 || opisLetve(l[0]) != "nema | 23. 200±11 | 24. 300±12" || opisLetve(l[1]) != opisLetve(l[0]) {
		t.Errorf("%+v %v", l, err)
	}
}

// Prazna ćelija ispred jutra, u svim redovima ili samo u nekima, ne pomiče
// ništa: jutro je prvi broj bez raspona.
func TestCitajMadjarskuPraznaCelijaPrijeJutra(t *testing.T) {
	dani := uOkviru("100", "&plusmn; 6") + uOkviru("200", "&plusmn; 11") + uOkviru("300", "&plusmn; 12")
	const zelim = " | 22. 100±6 | 23. 200±11 | 24. 300±12"
	s, bez, jutra := `<td></td><td>50</td>`+dani, `<td>50</td>`+dani, `<td></td><td>-</td>`+dani
	for ime, c := range map[string][]string{"svi": {s, jutra, s}, "manjina": {bez, s, bez}} {
		l, err := Citaj(madjarskaTablica(c...))
		if err != nil || len(l) != 3 {
			t.Fatalf("%s: %+v %v", ime, l, err)
		}
		for i := range l {
			jutro := "50"
			if c[i] == jutra {
				jutro = "nema"
			}
			if got := opisLetve(l[i]); got != jutro+zelim {
				t.Errorf("%s, %d. letva: %s", ime, i+1, got)
			}
		}
	}
}

// Vrsta dokumenta i komentar u stranici nisu ćelije, ni kad komentar spominje
// ćeliju, pa dani ostaju na svojem mjestu.
func TestCitajMadjarskuKomentarNijeCelija(t *testing.T) {
	red := `<td>50</td><!-- <td> --><!--td-->` + uOkviru("100", "&plusmn; 6") + `<!---->` + uOkviru("200", "&plusmn; 11")
	l, err := Citaj(`<!DOCTYPE html>` + madjarskaTablica(red))
	if err != nil || len(l) != 1 || opisLetve(l[0]) != "50 | 22. 100±6 | 23. 200±11" {
		t.Errorf("%+v %v", l, err)
	}
}

// Naziv i brojevi čitaju se i kad je zaglavlje letve u svojoj tablici, kad su
// oznake velikim slovima i kad redak nije zatvoren.
func TestCitajMadjarskuDrukcijeOznake(t *testing.T) {
	l, err := Citaj(`<TABLE><TR><TD>22.09. 07h</TD><TD>23.09. 07h</TD></TR>
<TR><TD><TABLE><TR><TD>Drava</TD><TD>Letva <B>jedan</B></TD><TD>(21.09.2026 08:59)</TD></TR></TABLE></TD>
<TD>-<TD>100 &plusmn; 6<TD>200 &plusmn; 7
<TR><TD>Drava Letva dva (21.09.2026 08:59)</TD><TD>50<TD>110 &plusmn; 6<TD>210 &plusmn; 7</TABLE>`)
	if err != nil || len(l) != 2 || l[0].Naziv != "Letva jedan" || l[1].Naziv != "Letva dva" ||
		opisLetve(l[0]) != "nema | 22. 100±6 | 23. 200±7" || opisLetve(l[1]) != "50 | 22. 110±6 | 23. 210±7" {
		t.Errorf("%+v %v", l, err)
	}
}
