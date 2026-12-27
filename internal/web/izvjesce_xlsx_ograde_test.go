package web

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Excel historijata letve sadrži tablicu „Ograde uz nizove” istim redom i
// riječima kao stranica (izdavačeve i vlastite ograde), bez nje kad ograda
// nema, a tekst koji počinje znakom =, +, - ili @ ostaje običan tekst
// (inlineStr), nikad formula (<f>).
func TestExcelHistorijataOgradeUzNizove(t *testing.T) {
	granica := 100.0
	iz := probnoIzvjesce(t)
	iz.Dio = izvjesceHistorijat
	iz.Nizovi = []models.HidroNiz{
		{Izvor: "letva-hv", Velicina: "vodostaj", Od: "2001-03-22", Do: "2023-09-12",
			Napomena: "Mjerač bio zaleđen 2017."},
		{Izvor: "his2000", Velicina: "protok", Od: "1990-01-01", Do: "2020-12-31"},
	}
	iz.Station.OgradeNiza = []models.OgradaNiza{
		{Izvor: "letva-hv", Velicina: "vodostaj", Od: "2016-12-01", Do: "2017-02-15",
			Tekst: "=SUM(A1:A2) provjera"},
		{Izvor: "letva-hv", Velicina: "vodostaj", Od: "2018-01-01",
			Tekst: "+15 cm pomak nule"},
		{Izvor: "letva-hv", Velicina: "vodostaj", Do: "2010-05-01",
			Ispod: &granica, Tekst: "tlačna sonda na suhom"},
		{Izvor: "letva-hv", Velicina: "vodostaj",
			Tekst: "-20 cm odstupanje ljeti"},
		{Izvor: "his2000", Velicina: "protok",
			Tekst: "@provjeriti zimske vrijednosti"},
		{Izvor: "drugi-izvor", Velicina: "vodostaj",
			Tekst: "ne odnosi se na ove nizove"},
	}

	var b bytes.Buffer
	if err := KnjigaLetve(iz, ZaglavljeIzvoza{Organizacija: "Hrvatske vode"}).Zapisi(&b); err != nil {
		t.Fatalf("sastavljanje xlsx: %v", err)
	}
	redci, err := procitajXLSX(b.Bytes())
	if err != nil {
		t.Fatalf("čitanje xlsx: %v", err)
	}
	var sve []string
	for _, r := range redci {
		sve = append(sve, r...)
	}
	tekst := strings.Join(sve, "\n")

	for _, want := range []string{
		"Ograde uz nizove",
		"Veličina", "Izvor", "Razdoblje", "Što treba znati",
		"Mjerač bio zaleđen 2017. (iz izdanja)",
		"1.\u00a012.\u00a02016. – 15.\u00a02.\u00a02017.", "=SUM(A1:A2) provjera",
		"od 1.\u00a01.\u00a02018.", "+15 cm pomak nule",
		"do 1.\u00a05.\u00a02010.", "ispod 100: tlačna sonda na suhom",
		"-20 cm odstupanje ljeti",
		"1.\u00a01.\u00a01990. – 31.\u00a012.\u00a02020.", "@provjeriti zimske vrijednosti",
	} {
		if !strings.Contains(tekst, want) {
			t.Errorf("Excel nema %q", want)
		}
	}
	if strings.Contains(tekst, "ne odnosi se na ove nizove") {
		t.Error("ograda za drugi izvor završila je u tablici")
	}

	// Redoslijed: izdavačeva ograda ide prije vlastitih za isti niz
	if strings.Index(tekst, "Mjerač bio zaleđen 2017. (iz izdanja)") > strings.Index(tekst, "=SUM(A1:A2) provjera") {
		t.Error("izdavačeva ograda mora biti prije vlastite za isti niz")
	}

	// Nijedan tekst ograde (=, +, -, @) ne smije u XML-u postati formula (<f>)
	zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var sheetXML string
	for _, f := range zr.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			sheetXML = string(raw)
		}
	}
	if strings.Contains(sheetXML, "<f>") {
		t.Errorf("sheet1.xml sadrži element formule <f>")
	}
	for _, prefiks := range []string{"=SUM(A1:A2) provjera", "+15 cm pomak nule", "-20 cm odstupanje ljeti", "@provjeriti zimske vrijednosti"} {
		if !strings.Contains(sheetXML, `t="inlineStr"><is><t xml:space="preserve">`+prefiks+`</t></is>`) {
			t.Errorf("ćelija za %q nije zapisana kao inlineStr", prefiks)
		}
	}

	// 2. Bez ograda: tablice nema
	izBez := probnoIzvjesce(t)
	izBez.Dio = izvjesceHistorijat
	izBez.Nizovi = []models.HidroNiz{{Izvor: "his2000", Velicina: "vodostaj", Od: "2000-01-01", Do: "2020-12-31"}}
	izBez.Station.OgradeNiza = nil
	if strings.Contains(tekstKnjigeLetve(t, izBez), "Ograde uz nizove") {
		t.Error("tablica „Ograde uz nizove” stoji i kad letva nema ograda")
	}

	// 3. Zatvorena arhiva pri HTTP izvozu: izvoz svejedno uspijeva bez tablice ograda
	o := novaOkolinaStraniceLetve(t)
	zat, err := repository.OpenArhiva(o.arhivaPut)
	if err != nil {
		t.Fatal(err)
	}
	_ = zat.Close()
	o.h.SetArhiva(func() *repository.ArhivaRepository { return zat })
	id := o.letva.ID.String()
	w := dohvatiLetvu(t, o.h.IzvjesceLetveXLSX, "/stations/"+id+"/izvjesce.xlsx?dio=historijat", id, adminPaketa)
	if w.Code != http.StatusOK {
		t.Fatalf("Excel uz zatvorenu arhivu: status %d", w.Code)
	}
	redciZat, err := procitajXLSX(w.Body.Bytes())
	if err != nil {
		t.Fatalf("čitanje xlsx uz zatvorenu arhivu: %v", err)
	}
	var sveZat []string
	for _, r := range redciZat {
		sveZat = append(sveZat, r...)
	}
	if strings.Contains(strings.Join(sveZat, "\n"), "Ograde uz nizove") {
		t.Error("uz zatvorenu arhivu ne smije biti prazne tablice ograda")
	}
}
