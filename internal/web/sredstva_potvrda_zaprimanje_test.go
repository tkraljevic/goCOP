package web

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/pdfw"
	"gocop/internal/repository"
)

// xmlExcela su svi listovi i tekstovi preuzete tablice, jedan za drugim
func xmlExcela(t *testing.T, b []byte) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, f := range z.File {
		if !strings.HasPrefix(f.Name, "xl/worksheets/sheet") && f.Name != "xl/sharedStrings.xml" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		sirovo, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(sirovo)
	}
	return out.String()
}

// Potvrda ispisana poslije zaprimanja ista je kao pri slanju, a što je stiglo
// piše ispod potpisa: dio zaprimljen, ostatak otpisan kao manjak
func TestPotvrdaOstajeIstaPoslijeZaprimanja(t *testing.T) {
	o := novaOkolinaSredstava(t)
	ctx := context.Background()
	darda := &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: "Skladište Darda", Aktivno: true}
	if err := o.svc.SpremiSkladiste(ctx, upravaSredstava(), darda); err != nil {
		t.Fatal(err)
	}
	preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/skladista/"+o.sk.ID+"/promet", url.Values{"vrsta": {models.PrometPrijenos},
		"sredstvo": {"lopata"}, "kolicina": {"10"}, "na_skladiste": {darda.ID}, "dokument": {"OTP 3/26"}, "preuzeo": {"Vozač Vozačić"}, "nalozio": {"Naredba COP-a"}, "napomena": {"hitno"}}), "success")
	stize, err := o.svc.NaPutu(ctx, repository.FiltarPosiljki{})
	if err != nil || len(stize) != 1 {
		t.Fatalf("na putu: %+v %v", stize, err)
	}
	veza := stize[0].Slanje.VezaID
	pdf := func() string {
		return tekstPotvrde(t, o.zovi(t, upravaSredstava(), http.MethodGet, "/sredstva/promet/"+veza+"/potvrda.pdf", nil).Body.Bytes())
	}
	excel := func() string {
		return xmlExcela(t, o.zovi(t, upravaSredstava(), http.MethodGet, "/sredstva/promet/"+veza+"/potvrda.xlsx", nil).Body.Bytes())
	}
	pdfPrije, excelPrije := pdf(), excel()
	if strings.Contains(pdfPrije+excelPrije, "Zaprimanje, upisano") {
		t.Error("odlomak o zaprimanju prije zaprimanja")
	}

	put := "/sredstva/na-putu/" + veza
	o.osoba.FullName = "Ana Anić" // zaprima druga osoba
	preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, put, url.Values{"kolicina": {"6"}, "preuzeo": {"Ivo Ivić"}, "dokument": {"PR 8/26"}, "napomena": {"mokro."}}), "success")
	preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, put+"/manjak", url.Values{"razlog": {"palo s kamiona"}}), "success")

	const naslov = "Zaprimanje, upisano poslije slanja"
	if poslije := pdf(); poslije != "" {
		prije, zaprimanje, ima := strings.Cut(poslije, naslov)
		const podnozje = "Potvrda je složena"
		_, dno, _ := strings.Cut(zaprimanje, podnozje) // podnožje je na dnu lista, ispod odlomka
		if !ima || prije+podnozje+dno != pdfPrije {
			t.Errorf("potvrda prije zaprimanja:\n%s\nposlije:\n%s", pdfPrije, poslije)
		}
		ocekuj(t, "zaprimanje", zaprimanje, []string{"zaprimljeno 6 kom; preuzeo: Ivo Ivić; dokument: PR 8/26; napomena: mokro; upisao: Ana Anić", "nije stiglo 4 kom; manjak pri prijevozu: palo s kamiona"}, []string{"zaprimljeno 4", "Vozač Vozačić"})
	}
	poslije := excel()
	ocekuj(t, "Excel", poslije, []string{naslov, "zaprimljeno 6 kom; preuzeo: Ivo Ivić", "nije stiglo 4 kom", "OTP 3/26", "Vozač Vozačić", "hitno", "Upisao u program: Petra Perić"}, []string{"zaprimljeno 4"})
	if a, b := strings.Count(excelPrije, "Lopata"), strings.Count(poslije, "Lopata"); a != b {
		t.Errorf("stavki u Excelu prije %d, poslije %d", a, b)
	}
}

// Zahvat upisan odjednom nema zaprimanja: oba su retka na potvrdi
func TestPotvrdaBezPutaNemaZaprimanja(t *testing.T) {
	redci := []models.Promet{{Kolicina: -5, SkladisteID: "a"}, {Kolicina: 5, SkladisteID: "b"}}
	if slanje, zaprimanja := odvojiZaprimanja(redci); len(slanje) != 2 || zaprimanja != nil {
		t.Errorf("%+v %+v", slanje, zaprimanja)
	}
}

// Napomenu koju je upisao program potvrda izostavi, a duljina odlomka ne
// prelazi preko podnožja
func TestZaprimanjeNaPotvrdi(t *testing.T) {
	redci := []models.Promet{{Kolicina: -5, SkladisteID: "a", SkladisteNaziv: "Skladište Bilje", PremaSkladisteID: "b"},
		{Kolicina: 5, SkladisteID: "b", Jedinica: "kom", Napomena: "iz Skladište Bilje", UserName: "Ana Anić"}}
	_, zaprimanja := odvojiZaprimanja(redci)
	if s := tekstZaprimanja(zaprimanja); len(s) != 1 || strings.Contains(s[0], "Bilje") || !strings.Contains(s[0], "zaprimljeno 5 kom; upisao: Ana Anić") {
		t.Errorf("%v", s)
	}
	zaprimanja[0].Napomena = strings.Repeat("riječ ", 900)
	d := pdfw.Novi("proba", "goCOP")
	dolje := d.Dolje
	zaprimanjaPDF(d, zaprimanja)
	if d.Dolje != dolje || d.Y > d.H-d.Dolje {
		t.Errorf("odlomak završava na %v, dno je na %v", d.Y, d.H-d.Dolje)
	}
}
