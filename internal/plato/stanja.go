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
// uređaj nema kvara koji traje). Ručne oznake i automatska očitanja svih
// potrebnih letava i njihovih susjeda čitaju se skupnim upitima, a samo
// prepoznavanje kvara ide istim pravilom (automatski, ocistiOcitanja) kao
// pojedinačno čitanje. Kad kontekst istekne ili čitanje padne usred posla,
// mapa sadrži samo letve čije je stanje dovršeno uz grešku.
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
	citaj := p.citacIzSkupa(sirovo, batchOd, sada)
	if err := p.popuniOznacene(ctx, gotova, oznacene, sveOznake, citaj, sada); err != nil {
		return gotova, err
	}
	err = p.popuniIzracunate(ctx, gotova, zaIzracun, sveOznake, citaj, sada)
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
		out[sifra] = append(out[sifra], Tocka{Kad: t.Kad, Cm: float64(cm)})
	}
	return out, rows.Err()
}

// citacIzSkupa daje čitač očitanja koji za razdoblje unutar [batchOd, sada]
// uzima sirova očitanja iz već učitanog skupa i čisti ih preko
// ocistiOcitanja, a za starije razdoblje zove p.Ocitanja.
func (p *Procjenitelj) citacIzSkupa(sirovo map[string][]Tocka, batchOd, sada time.Time) citacOcitanja {
	return func(ctx context.Context, sifra string, od, do time.Time) ([]Tocka, error) {
		if od.Before(batchOd) || do.After(sada) {
			return p.Ocitanja(ctx, sifra, od, do)
		}
		odUTC, doUTC := od.UTC(), do.UTC()
		var iz []Tocka
		for _, t := range sirovo[sifra] {
			if !t.Kad.Before(odUTC) && !t.Kad.After(doUTC) {
				iz = append(iz, t)
			}
		}
		return p.ocistiOcitanja(ctx, sifra, od, do, iz)
	}
}

// popuniOznacene izračunava stanje nenaučenih letava koje imaju otvorenu
// ručnu oznaku kvara preko zajedničkog čitača očitanja.
func (p *Procjenitelj) popuniOznacene(ctx context.Context, gotova map[string]*Kvar, oznacene []string, sveOznake map[string][]Oznaka, citaj citacOcitanja, sada time.Time) error {
	od := sada.Add(-ProzorStanja)
	for _, s := range oznacene {
		if err := ctx.Err(); err != nil {
			return err
		}
		tocke, err := citaj(ctx, s, od, sada)
		if err != nil {
			return err
		}
		gotova[s] = kvarKojiTraje(sOznakama(nil, sveOznake[s], tocke, sada))
	}
	return nil
}

// popuniIzracunate izračunava i pamti stanje naučenih letava koristeći isto
// automatski pravilo i skupni čitač očitanja.
func (p *Procjenitelj) popuniIzracunate(ctx context.Context, gotova map[string]*Kvar, zaIzracun []string,
	sveOznake map[string][]Oznaka, citaj citacOcitanja, sada time.Time,
) error {
	od := sada.Add(-ProzorStanja)
	for _, s := range zaIzracun {
		if err := ctx.Err(); err != nil {
			return err
		}
		tocke, err := citaj(ctx, s, od, sada)
		if err != nil {
			return err
		}
		kvarovi, err := p.automatski(ctx, s, tocke, p.Svojstva, citaj)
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
