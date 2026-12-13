package web

// Skupine letava za compare_forecasts bez letve (proba Letvice uzivo12):
// parovi s dviju obala i letve s prenesenom prognozom iz paketa prognoze,
// uz letve za koje uz izdanje stiže tuđa prognoza. Ručnog popisa nema.

import (
	"context"
	"slices"
	"time"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/prognoza"
)

// skupinaKodova su šifre letava jedne skupine, redom
type skupinaKodova []string

// slaziSkupine slaže skupine: par s dviju obala kad bar jedna strana ima
// tuđu prognozu, zatim letve s tuđom prognozom koje nisu u paru. Letva s
// prenesenom prognozom ide u skupinu prve letve s koje se prenosi, a bez
// nje u svoju.
func slaziSkupine(imaTudu map[string]bool, parovi [][2]string, prenesene map[string][]string, tudeRedom []string) []skupinaKodova {
	var out []skupinaKodova
	gdje := map[string]int{}
	dodaj := func(s skupinaKodova) {
		for _, l := range s {
			gdje[l] = len(out)
		}
		out = append(out, s)
	}
	for _, p := range parovi {
		if imaTudu[p[0]] || imaTudu[p[1]] {
			dodaj(skupinaKodova{p[0], p[1]})
		}
	}
	for _, l := range tudeRedom {
		if _, ima := gdje[l]; ima || len(prenesene[l]) > 0 {
			continue
		}
		dodaj(skupinaKodova{l})
	}
	for _, l := range tudeRedom {
		izvori := prenesene[l]
		if _, ima := gdje[l]; ima || len(izvori) == 0 {
			continue
		}
		i := slices.IndexFunc(izvori, func(iz string) bool { _, ima := gdje[iz]; return ima })
		if i < 0 {
			dodaj(skupinaKodova{l})
			continue
		}
		g := gdje[izvori[i]]
		out[g] = append(out[g], l)
		gdje[l] = g
	}
	return out
}

// Skupine su skupine letava s tuđim prognozama uz izdanje sata izdano
func (p PrognozePomocnika) Skupine(ctx context.Context, izdano time.Time) ([]pomocnik.SkupinaTudih, error) {
	c := p.s.Prognoze()
	if c == nil || p.s.prognozeH == nil {
		return nil, errBezBazePrognoza
	}
	pin := c.Na(izdano.Unix() / 3600)
	imaTudu := map[string]bool{}
	for _, t := range tudiIzvori {
		for l := range pin.Tude(t.izvor, izdano) {
			imaTudu[l] = true
		}
	}
	h := p.s.prognozeH
	postaje := h.postaje(ctx)
	prenesene := map[string][]string{}
	for _, pl := range prognoza.PreneseneLetve {
		prenesene[pl.Letva] = pl.Izvori
	}
	var redom []string
	for l := range imaTudu {
		if _, ima := postaje[l]; ima {
			redom = append(redom, l)
		}
	}
	slices.Sort(redom)
	var out []pomocnik.SkupinaTudih
	for _, s := range slaziSkupine(imaTudu, prognoza.ParoviObala, prenesene, redom) {
		out = append(out, h.skupinaTudih(ctx, s, postaje, prenesene, izdano))
	}
	return out, nil
}

// skupinaTudih je skupina šifara s imenima, prijenosom i razlikom obala
func (h *PrognozeHandler) skupinaTudih(ctx context.Context, s skupinaKodova, postaje map[string]models.Station,
	prenesene map[string][]string, izdano time.Time) pomocnik.SkupinaTudih {
	var out pomocnik.SkupinaTudih
	for _, l := range s {
		x := pomocnik.LetvaSkupine{Letva: l}
		for _, iz := range prenesene[l] {
			x.PrenesenoS = append(x.PrenesenoS, imeLetve(postaje, iz))
		}
		if druga, ima := prognoza.DrugaObala(l); ima && slices.Contains(s, druga) {
			x.DrugaObala, x.ImeDruge = druga, imeLetve(postaje, druga)
			x.NaDrugu = h.razlikaObala(ctx, postaje, druga, l, izdano)
		}
		out.Letve = append(out.Letve, x)
	}
	return out
}

// razlikaObala je letva − druga istim računom kao popuna s druge obale
// (prognoza.RazlikaNaSatima), na mjerenjima do sata izdanja
func (h *PrognozeHandler) razlikaObala(ctx context.Context, postaje map[string]models.Station, letva, druga string,
	izdano time.Time) pomocnik.RazlikaObale {
	od := izdano.Add(-time.Duration(prognoza.ObalaSati+1) * time.Hour)
	a, b := h.satiVodostaja(ctx, postaje, letva, od, izdano), h.satiVodostaja(ctx, postaje, druga, od, izdano)
	r := prognoza.RazlikaNaSatima(a, b)
	out := pomocnik.RazlikaObale{Cm: int(r.Pomak), Sati: r.Sati, Rasap: r.Rasap, Ima: r.Ima}
	if r.Ima {
		out.Od, out.Do = time.Unix(r.Od*3600, 0), time.Unix(r.Do*3600, 0)
	}
	return out
}

// satiVodostaja su izmjereni vodostaji letve po satu; prazno bez mjerenja
func (h *PrognozeHandler) satiVodostaja(ctx context.Context, postaje map[string]models.Station, letva string, od, do time.Time) map[int64]float64 {
	st, ima := postaje[letva]
	if !ima || h.readings == nil {
		return nil
	}
	rs, err := h.mjerenja(ctx, st, od, do)
	if err != nil {
		return nil
	}
	o := make([]prognoza.VodostajUSatu, 0, len(rs))
	for _, r := range rs {
		if r.LevelCm != nil {
			o = append(o, prognoza.VodostajUSatu{Kad: r.MeasuredAt, Cm: int64(*r.LevelCm)})
		}
	}
	return prognoza.SatiVodostaja(o)
}
