package slike

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// Velika fotografija se smanji na 1600 px po duljoj stranici i postane JPEG
// od stotinjak KB; mala se samo prekodira; smeće se odbija.
func TestSmanjiFotografiju(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4000, 3000))
	for y := 0; y < 3000; y += 7 {
		for x := 0; x < 4000; x += 5 {
			img.Set(x, y, color.RGBA{uint8(x % 255), uint8(y % 255), 90, 255})
		}
	}
	var velika bytes.Buffer
	_ = jpeg.Encode(&velika, img, &jpeg.Options{Quality: 95})
	out, w, h, err := Smanji(velika.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if w != 1000 || h != 750 {
		t.Errorf("mjere: %dx%d", w, h)
	}
	if len(out) >= velika.Len() || len(out) > 600<<10 {
		t.Errorf("smanjena slika: %d B (ulaz %d B)", len(out), velika.Len())
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || format != "jpeg" || cfg.Width != 1000 {
		t.Errorf("izlaz: %s %dx%d %v", format, cfg.Width, cfg.Height, err)
	}
	// uspravna i mala PNG slika
	var mala bytes.Buffer
	_ = png.Encode(&mala, image.NewRGBA(image.Rect(0, 0, 300, 500)))
	if _, w, h, err := Smanji(mala.Bytes()); err != nil || w != 300 || h != 500 {
		t.Errorf("mala: %dx%d %v", w, h, err)
	}
	if _, _, _, err := Smanji([]byte("nije slika")); err == nil {
		t.Error("smeće prošlo kao slika")
	}
}

// sExif umeće APP1 s jedinom EXIF oznakom Orientation u gotov JPEG
func sExif(t *testing.T, jpg []byte, o uint16) []byte {
	t.Helper()
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1,
		0x01, 0x12, 0, 3, 0, 0, 0, 1, byte(o >> 8), byte(o), 0, 0, 0, 0, 0, 0}
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	seg := append([]byte{0xFF, 0xE1, byte((len(app1) + 2) >> 8), byte(len(app1) + 2)}, app1...)
	out := append([]byte{0xFF, 0xD8}, seg...)
	return append(out, jpg[2:]...)
}

// Telefon sliku spremi položeno s uputom da se okrene: izlaz mora biti
// uspravan, a boje na pravim mjestima.
func TestSmanjiOkreceIzExifa(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if x < 20 {
				c = color.RGBA{200, 0, 0, 255} // lijeva polovica crvena
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 95})
	if o := orijentacija(b.Bytes()); o != 1 {
		t.Fatalf("bez EXIF-a: %d", o)
	}
	ulaz := sExif(t, b.Bytes(), 6)
	if o := orijentacija(ulaz); o != 6 {
		t.Fatalf("orijentacija: %d", o)
	}
	out, w, h, err := Smanji(ulaz)
	if err != nil {
		t.Fatal(err)
	}
	if w != 20 || h != 40 {
		t.Fatalf("mjere nakon okreta: %dx%d", w, h)
	}
	dek, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	// 90° u smjeru kazaljke: crvena lijeva polovica dolazi gore
	_, gGore, _, _ := dek.At(10, 5).RGBA()
	_, gDolje, _, _ := dek.At(10, 35).RGBA()
	if gGore>>8 > 80 || gDolje>>8 < 200 {
		t.Errorf("zelena gore %d (crveno polje), dolje %d (bijelo polje)", gGore>>8, gDolje>>8)
	}
	if o := orijentacija(out); o != 1 {
		t.Errorf("izlaz još nosi orijentaciju %d", o)
	}
	// okret za 180° ne mijenja mjere
	if _, w, h, err := Smanji(sExif(t, b.Bytes(), 3)); err != nil || w != 40 || h != 20 {
		t.Errorf("180°: %dx%d %v", w, h, err)
	}
}

// sPunimExifom slaže APP1 s datumom snimanja, uređajem i GPS položajem, kako
// ga telefon zapiše
func sPunimExifom(t *testing.T, jpg []byte) []byte {
	t.Helper()
	be := func(v uint32) []byte { return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)} }
	be16 := func(v uint16) []byte { return []byte{byte(v >> 8), byte(v)} }
	stavka := func(tag, tip uint16, n uint32, v []byte) []byte {
		s := append(be16(tag), be16(tip)...)
		s = append(s, be(n)...)
		return append(s, v...)
	}
	// raspored: IFD0 (4 stavke) @8, ExifIFD (1) @8+2+4*12+4=62, GPS (4) @62+2+12+4=80, podaci iza @80+2+48+4=134
	podaci := []byte{}
	pom := func(b []byte) []byte {
		o := uint32(134 + len(podaci))
		podaci = append(podaci, b...)
		return be(o)
	}
	rac := func(br, naz uint32) []byte { return append(be(br), be(naz)...) }
	make := []byte("samsung\x00")
	model := []byte("SM-J415FN\x00")
	datum := []byte("2024:06:05 11:43:48\x00")
	lat := append(append(rac(45, 1), rac(39, 1)...), rac(4320, 100)...) // 45°39'43.2" = 45.66200
	lon := append(append(rac(18, 1), rac(46, 1)...), rac(2400, 100)...) // 18°46'24.0" = 18.77333
	ifd0 := be16(4)
	ifd0 = append(ifd0, stavka(0x010F, 2, uint32(len(make)), pom(make))...)
	ifd0 = append(ifd0, stavka(0x0110, 2, uint32(len(model)), pom(model))...)
	ifd0 = append(ifd0, stavka(0x8769, 4, 1, be(62))...)
	ifd0 = append(ifd0, stavka(0x8825, 4, 1, be(80))...)
	ifd0 = append(ifd0, be(0)...)
	exif := be16(1)
	exif = append(exif, stavka(0x9003, 2, uint32(len(datum)), pom(datum))...)
	exif = append(exif, be(0)...)
	gps := be16(4)
	gps = append(gps, stavka(0x0001, 2, 2, []byte("N\x00\x00\x00"))...)
	gps = append(gps, stavka(0x0002, 5, 3, pom(lat))...)
	gps = append(gps, stavka(0x0003, 2, 2, []byte("E\x00\x00\x00"))...)
	gps = append(gps, stavka(0x0004, 5, 3, pom(lon))...)
	gps = append(gps, be(0)...)
	tiff := append([]byte{'M', 'M', 0, 42, 0, 0, 0, 8}, ifd0...)
	tiff = append(tiff, exif...)
	tiff = append(tiff, gps...)
	if len(tiff) != 134 {
		t.Fatalf("raspored TIFF-a: %d", len(tiff))
	}
	tiff = append(tiff, podaci...)
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	seg := append([]byte{0xFF, 0xE1, byte((len(app1) + 2) >> 8), byte(len(app1) + 2)}, app1...)
	out := append([]byte{0xFF, 0xD8}, seg...)
	return append(out, jpg[2:]...)
}

// Iz slike se čita kad je snimljena, gdje i čime; bez EXIF-a sve je prazno.
func TestProcitajPodatkeFotoaparata(t *testing.T) {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil)
	if p := Procitaj(b.Bytes()); !p.Snimljeno.IsZero() || p.ImaPolozaj() || p.Uredjaj != "" || p.Okret != 1 {
		t.Errorf("bez EXIF-a: %+v", p)
	}
	p := Procitaj(sPunimExifom(t, b.Bytes()))
	if p.Snimljeno.Format("2006-01-02 15:04:05") != "2024-06-05 11:43:48" {
		t.Errorf("snimljeno: %v", p.Snimljeno)
	}
	if p.Uredjaj != "samsung SM-J415FN" {
		t.Errorf("uređaj: %q", p.Uredjaj)
	}
	if p.Lat < 45.6619 || p.Lat > 45.6621 || p.Lon < 18.7733 || p.Lon > 18.7734 {
		t.Errorf("položaj: %.5f, %.5f", p.Lat, p.Lon)
	}
	// smanjena slika više ne nosi zapis: dokument ga ispisuje sam
	out, _, _, err := Smanji(sPunimExifom(t, b.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if q := Procitaj(out); q.ImaPolozaj() || !q.Snimljeno.IsZero() {
		t.Error("smanjena slika još nosi EXIF")
	}
}

// sExifStavkama umeće APP1 sa zadanim sirovim stavkama u IFD0 (BigEndian).
func sExifStavkama(jpg []byte, stavke ...[]byte) []byte {
	be16 := func(v uint16) []byte { return []byte{byte(v >> 8), byte(v)} }
	tiff := append([]byte{'M', 'M', 0, 42, 0, 0, 0, 8}, be16(uint16(len(stavke)))...)
	for _, s := range stavke {
		tiff = append(tiff, s...)
	}
	tiff = append(tiff, 0, 0, 0, 0)
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	seg := append([]byte{0xFF, 0xE1, byte((len(app1) + 2) >> 8), byte(len(app1) + 2)}, app1...)
	out := append([]byte{0xFF, 0xD8}, seg...)
	return append(out, jpg[2:]...)
}

// Oštećeni podaci fotoaparata (prekratak pokazivač na Exif/GPS IFD, neispravan
// pomak ili skraćen zapis) ne smiju srušiti čitanje ni smanjenje fotografije.
func TestProcitajOsteceniExifNePuca(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16, 12)), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	osnova := b.Bytes()

	// tag 0x8769 (ExifIFD) s tipom SHORT (2 bajta umjesto 4)
	kratakExif := []byte{0x87, 0x69, 0, 3, 0, 0, 0, 1, 0, 20, 0, 0}
	// tag 0x8825 (GPSIFD) s tipom BYTE (1 bajt) i s count=0 (0 bajtova)
	kratakGPS := []byte{0x88, 0x25, 0, 1, 0, 0, 0, 1, 20, 0, 0, 0}
	prazanGPS := []byte{0x88, 0x25, 0, 4, 0, 0, 0, 0, 0, 0, 0, 0}
	// tag 0x010F (Make) s ogromnim pomakom izvan TIFF-a
	losPomak := []byte{0x01, 0x0F, 0, 2, 0, 0, 0, 20, 0xFF, 0xFF, 0xFF, 0xFF}

	slucajevi := []struct {
		ime  string
		ulaz []byte
	}{
		{"kratak ExifIFD", sExifStavkama(osnova, kratakExif)},
		{"kratak GPSIFD", sExifStavkama(osnova, kratakGPS)},
		{"prazan GPSIFD", sExifStavkama(osnova, prazanGPS)},
		{"pomak izvan TIFF-a", sExifStavkama(osnova, losPomak)},
	}
	for _, s := range slucajevi {
		p := Procitaj(s.ulaz)
		if p.Okret != 1 {
			t.Errorf("%s: okret = %d, očekivano 1", s.ime, p.Okret)
		}
		out, w, h, err := Smanji(s.ulaz)
		if err != nil || len(out) == 0 || w != 16 || h != 12 {
			t.Errorf("%s: Smanji nije spremio fotografiju: %dx%d len=%d err=%v", s.ime, w, h, len(out), err)
		}
	}
}

// Prozirna pozadina PNG slike nakon smanjenja u JPEG mora biti bijela (a ne
// crna), dok obična neprozirna fotografija mora ostati bajt po bajt ista.
func TestSmanjiProzirniPNGNaBijeluPodlogu(t *testing.T) {
	// 1. Potpuno prozirna mala PNG slika -> mora ispasti bijela
	var proz bytes.Buffer
	if err := png.Encode(&proz, image.NewNRGBA(image.Rect(0, 0, 60, 40))); err != nil {
		t.Fatal(err)
	}
	out, _, _, err := Smanji(proz.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	dek, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := dek.At(30, 20).RGBA()
	if r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Errorf("potpuno prozirna PNG slika nije bijela nego RGB(%d,%d,%d)", r>>8, g>>8, b>>8)
	}

	// 2. Velika prozirna PNG slika (1400×1000) s crnim pravokutnikom u sredini
	velika := image.NewNRGBA(image.Rect(0, 0, 1400, 1000))
	for y := 400; y < 600; y++ {
		for x := 500; x < 900; x++ {
			velika.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 255})
		}
	}
	var velBuf bytes.Buffer
	if err := png.Encode(&velBuf, velika); err != nil {
		t.Fatal(err)
	}
	outVel, w, h, err := Smanji(velBuf.Bytes())
	if err != nil || w != 1000 || h != 714 {
		t.Fatalf("velika prozirna: %dx%d err=%v", w, h, err)
	}
	dekVel, err := jpeg.Decode(bytes.NewReader(outVel))
	if err != nil {
		t.Fatal(err)
	}
	pr, pg, pb, _ := dekVel.At(20, 20).RGBA()
	cr, cg, cb, _ := dekVel.At(500, 357).RGBA()
	if pr>>8 < 240 || pg>>8 < 240 || pb>>8 < 240 {
		t.Errorf("prozirni kut velike PNG slike nije bijel: RGB(%d,%d,%d)", pr>>8, pg>>8, pb>>8)
	}
	if cr>>8 > 30 || cg>>8 > 30 || cb>>8 > 30 {
		t.Errorf("crni crtež u sredini velike PNG slike nije ostao crn: RGB(%d,%d,%d)", cr>>8, cg>>8, cb>>8)
	}

	// 3. Obična neprozirna fotografija (mala i velika) mora dati bajt po bajt
	// isti izlaz kao čisti JPEG/umanji bez podloge.
	foto := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	for y := 0; y < 900; y++ {
		for x := 0; x < 1200; x++ {
			foto.SetRGBA(x, y, color.RGBA{uint8((x * 3) % 256), uint8((y * 5) % 256), 120, 255})
		}
	}
	var fotoBuf bytes.Buffer
	if err := jpeg.Encode(&fotoBuf, foto, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	smanjenaFoto, _, _, err := Smanji(fotoBuf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	// Referentni izlaz bez ikakvog zahvata na podlozi (isti put kao dosad)
	ulazFoto, _, err := image.Decode(bytes.NewReader(fotoBuf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	refImg, _, _ := umanji(ulazFoto)
	var refBuf bytes.Buffer
	if err := jpeg.Encode(&refBuf, refImg, &jpeg.Options{Quality: Kvaliteta}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(smanjenaFoto, refBuf.Bytes()) {
		h1, h2 := sha256.Sum256(smanjenaFoto), sha256.Sum256(refBuf.Bytes())
		t.Errorf("obična velika fotografija nije ostala bajt po bajt ista: dobiveno %s, referentno %s",
			hex.EncodeToString(h1[:]), hex.EncodeToString(h2[:]))
	}
	// Isto za malu fotografiju (bez umanji)
	malaFoto := image.NewRGBA(image.Rect(0, 0, 200, 150))
	for y := 0; y < 150; y++ {
		for x := 0; x < 200; x++ {
			malaFoto.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 80, 255})
		}
	}
	var malaFotoBuf bytes.Buffer
	if err := jpeg.Encode(&malaFotoBuf, malaFoto, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	smanjenaMala, _, _, err := Smanji(malaFotoBuf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	ulazMala, _, err := image.Decode(bytes.NewReader(malaFotoBuf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	var refMalaBuf bytes.Buffer
	if err := jpeg.Encode(&refMalaBuf, ulazMala, &jpeg.Options{Quality: Kvaliteta}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(smanjenaMala, refMalaBuf.Bytes()) {
		t.Error("obična mala fotografija nije ostala bajt po bajt ista")
	}
}

// slikaBezOpaque je image.Image bez metode Opaque, pa imaProzirnost mora
// oprezno pretpostaviti prozirnost i staviti je na bijelu podlogu.
type slikaBezOpaque struct {
	osnova *image.NRGBA
}

func (s slikaBezOpaque) ColorModel() color.Model { return s.osnova.ColorModel() }
func (s slikaBezOpaque) Bounds() image.Rectangle { return s.osnova.Bounds() }
func (s slikaBezOpaque) At(x, y int) color.Color { return s.osnova.At(x, y) }

// Slika bez metode Opaque smatra se potencijalno prozirnom i kod stavljanja
// na bijelu podlogu prozirne točke postaju bijele, dok neprozirna RGBA ostaje
// označena kao neprozirna.
func TestImaProzirnostBezOpaqueMetode(t *testing.T) {
	neprozirna := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			neprozirna.SetRGBA(x, y, color.RGBA{10, 20, 30, 255})
		}
	}
	if imaProzirnost(neprozirna) {
		t.Error("neprozirna RGBA slika prijavljena je kao prozirna")
	}

	prozirna := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	if !imaProzirnost(prozirna) {
		t.Error("prozirna NRGBA slika nije prepoznata kao prozirna")
	}

	bez := slikaBezOpaque{osnova: prozirna}
	if !imaProzirnost(bez) {
		t.Fatal("slika bez metode Opaque mora se smatrati prozirnom")
	}
	naBijeloj := naBijeluPodlogu(bez, imaProzirnost(bez))
	r, g, b, _ := naBijeloj.At(2, 2).RGBA()
	if r>>8 != 255 || g>>8 != 255 || b>>8 != 255 {
		t.Errorf("prozirna točka nije postala bijela: RGB(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

// Little-endian EXIF („II”) s datumom u IFD0 (0x0132 bez 0x9003), južnim i
// zapadnim GPS koordinatama te modelom koji već počinje nazivom proizvođača
// mora se ispravno pročitati; neispravan redoslijed bajtova ili TIFF broj
// vraćaju prazne podatke s okretom 1.
func TestProcitajLittleEndianJugoZapadIIspravnostTIFF(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	osnova := b.Bytes()

	le16 := func(v uint16) []byte { return binary.LittleEndian.AppendUint16(nil, v) }
	le32 := func(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }
	stavka := func(tag, tip uint16, n uint32, v []byte) []byte {
		s := append(le16(tag), le16(tip)...)
		s = append(s, le32(n)...)
		return append(s, v...)
	}
	// IFD0 (4 stavke) @8 -> 8+2+48+4 = 62, GPS (4 stavke) @62 -> 62+2+48+4 = 116
	var podaci []byte
	pom := func(raw []byte) []byte {
		o := uint32(116 + len(podaci))
		podaci = append(podaci, raw...)
		return le32(o)
	}
	rac := func(br, naz uint32) []byte { return append(le32(br), le32(naz)...) }
	makeBytes := []byte("Proba\x00")
	modelBytes := []byte("Proba Cam-9\x00")
	datumBytes := []byte("2025:08:14 07:15:30\x00")
	lat := append(append(rac(33, 1), rac(52, 1)...), rac(0, 1)...)
	lon := append(append(rac(151, 1), rac(12, 1)...), rac(0, 1)...)

	ifd0 := le16(4)
	ifd0 = append(ifd0, stavka(0x010F, 2, uint32(len(makeBytes)), pom(makeBytes))...)
	ifd0 = append(ifd0, stavka(0x0110, 2, uint32(len(modelBytes)), pom(modelBytes))...)
	ifd0 = append(ifd0, stavka(0x0132, 2, uint32(len(datumBytes)), pom(datumBytes))...)
	ifd0 = append(ifd0, stavka(0x8825, 4, 1, le32(62))...)
	ifd0 = append(ifd0, le32(0)...)

	gps := le16(4)
	gps = append(gps, stavka(0x0001, 2, 2, []byte("S\x00\x00\x00"))...)
	gps = append(gps, stavka(0x0002, 5, 3, pom(lat))...)
	gps = append(gps, stavka(0x0003, 2, 2, []byte("W\x00\x00\x00"))...)
	gps = append(gps, stavka(0x0004, 5, 3, pom(lon))...)
	gps = append(gps, le32(0)...)

	tiff := append([]byte{'I', 'I', 42, 0, 8, 0, 0, 0}, ifd0...)
	tiff = append(tiff, gps...)
	tiff = append(tiff, podaci...)
	umotaj := func(rawTiff []byte) []byte {
		app1 := append([]byte("Exif\x00\x00"), rawTiff...)
		seg := append([]byte{0xFF, 0xE1, byte((len(app1) + 2) >> 8), byte(len(app1) + 2)}, app1...)
		return append(append([]byte{0xFF, 0xD8}, seg...), osnova[2:]...)
	}

	p := Procitaj(umotaj(tiff))
	if p.Snimljeno.Format("2006-01-02 15:04:05") != "2025-08-14 07:15:30" {
		t.Errorf("datum iz IFD0: %v", p.Snimljeno)
	}
	if p.Uredjaj != "Proba Cam-9" {
		t.Errorf("uređaj ne smije udvostručiti proizvođača: %q", p.Uredjaj)
	}
	if p.Lat > -33.86 || p.Lat < -33.87 || p.Lon > -151.19 || p.Lon < -151.21 {
		t.Errorf("južni/zapadni položaj: %.5f, %.5f", p.Lat, p.Lon)
	}

	// Neispravan redoslijed bajtova ("XX") i pogrešan TIFF broj (43) daju prazne podatke.
	for _, los := range []struct {
		ime  string
		tiff []byte
	}{
		{"nepoznat redoslijed bajtova", []byte{'X', 'X', 0, 42, 0, 0, 0, 8}},
		{"pogrešan TIFF broj", []byte{'M', 'M', 0, 43, 0, 0, 0, 8}},
	} {
		q := Procitaj(umotaj(los.tiff))
		if q.Okret != 1 || q.ImaPolozaj() || !q.Snimljeno.IsZero() || q.Uredjaj != "" {
			t.Errorf("%s: neočekivani podaci %+v", los.ime, q)
		}
	}
}
