package arhiva

// Oblik spojenog niza u arhivi (plan optimizacije diska, korak 5).
//
// Stari oblik drži letvu, veličinu, korak, izvor i vrstu kao tekst u svakom
// retku tablice spoj. Novi oblik drži ih u dva mala rječnika, a redak spoja
// samo njihove brojčane šifre, pa je spoj oko tri puta manji. Arhiva u novom
// obliku nastaje presložavanjem u novu datoteku; dok sva računala ne prijeđu,
// čitači i pisači spoja gledaju oznaku oblika i rade s oba.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Oznake oblika spoja.
const (
	OblikStari = 1 // spoj s tekstom u svakom retku
	OblikSifre = 2 // spoj_s sa šiframa iz spoj_nizovi i spoj_izvori
)

// shemaSifara su tablice novog oblika spoja. Postavlja se samo u novu
// datoteku arhive; stara datoteka ih nema, pa nema ni oznake oblika.
const shemaSifara = `
CREATE TABLE IF NOT EXISTS spoj_nizovi (
	id       INTEGER PRIMARY KEY,
	letva    TEXT NOT NULL,
	velicina TEXT NOT NULL,
	korak    TEXT NOT NULL,   -- satni | dnevni
	UNIQUE (letva, velicina, korak)
);
CREATE TABLE IF NOT EXISTS spoj_izvori (
	id    INTEGER PRIMARY KEY,
	izvor TEXT NOT NULL,
	vrsta TEXT NOT NULL,      -- trenutna | srednjak | jutarnji
	UNIQUE (izvor, vrsta)
);
CREATE TABLE IF NOT EXISTS spoj_s (
	niz        INTEGER NOT NULL,   -- spoj_nizovi.id
	vrijeme    INTEGER NOT NULL,
	vrijednost REAL NOT NULL,
	izvor      INTEGER NOT NULL,   -- spoj_izvori.id
	tocnost    REAL NOT NULL,
	PRIMARY KEY (niz, vrijeme)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS oblik (
	spoj INTEGER NOT NULL
);`

// upitnik je ono što imaju i veza i transakcija.
type upitnik interface {
	ExecContext(ctx context.Context, upit string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, upit string, args ...any) *sql.Row
}

// OblikSpoja javlja u kojem je obliku spoj ove arhive. Arhiva bez oznake
// oblika je u starom obliku.
func OblikSpoja(ctx context.Context, db upitnik) (int, error) {
	var ima int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'oblik'`).Scan(&ima); err != nil {
		return 0, fmt.Errorf("oblik spoja: %w", err)
	}
	if ima == 0 {
		return OblikStari, nil
	}
	var oblik int
	err := db.QueryRowContext(ctx, `SELECT spoj FROM oblik`).Scan(&oblik)
	if errors.Is(err, sql.ErrNoRows) {
		return OblikStari, nil
	}
	if err != nil {
		return 0, fmt.Errorf("oblik spoja: %w", err)
	}
	return oblik, nil
}

// PostaviOblikSifara postavi tablice novog oblika i oznaku da je spoj u
// šiframa. Zove se samo na novoj datoteci arhive, prije gradnje spoja.
func PostaviOblikSifara(ctx context.Context, db upitnik) error {
	for _, upit := range []string{shemaSifara, `DELETE FROM oblik`} {
		if _, err := db.ExecContext(ctx, upit); err != nil {
			return fmt.Errorf("oblik šifara: %w", err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO oblik (spoj) VALUES (?)`, OblikSifre); err != nil {
		return fmt.Errorf("oblik šifara: %w", err)
	}
	return nil
}

// kljucSpoja i kljucIzvoraSpoja su ono što šifra zamjenjuje.
type kljucSpoja struct{ letva, velicina, korak string }
type kljucIzvoraSpoja struct{ izvor, vrsta string }

// Rjecnik daje šifre niza i izvora spoja: postojeću iz arhive ili novu,
// koju odmah upiše. Šifre pamti, pa se baza pita jednom po nizu i izvoru.
// Nije za istodobnu upotrebu iz više gorutina.
type Rjecnik struct {
	nizovi map[kljucSpoja]int64
	izvori map[kljucIzvoraSpoja]int64
}

// NoviRjecnik je prazan rječnik; šifre puni iz arhive kad zatrebaju.
func NoviRjecnik() *Rjecnik {
	return &Rjecnik{nizovi: map[kljucSpoja]int64{}, izvori: map[kljucIzvoraSpoja]int64{}}
}

// Niz je šifra niza letve, veličine i koraka.
func (r *Rjecnik) Niz(ctx context.Context, db upitnik, letva, velicina, korak string) (int64, error) {
	k := kljucSpoja{letva, velicina, korak}
	if id, ok := r.nizovi[k]; ok {
		return id, nil
	}
	id, err := sifra(ctx, db, `spoj_nizovi`, `letva = ? AND velicina = ? AND korak = ?`,
		`(letva, velicina, korak) VALUES (?, ?, ?)`, letva, velicina, korak)
	if err != nil {
		return 0, fmt.Errorf("šifra niza %s %s %s: %w", letva, velicina, korak, err)
	}
	r.nizovi[k] = id
	return id, nil
}

// Izvor je šifra izvora i vrste vrijednosti.
func (r *Rjecnik) Izvor(ctx context.Context, db upitnik, izvor, vrsta string) (int64, error) {
	k := kljucIzvoraSpoja{izvor, vrsta}
	if id, ok := r.izvori[k]; ok {
		return id, nil
	}
	id, err := sifra(ctx, db, `spoj_izvori`, `izvor = ? AND vrsta = ?`,
		`(izvor, vrsta) VALUES (?, ?)`, izvor, vrsta)
	if err != nil {
		return 0, fmt.Errorf("šifra izvora %s %s: %w", izvor, vrsta, err)
	}
	r.izvori[k] = id
	return id, nil
}

// sifra upiše ključ ako ga još nema i vrati njegovu šifru. Tablica i
// stupci su stalni tekst iz ovog paketa, ne ulaz.
func sifra(ctx context.Context, db upitnik, tablica, uvjet, upis string, args ...any) (int64, error) {
	if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO `+tablica+` `+upis, args...); err != nil {
		return 0, err
	}
	var id int64
	err := db.QueryRowContext(ctx, `SELECT id FROM `+tablica+` WHERE `+uvjet, args...).Scan(&id)
	return id, err
}
