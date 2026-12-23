package javnivodostaji

// Rezerva za mađarske letve: kad vizugy.hu kasni ili ne odgovara, sati koji
// letvi nedostaju uzimaju se s DanubeHIS-a.

import (
	"context"
	"time"

	"gocop/internal/models"
)

const (
	// rokRezerveKruga je koliko rezerva smije trajati u jednom krugu, za sve
	// letve zajedno. DanubeHIS koji odgovara, ali sporo, ne broji se kao
	// izvor koji šuti, pa bi krug bez ovoga trajao i osam minuta.
	rokRezerveKruga = 2 * time.Minute
	// rokProtoka je koliko rezerva čeka stranicu protoka jedne letve. Protok
	// je dodatak uz vodostaj, pa se na njega čeka kratko i samo jednom.
	rokProtoka = 5 * time.Second
)

// rezervaKruga je koliko je rezerva u ovom krugu već čekala
type rezervaKruga struct {
	trajala      time.Duration
	protokIsteka int // koliko je puta stranica protoka premašila rokProtoka
}

// rezervaDanubeHIS vraća sate s DanubeHIS-a kasnije od zadnjeg očitanja s
// vizugy.hu, kad je ono starije od RezervaNakon (ili ga nema). Letva bez
// oznake na DanubeHIS-u ne dobiva ništa, a ni letva koja dođe na red kad je
// rezerva potrošila rokRezerveKruga.
func (u *Uvoznik) rezervaDanubeHIS(ctx context.Context, st *models.Station, zadnje time.Time, krug *rezervaKruga) []Redak {
	oznaka, ima := RezervaDanubeHIS[st.Code]
	if !ima || (!zadnje.IsZero() && time.Since(zadnje) <= RezervaNakon) {
		return nil
	}
	pocetak := time.Now()
	defer func() { krug.trajala += time.Since(pocetak) }()
	// istek ovog roka nije krivnja izvora, pa mu ga ocitanjaIzvora ne broji
	ctx, otkazi := context.WithTimeout(ctx, rokRezerveKruga-krug.trajala)
	defer otkazi()
	if ctx.Err() != nil {
		u.Zapisnik("javni vodostaji: %s: rezerva DanubeHIS: vrijeme za rezervu u ovom krugu je potrošeno, letva je preskočena", st.Name)
		return nil
	}
	redci, err := u.ocitanjaIzvora(ctx, rokRezerve, DanubeHIS{Client: u.Client, BezProtoka: true}, AdresaDanubeHIS(oznaka))
	if err != nil {
		u.Zapisnik("javni vodostaji: %s: rezerva DanubeHIS: %v", st.Name, err)
		return nil
	}
	var out []Redak
	for _, r := range redci {
		if r.Kad.After(zadnje) {
			out = append(out, r)
		}
	}
	if len(out) > 0 {
		u.protokRezerve(ctx, oznaka, out, krug)
	}
	return out
}

// protokRezerve dodaje protok uz sate rezerve. Kad stranica protoka u krugu
// SporIzvorNakon puta ne odgovori u roku, do kraja kruga se više ne čita.
func (u *Uvoznik) protokRezerve(ctx context.Context, oznaka string, redci []Redak, krug *rezervaKruga) {
	if krug.protokIsteka >= SporIzvorNakon {
		return
	}
	rok, otkazi := context.WithTimeout(ctx, rokProtoka)
	defer otkazi()
	uzOznakuIzvora(rok, PodrijetloDanubeHIS, func(c context.Context) {
		err := DanubeHIS{Client: u.Client}.dodajProtok(c, oznaka, redci)
		if err == nil || !isteklo(err) || ctx.Err() != nil {
			return
		}
		if krug.protokIsteka++; krug.protokIsteka == SporIzvorNakon {
			u.Zapisnik("javni vodostaji: stranica protoka na DanubeHIS-u ne odgovara; u ovom krugu se više ne čita")
		}
	})
}
