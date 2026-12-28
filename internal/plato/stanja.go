package plato

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"gocop/internal/models"
)

// istodobnihStanja je koliko se letava računa u isto vrijeme: letva kojoj
// čitanje zapne ne zadržava ostale.
const istodobnihStanja = 4

// rubSata: točke su svedene na najbliži puni sat, pa razdoblje susjeda može
// početi i završiti do pola sata izvan prozora (satTocke).
const rubSata = 30 * time.Minute

// letvaStanja je letva kojoj tek treba izračunati stanje. Nenaučenoj se
// gleda samo ručna oznaka.
type letvaStanja struct {
	sifra    string
	naucena  bool
	svojstva Svojstva
	oznake   []Oznaka
}

// Stanja javlja kvar mjerila koji traje za svaku zadanu šifru letve (nil kad
// uređaj nema kvara koji traje), čim ga zna: prvo ono što već pamti, a zatim
// letvu po letvu kako koja bude gotova. javi se zove i iz više gorutina
// odjednom. Ručne oznake i očitanja svih letava i njihovih susjeda čitaju se
// skupnim upitom, a kvar se prepoznaje istim pravilom kao svugdje
// (automatski, ocistiOcitanja). Letva koja se ne da izračunati ne zaustavlja
// ostale; njezina je greška u povratnoj vrijednosti.
func (p *Procjenitelj) Stanja(ctx context.Context, sifre []string, javi func(sifra string, k *Kvar)) error {
	unikatne := jedinstveneSifre(sifre)
	if len(unikatne) == 0 {
		return nil
	}
	sveOznake, greskeOznaka := p.oznakeSvih(ctx, unikatne)
	sada := p.sada()
	letve := p.zaIzracun(unikatne, sveOznake, sada, javi)
	if len(letve) == 0 {
		return errors.Join(greskeOznaka...)
	}
	citaj := p.citacStanja(ctx, letve, sada)
	greske := make([]error, len(letve))
	istodobno(len(letve), istodobnihStanja, func(i int) {
		k, err := p.izracunajStanje(ctx, letve[i], citaj, sada)
		if err != nil {
			greske[i] = fmt.Errorf("stanje uređaja %s: %w", letve[i].sifra, err)
			return
		}
		javi(letve[i].sifra, k)
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.Join(append(greske, greskeOznaka...)...)
}

// istodobno zove posao za 0…n-1, najviše najvise odjednom, i čeka sve.
func istodobno(n, najvise int, posao func(i int)) {
	red := make(chan int)
	var wg sync.WaitGroup
	for range min(n, najvise) {
		wg.Go(func() {
			for i := range red {
				posao(i)
			}
		})
	}
	for i := range n {
		red <- i
	}
	close(red)
	wg.Wait()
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

// oznakeSvih su ručne oznake kvara svake zadane letve; letva bez oznaka ima
// prazan popis. Kad se jednim upitom ne daju pročitati (npr. jedan nečitljiv
// zapis), čita se letva po letva: letve kojoj se ne daju pročitati nema u
// mapi, a njezina je greška u drugoj vrijednosti.
func (p *Procjenitelj) oznakeSvih(ctx context.Context, sifre []string) (map[string][]Oznaka, []error) {
	sve, err := p.oznakeZaSifre(ctx, sifre)
	if err == nil {
		return sve, nil
	}
	sve = map[string][]Oznaka{}
	var greske []error
	for _, s := range sifre {
		o, err := p.oznake(ctx, s)
		if err != nil {
			greske = append(greske, err)
			continue
		}
		sve[s] = o
	}
	return sve, greske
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
	for _, s := range sifre {
		out[s] = nil
	}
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

// zaIzracun javlja stanja koja se već znaju (zapamćena, i nenaučena letva
// bez otvorene ručne oznake) i vraća letve kojima ga tek treba izračunati.
// Nenaučena letva se počne učiti u pozadini. Letva kojoj se oznake ne daju
// pročitati (nema je u sveOznake) preskače se: stanje joj se ne zna.
func (p *Procjenitelj) zaIzracun(sifre []string, sveOznake map[string][]Oznaka, sada time.Time, javi func(string, *Kvar)) []letvaStanja {
	var out []letvaStanja
	for _, s := range sifre {
		oznake, procitane := sveOznake[s]
		if !procitane {
			continue
		}
		l := letvaStanja{sifra: s, oznake: oznake}
		if l.svojstva, l.naucena = p.zapamcena(p.svojstva, s); !l.naucena {
			p.uciUPozadini(s)
			if !slices.ContainsFunc(l.oznake, Oznaka.Otvorena) {
				javi(s, nil)
				continue
			}
		} else if k, ima := p.zapamcenoStanje(s, sada, l.oznake); ima {
			javi(s, k)
			continue
		}
		out = append(out, l)
	}
	return out
}

// citacStanja jednim upitom pročita očitanja letava i njihovih susjeda u
// prozoru stanja i daje čitač koji ih odatle uzima. Kad se skup ne da
// pročitati (npr. jedan nečitljiv redak), čita se letva po letva, pa grešku
// dobije samo ona koja je ima.
func (p *Procjenitelj) citacStanja(ctx context.Context, letve []letvaStanja, sada time.Time) citacOcitanja {
	sifre, imaSusjeda := p.sifreZaOcitanja(ctx, letve)
	od, do := sada.Add(-ProzorStanja-rubSata), sada.Add(rubSata)
	if imaSusjeda {
		od = od.Add(-PrijeKvara)
	}
	sirovo, err := p.citajOcitanjaSkupa(ctx, sifre, od, do)
	if err != nil {
		return p.Ocitanja
	}
	return p.citacIzSkupa(sirovo, od, do)
}

// sifreZaOcitanja su šifre letava i njihovih susjeda, svaka jednom, i ima li
// susjeda (tada prozor počinje PrijeKvara ranije). Izuzetoj letvi susjedi ne
// trebaju.
func (p *Procjenitelj) sifreZaOcitanja(ctx context.Context, letve []letvaStanja) ([]string, bool) {
	var letava, susjeda []string
	for _, l := range letve {
		letava = append(letava, l.sifra)
		if p.Izuzeta(ctx, l.sifra) {
			continue
		}
		for _, n := range l.svojstva.Susjedi {
			susjeda = append(susjeda, n.Letva)
		}
	}
	return jedinstveneSifre(slices.Concat(letava, susjeda)), len(susjeda) > 0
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
			AND o.level_cm IS NOT NULL AND o.source <> '` + models.ReadingSourceManual + `'` + bezKote + `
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

// citacIzSkupa daje čitač očitanja koji za razdoblje unutar [skupOd, skupDo]
// uzima sirova očitanja iz već učitanog skupa i čisti ih preko
// ocistiOcitanja, a za ostala zove Ocitanja.
func (p *Procjenitelj) citacIzSkupa(sirovo map[string][]Tocka, skupOd, skupDo time.Time) citacOcitanja {
	return func(ctx context.Context, sifra string, od, do time.Time) ([]Tocka, error) {
		if od.Before(skupOd) || do.After(skupDo) {
			return p.Ocitanja(ctx, sifra, od, do)
		}
		var iz []Tocka
		for _, t := range sirovo[sifra] {
			if !t.Kad.Before(od) && !t.Kad.After(do) {
				iz = append(iz, t)
			}
		}
		return p.ocistiOcitanja(ctx, sifra, od, do, iz)
	}
}

// izracunajStanje je kvar letve koji traje; za naučenu letvu ga i pamti.
func (p *Procjenitelj) izracunajStanje(ctx context.Context, l letvaStanja, citaj citacOcitanja, sada time.Time) (*Kvar, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tocke, err := citaj(ctx, l.sifra, sada.Add(-ProzorStanja), sada)
	if err != nil {
		return nil, err
	}
	if !l.naucena {
		return kvarKojiTraje(sOznakama(nil, l.oznake, tocke, sada)), nil
	}
	kvarovi, err := p.automatski(ctx, l.sifra, tocke, p.Svojstva, citaj)
	if err != nil {
		return nil, err
	}
	k := kvarKojiTraje(sOznakama(kvarovi, l.oznake, tocke, sada))
	p.mu.Lock()
	p.stanja[l.sifra] = zapamceno{kvar: k, kad: sada, oznake: l.oznake}
	p.mu.Unlock()
	return k, nil
}
