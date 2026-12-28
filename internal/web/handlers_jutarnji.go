package web

import (
	"context"
	"errors"
	"log"
	"net/http"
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
}

// SetJutarnji daje izvozu jutarnjih vodostaja sito kvarova, ručne oznake kvara
// i kalendar blagdana.
func (h *StationsHandler) SetJutarnji(sito func() SitoIzvoza, oznake func(context.Context, string) ([]models.KvarUredjaja, error),
	blagdan func(context.Context) (obracun.Kalendar, error)) {
	h.jutarnji = jutarnjiVeze{sito: sito, oznake: oznake, blagdan: blagdan}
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
		t.Napomene = append(t.Napomene, napomenaBezArhive(t.Stalna))
	}
	procitajJutra(ctx, iz, &t)
	if ctx.Err() != nil {
		return // preglednik je odustao
	}
	if !t.Stalna {
		if err := t.izostaviPrazne(iz.arhiva != nil); err != nil {
			redirectWith(w, r, "/stations", "error", "Tablica nije složena: "+err.Error()+".")
			return
		}
	}
	var sektor *models.Sector
	if h.sektor != nil && izbor.Podrucje.Sektor != "" {
		sektor = h.sektor(ctx, izbor.Podrucje.Sektor)
	}
	posaljiXLSX(w, imeJutara(izbor), knjigaJutara(t, zaglavljeIzvozaLetve(models.Terms(), sektor)))
}

// napomenaBezArhive kaže što u tablici može nedostajati kad arhiva nije
// otvorena; bez stalnih stupaca to može biti i cijela letva.
func napomenaBezArhive(stalna bool) string {
	nedostaje := "starijih dana i letava"
	if stalna {
		nedostaje = "starijih dana"
	}
	return "Arhiva vodostaja na ovom računalu nije otvorena, pa " + nedostaje + " u tablici može nedostajati."
}

// izborJutra čita obrazac. Greška je rečenica za korisnika.
func (h *StationsHandler) izborJutra(r *http.Request, sada time.Time) (izborJutra, error) {
	q := r.URL.Query()
	izbor := izborJutra{Tablica: q.Get("tablica")}
	if izbor.Tablica != tablicaMjerodavne && izbor.Tablica != tablicaRijeke {
		return izbor, errors.New("odaberi letve")
	}
	var err error
	if izbor.Razdoblje, err = razdobljeIz(q.Get("razdoblje"), sada); err != nil {
		return izbor, errors.New("odaberi razdoblje")
	}
	sektori, podrucja := h.sektoriIPodrucja()
	var ok bool
	if izbor.Podrucje, ok = podrucjeIz(q.Get("podrucje"), sektori, podrucja); !ok && izbor.Tablica == tablicaMjerodavne {
		return izbor, errors.New("odaberi područje")
	}
	return izbor, nil
}

var errRegistarJutra = errors.New("registar letava trenutno se ne može pročitati. Pokušaj ponovno")

// tablicaJutra slaže zaglavlje tablice: letve, dane i neradne dane, još bez
// vodostaja.
func (h *StationsHandler) tablicaJutra(ctx context.Context, izbor izborJutra) (tablicaJutra, error) {
	t := tablicaJutra{Razdoblje: izbor.Razdoblje}
	postaje, err := h.stationService.ListStations(ctx, "", "", "", false)
	if err != nil {
		log.Printf("jutarnji vodostaji: letve: %v", err)
		return t, errRegistarJutra
	}
	var letve []letvaJutra
	if izbor.Tablica == tablicaRijeke {
		var nema []string
		letve, nema = letveNaRijekama(postaje)
		t.Podnaslov, t.Stalna = "Mura, Drava i Dunav", true
		if len(nema) > 0 {
			t.Napomene = append(t.Napomene, "U registru nema letava sa šiframa: "+strings.Join(nema, ", ")+".")
		}
	} else {
		t.Podnaslov, t.Dionice = "Mjerodavne letve, "+izbor.Podrucje.Naziv, true
		if letve, err = h.letvePodrucja(ctx, izbor.Podrucje, postaje); err != nil {
			return t, err
		}
	}
	for _, l := range letve {
		t.Stupci = append(t.Stupci, stupacJutra{letvaJutra: l})
	}
	oznaciDvojnike(t.Stupci)
	h.upisiNeradne(ctx, &t)
	return t, nil
}

// letvePodrucja su mjerodavne letve sektora ili branjenog područja. Bez
// ijedne vraća grešku.
func (h *StationsHandler) letvePodrucja(ctx context.Context, p podrucjeJutra, postaje []models.Station) ([]letvaJutra, error) {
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
	letve := mjerodavneLetve(postaje, dionice, vode)
	if len(letve) == 0 {
		return nil, errors.New("na odabranom području nijedna letva nije vezana uz dionicu")
	}
	return letve, nil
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
			s.zabiljezeno, ok = iz.zabiljezeno(ctx, s.Letva)
			s.Rupe.Krajnosti = !ok
		})
	}
	wg.Wait()
}

// imeJutara je ime datoteke: „jutarnji-vodostaji-bp-16-2026-12.xlsx”.
func imeJutara(izbor izborJutra) string {
	podrucje := izbor.Podrucje.Oznaka
	if izbor.Tablica == tablicaRijeke {
		podrucje = "mura-drava-dunav"
	}
	return "jutarnji-vodostaji-" + podrucje + "-" + izbor.Razdoblje.Oznaka + ".xlsx"
}
