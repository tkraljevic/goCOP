package web

import (
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// ponudeLeda je dio kartice Za riješiti s letvama na kojima opaženi led nudi
// akt o obrani od leda (plan prognoze leda, točka 6). Vidi ga samo onaj tko u
// sektoru letve sastavlja nacrte akata; bez ponuda dijela nema.
func (h *DashboardHandler) ponudeLeda(r *http.Request, perms *models.UserPermissions, sad time.Time) (KarticaNaslovne, bool) {
	if h.izvori.PonudeLeda == nil {
		return KarticaNaslovne{}, false
	}
	ponude, err := h.izvori.PonudeLeda(r.Context(), perms, sad)
	if err != nil {
		log.Printf("ponude akta o obrani od leda: %v", err)
		return KarticaNaslovne{}, false
	}
	if len(ponude) == 0 {
		return KarticaNaslovne{}, false
	}
	k := glavaKartice(kZaRijesiti)
	for _, p := range ponude {
		k.Redovi = append(k.Redovi, redakPonudeLeda(p))
	}
	return k, true
}

// redakPonudeLeda: „Ledostaj na letvi Batina”, ispod kad je i tko upisao i
// koji se stupanj nudi, a gumb otvara obrazac akta s kvačicom „Obrana od
// leda” i tim stupnjem
func redakPonudeLeda(p service.PonudaLeda) RedakKartice {
	rd := p.Ocitanje
	pojava := "Ledostaj"
	if rd.Led == models.LedLedohod && rd.LedPosto != nil {
		pojava = "Ledohod, ploveći led na " + brojHRf(float64(*rd.LedPosto), 0) + " % površine,"
	}
	dijelovi := []string{rd.LocalTime().Format("2. 1. u 15:04")}
	if o := strings.TrimSpace(rd.Observer); o != "" {
		dijelovi = append(dijelovi, o)
	}
	dijelovi = append(dijelovi, "nudi se "+stupanjObraneOdLeda(p.Stupanj))
	q := url.Values{"station": {p.Letva.ID.String()}, "stupanj": {string(p.Stupanj)}, "led": {"1"}}
	adresa := "/akti/novi?" + q.Encode()
	return RedakKartice{Ikona: "file-text", Glavno: pojava + " na letvi " + p.Letva.Name,
		Sporedno: strings.Join(dijelovi, " · "), URL: adresa, Hitno: true,
		Gumb: &GumbNaslovne{Tekst: "Sastavi akt", URL: adresa}}
}

// stupanjObraneOdLeda: „pripremno stanje obrane od leda”, „redovna obrana
// od leda”
func stupanjObraneOdLeda(p models.DefensePhase) string {
	if p == models.PhasePrep {
		return "pripremno stanje obrane od leda"
	}
	return strings.ToLower(p.Label()) + " od leda"
}
