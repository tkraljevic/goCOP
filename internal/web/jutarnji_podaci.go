package web

import (
	"context"
	"errors"
	"log"
	"math"
	"slices"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Jutarnji vodostaji za tablicu u Excelu: iz očitanja i arhive bira se jedna
// vrijednost na dan. Vrijednost uređaja u kvaru ne ulazi, a dan bez očitanja
// ostaje prazan; ništa se ne računa.

// Sati između kojih se traži zamjena kad oko 7 h nema očitanja.
const (
	ZamjenaOdSata = 5
	ZamjenaDoSata = 10
)

// izvoriJutra je sve iz čega se jutarnji vodostaji čitaju. Bez arhive, sita
// ili oznaka kvara (nil) taj se dio preskače.
type izvoriJutra struct {
	ocitanja func(context.Context, repository.ReadingFilter) ([]models.Reading, error)
	arhiva   *repository.ArhivaRepository
	ispravci *repository.IspravakRepository
	biljeske *repository.BiljeskaRepository
	sito     SitoIzvoza
	oznake   func(ctx context.Context, letva string) ([]models.KvarUredjaja, error)
	// krajnosti su najviši i najniži vodostaj s kartice letve; ok je netočno
	// kad se ne daju pročitati ili provjeriti
	krajnosti func(ctx context.Context, st models.Station) (k []models.KrajnostIzNiza, ok bool)
}

// rupeNiza kaže što se za letvu nije dalo pročitati. Prazno polje takve
// letve ne znači da očitanja nije bilo, pa to mora pisati ispod tablice.
type rupeNiza struct {
	Citanje   bool // očitanja, arhiva ili ispravci arhive
	Kvar      bool // je li uređaj bio u kvaru; tada ulaze samo ručna očitanja
	Krajnosti bool // najviši i najniži iz niza; tada ostaju oni iz registra
}

// zabiljezeno su najviši i najniži zabilježeni vodostaj letve; nil kad ga
// nema.
type zabiljezeno struct{ Najvisi, Najnizi *int }

// zabiljezeno uzima krajnosti iz registra i one izmjerene u nizu, kad ih
// nadmašuju: registar ne prati svaki novi rekord, pa bi u tablici inače
// mogao stajati vodostaj niži od najnižeg zabilježenog.
func (iz izvoriJutra) zabiljezeno(ctx context.Context, st models.Station) (z zabiljezeno, ok bool) {
	if cm, ima := st.NajvisiZabiljezeniCm(); ima {
		z.dodaj(models.ExtremeMax, cm)
	}
	for _, e := range []*models.StationExtreme{st.NajnizeIzmjereno(), st.NajnizeRekonstruirano()} {
		if e != nil {
			z.dodaj(models.ExtremeMin, *e.LevelCm)
		}
	}
	if iz.krajnosti == nil {
		return z, true
	}
	niz, ok := iz.krajnosti(ctx, st)
	for _, k := range niz {
		if k.JeMjerena() {
			z.dodaj(k.Kind, k.LevelCm)
		}
	}
	return z, ok
}

// dodaj uzima vodostaj koji nadmašuje dosadašnji najviši ili najniži.
func (z *zabiljezeno) dodaj(vrsta string, cm int) {
	switch {
	case vrsta == models.ExtremeMax && (z.Najvisi == nil || cm > *z.Najvisi):
		z.Najvisi = &cm
	case vrsta == models.ExtremeMin && (z.Najnizi == nil || cm < *z.Najnizi):
		z.Najnizi = &cm
	}
}

// jutroDana je jutarnji vodostaj jednog dana.
type jutroDana struct {
	Cm      float64
	Kad     time.Time
	Ima     bool
	Zamjena bool // oko 7 h nije bilo očitanja, pa je uzeto najbliže
}

// jutraLetve su jutarnji vodostaji letve za zadane dane (lokalne ponoći,
// redom), po jedan za svaki dan.
func (iz izvoriJutra) jutraLetve(ctx context.Context, st models.Station, dani []time.Time) ([]jutroDana, rupeNiza) {
	if len(dani) == 0 {
		return nil, rupeNiza{}
	}
	od, do := naSat(dani[0], ZamjenaOdSata), naSat(dani[len(dani)-1], ZamjenaDoSata)
	niz, rupe := iz.nizLetve(ctx, st, od, do)
	return jutraPoDanima(niz, dani), rupe
}

// nizLetve su vodostaji letve od od do do iz očitanja i arhive. O satu za
// koji baza ima očitanje odlučuje samo baza, jer je novija; arhiva dopunjava
// ostale sate.
func (iz izvoriJutra) nizLetve(ctx context.Context, st models.Station, od, do time.Time) ([]ocitanje, rupeNiza) {
	var rupe rupeNiza
	// sito mjeri i od razine prije i čeka očitanje poslije
	sirova, err := iz.ocitanja(ctx, repository.ReadingFilter{StationID: st.ID.String(), From: od.Add(-OkoSita), To: do.Add(OkoSita)})
	if err != nil {
		// bez arhive na računalu napomena stoji jednom, za cijelu tablicu
		rupe.Citanje = iz.arhiva != nil || !errors.Is(err, repository.ErrArhivaZaboravljenih)
		log.Printf("jutarnji vodostaji (%s): očitanja: %v", st.Code, err)
	}
	// sito od dva očitanja iz istog trenutka uzima prije upisano, a ručno
	// čita samo, pa dobiva sva
	slices.SortStableFunc(sirova, istiTrenutakRedomUpisa)
	uKvaru, err := iz.satiKvara(ctx, st.Code, sirova)
	if err != nil {
		rupe.Kvar = true
		log.Printf("jutarnji vodostaji (%s): provjera kvara: %v", st.Code, err)
	}
	rs, _ := rucnoZaRacun(sirova)
	niz, sati := izBaze(rs, uKvaru)
	vs, err := iz.izArhive(ctx, st, od, do)
	if err != nil {
		rupe.Citanje = true
		log.Printf("jutarnji vodostaji (%s): arhiva: %v", st.Code, err)
	}
	rucni := rucniSati(sirova)
	for _, v := range vs {
		sat, rucno := satOcitanjaWeb(v.Kad), arhiva.RucniIzvor(v.Izvor)
		if sati[sat] || izuzetoIzArhive(rucno, rucni[sat], uKvaru, v.Kad) {
			continue
		}
		niz = append(niz, ocitanje{Kad: v.Kad, Cm: v.Vrijednost, Rucno: rucno})
	}
	return niz, rupe
}

// izuzetoIzArhive javlja da vrijednost iz arhive ne ulazi: ručna koju baza
// ima, a račun je ne uzima (procjena), ne smije se vratiti kroz arhivu, a
// automatska ne ulazi ako je uređaj tada bio u kvaru.
func izuzetoIzArhive(rucno, uBaziRucno bool, uKvaru func(time.Time) bool, kad time.Time) bool {
	if rucno {
		return uBaziRucno
	}
	return uKvaru(kad)
}

// izBaze su vodostaji iz očitanja, bez vrijednosti uređaja u kvaru, i sati
// za koje baza ima vodostaj, i onaj iz kvara. Vodostaj preračunat s druge
// letve ne ulazi: nije očitan na ovoj.
func izBaze(rs []models.Reading, uKvaru func(time.Time) bool) ([]ocitanje, map[int64]bool) {
	var niz []ocitanje
	sati := map[int64]bool{}
	for _, rd := range rs {
		if rd.LevelCm == nil || rd.Quality == models.QualityReconstructed {
			continue
		}
		sati[satOcitanjaWeb(rd.MeasuredAt)] = true
		rucno := rd.Source == models.ReadingSourceManual
		if rucno || !uKvaru(rd.MeasuredAt) {
			niz = append(niz, ocitanje{Kad: rd.MeasuredAt, Cm: float64(*rd.LevelCm), Rucno: rucno})
		}
	}
	return niz, sati
}

// rucniSati su sati u kojima baza ima ručni vodostaj, i onaj koji ne ide u
// račun.
func rucniSati(rs []models.Reading) map[int64]bool {
	sati := map[int64]bool{}
	for _, rd := range rs {
		if rd.Source == models.ReadingSourceManual && rd.LevelCm != nil {
			sati[satOcitanjaWeb(rd.MeasuredAt)] = true
		}
	}
	return sati
}

// satiKvara javlja za trenutak je li vrijednost uređaja tada pod ručnom
// oznakom kvara ili u kvaru koji je prepoznao program, i onda kad ga susjedna
// letva ne potvrđuje. Kad se to ne da provjeriti, uz grešku kaže da je
// uređaj uvijek u kvaru: bolje prazno polje nego kvar upisan kao voda.
func (iz izvoriJutra) satiKvara(ctx context.Context, sifra string, rs []models.Reading) (func(time.Time) bool, error) {
	uvijek := func(time.Time) bool { return true }
	var oznake []models.KvarUredjaja
	if iz.oznake != nil {
		var err error
		if oznake, err = iz.oznake(ctx, sifra); err != nil {
			return uvijek, err
		}
	}
	podOznakom := func(t time.Time) bool {
		return slices.ContainsFunc(oznake, func(k models.KvarUredjaja) bool { return k.PokrivaOcitanje(t) })
	}
	if iz.sito == nil || sifra == "" {
		return podOznakom, nil
	}
	p, err := iz.sito.ProsijOcitanja(ctx, sifra, rs)
	if err != nil {
		return uvijek, err
	}
	return func(t time.Time) bool { return podOznakom(t) || p.Rucni(t) || izbacenoIliUKvaru(p, t) }, nil
}

// izArhive je satni niz letve iz arhive, s ispravcima upisanima u programu,
// bez vodostaja preračunatih s druge letve i bez vrijednosti uz koje bilješka
// kaže da nisu pouzdane. Kad se ispravci ili bilješke ne daju pročitati, ne
// vraća ni niz: ne bi se znalo što vrijedi.
func (iz izvoriJutra) izArhive(ctx context.Context, st models.Station, od, do time.Time) ([]models.SpojenaVrijednost, error) {
	if iz.arhiva == nil || st.Code == "" {
		return nil, nil
	}
	velicina := velicinaVodostaja(st)
	vs, err := rasponSpoja(ctx, iz.arhiva, st.Code, velicina, "satni", od, do)
	if err != nil {
		return nil, err
	}
	ispravci, err := ispravciIz(ctx, iz.ispravci, st.Code, velicina, "satni", od, do)
	if err != nil {
		return nil, errors.Join(errors.New("ispravci arhive"), err)
	}
	biljeske, err := biljeskeIz(ctx, iz.biljeske, st.Code, velicina, "satni", od, do)
	if err != nil {
		return nil, errors.Join(errors.New("bilješke arhive"), err)
	}
	primijeniIspravke(vs, ispravci)
	return slices.DeleteFunc(vs, func(v models.SpojenaVrijednost) bool {
		b, ima := biljeske[v.Kad.Unix()]
		return arhiva.JePreracun(v.Izvor) || (ima && !b.Pouzdana())
	}), nil
}

// naSat je sat sat dana dan po našem vremenu, i na dan kad se sat pomiče.
func naSat(dan time.Time, sat int) time.Time {
	return time.Date(dan.Year(), dan.Month(), dan.Day(), sat, 0, 0, 0, models.Zagreb)
}

// jutraPoDanima bira jutarnji vodostaj za svaki od zadanih dana.
func jutraPoDanima(niz []ocitanje, dani []time.Time) []jutroDana {
	poDanu := map[int64][]ocitanje{}
	for _, o := range niz {
		k := o.Kad.In(models.Zagreb)
		if k.Hour() >= ZamjenaOdSata && k.Hour() <= ZamjenaDoSata {
			dan := naSat(k, 0).Unix()
			poDanu[dan] = append(poDanu[dan], o)
		}
	}
	out := make([]jutroDana, len(dani))
	for i, dan := range dani {
		out[i] = jutroTablice(poDanu[naSat(dan, 0).Unix()], dan)
	}
	return out
}

// jutroTablice je jutarnji vodostaj dana: očitanje oko 7 h, istim pravilom
// kao na uzdužnom profilu (oko7), a bez njega najbliže između 5 i 10 h.
func jutroTablice(ocitanja []ocitanje, dan time.Time) jutroDana {
	sedam := naSat(dan, JutroSat)
	o, zamjena := oko7(ocitanja, sedam), false
	if o == nil {
		o, zamjena = najblize(ocitanja, sedam, naSat(dan, ZamjenaOdSata), naSat(dan, ZamjenaDoSata)), true
	}
	if o == nil {
		return jutroDana{}
	}
	return jutroDana{Cm: math.Round(o.Cm), Kad: o.Kad, Ima: true, Zamjena: zamjena}
}

// najblize je očitanje od od do do najbliže trenutku t; od dva jednako
// daleka ručno.
func najblize(ocitanja []ocitanje, t, od, do time.Time) *ocitanje {
	var naj *ocitanje
	for i := range ocitanja {
		o := &ocitanja[i]
		if o.Kad.Before(od) || o.Kad.After(do) {
			continue
		}
		if naj == nil {
			naj = o
			continue
		}
		a, b := o.Kad.Sub(t).Abs(), naj.Kad.Sub(t).Abs()
		if a < b || (a == b && o.Rucno && !naj.Rucno) {
			naj = o
		}
	}
	return naj
}

// mjereJutara su najviši, najniži i srednji od jutarnjih vodostaja; N je
// koliko ih je. Prazan dan ne ulazi.
type mjereJutara struct {
	Max, Min, Sred float64
	N              int
}

func izmjeriJutra(jutra []jutroDana) mjereJutara {
	var m mjereJutara
	zbroj := 0.0
	for _, j := range jutra {
		if !j.Ima {
			continue
		}
		if m.N == 0 || j.Cm > m.Max {
			m.Max = j.Cm
		}
		if m.N == 0 || j.Cm < m.Min {
			m.Min = j.Cm
		}
		zbroj += j.Cm
		m.N++
	}
	if m.N > 0 {
		m.Sred = zbroj / float64(m.N)
	}
	return m
}
