package repository

import (
	"context"
	"fmt"
	"sort"
	"time"

	"gocop/internal/arhiva"
)

// JavnaVrijednost je jedan trenutak javnog izvora u arhivi: vodostaj, protok
// i temperatura stoje u zasebnim nizovima, a ovdje su zajedno, kao u
// očitanju. Ispravljeno je vodostaj ispravljen po ručnom očitanju, samo u
// satima u kojima je ispravak vrijedio (arhiva.NastavakIspravljeno).
type JavnaVrijednost struct {
	Kad                           time.Time
	Vodostaj, Protok, Temperatura *float64
	Ispravljeno                   *float64
}

// JavneVrijednosti vraća vrijednosti jednog izvora letve u [od, do), po
// vremenu. Čita izvorne nizove (ocitanja), ne spoj: spoj bira između izvora,
// a ovdje treba baš ono što je taj izvor rekao, uz ispravljeni vodostaj.
func (r *ArhivaRepository) JavneVrijednosti(ctx context.Context, letva, izvor string, od, do time.Time) ([]JavnaVrijednost, error) {
	if r == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT o.vrijeme, n.velicina, n.izvor <> ?, o.vrijednost
		FROM nizovi n JOIN ocitanja o ON o.niz = n.id
		WHERE n.letva = ? AND n.izvor IN (?, ?) AND n.velicina IN ('vodostaj', 'protok', 'temperatura')
			AND o.vrijeme >= ? AND o.vrijeme < ?`,
		izvor, letva, izvor, arhiva.Ispravljeni(izvor), od.Unix(), do.Unix())
	if err != nil {
		return nil, fmt.Errorf("javne vrijednosti iz arhive: %w", err)
	}
	defer rows.Close()
	poTrenutku := map[int64]*JavnaVrijednost{}
	for rows.Next() {
		var kad int64
		var velicina string
		var ispravljeno bool
		var v float64
		if err := rows.Scan(&kad, &velicina, &ispravljeno, &v); err != nil {
			return nil, err
		}
		if ispravljeno {
			velicina = "ispravljeno"
		}
		upisiJavnu(poTrenutku, kad, velicina, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return poredaneJavne(poTrenutku), nil
}

// upisiJavnu stavlja vrijednost jedne veličine uz trenutak kojem pripada.
func upisiJavnu(poTrenutku map[int64]*JavnaVrijednost, kad int64, velicina string, v float64) {
	jv := poTrenutku[kad]
	if jv == nil {
		jv = &JavnaVrijednost{Kad: time.Unix(kad, 0).UTC()}
		poTrenutku[kad] = jv
	}
	switch velicina {
	case "vodostaj":
		jv.Vodostaj = &v
	case "protok":
		jv.Protok = &v
	case "ispravljeno":
		jv.Ispravljeno = &v
	default:
		jv.Temperatura = &v
	}
}

// poredaneJavne su vrijednosti po vremenu, od najstarije.
func poredaneJavne(poTrenutku map[int64]*JavnaVrijednost) []JavnaVrijednost {
	out := make([]JavnaVrijednost, 0, len(poTrenutku))
	for _, jv := range poTrenutku {
		out = append(out, *jv)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kad.Before(out[j].Kad) })
	return out
}

// SatiKvara su trenuci u [od, do) u kojima je vodostaj izvora letve odvojen
// u niz kvarova (arhiva.Kvarni): takav sat arhiva drži, ali ga popis
// očitanja iz arhive ne pokazuje.
func (r *ArhivaRepository) SatiKvara(ctx context.Context, letva, izvor string, od, do time.Time) (map[int64]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT o.vrijeme FROM nizovi n JOIN ocitanja o ON o.niz = n.id
		WHERE n.letva = ? AND n.izvor = ? AND n.velicina = 'vodostaj' AND o.vrijeme >= ? AND o.vrijeme < ?`,
		letva, arhiva.Kvarni(izvor), od.Unix(), do.Unix())
	if err != nil {
		return nil, fmt.Errorf("sati kvara iz arhive: %w", err)
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var kad int64
		if err := rows.Scan(&kad); err != nil {
			return nil, err
		}
		out[kad] = true
	}
	return out, rows.Err()
}
