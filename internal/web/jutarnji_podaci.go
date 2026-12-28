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
	BezSata bool // iz dnevnog niza jutarnjih vodostaja, koji sat ne pamti
	Izuzeto bool // vodostaj postoji, a ne ulazi: kvar uređaja ili nepouzdan
}

// jutraLetve su jutarnji vodostaji letve za zadane dane (lokalne ponoći,
// redom), po jedan za svaki dan.
func (iz izvoriJutra) jutraLetve(ctx context.Context, st models.Station, dani []time.Time) ([]jutroDana, rupeNiza) {
	if len(dani) == 0 {
		return nil, rupeNiza{}
	}
	od, do := naSat(dani[0], ZamjenaOdSata), naSat(dani[len(dani)-1], ZamjenaDoSata)
	v, rupe := iz.vodostajiLetve(ctx, st, od, do)
	jutra := jutraPoDanima(v.niz, dani)
	for i, dan := range dani {
		// kad se kvar ne da provjeriti, izuzeto je sve i to već piše
		jutra[i].Izuzeto = !jutra[i].Ima && !rupe.Kvar && v.jutra[naSat(dan, 0).Unix()]
	}
	if rupe.Citanje {
		return jutra, rupe // ne zna se koji dan stvarno nema očitanja
	}
	if err := iz.dopuniIzDnevnog(ctx, st, dani, jutra, v); err != nil {
		rupe.Citanje = true
		log.Printf("jutarnji vodostaji (%s): dnevni niz arhive: %v", st.Code, err)
	}
	return jutra, rupe
}

// vodostajiLetve je ono što se o letvi zna u traženom razdoblju.
type vodostajiLetve struct {
	niz       []ocitanje           // vodostaji koji ulaze u tablicu
	jutra     map[int64]bool       // dani s ijednim vodostajem između 5 i 10 h, i onim koji ne ulazi
	uKvaru    func(time.Time) bool // je li uređaj tada bio pod oznakom ili u kvaru koji je prepoznao program
	izdvojeni map[satIzdvojen]bool // sati koje je arhiva izdvojila kao kvar
}

// satIzdvojen je sat (od epohe) čiju je vrijednost arhiva izdvojila kao kvar;
// ručna i ona s uređaja izdvajaju se zasebno.
type satIzdvojen struct {
	sat   int64
	rucno bool
}

// ulazi javlja može li očitanje iz baze u tablicu. Arhiva izdvaja i kvar koji
// program na samim očitanjima ne prepozna, a očitanje u bazi ostaje kakvo je
// stiglo.
func (v *vodostajiLetve) ulazi(kad time.Time, rucno bool) bool {
	return !v.izdvojeni[satIzdvojen{satOcitanjaWeb(kad), rucno}] && (rucno || !v.uKvaru(kad))
}

// vidi bilježi da je letva tada imala vodostaj.
func (v *vodostajiLetve) vidi(kad time.Time) {
	if dan, ok := danTrenutka(kad); ok {
		v.jutra[dan] = true
	}
}

// vodostajiLetve su vodostaji letve od od do do iz očitanja i arhive. O satu
// za koji baza ima očitanje odlučuje samo baza, jer je novija; arhiva
// dopunjava ostale sate.
func (iz izvoriJutra) vodostajiLetve(ctx context.Context, st models.Station, od, do time.Time) (vodostajiLetve, rupeNiza) {
	v, rupe := vodostajiLetve{jutra: map[int64]bool{}}, rupeNiza{}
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
	if v.uKvaru, v.izdvojeni, err = iz.kvarLetve(ctx, st, sirova, od, do); err != nil {
		rupe.Kvar = true
		log.Printf("jutarnji vodostaji (%s): provjera kvara: %v", st.Code, err)
	}
	for _, rd := range sirova {
		if rd.LevelCm != nil && rd.Quality != models.QualityReconstructed {
			v.vidi(rd.MeasuredAt)
		}
	}
	if err := iz.dodajArhivu(ctx, st, &v, sirova, od, do); err != nil {
		rupe.Citanje = true
		log.Printf("jutarnji vodostaji (%s): arhiva: %v", st.Code, err)
	}
	return v, rupe
}

// dodajArhivu slaže niz letve: vodostaji iz očitanja i, za sate kojih u njima
// nema, iz arhive.
func (iz izvoriJutra) dodajArhivu(ctx context.Context, st models.Station, v *vodostajiLetve, sirova []models.Reading, od, do time.Time) error {
	rs, _ := rucnoZaRacun(sirova)
	niz, sati := izBaze(rs, v.ulazi)
	v.niz = niz
	vs, err := iz.izArhive(ctx, st, "satni", od, do)
	if err != nil {
		return err
	}
	rucni := rucniSati(sirova)
	for _, a := range vs {
		v.vidi(a.Kad)
		sat, rucno := satOcitanjaWeb(a.Kad), arhiva.RucniIzvor(a.Izvor)
		if a.nepouzdana || sati[sat] || izuzetoIzArhive(rucno, rucni[sat], v.uKvaru, a.Kad) {
			continue
		}
		v.niz = append(v.niz, ocitanje{Kad: a.Kad, Cm: a.Vrijednost, Rucno: rucno})
	}
	return nil
}

// dopuniIzDnevnog upisuje jutarnji vodostaj iz dnevnog niza arhive u dane za
// koje između 5 i 10 h nema nikakvog vodostaja. Taj niz su jutarnji vodostaji
// koje je COP vodio u svojim tablicama; kaže dan, ali ne i sat. Dan u kojem je
// vodostaj postojao, a ne ulazi (kvar, procjena), ostaje prazan. Srednjak dana
// nije jutarnji vodostaj, pa ne ulazi.
func (iz izvoriJutra) dopuniIzDnevnog(ctx context.Context, st models.Station, dani []time.Time, jutra []jutroDana, v vodostajiLetve) error {
	// dan u dnevnom nizu stoji u ponoć po UTC-u
	vs, err := iz.izArhive(ctx, st, "dnevni", ponocUTC(dani[0]), ponocUTC(dani[len(dani)-1]))
	if err != nil {
		return err
	}
	poDanu := map[int64]vrijednostArhive{}
	for _, a := range vs {
		if a.Vrsta == "jutarnji" && !a.nepouzdana {
			poDanu[arhiva.PocetakDana(a.Kad.Unix())] = a
		}
	}
	for i, dan := range dani {
		a, ima := poDanu[ponocUTC(dan).Unix()]
		if !ima || jutra[i].Ima || v.jutra[naSat(dan, 0).Unix()] ||
			izuzetoIzArhive(arhiva.RucniIzvor(a.Izvor), false, v.uKvaru, naSat(dan, JutroSat)) {
			continue
		}
		jutra[i] = jutroDana{Cm: math.Round(a.Vrijednost), Ima: true, BezSata: true}
	}
	return nil
}

// ponocUTC je ponoć istog datuma po UTC-u.
func ponocUTC(dan time.Time) time.Time {
	return time.Date(dan.Year(), dan.Month(), dan.Day(), 0, 0, 0, 0, time.UTC)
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

// izBaze su vodostaji iz očitanja, bez onih iz kvara, i sati za koje baza ima
// vodostaj, i onaj iz kvara. Vodostaj preračunat s druge letve ne ulazi: nije
// očitan na ovoj.
func izBaze(rs []models.Reading, ulazi func(kad time.Time, rucno bool) bool) ([]ocitanje, map[int64]bool) {
	var niz []ocitanje
	sati := map[int64]bool{}
	for _, rd := range rs {
		if rd.LevelCm == nil || rd.Quality == models.QualityReconstructed {
			continue
		}
		sati[satOcitanjaWeb(rd.MeasuredAt)] = true
		rucno := rd.Source == models.ReadingSourceManual
		if ulazi(rd.MeasuredAt, rucno) {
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

// kvarLetve je što se o kvaru uređaja zna: satiKvara i sati koje je arhiva
// izdvojila. Kad se jedno od toga ne da pročitati, uređaj se uzima kao da je
// stalno u kvaru.
func (iz izvoriJutra) kvarLetve(ctx context.Context, st models.Station, rs []models.Reading, od, do time.Time) (func(time.Time) bool, map[satIzdvojen]bool, error) {
	uKvaru, err := iz.satiKvara(ctx, st.Code, rs)
	if err != nil || iz.arhiva == nil || st.Code == "" {
		return uKvaru, nil, err
	}
	sati, err := iz.arhiva.SatiIzdvojeniVelicine(ctx, st.Code, velicinaVodostaja(st), od, do.Add(time.Hour))
	if err != nil {
		return func(time.Time) bool { return true }, nil, err
	}
	izdvojeni := map[satIzdvojen]bool{}
	for _, s := range sati {
		izdvojeni[satIzdvojen{satOcitanjaWeb(s.Sat), arhiva.RucniIzvor(s.Izvor)}] = true
	}
	return uKvaru, izdvojeni, nil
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

// vrijednostArhive je vodostaj iz arhive; nepouzdana je ona uz koju bilješka
// kaže da joj se ne može vjerovati.
type vrijednostArhive struct {
	models.SpojenaVrijednost
	nepouzdana bool
}

// izArhive je niz letve iz arhive, satni ili dnevni, s ispravcima upisanima u
// programu i bez vodostaja preračunatih s druge letve. Kad se ispravci ili
// bilješke ne daju pročitati, ne vraća ni niz: ne bi se znalo što vrijedi.
func (iz izvoriJutra) izArhive(ctx context.Context, st models.Station, korak string, od, do time.Time) ([]vrijednostArhive, error) {
	if iz.arhiva == nil || st.Code == "" {
		return nil, nil
	}
	velicina := velicinaVodostaja(st)
	vs, err := rasponSpoja(ctx, iz.arhiva, st.Code, velicina, korak, od, do)
	if err != nil {
		return nil, err
	}
	ispravci, err := ispravciIz(ctx, iz.ispravci, st.Code, velicina, korak, od, do)
	if err != nil {
		return nil, errors.Join(errors.New("ispravci arhive"), err)
	}
	biljeske, err := biljeskeIz(ctx, iz.biljeske, st.Code, velicina, korak, od, do)
	if err != nil {
		return nil, errors.Join(errors.New("bilješke arhive"), err)
	}
	primijeniIspravke(vs, ispravci)
	var out []vrijednostArhive
	for _, v := range vs {
		if !arhiva.JePreracun(v.Izvor) {
			b, ima := biljeske[v.Kad.Unix()]
			out = append(out, vrijednostArhive{SpojenaVrijednost: v, nepouzdana: ima && !b.Pouzdana()})
		}
	}
	return out, nil
}

// naSat je sat sat dana dan po našem vremenu, i na dan kad se sat pomiče.
func naSat(dan time.Time, sat int) time.Time {
	return time.Date(dan.Year(), dan.Month(), dan.Day(), sat, 0, 0, 0, models.Zagreb)
}

// danTrenutka je ponoć dana kojem trenutak pripada; ok kaže da je između 5 i 10 h.
func danTrenutka(t time.Time) (dan int64, ok bool) {
	k := t.In(models.Zagreb)
	return naSat(k, 0).Unix(), !k.Before(naSat(k, ZamjenaOdSata)) && !k.After(naSat(k, ZamjenaDoSata))
}

// jutraPoDanima bira jutarnji vodostaj za svaki od zadanih dana.
func jutraPoDanima(niz []ocitanje, dani []time.Time) []jutroDana {
	poDanu := map[int64][]ocitanje{}
	for _, o := range niz {
		if dan, ok := danTrenutka(o.Kad); ok {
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
