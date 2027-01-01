package service

import (
	"context"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// UskladiStupileNaSnagu izvodi povijest obrane dionica akata koji su stupili
// na snagu u razdoblju (od, do]: akt s kasnijim početkom (Vrijedi) tako ulazi
// u epizode kad stupi na snagu, bez nove ovjere ili storna u sektoru.
// Izvedene epizode imaju stalne identitete, a nepromijenjene se ne upisuju
// (UskladiIzAkata), pa čvorovi koji isto izvedu ne dodaju nove verzije.
// Poništen akt se preskače: njegovo je poništenje povijest već uskladilo.
// Uz to se iznova izvode dionice na kojima je voda prag prešla tek nakon
// proglašenja (uskladiPrijedenePragove). Upozorenja akata razdoblja i ostala
// upozorenja (privremena imenovanja, prijelaz praga) vraćaju se odvojeno:
// imenovanja se preračunaju jednom, ako je koji akt izveden, a ni ona ni
// prijelaz praga nisu vezani uz akte razdoblja, pa krug po njima ne zadržava
// granicu.
func (s *AktService) UskladiStupileNaSnagu(ctx context.Context, od, do time.Time) (akti, ostala []string) {
	if s.episodes == nil {
		return nil, nil
	}
	ovjereni, err := s.repo.ListAkti(ctx, repository.FiltarAkata{Status: models.AktOvjeren})
	if err != nil {
		return []string{"povijest obrane nije usklađena: " + err.Error()}, nil
	}
	izvedeno := false
	for i := range ovjereni {
		a := &ovjereni[i]
		if !a.Storniran() && a.Vrijedi.After(od) && !a.Vrijedi.After(do) {
			akti = append(akti, s.uskladiPovijest(ctx, a)...)
			izvedeno = true
		}
	}
	ostala = s.uskladiPrijedenePragove(ctx, ovjereni)
	if izvedeno {
		ostala = append(ostala, s.uskladiPrivremene()...)
	}
	return akti, ostala
}

// uskladiPrijedenePragove iznova izvodi povijest dionica na kojima obrana
// traje, a prijelaz praga pripremnog stanja pojavio se naknadno ili ga je
// promijenio kvar uređaja (EpisodeService.dioniceSNovimPragom). Gleda se
// sektor po sektor ovjerenih akata, jer se povijest izvodi pod bravom
// sektora.
func (s *AktService) uskladiPrijedenePragove(ctx context.Context, ovjereni []models.Akt) []string {
	var upozorenja []string
	gledano := map[string]bool{}
	for i := range ovjereni {
		sektor := ovjereni[i].Sektor
		if gledano[sektor] {
			continue
		}
		gledano[sektor] = true
		dionice, err := s.episodes.dioniceSNovimPragom(ctx, sektor)
		if err != nil {
			upozorenja = append(upozorenja, "prijelaz praga nije provjeren: "+err.Error())
			continue
		}
		if len(dionice) > 0 {
			upozorenja = append(upozorenja, s.uskladiPovijest(ctx, &models.Akt{Sektor: sektor, Dionice: dionice})...)
		}
	}
	return upozorenja
}

// UskladiPragLetve ponovno izvodi povijest dionica čije je epizode na letvi
// promijenila nova ili obrisana ručna oznaka kvara mjernog uređaja.
func (s *AktService) UskladiPragLetve(ctx context.Context, stationID string) []string {
	if s.episodes == nil {
		return nil
	}
	sifre, err := s.episodes.dioniceSPromijenjenimPragomLetve(ctx, stationID)
	if err != nil {
		return []string{"prijelaz praga nije provjeren: " + err.Error()}
	}
	if len(sifre) == 0 {
		return nil
	}
	return s.uskladiDionicePraga(ctx, sifre)
}

// uskladiDionicePraga izvodi povijest obrane zadanih dionica po njihovim
// sektorima iz ovjerenih akata.
func (s *AktService) uskladiDionicePraga(ctx context.Context, sifre []string) []string {
	ovjereni, err := s.repo.ListAkti(ctx, repository.FiltarAkata{Status: models.AktOvjeren})
	if err != nil {
		return []string{"povijest obrane nije usklađena: " + err.Error()}
	}
	var upozorenja []string
	for sektor, dionice := range dionicePoSektoru(ovjereni, sifre) {
		upozorenja = append(upozorenja, s.uskladiPovijest(ctx, &models.Akt{Sektor: sektor, Dionice: dionice})...)
	}
	return upozorenja
}

// dionicePoSektoru svrstava tražene šifre dionica po sektoru njihovih
// ovjerenih akata, svaku jednom.
func dionicePoSektoru(ovjereni []models.Akt, sifre []string) map[string][]models.AktDionica {
	trazene := map[string]bool{}
	for _, c := range sifre {
		trazene[c] = true
	}
	out := map[string][]models.AktDionica{}
	for i := range ovjereni {
		for _, d := range ovjereni[i].Dionice {
			if trazene[d.Code] {
				delete(trazene, d.Code)
				out[ovjereni[i].Sektor] = append(out[ovjereni[i].Sektor], models.AktDionica{Code: d.Code})
			}
		}
	}
	return out
}
