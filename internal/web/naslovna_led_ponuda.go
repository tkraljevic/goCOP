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

// redakPonudeLeda: „Batina: ledostaj”, ispod koji se stupanj nudi, kad i
// tko je upisao, a gumb otvara obrazac akta s kvačicom „Obrana od leda” i
// tim stupnjem. Kartica je uska, pa je tekst kratak.
func redakPonudeLeda(p service.PonudaLeda) RedakKartice {
	rd := p.Ocitanje
	pojava := models.NazivLeda(rd.Led)
	if rd.Led == models.LedLedohod && rd.LedPosto != nil {
		pojava += "\u00a0" + brojHRf(float64(*rd.LedPosto), 0) + "\u00a0%"
	}
	dijelovi := []string{stupanjObraneOdLeda(p.Stupanj), rd.LocalTime().Format("2. 1. u 15:04")}
	if o := strings.TrimSpace(rd.Observer); o != "" {
		dijelovi = append(dijelovi, o)
	}
	q := url.Values{"station": {p.Letva.ID.String()}, "stupanj": {string(p.Stupanj)}, "led": {"1"}}
	adresa := "/akti/novi?" + q.Encode()
	return RedakKartice{Ikona: "file-text", Glavno: p.Letva.Name + ": " + pojava,
		Sporedno: strings.Join(dijelovi, " · "), URL: adresa, Hitno: true,
		Gumb: &GumbNaslovne{Tekst: "Sastavi akt", URL: adresa}}
}

// stupanjObraneOdLeda: „pripremno stanje od leda”, „redovna obrana od
// leda”
func stupanjObraneOdLeda(p models.DefensePhase) string {
	return strings.ToLower(p.Label()) + " od leda"
}
