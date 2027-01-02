package web

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	pngenc "image/png"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Popis dionica u Excelu kroz rukovatelja, na izmišljenom sektoru P: bez
// filtra idu sve dionice s vodomjerima, pragovima, ugroženim područjem i
// voditeljima; sektor, područje i pretraga sužavaju popis, ulaze u ime
// datoteke i u zaglavlje (VGO i centar sektora, „pretraga: …”). Logotip
// organizacije ide u datoteku samo kad je PNG. Kad se dionice ne čitaju,
// izvoz javlja grešku.
func TestIzvozPopisaDionicaKrozRukovatelja(t *testing.T) {
	o := novaOkolinaDionica(t)
	sektor, bp := "P", 1
	for ime, d := range map[string]models.Duty{
		"Luka Lukić": {Title: "Rukovoditelj dionice", Role: models.RoleSectionLeader, ScopeType: models.ScopeSection, SectorID: &sektor, AreaID: &bp, SectionCodes: "P.1.3", IsPrimary: true},
		"Mara Marić": {Title: "Zamjenik rukovoditelja dionice", Role: models.RoleSectionDeputy, ScopeType: models.ScopeSection, SectorID: &sektor, AreaID: &bp, SectionCodes: "P.1.3", IsPrimary: true},
	} {
		u := &models.User{ID: uuid.New(), Username: strings.ReplaceAll(strings.ToLower(ime), " ", ""), FullName: ime, IsActive: true}
		if err := o.korisnci.CreateUser(u, &d); err != nil {
			t.Fatal(err)
		}
	}
	izvoz := func(putanja, datoteka string) (string, []byte) {
		t.Helper()
		w := o.zovi(o.h.IzvoziPopisDionica, o.markOvl, dohvati(putanja), nil)
		if w.Code != http.StatusOK || w.Header().Get("Content-Disposition") != `attachment; filename="`+datoteka+`"` ||
			w.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
			t.Fatalf("%s: %d %v", putanja, w.Code, w.Header())
		}
		redci, err := procitajXLSX(w.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		var sve []string
		for _, r := range redci {
			sve = append(sve, strings.Join(r, "|"))
		}
		return strings.Join(sve, "\n"), w.Body.Bytes()
	}
	danas := time.Now().In(models.Zagreb).Format("02.01.2006.")

	// bez filtra: svih šest dionica, bez odjela i centra u zaglavlju
	list, sadrzaj := izvoz("/sections/dionice.xlsx", "dionice.xlsx")
	for _, treba := range []string{
		"6 dionica · stanje na dan " + danas + "\n",
		"SEKTOR E — RUBNI SLIV", "BP 3 — Mali sliv Rubnica", "BP 1 — Mali sliv Primjerica · Podcentar Primjerovo",
		"P.1.1|rijeka Primjerica, l.o. i d.o.; rkm 10+000 - 18+500; (8,500 km)|Primjerica|obje obale|rkm 10+000 – 18+500|8.5|8.5|1 / 1|Primjerovo (P 300 · R 350 · I 400 · IS 450)|Primjerovo i Probno Selo|",
		"|CS Probni (P 150 · R 180 · I 210); Primjerovo (P 300 · R 350 · I 400 · IS 450)|Ogledno|",
		"P.1.3|kanal Probni, l.o. i d.o.; km 0+000 - 6+100; (6,100 km)|Probni|obje obale|km 0+000 – 6+100|6.1||0 / 0|CS Probni (P 150 · R 180 · I 210)|Probno Selo|Luka Lukić|Mara Marić",
		"E.3.2|rijeka Rubnica, d.o.; rkm 12+000 - 20+000; (8,000 km)|Rubnica|desna obala|rkm 12+000 – 20+000|8||0 / 0|Rubno (P 200 · R 260 · I 320)|Rubno||",
		"ukupno BP 1|3 dionice||||21.1|8.5", "ukupno BP 2|1 dionica||||6|0", "ukupno sektor P|4 dionice||||27.1|8.5", "ukupno sektor E|2 dionice||||20|0",
	} {
		if !strings.Contains(list, treba) {
			t.Errorf("popis nema %q\n%s", treba, list)
		}
	}
	for _, neSmije := range []string{"VGO za Primjerski sliv", "COP Primjerovo", "pretraga:"} {
		if strings.Contains(list, neSmije) {
			t.Errorf("popis bez filtra ima %q", neSmije)
		}
	}
	if x := tekstXLSX(t, sadrzaj); strings.Contains(x, "xl/media/") || !strings.Contains(x, "Hrvatske vode ·  · POPIS ŠTIĆENIH DIONICA") {
		t.Error("bez logotipa i sektora: datoteka ima sliku ili podnožje nije bez centra")
	}

	// sektor, područje i pretraga: ime datoteke, zaglavlje sektora i podnaslov
	list, sadrzaj = izvoz("/sections/dionice.xlsx?sector=P&area=1&q=+Primjer+", "dionice-p-bp1.xlsx")
	for _, treba := range []string{
		"Hrvatske vode\nVGO za Primjerski sliv, Primjerovo\nCOP Primjerovo\n", "2 dionice · stanje na dan " + danas + " · pretraga: Primjer\n",
		"P.1.1|", "P.1.2|", "ukupno BP 1|2 dionice||||15|8.5", "ukupno sektor P|2 dionice||||15|8.5",
	} {
		if !strings.Contains(list, treba) {
			t.Errorf("sektor P, BP 1, pretraga: nema %q\n%s", treba, list)
		}
	}
	for _, neSmije := range []string{"P.1.3|", "P.2.1|", "E.3.1|", "SEKTOR E"} {
		if strings.Contains(list, neSmije) {
			t.Errorf("sektor P, BP 1, pretraga: ima %q", neSmije)
		}
	}
	if !strings.Contains(tekstXLSX(t, sadrzaj), "Hrvatske vode · COP Primjerovo · POPIS ŠTIĆENIH DIONICA") {
		t.Error("podnožje nema centar sektora")
	}
	if list, _ = izvoz("/sections/dionice.xlsx?sector=E", "dionice-e.xlsx"); !strings.Contains(list, "VGO za Rubni sliv, Rubno\nCOP Rubno\n") || strings.Contains(list, "P.1.1|") {
		t.Errorf("sektor E:\n%s", list)
	}
	// sektor kojeg nema i neispravno područje: prazan popis, ime po filtru
	if list, _ = izvoz("/sections/dionice.xlsx?sector=X&area=nije-broj", "dionice-x.xlsx"); !strings.Contains(list, "0 dionica · stanje na dan "+danas) || strings.Contains(list, "ukupno") {
		t.Errorf("nepoznat sektor:\n%s", list)
	}

	// logotip: PNG ide u datoteku, druga vrsta slike ne
	var png bytes.Buffer
	slika := image.NewRGBA(image.Rect(0, 0, 40, 16))
	draw.Draw(slika, slika.Bounds(), &image.Uniform{C: color.RGBA{R: 0x17, G: 0x3e, B: 0x74, A: 0xff}}, image.Point{}, draw.Src)
	if err := pngenc.Encode(&png, slika); err != nil {
		t.Fatal(err)
	}
	stari := models.Terms()
	t.Cleanup(func() { models.SetTerms(stari) })
	sLogom := stari
	sLogom.Logo, sLogom.LogoMime = png.Bytes(), "image/png"
	models.SetTerms(sLogom)
	if _, sadrzaj = izvoz("/sections/dionice.xlsx?area=2", "dionice-bp2.xlsx"); !strings.Contains(tekstXLSX(t, sadrzaj), png.String()) {
		t.Error("PNG logotip nije u datoteci")
	}
	sLogom.LogoMime = "image/jpeg"
	models.SetTerms(sLogom)
	if _, sadrzaj = izvoz("/sections/dionice.xlsx?area=2", "dionice-bp2.xlsx"); strings.Contains(tekstXLSX(t, sadrzaj), png.String()) {
		t.Error("logotip koji nije PNG ušao je u datoteku")
	}
	models.SetTerms(stari)

	// bez registra letvi stupac vodomjera ostaje prazan, ostalo je isto
	letve := o.h.stationService
	o.h.stationService = nil
	if list, _ = izvoz("/sections/dionice.xlsx?sector=P&area=2", "dionice-p-bp2.xlsx"); !strings.Contains(list, "|0 / 0||Ogledno||") || strings.Contains(list, "Oglednica (P 250") {
		t.Errorf("bez registra letvi:\n%s", list)
	}
	o.h.stationService = letve

	if err := o.exec(`ALTER TABLE sections RENAME TO nema_sections`); err != nil {
		t.Fatal(err)
	}
	w := o.zovi(o.h.IzvoziPopisDionica, o.markOvl, dohvati("/sections/dionice.xlsx"), nil)
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Popis dionica sada se ne da izvesti.") ||
		strings.Contains(w.Body.String(), "no such table") {
		t.Errorf("baza bez dionica: %d %s", w.Code, w.Body.String())
	}
}
