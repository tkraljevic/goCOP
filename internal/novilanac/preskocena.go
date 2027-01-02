package novilanac

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"gocop/internal/models"
)

// Izdanja kojih u probi nema. Uz svako se pamti zašto, da se u usporedbi sa starom
// prognozom vidi je li računu nešto smetalo ili program nije radio.

const shemaPreskocenih = `
CREATE TABLE IF NOT EXISTS preskocena (
	izdano  INTEGER PRIMARY KEY, -- sat izdanja od 1. 1. 1970.
	kad     INTEGER NOT NULL,    -- sekunda zapisa
	razlog  TEXT NOT NULL
);
`

const (
	razlogUgasen   = "program je ugašen usred računa"
	razlogZauzet   = "prošli račun još nije bio gotov"
	razlogRok      = "račun nije završio na vrijeme"
	razlogNepoznat = "razlog nije zapisan, vidi dnevnik programa"
)

// Kad se razlog zapisuje. Spremljeno izdanje svoj zapis obriše.
const (
	// prije računa, da ostane i kad program stane usred njega
	prijeRacuna = `INSERT OR REPLACE INTO preskocena (kad, razlog, izdano) VALUES (?, ?, ?)`
	// poslije računa koji nije uspio
	poslijeRacuna = `UPDATE preskocena SET kad = ?, razlog = ? WHERE izdano = ?`
	// umjesto računa; zapis računa koji je u tijeku za isti sat ostaje
	umjestoRacuna = `INSERT OR IGNORE INTO preskocena (kad, razlog, izdano) VALUES (?, ?, ?)`
)

func zapisiRazlog(ctx context.Context, db *sql.DB, kada string, sat int64, razlog string) error {
	if _, err := db.ExecContext(ctx, kada, time.Now().Unix(), razlog, sat); err != nil {
		return fmt.Errorf("zapis preskočenog izdanja: %w", err)
	}
	return nil
}

// Skupina su sati izdanja s istim razlogom ili istom napomenom.
type Skupina struct {
	Opis string
	Sati []int64
}

// Propusti su izdanja kojih nema i napomene uz ona kojih ima.
type Propusti struct {
	BezNove  []Skupina // izdala ih je samo stara prognoza
	BezObje  []int64   // sati u kojima nije izdana ni stara
	Napomene []Skupina // uz izdanja nove prognoze
}

// citajPropuste pregleda izdanja od prvog do zadnjeg sata, a ne prije nego što je
// proba prvi put pokrenuta. Bez baze starih prognoza poznata su samo izdanja uz
// koja je razlog zapisan.
func citajPropuste(ctx context.Context, proba, prognoze *sql.DB, od, do int64) (Propusti, error) {
	var p Propusti
	nova, err := citajSate(ctx, proba, `SELECT izdano FROM izdanja WHERE izdano >= ? AND izdano < ? ORDER BY izdano`, od, do)
	if err != nil {
		return p, err
	}
	if p.Napomene, err = citajSkupine(ctx, proba, `SELECT izdano, napomena FROM izdanja WHERE napomena <> '' AND izdano >= ? AND izdano < ? ORDER BY izdano`, od, do); err != nil {
		return p, err
	}
	if p.BezNove, err = citajSkupine(ctx, proba, `SELECT izdano, razlog FROM preskocena
		WHERE izdano >= ? AND izdano < ? AND izdano NOT IN (SELECT izdano FROM izdanja) ORDER BY izdano`, od, do); err != nil || prognoze == nil {
		return p, err
	}
	prvo, err := citajSate(ctx, proba, `SELECT izdano FROM izdanja UNION SELECT izdano FROM preskocena ORDER BY izdano LIMIT 1`)
	if err != nil || len(prvo) == 0 {
		return p, err
	}
	stara, err := citajSate(ctx, prognoze, `SELECT DISTINCT izdano FROM izdanja WHERE izdano >= ? AND izdano < ? ORDER BY izdano`, max(od, prvo[0]), do)
	if err != nil {
		return p, err
	}
	p.usporedi(stara, nova)
	return p, nil
}

// usporedi doda izdanja koja ima samo stara prognoza, a razlog im nije zapisan, i
// sate između prvog i zadnjeg izdanja u kojima nije izdana ni stara.
func (p *Propusti) usporedi(stara, nova []int64) {
	poznato := slices.Clone(nova)
	for _, s := range p.BezNove {
		poznato = append(poznato, s.Sati...)
	}
	slices.Sort(poznato)
	var bezZapisa []int64
	for i, sat := range stara {
		if _, ima := slices.BinarySearch(poznato, sat); !ima {
			bezZapisa = append(bezZapisa, sat)
		}
		for h := stara[max(0, i-1)] + 1; h < sat; h++ {
			p.BezObje = append(p.BezObje, h)
		}
	}
	if len(bezZapisa) > 0 {
		p.BezNove = append(p.BezNove, Skupina{razlogNepoznat, bezZapisa})
	}
}

func citajSkupine(ctx context.Context, db *sql.DB, upit string, arg ...any) ([]Skupina, error) {
	var o []Skupina
	err := citaj(ctx, db, func(r *sql.Rows) error {
		var sat int64
		var opis string
		if err := r.Scan(&sat, &opis); err != nil {
			return err
		}
		i := slices.IndexFunc(o, func(s Skupina) bool { return s.Opis == opis })
		if i < 0 {
			i, o = len(o), append(o, Skupina{Opis: opis})
		}
		o[i].Sati = append(o[i].Sati, sat)
		return nil
	}, upit, arg...)
	return o, err
}

// Tekst su redci za dnevnik programa i naredbu.
func (p Propusti) Tekst() []string {
	n := 0
	for _, s := range p.BezNove {
		n += len(s.Sati)
	}
	o := []string{"preskočenih izdanja nove prognoze nema"}
	if n > 0 {
		o[0] = fmt.Sprintf("preskočenih izdanja nove prognoze: %d", n)
	}
	for _, s := range p.BezNove {
		o = append(o, fmt.Sprintf("preskočeno %s: %s", opisSati(s.Sati), s.Opis))
	}
	if len(p.BezObje) > 0 {
		o = append(o, fmt.Sprintf("bez ijedne prognoze %s: program nije radio ili nije bilo novih očitanja", opisSati(p.BezObje)))
	}
	for _, s := range p.Napomene {
		o = append(o, fmt.Sprintf("napomena uz %s: %s", opisSati(s.Sati), s.Opis))
	}
	return o
}

// opisSati kaže koliko je sati i koji su prvi i zadnji.
func opisSati(sati []int64) string {
	koliko := fmt.Sprintf("%d %s", len(sati), models.UzBrojHR(len(sati), "sat", "sata", "sati"))
	if len(sati) == 1 {
		return fmt.Sprintf("%s (%s)", koliko, naseVrijeme(sati[0]))
	}
	return fmt.Sprintf("%s (od %s do %s)", koliko, naseVrijeme(sati[0]), naseVrijeme(sati[len(sati)-1]))
}
