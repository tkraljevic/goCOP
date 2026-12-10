package web

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/pdfw"
)

// slikaNaStranici je jedna slika kako je položena na stranicu PDF-a: širina,
// visina, lijevi rub i donji rub (od dna stranice)
type slikaNaStranici struct{ stranica, w, h, x, dno float64 }

// slikePoStranicama čita iz PDF-a gdje je koja slika nacrtana. Sadržaj
// stranica nije sažet, a stranice su zadnji tokovi u datoteci.
func slikePoStranicama(t *testing.T, d *pdfw.Doc) []slikaNaStranici {
	t.Helper()
	tokovi := regexp.MustCompile(`(?s)<< /Length \d+ >>\nstream\n(.*?)\nendstream`).FindAllSubmatch(d.Bajtovi(), -1)
	if len(tokovi) < d.Stranica() {
		t.Fatalf("PDF ima %d tokova, a %d stranica", len(tokovi), d.Stranica())
	}
	var van []slikaNaStranici
	for i, tok := range tokovi[len(tokovi)-d.Stranica():] {
		for _, m := range regexp.MustCompile(`q ([\d.]+) 0 0 ([\d.]+) ([\d.]+) ([\d.]+) cm /Im\d+ Do Q`).FindAllSubmatch(tok[1], -1) {
			var b [4]float64
			for j := range b {
				b[j], _ = strconv.ParseFloat(string(m[j+1]), 64) // regex propušta samo znamenke i točku
			}
			van = append(van, slikaNaStranici{float64(i + 1), b[0], b[1], b[2], b[3]})
		}
	}
	return van
}

// Prilozi iza vodočuvarskog lista: zadatak bez priloga ne otvara stranicu;
// zadatak s kartom obuhvata i fotografijama dobiva svoju stranicu, kartu
// preko cijele širine i svaku fotografiju s opisom na istoj stranici, unutar
// rubova. Uspravna fotografija smije zauzeti najviše pola visine i stoji u
// sredini. Fotografija bez mjera ili bez bajtova se preskače. Sve je izmišljeno.
func TestPriloziIzaVodocuvarskogLista(t *testing.T) {
	jpg := func(w, h int) []byte {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	var karta bytes.Buffer
	if err := png.Encode(&karta, image.NewRGBA(image.Rect(0, 0, sirinaKarte, visinaKarte))); err != nil {
		t.Fatal(err)
	}
	snimljeno := time.Date(2026, 4, 2, 9, 30, 0, 0, models.Zagreb)
	l := &models.VodocuvarskiList{
		Zadaci: []models.ZadatakNaListu{
			{ID: "z1", Tekst: "Pregled bez priloga"},
			{ID: "z2", Tekst: "Obilazak nasipa Primjerica od ustave do mosta", Od: "08:00", Do: "10:30", Udaljenost: 4.5, ImaObuhvat: true},
			{ID: "z3", Tekst: "Pregled ustave Probna"},
		},
		Prilozi: []models.PrilogLista{
			{ID: "p1", ZadatakID: "z2", Sirina: 400, Visina: 300, Snimljeno: &snimljeno, Uredjaj: "Primjerfon 1", Naziv: "IMG_0001.jpg", Otisak: "ab12", IzvornoBajtova: 2048},
			{ID: "p2", ZadatakID: "z2", Sirina: 300, Visina: 600},
			{ID: "p3", ZadatakID: "z2", Sirina: 400, Visina: 300},
			{ID: "p4", ZadatakID: "z3", Sirina: 0, Visina: 300},
			{ID: "p5", ZadatakID: "z3", Sirina: 400, Visina: 300},
		},
	}
	novi := func() *pdfw.Doc {
		d := pdfw.Novi("Probni list", "goCOP")
		d.SviZnakovi()
		return d
	}
	blizu := func(a, b float64) bool { return math.Abs(a-b) < 0.02 }
	tekst := func(d *pdfw.Doc) (string, bool) {
		if _, err := exec.LookPath("pdftotext"); err != nil {
			t.Log("pdftotext nije dostupan; tekst priloga se ne provjerava")
			return "", false
		}
		return pdfTekst(t, d.Bajtovi()), true
	}

	// bez karata i bez fotografija nema ni stranice priloga
	d := novi()
	y := d.Y
	nacrtajPriloge(d, &models.VodocuvarskiList{Zadaci: l.Zadaci}, PrilogListaPDF{})
	if d.Stranica() != 1 || d.Y != y || len(slikePoStranicama(t, d)) != 0 {
		t.Errorf("bez priloga: stranica %d, kursor %v → %v", d.Stranica(), y, d.Y)
	}

	// karta i tri fotografije uz z2 (p1 položena, p2 uspravna, p3 položena);
	// uz z3 fotografija bez širine i fotografija bez bajtova
	d = novi()
	nacrtajPriloge(d, l, PrilogListaPDF{Karte: map[string][]byte{"z2": karta.Bytes()}, Zasluge: "© izmišljeni kartograf",
		Slike: map[string][]byte{"p1": jpg(400, 300), "p2": jpg(300, 600), "p3": jpg(400, 300), "p4": jpg(400, 300)}})
	if d.Stranica() != 6 {
		t.Errorf("stranica %d, želi 6: prazna prva, karta, tri fotografije i naslov uz z3", d.Stranica())
	}
	w, pola := d.Sirina(), (d.H-d.Gore-d.Dolje)/2
	slike := slikePoStranicama(t, d)
	zeli := []slikaNaStranici{
		{stranica: 2, w: w, h: w * float64(visinaKarte) / float64(sirinaKarte), x: d.Lijevo},
		{stranica: 3, w: w, h: w * 300 / 400, x: d.Lijevo},
		{stranica: 4, w: pola / 2, h: pola, x: d.Lijevo + (w-pola/2)/2},
		{stranica: 5, w: w, h: w * 300 / 400, x: d.Lijevo},
	}
	if len(slike) != len(zeli) {
		t.Fatalf("slika u PDF-u %d, želi %d: %+v", len(slike), len(zeli), slike)
	}
	for i, s := range slike {
		z := zeli[i]
		if s.stranica != z.stranica || !blizu(s.w, z.w) || !blizu(s.h, z.h) || !blizu(s.x, z.x) {
			t.Errorf("slika %d: %+v, želi stranicu %v, %.2f × %.2f od %.2f", i+1, s, z.stranica, z.w, z.h, z.x)
		}
		if s.dno < d.Dolje || s.dno+s.h > d.H-d.Gore {
			t.Errorf("slika %d izlazi iz rubova stranice: dno %.2f, visina %.2f", i+1, s.dno, s.h)
		}
	}
	if x, ima := tekst(d); ima {
		redom := []string{
			"Prilozi uz zadatak Obilazak nasipa Primjerica od ustave do mosta 08:00–10:30, 4.5 km, obuhvat ucrtan na karti",
			"Obuhvat obilaska, ucrtan u ranijoj evidenciji", "© izmišljeni kartograf. Ucrtano rukom u ranijoj evidenciji; nije zapis kretanja.",
			"Fotografija 1 od 3 Snimljeno 2.4.2026. u 09:30:00 · uređaj Primjerfon 1 Izvorna datoteka IMG_0001.jpg, 2 KB, SHA-256 ab12",
			"Fotografija 2 od 3 Fotoaparat uz sliku nije zapisao vrijeme, položaj ni uređaj.",
			"Fotografija 3 od 3 Fotoaparat uz sliku nije zapisao vrijeme, položaj ni uređaj.",
			"Prilozi uz zadatak Pregled ustave Probna",
		}
		prije := -1
		for _, r := range redom {
			i := strings.Index(x, r)
			if i < 0 || i < prije {
				t.Errorf("tekst priloga nema %q ili nije tim redom\n%s", r, x)
			}
			prije = i
		}
		if strings.Contains(x, "Pregled bez priloga") || strings.Contains(x, "od 2") {
			t.Errorf("u prilozima je zadatak bez priloga ili preskočena fotografija\n%s", x)
		}
	}

	// karta koja se ne da pročitati i datoteka koja nije JPEG: naslovi ostaju,
	// slike nema; bez zasluga nema ni retka o karti, a zadatak bez vremena i
	// kilometara nema retka o obilasku
	d = novi()
	nacrtajPriloge(d, &models.VodocuvarskiList{
		Zadaci:  []models.ZadatakNaListu{{ID: "z9", Tekst: "Pregled čuvarnice"}},
		Prilozi: []models.PrilogLista{{ID: "p9", ZadatakID: "z9", Sirina: 400, Visina: 300}},
	}, PrilogListaPDF{Karte: map[string][]byte{"z9": []byte("nije slika")}, Slike: map[string][]byte{"p9": []byte("nije slika")}})
	if d.Stranica() != 2 || len(slikePoStranicama(t, d)) != 0 {
		t.Errorf("nečitljivi prilozi: stranica %d, slika %d", d.Stranica(), len(slikePoStranicama(t, d)))
	}
	if x, ima := tekst(d); ima && (x != "Prilozi uz zadatak Pregled čuvarnice Obuhvat obilaska, ucrtan u ranijoj evidenciji Fotografija 1 od 1 Fotoaparat uz sliku nije zapisao vrijeme, položaj ni uređaj.") {
		t.Errorf("nečitljivi prilozi: %q", x)
	}
}
