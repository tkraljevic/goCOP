package repository

import (
	"context"
	"log"
	"slices"
	"time"

	"gocop/internal/models"
)

// Čekanje ručnog očitanja i kvar koji je prepoznao program (Odluke
// (23. 12. 2026.)). Račun ispravka ručno iz takvog kvara ne gleda, pa ono ne
// smije završiti ni čekanje. Dva računala mogu ga vidjeti različito, zato
// prepoznati kvar čekanje samo produljuje: ručno koje bi bez njega čekalo
// potvrdu i dalje čeka, dok ne stigne novo ručno ili oznaka operatera.

// PrepoznatiKvarovi daje kvarove mjernog uređaja letve (po šifri) koje je
// prepoznao program, a potvrdila susjedna letva.
type PrepoznatiKvarovi func(ctx context.Context, sifra string, od, do time.Time) (models.RazdobljaKvara, error)

// PostaviPrepoznateKvarove spaja prepoznavanje kvara; bez njega čekanje zna
// samo za kvarove koje je označio operater.
func (r *ReadingRepository) PostaviPrepoznateKvarove(f PrepoznatiKvarovi) { r.prepoznati = f }

// SPrepoznatimKvarovima su ista očitanja s drugim prepoznavanjem kvara, za
// lanac i arhivu: oni smiju pričekati da se svojstva letve nauče, a stranica
// ne.
func (r *ReadingRepository) SPrepoznatimKvarovima(f PrepoznatiKvarovi) *ReadingRepository {
	drugi := *r
	drugi.prepoznati = f
	return &drugi
}

// uzPrepoznate je stanje letve kad se uz označene gledaju i prepoznati
// kvarovi: ono od s i stanja bez ručnih iz njih po kojem se čeka dulje. Što
// čeka i bez prepoznatih kvarova, čeka i kad se oni ne daju pročitati.
func (r *ReadingRepository) uzPrepoznate(ctx context.Context, l letvaStanja, s models.StanjeIspravka) (models.StanjeIspravka, error) {
	prepoznati, err := r.prepoznatiZaStanje(ctx, l, s)
	if err != nil && s.Cekanje().Ceka() {
		log.Printf("čekanje ručnog letve %s: prepoznati kvarovi se ne daju pročitati: %v", l.id, err)
		return s, nil
	}
	if err != nil || len(prepoznati) == 0 {
		return s, err
	}
	l.kvar = slices.Concat(l.kvar, prepoznati)
	bezPrepoznatih, err := r.stanjeUz(ctx, l)
	return s.IliDulje(bezPrepoznatih), err
}

// uvodKvara je koliko prije i poslije ručnog očitanja se čitaju očitanja
// uređaja da se vidi je li tada bio u kvaru: kvar se prepoznaje po satima
// oko njega. Sva očitanja do danas bi za ručno staro dva mjeseca tražila
// dvostruko dulje, a popis Očitanja pita za svaku letvu.
const uvodKvara = 10 * 24 * time.Hour

// prepoznatiZaStanje su prepoznati kvarovi koji mogu promijeniti stanje s
// letve; nil kad ga ne mogu promijeniti. Prepoznavanje čita i očitanja
// susjeda, a popis letvi pita za sve letve, zato se prvo gleda samo je li
// zadnje ručno iz kvara: ako nije, a ništa ne čeka, stanje je isto i bez
// prepoznavanja. Ručno starije od najstarijih očitanja uređaja koja baza
// sigurno ima (models.DrziPreuzimanjaDana) se ne provjerava.
func (r *ReadingRepository) prepoznatiZaStanje(ctx context.Context, l letvaStanja, s models.StanjeIspravka) (models.RazdobljaKvara, error) {
	najranije := l.sada.AddDate(0, 0, -models.DrziPreuzimanjaDana)
	if r.prepoznati == nil || s.RucnoKad.Before(najranije) {
		return nil, nil
	}
	var sifra string
	if err := r.db.QueryRowContext(ctx, `SELECT code FROM stations WHERE id = ?`, l.id).Scan(&sifra); err != nil {
		return nil, err
	}
	if !s.Cekanje().Ceka() {
		if u, err := r.rucnoUPrepoznatom(ctx, l, sifra, s.RucnoKad); err != nil || !u {
			return nil, err
		}
	}
	return r.prepoznati(ctx, sifra, najranije, l.sada)
}

// rucnoUPrepoznatom javlja je li ručno očitanje, ili vrijednost uređaja uz
// njega, iz kvara koji je prepoznao program.
func (r *ReadingRepository) rucnoUPrepoznatom(ctx context.Context, l letvaStanja, sifra string, rucno time.Time) (bool, error) {
	do := rucno.Add(uvodKvara)
	if do.After(l.sada) {
		do = l.sada
	}
	kvar, err := r.prepoznati(ctx, sifra, rucno.Add(-uvodKvara), do)
	if err != nil {
		return false, err
	}
	_, uredjajKad, _, err := r.uredjajUz(ctx, l.id, rucno)
	return uKvaru(kvar, rucno) || uKvaru(kvar, uredjajKad), err
}
