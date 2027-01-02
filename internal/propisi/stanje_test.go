package propisi

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Slaganje stanja iz potvrda članaka (izvedba stanja, 30. 11. 2026.), na
// izmišljenom zakonu iz primjena_test.go i izmišljenim izmjenama.

var (
	nnStanjaA = models.IzdanjeNN{Godina: 2026, Broj: 47, Akt: 808}
	nnStanjaB = models.IzdanjeNN{Godina: 2026, Broj: 80, Akt: 1201}
)

// propisZaStanje je izmišljeni zakon kao zapis propisa
func propisZaStanje(t *testing.T) models.Propis {
	t.Helper()
	p := *osnovaZaPrimjenu(t)
	p.ID, p.DatumObjave, p.StupaNaSnagu = "nn-2026-12-201", "2026-03-02", "2026-03-10"
	return p
}

// izmjenaZaStanje je izmišljena izmjena zakona p od zadanih članaka, s
// uputama prepoznatima kao u pravoj izmjeni
func izmjenaZaStanje(t *testing.T, p models.Propis, nn models.IzdanjeNN, objava, stupa string, clanci ...[]string) models.IzmjenaPropisa {
	t.Helper()
	var tekst []string
	for i, retci := range clanci {
		tekst = append(append(tekst, fmt.Sprintf("Članak %d.", i+1)), retci...)
	}
	d := Podijeli(ProcitajTekst(strings.Join(tekst, "\n")).Odlomci).Dijelovi
	u, upozorenja := PoveziSOsnovom(PrepoznajUpute(d), &p)
	if len(upozorenja) != 0 {
		t.Fatalf("povezivanje: %+v", upozorenja)
	}
	return models.IzmjenaPropisa{ID: p.ID + "-izmjena-" + nn.ID(), PropisID: p.ID, NN: nn, DatumObjave: objava,
		StupaNaSnagu: stupa, Dijelovi: d, Upute: u}
}

// dvijeIzmjene: A briše riječi u članku 3. i cijeli članak 4., B mijenja
// riječi u članku 1. i dodaje članak 3.a
func dvijeIzmjene(t *testing.T, p models.Propis) (a, b models.IzmjenaPropisa) {
	t.Helper()
	a = izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "2026-06-09",
		[]string{"U članku 3. stavku 1. riječi: »i noću« brišu se."},
		[]string{"Članak 4. briše se."})
	b = izmjenaZaStanje(t, p, nnStanjaB, "2026-08-24", "2026-09-01",
		[]string{"U članku 1. stavku 1. riječi: »rijeku Primjericu« zamjenjuju se riječima: »rijeke Primjericu i Oglednicu«."},
		[]string{"Iza članka 3. dodaje se članak 3.a koji glasi:", "»Članak 3.a", "Čuvar nasipa jednom tjedno piše izvješće.«."})
	return a, b
}

// prihvati potvrđuje prijedlog programa za svaki dio koji čeka
func prihvati(cekaju []CekaPotvrdu, propisID string) []models.PotvrdaClanka {
	var out []models.PotvrdaClanka
	for _, c := range cekaju {
		pt := models.PotvrdaClanka{ID: models.IDPotvrde(c.IzmjenaID, c.Oznaka), PropisID: propisID, IzmjenaID: c.IzmjenaID,
			Oznaka: c.Oznaka, Potvrdio: "Pero Perić", PotvrdioID: "pperic", OtisakIzmjene: c.OtisakIzmjene, OtisakPrije: c.OtisakPrije}
		if c.Prijedlog == nil {
			pt.Brisan = true
		} else {
			pt.Dio = *c.Prijedlog
		}
		out = append(out, pt)
	}
	return out
}

func oznakeCekanja(cc []CekaPotvrdu) string {
	var out []string
	for _, c := range cc {
		out = append(out, c.Oznaka)
	}
	return strings.Join(out, " ")
}

func oznakeStanja(dd []DioStanja) string {
	var out []string
	for _, d := range dd {
		o := d.Dio.Oznaka
		if d.Brisan {
			o += "(" + d.Natpis() + ")"
		}
		out = append(out, o)
	}
	return strings.Join(out, " ")
}

func dioStanja(t *testing.T, s StanjePropisa, oznaka string) DioStanja {
	t.Helper()
	if i := s.indeks(oznaka); i >= 0 {
		return s.Dijelovi[i]
	}
	t.Fatalf("u stanju nema dijela %s: %s", oznaka, oznakeStanja(s.Dijelovi))
	return DioStanja{}
}

// Stanje kroz dvije izmjene: dok dio čeka potvrdu, stanje ga drži kakav je
// bio i nije potvrđeno. Potvrđen prijedlog ide na stanje, brisan članak
// ostaje kao redak „brisan NN 47/26”, ispravljen članak nosi tekst
// administratora, a novi članak dolazi iza svog sidra. Izmjene idu redom
// stupanja na snagu, bez obzira na red u popisu.
func TestStanjeKrozDvijeIzmjene(t *testing.T) {
	p := propisZaStanje(t)
	a, b := dvijeIzmjene(t, p)
	izmjene := []models.IzmjenaPropisa{b, a}
	izvorne := "glava-i clanak-1 clanak-2 glava-ii clanak-3 clanak-4 clanak-5"

	s := SloziStanje(p, izmjene, nil, 0)
	if !s.Potvrdeno || s.Izmjena != nil || s.VrijediOd != "2026-03-10" || oznakeStanja(s.Dijelovi) != izvorne {
		t.Fatalf("izvorni tekst: %+v", s)
	}

	s = SloziStanje(p, izmjene, nil, 1)
	if s.Potvrdeno || s.Izmjena.ID != a.ID || s.VrijediOd != "2026-06-09" || oznakeCekanja(s.Cekaju) != "clanak-3 clanak-4" {
		t.Fatalf("nepotvrđena A: potvrđeno %v, izmjena %s, od %s, čekaju %s", s.Potvrdeno, s.Izmjena.ID, s.VrijediOd, oznakeCekanja(s.Cekaju))
	}
	if oznakeStanja(s.Dijelovi) != izvorne || !strings.Contains(ispisDijela(dioStanja(t, s, "clanak-3").Dio), "i noću") {
		t.Errorf("nepotvrđen članak promijenio je stanje: %s", oznakeStanja(s.Dijelovi))
	}
	if c := s.Cekaju[1]; c.Prijedlog != nil || c.Izmjena != nnStanjaA {
		t.Errorf("članak 4. treba čekati brisanje: %+v", c)
	}
	if c := s.Cekaju[0]; c.Prijedlog == nil || strings.Contains(ispisDijela(*c.Prijedlog), "i noću") {
		t.Errorf("prijedlog članka 3.: %+v", c.Prijedlog)
	}
	potvrde := prihvati(s.Cekaju, p.ID)

	s = SloziStanje(p, izmjene, potvrde, 1)
	if !s.Potvrdeno || oznakeStanja(s.Dijelovi) != "glava-i clanak-1 clanak-2 glava-ii clanak-3 clanak-4(brisan NN 47/26) clanak-5" {
		t.Fatalf("potvrđena A: %v %s", s.Potvrdeno, oznakeStanja(s.Dijelovi))
	}
	if d := dioStanja(t, s, "clanak-4"); d.Dio.Stavci != nil || d.Dio.Naslov != "" || d.Dio.Broj != "4." || d.IzmjenaID != a.ID {
		t.Errorf("brisan članak: %+v", d)
	}
	if d := dioStanja(t, s, "clanak-3"); strings.Contains(ispisDijela(d.Dio), "i noću") || d.Izmjena != nnStanjaA {
		t.Errorf("članak 3. nakon A:\n%s", ispisDijela(d.Dio))
	}
	if d := dioStanja(t, s, "clanak-2"); d.Izmjena != (models.IzdanjeNN{}) || d.Natpis() != "" {
		t.Errorf("nedirnut članak nosi izmjenu: %+v", d)
	}

	s = SloziStanje(p, izmjene, potvrde, 2)
	if s.Potvrdeno || s.Izmjena.ID != b.ID || s.VrijediOd != "2026-09-01" || oznakeCekanja(s.Cekaju) != "clanak-1 clanak-3a" {
		t.Fatalf("nepotvrđena B: %v %s, čekaju %s", s.Potvrdeno, s.VrijediOd, oznakeCekanja(s.Cekaju))
	}
	ispravak := prihvati(s.Cekaju[:1], p.ID)[0]
	ispravak.Ispravljeno = true
	ispravak.Dio.Stavci = []models.StavakPropisa{{Oznaka: "(1)", Tekst: "Ovim se Zakonom uređuje čuvanje nasipa uz Primjericu i Oglednicu."}}
	potvrde = append(potvrde, ispravak)

	s = SloziStanje(p, izmjene, potvrde, 2)
	if s.Potvrdeno || oznakeCekanja(s.Cekaju) != "clanak-3a" || s.Cekaju[0].Prijedlog == nil {
		t.Fatalf("B s ispravljenim člankom 1.: čekaju %s", oznakeCekanja(s.Cekaju))
	}
	if d := dioStanja(t, s, "clanak-1"); ispisDijela(d.Dio) != "# Predmet zakona\n(1) Ovim se Zakonom uređuje čuvanje nasipa uz Primjericu i Oglednicu." || d.IzmjenaID != b.ID {
		t.Errorf("ispravljen članak 1.:\n%s", ispisDijela(d.Dio))
	}
	potvrde = append(potvrde, prihvati(s.Cekaju, p.ID)...)

	s = SloziStanje(p, izmjene, potvrde, 2)
	zeli := "glava-i clanak-1 clanak-2 glava-ii clanak-3 clanak-3a clanak-4(brisan NN 47/26) clanak-5"
	if !s.Potvrdeno || oznakeStanja(s.Dijelovi) != zeli {
		t.Fatalf("potvrđena B: %v %s", s.Potvrdeno, oznakeStanja(s.Dijelovi))
	}
	if d := dioStanja(t, s, "clanak-3a"); ispisDijela(d.Dio) != "# \nČuvar nasipa jednom tjedno piše izvješće." || d.Dio.Roditelj != "glava-ii" {
		t.Errorf("novi članak 3.a:\n%s", ispisDijela(d.Dio))
	}
	if d := dioStanja(t, s, "clanak-3"); strings.Contains(ispisDijela(d.Dio), "i noću") || d.Izmjena != nnStanjaA {
		t.Errorf("članak 3. nakon B (sidro novog članka ostaje iz A): %+v", d)
	}

	if x := SloziStanje(p, izmjene, potvrde, 99); oznakeStanja(x.Dijelovi) != zeli || x.Izmjena.ID != b.ID {
		t.Errorf("stanje iza zadnje izmjene: %s", oznakeStanja(x.Dijelovi))
	}
	if x := SloziStanje(p, izmjene, potvrde, -1); oznakeStanja(x.Dijelovi) != izvorne || x.Izmjena != nil {
		t.Errorf("stanje prije izvornog: %s", oznakeStanja(x.Dijelovi))
	}
}

// Kad izmjena nema, izvorni tekst je važeći tekst; bez dana stupanja stanje
// vrijedi od objave.
func TestStanjeBezIzmjena(t *testing.T) {
	p := propisZaStanje(t)
	p.StupaNaSnagu = ""
	s := SloziStanje(p, nil, nil, 3)
	if !s.Potvrdeno || s.Izmjena != nil || s.VrijediOd != "2026-03-02" || len(s.Dijelovi) != len(p.Dijelovi) {
		t.Errorf("stanje bez izmjena: %+v", s)
	}
}

// Izmjene idu redom stupanja na snagu, bez dana stupanja po danu objave, a
// u istom danu po izdanju Narodnih novina; ulazni popis ostaje isti.
func TestRedIzmjena(t *testing.T) {
	izmjene := []models.IzmjenaPropisa{
		{ID: "c", StupaNaSnagu: "2026-09-01", NN: models.IzdanjeNN{Godina: 2026, Broj: 80, Akt: 2}},
		{ID: "b", StupaNaSnagu: "2026-09-01", NN: models.IzdanjeNN{Godina: 2026, Broj: 80, Akt: 1}},
		{ID: "a", DatumObjave: "2026-06-01", NN: models.IzdanjeNN{Godina: 2026, Broj: 90, Akt: 1}},
		{ID: "d", StupaNaSnagu: "2026-09-01", NN: models.IzdanjeNN{Godina: 2026, Broj: 81, Akt: 1}},
	}
	var red []string
	for _, iz := range RedIzmjena(izmjene) {
		red = append(red, iz.ID)
	}
	if strings.Join(red, "") != "abcd" || izmjene[0].ID != "c" {
		t.Errorf("red izmjena %v, ulaz %s", red, izmjene[0].ID)
	}
}

// Potvrda drugog propisa i potvrda izmjene koje nema ne mijenjaju stanje,
// potvrda brisanja dijela kojeg nema ne dodaje ništa, a potvrđen dio kojeg
// nema ni u prijedlogu ide na kraj.
func TestStanjeNeobicnePotvrde(t *testing.T) {
	p := propisZaStanje(t)
	a, _ := dvijeIzmjene(t, p)
	potvrde := []models.PotvrdaClanka{
		{PropisID: "nn-1999-1-1", IzmjenaID: a.ID, Oznaka: "clanak-1", Brisan: true},
		{PropisID: p.ID, IzmjenaID: p.ID + "-izmjena-nema", Oznaka: "clanak-2", Brisan: true},
		{PropisID: p.ID, IzmjenaID: a.ID, Oznaka: "clanak-9", Brisan: true},
		{PropisID: p.ID, IzmjenaID: a.ID, Oznaka: "prilog-1", Dio: models.DioPropisa{Vrsta: models.DioPrilog, Naslov: "Prilog 1."}},
	}
	for i := range potvrde {
		potvrde[i].OtisakIzmjene, potvrde[i].OtisakPrije, _ = OtisciPotvrde(p, []models.IzmjenaPropisa{a}, nil, a.ID, potvrde[i].Oznaka)
	}
	s := SloziStanje(p, []models.IzmjenaPropisa{a}, potvrde, 1)
	if got := oznakeStanja(s.Dijelovi); got != "glava-i clanak-1 clanak-2 glava-ii clanak-3 clanak-4 clanak-5 prilog-1" {
		t.Errorf("stanje s neobičnim potvrdama: %s", got)
	}
	if s.Potvrdeno || oznakeCekanja(s.Cekaju) != "clanak-3 clanak-4" {
		t.Errorf("čekaju %s", oznakeCekanja(s.Cekaju))
	}
}

// Uputa koju program ne primijeni čeka potvrdu s napomenom, a uputa za
// cijeli tekst dira dijelove koje je promijenila.
func TestStanjeNapomeneICijeliTekst(t *testing.T) {
	p := propisZaStanje(t)
	iz := izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "",
		[]string{"U članku 3. stavku 1. druga rečenica briše se."},
		[]string{"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »Nadzor« zamjenjuju se riječima: »Pregled«."})
	s := SloziStanje(p, []models.IzmjenaPropisa{iz}, nil, 1)
	if s.VrijediOd != "2026-06-01" || oznakeCekanja(s.Cekaju) != "clanak-3 clanak-4" {
		t.Fatalf("od %s, čekaju %s", s.VrijediOd, oznakeCekanja(s.Cekaju))
	}
	if n := s.Cekaju[0].Napomene; len(n) != 1 || n[0] != napomenaRecenica {
		t.Errorf("napomene članka 3.: %v", n)
	}
	if c := s.Cekaju[1]; len(c.Napomene) != 0 || c.Prijedlog == nil || !strings.Contains(ispisDijela(*c.Prijedlog), "Pregled") {
		t.Errorf("članak 4. iz upute za cijeli tekst: %+v", c)
	}
}

// Novi dio kojem u stanju nema nijednog dijela koji mu u prijedlogu
// prethodi ide na početak.
func TestMjestoNovogDijela(t *testing.T) {
	s := StanjePropisa{Dijelovi: []DioStanja{{Dio: models.DioPropisa{Oznaka: "clanak-2"}}}}
	prijedlog := []models.DioPropisa{{Oznaka: "clanak-1"}, {Oznaka: "clanak-2"}}
	if i := s.mjestoZa("clanak-1", prijedlog); i != 0 {
		t.Errorf("mjesto prvog dijela %d", i)
	}
	if i := s.mjestoZa("clanak-9", prijedlog); i != 1 {
		t.Errorf("mjesto dijela izvan prijedloga %d", i)
	}
}

// Odluke (30. 11. 2026.) uz potvrde: potvrda je zastarjela kad se poslije
// promijene upute izmjene ili tekst dijela u prethodnom stanju. Zastarjela
// potvrda ne ide na stanje, a dio čeka potvrdu uz staru potvrdu, i kad ga
// izmjena više ne dira.
func TestZastarjelaPotvrda(t *testing.T) {
	p := propisZaStanje(t)
	a := izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "2026-06-09",
		[]string{"U članku 3. stavku 1. riječi: »i noću« brišu se."},
		[]string{"Članak 4. briše se."})
	b := izmjenaZaStanje(t, p, nnStanjaB, "2026-08-24", "2026-09-01",
		[]string{"U članku 3. stavku 3. broj: »9« zamjenjuje se brojem: »15«."})
	izmjene := []models.IzmjenaPropisa{a, b}
	potvrde := prihvati(SloziStanje(p, izmjene, nil, 1).Cekaju, p.ID)
	potvrde = append(potvrde, prihvati(SloziStanje(p, izmjene, potvrde, 2).Cekaju, p.ID)...)
	if s := SloziStanje(p, izmjene, potvrde, 2); !s.Potvrdeno {
		t.Fatalf("sve potvrđeno, a čekaju %s", oznakeCekanja(s.Cekaju))
	}

	// ispravak članka 3. iz A mijenja tekst na koji se odnosi potvrda iz B
	ispravak := potvrde[0]
	ispravak.Ispravljeno = true
	ispravak.Dio.Stavci = append([]models.StavakPropisa(nil), ispravak.Dio.Stavci...)
	ispravak.Dio.Stavci[0].Tekst = "(1) Čuvar obilazi nasip svaki dan, i za praznika."
	ispravljene := append([]models.PotvrdaClanka{ispravak}, potvrde[1:]...)
	s := SloziStanje(p, izmjene, ispravljene, 2)
	if s.Potvrdeno || oznakeCekanja(s.Cekaju) != "clanak-3" {
		t.Fatalf("nakon ispravka u A čekaju %s", oznakeCekanja(s.Cekaju))
	}
	c := s.Cekaju[0]
	if !c.Zastarjela || c.StaraPotvrda == nil || c.StaraPotvrda.IzmjenaID != b.ID || c.IzmjenaID != b.ID || c.Prijedlog == nil {
		t.Errorf("zastarjela potvrda članka 3. iz B: %+v", c)
	}
	if d := dioStanja(t, s, "clanak-3"); d.IzmjenaID != a.ID || !strings.Contains(ispisDijela(d.Dio), "za praznika") || strings.Contains(ispisDijela(d.Dio), "15 dana") {
		t.Errorf("članak 3. mora ostati iz ispravka u A:\n%s", ispisDijela(d.Dio))
	}
	if !strings.Contains(ispisDijela(*c.Prijedlog), "za praznika") || !strings.Contains(ispisDijela(*c.Prijedlog), "15 dana") {
		t.Errorf("novi prijedlog članka 3. iz B:\n%s", ispisDijela(*c.Prijedlog))
	}

	// izmjena A poslije učitana bez brisanja članka 4.: obje potvrde iz A zastare
	a.Upute = a.Upute[:1]
	a.Upute[0].Novi = "ni noću"
	a.Upute[0].Vrsta = models.UputaZamjenaRijeci
	s = SloziStanje(p, []models.IzmjenaPropisa{a, b}, potvrde, 1)
	if oznakeCekanja(s.Cekaju) != "clanak-3 clanak-4" || !s.Cekaju[0].Zastarjela || !s.Cekaju[1].Zastarjela || s.Cekaju[1].Prijedlog == nil {
		t.Fatalf("nakon promjene uputa A čekaju %+v", s.Cekaju)
	}
	if got := oznakeStanja(s.Dijelovi); got != "glava-i clanak-1 clanak-2 glava-ii clanak-3 clanak-4 clanak-5" {
		t.Errorf("zastarjele potvrde promijenile su stanje: %s", got)
	}
}

// Otisci potvrde izmjene koje nema ne postoje; potvrda s otiscima iz
// OtisciPotvrde je važeća.
func TestOtisciPotvrde(t *testing.T) {
	p := propisZaStanje(t)
	a, b := dvijeIzmjene(t, p)
	if _, _, ok := OtisciPotvrde(p, []models.IzmjenaPropisa{a, b}, nil, "nema", "clanak-1"); ok {
		t.Error("otisci izmjene koje nema")
	}
	oi, op, ok := OtisciPotvrde(p, []models.IzmjenaPropisa{b, a}, nil, b.ID, "clanak-3a")
	if !ok || oi != OtisakUputa(b.Upute) || op != OtisakDijela(nil) {
		t.Errorf("otisci novog članka iz B: %s %s %v", oi, op, ok)
	}
	c := SloziStanje(p, []models.IzmjenaPropisa{a, b}, nil, 1).Cekaju[0]
	if oi, op, _ := OtisciPotvrde(p, []models.IzmjenaPropisa{a, b}, nil, a.ID, c.Oznaka); oi != c.OtisakIzmjene || op != c.OtisakPrije {
		t.Errorf("otisci se ne slažu s onima uz prijedlog")
	}
}

// Uputu za cijeli tekst koju program nije primijenio provodi čovjek: čekaju
// svi dijelovi u kojima su stare riječi, s napomenom upute, a bez starih
// riječi u uputi svi dijelovi propisa.
func TestNeprimijenjenaUputaZaCijeliTekst(t *testing.T) {
	p := propisZaStanje(t)
	iz := izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "",
		[]string{"U cijelom tekstu Zakona o čuvanju nasipa (»Narodne novine«, br. 12/01.) riječi: »čuvar« u određenom broju i padežu zamjenjuju se riječima: »vodočuvar«."})
	s := SloziStanje(p, []models.IzmjenaPropisa{iz}, nil, 1)
	if got := oznakeCekanja(s.Cekaju); got != "clanak-2 glava-ii clanak-3" {
		t.Fatalf("čekaju %s", got)
	}
	for _, c := range s.Cekaju {
		if len(c.Napomene) != 1 || c.Napomene[0] != napomenaPadezi {
			t.Errorf("%s: napomene %v", c.Oznaka, c.Napomene)
		}
	}

	iz.Upute = []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaCijeliTekst, Tekst: "U cijelom tekstu riječi se zamjenjuju u odgovarajućem padežu."}}
	s = SloziStanje(p, []models.IzmjenaPropisa{iz}, nil, 1)
	if got := oznakeCekanja(s.Cekaju); got != "glava-i clanak-1 clanak-2 glava-ii clanak-3 clanak-4 clanak-5" {
		t.Errorf("bez starih riječi čekaju %s", got)
	}
}

// Stanje izmjene broji potvrđene članke i pamti zadnju potvrdu; članci su
// redom teksta, s prethodnim tekstom i potvrdom
func TestStanjeIzmjeneBrojiPotvrde(t *testing.T) {
	p := propisZaStanje(t)
	a, b := dvijeIzmjene(t, p)
	izmjene := []models.IzmjenaPropisa{a, b}
	s := SloziStanje(p, izmjene, nil, 2)
	if len(s.Izmjene) != 2 || s.Izmjene[0].Potvrdjeno() != 0 || s.Izmjene[0].Zadnja() != nil || len(s.Izmjene[0].Clanci) != 2 {
		t.Fatalf("bez potvrda: %+v", s.Izmjene)
	}
	if c := s.Izmjene[0].Clanci[0]; c.Prije == nil || c.Oznaka != "clanak-3" || c.Potvrda != nil {
		t.Errorf("prvi članak izmjene A: %+v", c)
	}
	potvrde := prihvati(s.Cekaju[:2], p.ID)
	potvrde[0].Potvrdjeno = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	potvrde[1].Potvrdjeno = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	s = SloziStanje(p, izmjene, potvrde, 2)
	si := s.Izmjene[0]
	if si.Potvrdjeno() != 2 || si.Zadnja() == nil || si.Zadnja().Oznaka != "clanak-4" || si.Clanci[1].Potvrda == nil {
		t.Fatalf("potvrđena A: %d %+v", si.Potvrdjeno(), si.Zadnja())
	}
	// novi članak izmjene B nema prethodnog teksta i dolazi iza članka 3.
	sb := s.Izmjene[1]
	if oznake := oznakeClanaka(sb.Clanci); oznake != "clanak-1 clanak-3a" || sb.Clanci[1].Prije != nil {
		t.Errorf("članci izmjene B: %s", oznake)
	}
}

func oznakeClanaka(cc []ClanakIzmjene) string {
	var out []string
	for _, c := range cc {
		out = append(out, c.Oznaka)
	}
	return strings.Join(out, " ")
}

// Podstavak u usporedbi nosi crticu, da se vidi kao podstavak
func TestUsporedbaPodstavkaSCrticom(t *testing.T) {
	d := models.DioPropisa{Oznaka: "clanak-1", Stavci: []models.StavakPropisa{{Oznaka: "(1)", Tekst: "Nasip čuvaju:", Tocke: []models.TockaPropisa{
		{Vrsta: models.TockaPodstavak, Tekst: "vodočuvar"}, {Vrsta: models.TockaSlovo, Oznaka: "a)", Tekst: "ophodar"}}}}}
	if got := tekstZaUsporedbu(d); got != "(1) Nasip čuvaju:\n– vodočuvar\na) ophodar" {
		t.Errorf("tekst za usporedbu: %q", got)
	}
}

// Napomena uz odredbu koju je program već primijenio (npr. tablica uz stavak
// ili djelomična zamjena u cijelom tekstu) označena je za provjeru, a
// neprimijenjena odredba (ili nepromijenjen članak kod cijelog teksta) nije.
func TestJeProvjeraRazlikujePrimijenjenuOdNeprimijenjene(t *testing.T) {
	tab := &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "UPRAVA"}, {Tekst: "mjera"}}}}
	p := models.Propis{
		ID: "p-provjera", NN: models.IzdanjeNN{Godina: 2026, Broj: 12, Akt: 201}, DatumObjave: "2026-01-01",
		Dijelovi: []models.DioPropisa{
			{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Stavci: []models.StavakPropisa{
				{Oznaka: "(1)", Tekst: "Uprava vodi popis."},
				{Tablica: tab},
				{Oznaka: "(2)", Tekst: "Prva rečenica. Druga rečenica."},
			}},
			{Oznaka: "clanak-2", Vrsta: models.DioClanak, Broj: "2.", Stavci: []models.StavakPropisa{
				{Tablica: tab},
			}},
		},
	}
	// 1. Isti članak ima jednu primijenjenu (s tablicom) i jednu neprimijenjenu uputu.
	iz1 := models.IzmjenaPropisa{
		ID: "iz-1", PropisID: p.ID, NN: nnStanjaA, DatumObjave: "2026-06-01",
		Upute: []models.UputaIzmjene{
			{Redni: 1, Vrsta: models.UputaNoviTekst, Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, Stavci: []string{"1"}},
				Tekst: "U članku 1. stavak 1. mijenja se i glasi:", Blok: []string{"»(1) Novi popis.«."}},
			{Redni: 2, Vrsta: models.UputaBrisanjeRijeci, Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, Stavci: []string{"2"}},
				Tekst: "U članku 1. stavku 2. druga rečenica briše se.", Stari: "druga rečenica"},
		},
	}
	s := SloziStanje(p, []models.IzmjenaPropisa{iz1}, nil, 1)
	if len(s.Cekaju) != 1 || len(s.Cekaju[0].Napomene) != 2 {
		t.Fatalf("čekaju %+v", s.Cekaju)
	}
	c := s.Cekaju[0]
	if !c.JeProvjera(napomenaTablicaUzStavak) || c.JeProvjera(napomenaRecenica) {
		t.Errorf("JeProvjera: napomene=%v provjere=%v", c.Napomene, c.Provjere)
	}

	// 2. Zamjena u cijelom tekstu: članak 1. je promijenjen (provjera), a
	// članak 2. ima samo velika slova u tablici pa nije promijenjen.
	iz2 := models.IzmjenaPropisa{
		ID: "iz-2", PropisID: p.ID, NN: nnStanjaB, DatumObjave: "2026-07-01",
		Upute: []models.UputaIzmjene{
			{Redni: 1, Vrsta: models.UputaCijeliTekst, Tekst: "U cijelom tekstu riječ »Uprava« zamjenjuje se riječju »Ministarstvo«.",
				Stari: "Uprava", Novi: "Ministarstvo"},
		},
	}
	s2 := SloziStanje(p, []models.IzmjenaPropisa{iz2}, nil, 1)
	if len(s2.Cekaju) != 2 {
		t.Fatalf("cijeli tekst čekaju %+v", s2.Cekaju)
	}
	c1, c2 := s2.Cekaju[0], s2.Cekaju[1]
	if len(c1.Napomene) != 1 || !c1.JeProvjera(c1.Napomene[0]) {
		t.Errorf("promijenjeni članak 1: napomene=%v provjere=%v", c1.Napomene, c1.Provjere)
	}
	if len(c2.Napomene) != 1 || c2.JeProvjera(c2.Napomene[0]) {
		t.Errorf("nepromijenjeni članak 2: napomene=%v provjere=%v", c2.Napomene, c2.Provjere)
	}
}

// Kad se propis ponovno učita pa dio za koji je postojala potvrda više nema
// istu oznaku (npr. prilog-1 postane prilog-i) ili nestane, a izmjena ga ne
// dira, stara potvrda za nestali dio ne vraća stanje na čekanje i čitatelji
// i dalje vide pročišćeni tekst.
func TestZastarjelaPotvrdaNestalogDijelaNeBlokiraStanje(t *testing.T) {
	p := propisZaStanje(t)
	p.Dijelovi = append(p.Dijelovi, models.DioPropisa{
		Oznaka: "prilog-1", Vrsta: models.DioPrilog, Broj: "1.", Naslov: "POPIS",
		Stavci: []models.StavakPropisa{{Tekst: "Oprema bez traženih riječi."}},
	})
	a := izmjenaZaStanje(t, p, nnStanjaA, "2026-06-01", "2026-06-09",
		[]string{"U članku 3. stavku 1. riječi: »i noću« brišu se."})
	izmjene := []models.IzmjenaPropisa{a}

	// Potvrđen je članak 3. i prilog-1 iz ranijeg učitavanja.
	s0 := SloziStanje(p, izmjene, nil, 1)
	potvrde := prihvati(s0.Cekaju, p.ID)
	oi, op, ok := OtisciPotvrde(p, izmjene, nil, a.ID, "prilog-1")
	if !ok {
		t.Fatal("OtisciPotvrde nisu našli izmjenu")
	}
	potvrde = append(potvrde, models.PotvrdaClanka{
		ID: models.IDPotvrde(a.ID, "prilog-1"), PropisID: p.ID, IzmjenaID: a.ID, Oznaka: "prilog-1",
		Dio: p.Dijelovi[len(p.Dijelovi)-1], Potvrdio: "Pero Perić", PotvrdioID: "pperic",
		OtisakIzmjene: oi, OtisakPrije: op,
	})

	// Ponovno učitani propis ima prilog s novom oznakom „prilog-i” umjesto „prilog-1”.
	ponovno := p
	ponovno.Dijelovi = append([]models.DioPropisa(nil), p.Dijelovi...)
	ponovno.Dijelovi[len(ponovno.Dijelovi)-1] = models.DioPropisa{
		Oznaka: "prilog-i", Vrsta: models.DioPrilog, Broj: "I.", Naslov: "POPIS",
		Stavci: []models.StavakPropisa{{Tekst: "Oprema bez traženih riječi."}},
	}

	s := SloziStanje(ponovno, izmjene, potvrde, 1)
	if !s.Potvrdeno || len(s.Cekaju) != 0 {
		t.Fatalf("nestali dio blokira stanje: potvrđeno=%v, čekaju=%s", s.Potvrdeno, oznakeCekanja(s.Cekaju))
	}
	if got := ZadanoStanje(ponovno, izmjene, potvrde, "2026-12-04"); got != 1 {
		t.Errorf("ZadanoStanje = %d, želi 1 (pročišćeni tekst)", got)
	}
	if d := dioStanja(t, s, "clanak-3"); strings.Contains(ispisDijela(d.Dio), "i noću") || d.Izmjena != nnStanjaA {
		t.Errorf("članak 3. mora zadržati potvrđenu izmjenu:\n%s", ispisDijela(d.Dio))
	}
}
