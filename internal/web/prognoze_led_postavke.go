package web

// Kartica „Led” na stranici Postavke prognoze: je li prognoza leda uključena
// i kad sezona počinje i završava. Vrijedi u cijeloj mreži (opća postavka
// koja putuje razmjenom), pa je mijenja globalni administrator na bilo kojem
// računalu; ostali je vide, ali ne mogu mijenjati.

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
)

// natragLed je kartica leda na stranici postavki.
const natragLed = "/prognoze/postavke#led"

// mjeseciLeda su nazivi mjeseci u izborniku sezone.
var mjeseciLeda = [12]string{"siječanj", "veljača", "ožujak", "travanj", "svibanj", "lipanj",
	"srpanj", "kolovoz", "rujan", "listopad", "studeni", "prosinac"}

// KarticaLedaPostavki je kartica „Led” na stranici postavki.
type KarticaLedaPostavki struct {
	Ukljucen     bool
	OdDan, DoDan int
	OdMj, DoMj   int
	Mjeseci      []MjesecIzbora
	Citanje      string // od kojeg dana se čitaju temperature
	SmijeUrediti bool
}

// MjesecIzbora je mjesec u izborniku.
type MjesecIzbora struct {
	Broj  int
	Naziv string
}

// SetSezonaLeda daje čitanje i spremanje sezone leda.
func (h *PrognozeHandler) SetSezonaLeda(citaj func(ctx context.Context) led.Sezona,
	spremi func(ctx context.Context, p *models.UserPermissions, s led.Sezona) error) {
	h.sezonaLeda, h.spremiSezonuLeda = citaj, spremi
}

// karticaLeda slaže karticu; nil kad sezona nema odakle doći.
func (h *PrognozeHandler) karticaLedaPostavki(r *http.Request, perms *models.UserPermissions) *KarticaLedaPostavki {
	if h.sezonaLeda == nil {
		return nil
	}
	s := h.sezonaLeda(r.Context())
	k := &KarticaLedaPostavki{Ukljucen: s.Ukljucen, OdDan: s.Od.Dan, OdMj: int(s.Od.Mjesec), DoDan: s.Do.Dan, DoMj: int(s.Do.Mjesec),
		Citanje:      danMjesec(s.PocetakCitanja()),
		SmijeUrediti: h.spremiSezonuLeda != nil && perms != nil && perms.IsGlobalAdmin}
	for i, n := range mjeseciLeda {
		k.Mjeseci = append(k.Mjeseci, MjesecIzbora{Broj: i + 1, Naziv: n})
	}
	return k
}

// danMjesec piše dan u godini kao „1. 11.”
func danMjesec(md led.MjesecDan) string { return fmt.Sprintf("%d. %d.", md.Dan, md.Mjesec) }

// SpremiSezonuLeda sprema sezonu leda (POST /prognoze/postavke/led).
func (h *PrognozeHandler) SpremiSezonuLeda(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if h.spremiSezonuLeda == nil || perms == nil || !perms.IsGlobalAdmin {
		redirectWith(w, r, natragLed, "error", "Sezonu leda mijenja globalni administrator.")
		return
	}
	s, err := sezonaIzObrasca(r)
	if err == nil {
		err = h.spremiSezonuLeda(r.Context(), perms, s)
	}
	if err != nil {
		redirectWith(w, r, natragLed, "error", err.Error())
		return
	}
	poruka := fmt.Sprintf("Sezona leda je spremljena: od %s do %s Vrijedi odmah i stiže na ostala računala.", danMjesec(s.Od), danMjesec(s.Do))
	if !s.Ukljucen {
		poruka = "Prognoza leda je isključena na svim računalima. Kartica i stranica Led se ne pokazuju."
	}
	redirectWith(w, r, natragLed, "success", poruka)
}

// sezonaIzObrasca čita sezonu iz obrasca.
func sezonaIzObrasca(r *http.Request) (led.Sezona, error) {
	broj := func(ime string) int {
		n, err := strconv.Atoi(strings.TrimSpace(r.FormValue(ime)))
		if err != nil {
			return 0
		}
		return n
	}
	s := led.Sezona{Ukljucen: r.FormValue("ukljucen") == "1",
		Od: led.MjesecDan{Mjesec: time.Month(broj("od_mjesec")), Dan: broj("od_dan")},
		Do: led.MjesecDan{Mjesec: time.Month(broj("do_mjesec")), Dan: broj("do_dan")}}
	if err := s.Provjeri(); err != nil {
		return s, fmt.Errorf("Sezona leda nije spremljena. %s.", err.Error())
	}
	return s, nil
}
