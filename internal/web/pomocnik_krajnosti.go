package web

// Sadašnji protok i krajnosti letve za alat get_station (plan „Alati
// Letvice po pitanjima”, PR 1): isti put kojim ih pokazuju stranica
// Očitanja (protokLetve) i kartica letve (krajnostiLetve). Uz najviši i
// najniži vodostaj ide samo protok izmjeren istog dana; rekordni vodostaj
// se ne preračunava krivuljom (Odluke 4. 12. 2026.).

import (
	"context"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
)

// KrajnostiPomocnika je izvor protoka i krajnosti letve (pomocnik.Krajnosti)
// nad stranicama letve ovog poslužitelja. Arhivu čita u trenutku poziva.
type KrajnostiPomocnika struct{ s *Server }

// KrajnostiPomocnika je izvor krajnosti letve ovog poslužitelja
func (s *Server) KrajnostiPomocnika() KrajnostiPomocnika { return KrajnostiPomocnika{s: s} }

// protokIzZapisa vraća protok upisan u očitanju s točnim podrijetlom:
// izmjerenim zove samo stvarno mjerenje, ostalima daje models.OpisProtoka.
func protokIzZapisa(rd models.Reading) *pomocnik.ProtokOcitanja {
	if protokJeIzmjeren(rd) {
		return &pomocnik.ProtokOcitanja{M3s: *rd.FlowM3s, Izmjeren: true}
	}
	return &pomocnik.ProtokOcitanja{M3s: *rd.FlowM3s, Opis: models.OpisProtoka(rd.FlowMethod, rd.FlowNote)}
}

// Protok je protok uz očitanje: iz očitanja (s podrijetlom kad nije izmjeren),
// inače procjena iz krivulje koja vrijedi na dan očitanja (kao stranica Očitanja)
func (p KrajnostiPomocnika) Protok(ctx context.Context, st models.Station, rd models.Reading) *pomocnik.ProtokOcitanja {
	if rd.FlowM3s != nil {
		return protokIzZapisa(rd)
	}
	h := p.s.stationsH
	if h == nil || rd.LevelCm == nil || st.Code == "" {
		return nil
	}
	a := h.arh()
	if a == nil {
		return nil
	}
	krivulje, _ := a.Krivulje(ctx, st.Code) // bez krivulje nema procjene, kao na stranici
	k := krivuljaZa(krivulje, rd.LocalTime())
	if k == nil {
		return nil
	}
	q, izvan, ok := k.ProtokProsiren(*rd.LevelCm)
	if !ok {
		return nil
	}
	return &pomocnik.ProtokOcitanja{M3s: q, Izvan: izvan}
}

// Krajnosti su najviši i najniži vodostaj izmjeren na letvi (kartica letve,
// bez preračuna sa susjedne letve), s protokom izmjerenim istog dana, i
// najveći i najmanji izmjereni protok iz arhive. Akumulacija i elektrana
// nemaju najniži vodostaj, kao na stranici.
func (p KrajnostiPomocnika) Krajnosti(ctx context.Context, st models.Station) pomocnik.KrajnostiLetve {
	h := p.s.stationsH
	if h == nil {
		return pomocnik.KrajnostiLetve{}
	}
	a := h.arh()
	var sazetak []models.SazetakVelicine
	if a != nil && st.Code != "" {
		sazetak, _ = a.SazetakZapamcen(ctx, st.Code) // bez arhive ostaju krajnosti iz očitanja
	}
	var out pomocnik.KrajnostiLetve
	krajnosti, izostavljeno := h.krajnostiLetve(ctx, st, sazetak)
	out.Najvisi, out.Najnizi = izmjereneKrajnosti(ctx, a, st.Code, krajnosti)
	out.Izostavljeno = izostavljeno
	out.NajveciQ, out.NajmanjiQ = krajnostiProtoka(sazetak)
	out.NizOd, out.NizDo = razdobljeNiza(sazetak, "vodostaj")
	out.ProtokOd, out.ProtokDo = razdobljeNiza(sazetak, "protok")
	out.PreracunVodostaja, out.PreracunProtoka = preracunNiza(sazetak, "vodostaj"), preracunNiza(sazetak, "protok")
	if jeAkumulacija(st) || strings.HasPrefix(st.Code, "he-") {
		bezNajnizeg(&out)
	}
	if h.readingService != nil && (out.Najvisi != nil || out.Najnizi != nil) {
		if kad, ima := h.readingService.PrvoOcitanje(ctx, st.ID.String()); ima {
			out.OcitanjaOd = kad.In(models.Zagreb).Format(time.DateOnly)
		}
	}
	return out
}

// bezNajnizeg miče najniži vodostaj, i preračunati: akumulacija i
// elektrana ga nemaju, kao na stranici
func bezNajnizeg(k *pomocnik.KrajnostiLetve) {
	k.Najnizi = nil
	if k.PreracunVodostaja != nil {
		k.PreracunVodostaja.Najnizi = nil
	}
}

// razdobljeNiza je prvi i zadnji dan izmjerenih vrijednosti dnevnog niza
// veličine u arhivi, bez preračuna, jer su i krajnosti uz njega izmjerene;
// prazno kad ih nema
func razdobljeNiza(sazetak []models.SazetakVelicine, velicina string) (od, do string) {
	for _, s := range sazetak {
		if s.Velicina == velicina {
			return s.MjerenOd, s.MjerenDo
		}
	}
	return "", ""
}

// preracunNiza je preračunati dio dnevnog niza veličine; nil kad ga nema
func preracunNiza(sazetak []models.SazetakVelicine, velicina string) *pomocnik.PreracunNiza {
	for _, s := range sazetak {
		if p := s.Preracun; s.Velicina == velicina && p != nil {
			return &pomocnik.PreracunNiza{Od: p.Od, Do: p.Do,
				Najvisi: &pomocnik.KrajnostPreracuna{Vrijednost: p.Max, Dan: p.MaxNa, Izvor: p.MaxIzvor},
				Najnizi: &pomocnik.KrajnostPreracuna{Vrijednost: p.Min, Dan: p.MinNa, Izvor: p.MinIzvor}}
		}
	}
	return nil
}

// izmjereneKrajnosti su najviši i najniži izmjereni vodostaj među
// krajnostima kartice letve, s protokom izmjerenim istog dana
func izmjereneKrajnosti(ctx context.Context, a *repository.ArhivaRepository, letva string,
	krajnosti []models.KrajnostIzNiza) (najvisi, najnizi *pomocnik.KrajnostVodostaja) {
	for _, k := range krajnosti {
		if !k.JeMjerena() {
			continue
		}
		v := &pomocnik.KrajnostVodostaja{Cm: k.LevelCm, Dan: k.OnDate, Izvor: k.Izvor, Odakle: k.Odakle,
			Q: protokDana(ctx, a, letva, k.OnDate)}
		switch {
		case k.Kind == models.ExtremeMax && (najvisi == nil || v.Cm > najvisi.Cm):
			najvisi = v
		case k.Kind != models.ExtremeMax && (najnizi == nil || v.Cm < najnizi.Cm):
			najnizi = v
		}
	}
	return najvisi, najnizi
}

// krajnostiProtoka su najveći i najmanji izmjereni protok iz sažetka arhive
func krajnostiProtoka(sazetak []models.SazetakVelicine) (najveci, najmanji *pomocnik.KrajnostProtoka) {
	for _, s := range sazetak {
		if s.Velicina != "protok" || !s.ImaMjerenih {
			continue
		}
		return &pomocnik.KrajnostProtoka{M3s: s.MaxMjeren, Dan: s.MaxMjerenNa, Izvor: s.MaxMjerenIzvor},
			&pomocnik.KrajnostProtoka{M3s: s.MinMjeren, Dan: s.MinMjerenNa, Izvor: s.MinMjerenIzvor}
	}
	return nil, nil
}

// protokDana je dnevni protok letve izmjeren toga dana (ne preračunat sa
// susjedne letve); nil kad ga niz nema
func protokDana(ctx context.Context, a *repository.ArhivaRepository, letva, dan string) *float64 {
	d, err := time.Parse("2006-01-02", dan)
	if a == nil || letva == "" || err != nil {
		return nil
	}
	vrijednosti, err := a.SpojRaspon(ctx, letva, "protok", "dnevni", d, d.Add(24*time.Hour-time.Second), 5, 0, "")
	if err != nil {
		return nil
	}
	for _, v := range vrijednosti {
		if (models.KrajnostIzNiza{Izvor: v.Izvor}).JeMjerena() {
			q := v.Vrijednost
			return &q
		}
	}
	return nil
}

// SrednjiProtok je višegodišnji srednji protok letve iz vlastitih dnevnih
// protoka arhive (pomocnik.SrednjiProtokLetve); bez arhive prazan
func (p KrajnostiPomocnika) SrednjiProtok(ctx context.Context, st models.Station) (models.SrednjiProtok, error) {
	h := p.s.stationsH
	if h == nil || st.Code == "" {
		return models.SrednjiProtok{}, nil
	}
	a := h.arh()
	if a == nil {
		return models.SrednjiProtok{}, nil
	}
	return a.SrednjiProtokZapamcen(ctx, st.Code)
}
