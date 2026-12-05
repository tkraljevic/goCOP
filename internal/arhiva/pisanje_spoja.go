package arhiva

import (
	"fmt"
	"log"
)

// pisacSpoja piše spojeni niz u oblik koji arhiva ima: u stari spoj s
// tekstom ili u spoj_s sa šiframa. Rječnik šifara vrijedi samo u jednoj
// transakciji: šifra upisana u poništenoj transakciji ne smije se pamtiti.
type pisacSpoja struct {
	db    Izvrsitelj
	oblik int
	r     *Rjecnik
}

// noviPisacSpoja pročita oblik arhive za pisanje u zadanoj vezi ili
// transakciji.
func noviPisacSpoja(db Izvrsitelj) (*pisacSpoja, error) {
	oblik, err := OblikSpoja(db)
	if err != nil {
		return nil, err
	}
	return &pisacSpoja{db: db, oblik: oblik, r: NoviRjecnik()}, nil
}

// pisacNakonBrisanja obriše spoj letve (za jednu veličinu, ili sve kad je
// prazna) i vrati pisača za novi spoj u istoj vezi ili transakciji.
func pisacNakonBrisanja(db Izvrsitelj, letva, velicina string) (*pisacSpoja, error) {
	p, err := noviPisacSpoja(db)
	if err != nil {
		return nil, err
	}
	return p, p.obrisi(letva, velicina)
}

// obrisi briše spoj letve, za jednu veličinu ili za sve kad je prazna.
func (p *pisacSpoja) obrisi(letva, velicina string) error {
	upit, args := `DELETE FROM spoj WHERE letva = ?`, []any{letva}
	if p.oblik == OblikSifre {
		upit = `DELETE FROM spoj_s WHERE niz IN (SELECT id FROM spoj_nizovi WHERE letva = ?`
		if velicina != "" {
			upit += ` AND velicina = ?`
		}
		upit += `)`
	} else if velicina != "" {
		upit += ` AND velicina = ?`
	}
	if velicina != "" {
		args = append(args, velicina)
	}
	if _, err := p.db.Exec(upit, args...); err != nil {
		return fmt.Errorf("brisanje spoja %s: %w", letva, err)
	}
	return nil
}

// upisi upiše jednu vrijednost spoja.
func (p *pisacSpoja) upisi(letva, velicina, korak string, kad int64, s spojena) error {
	if p.oblik != OblikSifre {
		_, err := p.db.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost)
			VALUES (?,?,?,?,?,?,?,?)`, letva, velicina, korak, kad, s.v, s.izvor, s.vrsta, s.tocnost)
		return err
	}
	niz, err := p.r.Niz(p.db, letva, velicina, korak)
	if err != nil {
		return err
	}
	izvor, err := p.r.Izvor(p.db, s.izvor, s.vrsta)
	if err != nil {
		return err
	}
	_, err = p.db.Exec(`INSERT INTO spoj_s (niz, vrijeme, vrijednost, izvor, tocnost) VALUES (?,?,?,?,?)`,
		niz, kad, s.v, izvor, s.tocnost)
	return err
}

// brojiUSpoju upiše sirotanima koliko njihovih vrijednosti ima u spoju.
// Brojka je samo za ispis: kad se ne da prebrojati, ostaje nula, a popis
// ide dalje, kao i dosad.
func brojiUSpoju(db Izvrsitelj, out []Sirotan) {
	oblik, err := OblikSpoja(db)
	if err != nil {
		log.Printf("arhiva: vrijednosti sirotana u spoju nisu prebrojane: %v", err)
		return
	}
	for i := range out {
		out[i].USpoju = uSpoju(db, oblik, out[i].Letva, out[i].Izvor, out[i].Velicina)
	}
}

// uSpoju broji vrijednosti niza letve, izvora i veličine u spoju, za ispis
// gradnje; greška daje nulu, kao i dosad.
func uSpoju(db Izvrsitelj, oblik int, letva, izvor, velicina string) int {
	upit := `SELECT count(*) FROM spoj WHERE letva=? AND izvor=? AND velicina=?`
	if oblik == OblikSifre {
		upit = `SELECT count(*) FROM spoj_s s
			JOIN spoj_nizovi n ON n.id = s.niz JOIN spoj_izvori i ON i.id = s.izvor
			WHERE n.letva=? AND i.izvor=? AND n.velicina=?`
	}
	var n int
	if err := db.QueryRow(upit, letva, izvor, velicina).Scan(&n); err != nil {
		return 0 // ispis ide dalje i bez brojke
	}
	return n
}
