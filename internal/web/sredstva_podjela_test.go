package web

import (
	"context"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/service"
)

// uKatalogu mijenja vodi li se vrsta prazno i napunjeno i vraća poruku o
// grešci, praznu kad je vrsta upisana
func (o *okolinaSredstava) uKatalogu(t *testing.T, vrstaID string, podjela bool) string {
	t.Helper()
	_, greska := preusmjerenjeSredstava(t, o.obrazacVrste(t, vrstaID, podjela), "error")
	return greska
}

// obrazacVrste šalje obrazac vrste kako ga šalje stranica Katalog vrsta
func (o *okolinaSredstava) obrazacVrste(t *testing.T, vrstaID string, podjela bool) *httptest.ResponseRecorder {
	t.Helper()
	v, err := o.svc.Vrsta(context.Background(), vrstaID)
	if err != nil || v == nil {
		t.Fatalf("vrsta %s: %v", vrstaID, err)
	}
	obrazac := url.Values{"naziv": {v.Naziv}, "grupa": {v.Grupa}, "jedinica": {v.Jedinica}, "aktivna": {"1"}}
	if podjela {
		obrazac.Set("oblici", "vrece")
	}
	return o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/katalog/"+vrstaID, obrazac)
}

// zaliha je stanje vrste u skladištu po oblicima
func (o *okolinaSredstava) zaliha(t *testing.T, vrstaID string) map[string]float64 {
	t.Helper()
	stanje, err := o.svc.StanjeSkladista(context.Background(), o.sk.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, sv := range stanje {
		if sv.Vrsta.ID == vrstaID {
			return sv.PoOblicima
		}
	}
	return nil
}

// Obrazac inventure zna stajati otvoren dok se broji. Ako se u međuvremenu u
// katalogu uključi podjela na prazno i napunjeno, prebrojano se ne gubi i
// roba se ne knjiži još jednom.
func TestInventuraOtvorenaPrijeUkljucivanjaPodjele(t *testing.T) {
	o := novaOkolinaSredstava(t)
	if g := o.uKatalogu(t, "lopata", true); g != "" {
		t.Fatal(g)
	}
	_, greska := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/popisi", url.Values{
		"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "zakljuci": {"1"}, "u:lopata:": {"11"}, "k:lopata:": {"12"},
		"u:vrece-50x80:PRAZNO": {"100"}, "k:vrece-50x80:PRAZNO": {"100"}, "u:vrece-50x80:PUNJENO": {""}}), "error")
	if greska != "" {
		t.Fatal(greska)
	}
	if z := o.zaliha(t, "lopata"); len(z) != 2 || z[models.OblikPrazno] != 11 || z[models.OblikPunjeno] != 0 {
		t.Errorf("lopate poslije inventure: %v, očekivano 11 praznih", z)
	}
	if z := o.zaliha(t, "vrece-50x80"); z[models.OblikPrazno] != 100 {
		t.Errorf("vreće poslije inventure: %v, očekivano 100 praznih", z)
	}
}

// redciExcela čita .xlsx s adrese; ćelije retka odvojene su uspravnom crtom
func (o *okolinaSredstava) redciExcela(t *testing.T, adresa string) string {
	t.Helper()
	w := o.zovi(t, upravaSredstava(), http.MethodGet, adresa, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", adresa, w.Code, w.Body.String())
	}
	redci, err := procitajXLSX(w.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range redci {
		out = append(out, strings.Join(r, "|"))
	}
	return strings.Join(out, "\n")
}

// Promet upisan prije nego što se vrsta počela voditi prazno i napunjeno
// pokazuje se kao prazno u knjizi prometa i u Excelu, isto kao u stanju
// skladišta. Potvrda ostaje kakva je bila, bez oblika, i kad se roba zaprimi
// poslije izmjene.
func TestStariPrometPokazujeSeKaoPrazno(t *testing.T) {
	o := novaOkolinaSredstava(t)
	o.h.tmpl = func(stranica string) *template.Template { return predlozakStranice(t, stranica) }
	izdano, err := o.svc.Provedi(context.Background(), o.osoba, upravaSredstava(), service.Zahvat{Vrsta: models.PrometIzdano, SkladisteID: o.sk.ID,
		VrstaID: "lopata", Kolicina: 2, AreaID: 34, SectionCode: "B.34.1"})
	if err != nil {
		t.Fatal(err)
	}
	knjiga := func() string {
		w := o.zovi(t, upravaSredstava(), http.MethodGet, "/sredstva/promet?sektor=B&vrsta=lopata", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("knjiga prometa: %d", w.Code)
		}
		return w.Body.String()
	}
	potvrda := func() string {
		adresa := "/sredstva/promet/" + izdano[0].VezaID + "/potvrda"
		pdf := o.zovi(t, upravaSredstava(), http.MethodGet, adresa+".pdf", nil)
		if pdf.Code != http.StatusOK {
			t.Fatalf("PDF potvrde: %d", pdf.Code)
		}
		return o.redciExcela(t, adresa+".xlsx") + "\n" + tekstPotvrde(t, pdf.Body.Bytes())
	}
	ispisana := potvrda()
	if !strings.Contains(ispisana, "1.|Lopata||kom|2") {
		t.Errorf("potvrda dok se vrsta vodi zajedno:\n%s", ispisana)
	}
	const uKnjizi = `Lopata <span class="reg-card-sub">prazno</span>`
	if strings.Contains(knjiga(), uKnjizi) {
		t.Error("vrsta koja se vodi zajedno ima oblik u knjizi prometa")
	}
	if g := o.uKatalogu(t, "lopata", true); g != "" {
		t.Fatal(g)
	}
	if n := strings.Count(knjiga(), uKnjizi); n != 2 {
		t.Errorf("knjiga prometa pokazuje prazno uz %d zahvata, očekivano 2", n)
	}
	if excel := o.redciExcela(t, "/sredstva/promet.xlsx?sektor=B&vrsta=lopata"); !strings.Contains(excel, "|Lopata|prazno|-2|kom") || !strings.Contains(excel, "|Lopata|prazno|12|kom") {
		t.Errorf("Excel prometa:\n%s", excel)
	}
	if p := potvrda(); p != ispisana {
		t.Errorf("potvrda poslije izmjene:\n%s\nprije:\n%s", p, ispisana)
	}
	if _, err := o.svc.Zaprimi(context.Background(), o.osoba, upravaSredstava(), service.Zaprimanje{VezaID: izdano[0].VezaID, Kolicina: 2}); err != nil {
		t.Fatal(err)
	}
	if p := potvrda(); strings.Count(p, "|Lopata|") != 1 || !strings.Contains(p, "1.|Lopata||kom|2") || strings.Contains(p, "prazno") {
		t.Errorf("stavka potvrde poslije zaprimanja:\n%s", p)
	}
}

// Potvrda je možda već ispisana i potpisana. Kad se vrsta počne voditi
// zajedno, stari zahvati u knjizi prometa, na potvrdi i u Excelu izgledaju
// isto kao prije: izdano napunjeno ostaje napunjeno.
func TestStaraPotvrdaIstaKadSePodjelaIskljuci(t *testing.T) {
	o := novaOkolinaSredstava(t)
	o.h.tmpl = func(stranica string) *template.Template { return predlozakStranice(t, stranica) }
	ctx := context.Background()
	veze := map[string]string{}
	zahvat := func(vrsta, oblik string, k float64, naTeren bool) {
		t.Helper()
		z := service.Zahvat{Vrsta: vrsta, SkladisteID: o.sk.ID, VrstaID: "vrece-50x80", Oblik: oblik, Kolicina: k}
		if naTeren {
			z.AreaID, z.SectionCode = 34, "B.34.1"
		}
		redci, err := o.svc.Provedi(ctx, o.osoba, upravaSredstava(), z)
		if err != nil {
			t.Fatal(err)
		}
		veze[vrsta] = redci[0].VezaID
	}
	zahvat(models.PrometPunjenje, "", 40, false)
	zahvat(models.PrometIzdano, models.OblikPunjeno, 40, true)
	if _, err := o.svc.Zaprimi(ctx, o.osoba, upravaSredstava(), service.Zaprimanje{VezaID: veze[models.PrometIzdano], Kolicina: 40}); err != nil {
		t.Fatal(err)
	}
	zahvat(models.PrometUtrosak, models.OblikPunjeno, 40, true)
	zahvat(models.PrometOtpis, models.OblikPrazno, 60, false)

	ispisi := func() map[string]string {
		t.Helper()
		out := map[string]string{"Excel prometa": o.redciExcela(t, "/sredstva/promet.xlsx?sektor=B&vrsta=vrece-50x80")}
		for ime, adresa := range map[string]string{"knjiga prometa": "/sredstva/promet?sektor=B&vrsta=vrece-50x80", "PDF potvrde": "/sredstva/promet/" + veze[models.PrometIzdano] + "/potvrda.pdf"} {
			w := o.zovi(t, upravaSredstava(), http.MethodGet, adresa, nil)
			if w.Code != http.StatusOK {
				t.Fatalf("%s: %d", ime, w.Code)
			}
			out[ime] = w.Body.String()
		}
		out["PDF potvrde"] = tekstPotvrde(t, []byte(out["PDF potvrde"]))
		for vrsta, veza := range veze {
			out["potvrda "+vrsta] = o.redciExcela(t, "/sredstva/promet/"+veza+"/potvrda.xlsx")
		}
		return out
	}
	prije := ispisi()
	if g := o.uKatalogu(t, "vrece-50x80", false); g != "" {
		t.Fatal(g)
	}
	poslije := ispisi()
	for ime, tekst := range prije {
		if poslije[ime] != tekst {
			t.Errorf("%s nije isto kao prije isključivanja podjele:\n%s\nprije:\n%s", ime, poslije[ime], tekst)
		}
	}
	for ime, sadrzi := range map[string]string{
		"potvrda " + models.PrometIzdano: "1.|Vreće 50x80 cm|napunjeno|kom|40",
		"Excel prometa":                  "|Vreće 50x80 cm|napunjeno|-40|kom",
		"knjiga prometa":                 `Vreće 50x80 cm <span class="reg-card-sub">napunjeno</span>`,
	} {
		if !strings.Contains(poslije[ime], sadrzi) {
			t.Errorf("%s nema %q:\n%s", ime, sadrzi, poslije[ime])
		}
	}
	if pdf := poslije["PDF potvrde"]; pdf != "" && !strings.Contains(pdf, "1. Vreće 50x80 cm napunjeno kom 40") {
		t.Errorf("PDF potvrde:\n%s", pdf)
	}
}

// Kad se podjela opet uključi, a praznih je u međuvremenu otpisano više nego
// što ih je bilo, vrsta se upiše, a poruka kaže gdje je minus i što napraviti
func TestKatalogUpozoravaNaManjeOdNule(t *testing.T) {
	o := novaOkolinaSredstava(t)
	uspjeh := func(podjela bool) string {
		t.Helper()
		_, poruka := preusmjerenjeSredstava(t, o.obrazacVrste(t, "lopata", podjela), "success")
		return poruka
	}
	zahvat := func(vrsta string, k float64) {
		t.Helper()
		if _, err := o.svc.Provedi(context.Background(), o.osoba, upravaSredstava(), service.Zahvat{Vrsta: vrsta, SkladisteID: o.sk.ID, VrstaID: "lopata", Kolicina: k}); err != nil {
			t.Fatal(err)
		}
	}
	if p := uspjeh(true); p != "Vrsta „Lopata” je upisana." {
		t.Errorf("poruka bez minusa: %q", p)
	}
	zahvat(models.PrometPunjenje, 5)
	if _, err := o.baza.Exec(`UPDATE mts_vrste SET oblici = '[]' WHERE id = 'lopata'`); err != nil { // isključeno na drugom računalu
		t.Fatal(err)
	}
	zahvat(models.PrometOtpis, 12)
	if p := uspjeh(true); p != "Vrsta „Lopata” je upisana. Stanje je po knjizi manje od nule: u skladištu „Skladište Bilje” prazno -5 kom. "+
		"Riješi to inventurom: upiši koliko je u skladištu stvarno prebrojano i zaključi je. Ako u skladištu nema ničega, a po knjizi robe još ima, prvo je otpiši." {
		t.Errorf("poruka uz minus: %q", p)
	}
	if v, err := o.svc.Vrsta(context.Background(), "lopata"); err != nil || !v.ImaOblike() {
		t.Errorf("podjela nije uključena: %+v, %v", v, err)
	}
	if _, err := o.baza.Exec(`ALTER TABLE mts_promet RENAME TO mts_promet_drugo`); err != nil {
		t.Fatal(err)
	}
	if p := uspjeh(true); p != "Vrsta „Lopata” je upisana. Stanje po skladištima nije se dalo pročitati, pa provjeri je li negdje manje od nule." {
		t.Errorf("poruka bez stanja: %q", p)
	}
}

// Uprava u katalogu ne može isključiti podjelu dok robe ima, a poruka je na
// stranici kataloga
func TestKatalogNeIskljucujePodjeluDokRobeIma(t *testing.T) {
	o := novaOkolinaSredstava(t)
	if g := o.uKatalogu(t, "vrece-50x80", false); !strings.Contains(g, "prazno u skladištu „Skladište Bilje” 100 ") {
		t.Errorf("poruka: %q", g)
	}
	if v, err := o.svc.Vrsta(context.Background(), "vrece-50x80"); err != nil || !v.ImaOblike() {
		t.Errorf("podjela je ipak isključena: %+v, %v", v, err)
	}
	if g := o.uKatalogu(t, "jumbo-vrece", false); g != "" {
		t.Errorf("vrsta bez robe: %q", g)
	}
}
