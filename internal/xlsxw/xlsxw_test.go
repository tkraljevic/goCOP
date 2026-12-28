package xlsxw

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
	"unicode/utf8"
)

// Knjiga s tekstom, brojem i formulom mora biti valjan zip s listovima,
// stilovima i formulom koja nosi i izračunatu vrijednost.
func TestZapisiKnjigu(t *testing.T) {
	k := &Knjiga{}
	l := k.NoviList("BP 16 / Baranja: <test>")
	l.Sirine = []float64{20, 10}
	l.Dodaj(T("Ime & prezime", Podebljan), T("sati"))
	l.Dodaj(T("Ana Anić"), N(12.5, Broj2), F("B2*2", 25, Broj2Pod))
	k.NoviList("REKAPITULACIJA").Dodaj(T("x"))

	var buf bytes.Buffer
	if err := k.Zapisi(&buf); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	dijelovi := map[string]string{}
	for _, f := range z.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		dijelovi[f.Name] = string(b)
	}
	for _, ime := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml"} {
		if dijelovi[ime] == "" {
			t.Errorf("nema %s", ime)
		}
	}
	if !strings.Contains(dijelovi["xl/workbook.xml"], `name="BP 16 - Baranja- &lt;test&gt;"`) {
		t.Errorf("naziv lista nije očišćen: %s", dijelovi["xl/workbook.xml"])
	}
	s1 := dijelovi["xl/worksheets/sheet1.xml"]
	for _, zelim := range []string{`<t xml:space="preserve">Ime &amp; prezime</t>`, `<c r="B2" s="2"><v>12.5</v></c>`, `<c r="C2" s="3"><f>B2*2</f><v>25</v></c>`, `<col min="1" max="1" width="20.00"`} {
		if !strings.Contains(s1, zelim) {
			t.Errorf("list 1 nema %s", zelim)
		}
	}
	if Adresa(27, 9) != "AB10" || Stupac(0) != "A" || Stupac(25) != "Z" || Stupac(26) != "AA" {
		t.Error("adrese stupaca")
	}
}

// Graf je pravi Excelov dio knjige: chart u svom dijelu, sidren na list
// kroz crtež, s formulom koja upućuje na podatke i upisanim vrijednostima;
// rupa (NaN) se ne upisuje. List podataka može biti skriven, a list s
// grafovima može zamrznuti zaglavlje.
func TestGrafUKnjizi(t *testing.T) {
	k := &Knjiga{}
	g := k.NoviList("Grafovi")
	g.Zamrzni = [2]int{3, 0}
	g.Grafovi = []Graf{{Naslov: "Batina", OdRetka: 3, DoStupca: 9, DoRetka: 23, XMin: 1, XMax: 3, YMin: 0, YMax: 100, YKorak: 20,
		Nizovi: []NizGrafa{
			{Naziv: "izmjereno", X: []float64{1, 2, 3}, Y: []float64{10, math.NaN(), 30}, XRef: "'Podaci grafova'!$A$2:$A$4", YRef: "'Podaci grafova'!$B$2:$B$4"},
			{Naziv: "pripremna", X: []float64{1, 3}, Y: []float64{80, 80}, Boja: "#f1c232", Crtkano: true, BezLegende: true},
		}}}
	p := k.NoviList("Podaci grafova")
	p.Skriven = true
	p.Dodaj(T("x"))
	var buf bytes.Buffer
	if err := k.Zapisi(&buf); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	d := map[string]string{}
	for _, f := range z.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		d[f.Name] = string(b)
	}
	c := d["xl/charts/chart1.xml"]
	for _, zelim := range []string{"<c:scatterChart>", "<a:t>Batina</a:t>", "<c:f>&#39;Podaci grafova&#39;!$A$2:$A$4</c:f>",
		`<c:pt idx="2"><c:v>30</c:v></c:pt>`, "<c:numLit>", `<a:srgbClr val="F1C232"/>`, `<a:prstDash val="dash"/>`,
		`<c:legendEntry><c:idx val="1"/><c:delete val="1"/></c:legendEntry>`, `<c:max val="100"/><c:min val="0"/>`, `<c:dispBlanksAs val="gap"/>`} {
		if !strings.Contains(c, zelim) && !strings.Contains(c, strings.ReplaceAll(zelim, "&#39;", "'")) {
			t.Errorf("graf nema %s", zelim)
		}
	}
	prvi, _, _ := strings.Cut(c, "</c:ser>")
	if _, y, _ := strings.Cut(prvi, "<c:yVal>"); strings.Contains(y, `<c:pt idx="1">`) {
		t.Errorf("rupa (NaN) ne smije biti upisana kao točka")
	}
	if !strings.Contains(d["xl/drawings/drawing1.xml"], `r:id="rIdG1"`) || !strings.Contains(d["xl/drawings/_rels/drawing1.xml.rels"], "../charts/chart1.xml") {
		t.Errorf("crtež ne upućuje na graf: %s", d["xl/drawings/_rels/drawing1.xml.rels"])
	}
	if !strings.Contains(d["[Content_Types].xml"], `/xl/charts/chart1.xml`) {
		t.Errorf("vrsta dijela grafa nije prijavljena")
	}
	if !strings.Contains(d["xl/workbook.xml"], `name="Podaci grafova" sheetId="2" state="hidden"`) {
		t.Errorf("list podataka nije skriven: %s", d["xl/workbook.xml"])
	}
	if !strings.Contains(d["xl/worksheets/sheet1.xml"], `ySplit="3" topLeftCell="A4" activePane="bottomLeft" state="frozen"`) ||
		!strings.Contains(d["xl/worksheets/sheet1.xml"], `<drawing r:id="rIdD"/>`) {
		t.Errorf("list grafova: %s", d["xl/worksheets/sheet1.xml"])
	}
	if ExcelDatum(2026, 1, 1, 0, 0) != 46023 || ExcelDatum(2026, 9, 27, 12, 0) != 46292.5 || ExcelDatum(1900, 3, 1, 0, 0) != 61 {
		t.Errorf("Excelov datum: %v %v %v", ExcelDatum(2026, 1, 1, 0, 0), ExcelDatum(2026, 9, 27, 12, 0), ExcelDatum(1900, 3, 1, 0, 0))
	}
}

func TestSkriveniRedak(t *testing.T) {
	l := &List{Naziv: "P"}
	l.Dodaj(T("cm", Tablica))
	l.Dodaj(T("model", Tablica))
	l.SakrijRedak(l.Redak() - 1)
	l.Dodaj(T("dalje", Tablica))
	x := l.xml(false)
	for _, s := range []string{`outlineLevelRow="1"`, `<row r="2" hidden="1" outlineLevel="1">`, `<row r="3" collapsed="1">`, `<row r="1">`} {
		if !strings.Contains(x, s) {
			t.Errorf("nema %s", s)
		}
	}
}

// Oznaka modela prognoze ima svoj stil, s brojem i malim slovom uz njega;
// sve ostalo je obična ćelija termina. Broj stilova u zaglavlju mora biti
// stvarni broj stilova, inače Excel datoteku popravlja.
func TestStilOznake(t *testing.T) {
	for oznaka, want := range map[string]int{"s": TablicaPodRubS, "d": TablicaPodRubD, "ds": TablicaPodRubDS, "p": TablicaPodRubP, "": TablicaPodRub, "x": TablicaPodRub} {
		if got := StilOznake(oznaka); got != want || SOznakom(got) != (oznaka != "" && oznaka != "x") {
			t.Errorf("%q: stil %d, želim %d", oznaka, got, want)
		}
	}
	if UTerminu(TablicaPodRubDS) != TablicaPodRubDS || UTerminu(TablicaPod) != TablicaPodRub {
		t.Error("prvi redak termina mora zadržati oznaku, a ostalo dobiti crtu termina")
	}
	xfs := stilovi[strings.Index(stilovi, "<cellXfs"):strings.Index(stilovi, "</cellXfs>")]
	if n := strings.Count(xfs, "<xf "); !strings.Contains(xfs, fmt.Sprintf(`count="%d"`, n)) || n != ZaglavljePodrucja+1 {
		t.Errorf("stilova %d, a zaglavlje kaže %s", n, xfs[:24])
	}
	fmts := stilovi[strings.Index(stilovi, "<numFmts"):strings.Index(stilovi, "</numFmts>")]
	if n := strings.Count(fmts, "<numFmt "); !strings.Contains(fmts, fmt.Sprintf(`count="%d"`, n)) {
		t.Errorf("oblika broja %d, a zaglavlje kaže %s", n, fmts[:20])
	}
	for _, dio := range [][2]string{{"fonts", "<font>"}, {"fills", "<fill>"}, {"borders", "<border>"}} {
		x := stilovi[strings.Index(stilovi, "<"+dio[0]):strings.Index(stilovi, "</"+dio[0]+">")]
		if n := strings.Count(x, dio[1]); !strings.Contains(x, fmt.Sprintf(`count="%d"`, n)) {
			t.Errorf("%s: upisano ih je %d, a zaglavlje kaže %s", dio[0], n, x[:20])
		}
	}
}

// List koji mora stati na jednu stranicu to kaže i za visinu; ostali samo za
// širinu.
func TestNaStranicu(t *testing.T) {
	for _, x := range []struct {
		l    List
		zeli string
	}{
		{List{Vodoravno: true, NaStranicu: true}, `orientation="landscape" fitToWidth="1" fitToHeight="1"/>`},
		{List{Vodoravno: true}, `orientation="landscape" fitToWidth="1" fitToHeight="0"/>`},
		{List{Vodoravno: true, A3: true}, `<pageSetup paperSize="8" orientation="landscape" fitToWidth="1" fitToHeight="0"/>`},
		{List{Uspravno: true}, `<pageSetup paperSize="9" orientation="portrait" fitToWidth="1" fitToHeight="0"/>`},
		{List{NaStranicu: true}, `orientation="portrait"/>`},
	} {
		if got := x.l.xml(false); !strings.Contains(got, x.zeli) {
			t.Errorf("%+v: nema %s", x.l, x.zeli)
		}
	}
}

// Uz prilagođavanje stranici Excel ručne prijelome ne gleda, pa list koji ih
// ima smije imati samo postotak. Prijelomi po shemi stoje iza podnožja.
func TestPrijelomiStupaca(t *testing.T) {
	l := List{Vodoravno: true, NaStranicu: true, A3: true, Postotak: 82, Podnozje: "&P"}
	l.PrelomiIspred(4, 9)
	x := l.xml(true)
	for _, zeli := range []string{
		`<pageSetup paperSize="8" orientation="landscape" scale="82"/><headerFooter>`,
		`</headerFooter><colBreaks count="2" manualBreakCount="2"><brk id="4" max="1048575" man="1"/><brk id="9" max="1048575" man="1"/></colBreaks><drawing `,
	} {
		if !strings.Contains(x, zeli) {
			t.Errorf("nema %s", zeli)
		}
	}
	if strings.Contains(x, "fitTo") {
		t.Error("list s prijelomima prilagođava se stranici")
	}
	if x := (&List{Vodoravno: true}).xml(false); strings.Contains(x, "colBreaks") {
		t.Error("list bez prijeloma ima popis prijeloma")
	}
}

// Nevidljivi kontrolni znakovi (npr. U+000B iz Worda), nedopušteni XML 1.0
// znakovi i neispravan UTF-8 ne smiju pokvariti nijedan XML dio knjige;
// tabulator, novi red i povratak ostaju kakvi jesu, a ispravan tekst se
// ne mijenja.
func TestXMLNedopusteniZnakovi(t *testing.T) {
	prljav := "A\x00B\x0bC\x0cD\x1fE\uFFFEF\uFFFFG"
	losUTF8 := string([]byte{'X', 0xff, 0x80, 'Y'})

	k := &Knjiga{}
	l := k.NoviList("List\x0b" + losUTF8)
	l.PonoviRetke(0, 0)
	l.Podnozje = "Podnožje\x0b" + losUTF8
	l.Dodaj(
		T(prljav, Tablica),
		T("tab\tred\npov\rčćžšđ & < > \" '", Tablica),
		T(losUTF8, Tablica),
		F("SUM(A1)\x0b", 1, Broj2),
		FT(`"x"`+"\x0b", "rez\x0b"+losUTF8, Tablica),
	)
	l.Grafovi = []Graf{{
		Naslov:  "Naslov\x0b" + losUTF8,
		XFormat: "d.m.\x0b",
		YNaslov: "Os Y\x0b" + losUTF8,
		Nizovi: []NizGrafa{{
			Naziv: "Niz\x0b" + losUTF8,
			X:     []float64{1},
			Y:     []float64{2},
			XRef:  "'L'\x0b!$A$1",
			YRef:  "'L'\x0b!$B$1",
			Boja:  "12\x0b456",
		}},
	}}

	var buf bytes.Buffer
	if err := k.Zapisi(&buf); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	dijelovi := map[string]string{}
	for _, f := range z.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !utf8.Valid(b) {
			t.Errorf("%s sadrži neispravan UTF-8", f.Name)
		}
		dec := xml.NewDecoder(bytes.NewReader(b))
		dec.Strict = true
		for {
			_, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Errorf("%s nije valjan XML: %v", f.Name, err)
				break
			}
		}
		dijelovi[f.Name] = string(b)
	}

	s1 := dijelovi["xl/worksheets/sheet1.xml"]
	if !strings.Contains(s1, `<t xml:space="preserve">A B C D E F G</t>`) {
		t.Errorf("nedopušteni znakovi nisu zamijenjeni razmakom: %s", s1)
	}
	if !strings.Contains(s1, "<t xml:space=\"preserve\">tab\tred\npov\rčćžšđ &amp; &lt; &gt; &quot; '</t>") {
		t.Errorf("tabulator, novi red, povratak ili valjani znakovi su promijenjeni: %s", s1)
	}
	if !strings.Contains(dijelovi["xl/charts/chart1.xml"], `<a:srgbClr val="1F4E9A"/>`) {
		t.Errorf("nevaljana boja nije zamijenjena zadanom: %s", dijelovi["xl/charts/chart1.xml"])
	}
	// Provjera da je esc nepromijenjen za uobičajen tekst bez loših znakova.
	if got := esc("Običan tekst\t\n\rčćžšđ & < > \" ' € 😀"); got != "Običan tekst\t\n\rčćžšđ &amp; &lt; &gt; &quot; ' € 😀" {
		t.Errorf("esc promijenio ispravan tekst: %q", got)
	}
}
