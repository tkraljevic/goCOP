package pdfw

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Dokument s hrvatskim znakovima i slikom mora biti valjan PDF; kad je
// pdftotext pri ruci, tekst se mora vratiti sa svim dijakriticima.
func TestPDFSHrvatskimZnakovimaISlikom(t *testing.T) {
	d := Novi("Rješenje o uspostavi", "goCOP")
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for x := 0; x < 8; x++ {
		img.Set(x, x, color.RGBA{0, 0, 255, 255})
	}
	var p bytes.Buffer
	_ = png.Encode(&p, img)
	if err := d.SlikaPNG(p.Bytes(), d.Lijevo, d.Y, 24, 24); err != nil {
		t.Fatal(err)
	}
	d.Razmak(30)
	d.Odlomak("RJEŠENJE o uspostavi izvanredne obrane od poplava", 14, true, Sredina)
	d.Odlomak("Na temelju Zakona o vodama, članak 130., a vezano na visinu vodostaja r. Dunav na mjerodavnom vodomjeru Batina, na kojem je zabilježen vodostaj od 652 cm u 12:00 sati, s tendencijom daljnjeg porasta, donosim", 10, false, Lijevo)
	d.Odlomak("Đurđevac, Čačinci, Ćuprija – 25 m³/s · „navodnici“", 10, false, Lijevo)
	for i := 0; i < 80; i++ {
		d.Odlomak("Redak koji gura na drugu stranicu.", 10, false, Lijevo)
	}
	b := d.Bajtovi()
	if !bytes.HasPrefix(b, []byte("%PDF-1.4")) || !bytes.Contains(b, []byte("/Count 2")) || !bytes.HasSuffix(bytes.TrimSpace(b), []byte("%%EOF")) {
		t.Fatalf("PDF nije sastavljen kako treba:\n%.300s", b)
	}
	// xref: svaki pomak mora pokazivati na "N 0 obj"
	i := bytes.LastIndex(b, []byte("xref\n"))
	for n, redak := range strings.Split(string(b[i:]), "\n")[2:] {
		if !strings.HasSuffix(redak, " n ") {
			break
		}
		var off int
		if _, err := fmtSscanf(redak, &off); err != nil {
			t.Fatalf("xref redak %q", redak)
		}
		if !bytes.HasPrefix(b[off:], []byte(fmtInt(n+1)+" 0 obj")) {
			t.Errorf("pomak objekta %d pokazuje na %q", n+1, b[off:off+12])
		}
	}
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext nije dostupan, tekst se ne provjerava")
	}
	put := filepath.Join(t.TempDir(), "proba.pdf")
	_ = os.WriteFile(put, b, 0o644)
	out, err := exec.Command("pdftotext", put, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, zeli := range []string{"RJEŠENJE", "članak", "Đurđevac", "Čačinci", "Ćuprija", "652 cm", "m³/s", "„navodnici“"} {
		if !strings.Contains(string(out), zeli) {
			t.Errorf("u tekstu PDF-a nema %q:\n%s", zeli, out)
		}
	}
}

func fmtSscanf(redak string, off *int) (int, error) {
	n := 0
	for _, c := range redak[:10] {
		n = n*10 + int(c-'0')
	}
	*off = n
	return 1, nil
}

func fmtInt(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

// Isti sadržaj daje isti PDF bajt za bajt, bez obzira na to što je program
// prije toga crtao: po tome se prepozna da je potpisan baš taj dokument
func TestIstiSadrzajIstiPDF(t *testing.T) {
	napravi := func() []byte {
		d := Novi("Akt", "goCOP")
		d.Predmet = "goCOP akt 1"
		d.Odlomak("Obavijest o uspostavi pripremnog stanja — Čađavica, Đurđenovac", 10, true, Lijevo)
		return d.Bajtovi()
	}
	a := napravi()
	// drugi dokument s drugim znakovima između
	d := Novi("Drugo", "goCOP")
	d.Odlomak("ÆØÅ ž ž ž 12345 !?", 10, false, Lijevo)
	_ = d.Bajtovi()
	b := napravi()
	if !bytes.Equal(a, b) {
		t.Error("isti sadržaj dao je različit PDF")
	}
	if got := svojstvo(t, a, "/Subject"); got != "goCOP akt 1" {
		t.Errorf("predmet u metapodacima: %q", got)
	}
}

// Naslov, autor i predmet s hrvatskim slovima čitaju se natrag isti. Prije
// su slova izvan ASCII-ja postajala upitnici, pa je u svojstvima PDF-a
// stajalo „Rje?enje o uspostavi”.
func TestSvojstvaPDFaSHrvatskimSlovima(t *testing.T) {
	d := Novi("Rješenje o uspostavi — Đurđevac (B.16)", "Čačinci, Ćuprija \\ Žmini")
	d.Predmet = "Dnevnik COP-a: Šećerana"
	d.Odlomak("Tekst.", 10, false, Lijevo)
	b := d.Bajtovi()
	for kljuc, zeli := range map[string]string{
		"/Title":   "Rješenje o uspostavi — Đurđevac (B.16)",
		"/Author":  "Čačinci, Ćuprija \\ Žmini",
		"/Subject": "Dnevnik COP-a: Šećerana",
	} {
		if got := svojstvo(t, b, kljuc); got != zeli {
			t.Errorf("%s: %q, očekivano %q", kljuc, got, zeli)
		}
	}
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		t.Skip("pdfinfo nije dostupan, svojstva ne čita drugi program")
	}
	put := filepath.Join(t.TempDir(), "svojstva.pdf")
	_ = os.WriteFile(put, b, 0o644)
	out, err := exec.Command("pdfinfo", put).Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, zeli := range []string{"Rješenje o uspostavi — Đurđevac (B.16)", "Čačinci, Ćuprija", "Dnevnik COP-a: Šećerana"} {
		if !strings.Contains(string(out), zeli) {
			t.Errorf("pdfinfo ne vidi %q:\n%s", zeli, out)
		}
	}
}

// svojstvo čita jedno svojstvo iz rječnika /Info na koji pokazuje trailer
func svojstvo(t *testing.T, pdf []byte, kljuc string) string {
	t.Helper()
	m := reInfo.FindAllSubmatch(pdf, -1)
	if len(m) == 0 {
		t.Fatal("PDF nema /Info")
	}
	n, _ := strconv.Atoi(string(m[len(m)-1][1]))
	info, err := objekt(pdf, n)
	if err != nil {
		t.Fatal(err)
	}
	return tekstIzRjecnika(info, kljuc)
}

// Sken poslan kao JPEG ili PNG postaje PDF od jedne stranice
func TestPDFIzSlike(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 60, 85))
	for x := 0; x < 60; x++ {
		img.Set(x, 40, color.RGBA{0, 0, 0, 255})
	}
	var j, p bytes.Buffer
	if err := jpeg.Encode(&j, img, nil); err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(&p, img)
	for _, c := range []struct {
		ime   string
		slika []byte
		znak  string
	}{{"jpeg", j.Bytes(), "/DCTDecode"}, {"png", p.Bytes(), "/FlateDecode"}} {
		pdf, err := PDFIzSlike(c.slika, "Sken")
		if err != nil {
			t.Fatalf("%s: %v", c.ime, err)
		}
		if !bytes.HasPrefix(pdf, []byte("%PDF")) || !bytes.Contains(pdf, []byte(c.znak)) || !bytes.Contains(pdf, []byte("/Count 1")) {
			t.Errorf("%s: PDF nije sastavljen kako treba", c.ime)
		}
	}
	if _, err := PDFIzSlike([]byte("nije slika"), "x"); err == nil {
		t.Error("tekst nije slika")
	}
}

// Razmak nulte širine iz zalijepljenog teksta ne smije završiti kao upitnik
// niti utjecati na širinu retka.
func TestNevidljiviZnakoviSePreskacu(t *testing.T) {
	if SirinaTeksta("\u200bRedovitim", 10, false) != SirinaTeksta("Redovitim", 10, false) {
		t.Error("razmak nulte širine mijenja širinu teksta")
	}
	d := Novi("proba", "proba")
	d.Tekst(50, 50, 10, false, "\u200bRedovitim\ufeff")
	if d.koristeno[0]['\u200b'] || d.koristeno[0]['\ufeff'] || d.koristeno[0]['?'] {
		t.Error("nevidljivi znak je ušao u dokument")
	}
}

// Poluprozirni PNG na bijeloj podlozi ne smije potamnjeti: RGBA() već vraća
// boju pomnoženu s prozirnošću, pa poluprozirna bijela točka ostaje bijela,
// potpuno prozirna postaje bijela, a potpuno puna ostaje ista.
func TestStopiProzirnost(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 128})
	img.SetNRGBA(1, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
	img.SetNRGBA(2, 0, color.NRGBA{R: 40, G: 120, B: 210, A: 255})
	var p bytes.Buffer
	if err := png.Encode(&p, img); err != nil {
		t.Fatal(err)
	}
	d := Novi("proba", "proba")
	if err := d.SlikaPNG(p.Bytes(), d.Lijevo, d.Y, 12, 4); err != nil {
		t.Fatal(err)
	}
	want := []byte{
		255, 255, 255, // bijela s pola prozirnosti ostaje bijela
		255, 255, 255, // potpuno prozirna postaje bijela
		40, 120, 210, // potpuno puna ostaje ista
	}
	if !bytes.Equal(d.slike[0].rgb, want) {
		t.Errorf("stopljene točke %v, želim %v", d.slike[0].rgb, want)
	}
}
