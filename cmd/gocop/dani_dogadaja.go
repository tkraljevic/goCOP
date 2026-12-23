package main

// Prepoznavanje dana događaja (prognoza.DaniObrane i ostali) i
// prorjeđivanje starih izdanja (prognoza.ProrijediIzdanja): jednom dnevno
// svako računalo iz svojih ovjerenih akata, arhive vodostaja i izdanja
// prognoze zapiše dane koji pri prorjeđivanju ostaju sa svim izdanjima, i
// dane niske vode, a onda prorijedi izdanja starija od 90 dana (plan
// optimizacije diska, korak 3). Prorjeđuje samo kad je prepoznavanje
// prošlo s arhivom i kad ne traje obrana.

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/potrosnja"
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
	// odjednom; bez arhive vraća errBezArhive
	nizovi func(ctx context.Context, letve []string, svaki func(letva string, niz []models.HidroTocka)) error
	// rucniDani su dani označeni rukom (models.CuvaniDan), iz glavne baze
	rucniDani func(context.Context) ([]string, error)

	mu    sync.Mutex
	dan   string // dan zadnjeg uspješnog prepoznavanja
	pamti *pamcenjeDana
	sat   func() time.Time // nil: time.Now; test ga zamijeni
}

// sad je sadašnje vrijeme po satu posla
func (p *prepoznavanjeDogadaja) sad() time.Time {
	if p.sat != nil {
		return p.sat()
	}
	return time.Now()
}

// errBezArhive: računalo nema arhivu vodostaja, pa izmjereni dani događaja
// nisu prepoznati i stara se izdanja ne smiju prorjeđivati
var errBezArhive = errors.New("na ovom računalu nema arhive vodostaja")

// jednomDnevno prepoznaje dane i prorjeđuje stara izdanja ako danas još
// nije i nije blizu noćnog sažimanja; greška prepoznavanja se ponovi idući
// put
func (p *prepoznavanjeDogadaja) jednomDnevno(ctx context.Context, sad time.Time) {
	dan := sad.In(models.Zagreb).Format(time.DateOnly)
	if !p.mu.TryLock() {
		return
	}
	defer p.mu.Unlock()
	if p.dan == "" {
		p.dan = p.pamti.procitaj(ctx)
	}
	if p.dan == dan || blizuSazimanja(sad) {
		return
	}
	potrosnja.Radi(ctx, potrosnja.DaniDogadaja, func(ctx context.Context) {
		novih, potpuno, err := p.prepoznaj(ctx, sad)
		if err != nil {
			log.Printf("dani događaja: %v", err)
			return
		}
		p.dan = dan
		p.pamti.zapisi(ctx, dan)
		if novih > 0 {
			log.Printf("dani događaja: zapisano %d novih", novih)
		}
		p.prorijedi(ctx, sad, potpuno)
	})
}

// prorijedi briše stara izdanja kad je prepoznavanje bilo potpuno (s
// arhivom) i ne traje obrana, a dane označene rukom prije toga prepiše u
// bazu prognoza; greška se ponovi idući dan
func (p *prepoznavanjeDogadaja) prorijedi(ctx context.Context, sad time.Time, potpuno bool) {
	if !potpuno {
		log.Printf("prorjeđivanje izdanja: %v, stara izdanja ostaju sva", errBezArhive)
		return
	}
	traje, err := prognoza.TrajeObrana(p.prognoze, sad)
	if err != nil || traje {
		if err != nil {
			log.Printf("prorjeđivanje izdanja: %v", err)
		}
		return
	}
	if err := p.prepisiRucneDane(ctx); err != nil {
		log.Printf("prorjeđivanje izdanja: %v, stara izdanja ostaju sva", err)
		return
	}
	n, err := prognoza.ProrijediIzdanja(p.prognoze, sad)
	if err != nil {
		log.Printf("prorjeđivanje izdanja: %v", err)
	}
	if n > 0 {
		log.Printf("prorjeđivanje izdanja: obrisano %d izdanja starijih od %d dana", n, prognoza.DrziSvaIzdanjaDana)
	}
}

// prepisiRucneDane prepiše dane označene rukom iz glavne baze u bazu
// prognoza; bez njih se ne prorjeđuje
func (p *prepoznavanjeDogadaja) prepisiRucneDane(ctx context.Context) error {
	dani, err := p.rucniDani(ctx)
	if err != nil {
		return err
	}
	return prognoza.PostaviRucneDane(p.prognoze, dani)
}

// prepoznaj zapisuje dane događaja i vraća koliko ih je novih; potpuno je
// false kad arhive nema, pa izmjereni dani nisu prepoznati
func (p *prepoznavanjeDogadaja) prepoznaj(ctx context.Context, sad time.Time) (novih int, potpuno bool, err error) {
	prvo, ima, err := prognoza.PrvoIzdanje(p.prognoze)
	if err != nil || !ima {
		return 0, false, err
	}
	od := time.Unix(prvo*3600, 0).Add(-pojasPrije)

	akti, err := p.akti(ctx)
	if err != nil {
		return 0, false, err
	}
	dani := append(prognoza.DaniObrane(akti, sad), prognoza.DaniAkata(akti)...)

	letve, err := p.letve(ctx)
	if err != nil {
		return 0, false, err
	}
	pragovi := pragoviLetvi(letve)
	izmjereni, err := p.daniIzArhive(ctx, letve, pragovi, od, sad)
	potpuno = !errors.Is(err, errBezArhive)
	if err != nil && potpuno {
		return 0, false, err
	}
	prognozirani, dokle, err := prognoza.DaniPrognozePraga(p.prognoze, pragovi)
	if err != nil {
		return 0, false, err
	}
	dani = append(append(dani, izmjereni...), prognozirani...)
	novih, err = prognoza.ZapisiDaneDogadaja(p.prognoze, odDana(dani, od), dokle)
	return novih, potpuno && err == nil, err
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
	cuvaniRepo := repository.NewCuvaniDaniRepository(registar, nil)
	return &prepoznavanjeDogadaja{
		prognoze: pb,
		pamti:    novoPamcenjeDana(registar, posaoDaniDogadaja),
		akti: func(ctx context.Context) ([]models.Akt, error) {
			return aktiRepo.ListAkti(ctx, repository.FiltarAkata{Status: models.AktOvjeren})
		},
		letve: func(ctx context.Context) ([]models.Station, error) {
			return letveRepo.ListStations(ctx, "", "", "", false)
		},
		rucniDani: func(ctx context.Context) ([]string, error) {
			oznake, err := cuvaniRepo.Popis(ctx)
			dani := make([]string, 0, len(oznake))
			for _, o := range oznake {
				dani = append(dani, o.Dan)
			}
			return dani, err
		},
		nizovi: func(ctx context.Context, letve []string, svaki func(string, []models.HidroTocka)) error {
			a, err := repository.OpenArhiva(arhivaPut)
			if err != nil {
				return err
			}
			if a == nil {
				return errBezArhive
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
		p.jednomDnevno(ctx, p.sad())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
