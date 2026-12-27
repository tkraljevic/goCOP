package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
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
// prepoznavanja kvarova mu se vraća, kao i situ stranice. Za razliku od sita
// stranice čeka da se svojstva letve nauče, pa vidi i kvar koji
// prepoznavač tek treba naučiti.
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
// pita za svaku letvu profila triput, pri svakom otvaranju. Novi odgovor
// prije isteka traži očitanje iz sata koji sito još nije vidjelo, i
// promjena ručnih oznaka kvara ili čekanja ručnog očitanja (StanjeSita).
// Ostalo što sito gleda smije kasniti: gornja granica letve do 15 minuta,
// stanje susjedne letve do 5.
const SitoVrijedi = 5 * time.Minute

// prosijanoLetve je zapamćen odgovor sita za jednu letvu.
type prosijanoLetve struct {
	sito SitoOcitanja
	od   time.Time // od kada je sito gledalo
	kad  time.Time // kad je pitano
	// stanje su ručne oznake kvara i čekanje ručnog očitanja letve u
	// trenutku pitanja (StanjeSita)
	stanje string
	p      prognoza.Prosijano
}

// StanjeSita opisuje ono što sito letve uzima osim očitanja: ručne oznake
// kvara i čekanje ručnog očitanja. Zapamćen odgovor sita vrijedi samo dok
// je opis isti, pa oznaka stavljena ovdje ili stigla razmjenom, zatvorena
// ili obrisana, i ručno očitanje koje završi čekanje traže novi odgovor.
// Opis se čita jednom po letvi za cijeli zahtjev (uzStanjeSita); gornja
// granica letve i susjedi u njemu nisu, pa kasne kako piše uz SitoVrijedi.
type StanjeSita func(ctx context.Context, letva string) (string, error)

// SetStanjeSita daje stranici opis onoga što sito uzima osim očitanja;
// bez njega zapamćen odgovor vrijedi do isteka (SitoVrijedi).
func (h *PrognozeHandler) SetStanjeSita(f StanjeSita) { h.stanjeSita = f }

// stanjeOznaka je StanjeSita iz ručnih oznaka kvara letve i čekanja ručnog
// očitanja. Vrijeme izmjene oznake je u opisu, pa ga mijenja i oznaka koja
// je razmjenom stigla izmijenjena (kao plato.otisakOznaka). Bez
// repozitorija oznaka opisuje samo čekanje.
func stanjeOznaka(oznake func() *repository.KvarUredjajaRepository,
	ceka func(ctx context.Context, letva string, sada time.Time) (models.CekanjeRucnog, error)) StanjeSita {
	return func(ctx context.Context, letva string) (string, error) {
		var b strings.Builder
		if repo := oznake(); repo != nil {
			oz, err := repo.ZaLetvu(ctx, letva)
			if err != nil {
				return "", err
			}
			for _, o := range oz {
				fmt.Fprintf(&b, "%s %d %d %d;", o.ID, o.Od.Unix(), krajOznakeZaSito(o), o.UpdatedAt.UnixNano())
			}
		}
		c, err := ceka(ctx, letva, time.Now())
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "čeka %d %v", c.Od.Unix(), c.Stanje)
		return b.String(), nil
	}
}

// krajOznakeZaSito je kraj oznake u sekundama, a -1 dok je otvorena.
func krajOznakeZaSito(o models.KvarUredjaja) int64 {
	if o.Do == nil {
		return -1
	}
	return o.Do.Unix()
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
// ručna koja ulaze kakva jesu (rucnoZaRacun), a automatska bez sati koje je
// izbacilo sito. Kad se sito ne da pročitati, vraća grešku, pa letva ostaje
// bez vrijednosti: bolje ništa nego kvar prikazan kao voda.
func (h *PrognozeHandler) mjerenja(ctx context.Context, st models.Station, od, do time.Time) ([]models.Reading, error) {
	return h.prosijanaMjerenja(ctx, st, od, do, prognoza.Prosijano.Izbaceno)
}

// mjerenjaBezKvara su mjerenja (kao mjerenja) bez automatskih očitanja iz
// sati svakog kvara mjernog uređaja koji je sito prepoznalo, i onoga koji
// lanac uzima: kvar koji susjedna letva ne potvrđuje i uređaj na dnu
// mjerila. Za srednjak dana: kad mu zbog toga ne ostane dovoljno sati,
// dnevni dio polazi od lanca.
func (h *PrognozeHandler) mjerenjaBezKvara(ctx context.Context, st models.Station, od, do time.Time) ([]models.Reading, error) {
	return h.prosijanaMjerenja(ctx, st, od, do, izbacenoIliUKvaru)
}

// prosijanaMjerenja su očitanja letve od od do do bez ručnih koja ne ulaze
// kakva jesu i bez automatskih kojima sito kaže da ne valjaju (ne). Stranica
// iz mjerenja uzima samo vodostaj, pa joj ručni protok bez vodostaja ne
// treba. Iz sata koji je sito uzelo kao ručni miču se i automatska
// (prosijano). Inače u satu s ručnim očitanjem ostaju sva očitanja: jutro
// profila ima svoje pravilo za ručno, a „sada” bira jedno (sadaLetve).
func (h *PrognozeHandler) prosijanaMjerenja(ctx context.Context, st models.Station, od, do time.Time,
	ne func(prognoza.Prosijano, time.Time) bool) ([]models.Reading, error) {
	rs, p, err := h.ocitanjaISito(ctx, st, od, do)
	return prosijano(rs, p, ne), err
}

// prosijano su očitanja rs bez automatskih kojima sito p kaže da ne valjaju
// (ne) i bez automatskih iz sata koji je sito uzelo kao ručni: o njima sito
// ne kaže ništa, pa bi i uređaj iz kvara prošao kao mjerenje. Taj sat
// pripada ručnom, kao u „sada”. Bez sita sva.
func prosijano(rs []models.Reading, p *prognoza.Prosijano, ne func(prognoza.Prosijano, time.Time) bool) []models.Reading {
	if p == nil {
		return rs
	}
	return bezAutomatskih(rs, func(t time.Time) bool { return p.Rucni(t) || ne(*p, t) })
}

// izbacenoIliUKvaru javlja je li sito sat trenutka t izbacilo ili ga vidi u
// kvaru mjernog uređaja.
func izbacenoIliUKvaru(p prognoza.Prosijano, t time.Time) bool { return p.Izbaceno(t) || p.UKvaru(t) }

// ocitanjaISito su očitanja letve od od do do bez ručnih koja ne ulaze
// kakva jesu, i sud sita o njima. Bez sita, ili kad se očitanja ne daju
// pročitati ili prosijati, sud je nil; uz grešku sita nema ni očitanja.
func (h *PrognozeHandler) ocitanjaISito(ctx context.Context, st models.Station, od, do time.Time) ([]models.Reading, *prognoza.Prosijano, error) {
	rs, p, _, err := h.ocitanjaISitoIProcjena(ctx, st, od, do)
	return rs, p, err
}

// ocitanjaISitoIProcjena je ocitanjaISito koje uz to javlja postoji li u
// prozoru ručna procjena vodostaja koju rucnoZaRacun izbacuje.
func (h *PrognozeHandler) ocitanjaISitoIProcjena(ctx context.Context, st models.Station, od, do time.Time) ([]models.Reading, *prognoza.Prosijano, bool, error) {
	sirova, err := h.readings.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), From: od, To: do})
	procjena := imaRucnuProcjenu(sirova)
	rs, _ := rucnoZaRacun(sirova)
	if err != nil || h.sito == nil || st.Code == "" {
		return rs, nil, procjena, err
	}
	sito := h.sito()
	if sito == nil {
		return rs, nil, procjena, nil
	}
	p, err := h.prosijano(ctx, sito, st, rs, od, do)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			log.Printf("prognoze: sito letve %s se ne da pročitati: %v", st.Code, err)
		}
		return nil, nil, false, err
	}
	return rs, &p, procjena, nil
}

// imaRucnuProcjenu javlja postoji li u očitanjima ručna procjena vodostaja
// koju prognoza namjerno ne uzima (models.BiljeskaProcjena).
func imaRucnuProcjenu(rs []models.Reading) bool {
	return slices.ContainsFunc(rs, func(rd models.Reading) bool {
		return rd.Source == models.ReadingSourceManual && rd.LevelCm != nil && rd.VrstaBiljeske == models.BiljeskaProcjena
	})
}

// bezAutomatskih miče automatska očitanja za koja ne kaže da ne valjaju;
// ručna ostaju, jer ih sito ne dira.
func bezAutomatskih(rs []models.Reading, ne func(time.Time) bool) []models.Reading {
	return slices.DeleteFunc(rs, func(rd models.Reading) bool {
		return rd.Source != models.ReadingSourceManual && ne(rd.MeasuredAt)
	})
}

// prednostUSatuSRucnim ostavlja u svakom satu u kojem je ručno očitanje
// samo jedno, ono s prednošću, kao lanac. Ručno ima prednost kad je bliže
// punom satu (jednako daleko: ranije), kad je sito p sat vodilo kao ručni,
// kad je automatsko u kvaru, izbačeno ili čeka ručno očitanje, i kad se
// automatsko od ručnog razlikuje više od models.NajveciIspravak (kvar koji
// program još nije prepoznao). Inače prednost ima automatsko: lanac polazi
// od njega, pa ga i „sada” pokazuje, s protokom. U istom trenutku sito i
// lanac uzimaju očitanje koje je prije upisano, pa automatsko tada ima
// prednost samo kad ga je sito gledalo. Sito o automatskom iz sata koji je
// vodilo kao ručni ne kaže ništa, pa bi bez ovoga i automatsko iz kvara
// prošlo kao mjerenje. Sati bez ručnog ostaju kakvi jesu.
func prednostUSatuSRucnim(rs []models.Reading, p *prognoza.Prosijano) []models.Reading {
	prednost := prednostPoSatu(rs, p)
	var out []models.Reading
	for i, rd := range rs {
		if j, sRucnim := prednost[satOcitanjaWeb(rd.MeasuredAt)]; !sRucnim || j == i {
			out = append(out, rd)
		}
	}
	return out
}

// prednostPoSatu je za svaki sat s ručnim očitanjem redni broj očitanja s
// prednošću. Ručno je uvijek kandidat, pa ga svaki takav sat ima.
func prednostPoSatu(rs []models.Reading, p *prognoza.Prosijano) map[int64]int {
	rucni := rucniPoSatu(rs)
	prednost := map[int64]int{}
	for i, rd := range rs {
		sat := satOcitanjaWeb(rd.MeasuredAt)
		if cm, ima := rucni[sat]; !ima || !kandidatPrednosti(rd, p, cm) {
			continue
		}
		if j, ima := prednost[sat]; !ima || imaPrednost(rd, rs[j], sat) {
			prednost[sat] = i
		}
	}
	return prednost
}

// rucniPoSatu su vodostaji ručnih očitanja po satu očitanja.
func rucniPoSatu(rs []models.Reading) map[int64][]int {
	out := map[int64][]int{}
	for _, rd := range rs {
		if rd.Source == models.ReadingSourceManual && rd.LevelCm != nil {
			sat := satOcitanjaWeb(rd.MeasuredAt)
			out[sat] = append(out[sat], *rd.LevelCm)
		}
	}
	return out
}

// kandidatPrednosti javlja smije li očitanje rd imati prednost u svom satu,
// u kojem su ručna očitanja rucni. Ručno s vodostajem uvijek smije.
// Automatsko smije kad ima vodostaj, nije predaleko od ručnog
// (predalekoOdRucnog) i sito p ga je gledalo, a nije ga izbacilo ni vidi u
// kvaru.
func kandidatPrednosti(rd models.Reading, p *prognoza.Prosijano, rucni []int) bool {
	switch {
	case rd.LevelCm == nil:
		return false
	case rd.Source == models.ReadingSourceManual:
		return true
	case predalekoOdRucnog(rd, rucni):
		return false
	}
	return p == nil || !p.Rucni(rd.MeasuredAt) && !p.Izbaceno(rd.MeasuredAt) && !p.UKvaru(rd.MeasuredAt)
}

// predalekoOdRucnog javlja razlikuje li se automatsko očitanje rd od svih
// ručnih iz svog sata (rucni) više od models.NajveciIspravak. Uređaj je
// tada vjerojatno u kvaru koji program još nije prepoznao: kvar se
// prepoznaje tek kad traje 12 sati, a čekanje ručnog vidi tek očitanje
// uređaja poslije ručnog. Kad se slaže barem s jednim ručnim, krivo je
// vjerojatnije ono drugo ručno. Bez ručnih nije predaleko.
func predalekoOdRucnog(rd models.Reading, rucni []int) bool {
	return rd.Source != models.ReadingSourceManual && rd.LevelCm != nil && len(rucni) > 0 &&
		!slices.ContainsFunc(rucni, func(cm int) bool { return max(*rd.LevelCm-cm, cm-*rd.LevelCm) <= models.NajveciIspravak })
}

// imaPrednost javlja ima li u satu sat očitanje a prednost pred b: bliže je
// punom satu, a jednako daleko ranije, kao u lancu. U istom trenutku
// prednost ima automatsko: kandidat je samo kad ga je sito gledalo, a sito
// i lanac od dva očitanja u istom trenutku uzimaju prije upisano.
func imaPrednost(a, b models.Reading, sat int64) bool {
	da, db := odPunogSata(a.MeasuredAt, sat), odPunogSata(b.MeasuredAt, sat)
	switch {
	case da != db:
		return da < db
	case a.MeasuredAt.Equal(b.MeasuredAt):
		return a.Source != models.ReadingSourceManual && b.Source == models.ReadingSourceManual
	}
	return a.MeasuredAt.Before(b.MeasuredAt)
}

// odPunogSata je koliko je trenutak t daleko od punog sata sat.
func odPunogSata(t time.Time, sat int64) time.Duration {
	d := t.Sub(time.Unix(sat*3600, 0))
	if d < 0 {
		return -d
	}
	return d
}

// satOcitanjaWeb je puni sat najbliži trenutku t, kao sat očitanja u lancu.
func satOcitanjaWeb(t time.Time) int64 { return int64(math.Round(float64(t.Unix()) / 3600)) }

// rucnoZaRacun razdvoji očitanja po pravilu za ručno, kao lanac
// (prognoza.ocistiRucno). U ostaju su automatska i ručna koja ulaze kakva
// jesu (models.RucnoUlazi). U samoProtok su, bez vodostaja, ručna kojima
// vodostaj ne smije u račun (procjena, granica letve, nepouzdano), a
// izmjereni protok smije. Ručno nepouzdane kvalitete i protok izračunat iz
// odbačenog vodostaja ne ostaju nigdje.
func rucnoZaRacun(rs []models.Reading) (ostaju, samoProtok []models.Reading) {
	for _, rd := range rs {
		switch {
		case rd.Source != models.ReadingSourceManual || models.RucnoUlazi(rd.Quality, rd.VrstaBiljeske, rd.LevelCm):
			ostaju = append(ostaju, rd)
		case models.KvalitetaRucnogPouzdana(rd.Quality) && rd.FlowM3s != nil &&
			!models.ProtokIzNaseKrivulje(rd.FlowMethod, rd.FlowNote):
			rd.LevelCm = nil
			samoProtok = append(samoProtok, rd)
		}
	}
	return ostaju, samoProtok
}

// mjerenjaIzvoza su očitanja letve od od do do za mjere točnosti u izvozu,
// razdvojena kao u rucnoZaRacun: automatska bez sati koje sito izbacuje i
// bez sati u bilo kojem kvaru koji je prepoznalo, ručna koja ulaze kakva
// jesu, a u samoProtok ručni protok bez vodostaja. Sito gleda i OkoSita
// prije i poslije, a dobiva sva očitanja, jer ručno čita samo
// (prognoza.Sito.ProsijOcitanja). Bez ikakvog sita uzima sva očitanja, kao
// čvor bez provjere kvara. Grešku vraća kad sito ne zna prosijati zadana
// očitanja, kad se kvar ne da provjeriti i kad izvoz nema svoje sito, a
// stranica ima (errSitoBezIzvoza).
func (h *PrognozeHandler) mjerenjaIzvoza(ctx context.Context, st models.Station, od, do time.Time) (rs, samoProtok []models.Reading, err error) {
	rs, samoProtok, _, err = h.mjerenjaIzvozaSIzbacenima(ctx, st, od, do)
	return rs, samoProtok, err
}

// mjerenjaIzvozaSIzbacenima su mjerenjaIzvoza i uz njih automatska
// očitanja od od do do koja je sito izbacilo ili vidi u kvaru.
func (h *PrognozeHandler) mjerenjaIzvozaSIzbacenima(ctx context.Context, st models.Station, od, do time.Time) (rs, samoProtok, izbaceni []models.Reading, err error) {
	rs, samoProtok, izbaceni, _, err = h.mjerenjaIzvozaSaSitom(ctx, st, od, do)
	return rs, samoProtok, izbaceni, err
}

// mjerenjaIzvozaSaSitom su mjerenjaIzvozaSIzbacenima i sud sita izvoza o
// njima (nil bez sita).
func (h *PrognozeHandler) mjerenjaIzvozaSaSitom(ctx context.Context, st models.Station, od, do time.Time) (rs, samoProtok, izbaceni []models.Reading, p *prognoza.Prosijano, err error) {
	sva, err := h.readings.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), From: od.Add(-OkoSita), To: do.Add(OkoSita)})
	if err != nil {
		return nil, nil, nil, nil, err
	}
	// List daje od dva očitanja iz istog trenutka prvo kasnije upisano, a
	// sito uzima prije upisano; izmjereno po satu (poSatu) uzima prvo s
	// popisa, pa u istom trenutku ide prvo prije upisano
	slices.SortStableFunc(sva, istiTrenutakRedomUpisa)
	p, err = h.prosijanoZaIzvoz(ctx, st, sva)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	rs, samoProtok = rucnoZaRacun(sva)
	izvan := izvanIzvoza(p, od, do)
	for _, rd := range rs {
		if !rd.MeasuredAt.Before(od) && !rd.MeasuredAt.After(do) && izvan(rd) {
			izbaceni = append(izbaceni, rd)
		}
	}
	return slices.DeleteFunc(rs, izvan), slices.DeleteFunc(samoProtok, izvanIzvoza(nil, od, do)), izbaceni, p, nil
}

// istiTrenutakRedomUpisa slaže očitanja od novijeg prema starijem, kao
// ReadingRepository.List, a dva iz istog trenutka redom upisa.
func istiTrenutakRedomUpisa(a, b models.Reading) int {
	if c := b.MeasuredAt.Compare(a.MeasuredAt); c != 0 {
		return c
	}
	return a.CreatedAt.Compare(b.CreatedAt)
}

// izvanIzvoza javlja da očitanje ne ide u mjere točnosti: izvan je od do do,
// ili je automatsko iz sata koji sito p izbacuje ili vidi u kvaru.
func izvanIzvoza(p *prognoza.Prosijano, od, do time.Time) func(models.Reading) bool {
	return func(rd models.Reading) bool {
		if rd.MeasuredAt.Before(od) || rd.MeasuredAt.After(do) {
			return true
		}
		return p != nil && rd.Source != models.ReadingSourceManual && (p.Izbaceno(rd.MeasuredAt) || p.UKvaru(rd.MeasuredAt))
	}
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
// Zapamćeni vrijedi dok je svjež, seže dovoljno unatrag, dok je sito
// vidjelo svako očitanje iz rs i dok se ručne oznake kvara i čekanje nisu
// promijenili. Kad se to ne da pročitati, pita se sito, a odgovor se ne
// pamti. Kad sito u bazi nije vidjelo neko očitanje iz rs, jer ga je baza
// zaboravila i drži ga arhiva, prosijava očitanja iz baze i arhive
// (sOcitanjimaIzArhive).
func (h *PrognozeHandler) prosijano(ctx context.Context, sito SitoOcitanja, st models.Station,
	rs []models.Reading, od, do time.Time) (prognoza.Prosijano, error) {
	letva := st.Code
	od = od.Add(-OkoSita)
	stanje, pamti := h.stanjeZaSito(ctx, letva)
	z := &h.prosijana
	z.mu.Lock()
	stari, ima := z.letve[letva]
	z.mu.Unlock()
	if pamti && ima && stari.vrijedi(sito, stanje, od, rs) {
		return stari.p, nil
	}
	if pocetak := do.Add(-ProzorSita); pocetak.Before(od) {
		od = pocetak
	}
	p, err := sito.Prosij(ctx, letva, od, do.Add(OkoSita))
	if err == nil && nevidjeno(p, rs) {
		p, err = h.sOcitanjimaIzArhive(ctx, sito, st, od, do.Add(OkoSita), p)
	}
	if err != nil || !pamti {
		return p, err
	}
	z.mu.Lock()
	if z.letve == nil {
		z.letve = map[string]prosijanoLetve{}
	}
	z.letve[letva] = prosijanoLetve{sito: sito, od: od, kad: time.Now(), stanje: stanje, p: p}
	z.mu.Unlock()
	return p, nil
}

// nevidjeno javlja ima li u rs očitanja s vodostajem koje sito p nije
// gledalo.
func nevidjeno(p prognoza.Prosijano, rs []models.Reading) bool {
	return slices.ContainsFunc(rs, func(rd models.Reading) bool { return rd.LevelCm != nil && !p.Gledano(rd.MeasuredAt) })
}

// sOcitanjimaIzArhive je odgovor sita nad očitanjima letve od od do do iz
// baze i arhive (ReadingRepository.List): sito u bazi ne vidi što je baza
// zaboravila, pa bi očitanje pod ručnom oznakom kvara iz izdanja starijeg
// od granice zaborava prošlo kao mjerenje. Sito koje ne zna prosijati
// zadana očitanja ostaje pri odgovoru p iz baze.
func (h *PrognozeHandler) sOcitanjimaIzArhive(ctx context.Context, sito SitoOcitanja, st models.Station,
	od, do time.Time, p prognoza.Prosijano) (prognoza.Prosijano, error) {
	s, ok := sito.(SitoIzvoza)
	if !ok {
		return p, nil
	}
	sva, err := h.readings.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), From: od, To: do})
	if err != nil {
		return prognoza.Prosijano{}, err
	}
	return s.ProsijOcitanja(ctx, st.Code, sva)
}

// vrijedi javlja smije li se zapamćeni odgovor uzeti za očitanja rs od od:
// isto sito, isti opis oznaka i čekanja, još svjež, seže dovoljno unatrag i
// vidio je svako očitanje s vodostajem.
func (z prosijanoLetve) vrijedi(sito SitoOcitanja, stanje string, od time.Time, rs []models.Reading) bool {
	return z.sito == sito && z.stanje == stanje && time.Since(z.kad) < SitoVrijedi && !z.od.After(od) &&
		!slices.ContainsFunc(rs, func(rd models.Reading) bool {
			return rd.LevelCm != nil && !z.p.Gledano(rd.MeasuredAt)
		})
}

// stanjeZaSito je opis oznaka i čekanja letve (StanjeSita) i smije li se
// odgovor sita pamtiti: ne smije kad se opis ne da pročitati. U zahtjevu
// sa uzStanjeSita opis se čita jednom po letvi.
func (h *PrognozeHandler) stanjeZaSito(ctx context.Context, letva string) (string, bool) {
	if h.stanjeSita == nil {
		return "", true
	}
	z, uZahtjevu := ctx.Value(kljucStanjaSita{}).(*stanjaZahtjeva)
	if uZahtjevu {
		z.mu.Lock()
		defer z.mu.Unlock()
		if x, ima := z.letve[letva]; ima {
			return x.opis, x.pamti
		}
	}
	s, err := h.stanjeSita(ctx, letva)
	if uZahtjevu {
		z.letve[letva] = stanjeLetve{opis: s, pamti: err == nil}
	}
	return s, err == nil
}

// stanjaZahtjeva pamti opis oznaka i čekanja po letvi za jedan zahtjev
type stanjaZahtjeva struct {
	mu    sync.Mutex
	letve map[string]stanjeLetve
}

// stanjeLetve je opis za jednu letvu i je li se dao pročitati
type stanjeLetve struct {
	opis  string
	pamti bool
}

type kljucStanjaSita struct{}

// uzStanjeSita daje zahtjevu mjesto za opis oznaka i čekanja (StanjeSita):
// stranica pita sito za svaku letvu više puta, a opis se tada čita jednom.
// Novi zahtjev čita ga iznova, pa nova oznaka vrijedi pri idućem otvaranju.
func uzStanjeSita(ctx context.Context) context.Context {
	if _, ima := ctx.Value(kljucStanjaSita{}).(*stanjaZahtjeva); ima {
		return ctx
	}
	return context.WithValue(ctx, kljucStanjaSita{}, &stanjaZahtjeva{letve: map[string]stanjeLetve{}})
}

// sitoKrajnostiArhive je sitoKrajnosti nad očitanjima iz baze i arhive:
// isti prozori, a očitanja daje citaj, pa sito vidi i sate koje je baza
// zaboravila (prognoza.Sito.ProsijOcitanja). Sito koje to ne zna gleda samo
// bazu, kao sitoKrajnosti; bez sita svaki je kandidat mjerenje. Greška
// čitanja ili sita vraća se kao kod sitoKrajnosti.
func sitoKrajnostiArhive(sito func() SitoOcitanja) service.SitoArhive {
	return func(ctx context.Context, letva string, citaj func(od, do time.Time) ([]models.Reading, error)) func(time.Time) (service.SudKrajnosti, error) {
		s, ok := sito().(SitoIzvoza)
		if !ok {
			return sitoKrajnosti(sito)(ctx, letva)
		}
		return uProzorima(func(od, do time.Time) (prognoza.Prosijano, error) {
			rs, err := citaj(od, do)
			if err != nil {
				return prognoza.Prosijano{}, err
			}
			return s.ProsijOcitanja(ctx, letva, rs)
		})
	}
}

// uProzorima daje sud sita o satu (sudKrajnosti). Prosijava ProzorSita oko
// njega, uz OkoSita sa svake strane, i pamti prosijane prozore. Kad se
// prozor ne da prosijati, vraća grešku i pamti je: sito se za to traženje
// više ne pita.
func uProzorima(prosij func(od, do time.Time) (prognoza.Prosijano, error)) func(time.Time) (service.SudKrajnosti, error) {
	type prozor struct {
		od, do time.Time
		p      prognoza.Prosijano
	}
	var prozori []prozor
	var greska error
	return func(kad time.Time) (service.SudKrajnosti, error) {
		if greska != nil {
			return service.KrajnostMjerenje, greska
		}
		for _, pr := range prozori {
			if !kad.Before(pr.od) && !kad.After(pr.do) {
				return sudKrajnosti(pr.p, kad), nil
			}
		}
		od, do := kad.Add(-ProzorSita/2), kad.Add(ProzorSita/2)
		p, err := prosij(od.Add(-OkoSita), do.Add(OkoSita))
		if err != nil {
			greska = err
			return service.KrajnostMjerenje, err
		}
		prozori = append(prozori, prozor{od: od, do: do, p: p})
		return sudKrajnosti(p, kad), nil
	}
}

// sitoKrajnosti daje krajnostima iz očitanja sito prognoze
// (service.SitoKrajnosti). Kandidat krajnosti gleda se u prozoru
// ProzorSita oko sebe, s OkoSita na oba kraja; kandidat koji pada u već
// prosijan prozor ne pita sito ponovno. Kad se sito ne da pročitati (i
// kad se ne da pročitati čekanje ručnog očitanja), vraća grešku i pamti je:
// sito se za to traženje više ne pita, a krajnosti se ne prikazuju, jer
// kvar ne smije stajati kao najviši vodostaj.
func sitoKrajnosti(sito func() SitoOcitanja) service.SitoKrajnosti {
	return func(ctx context.Context, letva string) func(time.Time) (service.SudKrajnosti, error) {
		s := sito()
		if s == nil {
			return func(time.Time) (service.SudKrajnosti, error) { return service.KrajnostMjerenje, nil }
		}
		return uProzorima(func(od, do time.Time) (prognoza.Prosijano, error) {
			return s.Prosij(ctx, letva, od, do)
		})
	}
}

// sudKrajnosti je sud sita p o automatskom očitanju iz trenutka kad: iz sata
// koji je sito vodilo kao ručni nije suđeno, pa ne smije biti krajnost (i
// kvar pod oznakom bi prošao kao voda), a ne broji se ni kao kvar.
func sudKrajnosti(p prognoza.Prosijano, kad time.Time) service.SudKrajnosti {
	switch {
	case p.Izbaceno(kad):
		return service.KrajnostKvar
	case p.Rucni(kad):
		return service.KrajnostBezSuda
	}
	return service.KrajnostMjerenje
}
