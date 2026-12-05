package arhiva

import (
	"database/sql"
	"errors"
	"fmt"
)

// parSpoja je letva i veličina spojenog niza.
type parSpoja struct{ letva, velicina string }

// obrisiSpojBezNiza briše spoj veličina koje više nemaju nijedan niz, za
// letvu samo ili za sve letve. Spajanje slaže samo veličine koje imaju niz,
// pa bi spoj veličine kojoj je maknut jedini niz (MakniNiz) inače ostao u
// arhivi i dalje se pokazivao. Svaka veličina briše se kroz omotac, kao i
// spajanje; bez njega u zatečenoj transakciji.
func obrisiSpojBezNiza(q Izvrsitelj, samo string, sNizom []parSpoja, omotac func(func(Izvrsitelj) error) error) error {
	uSpoju, err := paroviSpoja(q, samo)
	if err != nil {
		return err
	}
	imaNiz := make(map[parSpoja]bool, len(sNizom))
	for _, p := range sNizom {
		imaNiz[p] = true
	}
	for _, p := range uSpoju {
		if imaNiz[p] {
			continue
		}
		posao := func(izv Izvrsitelj) error {
			_, err := pisacNakonBrisanja(izv, p.letva, p.velicina)
			return err
		}
		if omotac != nil {
			err = omotac(posao)
		} else {
			err = posao(q)
		}
		if err != nil {
			return fmt.Errorf("%s/%s bez niza: %w", p.letva, p.velicina, err)
		}
	}
	return nil
}

// paroviNizova su letve i veličine koje imaju barem jedan niz, za letvu
// samo ili za sve. Samo njih spajanje slaže.
func paroviNizova(q Izvrsitelj, samo string) ([]parSpoja, error) {
	upit := `SELECT DISTINCT letva, velicina FROM nizovi`
	var args []any
	if samo != "" {
		upit += ` WHERE letva = ?`
		args = append(args, samo)
	}
	rows, err := q.Query(upit, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []parSpoja
	for rows.Next() {
		var p parSpoja
		if err := rows.Scan(&p.letva, &p.velicina); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// paroviSpoja su letve i veličine koje imaju vrijednosti u spoju, za letvu
// samo ili za sve. Stari spoj ima više od sto milijuna redaka, pa se parovi
// ne traže čitanjem cijele tablice, nego skokom po ključu: svaki upit nađe
// prvi sljedeći par.
func paroviSpoja(q Izvrsitelj, samo string) ([]parSpoja, error) {
	oblik, err := OblikSpoja(q)
	if err != nil {
		return nil, err
	}
	if oblik == OblikSifre {
		return paroviSifara(q, samo)
	}
	upit := `SELECT letva, velicina FROM spoj WHERE (letva, velicina) > (?, ?) ORDER BY letva, velicina LIMIT 1`
	if samo != "" {
		upit = `SELECT letva, velicina FROM spoj WHERE letva = ? AND velicina > ? ORDER BY velicina LIMIT 1`
	}
	var out []parSpoja
	p := parSpoja{letva: samo}
	for {
		err := q.QueryRow(upit, p.letva, p.velicina).Scan(&p.letva, &p.velicina)
		if errors.Is(err, sql.ErrNoRows) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("letve i veličine u spoju: %w", err)
		}
		out = append(out, p)
	}
}

// paroviSifara su parovi spoja u šiframa: iz rječnika nizova spoja, samo oni
// koji još imaju vrijednosti.
func paroviSifara(q Izvrsitelj, samo string) ([]parSpoja, error) {
	upit := `SELECT DISTINCT letva, velicina FROM spoj_nizovi n WHERE EXISTS (SELECT 1 FROM spoj_s s WHERE s.niz = n.id)`
	var args []any
	if samo != "" {
		upit += ` AND letva = ?`
		args = append(args, samo)
	}
	rows, err := q.Query(upit, args...)
	if err != nil {
		return nil, fmt.Errorf("letve i veličine u spoju: %w", err)
	}
	defer rows.Close()
	var out []parSpoja
	for rows.Next() {
		var p parSpoja
		if err := rows.Scan(&p.letva, &p.velicina); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
