package web

// Razgovor s Letvicom (plan „Letvica: demo izdanje”, PR 2). Prijavljeni
// korisnik pita, Letvica čita goCOP alatima pomoćnika s njegovim pravima i
// odgovara. Letvica postoji samo na čvoru s upisanim modelom
// (pomocnik-model.json uz bazu). Tuđim očima se ne razgovara: pitanje bi
// otišlo modelu u tuđe ime.
//
// Odgovor zna trajati minutama (spori lokalni model), pa ruta ima dug rok
// (rokovi.go). Jedno pitanje po korisniku odjednom i granica u minuti, kao
// na /mcp. Modelu ide jedno pitanje odjednom, a najviše tri čekaju red
// (redLetvice).

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
)

// PutLetvice je adresa pitanja Letvici (ruta je u server.go)
const PutLetvice = "/letvica/pitaj"

// Granice pitanja u minuti: po korisniku i za sve zajedno
const (
	pitanjaPoKorisniku = 20
	pitanjaUkupno      = 60
)

// letvicaNaCvoru: na ovom čvoru je upisan model, pa stranice pokazuju
// značku (funkcija predloška letvica)
var letvicaNaCvoru atomic.Bool

// letvicaUkljucena je funkcija predloška: ima li čvor Letvicu
func letvicaUkljucena() bool { return letvicaNaCvoru.Load() }

// OznakaLetvice stoji crveno u oknu razgovora dok model nije dovoljno
// treniran (Odluke (3. 12. 2026.)); na samoj znački je nema. Miče se tek
// kad korisnik kaže da je model dovoljno treniran: prazna se ne pokazuje.
const OznakaLetvice = "EKSPERIMENTALNO"

// letvicaOznaka je funkcija predloška: oznaka u oknu razgovora
func letvicaOznaka() string { return OznakaLetvice }

// Upozorenja administratoru u oknu razgovora, kad model (adapter) nije
// učen uz uputu i alate ovog izdanja (otisak, internal/pomocnik/otisak.go)
const (
	upozorenjeOtisakDrugi    = "Model (adapter) nije učen za ovo izdanje. Odgovori mogu biti lošiji."
	upozorenjeOtisakNepoznat = "Nije poznato za koje je izdanje model (adapter) učen."
)

// otisakLetvice je pomocnik.StanjeOtiska modela na ovom čvoru
var otisakLetvice atomic.Int32

// verzijaLetvice je verzija modela (adaptera) za korisnika, npr.
// „model (adapter) 0.1”
var verzijaLetvice atomic.Value

// letvicaVerzija je funkcija predloška: verzija modela (adaptera) u
// zaglavlju razgovora, za sve (Odluke (3. 12. 2026.))
func letvicaVerzija() string {
	v, _ := verzijaLetvice.Load().(string)
	return v
}

// letvicaUpozorenje je funkcija predloška: upozorenje administratoru, ili
// prazno kad je model učen za ovo izdanje
func letvicaUpozorenje() string {
	switch pomocnik.StanjeOtiska(otisakLetvice.Load()) {
	case pomocnik.OtisakDrugi:
		return upozorenjeOtisakDrugi
	case pomocnik.OtisakNepoznat:
		return upozorenjeOtisakNepoznat
	default:
		return ""
	}
}

// upitLetvici je tijelo zahtjeva
type upitLetvici struct {
	Pitanje  string             `json:"pitanje"`
	Povijest []pomocnik.Izmjena `json:"povijest"`
}

// odgovorLetvice je tijelo odgovora; Greska je poruka za korisnika
type odgovorLetvice struct {
	Tekst     string   `json:"tekst,omitempty"`
	Pogledala []string `json:"pogledala,omitempty"`
	Model     string   `json:"model,omitempty"`
	Vanjski   bool     `json:"vanjski,omitempty"`
	Greska    string   `json:"greska,omitempty"`
}

// Poruke korisniku
const (
	porukaLetvicaIskljucena  = "Letvica nije uključena na ovom računalu."
	porukaLetvicaTudjim      = "Tuđim očima Letvica ne odgovara."
	porukaLetvicaZauzeta     = "Letvica još odgovara na tvoje prethodno pitanje. Pričekaj odgovor."
	porukaLetvicaRedPun      = "Letvica sada odgovara drugima, a u redu već čekaju tri pitanja. Pitaj ponovno za minutu."
	porukaLetvicaPrevise     = "Previše pitanja u kratkom vremenu. Pričekaj malo pa pitaj ponovno."
	porukaLetvicaPrazno      = "Upiši pitanje."
	porukaLetvicaRok         = "Model nije stigao odgovoriti na vrijeme. Pokušaj s kraćim pitanjem ili malo kasnije."
	porukaLetvicaModel       = "Letvica sada ne može odgovoriti: model se ne javlja. Pokušaj malo kasnije."
	porukaLetvicaBezOdgovora = "Letvica nije složila odgovor. Pitaj drukčije."
	porukaLetvicaGreska      = "Letvica sada ne može odgovoriti. Pokušaj malo kasnije."
)

// zauzetiLetvice su korisnici kojima Letvica upravo odgovara
type zauzetiLetvice struct{ m sync.Map }

// zauzmi vraća false kad korisnik već čeka odgovor
func (z *zauzetiLetvice) zauzmi(id string) bool {
	_, vec := z.m.LoadOrStore(id, struct{}{})
	return !vec
}

func (z *zauzetiLetvice) oslobodi(id string) { z.m.Delete(id) }

// najviseURedu je koliko pitanja čeka dok model odgovara na jedno
const najviseURedu = 3

// redLetvice: model (na kućnom serveru jedan proces) odgovara na jedno
// pitanje odjednom, pa ga program ne zatrpava istodobnim pitanjima. Dok
// Letvica odgovara, najviše tri pitanja čekaju red, redom kojim su
// stigla; ostali odmah dobiju poruku (procjena c), odluka 5. 12. 2026.).
// Nula je prazan red.
type redLetvice struct {
	mu   sync.Mutex
	radi bool
	red  []chan struct{}
}

// udji čeka red: false kad je red pun; greška je kraj zahtjeva (rok ili
// prekid) za vrijeme čekanja. Tko uđe, mora pozvati izadji.
func (q *redLetvice) udji(ctx context.Context) (bool, error) {
	q.mu.Lock()
	if !q.radi {
		q.radi = true
		q.mu.Unlock()
		return true, nil
	}
	if len(q.red) >= najviseURedu {
		q.mu.Unlock()
		return false, nil
	}
	c := make(chan struct{})
	q.red = append(q.red, c)
	q.mu.Unlock()
	select {
	case <-c:
		return true, nil
	case <-ctx.Done():
		q.mu.Lock()
		if i := slices.Index(q.red, c); i >= 0 {
			q.red = slices.Delete(q.red, i, i+1)
			q.mu.Unlock()
			return false, ctx.Err()
		}
		q.mu.Unlock()
		// mjesto je predano baš sad: predaj ga sljedećem
		q.izadji()
		return false, ctx.Err()
	}
}

// izadji predaje mjesto prvom u redu, ili oslobađa model
func (q *redLetvice) izadji() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.red) == 0 {
		q.radi = false
		return
	}
	c := q.red[0]
	q.red = q.red[1:]
	close(c)
}

// cekaju je broj pitanja u redu
func (q *redLetvice) cekaju() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.red)
}

// pitajLetvicu odgovara na pitanje prijavljenog korisnika
func (s *Server) pitajLetvicu(w http.ResponseWriter, r *http.Request) {
	rz := s.pomocnik.Letvica
	if rz == nil {
		pisiLetvicu(w, http.StatusServiceUnavailable, odgovorLetvice{Greska: porukaLetvicaIskljucena})
		return
	}
	if gleda, _ := r.Context().Value(contextKeyViewing).(bool); gleda {
		pisiLetvicu(w, http.StatusForbidden, odgovorLetvice{Greska: porukaLetvicaTudjim})
		return
	}
	k, ok := korisnikPrijave(r.Context())
	if !ok {
		pisiLetvicu(w, http.StatusUnauthorized, odgovorLetvice{Greska: http.StatusText(http.StatusUnauthorized)})
		return
	}
	var upit upitLetvici
	if err := json.NewDecoder(r.Body).Decode(&upit); err != nil {
		pisiLetvicu(w, http.StatusBadRequest, odgovorLetvice{Greska: porukaLetvicaPrazno})
		return
	}
	id := k.User.ID.String()
	if cekaj, ok := s.ogranicenjeLetvice.dopusti(id); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(cekaj.Seconds()))))
		pisiLetvicu(w, http.StatusTooManyRequests, odgovorLetvice{Greska: porukaLetvicaPrevise})
		return
	}
	if !s.zauzetiLetvice.zauzmi(id) {
		pisiLetvicu(w, http.StatusConflict, odgovorLetvice{Greska: porukaLetvicaZauzeta})
		return
	}
	defer s.zauzetiLetvice.oslobodi(id)
	usao, err := s.redLetvice.udji(r.Context())
	if err != nil {
		status, poruka := greskaLetvice(err)
		pisiLetvicu(w, status, odgovorLetvice{Greska: poruka})
		return
	}
	if !usao {
		w.Header().Set("Retry-After", "60")
		pisiLetvicu(w, http.StatusServiceUnavailable, odgovorLetvice{Greska: porukaLetvicaRedPun})
		return
	}
	defer s.redLetvice.izadji()
	odg, err := rz.Pitaj(r.Context(), k, upit.Pitanje, upit.Povijest)
	if err != nil {
		status, poruka := greskaLetvice(err)
		pisiLetvicu(w, status, odgovorLetvice{Greska: poruka})
		return
	}
	pisiLetvicu(w, http.StatusOK, odgovorLetvice{Tekst: odg.Tekst, Pogledala: naziviAlata(odg.Pogledala),
		Model: odg.Model, Vanjski: odg.Vanjski})
}

// korisnikPrijave je prijavljeni korisnik iz konteksta (authMiddleware)
func korisnikPrijave(ctx context.Context) (pomocnik.Korisnik, bool) {
	u, _ := ctx.Value(contextKeyUser).(*models.User)
	p, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	if u == nil || p == nil {
		return pomocnik.Korisnik{}, false
	}
	return pomocnik.Korisnik{User: u, Perms: p}, true
}

// greskaLetvice je status i poruka za grešku razgovora. „Model se ne
// javlja” samo kad se model nije javio; ostale greške idu i u dnevnik.
func greskaLetvice(err error) (int, string) {
	switch {
	case errors.Is(err, pomocnik.ErrPraznoPitanje):
		return http.StatusBadRequest, porukaLetvicaPrazno
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, porukaLetvicaRok
	case errors.Is(err, context.Canceled):
		return 499, porukaLetvicaRok
	}
	log.Printf("Letvica: %v", err)
	switch {
	case errors.Is(err, pomocnik.ErrBezOdgovora):
		return http.StatusBadGateway, porukaLetvicaBezOdgovora
	case errors.Is(err, pomocnik.ErrModel):
		return http.StatusBadGateway, porukaLetvicaModel
	}
	return http.StatusInternalServerError, porukaLetvicaGreska
}

// pisiLetvicu piše JSON odgovor
func pisiLetvicu(w http.ResponseWriter, status int, o odgovorLetvice) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(o); err != nil {
		log.Printf("Letvica: odgovor nije poslan: %v", err)
	}
}

// naziviAlataLetvice su alati kako ih korisnik čita ispod odgovora
// („Pogledala: prognoza, očitanja”)
var naziviAlataLetvice = map[string]string{
	"calculate":                "račun",
	"compare_forecasts":        "usporedba prognoza",
	"get_defense_status":       "stadiji obrane",
	"get_forecast":             "prognoza",
	"get_forecasts_summary":    "pregled prognoza",
	"get_history":              "povijest letve",
	"get_ice":                  "led",
	"get_latest_readings":      "zadnja očitanja",
	"get_longitudinal_profile": "uzdužni profil",
	"get_rain":                 "kiša",
	"get_readings":             "očitanja",
	"get_regulation_history":   "izmjene propisa",
	"get_regulation_part":      "propis",
	"get_section":              "dionica",
	"get_snow":                 "snijeg",
	"get_station":              "letva",
	"get_structure":            "objekt",
	"list_areas":               "branjena područja",
	"list_events":              "Događanja",
	"list_sections":            "dionice",
	"list_stations":            "letve",
	"list_structures":          "objekti",
	"list_watercourses":        "vode",
	"read_help":                "Pomoć",
	"search_knowledge":         "Pomoć",
	"search_regulations":       "propisi",
	"whoami":                   "tvoje dužnosti",
}

// ImaNazivAlata: alat ima naziv za korisnika (test popisa alata čvora)
func ImaNazivAlata(ime string) bool {
	_, ok := naziviAlataLetvice[ime]
	return ok
}

// AlatiSNazivom su alati koji imaju naziv za korisnika, abecedno (test
// popisa alata čvora: naziv bez alata je mrtav)
func AlatiSNazivom() []string {
	return slices.Sorted(maps.Keys(naziviAlataLetvice))
}

// naziviAlata su nazivi pozvanih alata redom, bez ponavljanja
func naziviAlata(imena []string) []string {
	var out []string
	vidjeno := map[string]bool{}
	for _, ime := range imena {
		n := naziviAlataLetvice[ime]
		if n == "" {
			n = ime
		}
		if !vidjeno[n] {
			vidjeno[n] = true
			out = append(out, n)
		}
	}
	return out
}
