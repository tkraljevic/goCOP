package plato

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"
)

// Ručna oznaka kvara (Odluke (18. 12. 2026.)): operater smije označiti da je
// mjerni uređaj letve u kvaru (models.KvarUredjaja, tablica
// kvarovi_uredjaja u bazi čvora). Sati pod oznakom su kvar koji prognoza ne
// uzima, i kad ga susjedna letva ne potvrđuje i kad bi bio dno mjerila.
// Automatski prepoznat kvar koji leži cijeli pod oznakom otpada, a onaj koji
// je počeo prije nje ostaje.

// Oznaka je ručna oznaka kvara mjernog uređaja.
type Oznaka struct {
	ID      string
	Od      time.Time
	Do      time.Time // nula dok je uređaj u kvaru
	Razlog  string
	Oznacio string
	// Mijenja: uređaj je u kvaru, a pod oznakom se opet mijenja
	// (opetSeMijenja), pa ga možda treba odznačiti.
	Mijenja bool
}

// Otvorena javlja je li uređaj još u kvaru.
func (o Oznaka) Otvorena() bool { return o.Do.IsZero() }

const (
	// ZadnjihPodOznakom: promjenu uređaja pod oznakom gleda se u toliko
	// zadnjih satnih očitanja.
	ZadnjihPodOznakom = 6
	// RazlicitihPodOznakom: uređaj se opet mijenja kad zadnja očitanja pod
	// oznakom imaju barem toliko različitih vrijednosti. Zaglavljen uređaj
	// ima jednu, a ±1 cm šuma najviše dvije.
	RazlicitihPodOznakom = 3
)

// oznake su ručne oznake kvara letve iz baze čvora, po početku.
func (p *Procjenitelj) oznake(ctx context.Context, sifra string) ([]Oznaka, error) {
	rows, err := p.ocitanja.QueryContext(ctx, `SELECT id, od, do_, razlog, oznacio FROM kvarovi_uredjaja
		WHERE letva = ? ORDER BY od`, sifra)
	if err != nil {
		return nil, fmt.Errorf("oznake kvara %s: %w", sifra, err)
	}
	defer rows.Close()
	var out []Oznaka
	for rows.Next() {
		var o Oznaka
		var do sql.NullTime
		if err := rows.Scan(&o.ID, &o.Od, &do, &o.Razlog, &o.Oznacio); err != nil {
			return nil, fmt.Errorf("oznake kvara %s: %w", sifra, err)
		}
		o.Do = do.Time
		out = append(out, o)
	}
	return out, rows.Err()
}

// sOznakama su kvarovi uz otvorene ručne oznake i zatvorene koje sežu u
// vrijeme točaka (do kraj kad točaka nema). Otvorena oznaka vrijedi i kad
// uređaj od njezina početka ništa ne javlja. Automatski kvar koji leži
// cijeli pod oznakom otpada. Kvarovi su poredani po početku.
func sOznakama(kvarovi []Kvar, oznake []Oznaka, tocke []Tocka, kraj time.Time) []Kvar {
	if len(oznake) == 0 {
		return kvarovi
	}
	pocetak := kraj
	if len(tocke) > 0 {
		pocetak, kraj = tocke[0].Kad, tocke[len(tocke)-1].Kad
	}
	var rucni []Kvar
	for _, o := range oznake {
		if !o.Otvorena() && (o.Od.After(kraj) || o.Do.Before(pocetak)) {
			continue
		}
		rucni = append(rucni, kvarIzOznake(o, tocke, kraj))
	}
	out := slices.DeleteFunc(slices.Clone(kvarovi), func(k Kvar) bool {
		return slices.ContainsFunc(rucni, func(r Kvar) bool { return !k.Od.Before(r.Od) && !k.Do.After(r.Do) })
	})
	out = append(out, rucni...)
	slices.SortStableFunc(out, func(a, b Kvar) int { return a.Od.Compare(b.Od) })
	return out
}

// kvarIzOznake je kvar pod oznakom: otvorena oznaka traje do kraj (zadnje
// točke), a kad poslije njezina početka točaka nema, ima samo početak.
// Vrijednost prije kvara je zadnja točka prije oznake.
func kvarIzOznake(o Oznaka, tocke []Tocka, kraj time.Time) Kvar {
	k := Kvar{Vrsta: Zaglavljen, Od: o.Od, Do: o.Do, Traje: o.Otvorena()}
	if o.Otvorena() {
		k.Do = kraj
		if kraj.Before(o.Od) {
			k.Do = o.Od
		}
		o.Mijenja = opetSeMijenja(tocke, o.Od)
	}
	if i := prvaOd(tocke, o.Od); i > 0 {
		k.Prije, k.ImaPrije = tocke[i-1].Cm, true
	}
	k.Oznaka = &o
	return k
}

// prvaOd je indeks prve točke u trenutku t ili poslije njega.
func prvaOd(tocke []Tocka, t time.Time) int {
	i, _ := slices.BinarySearchFunc(tocke, t, func(x Tocka, t time.Time) int { return x.Kad.Compare(t) })
	return i
}

// opetSeMijenja javlja ima li ZadnjihPodOznakom zadnjih točaka od trenutka
// od barem RazlicitihPodOznakom različitih vrijednosti.
func opetSeMijenja(tocke []Tocka, od time.Time) bool {
	pod := tocke[prvaOd(tocke, od):]
	if len(pod) > ZadnjihPodOznakom {
		pod = pod[len(pod)-ZadnjihPodOznakom:]
	}
	razlicite := map[float64]bool{}
	for _, t := range pod {
		razlicite[t.Cm] = true
	}
	return len(razlicite) >= RazlicitihPodOznakom
}
