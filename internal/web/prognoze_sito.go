package web

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Stranica Prognoze neka očitanja čita sama, mimo izdanja: srednjak dana
// letve kojoj dane daju susjedi (srednjaciDana) te jutro i mjerilo uzdužnog
// profila (jutarnje, mjerenoUnatrag). Ondje mora vrijediti isto što i u
// lancu: očitanje koje prognoza ne uzima kao mjerenje (lažni skok, kvar
// mjernog uređaja koji potvrđuje susjedna letva) nije mjerenje ni za njih.
// Inače uređaj koji se satima drži daleko od prave razine digne srednjak
// dana za metre, pa letva uz miran satni lanac pokaže porast koji nitko nije
// izračunao, a jutarnja crta profila dobije brijeg.

// SitoOcitanja kaže u kojim satima prognoza automatsko očitanje letve ne
// uzima kao mjerenje (prognoza.Sito).
type SitoOcitanja interface {
	Prosij(ctx context.Context, letva string, od, do time.Time) (prognoza.Prosijano, error)
}

// SitoIzvoza prosije zadana očitanja letve (prognoza.Sito.ProsijOcitanja).
// Izvoz izdanja njime gleda i očitanja koja su već u arhivi, a greška
// prepoznavanja kvarova mu se vraća. Za razliku od sita stranice čeka da se
// svojstva letve nauče, pa vidi i kvar koji prepoznavač tek treba naučiti.
type SitoIzvoza interface {
	ProsijOcitanja(ctx context.Context, letva string, rs []models.Reading) (prognoza.Prosijano, error)
}

// errSitoBezIzvoza: izvoz nema svoje sito, a stranica ima. Sito stranice ne
// čeka učenje letve, pa se ne zna koji su sati u kvaru.
var errSitoBezIzvoza = errors.New("izvoz nema svoje sito")

// SetSitoIzvoza daje izvozu izdanja sito (SitoIzvoza).
func (h *PrognozeHandler) SetSitoIzvoza(f func() SitoIzvoza) { h.sitoIzvoza = f }

// OkoSita je koliko prije i poslije traženog razdoblja sito gleda očitanja:
// pravila skoka i kvara mjere od razine prije i čekaju očitanje poslije
// (plato.PrijeKvara, plato.NajduljiPovratak). Dulje je od
// plato.NajkraceTrajanje, pa prepoznavač vidi i kvar koji je počeo prije
// traženog razdoblja i potraži mu početak.
const OkoSita = 24 * time.Hour

// ProzorSita je najkraće razdoblje koje sito pogleda odjednom. U njega stanu
// i jutro profila (od jučer u 4 h), i srednjak dana, i dva dana mjerila
// crteža, svako sa svojim OkoSita, pa letva za jedno otvaranje stranice
// prolazi kroz sito jednom.
const ProzorSita = 4 * 24 * time.Hour

// SitoVrijedi je koliko se odgovor sita pamti. Prepoznavanje kvara traje
// nekoliko milisekunda po letvi (uči letvu i gleda susjede), a stranica ga
// pita za svaku letvu profila triput, pri svakom otvaranju. Očitanje koje
// je stiglo poslije zapamćenog odgovora traži novi i prije isteka.
const SitoVrijedi = 5 * time.Minute

// prosijanoLetve je zapamćen odgovor sita za jednu letvu.
type prosijanoLetve struct {
	sito SitoOcitanja
	od   time.Time // od kada je sito gledalo
	kad  time.Time // kad je pitano
	p    prognoza.Prosijano
}

// zapamcenoSito pamti zadnji odgovor sita po letvi.
type zapamcenoSito struct {
	mu    sync.Mutex
	letve map[string]prosijanoLetve
}

// SetSito daje stranici sito očitanja; bez njega uzima sva očitanja, kao
// čvor bez provjere kvara.
func (h *PrognozeHandler) SetSito(f func() SitoOcitanja) { h.sito = f }

// mjerenja su očitanja letve od od do do koja prognoza uzima kao mjerenje:
// ručna koja smiju u račun (rucnoIzvanRacuna), a automatska bez sati koje je
// izbacilo sito. Kad se
// sito ne da pročitati, vraća grešku, pa letva ostaje bez vrijednosti:
// bolje ništa nego kvar prikazan kao voda.
func (h *PrognozeHandler) mjerenja(ctx context.Context, st models.Station, od, do time.Time) ([]models.Reading, error) {
	return h.prosijanaMjerenja(ctx, st, od, do, prognoza.Prosijano.Izbaceno)
}

// mjerenjaBezKvara su mjerenja (kao mjerenja) bez automatskih očitanja iz
// sati svakog kvara mjernog uređaja koji je sito prepoznalo, i onoga koji
// lanac uzima: kvar koji susjedna letva ne potvrđuje i uređaj na dnu
// mjerila. Za srednjak dana: kad mu zbog toga ne ostane dovoljno sati,
// dnevni dio polazi od lanca.
func (h *PrognozeHandler) mjerenjaBezKvara(ctx context.Context, st models.Station, od, do time.Time) ([]models.Reading, error) {
	return h.prosijanaMjerenja(ctx, st, od, do, func(p prognoza.Prosijano, t time.Time) bool {
		return p.Izbaceno(t) || p.UKvaru(t)
	})
}

// prosijanaMjerenja su očitanja letve od od do do bez ručnih koja ne smiju
// u račun i bez automatskih kojima sito kaže da ne valjaju (ne).
func (h *PrognozeHandler) prosijanaMjerenja(ctx context.Context, st models.Station, od, do time.Time,
	ne func(prognoza.Prosijano, time.Time) bool) ([]models.Reading, error) {
	rs, err := h.readings.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), From: od, To: do})
	rs = slices.DeleteFunc(rs, rucnoIzvanRacuna)
	if err != nil || h.sito == nil || st.Code == "" {
		return rs, err
	}
	sito := h.sito()
	if sito == nil {
		return rs, nil
	}
	p, err := h.prosijano(ctx, sito, st.Code, rs, od, do)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rs, func(rd models.Reading) bool {
		return rd.Source != models.ReadingSourceManual && ne(p, rd.MeasuredAt)
	}), nil
}

// rucnoIzvanRacuna javlja da ručno očitanje ne smije u račun prognoze:
// kvaliteta mu nije na popisu pouzdanih ili vodostaj ne prolazi
// models.RucnoZaRacun (procjena, granica letve, nepouzdano). Uz uređaj u
// istom satu takvo bi očitanje istisnulo mjerenje.
func rucnoIzvanRacuna(rd models.Reading) bool {
	if rd.Source != models.ReadingSourceManual {
		return false
	}
	return !models.KvalitetaRucnogPouzdana(rd.Quality) ||
		rd.LevelCm != nil && !models.RucnoZaRacun(rd.Quality, rd.VrstaBiljeske, float64(*rd.LevelCm))
}

// mjerenjaIzvoza su očitanja letve od od do do za mjere točnosti u izvozu:
// ručna koja smiju u račun (rucnoIzvanRacuna), a automatska bez sati koje
// sito izbacuje i bez sati u bilo kojem kvaru koji je prepoznalo. Sito gleda i OkoSita prije i poslije.
// Bez ikakvog sita uzima sva očitanja, kao čvor bez provjere kvara. Grešku
// vraća kad sito ne zna prosijati zadana očitanja, kad se kvar ne da
// provjeriti i kad izvoz nema svoje sito, a stranica ima (errSitoBezIzvoza).
func (h *PrognozeHandler) mjerenjaIzvoza(ctx context.Context, st models.Station, od, do time.Time) ([]models.Reading, error) {
	rs, err := h.readings.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), From: od.Add(-OkoSita), To: do.Add(OkoSita)})
	if err != nil {
		return nil, err
	}
	rs = slices.DeleteFunc(rs, rucnoIzvanRacuna)
	p, err := h.prosijanoZaIzvoz(ctx, st, rs)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rs, func(rd models.Reading) bool {
		if rd.MeasuredAt.Before(od) || rd.MeasuredAt.After(do) {
			return true
		}
		return p != nil && rd.Source != models.ReadingSourceManual && (p.Izbaceno(rd.MeasuredAt) || p.UKvaru(rd.MeasuredAt))
	}), nil
}

// prosijanoZaIzvoz je odgovor sita izvoza za očitanja rs; nil kad čvor ne
// provjerava kvar (nema ni sita stranice). Sito stranice se za izvoz ne
// uzima: dok svojstva letve nisu naučena, ne vidi automatski prepoznat kvar.
func (h *PrognozeHandler) prosijanoZaIzvoz(ctx context.Context, st models.Station, rs []models.Reading) (*prognoza.Prosijano, error) {
	if st.Code == "" {
		return nil, nil
	}
	var s SitoIzvoza
	if h.sitoIzvoza != nil {
		s = h.sitoIzvoza()
	}
	if s == nil {
		if h.sito != nil && h.sito() != nil {
			return nil, errSitoBezIzvoza
		}
		return nil, nil
	}
	p, err := s.ProsijOcitanja(ctx, st.Code, rs)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// prosijano vraća odgovor sita za očitanja rs letve, zapamćen ili nov.
// Zapamćeni vrijedi dok je svjež, seže dovoljno unatrag i dok je sito
// vidjelo svako očitanje iz rs.
func (h *PrognozeHandler) prosijano(ctx context.Context, sito SitoOcitanja, letva string,
	rs []models.Reading, od, do time.Time) (prognoza.Prosijano, error) {
	od = od.Add(-OkoSita)
	z := &h.prosijana
	z.mu.Lock()
	stari, ima := z.letve[letva]
	z.mu.Unlock()
	if ima && stari.sito == sito && time.Since(stari.kad) < SitoVrijedi && !stari.od.After(od) &&
		!slices.ContainsFunc(rs, func(rd models.Reading) bool {
			return rd.LevelCm != nil && !stari.p.Gledano(rd.MeasuredAt)
		}) {
		return stari.p, nil
	}
	if pocetak := do.Add(-ProzorSita); pocetak.Before(od) {
		od = pocetak
	}
	p, err := sito.Prosij(ctx, letva, od, do.Add(OkoSita))
	if err != nil {
		return prognoza.Prosijano{}, err
	}
	z.mu.Lock()
	if z.letve == nil {
		z.letve = map[string]prosijanoLetve{}
	}
	z.letve[letva] = prosijanoLetve{sito: sito, od: od, kad: time.Now(), p: p}
	z.mu.Unlock()
	return p, nil
}

// sitoKrajnosti daje krajnostima iz očitanja sito prognoze
// (service.SitoKrajnosti). Kandidat krajnosti gleda se u prozoru
// ProzorSita oko sebe, s OkoSita na oba kraja; kandidat koji pada u već
// prosijan prozor ne pita sito ponovno. Kad se sito ne da pročitati,
// očitanje ostaje: vrijednosti izvan općeg raspona krajnosti su već
// izostavile.
func sitoKrajnosti(sito func() SitoOcitanja) service.SitoKrajnosti {
	return func(ctx context.Context, letva string) func(time.Time) bool {
		s := sito()
		if s == nil {
			return func(time.Time) bool { return false }
		}
		type prozor struct {
			od, do time.Time
			p      prognoza.Prosijano
		}
		var prozori []prozor
		return func(kad time.Time) bool {
			for _, pr := range prozori {
				if !kad.Before(pr.od) && !kad.After(pr.do) {
					return pr.p.Izbaceno(kad)
				}
			}
			od, do := kad.Add(-ProzorSita/2), kad.Add(ProzorSita/2)
			p, err := s.Prosij(ctx, letva, od.Add(-OkoSita), do.Add(OkoSita))
			if err != nil {
				return false
			}
			prozori = append(prozori, prozor{od: od, do: do, p: p})
			return p.Izbaceno(kad)
		}
	}
}
