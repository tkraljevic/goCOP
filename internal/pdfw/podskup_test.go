package pdfw

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

const hrvatskaSlova = "AaBbCcČčĆćDdDŽdžĐđEeFfGgHhIiJjKkLlLJljMmNnNJnjOoPpRrSsŠšTtUuVvZzŽž0123456789.,:;–—-„”“()/%°?!"

func procitajFont(t *testing.T, ttf []byte) *sfnt.Font {
	t.Helper()
	f, err := sfnt.Parse(ttf)
	if err != nil {
		t.Fatalf("font se ne da pročitati: %v", err)
	}
	return f
}

func glifZa(t *testing.T, f *sfnt.Font, r rune) sfnt.GlyphIndex {
	t.Helper()
	var buf sfnt.Buffer
	g, err := f.GlyphIndex(&buf, r)
	if err != nil || g == 0 {
		t.Fatalf("nema glifa za %q: %v", r, err)
	}
	return g
}

func sirinaGlifa(t *testing.T, f *sfnt.Font, g sfnt.GlyphIndex) fixed.Int26_6 {
	t.Helper()
	var buf sfnt.Buffer
	w, err := f.GlyphAdvance(&buf, g, fixed.I(1000), font.HintingNone)
	if err != nil {
		t.Fatalf("širina glifa %d: %v", g, err)
	}
	return w
}

// obrisi učita oblik glifa kao niz segmenata, da se usporede dva fonta
func obrisi(t *testing.T, f *sfnt.Font, g sfnt.GlyphIndex) sfnt.Segments {
	t.Helper()
	var buf sfnt.Buffer
	s, err := f.LoadGlyph(&buf, g, fixed.I(1000), nil)
	if err != nil {
		t.Fatalf("glif %d: %v", g, err)
	}
	return append(sfnt.Segments(nil), s...)
}

// fontoviIzPDF raspakira sve ugrađene fontove i provjeri da se Length1
// slaže s raspakiranom duljinom
func fontoviIzPDF(t *testing.T, pdf []byte) [][]byte {
	t.Helper()
	re := regexp.MustCompile(`/Length (\d+) /Length1 (\d+) /Filter /FlateDecode >>\nstream\n`)
	var fontovi [][]byte
	for _, m := range re.FindAllSubmatchIndex(pdf, -1) {
		duz, err1 := strconv.Atoi(string(pdf[m[2]:m[3]]))
		duz1, err2 := strconv.Atoi(string(pdf[m[4]:m[5]]))
		if err1 != nil || err2 != nil {
			t.Fatal("kriva duljina fonta")
		}
		zr, err := zlib.NewReader(bytes.NewReader(pdf[m[1] : m[1]+duz]))
		if err != nil {
			t.Fatal(err)
		}
		ttf, err := io.ReadAll(zr)
		if err != nil {
			t.Fatal(err)
		}
		if len(ttf) != duz1 {
			t.Errorf("Length1 %d, raspakirano %d", duz1, len(ttf))
		}
		fontovi = append(fontovi, ttf)
	}
	return fontovi
}

// Glifovi iz podskupa crtaju se isto kao u cijelom fontu, s istom širinom;
// ostali su prazni
func TestPodskupCrtaIstaSlova(t *testing.T) {
	for _, izvor := range []struct {
		ime string
		ttf []byte
	}{{"regular", goregular.TTF}, {"bold", gobold.TTF}} {
		t.Run(izvor.ime, func(t *testing.T) {
			cijeli := procitajFont(t, izvor.ttf)
			var glifovi []uint16
			for _, r := range hrvatskaSlova {
				glifovi = append(glifovi, uint16(glifZa(t, cijeli, r)))
			}
			mali, err := podskupFonta(izvor.ttf, glifovi)
			if err != nil {
				t.Fatal(err)
			}
			if len(mali) > len(izvor.ttf)/3 {
				t.Errorf("podskup %d B, cijeli %d B: premalo uštede", len(mali), len(izvor.ttf))
			}
			pod := procitajFont(t, mali)
			if pod.NumGlyphs() != cijeli.NumGlyphs() {
				t.Fatalf("broj glifova %d, treba %d (brojevi se ne smiju mijenjati)", pod.NumGlyphs(), cijeli.NumGlyphs())
			}
			for _, g := range glifovi {
				a, b := obrisi(t, cijeli, sfnt.GlyphIndex(g)), obrisi(t, pod, sfnt.GlyphIndex(g))
				if len(a) == 0 || !slices.Equal(a, b) {
					t.Fatalf("glif %d se crta drukčije u podskupu", g)
				}
				if sirinaGlifa(t, cijeli, sfnt.GlyphIndex(g)) != sirinaGlifa(t, pod, sfnt.GlyphIndex(g)) {
					t.Errorf("glif %d: druga širina u podskupu", g)
				}
			}
			if len(obrisi(t, pod, glifZa(t, cijeli, 'Q'))) != 0 {
				t.Error("Q nije u dokumentu, a ostao je u podskupu")
			}
		})
	}
}

// Font u podskupu ima ispravne zbrojeve tablica i cijele datoteke, da ga
// stroži čitači (Acrobat, pisači) ne odbiju
func TestPodskupZbrojevi(t *testing.T) {
	mali, err := podskupFonta(goregular.TTF, []uint16{36, 37})
	if err != nil {
		t.Fatal(err)
	}
	if zbroj(mali) != 0xB1B0AFBA {
		t.Errorf("zbroj datoteke %08x, treba B1B0AFBA", zbroj(mali))
	}
	for i := range int(be.Uint16(mali[4:])) {
		z := mali[12+16*i:]
		oznaka := string(z[:4])
		poc, duz := be.Uint32(z[8:]), be.Uint32(z[12:])
		if poc%4 != 0 {
			t.Errorf("%s nije poravnata na 4 bajta", oznaka)
		}
		t2 := slices.Clone(mali[poc : poc+duz])
		if oznaka == "head" {
			be.PutUint32(t2[8:], 0)
		}
		if zbroj(t2) != be.Uint32(z[4:]) {
			t.Errorf("%s: kriv zbroj tablice", oznaka)
		}
	}
}

// Pokvaren font ne ruši pisanje dokumenta: javlja grešku
func TestPodskupPokvarenFont(t *testing.T) {
	for _, ttf := range [][]byte{nil, goregular.TTF[:100], append([]byte{0, 1, 0, 0, 0, 1}, make([]byte, 30)...)} {
		if _, err := podskupFonta(ttf, []uint16{1}); err == nil {
			t.Errorf("pokvaren font (%d B) prošao bez greške", len(ttf))
		}
	}
}

// Akt na jednoj stranici s oba reza ima nekoliko desetaka kB, a ne ~150 kB
// koliko je imao s cijelim fontovima
func TestPDFsPodskupomJeMali(t *testing.T) {
	d := Novi("Akt", "goCOP")
	d.Odlomak("Obavijest o uspostavi pripremnog stanja obrane od poplava", 12, true, Lijevo)
	for range 20 {
		d.Odlomak("Na dionici Čađavica – Đurđenovac vodostaj je 412 cm i raste 3 cm/h. Žurno obići nasip, ćup i šaht.", 10, false, Lijevo)
	}
	pdf := d.Bajtovi()
	if len(pdf) > 60_000 {
		t.Errorf("PDF ima %d B, očekivano ispod 60 kB", len(pdf))
	}
	fontovi := fontoviIzPDF(t, pdf)
	if len(fontovi) != 2 {
		t.Fatalf("ugrađeno %d fontova, treba 2", len(fontovi))
	}
	for _, ttf := range fontovi {
		procitajFont(t, ttf)
	}
}

// Font podskupa nosi oznaku ABCDEF+ u imenu (PDF to traži za podskup), ista
// u fontu i u opisniku
func TestPodskupImeFonta(t *testing.T) {
	d := Novi("Akt", "goCOP")
	d.Odlomak("Čađavica", 10, false, Lijevo)
	pdf := string(d.Bajtovi())
	for _, ime := range []string{"GoRegular", "GoBold"} {
		re := regexp.MustCompile(`/BaseFont /([A-Z]{6})\+` + ime + ` `)
		m := re.FindAllStringSubmatch(pdf, -1)
		if len(m) != 2 || m[0][1] != m[1][1] {
			t.Errorf("%s: BaseFont s oznakom podskupa %v, treba isti dvaput", ime, m)
			continue
		}
		if !strings.Contains(pdf, "/FontName /"+m[0][1]+"+"+ime+" ") {
			t.Errorf("%s: opisnik nema isto ime", ime)
		}
	}
}

// Dokument pripremljen za pečat (SviZnakovi) nosi oblike svih latiničnih
// slova, pa ime potpisnika s ő, é ili ł u pečatu nije prazno
func TestSviZnakoviNoseOblike(t *testing.T) {
	d := Novi("Prijava", "goCOP")
	d.SviZnakovi()
	d.Odlomak("Prijava", 10, false, Lijevo)
	fontovi := fontoviIzPDF(t, d.Bajtovi())
	if len(fontovi) == 0 {
		t.Fatal("nema ugrađenog fonta")
	}
	f := procitajFont(t, fontovi[0])
	for _, r := range "ŐőÉéŁłÜüÇçŠšÆæ€°" {
		if len(obrisi(t, f, glifZa(t, f, r))) == 0 {
			t.Errorf("%q nema oblika u dokumentu za pečat", r)
		}
	}
}

// slozeni je oblik složenog glifa od zadanih dijelova; svaki dio nosi svoje
// zastavice, a bajtovi pomaka i mjerila su nule
func slozeni(dijelovi ...[2]uint16) []byte {
	g := make([]byte, 10)
	be.PutUint16(g, 0xFFFF) // broj obrisa -1: složeni glif
	for i, d := range dijelovi {
		zastavice := d[0]
		if i < len(dijelovi)-1 {
			zastavice |= dioJosDijelova
		}
		g = be.AppendUint16(g, zastavice)
		g = be.AppendUint16(g, d[1])
		g = append(g, make([]byte, duljinaDijela(zastavice))...)
	}
	return g
}

// Iz složenog glifa čitaju se svi dijelovi, kakve god duljine imali pomaci
// i mjerila; jednostavan, prazan i odrezan glif
func TestDijeloviGlifa(t *testing.T) {
	g := slozeni([2]uint16{0, 7}, [2]uint16{dioRijeci | dioMjerilo, 8}, [2]uint16{dioMjeriloXY, 9}, [2]uint16{dioRijeci | dioMatrica, 10})
	d, err := dijeloviGlifa(g)
	if err != nil || !slices.Equal(d, []int{7, 8, 9, 10}) {
		t.Errorf("dijelovi %v, %v; treba [7 8 9 10]", d, err)
	}
	if d, err := dijeloviGlifa(append([]byte{0, 1}, make([]byte, 20)...)); d != nil || err != nil {
		t.Errorf("jednostavan glif: %v, %v", d, err)
	}
	if d, err := dijeloviGlifa(nil); d != nil || err != nil {
		t.Errorf("prazan glif: %v, %v", d, err)
	}
	for _, odrezano := range []int{1, 12, 18} {
		if _, err := dijeloviGlifa(g[:len(g)-odrezano]); err == nil {
			t.Errorf("složeni glif bez zadnjih %d B prošao bez greške", odrezano)
		}
	}
}

// preslozi mijenja font kroz njegove tablice: zadani glifovi dobivaju nove
// oblike, a loca se piše u kratkom ili dugom obliku
func preslozi(t *testing.T, ttf []byte, dugaLoca bool, novi map[int][]byte) []byte {
	t.Helper()
	tablice, oznake, err := citajTablice(ttf)
	if err != nil {
		t.Fatal(err)
	}
	o, err := noviOblici(tablice)
	if err != nil {
		t.Fatal(err)
	}
	var glyf, loca []byte
	pomaci := []int{}
	for g := range o.n {
		pomaci = append(pomaci, len(glyf))
		oblik, ok := novi[g]
		if !ok {
			oblik = o.oblik(g)
		}
		glyf = append(glyf, oblik...)
		for len(glyf)%4 != 0 {
			glyf = append(glyf, 0)
		}
	}
	pomaci = append(pomaci, len(glyf))
	for _, p := range pomaci {
		if dugaLoca {
			loca = be.AppendUint32(loca, uint32(p))
		} else {
			loca = be.AppendUint16(loca, uint16(p/2))
		}
	}
	head := slices.Clone(tablice["head"])
	if dugaLoca {
		be.PutUint16(head[50:], 1)
	}
	tablice["head"], tablice["glyf"], tablice["loca"] = head, glyf, loca
	return slozi(ttf[:12], oznake, tablice)
}

// Složeni glif u podskupu povuče i svoje dijelove, i kad font ima dugu locu
func TestPodskupSlozenogGlifa(t *testing.T) {
	cijeli := procitajFont(t, goregular.TTF)
	a, kv, q, b := glifZa(t, cijeli, 'a'), glifZa(t, cijeli, 'ˇ'), glifZa(t, cijeli, 'Q'), glifZa(t, cijeli, 'b')
	for _, duga := range []bool{false, true} {
		// Q se ovdje slaže od a i kvačice, kao č u fontovima koji tako rade
		ttf := preslozi(t, goregular.TTF, duga, map[int][]byte{int(q): slozeni([2]uint16{0, uint16(a)}, [2]uint16{0, uint16(kv)})})
		mali, err := podskupFonta(ttf, []uint16{uint16(q)})
		if err != nil {
			t.Fatalf("duga loca %v: %v", duga, err)
		}
		pod := procitajFont(t, mali)
		for _, g := range []sfnt.GlyphIndex{a, kv} {
			if len(obrisi(t, pod, g)) == 0 {
				t.Errorf("duga loca %v: dio %d složenog glifa nije u podskupu", duga, g)
			}
		}
		if len(obrisi(t, pod, b)) != 0 {
			t.Errorf("duga loca %v: b nije tražen, a ostao je", duga)
		}
	}
}

// Pokvarene tablice javljaju grešku, a dokument tada nosi cijeli font pod
// imenom bez oznake podskupa
func TestPodskupPokvareneTablice(t *testing.T) {
	const q = 52
	slucajevi := map[string][]byte{
		"odrezan složeni glif": preslozi(t, goregular.TTF, false, map[int][]byte{q: slozeni([2]uint16{0, 1}, [2]uint16{0, 2})[:16]}),
	}
	tablice, oznake, err := citajTablice(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	loca := slices.Clone(tablice["loca"])
	be.PutUint16(loca[len(loca)-2:], 0xFFFF)
	tablice["loca"] = loca
	slucajevi["loca izvan glyf"] = slozi(goregular.TTF[:12], oznake, tablice)

	tablice, oznake, err = citajTablice(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	loca = slices.Clone(tablice["loca"])
	be.PutUint16(loca[2*q:], be.Uint16(loca[2*q+2:])+1)
	tablice["loca"] = loca
	slucajevi["loca ide unatrag"] = slozi(goregular.TTF[:12], oznake, tablice)

	tablice["loca"] = tablice["loca"][:10]
	slucajevi["kratka loca"] = slozi(goregular.TTF[:12], oznake, tablice)

	delete(tablice, "glyf")
	slucajevi["bez glyf"] = slozi(goregular.TTF[:12], slices.DeleteFunc(oznake, func(o string) bool { return o == "glyf" }), tablice)

	van := slices.Clone(goregular.TTF)
	be.PutUint32(van[12+8:], uint32(len(van)))
	slucajevi["tablica izvan datoteke"] = van

	for ime, ttf := range slucajevi {
		if _, err := podskupFonta(ttf, []uint16{q}); err == nil {
			t.Errorf("%s: prošlo bez greške", ime)
		}
		if f, naziv := fontZaDokument(ttf, []uint16{q}, "GoRegular"); !bytes.Equal(f, ttf) || naziv != "GoRegular" {
			t.Errorf("%s: nije vraćen cijeli font pod istim imenom (%s)", ime, naziv)
		}
	}
}
