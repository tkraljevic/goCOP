package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Ponuda akta o obrani od leda (plan prognoze leda, točka 6): kad je uz
// očitanje mjerodavne letve upisan ledostaj ili ledohod s plovećim ledom na
// 25 % površine ili više, onome tko po toj letvi sastavlja nacrte akata
// (Centru obrane od poplava sektora te letve i rukovoditelju njezina
// branjenog područja) nudi se nacrt akta o obrani od leda. Opažanje ni
// prognoza sami nikad ne proglašavaju obranu: čovjek otvara obrazac,
// dopunjava ga i daje na ovjeru.

// StarostPonudeLeda je koliko dugo opažanje leda nudi akt. Led se upisuje
// uz jutarnje očitanje, pa dva dana pokrivaju i propušteno jutro.
const StarostPonudeLeda = 48 * time.Hour

// PonudaLeda je letva na kojoj opaženi led nudi akt o obrani od leda.
type PonudaLeda struct {
	Letva    models.Station
	Sektor   string
	Ocitanje models.Reading      // zadnje opažanje leda na letvi
	Stupanj  models.DefensePhase // stupanj koji pojava nudi (Reading.StupanjLeda)
}

// PonudeLeda su letve po kojima osoba sastavlja nacrte akata, a na kojima
// zadnje opažanje leda u StarostPonudeLeda nudi akt o obrani od leda koji
// još nije sastavljen ni na snazi. Redom letava od najnovijeg opažanja.
func (s *AktService) PonudeLeda(ctx context.Context, perms *models.UserPermissions, sad time.Time) ([]PonudaLeda, error) {
	if !SastavljaNacrte(perms) {
		return nil, nil
	}
	ocitanja, err := s.readings.OcitanjaSLedom(ctx, sad.Add(-StarostPonudeLeda))
	if err != nil {
		return nil, err
	}
	var out []PonudaLeda
	for _, rd := range zadnjeOpazanjeLetve(ocitanja) {
		p, ima, err := s.ponudaLetve(ctx, rd, perms)
		if err != nil {
			return nil, err
		}
		if ima {
			out = append(out, p)
		}
	}
	return out, nil
}

// zadnjeOpazanjeLetve je po letvi samo najnovije opažanje leda, redom kojim
// dolaze (najnovija prva). Kasnije „nema leda” tako gasi raniji ledostaj.
func zadnjeOpazanjeLetve(ocitanja []models.Reading) []models.Reading {
	vidjena := map[string]bool{}
	var out []models.Reading
	for _, rd := range ocitanja {
		if !vidjena[rd.StationID] {
			vidjena[rd.StationID] = true
			out = append(out, rd)
		}
	}
	return out
}

// ponudaLetve: opažanje nudi akt kad pojava nudi stupanj, osoba po letvi
// smije sastaviti akt tog stupnja (SmijeAktZaLetvu) i letva nema već
// sastavljen ili važeći akt o obrani od leda toga ili višeg stupnja
func (s *AktService) ponudaLetve(ctx context.Context, rd models.Reading, perms *models.UserPermissions) (PonudaLeda, bool, error) {
	stupanj := rd.StupanjLeda()
	if stupanj == "" {
		return PonudaLeda{}, false, nil
	}
	id, err := uuid.Parse(rd.StationID)
	if err != nil {
		return PonudaLeda{}, false, nil // očitanje bez ispravne letve ne nudi ništa
	}
	st, err := s.stations.GetStationByID(ctx, id)
	if err != nil || st == nil {
		return PonudaLeda{}, false, err
	}
	dionice, err := s.dioniceAkta(ctx, st, nil)
	if err != nil || !s.SmijeAktZaLetvu(ctx, perms, st, stupanj) {
		return PonudaLeda{}, false, nil // po letvi osoba ne sastavlja akt tog stupnja
	}
	akti, err := s.repo.ListAkti(ctx, repository.FiltarAkata{StationID: st.ID.String()})
	if err != nil {
		return PonudaLeda{}, false, err
	}
	if imaAktLeda(akti, stupanj) {
		return PonudaLeda{}, false, nil
	}
	return PonudaLeda{Letva: *st, Sektor: dionice[0].SectorID, Ocitanje: rd, Stupanj: stupanj}, true, nil
}

// imaAktLeda javlja ima li letva akt o uspostavi obrane od leda stupnja
// barem stupanj koji je nacrt ili je ovjeren, a nije poništen ni prekinut
// ovjerenim prekidom. Nacrt prekida obranu još ne prekida.
func imaAktLeda(akti []models.Akt, stupanj models.DefensePhase) bool {
	prekinut := prekinutiAkti(akti)
	for _, u := range akti {
		if u.Led && u.Radnja == models.AktUspostava && !u.Storniran() && !prekinut[u.ID] &&
			u.Stupanj.Severity() >= stupanj.Severity() {
			return true
		}
	}
	return false
}

// prekinutiAkti su akti koje prekida ovjeren prekid koji nije poništen
func prekinutiAkti(akti []models.Akt) map[string]bool {
	prekinut := map[string]bool{}
	for _, p := range akti {
		if p.Radnja == models.AktPrekid && p.Ovjeren() && !p.Storniran() {
			prekinut[p.PrekidaAktID] = true
		}
	}
	return prekinut
}
