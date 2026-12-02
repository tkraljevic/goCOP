package main

// Prepoznavanje dana događaja (prognoza.DaniObrane i ostali): jednom dnevno
// svako računalo iz svojih ovjerenih akata, arhive vodostaja i izdanja
// prognoze zapiše dane koji pri prorjeđivanju izdanja ostaju sa svim
// izdanjima, i dane niske vode. Brisanja ovdje nema (plan optimizacije
// diska, koraci 3a i 3b).

import (
	"context"
	"database/sql"
	"log"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
)

// pojasPrije: dani događaja prepoznaju se od tjedna prije prvog izdanja u
// bazi; ranije nema što čuvati
const pojasPrije = 7 * 24 * time.Hour

// prepoznavanjeDogadaja skuplja izvore za prepoznavanje; testovi ih
// zamjenjuju
type prepoznavanjeDogadaja struct {
	prognoze *sql.DB
	akti     func(context.Context) ([]models.Akt, error)
	letve    func(context.Context) ([]models.Station, error)
	// nizovi daje izmjereni vodostaj (uzlazno) svake zadane letve iz arhive,
	// jednu po jednu, da cijela povijest svih letvi ne stoji u memoriji
	// odjednom; bez arhive ne zove ništa
	nizovi func(ctx context.Context, letve []string, svaki func(letva string, niz []models.HidroTocka)) error

	mu  sync.Mutex
	dan string // dan zadnjeg uspješnog prepoznavanja
}

// jednomDnevno prepoznaje dane ako danas još nije; greška se ponovi idući put
func (p *prepoznavanjeDogadaja) jednomDnevno(ctx context.Context, sad time.Time) {
	dan := sad.In(models.Zagreb).Format(time.DateOnly)
	if !p.mu.TryLock() {
		return
	}
	defer p.mu.Unlock()
	if p.dan == dan {
		return
	}
	novih, err := p.prepoznaj(ctx, sad)
	if err != nil {
		log.Printf("dani događaja: %v", err)
		return
	}
	p.dan = dan
	if novih > 0 {
		log.Printf("dani događaja: zapisano %d novih", novih)
	}
}

// prepoznaj zapisuje dane događaja i vraća koliko ih je novih
func (p *prepoznavanjeDogadaja) prepoznaj(ctx context.Context, sad time.Time) (int, error) {
	prvo, ima, err := prognoza.PrvoIzdanje(p.prognoze)
	if err != nil || !ima {
		return 0, err
	}
	od := time.Unix(prvo*3600, 0).Add(-pojasPrije)

	akti, err := p.akti(ctx)
	if err != nil {
		return 0, err
	}
	dani := append(prognoza.DaniObrane(akti, sad), prognoza.DaniAkata(akti)...)

	letve, err := p.letve(ctx)
	if err != nil {
		return 0, err
	}
	pragovi := pragoviLetvi(letve)
	izmjereni, err := p.daniIzArhive(ctx, letve, pragovi, od, sad)
	if err != nil {
		return 0, err
	}
	prognozirani, dokle, err := prognoza.DaniPrognozePraga(p.prognoze, pragovi)
	if err != nil {
		return 0, err
	}
	dani = append(append(dani, izmjereni...), prognozirani...)
	return prognoza.ZapisiDaneDogadaja(p.prognoze, odDana(dani, od), dokle)
}

// daniIzArhive su dani iz izmjerenog vodostaja: voda na pragu (letve s
// pragom) te nagli porast i niska voda (letve dionica)
func (p *prepoznavanjeDogadaja) daniIzArhive(ctx context.Context, letve []models.Station, pragovi map[string]float64,
	od, sad time.Time) ([]prognoza.DanDogadaja, error) {
	dionice := map[string]bool{}
	sifre := make([]string, 0, len(letve))
	for _, l := range letve {
		_, imaPrag := pragovi[l.Code]
		if len(l.SectionCodes) > 0 {
			dionice[l.Code] = true
		}
		if imaPrag || dionice[l.Code] {
			sifre = append(sifre, l.Code)
		}
	}
	var dani []prognoza.DanDogadaja
	err := p.nizovi(ctx, sifre, func(letva string, niz []models.HidroTocka) {
		if prag, ima := pragovi[letva]; ima {
			dani = append(dani, prognoza.DaniPraga(letva, niz, prag, od)...)
		}
		if dionice[letva] {
			dani = append(dani, prognoza.DaniPorastaINiskeVode(letva, niz, od, sad)...)
		}
	})
	return dani, err
}

// pragoviLetvi su najniži pragovi obrane (cm) letvi koje ih imaju
func pragoviLetvi(letve []models.Station) map[string]float64 {
	pragovi := map[string]float64{}
	for _, l := range letve {
		if pp := l.PragoviObrane(); len(pp) > 0 {
			pragovi[l.Code] = float64(pp[0].Cm)
		}
	}
	return pragovi
}

// odDana su dani od dana trenutka od nadalje
func odDana(dani []prognoza.DanDogadaja, od time.Time) []prognoza.DanDogadaja {
	odDan := od.In(models.Zagreb).Format(time.DateOnly)
	zadrzani := dani[:0]
	for _, d := range dani {
		if d.Dan >= odDan {
			zadrzani = append(zadrzani, d)
		}
	}
	return zadrzani
}

// novoPrepoznavanjeDogadaja veže prepoznavanje na registar (akti, letve) i
// arhivu na disku; arhiva se otvara pri svakom prepoznavanju, jer je čvor
// može dobiti tek paketom
func novoPrepoznavanjeDogadaja(pb, registar *sql.DB, arhivaPut string) *prepoznavanjeDogadaja {
	aktiRepo := repository.NewAktiRepository(registar, nil)
	letveRepo := repository.NewStationRepository(registar, nil)
	return &prepoznavanjeDogadaja{
		prognoze: pb,
		akti: func(ctx context.Context) ([]models.Akt, error) {
			return aktiRepo.ListAkti(ctx, repository.FiltarAkata{Status: models.AktOvjeren})
		},
		letve: func(ctx context.Context) ([]models.Station, error) {
			return letveRepo.ListStations(ctx, "", "", "", false)
		},
		nizovi: func(ctx context.Context, letve []string, svaki func(string, []models.HidroTocka)) error {
			a, err := repository.OpenArhiva(arhivaPut)
			if err != nil || a == nil {
				return err
			}
			defer a.Close() //nolint:errcheck // veza samo za čitanje
			for _, letva := range letve {
				niz, err := a.SpojNajbolji(ctx, letva, "vodostaj")
				if err != nil {
					return err
				}
				svaki(letva, niz)
			}
			return nil
		},
	}
}

// Prvo prepoznavanje čeka da program nakon pokretanja odradi svoje (čita
// se arhiva svih letvi), a poslije se svaki sat gleda je li novi dan.
var (
	odgodaPrepoznavanja = 15 * time.Minute
	razmakPrepoznavanja = time.Hour
)

// pokreniPrepoznavanjeDogadaja vrti prepoznavanje u pozadini: prvi put malo
// nakon pokretanja, pa svaki novi dan
func pokreniPrepoznavanjeDogadaja(ctx context.Context, p *prepoznavanjeDogadaja) {
	cekaj := time.NewTimer(odgodaPrepoznavanja)
	defer cekaj.Stop()
	select {
	case <-ctx.Done():
		return
	case <-cekaj.C:
	}
	t := time.NewTicker(razmakPrepoznavanja)
	defer t.Stop()
	for {
		p.jednomDnevno(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
