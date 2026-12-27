package web

// Skupine letava za compare_forecasts bez letve (proba Letvice uzivo12):
// parovi s dviju obala i letve s prenesenom prognozom iz paketa prognoze,
// uz letve za koje uz izdanje stiže tuđa prognoza. Ručnog popisa nema.

import (
	"context"
	"fmt"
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
	s := slaganjeSkupina{gdje: map[string]int{}}
	for _, p := range parovi {
		if imaTudu[p[0]] || imaTudu[p[1]] {
			s.dodaj(skupinaKodova{p[0], p[1]})
		}
	}
	for _, l := range tudeRedom {
		if !s.ima(l) && len(prenesene[l]) == 0 {
			s.dodaj(skupinaKodova{l})
		}
	}
	for _, l := range tudeRedom {
		if !s.ima(l) && len(prenesene[l]) > 0 {
			s.uzIzvor(l, prenesene[l])
		}
	}
	return s.out
}

// slaganjeSkupina pamti složene skupine i u kojoj je skupini koja letva
type slaganjeSkupina struct {
	out  []skupinaKodova
	gdje map[string]int
}

func (s *slaganjeSkupina) ima(l string) bool { _, ok := s.gdje[l]; return ok }

func (s *slaganjeSkupina) dodaj(k skupinaKodova) {
	for _, l := range k {
		s.gdje[l] = len(s.out)
	}
	s.out = append(s.out, k)
}

// uzIzvor stavlja prenesenu letvu u skupinu prvog izvora koji je u nekoj
// skupini, a bez njega u njezinu vlastitu
func (s *slaganjeSkupina) uzIzvor(l string, izvori []string) {
	i := slices.IndexFunc(izvori, s.ima)
	if i < 0 {
		s.dodaj(skupinaKodova{l})
		return
	}
	g := s.gdje[izvori[i]]
	s.out[g] = append(s.out[g], l)
	s.gdje[l] = g
}

// tudeZaSkupine skuplja letve koje imaju tuđu prognozu uz zadano izdanje.
// Grešku čitanja vraća: bez toga bi izgledalo da tuđe prognoze nema.
func tudeZaSkupine(pin *CitacPrognoza, izdano time.Time) (map[string]bool, error) {
	imaTudu := map[string]bool{}
	for _, t := range tudiIzvori {
		m, err := pin.Tude(t.izvor, izdano)
		if err != nil {
			return nil, fmt.Errorf("tuđe prognoze (%s): %w", t.oznaka, err)
		}
		for l := range m {
			imaTudu[l] = true
		}
	}
	return imaTudu, nil
}

// Skupine su skupine letava s tuđim prognozama uz izdanje sata izdano
func (p PrognozePomocnika) Skupine(ctx context.Context, izdano time.Time) ([]pomocnik.SkupinaTudih, error) {
	c := p.s.Prognoze()
	if c == nil || p.s.prognozeH == nil {
		return nil, errBezBazePrognoza
	}
	imaTudu, err := tudeZaSkupine(c.Na(izdano.Unix()/3600), izdano)
	if err != nil {
		return nil, err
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
	return h.razlikaObalaOd(ctx, postaje, letva, druga, izdano.Add(-time.Duration(prognoza.ObalaSati+1)*time.Hour), izdano)
}

// razlikaObalaOd je razlikaObala na mjerenjima od od do do
func (h *PrognozeHandler) razlikaObalaOd(ctx context.Context, postaje map[string]models.Station, letva, druga string,
	od, do time.Time) pomocnik.RazlikaObale {
	a, b := h.satiVodostaja(ctx, postaje, letva, od, do), h.satiVodostaja(ctx, postaje, druga, od, do)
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
