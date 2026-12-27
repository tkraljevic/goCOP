package plato

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// Stanja vraća kvar mjerila koji traje za svaku zadanu šifru letve (nil kad
// uređaj nema kvara koji traje). Za razliku od pojedinačnog Stanje, ručne
// oznake i automatska očitanja svih potrebnih letava i njihovih susjeda
// čitaju se skupnim upitima. Kad kontekst istekne ili čitanje padne usred
// posla, mapa sadrži samo letve čije je stanje dovršeno uz grešku.
func (p *Procjenitelj) Stanja(ctx context.Context, sifre []string) (map[string]*Kvar, error) {
	unikatne := jedinstveneSifre(sifre)
	if len(unikatne) == 0 {
		return map[string]*Kvar{}, nil
	}
	sveOznake, err := p.oznakeZaSifre(ctx, unikatne)
	if err != nil {
		return nil, err
	}
	sada := p.sada()
	gotova, oznacene, zaIzracun, sv := p.razvrstajStanja(unikatne, sveOznake, sada)
	if len(oznacene)+len(zaIzracun) == 0 {
		return gotova, nil
	}
	sirovo, batchOd, err := p.ocitanjaZaStanja(ctx, oznacene, zaIzracun, sv, sada)
	if err != nil {
		return gotova, err
	}
	if err := p.popuniOznacene(ctx, gotova, oznacene, sveOznake, sirovo, sada); err != nil {
		return gotova, err
	}
	err = p.popuniIzracunate(ctx, gotova, zaIzracun, sveOznake, sv, sirovo, batchOd, sada)
	return gotova, err
}

// jedinstveneSifre izbacuje prazne šifre i ponavljanja, čuvajući redoslijed.
func jedinstveneSifre(sifre []string) []string {
	vidjeno := make(map[string]bool, len(sifre))
	var out []string
	for _, s := range sifre {
		if s != "" && !vidjeno[s] {
			vidjeno[s] = true
			out = append(out, s)
		}
	}
	return out
}

// upitnici vraća n upitnika odvojenih zarezom za SQL IN (...).
func upitnici(n int) string {
	return strings.Repeat("?,", n-1) + "?"
}

// oznakeZaSifre čita ručne oznake kvara za sve zadane letve jednim upitom.
func (p *Procjenitelj) oznakeZaSifre(ctx context.Context, sifre []string) (map[string][]Oznaka, error) {
	args := make([]any, len(sifre))
	for i, s := range sifre {
		args[i] = s
	}
	upit := `SELECT letva, id, od, do_, razlog, oznacio, created_at FROM kvarovi_uredjaja
		WHERE letva IN (` + upitnici(len(sifre)) + `) ORDER BY letva, od`
	rows, err := p.ocitanja.QueryContext(ctx, upit, args...)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOznake, err)
	}
	defer rows.Close()
	out := map[string][]Oznaka{}
	for rows.Next() {
		var letva string
		var o Oznaka
		var do sql.NullTime
		if err := rows.Scan(&letva, &o.ID, &o.Od, &do, &o.Razlog, &o.Oznacio, &o.Stavljeno); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrOznake, err)
		}
		o.Do = do.Time
		out[letva] = append(out[letva], o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOznake, err)
	}
	return out, nil
}

// zapamcenoStanje vraća valjano zapamćeno stanje letve iz predmemorije.
func (p *Procjenitelj) zapamcenoStanje(sifra string, sada time.Time, oznake []Oznaka) (*Kvar, bool) {
	p.mu.Lock()
	z, ima := p.stanja[sifra]
	p.mu.Unlock()
	if ima && z.vrijedi(sada, oznake) {
		return z.kvar, true
	}
	return nil, false
}

// razvrstajStanja dijeli letve na gotove iz predmemorije, nenaučene s
// otvorenom ručnom oznakom i naučene kojima tek treba izračunati stanje.
func (p *Procjenitelj) razvrstajStanja(sifre []string, sveOznake map[string][]Oznaka, sada time.Time) (
	gotova map[string]*Kvar, oznacene, zaIzracun []string, sv map[string]Svojstva,
) {
	gotova = map[string]*Kvar{}
	sv = map[string]Svojstva{}
	for _, s := range sifre {
		x, naucena := p.zapamcena(p.svojstva, s)
		if !naucena {
			p.uciUPozadini(s)
			if slices.ContainsFunc(sveOznake[s], Oznaka.Otvorena) {
				oznacene = append(oznacene, s)
			} else {
				gotova[s] = nil
			}
			continue
		}
		if k, ima := p.zapamcenoStanje(s, sada, sveOznake[s]); ima {
			gotova[s] = k
			continue
		}
		zaIzracun = append(zaIzracun, s)
		sv[s] = x
	}
	return gotova, oznacene, zaIzracun, sv
}

// ocitanjaZaStanja čita jednim upitom automatska očitanja svih letava koje
// trebaju izračun i susjeda njihovih naučenih svojstava.
func (p *Procjenitelj) ocitanjaZaStanja(ctx context.Context, oznacene, zaIzracun []string, sv map[string]Svojstva, sada time.Time) (map[string][]Tocka, time.Time, error) {
	sifre, imaSusjeda, err := p.sifreZaOcitanja(ctx, oznacene, zaIzracun, sv)
	if err != nil {
		return nil, time.Time{}, err
	}
	od := sada.Add(-ProzorStanja)
	if imaSusjeda {
		od = od.Add(-PrijeKvara)
	}
	sirovo, err := p.citajOcitanjaSkupa(ctx, sifre, od, sada)
	return sirovo, od, err
}

// sifreZaOcitanja skuplja jedinstvene šifre letava i susjeda kojima treba
// pročitati očitanja, te javlja ima li susjeda (radi proširenja prozora za
// PrijeKvara).
func (p *Procjenitelj) sifreZaOcitanja(ctx context.Context, oznacene, zaIzracun []string, sv map[string]Svojstva) ([]string, bool, error) {
	sve := make([]string, 0, len(oznacene)+len(zaIzracun))
	sve = append(sve, oznacene...)
	sve = append(sve, zaIzracun...)
	imaSusjeda := false
	for _, s := range zaIzracun {
		st, err := p.stanica(ctx, s)
		if err != nil {
			return nil, false, err
		}
		if st.Izuzeta() {
			continue
		}
		for _, n := range sv[s].Susjedi {
			sve = append(sve, n.Letva)
			imaSusjeda = true
		}
	}
	return jedinstveneSifre(sve), imaSusjeda, nil
}

// citajOcitanjaSkupa jednim SQL upitom čita automatska očitanja za skup
// šifara iz kazala idx_readings_uredjaj, poredana po šifri i vremenu.
func (p *Procjenitelj) citajOcitanjaSkupa(ctx context.Context, sifre []string, od, do time.Time) (map[string][]Tocka, error) {
	args := make([]any, 0, len(sifre)+2)
	for _, s := range sifre {
		args = append(args, s)
	}
	args = append(args, od.UTC(), do.UTC())
	upit := `SELECT s.code, o.measured_at, o.level_cm
		FROM readings o JOIN stations s ON s.id = o.station_id
		WHERE s.code IN (` + upitnici(len(sifre)) + `) AND o.measured_at >= ? AND o.measured_at <= ?
			AND o.level_cm IS NOT NULL AND o.source <> '` + models.ReadingSourceManual + `'
		ORDER BY s.code, +o.measured_at, o.rowid DESC`
	rows, err := p.ocitanja.QueryContext(ctx, upit, args...)
	if err != nil {
		return nil, fmt.Errorf("očitanja letava: %w", err)
	}
	defer rows.Close()
	out := map[string][]Tocka{}
	for rows.Next() {
		var sifra string
		var t Tocka
		var cm int64
		if err := rows.Scan(&sifra, &t.Kad, &cm); err != nil {
			return nil, fmt.Errorf("očitanja letava: %w", err)
		}
		if t.Cm = float64(cm); models.VodostajURasponu(t.Cm, false) {
			out[sifra] = append(out[sifra], t)
		}
	}
	return out, rows.Err()
}

// tockeIzSkupa svodi sirova očitanja letve iz skupa na pune sate bez lažnih
// skokova u zadanom prozoru [od, do], identično metodi Ocitanja.
func (p *Procjenitelj) tockeIzSkupa(ctx context.Context, sifra string, sve []Tocka, od, do time.Time) ([]Tocka, error) {
	odUTC, doUTC := od.UTC(), do.UTC()
	var sirovo []Tocka
	for _, t := range sve {
		if !t.Kad.Before(odUTC) && !t.Kad.After(doUTC) {
			sirovo = append(sirovo, t)
		}
	}
	sirovo, err := p.dopuniStarima(ctx, sifra, od, do, sirovo)
	if err != nil {
		return nil, fmt.Errorf("očitanja %s iz arhive: %w", sifra, err)
	}
	return BezSkokova(PoSatu(sirovo), p.pragovi.Za(sifra)), nil
}

// popuniOznacene izračunava stanje nenaučenih letava koje imaju otvorenu
// ručnu oznaku kvara, iz već pročitanih očitanja.
func (p *Procjenitelj) popuniOznacene(ctx context.Context, gotova map[string]*Kvar, oznacene []string, sveOznake map[string][]Oznaka, sirovo map[string][]Tocka, sada time.Time) error {
	od := sada.Add(-ProzorStanja)
	for _, s := range oznacene {
		if err := ctx.Err(); err != nil {
			return err
		}
		tocke, err := p.tockeIzSkupa(ctx, s, sirovo[s], od, sada)
		if err != nil {
			return err
		}
		gotova[s] = kvarKojiTraje(sOznakama(nil, sveOznake[s], tocke, sada))
	}
	return nil
}

// popuniIzracunate izračunava i pamti stanje naučenih letava iz već
// pročitanih oznaka i očitanja.
func (p *Procjenitelj) popuniIzracunate(ctx context.Context, gotova map[string]*Kvar, zaIzracun []string,
	sveOznake map[string][]Oznaka, sv map[string]Svojstva, sirovo map[string][]Tocka, batchOd, sada time.Time,
) error {
	od := sada.Add(-ProzorStanja)
	for _, s := range zaIzracun {
		if err := ctx.Err(); err != nil {
			return err
		}
		tocke, err := p.tockeIzSkupa(ctx, s, sirovo[s], od, sada)
		if err != nil {
			return err
		}
		kvarovi, err := p.automatskiIzSkupa(ctx, s, tocke, sv[s], sirovo, batchOd, sada)
		if err != nil {
			return err
		}
		k := kvarKojiTraje(sOznakama(kvarovi, sveOznake[s], tocke, sada))
		p.mu.Lock()
		p.stanja[s] = zapamceno{kvar: k, kad: sada, oznake: sveOznake[s]}
		p.mu.Unlock()
		gotova[s] = k
	}
	return nil
}

// automatskiIzSkupa je automatski koji susjede unutar [batchOd, sada] čita
// iz već učitanog skupa sirovih očitanja, bez dodatnih upita u bazu.
func (p *Procjenitelj) automatskiIzSkupa(ctx context.Context, sifra string, tocke []Tocka, s Svojstva, sirovo map[string][]Tocka, batchOd, sada time.Time) ([]Kvar, error) {
	st, err := p.stanica(ctx, sifra)
	if err != nil || len(tocke) == 0 || st.Izuzeta() {
		return nil, err
	}
	tocke, nedovrseno, err := p.sPocetkom(ctx, sifra, tocke, s)
	if err != nil {
		return nil, err
	}
	nizovi, err := p.nizoviSusjedaIzSkupa(ctx, s.Susjedi, tocke[0].Kad.Add(-PrijeKvara), tocke[len(tocke)-1].Kad, sirovo, batchOd, sada)
	if err != nil {
		return nil, err
	}
	kvarovi := Prepoznaj(tocke, s, nizovi)
	oznaciBaremOd(kvarovi, tocke[0].Kad, nedovrseno)
	return kvarovi, nil
}

// oznaciBaremOd označava kvarove koji počinju na prvoj točki kad je potraga
// za početkom stala na granici NajdaljeUnatrag.
func oznaciBaremOd(kvarovi []Kvar, pocetak time.Time, nedovrseno bool) {
	for i := range kvarovi {
		kvarovi[i].BaremOd = nedovrseno && kvarovi[i].Od.Equal(pocetak)
	}
}

// nizoviSusjedaIzSkupa vraća očišćene nizove susjeda iz skupno učitanih
// očitanja kad prozor leži unutar [batchOd, sada], a inače preko Ocitanja.
func (p *Procjenitelj) nizoviSusjedaIzSkupa(ctx context.Context, susjedi []Susjed, od, do time.Time, sirovo map[string][]Tocka, batchOd, sada time.Time) (map[string][]Tocka, error) {
	nizovi := map[string][]Tocka{}
	uSkupu := !od.Before(batchOd) && !do.After(sada)
	for _, n := range susjedi {
		var niz []Tocka
		var err error
		if uSkupu {
			niz, err = p.tockeIzSkupa(ctx, n.Letva, sirovo[n.Letva], od, do)
		} else {
			niz, err = p.Ocitanja(ctx, n.Letva, od, do)
		}
		if err != nil {
			return nil, err
		}
		nizovi[n.Letva] = BezKvarova(niz, p.Vlastita(ctx, n.Letva))
	}
	return nizovi, nil
}
