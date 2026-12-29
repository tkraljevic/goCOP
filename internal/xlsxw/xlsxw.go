// Package xlsxw piše .xlsx tablice bez vanjske knjižnice: .xlsx je zip s
// XML-om, pa je dovoljno ono što Go već ima. Piše se ono što izvoz treba —
// tekst, brojevi, formule s izračunatom vrijednosti, širine i visine, spojene
// ćelije, obrubi i ispune, logotip u zaglavlju, ispis vodoravno na jednu
// širinu — a ne ono što ne treba.
package xlsxw

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Stilovi ćelija; brojevi su redni u cellXfs
const (
	Obican         = 0  // tekst
	Podebljan      = 1  // podebljan tekst
	Broj2          = 2  // dvije decimale
	Broj2Pod       = 3  // dvije decimale, podebljano
	Naslov         = 4  // podebljano, 14
	Zaglavlje      = 5  // zaglavlje tablice: podebljano, ispuna, obrub, sredina, prelamanje
	Tablica        = 6  // ćelija tablice: obrub
	TablicaBroj    = 7  // ćelija tablice: obrub, dvije decimale
	TablicaBrojPod = 8  // zbroj: obrub, dvije decimale, podebljano, ispuna
	Napomena       = 9  // sitno, kurziv, sivo, prelamanje
	Podnaslov      = 10 // podebljano, 11
	TablicaPod     = 11 // ćelija tablice: obrub, podebljano, ispuna
	TablicaSredina = 12 // ćelija tablice: obrub, sredina
	Desno          = 13 // tekst desno
	TablicaTekst   = 14 // ćelija tablice: obrub, prelamanje, gore — za dulji tekst
	TablicaSivo    = 15 // ćelija tablice: obrub, sredina, sivi font — sporedna brojka uz glavnu
	TablicaKurziv  = 16 // ćelija tablice: obrub, kurziv — druga veličina uz glavnu
	TablicaPodRub  = 17 // kao TablicaPod, s debelom crtom gore — početak skupine redaka

	// Isti stilovi s blagom plavom podlogom, za svaku drugu skupinu redaka.
	TablicaPojas        = 18
	TablicaSredinaPojas = 19
	TablicaSivoPojas    = 20
	TablicaKurzivPojas  = 21

	Tekst   = 22 // tekst bez obruba, prelamanje, gore — odlomak preko spojenih ćelija
	Formula = 23 // kurziv, uvučeno, prelamanje — formula uz odlomak

	DatumSat    = 24 // Excelov datum sa satom, d.m.yyyy h:mm, obrub
	RekordVisok = 25 // najviša vrijednost niza: podebljano, crvenkasta podloga, sredina
	RekordNizak = 26 // najniža vrijednost niza: podebljano, plavkasta podloga, sredina

	SazetakNaslov = 27 // naslov odjeljka tablice: podebljano, bijelo na tamnoplavom
	SazetakBroj   = 28 // karakteristična vrijednost: podebljano, siva podloga, sredina

	Unos = 29 // polje za unos: žuta podloga, obrub, sredina

	TekstVisok = 30 // dulji tekst u tablici uz najvišu vrijednost: crvenkasta podloga, obrub, prelamanje
	TekstNizak = 31 // dulji tekst u tablici uz najnižu vrijednost: plavkasta podloga, obrub, prelamanje

	Razlika        = 32 // cijeli broj s predznakom (+8, −3, 0): obrub, sredina
	RazlikaIstakni = 33 // isto, podebljano na crvenkastoj podlozi — razlika koju treba vidjeti

	// Kao TablicaPodRub, a uz cijeli broj stoji malo podignuto slovo modela
	// prognoze (s, d, ds, p), kao na stranici. Slovo je dio oblika prikaza,
	// pa ćelija ostaje broj.
	TablicaPodRubS  = 34
	TablicaPodRubD  = 35
	TablicaPodRubDS = 36
	TablicaPodRubP  = 37

	// Tablica jutarnjih vodostaja: vikend i blagdan, kota nule, dulji tekst u
	// uskom stupcu i vodostaj u boji dosegnutog praga. Boje su iste kao na
	// zaslonu (--stadij-* u tokens.css).
	TablicaSredinaSjena    = 38 // ćelija tablice: obrub, sredina, siva podloga — neradni dan
	TablicaKota            = 39 // tri decimale: obrub, sredina
	TablicaSredinaPrelom   = 40 // ćelija tablice: obrub, sredina, prelamanje
	StadijPripremno        = 41
	StadijRedovno          = 42
	StadijIzvanredno       = 43
	StadijIzvanrednoStanje = 44
	ZaglavljePodrucja      = 45 // branjeno područje iznad svojih stupaca, u debljem okviru
)

// StilOznake je stil ćelije s oznakom modela: s, d, ds ili p; za drugo
// TablicaPodRub.
func StilOznake(oznaka string) int {
	switch oznaka {
	case "s":
		return TablicaPodRubS
	case "d":
		return TablicaPodRubD
	case "ds":
		return TablicaPodRubDS
	case "p":
		return TablicaPodRubP
	}
	return TablicaPodRub
}

// SOznakom javlja nosi li stil oznaku modela.
func SOznakom(stil int) bool { return stil >= TablicaPodRubS && stil <= TablicaPodRubP }

// UTerminu je stil ćelije u prvom retku termina: s oznakom modela ostaje
// kakav jest, inače TablicaPodRub.
func UTerminu(stil int) int {
	if SOznakom(stil) {
		return stil
	}
	return TablicaPodRub
}

// UPojasu vraća stil s podlogom skupine; stil koji podlogu nema ostaje isti.
func UPojasu(stil int) int {
	switch stil {
	case Tablica:
		return TablicaPojas
	case TablicaSredina:
		return TablicaSredinaPojas
	case TablicaSivo:
		return TablicaSivoPojas
	case TablicaKurziv:
		return TablicaKurzivPojas
	}
	return stil
}

// Celija je jedna ćelija: tekst, broj ili formula s izračunatom vrijednosti
type Celija struct {
	Tekst   string
	Broj    float64
	JeBroj  bool
	Formula string
	Stil    int
}

// T je tekstualna ćelija
func T(s string, stil ...int) Celija { return Celija{Tekst: s, Stil: prvi(stil)} }

// N je brojčana ćelija
func N(v float64, stil ...int) Celija { return Celija{Broj: v, JeBroj: true, Stil: prvi(stil)} }

// F je formula s izračunatom vrijednosti (bez znaka =)
func F(formula string, vrijednost float64, stil ...int) Celija {
	return Celija{Formula: formula, Broj: vrijednost, JeBroj: true, Stil: prvi(stil)}
}

// FT je formula čiji je rezultat tekst, s izračunatim tekstom
func FT(formula, tekst string, stil ...int) Celija {
	return Celija{Formula: formula, Tekst: tekst, Stil: prvi(stil)}
}

func prvi(stil []int) int {
	if len(stil) > 0 {
		return stil[0]
	}
	return 0
}

// List je jedan radni list
type List struct {
	Naziv       string
	Redci       [][]Celija
	Sirine      []float64       // širine stupaca u znakovima
	visine      map[int]float64 // visine redaka u točkama
	skriveni    map[int]bool    // skriveni redci, u grupi da se otkriju jednim klikom
	spojene     []string        // spojena područja, "A1:D1"
	Logo        bool            // logotip knjige u gornjem lijevom kutu
	Vodoravno   bool            // ispis vodoravno, cijela širina na jednu stranicu
	Uspravno    bool            // ispis uspravno, cijela širina na jednu stranicu
	NaStranicu  bool            // uz Vodoravno ili Uspravno: i cijela visina stane na jednu stranicu
	A3          bool            // ispis na A3; inače na A4
	Postotak    int             // veličina ispisa u postocima, umjesto prilagođavanja stranici; 0 = prilagodi
	LogoStupaca int             // koliko stupaca slijeva logotip smije zauzeti; 0 = jedan
	Podnozje    string          // podnožje ispisa; &P i &N su broj stranice i ukupno
	Grafovi     []Graf          // Excelovi grafovi na listu
	Skriven     bool            // list postoji, ali se ne prikazuje (podaci grafova)
	Zamrzni     [2]int          // koliko redaka i stupaca stoji pri pomicanju; 0 = ništa
	ponovi      [2]int          // redci zaglavlja koji se ponavljaju na svakoj stranici (1-based), 0 = nema
	ponoviStup  int             // koliko se prvih stupaca ponavlja na svakoj stranici, 0 = nijedan
	prijelomi   []int           // stupci (0-based) ispred kojih počinje nova stranica
}

// PrelomiIspred zadaje stupce (0-based) ispred kojih pri ispisu počinje nova
// stranica. Dok ispis prilagođava stranici, Excel te prijelome ne gleda, pa uz
// njih treba zadati Postotak.
func (l *List) PrelomiIspred(stupci ...int) { l.prijelomi = stupci }

// PonoviRetke zadaje retke (0-based, uključivo) koji se pri ispisu ponavljaju
// na vrhu svake stranice
func (l *List) PonoviRetke(od, do int) { l.ponovi = [2]int{od + 1, do + 1} }

// PonoviStupce zadaje koliko se prvih stupaca pri ispisu ponavlja na svakoj
// stranici
func (l *List) PonoviStupce(n int) { l.ponoviStup = n }

// PonovljenihStupaca je koliko se prvih stupaca ponavlja na svakoj stranici.
// Tekst spojen preko cijele stranice počinje iza njih; inače se na sljedećim
// stranicama vidi njegov odrezani početak.
func (l *List) PonovljenihStupaca() int { return l.ponoviStup }

// ponovljeno je područje koje se ponavlja na svakoj stranici, kako ga traži
// _xlnm.Print_Titles: „'List'!$A:$A,'List'!$8:$9”; prazno kad ga nema.
func (l *List) ponovljeno() string {
	ime := "'" + esc(strings.ReplaceAll(l.Naziv, "'", "''")) + "'!"
	var dijelovi []string
	if l.ponoviStup > 0 {
		dijelovi = append(dijelovi, ime+"$A:$"+Stupac(l.ponoviStup-1))
	}
	if l.ponovi[0] > 0 {
		dijelovi = append(dijelovi, fmt.Sprintf("%s$%d:$%d", ime, l.ponovi[0], l.ponovi[1]))
	}
	return strings.Join(dijelovi, ",")
}

// Dodaj dodaje redak
func (l *List) Dodaj(celije ...Celija) { l.Redci = append(l.Redci, celije) }

// Redak vraća broj sljedećeg retka (0-based), za adrese
func (l *List) Redak() int { return len(l.Redci) }

// Spoji spaja ćelije od (c1,r1) do (c2,r2), 0-based
func (l *List) Spoji(c1, r1, c2, r2 int) {
	l.spojene = append(l.spojene, Adresa(c1, r1)+":"+Adresa(c2, r2))
}

// SakrijRedak skriva redak i stavlja ga u grupu (Podaci → Grupiraj): otkriva
// se gumbom „+” uz rub, a svi skriveni redci lista odjednom gumbom „2” gore lijevo
func (l *List) SakrijRedak(r int) {
	if l.skriveni == nil {
		l.skriveni = map[int]bool{}
	}
	l.skriveni[r] = true
}

// Visina zadaje visinu retka u točkama
func (l *List) Visina(r int, tocaka float64) {
	if l.visine == nil {
		l.visine = map[int]float64{}
	}
	l.visine[r] = tocaka
}

// VisinaRetka je zadana visina retka r u točkama; false kad nije zadana.
func (l *List) VisinaRetka(r int) (float64, bool) {
	h, ok := l.visine[r]
	return h, ok
}

// Radna knjiga
type Knjiga struct {
	Listovi []*List
	LogoPNG []byte // logotip za listove s Logo = true
}

// NoviList otvara list; naziv se krati na 31 znak i čisti od znakova koje
// Excel ne dopušta u nazivu lista
func (k *Knjiga) NoviList(naziv string) *List {
	zamjene := strings.NewReplacer("/", "-", "\\", "-", "?", "", "*", "", "[", "(", "]", ")", ":", "-")
	naziv = zamjene.Replace(naziv)
	if r := []rune(naziv); len(r) > 31 {
		naziv = string(r[:31])
	}
	l := &List{Naziv: naziv}
	k.Listovi = append(k.Listovi, l)
	return l
}

// Adresa vraća oznaku ćelije: (0,0) → A1
func Adresa(stupac, redak int) string { return Stupac(stupac) + strconv.Itoa(redak+1) }

// Stupac vraća slovnu oznaku stupca: 0 → A, 26 → AA
func Stupac(n int) string {
	s := ""
	for n >= 0 {
		s = string(rune('A'+n%26)) + s
		n = n/26 - 1
	}
	return s
}

// Zapisi piše knjigu kao .xlsx
func (k *Knjiga) Zapisi(w io.Writer) error {
	z := zip.NewWriter(w)
	pisi := func(ime, sadrzaj string) error {
		f, err := z.Create(ime)
		if err != nil {
			return err
		}
		_, err = io.WriteString(f, sadrzaj)
		return err
	}
	logo := len(k.LogoPNG) > 0
	grafova := 0 // grafovi se broje kroz cijelu knjigu: chart1.xml, chart2.xml, …
	var ct, rels, sheets bytes.Buffer
	ct.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="png" ContentType="image/png"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`)
	rels.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdS" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`)
	for i, l := range k.Listovi {
		n := i + 1
		fmt.Fprintf(&ct, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, n)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, n, n)
		stanje := ""
		if l.Skriven {
			stanje = ` state="hidden"`
		}
		fmt.Fprintf(&sheets, `<sheet name="%s" sheetId="%d"%s r:id="rId%d"/>`, esc(l.Naziv), n, stanje, n)
		sLogom := logo && l.Logo
		crtez := sLogom || len(l.Grafovi) > 0
		if err := pisi(fmt.Sprintf("xl/worksheets/sheet%d.xml", n), l.xml(crtez)); err != nil {
			return err
		}
		if !crtez {
			continue
		}
		fmt.Fprintf(&ct, `<Override PartName="/xl/drawings/drawing%d.xml" ContentType="application/vnd.openxmlformats-officedocument.drawing+xml"/>`, n)
		if err := pisi(fmt.Sprintf("xl/worksheets/_rels/sheet%d.xml.rels", n), `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdD" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/drawing" Target="../drawings/drawing`+strconv.Itoa(n)+`.xml"/></Relationships>`); err != nil {
			return err
		}
		var sidra, veze strings.Builder
		if sLogom {
			sidra.WriteString(sidroLogotipa(k.LogoPNG, l.sirinaStupcaA()))
			veze.WriteString(`<Relationship Id="rIdL" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/image1.png"/>`)
		}
		for j, g := range l.Grafovi {
			grafova++
			rel := fmt.Sprintf("rIdG%d", j+1)
			sidra.WriteString(sidroGrafa(g, 10+j, rel))
			fmt.Fprintf(&veze, `<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/chart" Target="../charts/chart%d.xml"/>`, rel, grafova)
			fmt.Fprintf(&ct, `<Override PartName="/xl/charts/chart%d.xml" ContentType="application/vnd.openxmlformats-officedocument.drawingml.chart+xml"/>`, grafova)
			if err := pisi(fmt.Sprintf("xl/charts/chart%d.xml", grafova), g.chartXML()); err != nil {
				return err
			}
		}
		if err := pisi(fmt.Sprintf("xl/drawings/drawing%d.xml", n), crtezLista(sidra.String())); err != nil {
			return err
		}
		if err := pisi(fmt.Sprintf("xl/drawings/_rels/drawing%d.xml.rels", n), `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+veze.String()+`</Relationships>`); err != nil {
			return err
		}
	}
	if logo {
		f, err := z.Create("xl/media/image1.png")
		if err != nil {
			return err
		}
		if _, err := f.Write(k.LogoPNG); err != nil {
			return err
		}
	}
	ct.WriteString(`</Types>`)
	rels.WriteString(`</Relationships>`)
	if err := pisi("[Content_Types].xml", ct.String()); err != nil {
		return err
	}
	if err := pisi("_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`); err != nil {
		return err
	}
	if err := pisi("xl/_rels/workbook.xml.rels", rels.String()); err != nil {
		return err
	}
	// fullCalcOnLoad: Excel preračuna formule pri otvaranju, pa satnica koju
	// računovodstvo upiše odmah daje iznose
	var imena strings.Builder
	for i, l := range k.Listovi {
		if p := l.ponovljeno(); p != "" {
			fmt.Fprintf(&imena, `<definedName name="_xlnm.Print_Titles" localSheetId="%d">%s</definedName>`, i, p)
		}
	}
	definirana := ""
	if imena.Len() > 0 {
		definirana = `<definedNames>` + imena.String() + `</definedNames>`
	}
	if err := pisi("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`+sheets.String()+`</sheets>`+definirana+`<calcPr fullCalcOnLoad="1"/></workbook>`); err != nil {
		return err
	}
	if err := pisi("xl/styles.xml", stilovi); err != nil {
		return err
	}
	return z.Close()
}

// sidroLogotipa smješta sliku u gornji lijevi kut, visine 2,2 cm — koliko
// su visoka četiri retka zaglavlja — a širine po omjeru slike (iz PNG
// zaglavlja), pa ne prelazi ni ispod naslova ni preko teksta desno od sebe
//
// Slika stane u stupce rezervirane za nju (obično samo A): tekst zaglavlja
// stoji odmah desno, pa se logotip smanji kad je mjesta manje od 2,2 cm.
func sidroLogotipa(png []byte, stupacA int64) string {
	cy := int64(790000) // EMU, 2,2 cm
	cx := cy
	if len(png) >= 24 {
		w, h := binary.BigEndian.Uint32(png[16:20]), binary.BigEndian.Uint32(png[20:24])
		if w > 0 && h > 0 {
			cx = cy * int64(w) / int64(h)
		}
	}
	if najvise := stupacA - 2*60000; najvise > 0 && cx > najvise {
		cy = cy * najvise / cx
		cx = najvise
	}
	return `<xdr:oneCellAnchor><xdr:from><xdr:col>0</xdr:col><xdr:colOff>60000</xdr:colOff><xdr:row>0</xdr:row><xdr:rowOff>60000</xdr:rowOff></xdr:from>` +
		fmt.Sprintf(`<xdr:ext cx="%d" cy="%d"/>`, cx, cy) +
		`<xdr:pic><xdr:nvPicPr><xdr:cNvPr id="2" name="Logotip"/><xdr:cNvPicPr><a:picLocks noChangeAspect="1"/></xdr:cNvPicPr></xdr:nvPicPr>` +
		`<xdr:blipFill><a:blip r:embed="rIdL"/><a:stretch><a:fillRect/></a:stretch></xdr:blipFill>` +
		fmt.Sprintf(`<xdr:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></xdr:spPr></xdr:pic><xdr:clientData/></xdr:oneCellAnchor>`, cx, cy)
}

// crtezLista je crtež lista: logotip i grafovi, svaki u svom sidru.
func crtezLista(sidra string) string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><xdr:wsDr xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
		sidra + `</xdr:wsDr>`
}

// sirinaStupcaA je širina stupaca rezerviranih za logotip u EMU: Excelova
// širina u znakovima je oko 7 piksela po znaku plus 5, a piksel je 9525 EMU
func (l *List) sirinaStupcaA() int64 {
	n := l.LogoStupaca
	if n < 1 {
		n = 1
	}
	ukupno := 0.0
	for i := 0; i < n; i++ {
		sirina := 8.43
		if i < len(l.Sirine) && l.Sirine[i] > 0 {
			sirina = l.Sirine[i]
		}
		ukupno += sirina*7 + 5
	}
	return int64(ukupno * 9525)
}

// stilovi, redom kao konstante gore
const stilovi = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
	`<numFmts count="8"><numFmt numFmtId="164" formatCode="#,##0.00"/><numFmt numFmtId="165" formatCode="d.m.yyyy h:mm"/><numFmt numFmtId="166" formatCode="+0;\-0;0"/>` +
	`<numFmt numFmtId="167" formatCode="0&quot;ˢ&quot;"/><numFmt numFmtId="168" formatCode="0&quot;ᵈ&quot;"/><numFmt numFmtId="169" formatCode="0&quot;ᵈˢ&quot;"/><numFmt numFmtId="170" formatCode="0&quot;ᵖ&quot;"/><numFmt numFmtId="171" formatCode="0.000"/></numFmts>` +
	`<fonts count="11">` +
	`<font><sz val="10"/><name val="Arial"/></font>` +
	`<font><b/><sz val="10"/><name val="Arial"/></font>` +
	`<font><b/><sz val="14"/><color rgb="FF173E74"/><name val="Arial"/></font>` +
	`<font><i/><sz val="8"/><color rgb="FF666666"/><name val="Arial"/></font>` +
	`<font><b/><sz val="11"/><name val="Arial"/></font>` +
	`<font><sz val="10"/><color rgb="FF808080"/><name val="Arial"/></font>` +
	`<font><i/><sz val="10"/><name val="Arial"/></font>` +
	`<font><b/><sz val="10"/><color rgb="FFFFFFFF"/><name val="Arial"/></font>` +
	`<font><b/><sz val="10"/><color rgb="FF1D4ED8"/><name val="Arial"/></font>` +
	`<font><b/><sz val="10"/><color rgb="FF854D0E"/><name val="Arial"/></font>` +
	`<font><b/><sz val="10"/><color rgb="FF9A3412"/><name val="Arial"/></font>` +
	`</fonts>` +
	`<fills count="14"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFDCE6F2"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFF2F2F2"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFEAF1FB"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFF4C7C3"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFC9DAF8"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FF173E74"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFFFF2CC"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFE3E6EA"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFDBEAFE"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFFEF9C3"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFFFEDD5"/><bgColor indexed="64"/></patternFill></fill>` +
	`<fill><patternFill patternType="solid"><fgColor rgb="FFDC2626"/><bgColor indexed="64"/></patternFill></fill></fills>` +
	`<borders count="4"><border><left/><right/><top/><bottom/><diagonal/></border>` +
	`<border><left style="thin"><color rgb="FF999999"/></left><right style="thin"><color rgb="FF999999"/></right><top style="thin"><color rgb="FF999999"/></top><bottom style="thin"><color rgb="FF999999"/></bottom><diagonal/></border>` +
	`<border><left style="thin"><color rgb="FF999999"/></left><right style="thin"><color rgb="FF999999"/></right><top style="medium"><color rgb="FF333333"/></top><bottom style="thin"><color rgb="FF999999"/></bottom><diagonal/></border>` +
	`<border><left style="medium"><color rgb="FF333333"/></left><right style="medium"><color rgb="FF333333"/></right><top style="medium"><color rgb="FF333333"/></top><bottom style="medium"><color rgb="FF333333"/></bottom><diagonal/></border></borders>` +
	`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
	`<cellXfs count="46">` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0" applyAlignment="1"><alignment vertical="center"/></xf>` + // 0
	`<xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 1
	`<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` + // 2
	`<xf numFmtId="164" fontId="1" fillId="0" borderId="0" xfId="0" applyNumberFormat="1" applyFont="1"/>` + // 3
	`<xf numFmtId="0" fontId="2" fillId="0" borderId="0" xfId="0" applyFont="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 4
	`<xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>` + // 5
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 6
	`<xf numFmtId="164" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 7
	`<xf numFmtId="164" fontId="1" fillId="3" borderId="1" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 8
	`<xf numFmtId="0" fontId="3" fillId="0" borderId="0" xfId="0" applyFont="1" applyAlignment="1"><alignment vertical="top" wrapText="1"/></xf>` + // 9
	`<xf numFmtId="0" fontId="4" fillId="0" borderId="0" xfId="0" applyFont="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 10
	`<xf numFmtId="0" fontId="1" fillId="3" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 11
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 12
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0" applyAlignment="1"><alignment horizontal="right" vertical="center"/></xf>` + // 13
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment vertical="top" wrapText="1"/></xf>` + // 14
	`<xf numFmtId="0" fontId="5" fillId="0" borderId="1" xfId="0" applyFont="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 15
	`<xf numFmtId="0" fontId="6" fillId="0" borderId="1" xfId="0" applyFont="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 16
	`<xf numFmtId="0" fontId="1" fillId="3" borderId="2" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 17
	`<xf numFmtId="0" fontId="0" fillId="4" borderId="1" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 18
	`<xf numFmtId="0" fontId="0" fillId="4" borderId="1" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 19
	`<xf numFmtId="0" fontId="5" fillId="4" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 20
	`<xf numFmtId="0" fontId="6" fillId="4" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 21
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0" applyAlignment="1"><alignment vertical="top" wrapText="1"/></xf>` + // 22
	`<xf numFmtId="0" fontId="6" fillId="0" borderId="0" xfId="0" applyFont="1" applyAlignment="1"><alignment vertical="center" wrapText="1" indent="2"/></xf>` + // 23
	`<xf numFmtId="165" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 24
	`<xf numFmtId="0" fontId="1" fillId="5" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 25
	`<xf numFmtId="0" fontId="1" fillId="6" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 26
	`<xf numFmtId="0" fontId="7" fillId="7" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 27
	`<xf numFmtId="0" fontId="1" fillId="3" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 28
	`<xf numFmtId="0" fontId="0" fillId="8" borderId="1" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 29
	`<xf numFmtId="0" fontId="0" fillId="5" borderId="1" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>` + // 30
	`<xf numFmtId="0" fontId="0" fillId="6" borderId="1" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>` + // 31
	`<xf numFmtId="166" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 32
	`<xf numFmtId="166" fontId="1" fillId="5" borderId="1" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 33
	`<xf numFmtId="167" fontId="1" fillId="3" borderId="2" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 34
	`<xf numFmtId="168" fontId="1" fillId="3" borderId="2" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 35
	`<xf numFmtId="169" fontId="1" fillId="3" borderId="2" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 36
	`<xf numFmtId="170" fontId="1" fillId="3" borderId="2" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center"/></xf>` + // 37
	`<xf numFmtId="0" fontId="0" fillId="9" borderId="1" xfId="0" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 38
	`<xf numFmtId="171" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 39
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>` + // 40
	`<xf numFmtId="0" fontId="8" fillId="10" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 41
	`<xf numFmtId="0" fontId="9" fillId="11" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 42
	`<xf numFmtId="0" fontId="10" fillId="12" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 43
	`<xf numFmtId="0" fontId="7" fillId="13" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center"/></xf>` + // 44
	`<xf numFmtId="0" fontId="1" fillId="2" borderId="3" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>` + // 45
	`</cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`

func (l *List) xml(crtez bool) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	if l.prilagodi() {
		b.WriteString(`<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>`)
	}
	if r, c := l.Zamrzni[0], l.Zamrzni[1]; r > 0 || c > 0 {
		b.WriteString(`<sheetViews><sheetView workbookViewId="0" showGridLines="0">`)
		pane := `<pane`
		if c > 0 {
			pane += fmt.Sprintf(` xSplit="%d"`, c)
		}
		if r > 0 {
			pane += fmt.Sprintf(` ySplit="%d"`, r)
		}
		aktivni := "bottomRight"
		switch {
		case c == 0:
			aktivni = "bottomLeft"
		case r == 0:
			aktivni = "topRight"
		}
		fmt.Fprintf(&b, `%s topLeftCell="%s" activePane="%s" state="frozen"/><selection pane="%s"/></sheetView></sheetViews>`, pane, Adresa(c, r), aktivni, aktivni)
	} else {
		b.WriteString(`<sheetViews><sheetView workbookViewId="0" showGridLines="0"/></sheetViews>`)
	}
	if len(l.skriveni) > 0 {
		b.WriteString(`<sheetFormatPr defaultRowHeight="15" outlineLevelRow="1"/>`)
	}
	if len(l.Sirine) > 0 {
		b.WriteString(`<cols>`)
		for i, s := range l.Sirine {
			if s > 0 {
				fmt.Fprintf(&b, `<col min="%d" max="%d" width="%s" customWidth="1"/>`, i+1, i+1, strconv.FormatFloat(s, 'f', 2, 64))
			}
		}
		b.WriteString(`</cols>`)
	}
	b.WriteString(`<sheetData>`)
	for r, redak := range l.Redci {
		fmt.Fprintf(&b, `<row r="%d"`, r+1)
		if h, ok := l.visine[r]; ok {
			fmt.Fprintf(&b, ` ht="%s" customHeight="1"`, strconv.FormatFloat(h, 'f', 1, 64))
		}
		if l.skriveni[r] {
			b.WriteString(` hidden="1" outlineLevel="1"`)
		} else if l.skriveni[r-1] {
			b.WriteString(` collapsed="1"`)
		}
		b.WriteString(`>`)
		for c, cel := range redak {
			if cel.Tekst == "" && !cel.JeBroj && cel.Formula == "" && cel.Stil == 0 {
				continue
			}
			adresa := Adresa(c, r)
			switch {
			case cel.Formula != "" && !cel.JeBroj:
				fmt.Fprintf(&b, `<c r="%s" s="%d" t="str"><f>%s</f><v>%s</v></c>`, adresa, cel.Stil, esc(cel.Formula), esc(cel.Tekst))
			case cel.Formula != "":
				fmt.Fprintf(&b, `<c r="%s" s="%d"><f>%s</f><v>%s</v></c>`, adresa, cel.Stil, esc(cel.Formula), broj(cel.Broj))
			case cel.JeBroj:
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%s</v></c>`, adresa, cel.Stil, broj(cel.Broj))
			case cel.Tekst == "":
				fmt.Fprintf(&b, `<c r="%s" s="%d"/>`, adresa, cel.Stil)
			default:
				fmt.Fprintf(&b, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, adresa, cel.Stil, esc(cel.Tekst))
			}
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData>`)
	if len(l.spojene) > 0 {
		fmt.Fprintf(&b, `<mergeCells count="%d">`, len(l.spojene))
		for _, s := range l.spojene {
			fmt.Fprintf(&b, `<mergeCell ref="%s"/>`, s)
		}
		b.WriteString(`</mergeCells>`)
	}
	b.WriteString(`<printOptions horizontalCentered="1"/><pageMargins left="0.5" right="0.5" top="0.6" bottom="0.6" header="0.3" footer="0.3"/>`)
	b.WriteString(l.postavStranice())
	if l.Podnozje != "" {
		fmt.Fprintf(&b, `<headerFooter><oddFooter>%s</oddFooter></headerFooter>`, esc(l.Podnozje))
	}
	b.WriteString(l.prijelomiStupaca())
	if crtez {
		b.WriteString(`<drawing r:id="rIdD"/>`)
	}
	b.WriteString(`</worksheet>`)
	return b.String()
}

// prilagodi javlja da se ispis smanjuje na širinu stranice.
func (l *List) prilagodi() bool { return (l.Vodoravno || l.Uspravno) && l.Postotak == 0 }

// postavStranice je oblik stranice za ispis: papir, smjer i veličina. Uz
// Vodoravno i Uspravno širina ide na jednu stranicu, a uz NaStranicu i visina;
// Postotak zadaje veličinu bez prilagođavanja.
func (l *List) postavStranice() string {
	papir, smjer, velicina := "9", "portrait", ""
	if l.A3 {
		papir = "8"
	}
	if l.Vodoravno {
		smjer = "landscape"
	}
	switch {
	case l.Postotak > 0:
		velicina = ` scale="` + strconv.Itoa(l.Postotak) + `"`
	case l.prilagodi() && l.NaStranicu:
		velicina = ` fitToWidth="1" fitToHeight="1"`
	case l.prilagodi():
		velicina = ` fitToWidth="1" fitToHeight="0"` // visina na koliko god stranica treba
	}
	return `<pageSetup paperSize="` + papir + `" orientation="` + smjer + `"` + velicina + `/>`
}

// prijelomiStupaca su ručni prijelomi stranice; prazno kad ih nema.
func (l *List) prijelomiStupaca() string {
	if len(l.prijelomi) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<colBreaks count="%d" manualBreakCount="%d">`, len(l.prijelomi), len(l.prijelomi))
	for _, c := range l.prijelomi {
		fmt.Fprintf(&b, `<brk id="%d" max="1048575" man="1"/>`, c)
	}
	b.WriteString(`</colBreaks>`)
	return b.String()
}

func broj(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func esc(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		default:
			if !xmlZnakDopusten(r) {
				b.WriteByte(' ')
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// xmlZnakDopusten javlja dopušta li XML 1.0 znak dobiven iz range po stringu
// (UTF-8 surogati i znakovi iznad U+10FFFF već su pretvoreni u U+FFFD).
func xmlZnakDopusten(r rune) bool {
	if r < 0x20 {
		return r == '\t' || r == '\n' || r == '\r'
	}
	return r != 0xFFFE && r != 0xFFFF
}
