package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"gocop/internal/models"
)

// Na akumulaciji i retenciji vodostaj se u obrazac upisuje u cm na letvi ili
// kao kota vode u m n. J. m. (models/kota_ili_cm.go). Uz polje stoji izbor
// jedinice, a isti vodostaj u drugoj jedinici stranica piše ispod polja
// (brojevi.js). Računa i provjerava program, pa upis radi i bez skripte.

// PoljeVodostaja je polje vodostaja u obrascu, za letvu koja smije primiti
// kotu. Prazne Jedinice znače običnu letvu, s poljem u cm kao i dosad.
type PoljeVodostaja struct {
	Polje      string // ime i id polja s vodostajem
	Natpis     string
	Fokus      bool
	Ime        string // ime polja jedinice
	Jedinice   []string
	Jedinica   string // odabrana
	Vrijednost string
	Druga      string // „= … cm na letvi” ili „= … m n. J. m.”
	Nula       string // kota nule u cm, po kojoj skripta računa drugu jedinicu
	Napomena   string // zašto se nudi samo jedna jedinica
}

// PrimaCm javlja nudi li polje cm na letvi. Samo tada uz njega stoji gumb za
// predznak, jer kota vode nije negativna.
func (p PoljeVodostaja) PrimaCm() bool { return slices.Contains(p.Jedinice, models.JedinicaCm) }

// NatpisJedinice je jedinica kako piše na gumbu i uz polje
func NatpisJedinice(jedinica string) string {
	if jedinica == models.JedinicaM {
		return models.JedinicaKote
	}
	return "cm na letvi"
}

// poljeVodostaja slaže polje za vodostaj cm upisan u jedinici jedinica (prazno
// kad se ne zna). zadnja je jedinica koja se nudi dok vodostaja nema.
func poljeVodostaja(ime string, st *models.Station, cm *int, jedinica, zadnja string) PoljeVodostaja {
	if st == nil || !st.UpisujeKotu() {
		return PoljeVodostaja{}
	}
	p := PoljeVodostaja{Ime: ime, Jedinice: st.JediniceUpisa(), Jedinica: jedinica, Napomena: st.NapomenaJedinice()}
	if nula, ima := st.NulaTrstCm(); ima {
		p.Nula = strconv.Itoa(nula)
	}
	if cm == nil {
		if p.Jedinica == "" {
			p.Jedinica = zadnja
		}
		if !slices.Contains(p.Jedinice, p.Jedinica) {
			p.Jedinica = p.Jedinice[0]
		}
		return p
	}
	kota, uMetrima := st.UMetrima(*cm)
	switch {
	case models.JeKota(*cm), p.Jedinica == models.JedinicaM && uMetrima:
		p.Jedinica, p.Vrijednost = models.JedinicaM, kota
	default:
		p.Jedinica, p.Vrijednost = models.JedinicaCm, strconv.Itoa(*cm)
	}
	if !slices.Contains(p.Jedinice, p.Jedinica) {
		// očitanje upisano dok je letva primala i tu jedinicu ispravlja se u njoj
		p.Jedinice = append([]string{p.Jedinica}, p.Jedinice...)
	}
	p.Druga = st.DrugaJedinica(*cm, p.Jedinica)
	return p
}

// uneseno vrati u polje ono što je bilo upisano kad upis nije prošao, i kad
// se ne da pročitati kao vodostaj
func (p *PoljeVodostaja) uneseno(upit url.Values, polje string) {
	if len(p.Jedinice) == 0 || !upit.Has(polje) {
		return
	}
	p.Vrijednost, p.Druga = strings.TrimSpace(upit.Get(polje)), ""
	if j := upit.Get(p.Ime); slices.Contains(p.Jedinice, j) {
		p.Jedinica = j
	}
}

// polja vodostaja i jedinice u obrascu očitanja, redom prvi i drugi vodostaj
var poljaVodostaja = [2]struct{ polje, jedinica, sto string }{
	{"level_cm", "jedinica", "vodostaj"}, {"level2_cm", "jedinica2", "nizvodni vodostaj"},
}

// poljaVodostajaObrasca su polja vodostaja za letve očitanja
func (h *ReadingsHandler) poljaVodostajaObrasca(r *http.Request, data *ReadingFormData) (out [2]PoljeVodostaja) {
	rd := data.Reading
	letve := h.readingService.LetveOcitanja(r.Context(), rd)
	for i, v := range [2]struct {
		cm       *int
		jedinica string
	}{{rd.LevelCm, rd.Jedinica}, {rd.Level2Cm, rd.Jedinica2}} {
		zadnja := ""
		if st := letve[i]; st != nil && v.cm == nil && len(st.JediniceUpisa()) > 1 {
			zadnja = h.readingService.ZadnjaJedinica(r.Context(), st.ID.String())
		}
		out[i] = poljeVodostaja(poljaVodostaja[i].jedinica, letve[i], v.cm, v.jedinica, zadnja)
		out[i].Polje, out[i].Natpis, out[i].Fokus = poljaVodostaja[i].polje, natpisStrane(data, i == 1), i == 0 && !data.IsEdit
		if data.ErrorMessage != "" {
			out[i].uneseno(r.URL.Query(), poljaVodostaja[i].polje)
		}
	}
	return out
}

// natpisStrane je natpis uz polje: ustava ima uzvodni i nizvodni vodostaj, a
// crpna stanica s dvije letve kanal i vanjsku stranu
func natpisStrane(data *ReadingFormData, drugi bool) string {
	switch {
	case data.IsSluice && drugi:
		return "Nizvodni vodostaj"
	case data.IsSluice:
		return "Uzvodni vodostaj"
	case drugi:
		return "Vanjska strana"
	case data.DrugaLetva:
		return "Unutarnja strana, kanal"
	}
	return "Vodostaj"
}

// vodostajiIzObrasca čita vodostaje na letvama koje smiju primiti kotu, u
// jedinici odabranoj uz polje; na ostalim letvama ostaju kako su pročitani.
// staro je očitanje prije ispravka, nil za novo.
func (h *ReadingsHandler) vodostajiIzObrasca(r *http.Request, rd, staro *models.Reading) error {
	gdje := rd
	if staro != nil {
		gdje = staro
	}
	letve := h.readingService.LetveOcitanja(r.Context(), gdje)
	for i, v := range [2]struct {
		cm       **int
		jedinica *string
		staro    *int
	}{{&rd.LevelCm, &rd.Jedinica, vodostajOcitanja(staro, false)}, {&rd.Level2Cm, &rd.Jedinica2, vodostajOcitanja(staro, true)}} {
		p := poljaVodostaja[i]
		if letve[i] == nil || !letve[i].UpisujeKotu() || !r.Form.Has(p.polje) || strings.TrimSpace(r.FormValue(p.polje)) == "" {
			continue
		}
		cm, jedinica, err := vodostajIzUnosa(*letve[i], r.FormValue(p.polje), r.FormValue(p.jedinica), v.staro)
		if err != nil {
			return porukaVodostaja(p.sto, err)
		}
		*v.cm, *v.jedinica = &cm, jedinica
	}
	return nil
}

// natragNaIspravak je adresa obrasca za ispravak, s upisanim vodostajem i
// jedinicom
func natragNaIspravak(r *http.Request, rd *models.Reading) string {
	upit := url.Values{}
	for _, p := range poljaVodostaja {
		if r.Form.Has(p.jedinica) {
			upit.Set(p.polje, r.FormValue(p.polje))
			upit.Set(p.jedinica, r.FormValue(p.jedinica))
		}
	}
	adresa := "/readings/edit/" + rd.ID.String()
	if len(upit) > 0 {
		adresa += "?" + upit.Encode()
	}
	return adresa
}

func vodostajOcitanja(rd *models.Reading, drugi bool) *int {
	switch {
	case rd == nil:
		return nil
	case drugi:
		return rd.Level2Cm
	}
	return rd.LevelCm
}

// porukaVodostaja uz drugi vodostaj objekta kaže na koji se odnosi
func porukaVodostaja(sto string, err error) error {
	if sto != poljaVodostaja[0].sto {
		return fmt.Errorf("%s: %w", sto, err)
	}
	return err
}

// vodostajIzUnosa čita vodostaj upisan na letvi koja smije primiti kotu i
// vraća što se sprema i jedinicu. Bez jedinice (obrazac otvoren prije
// nadogradnje) vrijedi ona koju letva prima, a kad prima obje, cm. staro je
// vodostaj koji se ispravlja, nil za novi.
func vodostajIzUnosa(st models.Station, upisano, jedinica string, staro *int) (int, string, error) {
	jedinica = jedinicaUnosa(st, jedinica)
	if jedinica == models.JedinicaCm {
		upisano = strings.TrimSuffix(strings.TrimSpace(upisano), "cm")
	}
	v, ok := parseBroj(upisano)
	if !ok {
		return 0, "", fmt.Errorf("vodostaj: „%s“ nije broj", strings.TrimSpace(upisano))
	}
	if jedinica == models.JedinicaCm && staro != nil && !models.JeKota(*staro) {
		cm, err := st.CmIzUnosa(v, decimalaU(upisano)) // vodostaj koji je već u cm ispravlja se u cm
		return cm, jedinica, err
	}
	cm, err := st.RazinaIzUnosa(v, decimalaU(upisano), jedinica)
	return cm, jedinica, err
}

// jedinicaUnosa je poslana jedinica, a kad nije poslana, prva koju letva prima
func jedinicaUnosa(st models.Station, poslana string) string {
	if poslana == models.JedinicaCm || poslana == models.JedinicaM {
		return poslana
	}
	return st.JediniceUpisa()[0]
}

// decimalaU broji decimale u zapisu koji je parseBroj pročitao
func decimalaU(s string) int {
	s = strings.TrimSpace(s)
	i := strings.LastIndexAny(s, ".,")
	if i < 0 {
		return 0
	}
	return len(s) - i - 1
}
