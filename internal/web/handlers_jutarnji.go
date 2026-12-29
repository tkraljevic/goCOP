package web

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/obracun"
)

// jutarnjiVeze je ono što izvoz jutarnjih vodostaja treba uz registar letava,
// očitanja i arhivu koje rukovatelj već ima.
type jutarnjiVeze struct {
	sito    func() SitoIzvoza
	oznake  func(ctx context.Context, letva string) ([]models.KvarUredjaja, error)
	blagdan func(ctx context.Context) (obracun.Kalendar, error)
	objekti objektiPodrucja
}

// objektiPodrucja čita objekte kojima je sektor ili branjeno područje (0 = cijeli
// sektor) matično.
type objektiPodrucja func(ctx context.Context, sektor string, podrucje int) ([]models.Structure, error)

// SetJutarnji daje izvozu jutarnjih vodostaja sito kvarova, ručne oznake kvara,
// kalendar blagdana i registar objekata.
func (h *StationsHandler) SetJutarnji(sito func() SitoIzvoza, oznake func(context.Context, string) ([]models.KvarUredjaja, error),
	blagdan func(context.Context) (obracun.Kalendar, error), objekti objektiPodrucja) {
	h.jutarnji = jutarnjiVeze{sito: sito, oznake: oznake, blagdan: blagdan, objekti: objekti}
}

func (s *Server) maticniObjekti(ctx context.Context, sektor string, podrucje int) ([]models.Structure, error) {
	if s.structureService == nil {
		return nil, nil
	}
	return s.structureService.ListMaticne(ctx, sektor, podrucje, "", "")
}

// izborJutra je ono što je u obrascu odabrano, provjereno prema registru.
type izborJutra struct {
	Tablica   string
	Podrucje  podrucjeJutra
	Razdoblje razdobljeJutra
}

// Datoteka se slaže iz stotina tisuća očitanja, pa se letve čitaju po
// nekoliko odjednom.
const jutraIstodobno = 4

// JutarnjiXLSX šalje Excel s jutarnjim vodostajima za odabrano područje,
// tablicu i razdoblje.
func (h *StationsHandler) JutarnjiXLSX(w http.ResponseWriter, r *http.Request) {
	ctx, sada := r.Context(), time.Now()
	izbor, err := h.izborJutra(r, sada)
	if err != nil {
		redirectWith(w, r, "/stations", "error", "Tablica nije složena: "+err.Error()+".")
		return
	}
	t, err := h.tablicaJutra(ctx, izbor)
	if err != nil {
		redirectWith(w, r, "/stations", "error", "Tablica nije složena: "+err.Error()+".")
		return
	}
	iz := h.izvoriJutra()
	if iz.arhiva == nil {
		t.Napomene = append(t.Napomene, napomenaBezArhive(t.Stupci))
	}
	procitajJutra(ctx, iz, &t)
	if ctx.Err() != nil {
		return // preglednik je odustao
	}
	if err := t.izostaviPrazne(iz.arhiva != nil); err != nil {
		redirectWith(w, r, "/stations", "error", "Tablica nije složena: "+err.Error()+".")
		return
	}
	var sektor *models.Sector
	if h.sektor != nil && izbor.Podrucje.Sektor != "" {
		sektor = h.sektor(ctx, izbor.Podrucje.Sektor)
	}
	posaljiXLSX(w, imeJutara(izbor), knjigaJutara(t, zaglavljeIzvozaLetve(models.Terms(), sektor)))
}

// napomenaBezArhive kaže što u tablici može nedostajati kad arhiva nije
// otvorena; kad svi stupci nisu stalni, to može biti i cijela letva.
func napomenaBezArhive(stupci []stupacJutra) string {
	nedostaje := "starijih dana"
	if slices.ContainsFunc(stupci, func(s stupacJutra) bool { return !s.Stalna }) {
		nedostaje += " i letava"
	}
	return "Arhiva vodostaja na ovom računalu nije otvorena, pa " + nedostaje + " u tablici može nedostajati."
}

// izborJutra čita obrazac. Greška je rečenica za korisnika.
func (h *StationsHandler) izborJutra(r *http.Request, sada time.Time) (izborJutra, error) {
	q := r.URL.Query()
	izbor := izborJutra{Tablica: q.Get("tablica")}
	if _, ok := nazivTablice(izbor.Tablica); !ok {
		return izbor, errors.New("odaberi tablicu")
	}
	var err error
	if izbor.Razdoblje, err = razdobljeIz(q.Get("razdoblje"), sada); err != nil {
		return izbor, errors.New("odaberi razdoblje")
	}
	sektori, podrucja := h.sektoriIPodrucja()
	var ok bool
	if izbor.Podrucje, ok = podrucjeIz(q.Get("podrucje"), sektori, podrucja); !ok && izbor.Tablica != tablicaRijeke {
		return izbor, errors.New("odaberi područje")
	}
	return izbor, nil
}

var errRegistarJutra = errors.New("registar letava trenutno se ne može pročitati. Pokušaj ponovno")

// tablicaJutra slaže zaglavlje tablice: letve, dane i neradne dane, još bez
// vodostaja.
func (h *StationsHandler) tablicaJutra(ctx context.Context, izbor izborJutra) (tablicaJutra, error) {
	t := tablicaJutra{Podnaslov: izbor.naslov(), Razdoblje: izbor.Razdoblje, Zajednicka: izbor.Tablica == tablicaRijeke}
	postaje, err := h.stationService.ListStations(ctx, "", "", "", false)
	if err != nil {
		log.Printf("jutarnji vodostaji: letve: %v", err)
		return t, errRegistarJutra
	}
	var podrucne []letvaJutra
	if !t.Zajednicka {
		if podrucne, err = h.letvePodrucja(ctx, izbor, postaje); err != nil {
			return t, err
		}
	}
	letve, nema, err := odaberiLetve(izbor.Tablica, postaje, podrucne)
	if err != nil {
		return t, err
	}
	if len(nema) > 0 {
		t.Napomene = append(t.Napomene, "U registru nema letava sa šiframa: "+strings.Join(nema, ", ")+".")
	}
	for _, l := range letve {
		t.Stupci = append(t.Stupci, stupacJutra{letvaJutra: l})
	}
	oznaciDvojnike(t.Stupci)
	h.upisiNeradne(ctx, &t)
	return t, nil
}

// letvePodrucja su letve odabranog sektora ili branjenog područja, redom niz
// vodu: one uz dionice, a kad nisu odabrane samo mjerodavne, i one na crpnim
// stanicama i ustavama. Mali vodotoci cijelog sektora slažu se po područjima.
func (h *StationsHandler) letvePodrucja(ctx context.Context, izbor izborJutra, postaje []models.Station) ([]letvaJutra, error) {
	p := izbor.Podrucje
	dionice, err := h.sectionService.ListSections(p.Sektor, p.Podrucje, "")
	if err != nil {
		log.Printf("jutarnji vodostaji: dionice: %v", err)
		return nil, errRegistarJutra
	}
	vode, err := h.watercourseService.ListWatercourses(ctx, "", "", false)
	if err != nil {
		log.Printf("jutarnji vodostaji: vode: %v", err)
		return nil, errRegistarJutra
	}
	objekti, err := h.objektiJutra(ctx, izbor)
	if err != nil {
		log.Printf("jutarnji vodostaji: objekti: %v", err)
		return nil, errRegistarJutra
	}
	poPodrucjima := izbor.Tablica == tablicaMali && p.Podrucje == 0
	letve := podrucneLetve(postaje, dionice, objekti, vode, poPodrucjima)
	if izbor.Tablica == tablicaMali || izbor.Tablica == tablicaMjerodavne {
		preljevi := kotePreljeva(dionice)
		for i := range letve {
			if kota, ima := preljevi[letve[i].Letva.ID.String()]; ima {
				letve[i].Preljev = &kota
			}
		}
	}
	return letve, nil
}

// objektiJutra su crpne stanice i ustave odabranog područja; za tablicu
// mjerodavnih letava nijedna.
func (h *StationsHandler) objektiJutra(ctx context.Context, izbor izborJutra) ([]models.Structure, error) {
	if izbor.Tablica == tablicaMjerodavne || h.jutarnji.objekti == nil {
		return nil, nil
	}
	objekti, err := h.jutarnji.objekti(ctx, izbor.Podrucje.Sektor, izbor.Podrucje.Podrucje)
	return slices.DeleteFunc(objekti, func(o models.Structure) bool {
		return o.Kind != models.StructureKindPumpingStation && o.Kind != models.StructureKindSluice
	}), err
}

// upisiNeradne daje tablici kalendar iz postavki. Kad se blagdani ne daju
// pročitati, sjenčaju se samo vikendi i to piše ispod tablice.
func (h *StationsHandler) upisiNeradne(ctx context.Context, t *tablicaJutra) {
	var blagdani obracun.Kalendar = obracun.Hrvatski{}
	if h.jutarnji.blagdan != nil {
		var err error
		if blagdani, err = h.jutarnji.blagdan(ctx); err != nil {
			log.Printf("jutarnji vodostaji: blagdani: %v", err)
			t.Napomene = append(t.Napomene, "Blagdani se nisu dali pročitati, pa su sivi samo vikendi.")
		}
	}
	t.Neradni = func(d time.Time) bool {
		return d.Weekday() == time.Saturday || d.Weekday() == time.Sunday || (blagdani != nil && blagdani.Blagdan(d))
	}
}

func (h *StationsHandler) izvoriJutra() izvoriJutra {
	iz := izvoriJutra{ocitanja: h.readingService.List, oznake: h.jutarnji.oznake, krajnosti: h.krajnostiJutra}
	iz.arhiva = h.arh()
	if h.ispravci != nil {
		iz.ispravci = h.ispravci()
	}
	if h.biljeske != nil {
		iz.biljeske = h.biljeske()
	}
	if h.jutarnji.sito != nil {
		iz.sito = h.jutarnji.sito()
	}
	return iz
}

// krajnostiJutra su najviši i najniži vodostaj kakve pokazuje kartica letve.
func (h *StationsHandler) krajnostiJutra(ctx context.Context, st models.Station) ([]models.KrajnostIzNiza, bool) {
	var sazetak []models.SazetakVelicine
	if a := h.arh(); a != nil && st.Code != "" {
		var err error
		if sazetak, err = a.SazetakZapamcen(ctx, st.Code); err != nil {
			log.Printf("jutarnji vodostaji (%s): sažetak arhive: %v", st.Code, err)
			return nil, false
		}
	}
	k, napomena := h.krajnostiLetve(ctx, st, sazetak)
	return k, napomena != KrajnostiNeCitaju && napomena != KrajnostiNeProvjerene
}

// procitajJutra upisuje vodostaje u stupce tablice.
func procitajJutra(ctx context.Context, iz izvoriJutra, t *tablicaJutra) {
	red := make(chan struct{}, jutraIstodobno)
	var wg sync.WaitGroup
	for i := range t.Stupci {
		red <- struct{}{}
		wg.Go(func() {
			defer func() { <-red }()
			s := &t.Stupci[i]
			s.Jutra, s.Rupe = iz.jutraLetve(ctx, s.Letva, t.Razdoblje.Dani)
			var ok bool
			if s.zabiljezeno, ok = iz.zabiljezeno(ctx, s.Letva, vodiKotu(s.Letva, s.Jutra)); ok {
				s.dodajJutra(s.Jutra)
			}
			s.Rupe.Krajnosti = !ok
		})
	}
	wg.Wait()
}

// naslov je podnaslov tablice: koje su letve u njoj i, osim u zajedničkoj, za
// koje područje.
func (i izborJutra) naslov() string {
	switch i.Tablica {
	case tablicaMjerodavne:
		return "Mjerodavne letve, " + i.Podrucje.Naziv
	case tablicaRijeke:
		return "Mura, Drava i Dunav"
	}
	naziv, _ := nazivTablice(i.Tablica)
	return naziv + ", " + i.Podrucje.Naziv
}

// imeJutara je ime datoteke: „jutarnji-vodostaji-bp-16-2026-12.xlsx”.
func imeJutara(izbor izborJutra) string {
	letve := izbor.Tablica
	switch letve {
	case tablicaMjerodavne:
		letve = izbor.Podrucje.Oznaka
	case tablicaRijeke:
		letve = "mura-drava-dunav"
	case tablicaMali:
		letve += "-" + izbor.Podrucje.Oznaka
	}
	return "jutarnji-vodostaji-" + letve + "-" + izbor.Razdoblje.Oznaka + ".xlsx"
}
