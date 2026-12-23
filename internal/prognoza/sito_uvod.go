package prognoza

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"math"
	"slices"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/skok"
)

// uvodSkoka je koliko prije traženog razdoblja Skokovi čita očitanja: skok
// se mjeri od zadnje dobre razine, a ona je prije prvog traženog sata.
const uvodSkoka = 48 * time.Hour

// SArhivom daje situ arhivu ovog računala i stazu njezine datoteke. Iz nje
// Skokovi uzme zadnju dobru razinu kad je u bazi čvora više nema: stara
// javna očitanja baza zaboravi, jer ih arhiva drži. Vraća isto sito.
func (s *Sito) SArhivom(arhiva *sql.DB, put string) *Sito {
	s.arhiva, s.arhivaPut = arhiva, put
	return s
}

// satiSUvodom su očitanja letve od od do do, po satima, i ona prije njih po
// kojima se zna zadnja dobra razina (skok.UvodDovoljan). Dok uređaj radi, za
// to je dosta uvodSkoka. Kad je šutio ili bio u kvaru dulje, čitaju se sva
// ranija očitanja letve, a kad razine nema ni u njima, dopuni je arhiva.
func (s *Sito) satiSUvodom(ctx context.Context, letva string, od, do time.Time, mjere plato.MjereSkoka) (map[int64]sirovoOcitanje, error) {
	var sati map[int64]sirovoOcitanje
	for _, pocetak := range []time.Time{od.Add(-uvodSkoka), time.Unix(0, 0)} {
		var err error
		sati, err = s.o.citajSate(ctx, letva, pocetak.UTC(), do.UTC())
		if err != nil || uvodDovoljan(letva, sati, od, mjere) {
			return sati, err
		}
	}
	return sati, s.dopuniRazinom(ctx, letva, sati)
}

// uvodDovoljan javlja zna li se iz očitanja prije trenutka od zadnja dobra
// razina letve.
func uvodDovoljan(letva string, sati map[int64]sirovoOcitanje, od time.Time, mjere plato.MjereSkoka) bool {
	_, tocke := tockeSirovih(sati, models.JeLetvaAkumulacijeHEP(letva))
	return skok.UvodDovoljan(tocke, od, mjere.Prag, mjere.Granica.Najvise())
}

// dopuniRazinom doda satima letve zadnji satni vodostaj iz arhive prije
// prvog od njih. Arhiva ga je već prihvatila, pa je stalan kao ručno
// očitanje: sam se ne provjerava, nego se od njega mjeri. Bez arhive, ili kad
// ona ranijeg vodostaja nema, sati ostaju kakvi jesu.
func (s *Sito) dopuniRazinom(ctx context.Context, letva string, sati map[int64]sirovoOcitanje) error {
	if s.arhiva == nil || arhivaNema(s.arhivaPut) {
		return nil
	}
	prvi := slices.Min(slices.Collect(maps.Keys(sati))) // sati nisu prazni: bez očitanja je uvod dovoljan
	var kad int64
	var cm float64
	err := s.arhiva.QueryRowContext(ctx, `SELECT vrijeme, vrijednost FROM spoj
		WHERE letva = ? AND velicina = 'vodostaj' AND korak = 'satni' AND vrijeme <= ? ORDER BY vrijeme DESC LIMIT 1`,
		letva, (prvi-1)*3600).Scan(&kad, &cm)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil {
		sati[satOcitanja(kad)] = sirovoOcitanje{rucno: true, cm: sql.NullInt64{Int64: int64(math.Round(cm)), Valid: true}}
	}
	return err
}
