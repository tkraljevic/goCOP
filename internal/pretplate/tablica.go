package pretplate

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
)

// Tablica su pretplate ovog računala: pravila u tablici subscriptions,
// a sektor područja iz ustroja (areas). Razmjeni ih daje program
// (peers.Service.PostaviPretplate), a stranica Pretplate kroz njih upisuje
// i briše pravila.
type Tablica struct {
	db         *sql.DB
	naPromjenu func()
}

// NovaTablica daje pretplate nad bazom računala. naPromjenu se zove nakon
// svakog upisa i brisanja pravila (i kad ne uspiju), da razmjena zaboravi
// što je odbila od drugih; nil kad to nikoga ne zanima.
func NovaTablica(db *sql.DB, naPromjenu func()) *Tablica {
	return &Tablica{db: db, naPromjenu: naPromjenu}
}

func (t *Tablica) promijenjeno() {
	if t.naPromjenu != nil {
		t.naPromjenu()
	}
}

// ListSubscriptions vraća pravila ovog računala
func (t *Tablica) ListSubscriptions(ctx context.Context) ([]Subscription, error) {
	rows, err := t.db.QueryContext(ctx, `SELECT id, kind, sector_id, area_id, year_from, year_to, razina, drzi_dana FROM subscriptions ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Subscription
	for rows.Next() {
		var r Subscription
		if err := rows.Scan(&r.ID, &r.Kind, &r.SectorID, &r.AreaID, &r.YearFrom, &r.YearTo, &r.Razina, &r.DrziDana); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddSubscription upisuje pravilo; sljedeća razmjena donosi što mu pripada.
// Promjenu javlja i kad pravilo nije upisano.
func (t *Tablica) AddSubscription(ctx context.Context, r Subscription) (Subscription, error) {
	defer t.promijenjeno()
	r, err := Svedi(r)
	if err != nil {
		return r, err
	}
	if err = t.provjeriDvostruko(ctx, r); err != nil {
		return r, err
	}
	res, err := t.db.ExecContext(ctx, `INSERT INTO subscriptions (kind, sector_id, area_id, year_from, year_to, razina, drzi_dana) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.Kind, r.SectorID, r.AreaID, r.YearFrom, r.YearTo, r.Razina, r.DrziDana)
	if err != nil {
		return r, fmt.Errorf("upis pretplate: %w", err)
	}
	id, _ := res.LastInsertId() // SQLite broj retka daje uvijek, a pravilo je već upisano
	r.ID = int(id)
	return r, nil
}

// provjeriDvostruko odbija pravilo koje se u svemu poklapa s postojećim
func (t *Tablica) provjeriDvostruko(ctx context.Context, r Subscription) error {
	var n int
	err := t.db.QueryRowContext(ctx, `SELECT count(*) FROM subscriptions WHERE kind = ? AND sector_id = ? AND area_id = ?
		AND year_from = ? AND year_to = ? AND razina = ? AND drzi_dana = ?`,
		r.Kind, r.SectorID, r.AreaID, r.YearFrom, r.YearTo, r.Razina, r.DrziDana).Scan(&n)
	switch {
	case err != nil:
		return fmt.Errorf("upis pretplate: %w", err)
	case n > 0:
		return ErrIstoPravilo
	}
	return nil
}

// RemoveSubscription briše pravilo; podaci ostaju dok ih korisnik ne
// obriše. Promjenu javlja i kad brisanje ne uspije.
func (t *Tablica) RemoveSubscription(ctx context.Context, id int) error {
	defer t.promijenjeno()
	_, err := t.db.ExecContext(ctx, `DELETE FROM subscriptions WHERE id = ?`, id)
	return err
}

// ---------- ono što razmjena pita (peers.Pretplate) ----------

// Pravila su pravila ovog računala za granicu razmjene; nil kad ih nema
func (t *Tablica) Pravila(ctx context.Context) (json.RawMessage, error) {
	rules, err := t.ListSubscriptions(ctx)
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	return json.Marshal(rules)
}

// procitaj pročita pravila iz granice u goCOP-ove pretplate
func procitaj(pravila json.RawMessage) (Wants, error) {
	var w Wants
	if len(pravila) == 0 {
		return w, nil
	}
	err := json.Unmarshal(pravila, &w.Rules)
	return w, err
}

// Prati javlja pokrivaju li pravila kanal; greška znači da se pravila ili
// sektori područja ne daju pročitati
func (t *Tablica) Prati(ctx context.Context, pravila json.RawMessage) (func(string) bool, error) {
	w, err := procitaj(pravila)
	if err != nil {
		return nil, err
	}
	sectorOf, err := t.sektoriZa(ctx, w)
	if err != nil {
		return nil, err
	}
	return func(kanal string) bool { return w.Match(kanal, sectorOf) }, nil
}

// ZeliSadrzaj javlja dohvaća li računalo s tim pravilima sadržaj te vrste
func (t *Tablica) ZeliSadrzaj(ctx context.Context, pravila json.RawMessage) (func(kanal, vrsta string) bool, error) {
	w, err := procitaj(pravila)
	if err != nil {
		return nil, err
	}
	sectorOf, err := t.sektoriZa(ctx, w)
	if err != nil {
		return nil, err
	}
	return func(kanal, vrsta string) bool { return w.ZeliSadrzaj(kanal, vrsta, sectorOf) }, nil
}

// DrziDana daje rok držanja sadržaja za kanal i najkraći rok među
// pravilima (0: bez roka)
func (t *Tablica) DrziDana(ctx context.Context, pravila json.RawMessage) (func(string) int, int, error) {
	w, err := procitaj(pravila)
	if err != nil {
		return nil, 0, err
	}
	najkraci := 0
	for _, r := range w.Rules {
		if r.DrziDana > 0 && (najkraci == 0 || r.DrziDana < najkraci) {
			najkraci = r.DrziDana
		}
	}
	sectorOf, err := t.sektoriZa(ctx, w)
	if err != nil {
		return nil, 0, err
	}
	return func(kanal string) int { return w.DrziDanaZa(kanal, sectorOf) }, najkraci, nil
}

// sektoriZa vraća sektor područja iz ustroja, pročitan odjednom za jednu
// razmjenu. Ustroj se čita samo kad neko pravilo vrijedi za cijeli sektor.
// Kad se ne da pročitati do kraja, vraća grešku: s nepoznatim sektorima
// pravilo ne bi pokrivalo ništa, pa bi se činilo da se kanal ne prati.
func (t *Tablica) sektoriZa(ctx context.Context, w Wants) (func(int) string, error) {
	sektori := map[int]string{}
	daj := func(areaID int) string { return sektori[areaID] }
	if !slices.ContainsFunc(w.Rules, func(r Subscription) bool { return r.SectorID != "" }) {
		return daj, nil
	}
	rows, err := t.db.QueryContext(ctx, `SELECT id, sector_id FROM areas`)
	if err != nil {
		return nil, fmt.Errorf("sektori područja: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var sektor string
		if err := rows.Scan(&id, &sektor); err != nil {
			return nil, fmt.Errorf("sektori područja: %w", err)
		}
		sektori[id] = sektor
	}
	return daj, rows.Err()
}
