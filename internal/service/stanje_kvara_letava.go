package service

import (
	"context"
	"log"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Stadij letve uz kvar mjernog uređaja na popisima letava: naslovna,
// popis Očitanja, stranica letve i zid (Odluke (23. 12. 2026.), „Stadij
// obrane kad je mjerni uređaj u kvaru”). Slučaj se gleda istom funkcijom
// kao u dokumentima (KvarLetve.Za), samo što se za popis ručne oznake
// čitaju jednim upitom, a stanje uređaja samo za letve kojima je važno i
// unutar roka.

// SveOznakeKvara su sve ručne oznake kvara, po šifri letve
// (repository.KvarUredjajaRepository.PoLetvama).
type SveOznakeKvara func(ctx context.Context) (map[string][]models.KvarUredjaja, error)

// DobraOcitanja daju zadnje očitanje letve čiji vodostaj diže stadij i
// koje prolazi dobro, od od (repository.ReadingRepository).
type DobraOcitanja interface {
	ZadnjeZaStadijGdje(ctx context.Context, stationID string, od time.Time, dobro func(models.Reading) bool) (*models.Reading, error)
}

// ProzorDobrog je koliko se unatrag traži zadnje dobro očitanje letve pod
// ručnom oznakom kvara; starije se ne gleda.
const ProzorDobrog = 14 * 24 * time.Hour

// RokUredjaja je koliko popis letava čeka stanje mjernih uređaja. Letva čije
// stanje do tada ne stigne vrijedi kao slučaj C, a čitanje se nastavlja u
// pozadini, pa ga sljedeći prikaz nađe u pamćenju.
var RokUredjaja = 800 * time.Millisecond

// rokPozadine je koliko čitanje stanja uređaja smije trajati u pozadini.
const rokPozadine = 30 * time.Second

// istodobnihUredjaja je koliko se letava čita u isto vrijeme.
const istodobnihUredjaja = 4

// UzPopise daje provjeri ono što trebaju popisi letava: sve ručne oznake
// odjednom i zadnje dobro očitanje.
func (p *ProvjeraKvara) UzPopise(sve SveOznakeKvara, dobra DobraOcitanja) *ProvjeraKvara {
	if p != nil {
		p.sveOznake, p.dobra = sve, dobra
	}
	return p
}

// BezProvjere je razlog zašto se kvar uređaja letve ne provjerava: računalo
// bez prepoznavanja kvara ili letva izuzeta iz provjere (elektrana,
// akumulacija); prazno kad se provjerava. Izuzeta letva i dalje može imati
// ručnu oznaku kvara.
func (p *ProvjeraKvara) BezProvjere(ctx context.Context, sifra string) string {
	switch {
	case p == nil || p.mjerila == nil:
		return RazlogRacunaloBezProvjere
	case p.mjerila.Izuzeta(ctx, sifra):
		return RazlogIzuzeteLetve
	}
	return ""
}

// Razlozi zašto se kvar uređaja ne provjerava (BezProvjere).
const (
	RazlogRacunaloBezProvjere = "ovo računalo ne provjerava kvar mjernog uređaja"
	RazlogIzuzeteLetve        = "letva je izuzeta iz provjere kvara"
)

// Oznake su sve ručne oznake kvara po šifri letve. Greška se zapiše u
// dnevnik programa; pozivatelj tada vrijednosti uređaja gleda kao slučaj C.
func (p *ProvjeraKvara) Oznake(ctx context.Context) (map[string][]models.KvarUredjaja, bool) {
	if p == nil || p.sveOznake == nil {
		return nil, false
	}
	oz, err := p.sveOznake(ctx)
	if err != nil {
		log.Printf("oznake kvara letava se ne daju pročitati: %v", err)
		return nil, true
	}
	return oz, false
}

// Uredjaji je stanje uređaja letava sifre (bez ručnih oznaka), unutar
// RokUredjaja. Letva koja ne stigne na vrijeme dobije grešku (slučaj C).
func (p *ProvjeraKvara) Uredjaji(ctx context.Context, sifre []string) map[string]UredjajLetve {
	out := map[string]UredjajLetve{}
	if p == nil || len(sifre) == 0 {
		return out
	}
	var mu sync.Mutex
	gotovo := map[string]UredjajLetve{}
	kraj := make(chan struct{})
	red := make(chan string)
	pozadina, odustani := context.WithTimeout(context.WithoutCancel(ctx), rokPozadine)
	var wg sync.WaitGroup
	for range min(istodobnihUredjaja, len(sifre)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for sifra := range red {
				u := p.uredjaj(pozadina, sifra)
				mu.Lock()
				gotovo[sifra] = u
				mu.Unlock()
			}
		}()
	}
	go func() {
		defer odustani()
		for _, s := range sifre {
			red <- s
		}
		close(red)
		wg.Wait()
		close(kraj)
	}()
	rok := time.NewTimer(RokUredjaja)
	defer rok.Stop()
	select {
	case <-kraj:
	case <-rok.C:
		log.Printf("stanje mjernih uređaja nije stiglo za %v; letve bez njega vrijede kao neprovjerene", RokUredjaja)
	case <-ctx.Done():
	}
	mu.Lock()
	defer mu.Unlock()
	for _, s := range sifre {
		u, ima := gotovo[s]
		if !ima {
			u = UredjajLetve{greska: true}
		}
		out[s] = u
	}
	return out
}

// ZadnjeDobro je zadnje očitanje letve čiji vodostaj diže stadij, a nije
// vrijednost uređaja pod ručnom oznakom kvara, u ProzorDobrog do sada; nil
// kad ga nema ili se ne da pročitati.
func (p *ProvjeraKvara) ZadnjeDobro(ctx context.Context, stationID string, k KvarLetve) *models.Reading {
	if p == nil || p.dobra == nil || stationID == "" {
		return nil
	}
	rd, err := p.dobra.ZadnjeZaStadijGdje(ctx, stationID, p.sada().Add(-ProzorDobrog), func(o models.Reading) bool { return !k.PodOznakom(o) })
	if err != nil {
		log.Printf("zadnje dobro očitanje letve %s se ne da pročitati: %v", stationID, err)
		return nil
	}
	return rd
}

// UredjajiLetava je stanje uređaja letava popisa koje su iznad praga, po
// šifri (Uredjaji). Samo njima B i C mijenjaju značku, pa se za ostale ne
// čita. Rezultat se smije pamtiti uz popis; ručne oznake se ne pamte.
func (p *ProvjeraKvara) UredjajiLetava(ctx context.Context, letve []models.GaugeSummary) map[string]UredjajLetve {
	var sifre []string
	for _, g := range letve {
		if g.StructureID == "" && g.Sifra != "" && g.Latest != nil && g.Phase.InForce() {
			sifre = append(sifre, g.Sifra)
		}
	}
	return p.Uredjaji(ctx, sifre)
}

// UzKvar je kopija popisa letava u kojoj letve s kvarom zadnjeg očitanja
// imaju Kvar: one pod ručnom oznakom (A) i, od letava iznad praga, one
// koje su B ili C. Ručne oznake čitaju se svaki put, pa se oznaka i njezino
// poništenje vide odmah; stanje uređaja daje uredjaji (UredjajiLetava), a
// nil znači pročitati ga sad. Letva ispod svih pragova nema značku stadija,
// pa joj B i C ništa ne mijenjaju.
func (s *ReadingService) UzKvar(ctx context.Context, p *ProvjeraKvara, letve []models.GaugeSummary, uredjaji map[string]UredjajLetve) []models.GaugeSummary {
	if p == nil {
		return letve
	}
	oznake, greska := p.Oznake(ctx)
	if uredjaji == nil {
		uredjaji = p.UredjajiLetava(ctx, letve)
	}
	out := make([]models.GaugeSummary, len(letve))
	oznacenih := 0
	for i, g := range letve {
		out[i] = g
		if g.StructureID != "" || g.Sifra == "" || g.Latest == nil {
			continue
		}
		k := KvarIz(oznake[g.Sifra], greska, uredjaji[g.Sifra])
		st := k.Za(*g.Latest)
		switch {
		case st.Slucaj == KvarOznacen:
			out[i].Kvar = s.stadijIzDobrog(ctx, p, g, k, st)
			oznacenih++
		case st.Slucaj != BezKvara && g.Phase.InForce():
			out[i].Kvar = &models.StadijUzKvar{Dodatak: st.Dodatak(), Neprovjereno: st.Slucaj == KvarNeprovjeren, Razlog: st.Razlog, Faza: g.Phase}
		}
	}
	if oznacenih > 0 {
		// pregled je poredan po stadiju zadnjeg očitanja; letva u A ide
		// po stadiju zadnjeg dobrog, a poredak ostalih ostaje
		sort.SliceStable(out, func(i, j int) bool {
			a, b := out[i], out[j]
			if (a.Latest == nil) != (b.Latest == nil) {
				return a.Latest != nil
			}
			return a.FazaUzKvar().Severity() > b.FazaUzKvar().Severity()
		})
	}
	return out
}

// stadijIzDobrog je stadij letve u slučaju A: iz zadnjeg dobrog očitanja,
// po pragovima letve.
func (s *ReadingService) stadijIzDobrog(ctx context.Context, p *ProvjeraKvara, g models.GaugeSummary, k KvarLetve, st StanjeOcitanja) *models.StadijUzKvar {
	out := &models.StadijUzKvar{Oznacen: true, Razlog: st.Razlog, Faza: models.PhaseUnknown, Dobro: p.ZadnjeDobro(ctx, g.StationID, k)}
	if out.Dobro == nil || out.Dobro.LevelCm == nil {
		return out
	}
	out.Faza = s.fazaLetve(ctx, g.StationID, *out.Dobro.LevelCm)
	return out
}

// fazaLetve je stadij vodostaja cm po pragovima letve; PhaseUnknown kad se
// letva ne da pročitati.
func (s *ReadingService) fazaLetve(ctx context.Context, stationID string, cm int) models.DefensePhase {
	if s == nil || s.stationRepo == nil {
		return models.PhaseUnknown
	}
	id, err := uuid.Parse(stationID)
	if err != nil {
		return models.PhaseUnknown
	}
	st, err := s.stationRepo.GetStationByID(ctx, id)
	if err != nil || st == nil {
		return models.PhaseUnknown
	}
	return st.CalculateDefensePhase(cm)
}
