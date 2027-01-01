package service

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/propisi"
	"gocop/internal/repository"
)

// Testovi učitavanja rade na izmišljenim stranicama i tekstovima u obliku
// Narodnih novina; pravi propisi se ne dohvaćaju (Odluke (25. 11. 2026.)).

// lazniDohvat vraća izmišljene stranice akata umjesto Narodnih novina
type lazniDohvat struct {
	stranice map[models.IzdanjeNN]string
	greska   error
	pitano   int
}

func (l *lazniDohvat) Akt(_ context.Context, i models.IzdanjeNN) ([]byte, error) {
	l.pitano++
	if l.greska != nil {
		return nil, l.greska
	}
	s, ok := l.stranice[i]
	if !ok {
		return nil, propisi.ErrNemaAkta
	}
	return []byte(s), nil
}

var (
	adminPropisa = &models.UserPermissions{IsGlobalAdmin: true}
	upisivac     = &models.User{ID: uuid.MustParse("00000000-0000-0000-0000-0000000000a1"), Username: "pperic", FullName: "Pero Perić"}
)

// stranicaZakona je izmišljena stranica zakona u obliku Narodnih novina, s
// ELI vezom na izmjenu koja nije učitana
const stranicaZakona = `<!-- izmišljen tekst, nije propis -->
<html><head>
<meta about="https://narodne-novine.nn.hr/eli/sluzbeni/2026/12/201" property="http://data.europa.eu/eli/ontology#date_publication" content="2026-03-02"/>
<meta about="https://narodne-novine.nn.hr/eli/sluzbeni/2026/12/201" property="http://data.europa.eu/eli/ontology#amended_by" resource="https://narodne-novine.nn.hr/eli/sluzbeni/2026/47/808"/>
</head><body>
<div id="sticky" class="title"><h2>Zakon o čuvanju nasipa</h2></div>
<div class="article-column">
<p class="T-9-8">Na temelju izmišljenog ovlaštenja donosi se</p>
<p class="Clanak">Članak 1.</p>
<p class="T-9-8">Zakonom se uređuje čuvanje nasipa.</p>
<p class="Clanak">Članak 2.</p>
<p class="T-9-8">Nasip čuva vodočuvar.</p>
<p class="Clanak">Članak 3.</p>
<p class="T-9-8">Ovaj Zakon stupa na snagu osmoga dana od dana objave u »Narodnim novinama«.</p>
</div>
<table class="detailsTable">
<tr><td><span class='key'>Vrsta dokumenta:</span> Zakon</td></tr>
<tr><td><span class='key'>Donositelj:</span>Hrvatski sabor</td></tr>
</table>
</body></html>`

// stranicaIzmjene je izmišljena izmjena tog zakona: NN je vežu uz zakon
const stranicaIzmjene = `<!-- izmišljen tekst, nije propis -->
<html><head>
<meta about="https://narodne-novine.nn.hr/eli/sluzbeni/2026/47/808" property="http://data.europa.eu/eli/ontology#date_publication" content="2026-06-01"/>
<meta about="https://narodne-novine.nn.hr/eli/sluzbeni/2026/47/808" property="http://data.europa.eu/eli/ontology#amends" resource="https://narodne-novine.nn.hr/eli/sluzbeni/2026/12/201"/>
</head><body>
<div id="sticky" class="title"><h2>Zakon o izmjeni Zakona o čuvanju nasipa</h2></div>
<div class="article-column">
<p class="Clanak">Članak 1.</p>
<p class="T-9-8">U Zakonu o čuvanju nasipa (»Narodne novine«, broj 12/26) u članku 2. riječ »vodočuvar« zamjenjuje se riječju »čuvar«.</p>
<p class="Clanak">Članak 2.</p>
<p class="T-9-8">Ovaj Zakon stupa na snagu osmoga dana od dana objave u »Narodnim novinama«.</p>
</div>
</body></html>`

func servisSDohvatom(t *testing.T, d DohvatAkta) (*PropisiService, *repository.PropisiRepository) {
	t.Helper()
	_, repo, _ := servisPropisa(t)
	return NewPropisiService(repo, d), repo
}

// ulazZakona je broj NN i akta izmišljenog zakona
var ulazZakona = UlazPropisa{BrojNN: "12/2026", BrojAkta: "201", Skupina: "O obrani od poplava"}

// Upis, dopuna i uklanjanje propisa smije samo globalni administrator, i u
// servisu, ne samo na ruti: bez prava ništa se ne pita ni ne sprema
// (Odluke (25. 11. 2026.))
func TestUcitavanjeSamoGlobalniAdministrator(t *testing.T) {
	dohvat := &lazniDohvat{stranice: map[models.IzdanjeNN]string{nnZakona: stranicaZakona}}
	svc, repo := servisSDohvatom(t, dohvat)
	zakon := zakonNasipa()
	spremiPropise(t, repo, zakon)
	ctx := context.Background()
	for _, perms := range []*models.UserPermissions{nil, {}} {
		greske := map[string]error{}
		_, greske["procitaj"] = svc.Procitaj(ctx, perms, ulazZakona)
		_, greske["spremi"] = svc.Spremi(ctx, perms, upisivac, &PregledPropisa{Propis: *zakon}, OdabirPropisa{})
		_, greske["procitaj izmjenu"] = svc.ProcitajIzmjenu(ctx, perms, zakon.Adresa, UlazPropisa{BrojNN: "47/2026", BrojAkta: "808"})
		_, greske["spremi izmjenu"] = svc.SpremiIzmjenu(ctx, perms, upisivac, &PregledIzmjene{Propis: zakon, Izmjena: *izmjenaNasipa(zakon)}, nil, "")
		_, greske["ukloni"] = svc.Ukloni(ctx, perms, upisivac, zakon.Adresa, "krivo")
		_, greske["ukloni izmjenu"] = svc.UkloniIzmjenu(ctx, perms, upisivac, zakon.Adresa, nnIzmjene.ID(), "krivo")
		for ime, err := range greske {
			var g greskaOvlasti
			if !errors.As(err, &g) {
				t.Errorf("%s bez prava (%v): %v", ime, perms, err)
			}
		}
	}
	if dohvat.pitano != 0 {
		t.Errorf("bez prava se pitalo Narodne novine %d puta", dohvat.pitano)
	}
	if p, err := repo.Get(ctx, zakon.ID); err != nil || p == nil {
		t.Errorf("propis je nestao: %v", err)
	}
}

// Akt iz Narodnih novina dolazi kroz dohvat, a ne s adrese koju je netko
// upisao: iz stranice se čitaju naziv, donositelj, datum objave, veze i
// tekst, a pregled kaže koliko je teksta i koje izmjene NN navode
func TestProcitajIzNNKrozLazniDohvat(t *testing.T) {
	dohvat := &lazniDohvat{stranice: map[models.IzdanjeNN]string{nnZakona: stranicaZakona, nnIzmjene: stranicaIzmjene}}
	svc, repo := servisSDohvatom(t, dohvat)
	ctx := context.Background()
	pr, err := svc.Procitaj(ctx, adminPropisa, UlazPropisa{Poveznica: "https://narodne-novine.nn.hr/clanci/sluzbeni/2026_03_12_201.html", Skupina: " "})
	if err != nil {
		t.Fatal(err)
	}
	p := pr.Propis
	if p.ID != nnZakona.ID() || p.Naziv != "Zakon o čuvanju nasipa" || p.Donositelj != "Hrvatski sabor" || p.DatumObjave != "2026-03-02" ||
		p.StupaNaSnagu != "2026-03-10" || p.Izvor != models.IzvorPropisaNN || p.Citac != propisi.InacicaCitaca || p.Adresa != "zakon-o-cuvanju-nasipa" || p.Skupina != "Ostali" {
		t.Errorf("propis: %+v", p)
	}
	if pr.Opseg.Clanci != 3 || pr.Raspon != "1.–3." || pr.Postoji != nil || pr.Objava() != "2. 3. 2026." || pr.Stupa() != "10. 3. 2026." || len(pr.Tekst()) != len(p.Dijelovi) {
		t.Errorf("pregled: %+v", pr)
	}
	if len(pr.Neucitane) != 1 || pr.Neucitane[0] != nnIzmjene || !strings.HasPrefix(pr.OpisTeksta(), "oko ") {
		t.Errorf("neučitane %v, tekst %q", pr.Neucitane, pr.OpisTeksta())
	}
	if _, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{Skupina: "O obrani od poplava"}); err != nil {
		t.Fatal(err)
	}
	spremljen, err := repo.Get(ctx, p.ID)
	if err != nil || spremljen == nil || spremljen.Ucitao != "Pero Perić" || spremljen.UcitaoID != upisivac.ID.String() || spremljen.Skupina != "O obrani od poplava" {
		t.Fatalf("spremljen: %+v %v", spremljen, err)
	}

	iz, err := svc.ProcitajIzmjenu(ctx, adminPropisa, "zakon-o-cuvanju-nasipa", UlazPropisa{BrojNN: "47/26", BrojAkta: "808"})
	if err != nil {
		t.Fatal(err)
	}
	if iz.NeVezeSe || iz.Izmjena.ID != p.ID+"-izmjena-"+nnIzmjene.ID() || iz.Izmjena.StupaNaSnagu != "2026-06-09" || iz.Stupa != "9. 6. 2026." ||
		iz.Objava() != "1. 6. 2026." || len(iz.Tekst()) != 2 || iz.Odredbi != 1 || iz.Prepoznato != 1 || iz.Nepovezano != 0 {
		t.Errorf("izmjena: %+v", iz)
	}
	if len(iz.Retci) != 2 || len(iz.Retci[0].Ciljevi) != 1 || iz.Retci[0].Ciljevi[0].Naziv != "Članak 2." || len(iz.Clanci) != 3 {
		t.Errorf("odredbe: %+v, izbor %v", iz.Retci, iz.Clanci)
	}
	if dohvat.pitano != 2 {
		t.Errorf("Narodne novine pitane %d puta", dohvat.pitano)
	}
}

// Zalijepljen tekst traži broj NN i akta (isti akt na dva računala je isti
// zapis) ili, za akt izvan Narodnih novina, gdje je objavljen, te naziv;
// donositelj i datum nisu obavezni (Odluke (25. 11. 2026.), O9)
func TestProcitajIzTekstaTraziBrojeveINaziv(t *testing.T) {
	dohvat := &lazniDohvat{}
	svc, _ := servisSDohvatom(t, dohvat)
	ctx := context.Background()
	tekst := "\ufeffČlanak 1.\r\nZakonom se uređuje čuvanje nasipa.\r\nČlanak 2.\r\nOvaj Zakon stupa na snagu 1. siječnja 2027."
	for _, x := range []struct {
		ulaz UlazPropisa
		sto  GreskaPropisa
	}{
		{UlazPropisa{IzTeksta: true, Tekst: tekst, Naziv: "Zakon"}, porukaBezIzvanNN},
		{UlazPropisa{IzTeksta: true, Tekst: tekst, Naziv: "Zakon", IzvanNN: "  "}, porukaBezIzvanNN},
		{UlazPropisa{IzTeksta: true, BrojNN: "12/2026", Tekst: tekst, Naziv: "Zakon", IzvanNN: "komisija"}, porukaKriviBroj},
		{UlazPropisa{Naziv: "Zakon", IzvanNN: "komisija"}, porukaKriviBroj},
		{UlazPropisa{IzTeksta: true, BrojNN: "12/2026", BrojAkta: "201", Naziv: "Zakon"}, porukaBezTeksta},
		{UlazPropisa{IzTeksta: true, BrojNN: "12/2026", BrojAkta: "201", Tekst: tekst, Naziv: "  "}, porukaBezNaziva},
	} {
		if _, err := svc.Procitaj(ctx, adminPropisa, x.ulaz); !errors.Is(err, x.sto) {
			t.Errorf("%+v: %v", x.ulaz, err)
		}
	}
	pr, err := svc.Procitaj(ctx, adminPropisa, UlazPropisa{IzTeksta: true, BrojNN: "NN 12/26", BrojAkta: "akt 201", Tekst: tekst,
		Naziv: " Zakon o čuvanju nasipa ", Donositelj: "Hrvatski sabor", Datum: "2026-03-02", Skupina: strings.Repeat("š", 70)})
	if err != nil {
		t.Fatal(err)
	}
	p := pr.Propis
	if p.ID != nnZakona.ID() || p.Naziv != "Zakon o čuvanju nasipa" || p.Izvor != models.IzvorPropisaTekst || p.DatumObjave != "2026-03-02" ||
		p.StupaNaSnagu != "2027-01-01" || pr.Opseg.Clanci != 2 || len([]rune(p.Skupina)) != 60 || p.ELI != "" {
		t.Errorf("iz teksta: %+v", p)
	}
	pr, err = svc.Procitaj(ctx, adminPropisa, UlazPropisa{IzTeksta: true, BrojNN: "12/2026", BrojAkta: "201", Tekst: "Članak 1.\nTekst.", Naziv: "Zakon", Datum: "2. 3. 2026."})
	if err != nil || pr.Propis.DatumObjave != "" || pr.Stupa() != "" {
		t.Errorf("datum koji nije ISO se ne pamti: %+v %v", pr, err)
	}
	if dohvat.pitano != 0 {
		t.Error("zalijepljen tekst je pitao Narodne novine")
	}
}

// Akt kojeg nema u Narodnim novinama (pravilnik međudržavne komisije) učita
// se lijepljenjem teksta uz upisano mjesto objave. Ključ zapisa je iz naziva
// i datuma, pa isti akt na dva računala daje isti zapis; izmjena i dalje
// traži broj NN.
func TestAktIzvanNarodnihNovina(t *testing.T) {
	dohvat := &lazniDohvat{}
	svc, repo := servisSDohvatom(t, dohvat)
	ctx := context.Background()
	ulaz := UlazPropisa{IzTeksta: true, Naziv: "Pravilnik o čuvanju nasipa", Datum: "2019-10-03",
		IzvanNN: " Stalna  komisija,\nXXII. zasjedanje ", Tekst: "Članak 1.\nNasip čuva vodočuvar.\nČlanak 2.\nOphodar pomaže vodočuvaru."}
	pr, err := svc.Procitaj(ctx, adminPropisa, ulaz)
	if err != nil {
		t.Fatal(err)
	}
	p := pr.Propis
	if p.ID != "akt-pravilnik-o-cuvanju-nasipa-2019-10-03" || p.NN.UNN() || p.IzvanNN != "Stalna komisija, XXII. zasjedanje" ||
		p.Adresa != "pravilnik-o-cuvanju-nasipa" || p.Izdanje() != "Stalna komisija, XXII. zasjedanje" || pr.Opseg.Clanci != 2 {
		t.Errorf("akt izvan NN: %+v", p)
	}
	spremljen, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{})
	if err != nil {
		t.Fatal(err)
	}
	popis, err := repo.Popis(ctx)
	if err != nil || len(popis) != 1 || popis[0].Izdanje() != "Stalna komisija, XXII. zasjedanje" {
		t.Errorf("popis: %+v %v", popis, err)
	}
	// isti akt učitan ponovno je isti zapis, s istom adresom
	pr, err = svc.Procitaj(ctx, adminPropisa, ulaz)
	if err != nil || pr.Postoji == nil || pr.Propis.ID != spremljen.ID || pr.Propis.Adresa != spremljen.Adresa {
		t.Errorf("ponovno učitan: %+v %v", pr, err)
	}
	if _, err := svc.ProcitajIzmjenu(ctx, adminPropisa, spremljen.Adresa, UlazPropisa{IzTeksta: true, Naziv: "Izmjena",
		IzvanNN: "komisija", Tekst: "Članak 1.\nU članku 2. riječ »vodočuvaru« briše se."}); !errors.Is(err, porukaKriviBroj) {
		t.Errorf("izmjena bez broja NN: %v", err)
	}
	st, err := svc.Stanja(ctx, spremljen.Adresa, "")
	if err != nil || st.Akti[0].PoveznicaNN != "" || st.Akti[0].Izdanje != "Stalna komisija, XXII. zasjedanje" {
		t.Errorf("stanja: %+v %v", st, err)
	}
	if dohvat.pitano != 0 {
		t.Error("akt izvan NN je pitao Narodne novine")
	}
}

// Drugi akt izvan NN s istim nazivom dobiva adresu s godinom iz datuma, a
// bez datuma ključ zapisa
func TestAdresaAktaIzvanNNKadJeNazivZauzet(t *testing.T) {
	svc, _ := servisSDohvatom(t, &lazniDohvat{})
	ctx := context.Background()
	ulaz := UlazPropisa{IzTeksta: true, Naziv: "Pravilnik o čuvanju nasipa", Datum: "2019-10-03",
		IzvanNN: "Stalna komisija", Tekst: "Članak 1.\nNasip čuva vodočuvar."}
	pr, err := svc.Procitaj(ctx, adminPropisa, ulaz)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{}); err != nil {
		t.Fatal(err)
	}
	ulaz.Datum = "2021-05-20"
	pr, err = svc.Procitaj(ctx, adminPropisa, ulaz)
	if err != nil || pr.Propis.Adresa != "pravilnik-o-cuvanju-nasipa-2021" {
		t.Errorf("s datumom: %q %v", pr.Propis.Adresa, err)
	}
	ulaz.Datum = ""
	pr, err = svc.Procitaj(ctx, adminPropisa, ulaz)
	if err != nil || pr.Propis.Adresa != "akt-pravilnik-o-cuvanju-nasipa" {
		t.Errorf("bez datuma: %q %v", pr.Propis.Adresa, err)
	}
}

// presretanje je greška veze kad mreža podmeće svoj certifikat
func presretanje() error {
	return fmt.Errorf("Get: %w", x509.UnknownAuthorityError{})
}

type isteklo struct{}

func (isteklo) Error() string   { return "i/o timeout" }
func (isteklo) Timeout() bool   { return true }
func (isteklo) Temporary() bool { return true }

var _ net.Error = isteklo{}

// Svaka greška dohvata daje rečenicu iz plana: što se nije dogodilo i što
// sad učiniti; uzrok ostaje u grešci za dnevnik
func TestGreskeDohvataDajuRecenice(t *testing.T) {
	ctx := context.Background()
	for _, x := range []struct {
		greska error
		sto    string
	}{
		{propisi.ErrNemaAkta, "Narodne novine nemaju akt 201 u NN 12/2026. Provjeri brojeve ili zalijepi poveznicu."},
		{propisi.ErrNemaTijelaAkta, string(porukaNemaTijela)},
		{propisi.ErrNijeHTML, string(porukaNemaTijela)},
		{propisi.ErrPrevelikaStranica, string(porukaPrevelikaStr)},
		{context.DeadlineExceeded, string(porukaRok)},
		{fmt.Errorf("Get: %w", isteklo{}), string(porukaRok)},
		{presretanje(), string(porukaPresretanje)},
		{errors.New("dial tcp: connection refused"), string(porukaNemaVeze)},
	} {
		svc, _ := servisSDohvatom(t, &lazniDohvat{greska: x.greska})
		_, err := svc.Procitaj(ctx, adminPropisa, ulazZakona)
		var g GreskaPropisa
		if !errors.As(err, &g) || string(g) != x.sto || !strings.Contains(err.Error(), x.greska.Error()) {
			t.Errorf("%v: %v", x.greska, err)
		}
	}
	for _, x := range []struct {
		ulaz UlazPropisa
		sto  GreskaPropisa
	}{
		{UlazPropisa{BrojNN: "84-2010", BrojAkta: "1"}, porukaKriviBroj},
		{UlazPropisa{Poveznica: "https://narodne-novine.nn.hr.primjer.hr/clanci/sluzbeni/2026_03_12_201.html"}, porukaNijeNN},
		{UlazPropisa{BrojNN: "12/2026", BrojAkta: "202", Poveznica: "https://narodne-novine.nn.hr/eli/sluzbeni/2026/12/201"}, porukaRazliciti},
	} {
		svc, _ := servisSDohvatom(t, &lazniDohvat{})
		if _, err := svc.Procitaj(ctx, adminPropisa, x.ulaz); !errors.Is(err, x.sto) {
			t.Errorf("%+v: %v", x.ulaz, err)
		}
	}
	// stranica bez stupca s tekstom akta i računalo bez dohvata
	svc, _ := servisSDohvatom(t, &lazniDohvat{stranice: map[models.IzdanjeNN]string{nnZakona: "<html><body><p>Naslovnica</p></body></html>"}})
	if _, err := svc.Procitaj(ctx, adminPropisa, ulazZakona); !errors.Is(err, porukaNemaTijela) {
		t.Errorf("bez tijela akta: %v", err)
	}
	svc, _ = servisSDohvatom(t, nil)
	if _, err := svc.Procitaj(ctx, adminPropisa, ulazZakona); !errors.Is(err, porukaNemaVeze) {
		t.Errorf("bez dohvata: %v", err)
	}
}

// Adresa iz naziva koju već ima drugi propis dobije godinu izdanja, a naziv
// bez slova daje oznaku zapisa; „ucitaj” je riječ programa
func TestAdresaZauzetaDobijeGodinu(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	stari := zakonNasipa()
	stari.ID, stari.NN = "nn-2001-1-1", models.IzdanjeNN{Godina: 2001, Broj: 1, Akt: 1}
	spremiPropise(t, repo, stari)
	tekst := "Članak 1.\nZakonom se uređuje čuvanje nasipa."
	for naziv, adresa := range map[string]string{"Zakon o čuvanju nasipa": "zakon-o-cuvanju-nasipa-2026", "»«": nnZakona.ID(), "Učitaj": "ucitaj-2026"} {
		pr, err := svc.Procitaj(ctx, adminPropisa, UlazPropisa{IzTeksta: true, BrojNN: "12/2026", BrojAkta: "201", Tekst: tekst, Naziv: naziv})
		if err != nil || pr.Propis.Adresa != adresa {
			t.Errorf("%q: %+v %v", naziv, pr, err)
		}
	}
}

// pregledTeksta je pročitan izmišljen zakon iz zalijepljenog teksta
func pregledTeksta(t *testing.T, svc *PropisiService, nn, akt, naziv, tekst string) *PregledPropisa {
	t.Helper()
	pr, err := svc.Procitaj(context.Background(), adminPropisa, UlazPropisa{IzTeksta: true, BrojNN: nn, BrojAkta: akt, Tekst: tekst, Naziv: naziv})
	if err != nil {
		t.Fatal(err)
	}
	return pr
}

// Spremanje odbija adresu koju koristi program, krivog oblika ili onu koju
// već ima drugi propis; ništa se tada ne sprema
func TestSpremiOdbijaAdresu(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	spremiPropise(t, repo, zakonNasipa())
	pr := pregledTeksta(t, svc, "5/2026", "101", "Plan obrane Primjerova", "Članak 1.\nPlanom se uređuje obrana.")
	for adresa, sto := range map[string]string{
		"ucitaj":                 "Adresu „ucitaj” koristi program. Upiši drugu.",
		"Plan Obrane":            string(porukaKrivaAdresa),
		"zakon-o-cuvanju-nasipa": "Adresu „zakon-o-cuvanju-nasipa” već ima propis „Zakon o čuvanju nasipa”. Upiši drugu.",
		nnZakona.ID():            "Adresu „" + nnZakona.ID() + "” već ima propis „Zakon o čuvanju nasipa”. Upiši drugu.",
	} {
		if _, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{Adresa: adresa}); err == nil || err.Error() != sto {
			t.Errorf("%q: %v", adresa, err)
		}
	}
	if p, err := repo.Get(ctx, pr.Propis.ID); err != nil || p != nil {
		t.Fatalf("odbijen propis je spremljen: %+v %v", p, err)
	}
	p, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{Adresa: " plan-primjerova "})
	if err != nil || p.Adresa != "plan-primjerova" || p.Skupina != "Ostali" {
		t.Fatalf("%+v %v", p, err)
	}
}

// Tekst bez ijednog članka, točke ili priloga nije propis, pa se ne sprema
func TestSpremiBezIjednogClanka(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	pr := pregledTeksta(t, svc, "5/2026", "101", "Nešto", "Ovo nije propis nego obavijest.")
	if _, err := svc.Spremi(context.Background(), adminPropisa, upisivac, pr, OdabirPropisa{}); !errors.Is(err, porukaBezClanka) {
		t.Fatalf("%v", err)
	}
	if p, err := repo.Get(context.Background(), pr.Propis.ID); err != nil || p != nil {
		t.Errorf("spremljeno: %+v %v", p, err)
	}
}

// Isti akt učitan ponovno zadrži adresu, datum prvog učitavanja i izmjene,
// a provjera kaže da je već učitan
func TestPonovnoUcitavanjeZadrzavaAdresu(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	zakon := zakonNasipa()
	zakon.CreatedAt = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	spremiPropise(t, repo, zakon)
	spremiIzmjene(t, repo, izmjenaNasipa(zakon))
	pr := pregledTeksta(t, svc, "12/2026", "201", "Zakon o čuvanju nasipa (pročišćen)", "Članak 1.\nNovi tekst.")
	if pr.Postoji == nil || pr.Propis.Adresa != zakon.Adresa {
		t.Fatalf("pregled: %+v", pr)
	}
	p, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{Adresa: "nova-adresa"})
	if err != nil || p.Adresa != zakon.Adresa || !p.CreatedAt.Equal(zakon.CreatedAt) {
		t.Fatalf("%+v %v", p, err)
	}
	if izmjene, err := repo.Izmjene(ctx, zakon.ID); err != nil || len(izmjene) != 1 {
		t.Errorf("izmjene: %d %v", len(izmjene), err)
	}
}

// Akt kojem je istu adresu prije uzeo drugi akt (dva računala prije
// razmjene) ponovnim učitavanjem zadrži adresu koja vodi na njega, a ne
// adresu starijeg. Propis čija je adresa slučajno oznaka zapisa novog akta
// nije „već učitan”.
func TestPonovnoUcitavanjeIsteAdreseDvaAkta(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	stariji, mladji := zakonNasipa(), zakonNasipa()
	stariji.ID, stariji.NN = "nn-2025-3-40", models.IzdanjeNN{Godina: 2025, Broj: 3, Akt: 40}
	stariji.CreatedAt = time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	mladji.CreatedAt = time.Date(2026, 5, 2, 8, 0, 0, 0, time.UTC)
	spremiPropise(t, repo, stariji, mladji)
	pr := pregledTeksta(t, svc, "12/2026", "201", "Zakon o čuvanju nasipa", "Članak 1.\nNovi tekst.")
	if pr.Postoji == nil || pr.Postoji.ID != mladji.ID || pr.Propis.Adresa != mladji.ID {
		t.Fatalf("pregled: %+v", pr.Postoji)
	}
	p, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{})
	if err != nil || p.Adresa != mladji.ID {
		t.Fatalf("%+v %v", p, err)
	}
	if x, err := repo.PoAdresi(ctx, stariji.Adresa); err != nil || x == nil || x.ID != stariji.ID {
		t.Errorf("adresa starijeg: %+v %v", x, err)
	}
	if err := repo.Ukloni(ctx, mladji.ID, models.Uklanjanje{Razlog: "proba"}); err != nil {
		t.Fatal(err)
	}
	stariji.Adresa = mladji.ID
	spremiPropise(t, repo, stariji)
	if pr := pregledTeksta(t, svc, "12/2026", "201", "Zakon o čuvanju nasipa", "Članak 1.\nNovi tekst."); pr.Postoji != nil {
		t.Errorf("tuđi propis je uzet kao već učitan: %+v", pr.Postoji)
	}
}

// Administrator odredbu poveže s člankom sam: kriv članak se odbija, „-”
// kaže da odredba ne mijenja članke, a izbor ispravlja i prepoznat cilj.
// Pregled na čekanju ostaje kakav je bio.
func TestRucniCiljIzmjene(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	zakon := zakonNasipa()
	spremiPropise(t, repo, zakon)
	pr := &PregledIzmjene{Propis: zakon, Izmjena: *izmjenaNasipa(zakon)}
	if _, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, pr, map[int]string{7: "clanak-999"}, ""); !errors.Is(err, porukaCiljNijeUPropisu) {
		t.Fatalf("kriv članak: %v", err)
	}
	iz, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, pr, map[int]string{7: " clanak-119 ", 1: NeMijenjaClanke, 2: "", 9: "clanak-4", 10: "clanak-1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	// odredba same izmjene i stupanje vezani uz članak mijenjaju taj članak
	for _, u := range iz.Upute[8:10] {
		if !u.MijenjaPropis() || u.Vrsta != models.UputaNeprepoznata {
			t.Errorf("vlastita ili stupanje uz članak: %+v", u)
		}
	}
	if pr.Izmjena.Upute[8].Vrsta != models.UputaVlastita {
		t.Error("izbor je promijenio vrstu u pregledu na čekanju")
	}
	if u := iz.Upute[6]; !u.Rucno || !reflect.DeepEqual(u.Cilj.Clanci, []string{"clanak-119"}) {
		t.Errorf("ručno povezana: %+v", u)
	}
	if u := iz.Upute[0]; !u.Rucno || u.Cilj.Clanci != nil {
		t.Errorf("ne mijenja članke: %+v", u)
	}
	if iz.Upute[1].Rucno || pr.Izmjena.Upute[6].Rucno || len(pr.Izmjena.Upute[0].Cilj.Clanci) != 1 {
		t.Error("izbor je promijenio pregled na čekanju")
	}
	st, err := svc.Propis(ctx, zakon.Adresa)
	if err != nil {
		t.Fatal(err)
	}
	if st.Nepovezane != 0 || len(st.Oznake["clanak-119"]) != 1 || st.Oznake["clanak-119"][0].Natpis != "mijenjan NN 47/26" {
		t.Errorf("oznake: %d nepovezanih, %+v", st.Nepovezane, st.Oznake["clanak-119"])
	}
	for clanak, tekst := range map[string]string{"clanak-4": iz.Upute[8].Tekst, "clanak-1": iz.Upute[9].Tekst} {
		if !imaOdredbu(st.Oznake[clanak], tekst) {
			t.Errorf("uz %s nema odredbe %q: %+v", clanak, tekst, st.Oznake[clanak])
		}
	}
	if iz.Ucitao != "Pero Perić" {
		t.Errorf("učitao %q", iz.Ucitao)
	}
	// ponovno spremanje iste izmjene zadrži datum prvog dodavanja
	drugi, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, pr, nil, "")
	if err != nil || !drugi.CreatedAt.Equal(iz.CreatedAt) {
		t.Errorf("%v %v", drugi, err)
	}
}

// imaOdredbu javlja stoji li odredba s tim tekstom u kojoj oznaci dijela
func imaOdredbu(oznake []OznakaIzmjene, tekst string) bool {
	for _, o := range oznake {
		for _, od := range o.Odredbe {
			if od.Tekst == tekst {
				return true
			}
		}
	}
	return false
}

// Neprepoznata odredba ne priječi spremanje (O10): izmjena se sprema, uz
// članak nema oznake, a naslovnica broji odredbu koju treba povezati
func TestNeprepoznataSeSpremaBezOznake(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	zakon := zakonNasipa()
	spremiPropise(t, repo, zakon)
	izmjena := izmjenaNasipa(zakon)
	pr := &PregledIzmjene{Propis: zakon, Izmjena: *izmjena}
	pr.osvjezi()
	if pr.Odredbi != 9 || pr.Nepovezano != 1 || pr.Prepoznato != 8 {
		t.Errorf("zbroj: %d od %d, %d nepovezanih", pr.Prepoznato, pr.Odredbi, pr.Nepovezano)
	}
	if _, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, pr, nil, ""); err != nil {
		t.Fatal(err)
	}
	st, err := svc.Propis(ctx, zakon.Adresa)
	if err != nil {
		t.Fatal(err)
	}
	if st.Nepovezane != 1 || len(st.NepovezaneIzmjene) != 1 {
		t.Fatalf("nepovezanih %d u %+v", st.Nepovezane, st.NepovezaneIzmjene)
	}
	if n := st.NepovezaneIzmjene[0]; n.NN != nnIzmjene || n.Broj != 1 || n.IzTeksta || n.Poveznica != "/propisi/zakon-o-cuvanju-nasipa/izmjene/"+nnIzmjene.ID() {
		t.Errorf("nepovezana izmjena %+v", n)
	}
	// propis uklonjen dok je pregled čekao
	if _, err := svc.Ukloni(ctx, adminPropisa, upisivac, zakon.Adresa, "krivo učitan"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, pr, nil, ""); !errors.Is(err, ErrNemaPropisa) {
		t.Errorf("izmjena uklonjenog propisa: %v", err)
	}
}

// Izmjena koja ne spominje propis, a ni Narodne novine je ne vežu uz njega,
// dobije upozorenje; ona koja ga spominje u uvodu ne dobije
func TestIzmjenaKojaSeNeVeze(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	spremiPropise(t, repo, zakonNasipa())
	ulaz := func(tekst string) UlazPropisa {
		return UlazPropisa{IzTeksta: true, BrojNN: "47/2026", BrojAkta: "808", Naziv: "Zakon o izmjeni", Tekst: tekst}
	}
	tudja, err := svc.ProcitajIzmjenu(ctx, adminPropisa, "zakon-o-cuvanju-nasipa", ulaz("Članak 1.\nU Zakonu o čuvanju šuma (»Narodne novine«, broj 1/26) u članku 2. riječ »šuma« zamjenjuje se riječju »gaj«."))
	if err != nil || !tudja.NeVezeSe {
		t.Errorf("tuđa izmjena: %+v %v", tudja, err)
	}
	nasa, err := svc.ProcitajIzmjenu(ctx, adminPropisa, nnZakona.ID(), ulaz("Članak 1.\nU Zakonu o čuvanju nasipa (»Narodne novine«, broj 12/26) u članku 2. riječ »nasip« zamjenjuje se riječju »bedem«.\nČlanak 2.\nU članku 300. riječ »x« briše se."))
	if err != nil || nasa.NeVezeSe || nasa.Postoji != nil {
		t.Fatalf("naša izmjena: %+v %v", nasa, err)
	}
	if len(nasa.Upozorenja) == 0 || !strings.Contains(nasa.Upozorenja[len(nasa.Upozorenja)-1].Sto, "300.") {
		t.Errorf("upozorenja: %+v", nasa.Upozorenja)
	}
	if _, err := svc.ProcitajIzmjenu(ctx, adminPropisa, "nema-ga", ulaz("Članak 1.")); !errors.Is(err, ErrNemaPropisa) {
		t.Errorf("izmjena propisa kojeg nema: %v", err)
	}
	if _, err := svc.ProcitajIzmjenu(ctx, adminPropisa, "zakon-o-cuvanju-nasipa", UlazPropisa{IzTeksta: true, BrojNN: "47/2026", BrojAkta: "808"}); !errors.Is(err, porukaBezTeksta) {
		t.Errorf("bez teksta: %v", err)
	}
}

// Uklanjanje traži razlog; propis i izmjena nestaju, a razlog, osoba i
// vrijeme ostaju u zapisu
func TestUklanjanjeTraziRazlog(t *testing.T) {
	_, repo, baza := servisPropisa(t)
	svc := NewPropisiService(repo, nil)
	sat := time.Date(2026, 11, 25, 9, 30, 0, 0, time.FixedZone("CET", 3600))
	svc.sada = func() time.Time { return sat }
	ctx := context.Background()
	zakon := zakonNasipa()
	spremiPropise(t, repo, zakon)
	spremiIzmjene(t, repo, izmjenaNasipa(zakon), drugaIzmjena(zakon))
	if _, err := svc.Ukloni(ctx, adminPropisa, upisivac, zakon.Adresa, "  "); !errors.Is(err, ErrBezRazloga) {
		t.Errorf("propis bez razloga: %v", err)
	}
	if _, err := svc.UkloniIzmjenu(ctx, adminPropisa, upisivac, zakon.Adresa, nnDruge.ID(), ""); !errors.Is(err, ErrBezRazloga) {
		t.Errorf("izmjena bez razloga: %v", err)
	}
	if _, err := svc.UkloniIzmjenu(ctx, adminPropisa, upisivac, zakon.Adresa, "nn-1-1-1", "krivo"); !errors.Is(err, ErrNemaIzmjene) {
		t.Errorf("izmjena koje nema: %v", err)
	}
	if _, err := svc.UkloniIzmjenu(ctx, adminPropisa, upisivac, "nema-ga", nnDruge.ID(), "krivo"); !errors.Is(err, ErrNemaPropisa) {
		t.Errorf("izmjena propisa kojeg nema: %v", err)
	}
	iz, err := svc.UkloniIzmjenu(ctx, adminPropisa, upisivac, zakon.Adresa, nnDruge.ID(), "dvaput učitana")
	if err != nil || iz.NN != nnDruge {
		t.Fatalf("%+v %v", iz, err)
	}
	if ostale, err := repo.Izmjene(ctx, zakon.ID); err != nil || len(ostale) != 1 {
		t.Errorf("ostale izmjene: %d %v", len(ostale), err)
	}
	if _, err := svc.Ukloni(ctx, adminPropisa, upisivac, "nema-ga", "krivo"); !errors.Is(err, ErrNemaPropisa) {
		t.Errorf("propis kojeg nema: %v", err)
	}
	p, err := svc.Ukloni(ctx, adminPropisa, upisivac, zakon.Adresa, " krivo učitan ")
	if err != nil || p.Naziv != zakon.Naziv {
		t.Fatalf("%+v %v", p, err)
	}
	if ostao, err := repo.Get(ctx, zakon.ID); err != nil || ostao != nil {
		t.Errorf("propis ostao: %+v %v", ostao, err)
	}
	knjiga := ledger.New(baza, "ured")
	for _, z := range []struct{ entitet, id, razlog string }{
		{repository.EntityPropisiIzmjene, iz.ID, "dvaput učitana"},
		{repository.EntityPropisi, zakon.ID, "krivo učitan"},
	} {
		u := uklanjanjeIzKnjige(t, knjiga, z.entitet, z.id)
		if u == nil || u.Razlog != z.razlog || u.Tko != upisivac.FullName || !u.Kad.Equal(sat) || u.Kad.Location() != time.UTC {
			t.Errorf("zapis o uklanjanju %s: %+v", z.entitet, u)
		}
	}
}

// uklanjanjeIzKnjige čita zapis o uklanjanju iz zadnje verzije u knjizi
func uklanjanjeIzKnjige(t *testing.T, knjiga *ledger.Recorder, entitet, id string) *models.Uklanjanje {
	t.Helper()
	v, err := knjiga.Latest(context.Background(), entitet, id)
	if err != nil {
		t.Fatal(err)
	}
	var x struct {
		Uklonjeno *models.Uklanjanje `json:"uklonjeno"`
	}
	if err := json.Unmarshal(v.Payload, &x); err != nil || !v.Archived {
		t.Fatalf("%s/%s: arhivirano %v, %v", entitet, id, v.Archived, err)
	}
	return x.Uklonjeno
}

// Kvar baze u učitavanju je greška, a ne prazan pregled ili tiho spremanje
func TestUcitavanjeKvarBaze(t *testing.T) {
	svc, repo, baza := servisPropisa(t)
	ctx := context.Background()
	zakon := zakonNasipa()
	spremiPropise(t, repo, zakon)
	spremiIzmjene(t, repo, izmjenaNasipa(zakon))
	pr := pregledTeksta(t, svc, "12/2026", "201", "Zakon o čuvanju nasipa", "Članak 1.\nTekst.")
	novi := pregledTeksta(t, svc, "5/2026", "101", "Plan obrane Primjerova", "Članak 1.\nTekst.")
	izmjena := &PregledIzmjene{Propis: zakon, Izmjena: *izmjenaNasipa(zakon)}
	ulazIzmjene := UlazPropisa{IzTeksta: true, BrojNN: "47/2026", BrojAkta: "808", Naziv: "Izmjena", Tekst: "Članak 1.\nU članku 2. riječ »a« briše se."}
	baza.Close()
	greske := map[string]error{}
	_, greske["procitaj"] = svc.Procitaj(ctx, adminPropisa, UlazPropisa{IzTeksta: true, BrojNN: "5/2026", BrojAkta: "101", Tekst: "Članak 1.", Naziv: "Plan"})
	_, greske["spremi postojeći"] = svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{})
	_, greske["spremi novi"] = svc.Spremi(ctx, adminPropisa, upisivac, novi, OdabirPropisa{})
	_, greske["procitaj izmjenu"] = svc.ProcitajIzmjenu(ctx, adminPropisa, zakon.Adresa, ulazIzmjene)
	_, greske["spremi izmjenu"] = svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, izmjena, nil, "")
	_, greske["ukloni izmjenu"] = svc.UkloniIzmjenu(ctx, adminPropisa, upisivac, zakon.Adresa, nnIzmjene.ID(), "krivo")
	_, greske["ukloni"] = svc.Ukloni(ctx, adminPropisa, upisivac, zakon.Adresa, "krivo")
	for ime, err := range greske {
		var g GreskaPropisa
		if err == nil || errors.As(err, &g) {
			t.Errorf("%s uz zatvorenu bazu: %v", ime, err)
		}
	}
	if _, err := svc.adresaZauzeta(ctx, "zakon", "x"); err == nil {
		t.Error("provjera adrese uz zatvorenu bazu")
	}
	if _, err := svc.slobodnaAdresa(ctx, models.Propis{Naziv: "Zakon"}); err == nil {
		t.Error("slobodna adresa uz zatvorenu bazu")
	}
}

// Kvar baze nakon čitanja: postojeći propis se pročita, a izmjene ne; i
// prevelik propis dobije rečenicu
func TestUcitavanjeKvarIzmjenaIPrevelikPropis(t *testing.T) {
	svc, repo, baza := servisPropisa(t)
	ctx := context.Background()
	zakon := zakonNasipa()
	spremiPropise(t, repo, zakon)
	if _, err := baza.Exec(`ALTER TABLE propisi_izmjene RENAME TO propisi_izmjene_stare`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Procitaj(ctx, adminPropisa, UlazPropisa{IzTeksta: true, BrojNN: "12/2026", BrojAkta: "201", Tekst: "Članak 1.", Naziv: "Zakon"}); err == nil {
		t.Error("izmjene se nisu mogle pročitati, a pregled je složen")
	}
	if _, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, &PregledIzmjene{Propis: zakon, Izmjena: *izmjenaNasipa(zakon)}, nil, ""); err == nil {
		t.Error("izmjena spremljena bez tablice")
	}
	if _, err := svc.ProcitajIzmjenu(ctx, adminPropisa, zakon.Adresa, UlazPropisa{IzTeksta: true, BrojNN: "47/2026", BrojAkta: "808", Naziv: "I", Tekst: "Članak 1."}); err == nil {
		t.Error("izmjena pročitana bez tablice")
	}
	velik := pregledTeksta(t, svc, "5/2026", "101", "Plan", "Članak 1.\n"+strings.Repeat("Tekst ", 10))
	velik.Propis.Dijelovi[0].Stavci[0].Tekst = strings.Repeat("<>&", repository.NajveciPropis/12) // u JSON-u šest puta dulje
	if _, err := svc.Spremi(ctx, adminPropisa, upisivac, velik, OdabirPropisa{}); !errors.Is(err, porukaPrevelikPropis) {
		t.Errorf("prevelik propis: %v", err)
	}
	velikaIzmjena := *izmjenaNasipa(zakon)
	velikaIzmjena.Dijelovi[0].Stavci[0].Tekst = velik.Propis.Dijelovi[0].Stavci[0].Tekst
	if _, err := baza.Exec(`ALTER TABLE propisi_izmjene_stare RENAME TO propisi_izmjene`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, &PregledIzmjene{Propis: zakon, Izmjena: velikaIzmjena}, nil, ""); !errors.Is(err, porukaPrevelikPropis) {
		t.Errorf("prevelika izmjena: %v", err)
	}
	mali := pregledTeksta(t, svc, "7/2026", "3", "Plan malen", "Članak 1.\nTekst.")
	if _, err := baza.Exec(`CREATE TRIGGER bez_propisa BEFORE INSERT ON propisi BEGIN SELECT RAISE(FAIL, 'kvar'); END`); err != nil {
		t.Fatal(err)
	}
	var g GreskaPropisa
	if _, err := svc.Spremi(ctx, adminPropisa, upisivac, mali, OdabirPropisa{}); err == nil || errors.As(err, &g) {
		t.Errorf("kvar upisa: %v", err)
	}
}

// Opis duljine teksta i raspon brojeva za karticu provjere
func TestOpisTekstaIRaspon(t *testing.T) {
	for n, opis := range map[int]string{1: "oko 1 znak", 3: "oko 3 znaka", 999: "oko 999 znakova", 44321: "oko 44.000 znakova", 1234567: "oko 1.235.000 znakova"} {
		if got := (&PregledPropisa{Znakova: n}).OpisTeksta(); got != opis {
			t.Errorf("%d: %q", n, got)
		}
	}
	jedan := []models.DioPropisa{{Vrsta: models.DioUvod}, {Vrsta: models.DioTocka, Broj: "I."}}
	if got := rasponBrojeva(jedan); got != "I." {
		t.Errorf("jedna točka: %q", got)
	}
	pr := &PregledPropisa{Podjela: propisi.Podjela{Upozorenja: []propisi.Upozorenje{{Vrsta: propisi.UpozorenjeNeprepoznato}, {Vrsta: propisi.UpozorenjePismo}}}}
	if pr.Neprepoznatih() != 1 {
		t.Errorf("neprepoznatih %d", pr.Neprepoznatih())
	}
	if got := NaziviSkupina(); len(got) != 4 || got[3] != "Ostali" {
		t.Errorf("skupine %v", got)
	}
}

// Izbor „Ne mijenja članke” uz prepoznatu odredbu (i u već spremljenoj
// izmjeni) označava je kao odredbu koja ne mijenja propis, pa na potvrdu
// ne šalje sve članke propisa.
func TestNeMijenjaClankeNeTraziPotvrduSvihClanaka(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	zakon := zakonNasipa()
	spremiPropise(t, repo, zakon)
	iz := models.IzmjenaPropisa{
		ID: zakon.ID + "-izmjena-nn-2026-60-1", PropisID: zakon.ID, Naziv: "Izmjena",
		NN: models.IzdanjeNN{Godina: 2026, Broj: 60, Akt: 1}, DatumObjave: "2026-06-01",
		Upute: []models.UputaIzmjene{
			{Redni: 1, Vrsta: models.UputaZamjenaRijeci, Cilj: models.CiljUpute{Clanci: []string{"clanak-2"}}, Stari: "vodočuvar", Novi: "čuvar"},
			{Redni: 2, Vrsta: models.UputaCijeliTekst, Stari: "nasip", Novi: "obala"},
		},
	}
	spremljena, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, &PregledIzmjene{Propis: zakon, Izmjena: iz},
		map[int]string{1: NeMijenjaClanke, 2: NeMijenjaClanke}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range spremljena.Upute {
		if u.MijenjaPropis() || u.Vrsta != models.UputaVlastita {
			t.Errorf("spremljena uputa %d: vrsta=%q mijenja=%v", u.Redni, u.Vrsta, u.MijenjaPropis())
		}
		if got := stanjeUpute(u); got != "ne mijenja članke" {
			t.Errorf("stanje upute %d: %q", u.Redni, got)
		}
	}
	if s := propisi.SloziStanje(*zakon, []models.IzmjenaPropisa{*spremljena}, nil, 1); !s.Potvrdeno || len(s.Cekaju) != 0 {
		t.Fatalf("stanje nove izmjene: potvrđeno=%v, čekaju=%d", s.Potvrdeno, len(s.Cekaju))
	}

	// Već spremljena izmjena iz starije verzije (Rucno: true, prazni Clanci, stara Vrsta)
	stara := &models.IzmjenaPropisa{
		ID: zakon.ID + "-izmjena-nn-2026-61-1", PropisID: zakon.ID, Naziv: "Stara izmjena",
		NN: models.IzdanjeNN{Godina: 2026, Broj: 61, Akt: 1}, DatumObjave: "2026-07-01",
		Upute: []models.UputaIzmjene{
			{Redni: 1, Vrsta: models.UputaZamjenaRijeci, Rucno: true, Stari: "vodočuvar", Novi: "čuvar"},
			{Redni: 2, Vrsta: models.UputaCijeliTekst, Rucno: true, Stari: "nasip", Novi: "obala"},
		},
	}
	if err := repo.SpremiIzmjenu(ctx, stara); err != nil {
		t.Fatal(err)
	}
	if s := propisi.SloziStanje(*zakon, []models.IzmjenaPropisa{*stara}, nil, 1); !s.Potvrdeno || len(s.Cekaju) != 0 {
		t.Errorf("već spremljena izmjena: potvrđeno=%v, čekaju=%d", s.Potvrdeno, len(s.Cekaju))
	}
	for _, u := range stara.Upute {
		if got := stanjeUpute(u); got != "ne mijenja članke" {
			t.Errorf("stanje stare upute %d: %q", u.Redni, got)
		}
	}
	st, err := svc.Propis(ctx, zakon.Adresa)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.CijeliTekst) != 0 {
		t.Errorf("oznake cijelog teksta za staru izmjenu: %+v", st.CijeliTekst)
	}
}

// Kad program nije našao dan stupanja na snagu, administrator ga može
// upisati rukom pri spremanju propisa ili izmjene; krivi oblik datuma se odbija.
func TestRucnoStupanjeNaSnagu(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	pr := pregledTeksta(t, svc, "12/2026", "201", "Pravilnik bez stupanja", "Članak 1.\nTekst.")
	if pr.Stupa() != "" {
		t.Fatalf("očekivano prazno Stupa, dobiveno %q", pr.Stupa())
	}
	var g GreskaPropisa
	if _, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{StupaNaSnagu: "32.13.2026"}); !errors.As(err, &g) {
		t.Fatalf("kriv datum propisa: %v", err)
	}
	p, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{StupaNaSnagu: "2026-04-10"})
	if err != nil || p.StupaNaSnagu != "2026-04-10" {
		t.Fatalf("spremljeni propis: %v %+v", err, p)
	}
	iz := models.IzmjenaPropisa{
		ID: p.ID + "-izmjena-nn-2026-47-808", PropisID: p.ID, Naziv: "Izmjena",
		NN: models.IzdanjeNN{Godina: 2026, Broj: 47, Akt: 808}, DatumObjave: "2026-05-01",
	}
	prIz := &PregledIzmjene{Propis: p, Izmjena: iz}
	if _, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, prIz, nil, "krivi-datum"); !errors.As(err, &g) {
		t.Fatalf("kriv datum izmjene: %v", err)
	}
	sp, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, prIz, nil, "2026-05-09")
	if err != nil || sp.StupaNaSnagu != "2026-05-09" {
		t.Fatalf("spremljena izmjena: %v %+v", err, sp)
	}
	got, err := repo.Izmjena(ctx, sp.ID)
	if err != nil || got == nil || got.StupaNaSnagu != "2026-05-09" {
		t.Errorf("izmjena u bazi: %v %+v", err, got)
	}
}

// Izbor dijelova pri ručnom povezivanju odredbe izmjene nudi i priloge
// propisa, a administrator može odredbu povezati s prilogom.
func TestIzborClanakaUkljucujePriloge(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	tekstPropisa := "PRAVILNIK O OPREMI\nČlanak 1.\nOprema je u prilozima.\nPRILOG 1.\nPOPIS\nOprema A.\nPRILOG II.\nOBRAZAC\nObrazac B."
	pr := pregledTeksta(t, svc, "12/2026", "201", "Pravilnik o opremi", tekstPropisa)
	p, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{})
	if err != nil {
		t.Fatal(err)
	}
	tekstIzmjene := "Članak 1.\nU Pravilniku o opremi u članku 1. riječi: »prilozima« zamjenjuju se riječima: »prilogu«.\n" +
		"Prilog II. zamjenjuje se novim Prilogom II. koji je tiskan uz ovaj Pravilnik."
	prIz, err := svc.ProcitajIzmjenu(ctx, adminPropisa, p.Adresa, UlazPropisa{
		IzTeksta: true, BrojNN: "47/2026", BrojAkta: "808", Naziv: "Izmjena pravilnika o opremi", Tekst: tekstIzmjene,
	})
	if err != nil {
		t.Fatal(err)
	}
	var oznake []string
	for _, c := range prIz.Clanci {
		oznake = append(oznake, c.Oznaka)
	}
	zeli := []string{"clanak-1", "prilog-1", "prilog-ii"}
	if !reflect.DeepEqual(oznake, zeli) {
		t.Fatalf("izbor dijelova: %v, želi %v", oznake, zeli)
	}
	if len(prIz.Izmjena.Upute) != 2 || !reflect.DeepEqual(prIz.Izmjena.Upute[1].Cilj.Clanci, []string{"prilog-ii"}) {
		t.Fatalf("prepoznate upute: %+v", prIz.Izmjena.Upute)
	}
	sp, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, prIz, map[int]string{2: "prilog-1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.Izmjena(ctx, sp.ID)
	if err != nil || got == nil || !reflect.DeepEqual(got.Upute[1].Cilj.Clanci, []string{"prilog-1"}) || !got.Upute[1].Rucno {
		t.Errorf("ručno povezan prilog: %v %+v", err, got)
	}
}

// Ponovno učitavanje postojećeg propisa nudi skupinu u kojoj propis već
// stoji (a ne „Ostali”), čuva je ako se ne promijeni, ali dopušta izbor nove.
func TestPonovnoUcitavanjePropisaNudiPostojecuSkupinu(t *testing.T) {
	svc, _ := servisSDohvatom(t, nil)
	ctx := context.Background()
	pr := pregledTeksta(t, svc, "12/2026", "201", "Zakon o čuvanju nasipa", "Članak 1.\nTekst.")
	if _, err := svc.Spremi(ctx, adminPropisa, upisivac, pr, OdabirPropisa{Skupina: "O obrani od poplava"}); err != nil {
		t.Fatal(err)
	}
	pr2 := pregledTeksta(t, svc, "12/2026", "201", "Zakon o čuvanju nasipa", "Članak 1.\nNovi tekst.")
	if pr2.Postoji == nil || pr2.Propis.Skupina != "O obrani od poplava" {
		t.Fatalf("ponovni pregled nudi skupinu %q, želi %q", pr2.Propis.Skupina, "O obrani od poplava")
	}
	sp, err := svc.Spremi(ctx, adminPropisa, upisivac, pr2, OdabirPropisa{})
	if err != nil || sp.Skupina != "O obrani od poplava" {
		t.Fatalf("spremanje bez promjene skupine: %v %+v", err, sp)
	}
	// Eksplicitan izbor nove skupine pri spremanju mijenja skupinu.
	sp2, err := svc.Spremi(ctx, adminPropisa, upisivac, pr2, OdabirPropisa{Skupina: "O vodama"})
	if err != nil || sp2.Skupina != "O vodama" {
		t.Fatalf("promjena skupine: %v %+v", err, sp2)
	}
	// Zadana skupina u ulazu pregleda ima prednost pred postojećom.
	pr3, err := svc.Procitaj(ctx, adminPropisa, UlazPropisa{
		IzTeksta: true, BrojNN: "12/2026", BrojAkta: "201", Naziv: "Zakon o čuvanju nasipa",
		Tekst: "Članak 1.\nTekst.", Skupina: "Posebna skupina",
	})
	if err != nil || pr3.Propis.Skupina != "Posebna skupina" {
		t.Fatalf("skupina iz ulaza: %v %q", err, pr3.Propis.Skupina)
	}
}

// Ponovno učitavanje iste izmjene prenosi ručne veze na odredbe s istim
// tekstom (uključujući „Ne mijenja članke” i rečenicu s dvije radnje), čuva
// potvrde članaka, a kad se odredbe promijene upozorava na zastarijevanje.
func TestPonovnoUcitavanjeIzmjeneCuvaRucneVezeIPotvrde(t *testing.T) {
	svc, repo := servisSDohvatom(t, nil)
	ctx := context.Background()
	tekstPropisa := "ZAKON O ČUVANJU NASIPA\nČlanak 1.\nStari jedan.\nČlanak 2.\nStari dva.\nČlanak 3.\nStari tri i četiri."
	prP := pregledTeksta(t, svc, "12/2026", "201", "Zakon o čuvanju nasipa", tekstPropisa)
	p, err := svc.Spremi(ctx, adminPropisa, upisivac, prP, OdabirPropisa{})
	if err != nil {
		t.Fatal(err)
	}
	tekstIzmjene := strings.Join([]string{
		"Članak 1.",
		"U Zakonu o čuvanju nasipa u članku 1. riječi: »jedan« zamjenjuju se riječima: »prvi«.",
		"Članak 2.",
		"U članku 3. riječi: »tri« zamjenjuju se riječima: »treći«, a riječi: »četiri« riječima: »četvrti«.",
		"Članak 3.",
		"Nešto u članku se zamjenjuje drugim.",
	}, "\n")
	ulaz := UlazPropisa{IzTeksta: true, BrojNN: "47/2026", BrojAkta: "808", Naziv: "Izmjena zakona", Tekst: tekstIzmjene}
	prIz, err := svc.ProcitajIzmjenu(ctx, adminPropisa, p.Adresa, ulaz)
	if err != nil {
		t.Fatal(err)
	}
	// Redni 1: Ne mijenja članke; Redni 2: ostaje automatski (clanak-3);
	// Redni 3 (druga radnja iste rečenice): ručno na clanak-2;
	// Redni 4 (neprepoznata): ručno na clanak-2.
	iz1, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, prIz, map[int]string{
		1: NeMijenjaClanke,
		3: "clanak-2",
		4: "clanak-2",
	}, "2026-06-09")
	if err != nil {
		t.Fatal(err)
	}
	// Potvrdi sve dijelove koje izmjena dira da stanje bude potvrđeno.
	s0 := propisi.SloziStanje(*p, []models.IzmjenaPropisa{*iz1}, nil, 1)
	for _, c := range s0.Cekaju {
		pt := models.PotvrdaClanka{
			ID: models.IDPotvrde(iz1.ID, c.Oznaka), PropisID: p.ID, IzmjenaID: iz1.ID, Oznaka: c.Oznaka,
			Dio: *c.Prijedlog, Potvrdio: "Pero Perić", PotvrdioID: upisivac.ID.String(),
			OtisakIzmjene: c.OtisakIzmjene, OtisakPrije: c.OtisakPrije,
		}
		if err := repo.SpremiPotvrdu(ctx, &pt); err != nil {
			t.Fatal(err)
		}
	}

	// Ponovno učitavanje iste izmjene prenosi ručne veze i čuva potvrde.
	prIz2, err := svc.ProcitajIzmjenu(ctx, adminPropisa, p.Adresa, ulaz)
	if err != nil {
		t.Fatal(err)
	}
	if prIz2.Postoji == nil || prIz2.Nepovezano != 0 || len(prIz2.Upozorenja) != 0 {
		t.Fatalf("ponovni pregled: postoji=%v nepovezano=%d upozorenja=%+v", prIz2.Postoji != nil, prIz2.Nepovezano, prIz2.Upozorenja)
	}
	if u := prIz2.Izmjena.Upute; !u[0].Rucno || u[0].Cilj.Clanci != nil || u[1].Rucno ||
		!u[2].Rucno || !reflect.DeepEqual(u[2].Cilj.Clanci, []string{"clanak-2"}) ||
		!u[3].Rucno || !reflect.DeepEqual(u[3].Cilj.Clanci, []string{"clanak-2"}) {
		t.Fatalf("prenesene upute: %+v", u)
	}
	iz2, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, prIz2, nil, "2026-06-09")
	if err != nil {
		t.Fatal(err)
	}
	potvrde, err := repo.PotvrdeClanaka(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	sPoslije := propisi.SloziStanje(*p, []models.IzmjenaPropisa{*iz2}, potvrde, 1)
	if !sPoslije.Potvrdeno || len(sPoslije.Cekaju) != 0 {
		t.Fatalf("nakon ponovnog spremanja potvrde su zastarjele: čekaju=%+v", sPoslije.Cekaju)
	}
	if got := propisi.ZadanoStanje(*p, []models.IzmjenaPropisa{*iz2}, potvrde, "2026-12-04"); got != 1 {
		t.Errorf("ZadanoStanje = %d, želi 1", got)
	}

	// Ponovno učitavanje s promijenjenim tekstom i pomaknutim člankom izmjene:
	// prenosi se što ima isti tekst u drugom članku, a upozorava se na
	// neprenesenu vezu i na zastarijevanje potvrda.
	ulazProm := ulaz
	ulazProm.Tekst = strings.Join([]string{
		"Članak 1.",
		"U Zakonu o čuvanju nasipa u članku 1. riječi: »jedan« zamjenjuju se riječima: »prvi«.",
		"Članak 4.",
		"Drugačiji tekst koji se zamjenjuje nečim.",
	}, "\n")
	prIz3, err := svc.ProcitajIzmjenu(ctx, adminPropisa, p.Adresa, ulazProm)
	if err != nil {
		t.Fatal(err)
	}
	var poruke []string
	for _, up := range prIz3.Upozorenja {
		poruke = append(poruke, up.Sto)
	}
	spojeno := strings.Join(poruke, "\n")
	if !strings.Contains(spojeno, "ručnih veza") || !strings.Contains(spojeno, "zastarjeti") {
		t.Errorf("očekivana upozorenja o ručnim vezama i potvrdama, dobiveno: %v", poruke)
	}

	// Ručna veza na dio kojeg u propisu više nema ne prenosi se.
	pBez2 := *p
	pBez2.Dijelovi = []models.DioPropisa{p.Dijelovi[0], p.Dijelovi[2]}
	if err := repo.Spremi(ctx, &pBez2); err != nil {
		t.Fatal(err)
	}
	prIz4, err := svc.ProcitajIzmjenu(ctx, adminPropisa, p.Adresa, ulaz)
	if err != nil {
		t.Fatal(err)
	}
	if prIz4.Izmjena.Upute[3].Rucno || len(prIz4.Izmjena.Upute[3].Cilj.Clanci) != 0 {
		t.Errorf("prenesena veza na nepostojeći dio: %+v", prIz4.Izmjena.Upute[3])
	}
}

// Ponovno učitavanje izmjene bez postojećih potvrda ne daje upozorenje o
// zastarijevanju potvrda, ručno vezana odredba same izmjene prenosi se i može
// zamijeniti novim izborom, a kvar čitanja potvrda vraća grešku.
func TestPonovnoUcitavanjeIzmjeneBezPotvrdaIKvar(t *testing.T) {
	svc, repo, baza := servisPropisa(t)
	ctx := context.Background()
	prP := pregledTeksta(t, svc, "12/2026", "201", "Zakon o čuvanju nasipa", "Članak 1.\nTekst jedan.\nČlanak 2.\nTekst dva.")
	p, err := svc.Spremi(ctx, adminPropisa, upisivac, prP, OdabirPropisa{})
	if err != nil {
		t.Fatal(err)
	}
	ulaz := UlazPropisa{
		IzTeksta: true, BrojNN: "47/2026", BrojAkta: "808", Naziv: "Izmjena",
		Tekst: "Članak 1.\nPrijelazna odredba bez glagola izmjene.",
	}
	pr1, err := svc.ProcitajIzmjenu(ctx, adminPropisa, p.Adresa, ulaz)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, pr1, map[int]string{1: "clanak-1"}, ""); err != nil {
		t.Fatal(err)
	}

	// Odredba je pomaknuta u drugi članak izmjene, bez potvrda u bazi.
	ulazPomak := ulaz
	ulazPomak.Tekst = "Članak 2.\nPrijelazna odredba bez glagola izmjene."
	pr2, err := svc.ProcitajIzmjenu(ctx, adminPropisa, p.Adresa, ulazPomak)
	if err != nil {
		t.Fatal(err)
	}
	if u := pr2.Izmjena.Upute[0]; !u.Rucno || u.Vrsta != models.UputaNeprepoznata || !reflect.DeepEqual(u.Cilj.Clanci, []string{"clanak-1"}) {
		t.Fatalf("prenesena odredba iz drugog članka: %+v", u)
	}
	for _, up := range pr2.Upozorenja {
		if strings.Contains(up.Sto, "zastarjeti") {
			t.Errorf("upozorenje o potvrdama kad potvrda nema: %+v", up)
		}
	}
	// Novi ručni izbor pri ponovnom spremanju pregazi prenesenu vezu.
	sp, err := svc.SpremiIzmjenu(ctx, adminPropisa, upisivac, pr2, map[int]string{1: "clanak-2"}, "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.Izmjena(ctx, sp.ID)
	if err != nil || got == nil || !reflect.DeepEqual(got.Upute[0].Cilj.Clanci, []string{"clanak-2"}) {
		t.Fatalf("zamjena prenesene veze: %v %+v", err, got)
	}

	// Kvar čitanja tablice potvrda vraća grešku umjesto da tiho preskoči upozorenje.
	if _, err := baza.Exec(`ALTER TABLE propisi_potvrde RENAME TO propisi_potvrde_stare`); err != nil {
		t.Fatal(err)
	}
	ulazDrugi := ulaz
	ulazDrugi.Tekst = "Članak 1.\nU članku 1. riječi: »jedan« zamjenjuju se riječima: »prvi«."
	if _, err := svc.ProcitajIzmjenu(ctx, adminPropisa, p.Adresa, ulazDrugi); err == nil {
		t.Error("očekivana greška kad se potvrde ne daju pročitati")
	}
}
