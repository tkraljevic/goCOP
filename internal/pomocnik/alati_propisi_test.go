package pomocnik

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/propisi"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Alati propisa rade na pravom servisu propisa (isti kao web) i izmišljenim
// propisima; tekst pravih propisa ne ulazi u repozitorij.

var (
	nnZakonaProbe   = models.IzdanjeNN{Godina: 2026, Broj: 12, Akt: 201}
	nnIzmjeneProbe  = models.IzdanjeNN{Godina: 2026, Broj: 47, Akt: 808}
	nnBuduceProbe   = models.IzdanjeNN{Godina: 2099, Broj: 3, Akt: 50}
	nnNeucitanProbe = models.IzdanjeNN{Godina: 2027, Broj: 9, Akt: 77}
	nnPlanaProbe    = models.IzdanjeNN{Godina: 2026, Broj: 5, Akt: 101}
)

func stavciProbe(tekst string) []models.StavakPropisa { return []models.StavakPropisa{{Tekst: tekst}} }

// zakonProbe: dvije glave, odjeljak i članci 1.–4. i 119.
func zakonProbe() *models.Propis {
	return &models.Propis{ID: nnZakonaProbe.ID(), Adresa: "zakon-o-cuvanju-nasipa", Naziv: "Zakon o čuvanju nasipa",
		Skupina: "O obrani od poplava", NN: nnZakonaProbe, DatumObjave: "2026-03-02", Izvor: models.IzvorPropisaNN,
		Veze: []models.VezaELI{{Vrsta: "amended_by", ELI: nnIzmjeneProbe.PutELI()}, {Vrsta: "amended_by", ELI: nnNeucitanProbe.PutELI()}},
		Dijelovi: []models.DioPropisa{
			{Oznaka: "glava-i", Vrsta: models.DioGlava, Broj: "I.", Naslov: "OPĆE ODREDBE"},
			{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Naslov: "Predmet", Roditelj: "glava-i", Stavci: stavciProbe("Zakonom se uređuje čuvanje nasipa.")},
			{Oznaka: "clanak-2", Vrsta: models.DioClanak, Broj: "2.", Roditelj: "glava-i", Stavci: []models.StavakPropisa{
				{Oznaka: "(1)", Tekst: "Nasip čuva vodočuvar."}, {Oznaka: "(2)", Tekst: "Vodočuvar obilazi nasip."}}},
			{Oznaka: "glava-ii", Vrsta: models.DioGlava, Broj: "II.", Naslov: "ČUVANJE"},
			{Oznaka: "glava-ii-1", Vrsta: models.DioOdjeljak, Broj: "1.", Naslov: "Nadzor", Roditelj: "glava-ii"},
			{Oznaka: "clanak-3", Vrsta: models.DioClanak, Broj: "3.", Roditelj: "glava-ii-1", Stavci: stavciProbe("Nadzor nad nasipom vodi rukovoditelj.")},
			{Oznaka: "clanak-4", Vrsta: models.DioClanak, Broj: "4.", Roditelj: "glava-ii-1", Stavci: stavciProbe("Ophodnja u vrijeme obrane ide jednom dnevno.")},
			{Oznaka: "clanak-119", Vrsta: models.DioClanak, Broj: "119.", Roditelj: "glava-ii", Stavci: stavciProbe("Kazna za oštećenje nasipa.")},
		}}
}

// izmjenaProbe je stupila 9. 6. 2026.: riječ u članku 2., briše članak 3.,
// dodaje članak 2.a
func izmjenaProbe(p *models.Propis) *models.IzmjenaPropisa {
	return &models.IzmjenaPropisa{ID: p.ID + "-izmjena-" + nnIzmjeneProbe.ID(), PropisID: p.ID,
		Naziv: "Zakon o izmjeni Zakona o čuvanju nasipa", NN: nnIzmjeneProbe, DatumObjave: "2026-06-01", StupaNaSnagu: "2026-06-09",
		Izvor: models.IzvorPropisaNN,
		Dijelovi: []models.DioPropisa{
			{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Stavci: stavciProbe("U članku 2. riječ »vodočuvar« zamjenjuje se riječju »čuvar«.")},
			{Oznaka: "clanak-2", Vrsta: models.DioClanak, Broj: "2.", Stavci: stavciProbe("Članak 3. briše se.")},
		},
		Upute: []models.UputaIzmjene{
			{Redni: 1, IzClanka: "clanak-1", Vrsta: models.UputaZamjenaRijeci, Cilj: models.CiljUpute{Clanci: []string{"clanak-2"}},
				Stari: "vodočuvar", Novi: "čuvar", Tekst: "U članku 2. riječ »vodočuvar« zamjenjuje se riječju »čuvar«."},
			{Redni: 2, IzClanka: "clanak-2", Vrsta: models.UputaBrisanjeDijela, Cilj: models.CiljUpute{Clanci: []string{"clanak-3"}}, Tekst: "Članak 3. briše se."},
			{Redni: 3, IzClanka: "clanak-2", Vrsta: models.UputaDodavanjeDijela, Cilj: models.CiljUpute{Clanci: []string{"clanak-2"}}, Iza: "iza članka 2.",
				NoveOznake: []string{"2.a"}, Blok: []string{"»Članak 2.a", "Čuvar piše izvješće.«"}, Tekst: "Iza članka 2. dodaje se članak 2.a koji glasi:"},
		}}
}

// buducaIzmjena stupa na snagu 2099. i nije potvrđena
func buducaIzmjena(p *models.Propis) *models.IzmjenaPropisa {
	return &models.IzmjenaPropisa{ID: p.ID + "-izmjena-" + nnBuduceProbe.ID(), PropisID: p.ID, Naziv: "Zakon o drugoj izmjeni",
		NN: nnBuduceProbe, DatumObjave: "2099-01-10", StupaNaSnagu: "2099-01-18", Izvor: models.IzvorPropisaNN,
		Dijelovi: []models.DioPropisa{{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Stavci: stavciProbe("U članku 2. riječ »čuva« zamjenjuje se riječju »štiti«.")}},
		Upute: []models.UputaIzmjene{
			{Redni: 1, IzClanka: "clanak-1", Vrsta: models.UputaZamjenaRijeci, Cilj: models.CiljUpute{Clanci: []string{"clanak-2"}},
				Stari: "čuva", Novi: "štiti", Tekst: "U članku 2. riječ »čuva« zamjenjuje se riječju »štiti«."},
			{Redni: 2, IzClanka: "clanak-1", Vrsta: models.UputaNeprepoznata, Tekst: "Nešto nejasno."},
		}}
}

// planProbe: točke s nabrajanjem i tablicom, bez izmjena
func planProbe() *models.Propis {
	return &models.Propis{ID: nnPlanaProbe.ID(), Adresa: "plan-obrane-primjerova", Naziv: "Plan obrane Primjerova",
		Skupina: "O obrani od poplava", NN: nnPlanaProbe, DatumObjave: "2026-02-01", Izvor: models.IzvorPropisaNN,
		Dijelovi: []models.DioPropisa{
			{Oznaka: "dio-1", Vrsta: models.DioPlana, Naslov: "STADIJI OBRANE"},
			{Oznaka: "ii", Vrsta: models.DioTocka, Broj: "II.", Roditelj: "dio-1", Stavci: stavciProbe("Pripremno stanje proglašava se kad voda poraste.")},
			{Oznaka: "xxiii", Vrsta: models.DioTocka, Broj: "XXIII.", Roditelj: "dio-1", Stavci: []models.StavakPropisa{{
				Tekst: "U pripremnom stanju:",
				Tocke: []models.TockaPropisa{{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "dežura se u centru,",
					Tocke: []models.TockaPropisa{{Vrsta: models.TockaPodstavak, Tekst: "danju i noću"}}, Nastavak: "uz dežurnog u sektoru,\ni uz ophodara,"}},
				Nastavak: "do opoziva.",
				Tablica:  &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "Stadij"}, {Tekst: "Tko"}}}},
			}}},
		}}
}

// aktIzvanNN je pravilnik koji nije objavljen u Narodnim novinama
func aktIzvanNN() *models.Propis {
	return &models.Propis{ID: models.IDAktaIzvanNN("pravilnik-o-ledu", "2019-10-03"), Adresa: "pravilnik-o-ledu",
		Naziv: "Pravilnik o ledu Primjerova", Skupina: "Ostali", IzvanNN: "Zapisnik izmišljene komisije, 2019.",
		DatumObjave: "2019-10-03", Izvor: models.IzvorPropisaTekst,
		Dijelovi: []models.DioPropisa{{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Stavci: stavciProbe("Led se motri danju.")}}}
}

// servisPropisaProbe: zakon s potvrđenom izmjenom i budućom izmjenom koja
// čeka potvrdu, plan bez izmjena i akt izvan Narodnih novina
func servisPropisaProbe(t *testing.T) *Servis {
	t.Helper()
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "propisi.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	repo := repository.NewPropisiRepository(baza, ledger.New(baza, "ured"))
	zakon := zakonProbe()
	for _, p := range []*models.Propis{zakon, planProbe(), aktIzvanNN()} {
		if err := repo.Spremi(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, iz := range []*models.IzmjenaPropisa{izmjenaProbe(zakon), buducaIzmjena(zakon)} {
		if err := repo.SpremiIzmjenu(ctx, iz); err != nil {
			t.Fatal(err)
		}
	}
	ps := service.NewPropisiService(repo, nil)
	sl, err := ps.Slaganje(ctx, zakon.Adresa, nnIzmjeneProbe.ID(), "")
	if err != nil {
		t.Fatal(err)
	}
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	tko := &models.User{ID: uuid.New(), Username: "pperic", FullName: "Pero Perić"}
	for _, c := range sl.Clanci {
		if err := ps.PotvrdiClanak(ctx, admin, tko, zakon.Adresa, nnIzmjeneProbe.ID(), c.Oznaka, c.OtisakIzmjene, c.OtisakPrije); err != nil {
			t.Fatalf("potvrda %s: %v", c.Oznaka, err)
		}
	}
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{}, Zapis: &lazniZapis{}, Alati: AlatiPropisa(IzvoriPropisa{Propisi: ps})})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Propise vidi svaki prijavljeni, i bez ijednog modula, kao /propisi
func TestAlatiPropisaVidiSvatko(t *testing.T) {
	s := servisPropisaProbe(t)
	alati, err := s.Alati(context.Background(), izmisljeni("aanic", vodocuvar()))
	if err != nil {
		t.Fatal(err)
	}
	var imena []string
	for _, a := range alati {
		imena = append(imena, a.Ime)
	}
	if !slices.Equal(imena, []string{"search_regulations", "get_regulation_part", "get_regulation_history"}) {
		t.Errorf("alati: %v", imena)
	}
}

// search_regulations bez upita je popis propisa u programu
func TestPopisPropisa(t *testing.T) {
	s := servisPropisaProbe(t)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorPopisaPropisa](t, s, k, "search_regulations", `{}`)
	if out.Count != 3 || out.GroupsN != 2 || len(out.Groups) != 2 || out.Groups[0].Name != "O obrani od poplava" || out.Explained == "" {
		t.Fatalf("popis: %+v", out)
	}
	z := out.Groups[0].Regulations[1]
	if z.Name != "Zakon o čuvanju nasipa" || z.Address != "zakon-o-cuvanju-nasipa" || z.NN != "NN 12/2026" ||
		z.Link != "/propisi/zakon-o-cuvanju-nasipa" || z.NNLink != "https://narodne-novine.nn.hr/eli/sluzbeni/2026/12/201" ||
		z.Amendments != 2 || !strings.Contains(z.Scope, "5 članaka") {
		t.Errorf("zakon: %+v", z)
	}
	if a := out.Groups[1].Regulations[0]; a.NN != "Zapisnik izmišljene komisije, 2019." || a.NNLink != "" {
		t.Errorf("akt izvan NN: %+v", a)
	}
	if out := pozovi[OdgovorPopisaPropisa](t, s, k, "search_regulations", `{"query":" ","regulation":"CUVANJU"}`); out.Count != 1 {
		t.Errorf("dio naziva bez kvačica: %+v", out)
	}
	if out := pozovi[OdgovorPopisaPropisa](t, s, k, "search_regulations", `{"regulation":"NN 12/26"}`); out.Count != 1 ||
		out.Groups[0].Regulations[0].Address != "zakon-o-cuvanju-nasipa" {
		t.Errorf("izdanje NN: %+v", out)
	}
	if out := pozovi[OdgovorPopisaPropisa](t, s, k, "search_regulations", `{"regulation":"uredba"}`); out.Count != 0 || out.Groups == nil {
		t.Errorf("bez pogodaka: %+v", out)
	}
	greskaAlata(t, s, k, "search_regulations", `{"regulation":1}`, nil)
}

func TestSearchRegulations(t *testing.T) {
	s := servisPropisaProbe(t)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorPretragePropisa](t, s, k, "search_regulations", `{"query":"pripremnog stanja"}`)
	if out.Total != 2 || len(out.Results) != 2 || out.Results[0].Regulation != "Plan obrane Primjerova" ||
		!strings.Contains(out.Results[0].Snippet, "ripremn") || !strings.HasPrefix(out.Results[0].Link, "/propisi/plan-obrane-primjerova/") ||
		out.Summary == "" || out.Truncated {
		t.Fatalf("pretraga: %+v", out)
	}
	if out := pozovi[OdgovorPretragePropisa](t, s, k, "search_regulations", `{"query":"pripremno","limit":1}`); len(out.Results) != 1 || !out.Truncated {
		t.Errorf("granica: %+v", out)
	}
	// broj članka je izravan pogodak; riječ iz izmjene nosi njezino izdanje
	if out := pozovi[OdgovorPretragePropisa](t, s, k, "search_regulations", `{"query":"članak 119"}`); len(out.Results) != 1 ||
		!out.Results[0].Exact || out.Results[0].Link != "/propisi/zakon-o-cuvanju-nasipa/clanak-119" {
		t.Errorf("članak 119: %+v", out)
	}
	if out := pozovi[OdgovorPretragePropisa](t, s, k, "search_regulations", `{"query":"štiti","regulation":"NN 12/26"}`); len(out.Results) != 1 ||
		out.Results[0].InAmendment != "NN 3/99" {
		t.Errorf("u izmjeni: %+v", out)
	}
	if out := pozovi[OdgovorPretragePropisa](t, s, k, "search_regulations", `{"query":"pripremno","regulation":"zakon-o-cuvanju-nasipa"}`); out.Total != 0 {
		t.Errorf("samo u zakonu: %+v", out)
	}
	if out := pozovi[OdgovorPretragePropisa](t, s, k, "search_regulations", `{"query":"a b"}`); !out.TooShort || out.Results == nil {
		t.Errorf("prekratko: %+v", out)
	}
	// riječi u različitim stavcima istog članka: pogodak ostaje, uz napomenu
	if out := pozovi[OdgovorPretragePropisa](t, s, k, "search_regulations", `{"query":"dežura noću"}`); out.Total != 1 ||
		out.Note != napomenaRasutog {
		t.Errorf("razbacano: %+v", out)
	}
	if out := pozovi[OdgovorPretragePropisa](t, s, k, "search_regulations", `{"query":"dežura centru"}`); out.Total != 1 ||
		out.Note != "" {
		t.Errorf("zajedno u stavku: %+v", out)
	}
	// „čuva” stoji i u nazivu Zakona o čuvanju nasipa, a naziv vrijedi kao naslov nad stavkom s „obilazi”
	if out := pozovi[OdgovorPretragePropisa](t, s, k, "search_regulations", `{"query":"čuva obilazi"}`); out.Total != 1 ||
		out.Note != "" {
		t.Errorf("riječ u nazivu propisa: %+v", out)
	}
	greskaAlata(t, s, k, "search_regulations", `{"query":"nasip","regulation":"Zakon o šumama"}`, ErrNepoznatPropis)
	greskaAlata(t, s, k, "search_regulations", `{"query":"nasip","regulation":"o"}`, nil) // dio naziva u oba propisa
	greskaAlata(t, s, k, "search_regulations", `[]`, nil)
}

func TestGetRegulationPart(t *testing.T) {
	s := servisPropisaProbe(t)
	k := izmisljeni("aanic", vodocuvar())
	// zadano: pročišćeni tekst nakon potvrđene izmjene; buduća izmjena je
	// oznaka uz članak, s danom od kada vrijedi
	out := pozovi[OdgovorDijelaPropisa](t, s, k, "get_regulation_part", `{"regulation":"Zakon o čuvanju nasipa","part":"članak 2"}`)
	if out.Regulation.Address != "zakon-o-cuvanju-nasipa" || !out.Version.Consolidated ||
		out.Version.Label != "pročišćeni tekst NN 12/26, 47/26" || out.Version.Official == "" || out.Version.ValidFrom != "9. 6. 2026." {
		t.Fatalf("stanje: %+v", out.Version)
	}
	if out.Part.Name != "Članak 2." || out.Part.Text != "(1) Nasip čuva čuvar.\n(2) Čuvar obilazi nasip." ||
		out.Part.Link != "/propisi/zakon-o-cuvanju-nasipa/clanak-2" || !slices.Equal(out.Part.Path, []string{"Glava I. OPĆE ODREDBE"}) ||
		out.Part.Deleted {
		t.Errorf("dio: %+v", out.Part)
	}
	if len(out.Marks) != 1 || out.Marks[0].Label != "mijenjan NN 3/99 · vrijedi od 18. 1. 2099." || out.Marks[0].ValidFrom != "18. 1. 2099." ||
		out.Marks[0].AmendmentNN != "NN 3/99" || len(out.Marks[0].Provisions) != 1 {
		t.Errorf("oznake: %+v", out.Marks)
	}
	if len(out.NotInText) != 1 || out.NotInText[0].NN != "NN 3/99" || !out.NotInText[0].NotYetInForce || out.Next == nil {
		t.Errorf("neunesene: %+v, sljedeći %+v", out.NotInText, out.Next)
	}

	// brisan članak i članak koji je izmjena dodala
	if out := pozovi[OdgovorDijelaPropisa](t, s, k, "get_regulation_part", `{"regulation":"zakon-o-cuvanju-nasipa","part":"clanak-3"}`); !out.Part.Deleted ||
		out.Part.DeletedIn != "brisan NN 47/26" {
		t.Errorf("brisan: %+v", out.Part)
	}
	if out := pozovi[OdgovorDijelaPropisa](t, s, k, "get_regulation_part", `{"regulation":"zakon-o-cuvanju-nasipa","part":"2.a"}`); out.Part.Text != "Čuvar piše izvješće." {
		t.Errorf("dodan: %+v", out.Part)
	}

	// izvorni tekst: obje izmjene su oznake; na dan prije izmjene isto
	for _, ulaz := range []string{`"state":"izvorni"`, `"state":"original"`, `"date":"10. 3. 2026."`} {
		out := pozovi[OdgovorDijelaPropisa](t, s, k, "get_regulation_part", `{"regulation":"zakon-o-cuvanju-nasipa","part":"2.",`+ulaz+`}`)
		if out.Version.Consolidated || out.Version.Label != "izvorni tekst NN 12/26" || out.Version.Official != "" ||
			!strings.Contains(out.Part.Text, "vodočuvar") || len(out.Marks) != 3 {
			t.Errorf("%s: %+v, %+v", ulaz, out.Version, out.Marks)
		}
	}
	if out := pozovi[OdgovorDijelaPropisa](t, s, k, "get_regulation_part", `{"regulation":"zakon-o-cuvanju-nasipa","part":"2","date":"2026-03-10"}`); !strings.Contains(out.Version.DateMessage, "10. 3. 2026.") {
		t.Errorf("poruka dana: %+v", out.Version)
	}
	// nepotvrđeno stanje se ne čita
	if out := pozovi[OdgovorDijelaPropisa](t, s, k, "get_regulation_part", `{"regulation":"zakon-o-cuvanju-nasipa","part":"2","state":"`+nnBuduceProbe.ID()+`"}`); out.Note == "" ||
		!out.Version.Consolidated {
		t.Errorf("nepotvrđeno: %+v", out)
	}

	// glava daje dijelove pod sobom
	glava := pozovi[OdgovorDijelaPropisa](t, s, k, "get_regulation_part", `{"regulation":"zakon-o-cuvanju-nasipa","part":"Glava II."}`)
	if glava.Part.ID != "glava-ii" || glava.Part.Title != "ČUVANJE" || len(glava.Below) != 4 || glava.Below[0].Name != "Odjeljak 1." {
		t.Errorf("glava: %+v, %+v", glava.Part, glava.Below)
	}

	// plan bez izmjena: točka s nabrajanjem i tablicom, rimski broj
	plan := pozovi[OdgovorDijelaPropisa](t, s, k, "get_regulation_part", `{"regulation":"plan","part":"XXIII.","max_chars":1000}`)
	if plan.Version.Label != "izvorni tekst NN 5/26 (propis nema učitanih izmjena)" || plan.Version.Consolidated ||
		plan.Part.Text != "U pripremnom stanju:\n  1. dežura se u centru,\n    – danju i noću\n  uz dežurnog u sektoru,\n  i uz ophodara,\ndo opoziva.\nStadij | Tko" ||
		plan.Part.Truncated || plan.Previous == nil || plan.Previous.Name != "Točka II." {
		t.Errorf("plan: %+v", plan)
	}

	// dio Plana bez broja nosi svoj naslov kao ime
	if dio := pozovi[OdgovorDijelaPropisa](t, s, k, "get_regulation_part", `{"regulation":"plan","part":"stadiji obrane"}`); dio.Part.ID != "dio-1" ||
		dio.Part.Name != "STADIJI OBRANE" || dio.Part.Title != "" || len(dio.Below) != 2 {
		t.Errorf("dio Plana: %+v", dio.Part)
	}

	// akt izvan NN: izdanje je mjesto objave, bez poveznice na NN
	if akt := pozovi[OdgovorDijelaPropisa](t, s, k, "get_regulation_part", `{"regulation":"pravilnik o ledu","part":"1"}`); akt.Regulation.NNLink != "" ||
		akt.Version.Label != "izvorni tekst (Zapisnik izmišljene komisije, 2019.) (propis nema učitanih izmjena)" {
		t.Errorf("akt izvan NN: %+v", akt)
	}

	greskaAlata(t, s, k, "get_regulation_part", `{"regulation":"zakon-o-cuvanju-nasipa","part":"članak 300"}`, ErrNepoznatDio)
	greskaAlata(t, s, k, "get_regulation_part", `{"regulation":"zakon-o-cuvanju-nasipa","part":"2","date":"jučer"}`, nil)
	greskaAlata(t, s, k, "get_regulation_part", `{"regulation":"","part":"2"}`, nil)
	greskaAlata(t, s, k, "get_regulation_part", `{"part":1}`, nil)
	if _, err := pozoviJSON(t, s, k, "get_regulation_part", `{"regulation":"zakon-o-cuvanju-nasipa","part":"2","max_chars":"mnogo"}`); err == nil ||
		!strings.Contains(err.Error(), "Parametar max_chars mora biti broj, a ne tekst") {
		t.Errorf("krivi tip parametra: %v", err)
	}
}

func TestGetRegulationHistory(t *testing.T) {
	s := servisPropisaProbe(t)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorPovijestiPropisa](t, s, k, "get_regulation_history", `{"regulation":"zakon-o-cuvanju-nasipa","date":"2026-07-01"}`)
	if len(out.Acts) != 3 || !out.Acts[0].Original || out.Acts[1].NN != "NN 47/2026" || out.Acts[1].InForceFrom != "9. 6. 2026." ||
		!out.Acts[2].NotYetInForce || out.Acts[1].NNLink == "" || out.Official == "" {
		t.Fatalf("akti: %+v", out.Acts)
	}
	if len(out.States) != 3 || !out.States[1].Default || !out.States[1].Confirmed || out.States[2].Confirmed ||
		out.States[1].Key != nnIzmjeneProbe.ID() || out.Default != "NN 12/26, 47/26" {
		t.Errorf("stanja: %+v", out.States)
	}
	if !slices.Equal(out.NotLoaded, []string{"NN 9/27"}) || len(out.Unlinked) != 1 || out.Unlinked[0].Count != 1 {
		t.Errorf("neučitane %v, nepovezane %+v", out.NotLoaded, out.Unlinked)
	}
	if out.OnDate == nil || out.OnDate.Label != "NN 12/26, 47/26" || out.DateMessage == "" || out.Date != "2026-07-01" {
		t.Errorf("na dan: %+v, %s", out.OnDate, out.DateMessage)
	}
	if out := pozovi[OdgovorPovijestiPropisa](t, s, k, "get_regulation_history", `{"regulation":"plan"}`); len(out.Acts) != 1 ||
		len(out.States) != 1 || out.OnDate != nil {
		t.Errorf("plan: %+v", out)
	}
	greskaAlata(t, s, k, "get_regulation_history", `{"regulation":"zakon-o-cuvanju-nasipa","date":"32. 1. 2026."}`, nil)
	greskaAlata(t, s, k, "get_regulation_history", `{"regulation":"nepostojeći"}`, ErrNepoznatPropis)
}

// Bez servisa propisa (pomoćnik složen prije propisa) alati javljaju grešku
// umjesto da padnu; prazan program kaže da propisa još nema
func TestAlatiPropisaBezPropisa(t *testing.T) {
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{}, Zapis: &lazniZapis{}, Alati: AlatiPropisa(IzvoriPropisa{})})
	if err != nil {
		t.Fatal(err)
	}
	k := izmisljeni("aanic", vodocuvar())
	for _, sl := range [][2]string{
		{"search_regulations", `{}`},
		{"search_regulations", `{"query":"nasip"}`},
		{"get_regulation_part", `{"regulation":"zakon","part":"1"}`},
		{"get_regulation_history", `{"regulation":"zakon"}`},
	} {
		greskaAlata(t, s, k, sl[0], sl[1], errBezPropisa)
	}
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "prazna.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	prazan := service.NewPropisiService(repository.NewPropisiRepository(baza, ledger.New(baza, "ured")), nil)
	_, err = IzvoriPropisa{Propisi: prazan}.nadjiPropis(context.Background(), "zakon")
	if err == nil || !strings.Contains(err.Error(), "još nema nijednog propisa") {
		t.Errorf("prazan program: %v", err)
	}
}

func TestDanUpisa(t *testing.T) {
	for ulaz, zelim := range map[string]string{"": "", "2022-03-15": "2022-03-15", "15. 3. 2022.": "2022-03-15", "1.12.2026": "2026-12-01"} {
		if dan, err := danUpisa(ulaz); err != nil || dan != zelim {
			t.Errorf("%q: %q, %v", ulaz, dan, err)
		}
	}
	if _, err := danUpisa("15/3/2022"); err == nil {
		t.Error("kriv oblik prošao")
	}
}

// Dug tekst se reže na granicu; dio bez broja nema naslov dvaput
func TestDioJaSkraceno(t *testing.T) {
	d := service.DioNaStranici{DioPropisa: models.DioPropisa{Oznaka: "i", Vrsta: models.DioTocka, Broj: "I.",
		Stavci: stavciProbe(strings.Repeat("nasip ", 20))}}
	if out := dioJa(d, nil, 10); !out.Truncated || len([]rune(out.Text)) != 11 {
		t.Errorf("skraćeno: %+v", out)
	}
	if out := dioUkratko(models.DioPropisa{Oznaka: "dio-1", Vrsta: models.DioPlana, Naslov: "UVOD"}); out.Name != "UVOD" || out.Title != "" {
		t.Errorf("bez broja: %+v", out)
	}
}

// Isječak koji počinje usred rečenice alat označi riječima; isječak od
// početka rečenice ili stavka ima samo „…”, kao na stranici. Rečenice su
// izmišljene.
func TestIsjecakUsredRecenice(t *testing.T) {
	uvod := "Ovaj stavak govori o nečemu sasvim drugom i dovoljno je dug da isječak ne krene od početka teksta. "
	kraj := strings.Repeat("dalje ", 40)
	od := isjecak(propisi.Isjecak(uvod+"Vlada na prijedlog Ministarstva i uz mišljenje nadležnih tijela, nakon javne rasprave, donosi plan. "+kraj,
		propisi.Korijeni("plan"), 180))
	if !strings.HasPrefix(od, "…Vlada na prijedlog") {
		t.Errorf("od početka rečenice: %q", od)
	}
	usred := isjecak(propisi.Isjecak(uvod+"Vlada "+strings.Repeat("i dalje ", 20)+"donosi plan. "+kraj, propisi.Korijeni("plan"), 180))
	if !strings.HasPrefix(usred, pocetakIzostavljen+" …") || !strings.Contains(usred, "plan") {
		t.Errorf("usred rečenice: %q", usred)
	}
}

// Prilog se nalazi po imenu i s rimskim brojem i slovom, sa ili bez točke.
func TestOznakaPrilogaPoImenu(t *testing.T) {
	dijelovi := []models.DioPropisa{
		{Oznaka: "prilog-3", Vrsta: models.DioPrilog, Broj: "3."},
		{Oznaka: "prilog-i", Vrsta: models.DioPrilog, Broj: "I."},
		{Oznaka: "prilog-iiia", Vrsta: models.DioPrilog, Broj: "III.a"},
	}
	for upit, zeli := range map[string]string{
		"Prilog 3": "prilog-3", "pril. 3.": "prilog-3", "prilog I": "prilog-i",
		"PRILOG III.a": "prilog-iiia", "Prilog III.a.": "prilog-iiia", "Prilog III. a": "prilog-iiia",
		"Prilog III a": "prilog-iiia", "Prilog IIIa": "prilog-iiia", "Priloga III.a": "prilog-iiia",
		"prilog-iiia": "prilog-iiia",
	} {
		if got, err := oznakaDijela(dijelovi, upit); err != nil || got != zeli {
			t.Errorf("%q: %q (%v), želi %q", upit, got, err, zeli)
		}
	}
}
