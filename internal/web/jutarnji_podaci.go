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
//
// Prvo vrijedi ručno očitanje oko 7 h, pa jutarnji vodostaj koji je COP zapisao
// u svoje tablice, i kad je uređaj tog jutra javio drugo. Inače na dan kad je
// uređaj nešto poslao vrijedi očitanje oko 7 h, a bez njega najbliže između 5 i
// 10 h. Letvu bez uređaja operater očita kad stigne, pa na dan bez ijednog
// očitanja uređaja vrijedi najranije ručno, u bilo koje doba.

// Sati između kojih se traži zamjena kad oko 7 h nema očitanja, a uređaj radi.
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
// nema. Letva koja vodi kotu mogla je prije voditi centimetre, pa se uzima samo
// jedno: kota ili vodostaj, što je u tablici zadnje.
type zabiljezeno struct {
	Najvisi, Najnizi *int
	kota             bool
}

// zabiljezeno uzima krajnosti iz registra i one izmjerene u nizu, kad ih
// nadmašuju: registar ne prati svaki novi rekord, pa bi u tablici inače
// mogao stajati vodostaj niži od najnižeg zabilježenog.
func (iz izvoriJutra) zabiljezeno(ctx context.Context, st models.Station, kota bool) (z zabiljezeno, ok bool) {
	z.kota, st = kota, samoVrsta(st, kota)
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

// samoVrsta je letva sa zabilježenim vodostajima samo jedne vrste: kota vode ili
// centimetri na letvi.
func samoVrsta(st models.Station, kota bool) models.Station {
	druga := func(cm *int) bool { return cm != nil && models.JeKota(*cm) != kota }
	st.Extremes = slices.DeleteFunc(slices.Clone(st.Extremes), func(e models.StationExtreme) bool { return druga(e.LevelCm) })
	if druga(st.Record.Cm) {
		st.Record = models.Threshold{}
	}
	return st
}

// dodajJutra uzima i vodostaje koje je operater ili COP zapisao, iz same
// tablice: niz krajnosti ih ne zna sve, pa bi u njoj stajao vodostaj viši od
// najvišeg zabilježenog. Vodostaji uređaja se ne uzimaju, jer bi nemoguć broj
// koji nije označen kao kvar postao najviši.
func (z *zabiljezeno) dodajJutra(jutra []jutroDana) {
	for _, j := range jutra {
		if j.Ima && (j.COP || j.BezUredjaja && !j.BezSata) { // spojeni dnevni niz je već u krajnostima
			cm := int(math.Round(j.Cm))
			z.dodaj(models.ExtremeMax, cm)
			z.dodaj(models.ExtremeMin, cm)
		}
	}
}

// dodaj uzima vodostaj koji nadmašuje dosadašnji najviši ili najniži.
func (z *zabiljezeno) dodaj(vrsta string, cm int) {
	switch {
	case models.JeKota(cm) != z.kota:
		return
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
	Rucno   bool // uređaj taj dan nije ništa poslao, pa je uzeto najranije ručno
	COP     bool // jutarnji vodostaj iz tablica COP-a; sat se ne zna
	BezSata bool // iz dnevnog niza jutarnjih vodostaja, koji sat ne pamti
	Izuzeto bool // vodostaj postoji, a ne ulazi: kvar uređaja ili nepouzdan

	BezUredjaja bool // uređaj taj dan nije ništa poslao
}

// kota javlja da je vodostaj kota vode u cm, a ne centimetri na letvi.
func (j jutroDana) kota() bool { return models.JeKota(int(math.Round(j.Cm))) }

// vodiKotu javlja je li zadnji jutarnji vodostaj kota vode; bez ijednog se
// gleda što letva vodi.
func vodiKotu(st models.Station, jutra []jutroDana) bool {
	for _, j := range slices.Backward(jutra) {
		if j.Ima {
			return j.kota()
		}
	}
	return st.KotaNM || st.VodiKotuBezNule()
}

// jutraLetve su jutarnji vodostaji letve za zadane dane (lokalne ponoći,
// redom), po jedan za svaki dan.
func (iz izvoriJutra) jutraLetve(ctx context.Context, st models.Station, dani []time.Time) ([]jutroDana, rupeNiza) {
	if len(dani) == 0 {
		return nil, rupeNiza{}
	}
	od, do := naSat(dani[0], 0), naSat(dani[len(dani)-1], 24).Add(-time.Second)
	v, rupe := iz.vodostajiLetve(ctx, st, od, do)
	dnevni, err := iz.dnevniArhive(ctx, st, dani)
	if err != nil {
		rupe.Citanje = true
		log.Printf("jutarnji vodostaji (%s): dnevni niz arhive: %v", st.Code, err)
	}
	v.neznaSe, v.cop = rupe.Citanje, dnevni.cop
	jutra := v.jutra(dani)
	if !rupe.Citanje { // inače se ne zna koji dan stvarno nema očitanja
		v.dopuniIzDnevnog(dani, jutra, dnevni.jutarnji)
		v.dopuniRucnim(dani, jutra)
	}
	for i, dan := range dani {
		jutra[i].BezUredjaja = v.bezUredjaja(dan)
		// kad se kvar ne da provjeriti, izuzeto je sve i to već piše
		jutra[i].Izuzeto = !jutra[i].Ima && !rupe.Kvar && v.izuzeto(dan)
	}
	return jutra, rupe
}

// vodostajiLetve je ono što se o letvi zna u traženom razdoblju.
type vodostajiLetve struct {
	niz       []ocitanje           // vodostaji koji ulaze u tablicu
	dani      map[int64]danLetve   // po ponoći dana
	neznaSe   bool                 // očitanja nisu pročitana, pa se ne zna je li uređaj što poslao
	uKvaru    func(time.Time) bool // je li uređaj tada bio pod oznakom ili u kvaru koji je prepoznao program
	izdvojeni map[satIzdvojen]bool // sati koje je arhiva izdvojila kao kvar
	cop       map[int64]float64    // jutarnji vodostaji iz tablica COP-a, po ponoći dana po UTC-u
}

// danLetve je što je o danu važno i kad vodostaj ne ulazi u tablicu.
type danLetve struct {
	Uredjaj        bool // uređaj je nešto poslao, makar i u kvaru
	Izuzet         bool // neki vodostaj ne ulazi
	IzuzetUjutro   bool // ne ulazi neki između 5 i 10 h
	IzdvojenUjutro bool // arhiva je neki između 5 i 10 h izdvojila kao kvar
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

// vidi bilježi da je letva tada imala vodostaj i ulazi li on u tablicu.
func (v *vodostajiLetve) vidi(kad time.Time, rucno, ulazi bool) {
	dan, ujutro := danTrenutka(kad)
	d := v.dani[dan]
	d.Uredjaj = d.Uredjaj || !rucno
	d.Izuzet = d.Izuzet || !ulazi
	d.IzuzetUjutro = d.IzuzetUjutro || !ulazi && ujutro
	v.dani[dan] = d
}

// vidiIzdvojene bilježi sate koje je arhiva izdvojila kao kvar: uređaj je i
// tada nešto poslao, makar toga u nizu nema.
func (v *vodostajiLetve) vidiIzdvojene() {
	for s := range v.izdvojeni {
		dan, ujutro := danTrenutka(time.Unix(s.sat*3600, 0))
		d := v.dani[dan]
		d.Uredjaj = d.Uredjaj || !s.rucno
		d.Izuzet = true
		d.IzdvojenUjutro = d.IzdvojenUjutro || ujutro
		v.dani[dan] = d
	}
}

// bezUredjaja javlja da uređaj taj dan nije ništa poslao. Gledaju se očitanja,
// a ne postavke letve: automatski izvor može biti upisan i kad ne radi.
func (v *vodostajiLetve) bezUredjaja(dan time.Time) bool {
	return !v.neznaSe && !v.dani[naSat(dan, 0).Unix()].Uredjaj
}

// izuzeto javlja da je taj dan bio vodostaj koji je mogao ući, a ne ulazi.
func (v *vodostajiLetve) izuzeto(dan time.Time) bool {
	d := v.dani[naSat(dan, 0).Unix()]
	return d.IzuzetUjutro || d.IzdvojenUjutro || d.Izuzet && v.bezUredjaja(dan)
}

// vodostajiLetve su vodostaji letve od od do do iz očitanja i arhive. O satu
// za koji baza ima očitanje odlučuje samo baza, jer je novija; arhiva
// dopunjava ostale sate.
func (iz izvoriJutra) vodostajiLetve(ctx context.Context, st models.Station, od, do time.Time) (vodostajiLetve, rupeNiza) {
	v, rupe := vodostajiLetve{dani: map[int64]danLetve{}}, rupeNiza{}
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
	v.vidiIzdvojene()
	if err := iz.dodajArhivu(ctx, st, &v, sirova, od, do); err != nil {
		rupe.Citanje = true
		log.Printf("jutarnji vodostaji (%s): arhiva: %v", st.Code, err)
	}
	return v, rupe
}

// dodajArhivu slaže niz letve: vodostaji iz očitanja i, za sate kojih u njima
// nema, iz arhive.
func (iz izvoriJutra) dodajArhivu(ctx context.Context, st models.Station, v *vodostajiLetve, sirova []models.Reading, od, do time.Time) error {
	niz, sati := izBaze(ocitanjaJutra(st, sirova), v.ulazi)
	v.niz = niz
	v.vidiBazu(sirova)
	vs, err := iz.izArhive(ctx, st, "satni", od, do)
	if err != nil {
		return err
	}
	rucni := rucniSati(sirova)
	for _, a := range vs {
		sat, rucno := satOcitanjaWeb(a.Kad), arhiva.RucniIzvor(a.Izvor)
		ulazi := !a.nepouzdana && !izuzetoIzArhive(rucno, rucni[sat], v.uKvaru, a.Kad)
		v.vidi(a.Kad, rucno, ulazi || sati[sat])
		if ulazi && !sati[sat] {
			v.niz = append(v.niz, ocitanje{Kad: a.Kad, Cm: a.Vrijednost, Rucno: rucno})
		}
	}
	return nil
}

// vidiBazu bilježi sve vodostaje iz očitanja, i one koji nisu ušli u niz.
func (v *vodostajiLetve) vidiBazu(sirova []models.Reading) {
	type trenutak struct {
		kad   int64
		rucno bool
	}
	ulaze := map[trenutak]bool{}
	for _, o := range v.niz {
		ulaze[trenutak{o.Kad.Unix(), o.Rucno}] = true
	}
	for _, rd := range sirova {
		if rd.LevelCm != nil && rd.Quality != models.QualityReconstructed {
			rucno := rd.Source == models.ReadingSourceManual
			v.vidi(rd.MeasuredAt, rucno, ulaze[trenutak{rd.MeasuredAt.Unix(), rucno}])
		}
	}
}

// dnevniArhive su jutarnji vodostaji iz dnevnih nizova arhive, po ponoći dana po
// UTC-u. Takav niz kaže dan, ali ne i sat.
type dnevniArhive struct {
	cop      map[int64]float64          // koje je COP vodio u svojim tablicama
	jutarnji map[int64]vrijednostArhive // iz spojenog niza
}

// dnevniArhive čita jutarnje vodostaje iz dnevnih nizova arhive, s ispravcima i
// bez onih uz koje bilješka kaže da nisu pouzdani. Srednjak dana nije jutarnji
// vodostaj, pa ne ulazi.
func (iz izvoriJutra) dnevniArhive(ctx context.Context, st models.Station, dani []time.Time) (dnevniArhive, error) {
	d := dnevniArhive{jutarnji: map[int64]vrijednostArhive{}}
	if iz.arhiva == nil || st.Code == "" {
		return d, nil
	}
	od, do := ponocUTC(dani[0]), ponocUTC(dani[len(dani)-1])
	vs, err := iz.izArhive(ctx, st, "dnevni", od, do)
	if err != nil {
		return d, err
	}
	if d.cop, err = iz.arhiva.JutarnjiCOP(ctx, st.Code, velicinaVodostaja(st), od, do); err != nil {
		return d, err
	}
	for _, a := range vs {
		dan := arhiva.PocetakDana(a.Kad.Unix())
		_, imaCOP := d.cop[dan]
		switch {
		case a.nepouzdana:
			delete(d.cop, dan)
		case imaCOP && repository.JeJutarnjiCOP(a.SpojenaVrijednost): // možda ispravljen
			d.cop[dan] = a.Vrijednost
		case a.Vrsta == "jutarnji":
			d.jutarnji[dan] = a
		}
	}
	return d, nil
}

// dopuniIzDnevnog upisuje jutarnji vodostaj iz spojenog dnevnog niza arhive u
// dane za koje još nema jutra. Dan u kojem je između 5 i 10 h bio vodostaj koji
// se izuzima (kvar, procjena) ne dopunjava.
func (v *vodostajiLetve) dopuniIzDnevnog(dani []time.Time, jutra []jutroDana, poDanu map[int64]vrijednostArhive) {
	for i, dan := range dani {
		a, ima := poDanu[ponocUTC(dan).Unix()]
		if !ima || jutra[i].Ima || v.dani[naSat(dan, 0).Unix()].IzuzetUjutro ||
			izuzetoIzArhive(arhiva.RucniIzvor(a.Izvor), false, v.uKvaru, naSat(dan, JutroSat)) {
			continue
		}
		jutra[i] = jutroDana{Cm: math.Round(a.Vrijednost), Ima: true, BezSata: true}
	}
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

// ocitanjaJutra su automatska očitanja i ručna koja su pouzdana. Letvi čiji je
// vodostaj zapravo kota vode ručni broj prelazi granicu za vodostaj, pa se mjeri
// po rasponu kote.
func ocitanjaJutra(st models.Station, sirova []models.Reading) []models.Reading {
	out, _ := rucnoZaRacun(sirova)
	if !st.KotaNM && !st.VodiKotuBezNule() {
		return out
	}
	for _, rd := range sirova {
		if rd.Source == models.ReadingSourceManual && rd.LevelCm != nil && models.JeKota(*rd.LevelCm) &&
			models.KvalitetaRucnogPouzdana(rd.Quality) && models.VrstaRucnogPouzdana(rd.VrstaBiljeske) {
			out = append(out, rd)
		}
	}
	return out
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

// ocitanjaPoDanima dijeli očitanja po danima; ključ je ponoć dana.
func ocitanjaPoDanima(niz []ocitanje) map[int64][]ocitanje {
	out := map[int64][]ocitanje{}
	for _, o := range niz {
		dan, _ := danTrenutka(o.Kad)
		out[dan] = append(out[dan], o)
	}
	return out
}

// jutra bira jutarnji vodostaj za svaki od zadanih dana. Onaj koji je COP
// zapisao ide pred sve osim ručnog očitanja oko 7 h, pa ne otpada ni kad je
// uređaj u kvaru. Dan bez uređaja inače dobije samo očitanje oko 7 h; dalje ga
// pune dnevni niz arhive i dopuniRucnim.
func (v *vodostajiLetve) jutra(dani []time.Time) []jutroDana {
	poDanu, out := ocitanjaPoDanima(v.niz), make([]jutroDana, len(dani))
	for i, dan := range dani {
		ocitanja := poDanu[naSat(dan, 0).Unix()]
		o := oko7(ocitanja, naSat(dan, JutroSat))
		if cm, ima := v.cop[ponocUTC(dan).Unix()]; ima && (o == nil || !o.Rucno) {
			out[i] = jutroDana{Cm: math.Round(cm), Ima: true, COP: true}
			continue
		}
		out[i] = jutroTablice(ocitanja, dan, !v.bezUredjaja(dan))
	}
	return out
}

// dopuniRucnim upisuje najranije ručno očitanje u dane koji još nemaju jutra, a
// uređaj ništa nije poslao. Očitanje od 5 h nadalje ide pred noćno.
func (v *vodostajiLetve) dopuniRucnim(dani []time.Time, jutra []jutroDana) {
	poDanu := ocitanjaPoDanima(v.niz)
	for i, dan := range dani {
		if jutra[i].Ima || !v.bezUredjaja(dan) {
			continue
		}
		ocitanja := poDanu[naSat(dan, 0).Unix()]
		o := prvoOcitanje(ocitanja, naSat(dan, ZamjenaOdSata))
		if o == nil {
			o = prvoOcitanje(ocitanja, naSat(dan, 0))
		}
		if o != nil {
			jutra[i] = jutroDana{Cm: math.Round(o.Cm), Kad: o.Kad, Ima: true, Rucno: true}
		}
	}
}

// prvoOcitanje je najranije očitanje od trenutka od nadalje; nil kad ga nema.
func prvoOcitanje(ocitanja []ocitanje, od time.Time) *ocitanje {
	var naj *ocitanje
	for i := range ocitanja {
		if o := &ocitanja[i]; !o.Kad.Before(od) && (naj == nil || o.Kad.Before(naj.Kad)) {
			naj = o
		}
	}
	return naj
}

// jutroTablice je jutarnji vodostaj dana: očitanje oko 7 h, istim pravilom
// kao na uzdužnom profilu (oko7), a bez njega, kad je zamjena dopuštena,
// najbliže između 5 i 10 h.
func jutroTablice(ocitanja []ocitanje, dan time.Time, smijeZamjena bool) jutroDana {
	sedam := naSat(dan, JutroSat)
	o, zamjena := oko7(ocitanja, sedam), false
	if o == nil && smijeZamjena {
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
// koliko ih je. Prazan dan ne ulazi, a ni kota kad je zadnji vodostaj u cm na
// letvi, i obrnuto.
type mjereJutara struct {
	Max, Min, Sred float64
	N              int
}

func izmjeriJutra(jutra []jutroDana) mjereJutara {
	var m mjereJutara
	zbroj, kota := 0.0, vodiKotu(models.Station{}, jutra)
	for _, j := range jutra {
		if !j.Ima || j.kota() != kota {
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
