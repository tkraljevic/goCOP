package arhiva

// Oblik spojenog niza u arhivi (plan optimizacije diska, korak 5).
//
// Stari oblik drži letvu, veličinu, korak, izvor i vrstu kao tekst u svakom
// retku tablice spoj. Novi oblik drži ih u dva mala rječnika, a redak spoja
// samo njihove brojčane šifre, pa je spoj oko tri puta manji. Arhiva u novom
// obliku nastaje presložavanjem u novu datoteku. Pisači spoja gledaju oznaku
// oblika (pisacSpoja). Čitači ostaju isti: u novom obliku spoj je pogled koji
// šifre vraća u tekst (mjereno na klonu arhive, 4. 12. 2026., najviše +9 %).

import (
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
);
-- Čitači spoja rade kao i sa starom tablicom. Brzinu drži jedinstveni ključ
-- (letva, velicina, korak) u spoj_nizovi: bez njega upit čita cijeli spoj_s.
CREATE VIEW IF NOT EXISTS spoj AS
	SELECT n.letva, n.velicina, n.korak, s.vrijeme, s.vrijednost, i.izvor, i.vrsta, s.tocnost
	FROM spoj_s s
	JOIN spoj_nizovi n ON n.id = s.niz
	JOIN spoj_izvori i ON i.id = s.izvor;`

// OblikSpoja javlja u kojem je obliku spoj ove arhive. Arhiva bez oznake
// oblika je u starom obliku.
func OblikSpoja(db Izvrsitelj) (int, error) {
	var ima int
	if err := db.QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'oblik'`).Scan(&ima); err != nil {
		return 0, fmt.Errorf("oblik spoja: %w", err)
	}
	if ima == 0 {
		return OblikStari, nil
	}
	var oblik int
	err := db.QueryRow(`SELECT spoj FROM oblik`).Scan(&oblik)
	if errors.Is(err, sql.ErrNoRows) {
		return OblikStari, nil
	}
	if err != nil {
		return 0, fmt.Errorf("oblik spoja: %w", err)
	}
	return oblik, nil
}

// ErrStariSpoj: oblik šifara ne postavlja se na arhivu kojoj stari spoj
// drži vrijednosti, jer bi pogled sakrio tablicu, a vrijednosti ostale
// nedostupne.
var ErrStariSpoj = errors.New("arhiva ima stari spoj s vrijednostima; oblik šifara postavlja se samo u novoj datoteci")

// PostaviOblikSifara postavi tablice novog oblika, pogled spoj i oznaku da je
// spoj u šiframa. Zove se samo na novoj datoteci arhive, prije gradnje spoja;
// prazna stara tablica spoj (iz sheme gradnje) zamijeni se pogledom.
func PostaviOblikSifara(db Izvrsitelj) error {
	if err := makniPrazanSpoj(db); err != nil {
		return fmt.Errorf("oblik šifara: %w", err)
	}
	for _, upit := range []string{shemaSifara, `DELETE FROM oblik`} {
		if _, err := db.Exec(upit); err != nil {
			return fmt.Errorf("oblik šifara: %w", err)
		}
	}
	if _, err := db.Exec(`INSERT INTO oblik (spoj) VALUES (?)`, OblikSifre); err != nil {
		return fmt.Errorf("oblik šifara: %w", err)
	}
	return nil
}

// makniPrazanSpoj obriše staru tablicu spoj ako je prazna, da pogled može
// zauzeti njezino ime. Tablicu s vrijednostima ne dira i javi ErrStariSpoj.
func makniPrazanSpoj(db Izvrsitelj) error {
	var tablica int
	if err := db.QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'spoj'`).Scan(&tablica); err != nil || tablica == 0 {
		return err
	}
	var ima int
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM spoj)`).Scan(&ima); err != nil {
		return err
	}
	if ima != 0 {
		return ErrStariSpoj
	}
	_, err := db.Exec(`DROP TABLE spoj`)
	return err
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
func (r *Rjecnik) Niz(db Izvrsitelj, letva, velicina, korak string) (int64, error) {
	k := kljucSpoja{letva, velicina, korak}
	if id, ok := r.nizovi[k]; ok {
		return id, nil
	}
	id, err := sifra(db, `spoj_nizovi`, `letva = ? AND velicina = ? AND korak = ?`,
		`(letva, velicina, korak) VALUES (?, ?, ?)`, letva, velicina, korak)
	if err != nil {
		return 0, fmt.Errorf("šifra niza %s %s %s: %w", letva, velicina, korak, err)
	}
	r.nizovi[k] = id
	return id, nil
}

// Izvor je šifra izvora i vrste vrijednosti.
func (r *Rjecnik) Izvor(db Izvrsitelj, izvor, vrsta string) (int64, error) {
	k := kljucIzvoraSpoja{izvor, vrsta}
	if id, ok := r.izvori[k]; ok {
		return id, nil
	}
	id, err := sifra(db, `spoj_izvori`, `izvor = ? AND vrsta = ?`,
		`(izvor, vrsta) VALUES (?, ?)`, izvor, vrsta)
	if err != nil {
		return 0, fmt.Errorf("šifra izvora %s %s: %w", izvor, vrsta, err)
	}
	r.izvori[k] = id
	return id, nil
}

// sifra upiše ključ ako ga još nema i vrati njegovu šifru. Tablica i
// stupci su stalni tekst iz ovog paketa, ne ulaz. Radi i na vezi i u
// transakciji (Izvrsitelj).
func sifra(db Izvrsitelj, tablica, uvjet, upis string, args ...any) (int64, error) {
	if _, err := db.Exec(`INSERT OR IGNORE INTO `+tablica+` `+upis, args...); err != nil {
		return 0, err
	}
	var id int64
	err := db.QueryRow(`SELECT id FROM `+tablica+` WHERE `+uvjet, args...).Scan(&id)
	return id, err
}
