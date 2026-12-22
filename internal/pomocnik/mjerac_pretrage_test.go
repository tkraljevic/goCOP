package pomocnik

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Mjerač pretrage (plan ladica, 7.1a): za popis pitanja broji koliko puta
// pretraga da pravi pogodak prvi, među prvih pet, prosječno mjesto (MRR),
// prvi pogodak iz krivog područja, bez pogotka i „ne mogu pročitati”, po
// alatu i ukupno. Mjeri search_knowledge, search_regulations,
// get_regulation_part, list_stations, list_structures i list_sections, kako
// ih vidi model: kroz servis pomoćnika, s JSON odgovorom alata.
//
// U repozitoriju je mali skup na izmišljenim propisima i registrima i na
// pravoj Pomoći (testdata/mjerac/pitanja.jsonl). Puni skup je izvan
// repozitorija i mjeri se nad kopijom baze s pravim ustrojem i propisima,
// samo za čitanje, nikad nad bazom instalacije:
//
//	GOCOP_STVARNA_BAZA=…/gocop.db GOCOP_MJERAC_PITANJA=…/pitanja.jsonl \
//	  go test ./internal/pomocnik -run TestMjeracPretrageStvarnaBaza -v
//
// Ispis je tablica za opis PR-a pretrage. Pitanje je redak JSON-a:
// {id, tekst, uloga, alat, ulaz, ocekivano, podrucje, nesigurno}. ulaz je
// ulaz alata; bez njega je {"query": tekst}. ocekivano su prihvatljivi
// pravi pogoci: sidro Pomoći, poveznica dijela propisa (/propisi/…) ili
// šifra letve, objekta ili dionice; prazno smije biti samo uz nesigurno.
// Ostala polja (izvor, napomena) mjerač ne čita. podrucje je poglavlje Pomoći, adresa
// propisa ili „BP <broj>”; prazno se uzme iz prvog očekivanog pogotka kad se
// to da (Pomoć, propisi). Nesigurna pitanja se ne broje u mjere, nego samo
// u stupcu „nesigurno”. skup (neobavezno) dijeli pitanja istog alata u
// zasebne retke tablice, npr. kratki upiti i cijela pitanja. Uloga se za sada samo bilježi: pita izmišljeni
// djelatnik koji vidi sve, a prava po ulozi dodaje PR 4.

// pitanjeMjeraca je jedan redak popisa pitanja mjerača
type pitanjeMjeraca struct {
	ID        string          `json:"id"`
	Tekst     string          `json:"tekst"`
	Uloga     string          `json:"uloga"`
	Alat      string          `json:"alat"`
	Ulaz      json.RawMessage `json:"ulaz,omitempty"`
	Ocekivano []string        `json:"ocekivano"`
	Podrucje  string          `json:"podrucje,omitempty"`
	Nesigurno bool            `json:"nesigurno,omitempty"`
	Skup      string          `json:"skup,omitempty"`
}

// redak je redak tablice u koji pitanje ulazi: alat, uz skup kad ga ima
func (p pitanjeMjeraca) redak() string {
	if p.Skup == "" {
		return p.Alat
	}
	return p.Alat + " / " + p.Skup
}

// alatiMjeraca su pretrage koje mjerač mjeri, redom ispisa
var alatiMjeraca = []string{"search_knowledge", "search_regulations", "get_regulation_part",
	"list_stations", "list_structures", "list_sections"}

// pogodakMjeraca je jedan pogodak iz odgovora alata: oznaka (sidro Pomoći,
// poveznica dijela propisa ili šifra) i područje kojem pripada
type pogodakMjeraca struct {
	Oznaka   string
	Podrucje string
}

// brojkeMjeraca su mjere jedne pretrage
type brojkeMjeraca struct {
	N, Prvi, Pet, Krivo, Bez, Necitljivo, Nesigurno int
	Mrr                                             float64
}

// dodaj upisuje ishod jednog pitanja: mjesto pravog pogotka (0: nema ga),
// je li prvi pogodak iz krivog područja, bez pogotka, nečitljivo
func (b *brojkeMjeraca) dodaj(i ishodMjeraca) {
	b.N++
	switch {
	case i.necitljivo:
		b.Necitljivo++
		return
	case i.bez:
		b.Bez++
		return
	}
	if i.mjesto == 1 {
		b.Prvi++
	}
	if i.mjesto >= 1 && i.mjesto <= 5 {
		b.Pet++
	}
	if i.mjesto > 0 {
		b.Mrr += 1 / float64(i.mjesto)
	}
	if i.krivo {
		b.Krivo++
	}
}

// ishodMjeraca je ishod jednog pitanja
type ishodMjeraca struct {
	mjesto     int
	krivo, bez bool
	necitljivo bool
	prvi       string
}

// mjeracPretrage zna Pomoć (sidro → odlomak), pa pogodak u podnaslovu ili
// poglavlju očekivanog sidra smatra pravim, i servis s alatima
type mjeracPretrage struct {
	servis *Servis
	pomoc  map[string]Odlomak
	tko    Korisnik
}

// pravaPomoc je predložak Pomoći iz programa
func pravaPomoc(t *testing.T) string {
	t.Helper()
	b, err := webassets.Files.ReadFile("templates/pomoc.html")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// noviMjerac slaže servis pomoćnika nad bazom baza s pravom Pomoći:
// osnovni alati, propisi, letve i registri
func noviMjerac(t *testing.T, baza *sql.DB) *mjeracPretrage {
	t.Helper()
	pomoc := pravaPomoc(t)
	z, err := PripremiZnanje(context.Background(), filepath.Join(t.TempDir(), "sjemenke.db"), pomoc, "mjerac")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = z.Zatvori() // probna baza znanja; mjerenje je gotovo
	})
	knjiga := ledger.New(baza, "mjerac")
	sse := service.NewSSEBroker()
	postaje := repository.NewStationRepository(baza, knjiga)
	objekti := repository.NewStructureRepository(baza, knjiga)
	citanja := repository.NewReadingRepository(baza, knjiga)
	teritorij := repository.NewTerritoryRepository(baza, knjiga)
	dionice := service.NewSectionService(repository.NewSectionRepository(baza, knjiga), sse)
	moduli := service.NewModuleService(repository.NewModuleRepository(baza, knjiga))
	ustroj := service.NewOrgService(repository.NewOrgRepository(baza, knjiga), nil)
	letve := service.NewStationService(postaje, dionice, sse)
	ocitanja := service.NewReadingService(citanja, postaje, objekti, dionice, nil)
	registri := IzvoriRegistara{Dionice: dionice, Teritorij: service.NewTerritoryService(teritorij, dionice),
		Objekti: service.NewStructureService(objekti), Letve: letve, Ocitanja: ocitanja, Ustroj: ustroj, Moduli: moduli,
		Vode: service.NewWatercourseService(repository.NewWatercourseRepository(baza, knjiga))}
	s, err := Novi(Postavke{Moduli: moduli, Zapis: &lazniZapis{}, Alati: slices.Concat(
		OsnovniAlati(Izvori{Ustroj: ustroj, Moduli: moduli, Znanje: z}),
		AlatiPropisa(IzvoriPropisa{Propisi: service.NewPropisiService(repository.NewPropisiRepository(baza, knjiga), nil)}),
		AlatiOcitanja(IzvoriOcitanja{Letve: letve, Ocitanja: ocitanja, Ustroj: ustroj, Moduli: moduli}),
		AlatiRegistara(registri))})
	if err != nil {
		t.Fatal(err)
	}
	m := &mjeracPretrage{servis: s, pomoc: map[string]Odlomak{}, tko: citateljSvega()}
	for _, o := range OdlomciPomoci(pomoc) {
		m.pomoc[o.Sidro] = o
	}
	return m
}

// citateljSvega je izmišljeni glavni rukovoditelj: vidi sve letve, objekte
// i dionice
func citateljSvega() Korisnik {
	return izmisljeni("mjerac", models.Duty{ID: uuid.New(), Title: "Glavni rukovoditelj", Role: models.RoleNationalLeader,
		ScopeType: models.ScopeAll, IsActive: true, IsPrimary: true})
}

// citajPitanjaMjeraca čita popis pitanja (JSONL) iz datoteke put
func citajPitanjaMjeraca(t *testing.T, put string) []pitanjeMjeraca {
	t.Helper()
	f, err := os.Open(put)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = f.Close() // datoteka je otvorena samo za čitanje
	}()
	var out []pitanjeMjeraca
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var p pitanjeMjeraca
		if err := json.Unmarshal(sc.Bytes(), &p); err != nil {
			t.Fatalf("redak %q: %v", sc.Text(), err)
		}
		if !slices.Contains(alatiMjeraca, p.Alat) || (len(p.Ocekivano) == 0 && !p.Nesigurno) {
			t.Fatalf("pitanje %s: alat %q nije na popisu mjerača ili nema očekivanog pogotka", p.ID, p.Alat)
		}
		out = append(out, p)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// izmjeri postavi sva pitanja i vrati mjere po alatu i promašaje
func (m *mjeracPretrage) izmjeri(pitanja []pitanjeMjeraca) (map[string]*brojkeMjeraca, []string) {
	mjere := map[string]*brojkeMjeraca{}
	var promasaji []string
	for _, p := range pitanja {
		b := mjere[p.redak()]
		if b == nil {
			b = &brojkeMjeraca{}
			mjere[p.redak()] = b
		}
		if p.Nesigurno {
			b.Nesigurno++
			continue
		}
		i := m.ishod(p)
		b.dodaj(i)
		if i.mjesto != 1 {
			promasaji = append(promasaji, fmt.Sprintf("%s %s %q: pravi na mjestu %d, prvi %s", p.ID, p.Alat, p.Tekst, i.mjesto, i.prvi))
		}
	}
	return mjere, promasaji
}

// ishod postavi jedno pitanje i nađe mjesto prvog pravog pogotka
func (m *mjeracPretrage) ishod(p pitanjeMjeraca) ishodMjeraca {
	ulaz := p.Ulaz
	if len(ulaz) == 0 {
		ulaz, _ = json.Marshal(map[string]string{"query": p.Tekst}) // mapa tekstova se uvijek da složiti
	}
	rez, err := m.servis.Pozovi(context.Background(), m.tko, p.Alat, ulaz, "mjerac")
	if err != nil {
		return ishodMjeraca{necitljivo: true, prvi: "greška: " + err.Error()}
	}
	b, err := json.Marshal(rez)
	if err != nil {
		return ishodMjeraca{necitljivo: true, prvi: "greška: " + err.Error()}
	}
	pogoci, err := m.pogoci(p.Alat, b)
	if err != nil {
		return ishodMjeraca{necitljivo: true, prvi: "greška: " + err.Error()}
	}
	if len(pogoci) == 0 {
		return ishodMjeraca{bez: true, prvi: "ništa"}
	}
	i := ishodMjeraca{prvi: pogoci[0].Oznaka}
	for k, pg := range pogoci {
		if m.pravi(pg.Oznaka, p.Ocekivano) {
			i.mjesto = k + 1
			break
		}
	}
	podrucje := cmpOr(p.Podrucje, m.podrucjeOznake(p.Ocekivano[0]))
	i.krivo = i.mjesto != 1 && podrucje != "" && pogoci[0].Podrucje != podrucje
	return i
}

// cmpOr je prvi neprazan tekst
func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// pravi: oznaka pogotka je jedan od očekivanih; za Pomoć i kad je očekivan
// njegov podnaslov h3 ili poglavlje
func (m *mjeracPretrage) pravi(oznaka string, ocekivano []string) bool {
	if slices.Contains(ocekivano, oznaka) {
		return true
	}
	o, ok := m.pomoc[oznaka]
	return ok && (slices.Contains(ocekivano, o.Podnaslov) || slices.Contains(ocekivano, o.Poglavlje))
}

// podrucjeOznake je područje oznake kad se da izračunati: poglavlje
// odlomka Pomoći ili adresa propisa; inače prazno
func (m *mjeracPretrage) podrucjeOznake(oznaka string) string {
	if o, ok := m.pomoc[oznaka]; ok {
		return cmpOr(o.Poglavlje, o.Sidro)
	}
	if adresa, ok := strings.CutPrefix(oznaka, "/propisi/"); ok {
		propis, _, _ := strings.Cut(adresa, "/")
		return propis
	}
	return ""
}

// pogoci izvadi pogotke iz JSON odgovora alata, redom kojim ih model vidi
func (m *mjeracPretrage) pogoci(alat string, b []byte) ([]pogodakMjeraca, error) {
	var out []pogodakMjeraca
	switch alat {
	case "search_knowledge":
		var o OdgovorZnanja
		if err := json.Unmarshal(b, &o); err != nil {
			return nil, err
		}
		for _, r := range o.Results {
			sidro := strings.TrimPrefix(r.Link, "/pomoc#")
			out = append(out, pogodakMjeraca{Oznaka: sidro, Podrucje: cmpOr(m.podrucjeOznake(sidro), "uputa")})
		}
	case "search_regulations":
		var o OdgovorPretragePropisa
		if err := json.Unmarshal(b, &o); err != nil {
			return nil, err
		}
		for _, r := range o.Results {
			out = append(out, pogodakMjeraca{Oznaka: r.Link, Podrucje: m.podrucjeOznake(r.Link)})
		}
	case "get_regulation_part":
		var o OdgovorDijelaPropisa
		if err := json.Unmarshal(b, &o); err != nil {
			return nil, err
		}
		out = append(out, pogodakMjeraca{Oznaka: o.Part.Link, Podrucje: m.podrucjeOznake(o.Part.Link)})
	default:
		return pogociRegistra(alat, b)
	}
	return out, nil
}

// pogociRegistra izvadi šifre i branjena područja iz popisa letava,
// objekata ili dionica
func pogociRegistra(alat string, b []byte) ([]pogodakMjeraca, error) {
	var o struct {
		Stations   []LetvaPopisa   `json:"stations"`
		Structures []ObjektPopisa  `json:"structures"`
		Sections   []DionicaPopisa `json:"sections"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, err
	}
	bp := func(n int) string { return fmt.Sprintf("BP %d", n) }
	var out []pogodakMjeraca
	switch alat {
	case "list_stations":
		for _, l := range o.Stations {
			pg := pogodakMjeraca{Oznaka: l.Code}
			if len(l.Areas) > 0 {
				pg.Podrucje = bp(l.Areas[0])
			}
			out = append(out, pg)
		}
	case "list_structures":
		for _, s := range o.Structures {
			out = append(out, pogodakMjeraca{Oznaka: s.Code, Podrucje: bp(s.AreaID)})
		}
	default:
		for _, d := range o.Sections {
			out = append(out, pogodakMjeraca{Oznaka: d.Code, Podrucje: bp(d.AreaID)})
		}
	}
	return out, nil
}

// tablicaMjeraca je tablica mjera za opis PR-a: redak po alatu (i skupu),
// redom alata, i ukupno
func tablicaMjeraca(mjere map[string]*brojkeMjeraca) string {
	var sb strings.Builder
	sb.WriteString("| pretraga | pitanja | prvi | u prvih 5 | MRR | krivo područje | bez pogotka | ne mogu pročitati | nesigurno |\n")
	sb.WriteString("|---|---|---|---|---|---|---|---|---|\n")
	var ukupno brojkeMjeraca
	redak := func(ime string, b brojkeMjeraca) {
		if b.N == 0 && b.Nesigurno == 0 {
			return
		}
		mrr := 0.0
		if b.N > 0 {
			mrr = b.Mrr / float64(b.N)
		}
		fmt.Fprintf(&sb, "| %s | %d | %d | %d | %s | %d | %d | %d | %d |\n", ime, b.N, b.Prvi, b.Pet,
			strings.Replace(fmt.Sprintf("%.2f", mrr), ".", ",", 1), b.Krivo, b.Bez, b.Necitljivo, b.Nesigurno)
	}
	var retci []string
	for r := range mjere {
		retci = append(retci, r)
	}
	slices.SortFunc(retci, func(a, b string) int {
		alatA, _, _ := strings.Cut(a, " / ")
		alatB, _, _ := strings.Cut(b, " / ")
		if d := slices.Index(alatiMjeraca, alatA) - slices.Index(alatiMjeraca, alatB); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	for _, r := range retci {
		b := *mjere[r]
		redak(r, b)
		ukupno.N += b.N
		ukupno.Prvi += b.Prvi
		ukupno.Pet += b.Pet
		ukupno.Mrr += b.Mrr
		ukupno.Krivo += b.Krivo
		ukupno.Bez += b.Bez
		ukupno.Necitljivo += b.Necitljivo
		ukupno.Nesigurno += b.Nesigurno
	}
	redak("ukupno", ukupno)
	return sb.String()
}

// Mali skup u repozitoriju: izmišljeni propisi, letve, objekti i dionice
// i prava Pomoć. Tablica je zaključana, pa promjena pretrage koja je mijenja
// mora promijeniti i ovaj test, uz objašnjenje u PR-u. m-19 („obrane”) je
// prvi jer riječ stoji u nazivu Plana obrane. Krivo područje imaju m-22 (prvi
// je letva drugog BP-a, prava druga) i m-23 (prvi je odlomak iz poglavlja Prognoze, pravi iz
// Naslovne je treći); m-20 (pitanje bez područja) i m-21 (pravi prvi, iz drugog
// propisa nego prvi očekivani) nisu krivo područje. m-24 („voda”) čuva da
// kratka riječ ne dovuče vodostaje i vodotoke ispred pravog odlomka. m-25
// traži letvu s područjem: prvi je kriva letva u istom BP-u (Ravnica prije
// Donje Ravnice), pa to je promašaj, ali ne krivo područje.
func TestMjeracPretrage(t *testing.T) {
	o := novaOkolinaRegistara(t)
	repo := repository.NewPropisiRepository(o.baza, o.knjiga)
	for _, p := range []*models.Propis{zakonProbe(), planProbe(), aktIzvanNN()} {
		if err := repo.Spremi(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	o.postaja(t, repository.NewStationRepository(o.baza, o.knjiga), models.Station{Code: "p-donja-ravnica",
		Name: "Donja Ravnica", Watercourse: "Ravna", PratePodrucja: []int{91}})
	m := noviMjerac(t, o.baza)
	mjere, promasaji := m.izmjeri(citajPitanjaMjeraca(t, filepath.Join("testdata", "mjerac", "pitanja.jsonl")))
	tablica := tablicaMjeraca(mjere)
	t.Logf("\n%s\n%s", tablica, strings.Join(promasaji, "\n"))
	want := "| pretraga | pitanja | prvi | u prvih 5 | MRR | krivo područje | bez pogotka | ne mogu pročitati | nesigurno |\n" +
		"|---|---|---|---|---|---|---|---|---|\n" +
		"| search_knowledge | 6 | 5 | 6 | 0,92 | 1 | 0 | 0 | 0 |\n" +
		"| search_regulations | 5 | 4 | 4 | 0,80 | 0 | 1 | 0 | 1 |\n" +
		"| get_regulation_part | 3 | 2 | 2 | 0,67 | 0 | 0 | 1 | 0 |\n" +
		"| list_stations | 5 | 2 | 5 | 0,70 | 1 | 0 | 0 | 0 |\n" +
		"| list_structures | 3 | 1 | 2 | 0,50 | 0 | 1 | 0 | 0 |\n" +
		"| list_sections | 2 | 2 | 2 | 1,00 | 0 | 0 | 0 | 0 |\n" +
		"| ukupno | 24 | 16 | 21 | 0,77 | 2 | 2 | 1 | 1 |\n"
	if tablica != want {
		t.Errorf("tablica mjerača:\n%s\nželim:\n%s", tablica, want)
	}
}

// Puni skup nad kopijom baze s pravim ustrojem i propisima, samo za
// čitanje; bez GOCOP_STVARNA_BAZA i GOCOP_MJERAC_PITANJA se preskače
func TestMjeracPretrageStvarnaBaza(t *testing.T) {
	put, pitanja := os.Getenv("GOCOP_STVARNA_BAZA"), os.Getenv("GOCOP_MJERAC_PITANJA")
	if put == "" || pitanja == "" {
		t.Skip("mjerač pretrage treba kopiju baze i puni popis pitanja: GOCOP_STVARNA_BAZA=<gocop.db kopije> " +
			"GOCOP_MJERAC_PITANJA=<pitanja.jsonl>")
	}
	// staza kao URI: upitnik ili # u imenu mape ne smiju postati dio upita
	baza, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: put, RawQuery: "mode=ro"}).String())
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	mjere, promasaji := noviMjerac(t, baza).izmjeri(citajPitanjaMjeraca(t, pitanja))
	t.Logf("\n%s\n%s", tablicaMjeraca(mjere), strings.Join(promasaji, "\n"))
}

// Mjere broje svaki ishod na svom mjestu: prvi, u prvih pet, MRR, krivo
// područje samo uz promašen prvi, bez pogotka i nečitljivo odvojeno
func TestBrojkeMjeraca(t *testing.T) {
	var b brojkeMjeraca
	for _, i := range []ishodMjeraca{{mjesto: 1}, {mjesto: 2, krivo: true}, {mjesto: 7}, {bez: true}, {necitljivo: true}} {
		b.dodaj(i)
	}
	if b != (brojkeMjeraca{N: 5, Prvi: 1, Pet: 2, Krivo: 1, Bez: 1, Necitljivo: 1, Mrr: 1 + 0.5 + 1.0/7}) {
		t.Errorf("brojke %+v", b)
	}
	mjere := map[string]*brojkeMjeraca{"list_sections": &b, "search_knowledge / pitanja": {Nesigurno: 1},
		"search_knowledge": {}, "list_stations": {}}
	want := "| search_knowledge / pitanja | 0 | 0 | 0 | 0,00 | 0 | 0 | 0 | 1 |\n" +
		"| list_sections | 5 | 1 | 2 | 0,33 | 1 | 1 | 1 | 0 |\n" +
		"| ukupno | 5 | 1 | 2 | 0,33 | 1 | 1 | 1 | 1 |\n"
	if tab := tablicaMjeraca(mjere); !strings.HasSuffix(tab, want) || strings.Contains(tab, "list_stations") {
		t.Errorf("tablica:\n%s", tab)
	}
}
