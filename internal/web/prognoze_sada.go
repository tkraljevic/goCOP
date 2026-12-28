package web

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/prognoza"
)

// SadaUnatrag je koliko se unatrag od sata izdanja traži zadnje mjerenje za
// „sada”. Letva koja kasni dulje nema ni prognoze (ZaostatakBezPrognoze).
const SadaUnatrag = 24 * time.Hour

// sadaIzdanja je sadaMjerenjem za izdanje izdano iz čitača c, s trenutkom
// kad je izdanje napravljeno iz zapisa o izdanju (nastaloIzdanja). Stranica,
// alati i profil zovu ovo, pa svi isto znaju što je lanac mogao vidjeti.
func (h *PrognozeHandler) sadaIzdanja(ctx context.Context, postaje map[string]models.Station,
	letve []PregledLetve, c *CitacPrognoza, izdano time.Time) {
	h.sadaMjerenjem(ctx, postaje, letve, izdano, nastaloIzdanja(c, izdano))
}

// sadaMjerenjem stavlja u „sada” zadnje mjerenje letve do sata izdanja.
// Letva koja u satu izdanja još nije javila mjerenje ondje u izdanju ima broj
// koji je lanac izračunao iz uzvodnih letvi. Taj broj ne smije izgledati kao
// mjerenje, pa ostaje u Izracunato, a u Sada ide mjerenje s vremenom
// (SadaKad).
//
// Očitanja koja prognoza izbacuje (sito) ne ulaze, ni automatska iz sata
// koji je sito vodilo kao ručni, jer o njima sito nije sudilo (prosijano).
// U istom satu ručno ima prednost pred automatskim kad je bliže punom
// satu, kad ga je sito uzelo umjesto automatskog, kad je automatsko iz
// kvara ili kad se od ručnog razlikuje više od models.NajveciIspravak
// (prednostUSatuSRucnim).
//
// Kad u zadnja 24 h nema nijednog mjerenja koje prognoza uzima, ili je
// zadnje iz sata u kojem je sito prepoznalo kvar mjernog uređaja (i kvar
// koji lanac uzima), „sada” ostaje broj lanca, a BezMjerenja kaže zašto
// (razlogBezMjerenja). Isto je kad se očitanja ili sito ne daju pročitati.
// Kad je u „sada” mjerenje, a lanac polazi od očitanja uređaja koje je
// sito poslije izbacilo (izdanje starije od oznake kvara), PolaziOdKvara
// kaže zašto. Letva bez očitanja u registru i akumulacija ostaju kakve
// jesu. nastalo je kad je izdanje napravljeno (nastaloIzdanja); nula kad
// se ne zna.
func (h *PrognozeHandler) sadaMjerenjem(ctx context.Context, postaje map[string]models.Station,
	letve []PregledLetve, izdano, nastalo time.Time) {
	if h.readings == nil {
		return
	}
	for i := range letve {
		l := &letve[i]
		racun, ima := l.Sada["vodostaj"]
		st, imaSt := postaje[l.Letva]
		if ima && imaSt && !jeAkumulacija(st) {
			h.sadaLetve(ctx, st, l, racun, izdano, nastalo)
		}
	}
}

// nastaloIzdanja je kad je napravljena zadnja verzija izdanja izdano; nula
// kad za izdanje nema zapisa.
func nastaloIzdanja(c *CitacPrognoza, izdano time.Time) time.Time {
	o, _ := c.OpisIzdanja(izdano)
	return o.Nastalo
}

// sadaLetve upisuje u „sada” letve l zadnje mjerenje koje prognoza uzima,
// ili razlog zašto ga nema (sadaMjerenjem); racun je broj lanca.
func (h *PrognozeHandler) sadaLetve(ctx context.Context, st models.Station, l *PregledLetve, racun float64, izdano, nastalo time.Time) {
	od, do := izdano.Add(-SadaUnatrag), izdano.Add(30*time.Minute)
	sva, p, procjena, err := h.ocitanjaISitoIProcjena(ctx, st, od, do)
	if err != nil {
		l.BezMjerenja = BezMjerenjaNeProvjereno
		return
	}
	uzima := prosijano(prednostUSatuSRucnim(sva, p), p, prognoza.Prosijano.Izbaceno)
	switch z := zadnjeSVodostajem(uzima); {
	case z == nil:
		l.BezMjerenja = h.razlogBezMjerenja(ctx, st, sva, p, procjena, do)
	case p != nil && z.Source != models.ReadingSourceManual && p.UKvaru(z.MeasuredAt):
		l.BezMjerenja = BezMjerenjaKvar
	default:
		l.uzmiMjerenje(*z, racun, izdano)
		l.zapisiPolaziste(sva, p, izdano)
		if x := uredjajUzRucno(sva, *z, p); x != nil {
			l.UredjajNeSlaze = fmt.Sprintf("mjerni uređaj javlja %s cm, ne slaže se s ručnim očitanjem", brojHRf(float64(*x.LevelCm), 0))
		}
		h.polazakOdKvara(ctx, st, l, sva, p, izdano, nastalo)
		if l.PolaziOdKvara != "" {
			// lanac polazi od uređaja, ne od ručnog: natpis o ručnom ne vrijedi
			l.UredjajNeSlaze = ""
			return
		}
		l.StanjeUredjaja = h.stanjeUredjaja(ctx, st, sva, p, *z, izdano)
	}
}

// stanjeUredjaja je rečenica uz mjerenje z u „sada” kad vrijednosti mjernog
// uređaja prognoza ne uzima: pod ručnom oznakom kvara kaže od kada je uređaj u
// kvaru, a inače zašto očitanja uređaja novija od z nisu uzeta. Prazno kad
// se uređaj uzima.
func (h *PrognozeHandler) stanjeUredjaja(ctx context.Context, st models.Station, sva []models.Reading, p *prognoza.Prosijano,
	z models.Reading, izdano time.Time) string {
	if p == nil {
		return ""
	}
	if od, ima := p.OznakaKvaraOd(izdano); ima {
		return BezMjerenjaKvar + " od " + satUpozorenja(od)
	}
	x := zadnjeIzbacenoPoslije(sva, p, &z)
	if x == nil {
		return ""
	}
	switch h.razlogIzbacenog(ctx, st, *x, *p, izdano) {
	case BezMjerenjaCekaRucno:
		return BezMjerenjaCekaRucno
	case BezMjerenjaNeProvjereno:
		return "kasnije vrijednosti mjernog uređaja sad se ne daju provjeriti"
	}
	return "kasnije vrijednosti mjernog uređaja nisu uzete"
}

// polazakOdKvara upisuje u l zašto lanac polazi od očitanja uređaja iz
// kvara (polazniKvar) kad je u „sada” mjerenje, a uz njega izračunati broj;
// inače ništa. Izdanje izdano napravljeno je u trenutku nastalo.
func (h *PrognozeHandler) polazakOdKvara(ctx context.Context, st models.Station, l *PregledLetve, sva []models.Reading,
	p *prognoza.Prosijano, izdano, nastalo time.Time) {
	r, racuna := l.Izracunato["vodostaj"]
	if !racuna || p == nil {
		return
	}
	if x := polazniKvar(sva, *p, izdano, nastalo, r, l.Sada["vodostaj"]); x != nil {
		l.PolaziOdKvara = h.razlogPolaska(ctx, st, *x, *p, izdano.Add(30*time.Minute))
	}
}

// polazniKvar vraća očitanje uređaja iz kvara od kojeg je lanac krenuo, ili
// nil kad polazni broj prognoze odgovara dobrom očitanju iz sata izdanja.
func polazniKvar(sva []models.Reading, p prognoza.Prosijano, izdano, nastalo time.Time, racun, mjereno float64) *models.Reading {
	if dobroUSatuIzdanja(sva, p, izdano, racun) {
		return nil
	}
	return lanacIzKvara(bezKvaraPrijeZdravog(sva, p, izdano, nastalo), p, racun, mjereno)
}

// dobroUSatuIzdanja javlja postoji li u sva dobro očitanje koje pripada satu
// izdanja (najviše pola sata od izdano) i na zaokruženi centimetar odgovara
// polaznom broju prognoze racun.
func dobroUSatuIzdanja(sva []models.Reading, p prognoza.Prosijano, izdano time.Time, racun float64) bool {
	rucni := rucniPoSatu(sva)
	cilj, sat := int(math.Round(racun)), satOcitanjaWeb(izdano)
	return slices.ContainsFunc(sva, func(rd models.Reading) bool {
		return jeDobroUSatuIzdanja(rd, p, rucni, sat, cilj)
	})
}

// jeDobroUSatuIzdanja javlja je li rd dobro očitanje s vodostajem cilj,
// najviše pola sata udaljeno od sata izdanja sat.
func jeDobroUSatuIzdanja(rd models.Reading, p prognoza.Prosijano, rucni map[int64][]int, sat int64, cilj int) bool {
	if rd.LevelCm == nil || *rd.LevelCm != cilj || odPunogSata(rd.MeasuredAt, sat) > 30*time.Minute {
		return false
	}
	return rd.Source == models.ReadingSourceManual || (!p.Rucni(rd.MeasuredAt) && !izKvara(rd, p, rucni))
}

// lanacIzKvara je očitanje mjernog uređaja iz kvara od kojeg je lanac
// krenuo: među automatskim očitanjima koja sito izbacuje, vidi u kvaru ili
// se od ručnog iz svog sata razlikuju više od models.NajveciIspravak, ono
// najbliže broju lanca racun (od jednako bliskih najkasnije), kad je broj
// lanca bliži njemu nego mjerenju u „sada” (mjereno). Gledaju se sva
// očitanja koja se za „sada” čitaju (SadaUnatrag): lanac letvu u sredini
// ispravlja i po očitanju starom do ZaostatakIspravka sati. Tako se polazak
// od kvara vidi i kad je izdanje starije od oznake kvara, kad uređaj kasni,
// kad je poslije stiglo ručno očitanje ili kad je lanac letvu u sredini
// računao od očitanja iz kvara. Nil kad ga nema: skok koji ni lanac nije
// uzeo ne vrijedi, jer je broj lanca tada izračunat i bliži mjerenju.
func lanacIzKvara(sva []models.Reading, p prognoza.Prosijano, racun, mjereno float64) *models.Reading {
	rucni := rucniPoSatu(sva)
	var x *models.Reading
	for i := range sva {
		if rd := &sva[i]; izKvara(*rd, p, rucni) && (x == nil || bliziRacunu(*rd, *x, racun)) {
			x = rd
		}
	}
	if x == nil || math.Abs(float64(*x.LevelCm)-racun) >= math.Abs(mjereno-racun) {
		return nil
	}
	return x
}

// izKvara javlja je li rd očitanje uređaja s vodostajem koje je sito p
// izbacilo ili vidi u kvaru, ili se od ručnog iz svog sata razlikuje više
// od models.NajveciIspravak (rucni, predalekoOdRucnog).
func izKvara(rd models.Reading, p prognoza.Prosijano, rucni map[int64][]int) bool {
	return rd.Source != models.ReadingSourceManual && rd.LevelCm != nil &&
		(p.Izbaceno(rd.MeasuredAt) || p.UKvaru(rd.MeasuredAt) || predalekoOdRucnog(rd, rucni[satOcitanjaWeb(rd.MeasuredAt)]))
}

// uredjajUzRucno je očitanje mjernog uređaja iz sata ručnog očitanja z
// koje se od z razlikuje više od models.NajveciIspravak: lanac polazi od
// ručnog, a uređaj javlja nešto sasvim drugo, pa treba provjeriti oba. Od
// više takvih ono s prednošću u satu (imaPrednost). Nil kad z nije ručno,
// kad takvog nema i kad se ijedno očitanje uređaja iz tog sata s ručnim
// slaže.
func uredjajUzRucno(sva []models.Reading, z models.Reading, p *prognoza.Prosijano) *models.Reading {
	if z.Source != models.ReadingSourceManual || z.LevelCm == nil {
		return nil
	}
	sat := satOcitanjaWeb(z.MeasuredAt)
	var x *models.Reading
	for i := range sva {
		rd := &sva[i]
		if !uredjajUSatu(*rd, sat, p) {
			continue
		}
		if !predalekoOdRucnog(*rd, []int{*z.LevelCm}) {
			return nil // uređaj se u tom satu i slaže s ručnim
		}
		if x == nil || imaPrednost(*rd, *x, sat) {
			x = rd
		}
	}
	return x
}

// uredjajUSatu javlja je li rd očitanje mjernog uređaja s vodostajem iz
// sata sat koje sito p nije izbacilo ni vidi u kvaru. Sat koji sito vodi
// kao ručni ono ne sudi, pa tada natpis stoji i kad je uređaj pod oznakom
// kvara; rečenica je i tada točna.
func uredjajUSatu(rd models.Reading, sat int64, p *prognoza.Prosijano) bool {
	return rd.Source != models.ReadingSourceManual && rd.LevelCm != nil && satOcitanjaWeb(rd.MeasuredAt) == sat &&
		(p == nil || !p.Izbaceno(rd.MeasuredAt) && !p.UKvaru(rd.MeasuredAt))
}

// bezKvaraPrijeZdravog miče očitanja uređaja iz kvara (izKvara) nakon
// kojih je do nastanka izdanja (nastalo) stiglo dobro očitanje iz kasnijeg
// sata: lanac je tada krenuo od tog dobrog, pa broj lanca blizu starog
// kvara znači samo da je voda stigla do njega. Kvar poslije kojeg je dobro
// stiglo tek nakon izdanja ostaje: lanac ga je mogao uzeti. Dobrim se broji
// samo očitanje iz sata prije sata izdanja izdano koje ni upisano ni
// mijenjano nije poslije nastanka: očitanje iz sata izdanja lanac nije
// uzeo kao polazište, a izmijenjeno poslije lanac nije vidio. Uz nulu (ne
// zna se kad je izdanje napravljeno) ne miče ništa.
func bezKvaraPrijeZdravog(sva []models.Reading, p prognoza.Prosijano, izdano, nastalo time.Time) []models.Reading {
	if nastalo.IsZero() {
		return sva
	}
	rucni := rucniPoSatu(sva)
	satIzdanja := satOcitanjaWeb(izdano)
	zadnjiZdrav, ima := int64(0), false
	for _, rd := range sva {
		if sat := satOcitanjaWeb(rd.MeasuredAt); zdravoKojeLanacVidi(rd, p, rucni, satIzdanja, nastalo) && (!ima || sat > zadnjiZdrav) {
			zadnjiZdrav, ima = sat, true
		}
	}
	if !ima {
		return sva
	}
	return slices.DeleteFunc(slices.Clone(sva), func(rd models.Reading) bool {
		return izKvara(rd, p, rucni) && satOcitanjaWeb(rd.MeasuredAt) < zadnjiZdrav
	})
}

// zdravoKojeLanacVidi javlja je li rd dobro očitanje s vodostajem iz sata
// prije sata izdanja satIzdanja koje ni upisano ni mijenjano nije poslije
// nastanka izdanja (nastalo), pa ga je lanac mogao uzeti kao polazište
// (bezKvaraPrijeZdravog)
func zdravoKojeLanacVidi(rd models.Reading, p prognoza.Prosijano, rucni map[int64][]int, satIzdanja int64, nastalo time.Time) bool {
	return rd.LevelCm != nil && satOcitanjaWeb(rd.MeasuredAt) < satIzdanja &&
		!rd.CreatedAt.After(nastalo) && !rd.UpdatedAt.After(nastalo) && !izKvara(rd, p, rucni)
}

// bliziRacunu javlja je li a bliže broju lanca racun od b; od jednako
// bliskih kasnije.
func bliziRacunu(a, b models.Reading, racun float64) bool {
	da, db := math.Abs(float64(*a.LevelCm)-racun), math.Abs(float64(*b.LevelCm)-racun)
	return da < db || da == db && a.MeasuredAt.After(b.MeasuredAt)
}

// Razlozi zbog kojih u „sada” letve stoji broj lanca, a ne mjerenje
// (PregledLetve.BezMjerenja). Alati ih pišu kakvi jesu, a kartica kraće
// (kratkiRazlog).
const (
	BezMjerenja24h            = "u zadnja 24 h nema mjerenja"
	BezMjerenjaProcjena       = "upisana je samo procjena, prognoza je ne uzima"
	BezMjerenjaKvar           = "mjerni uređaj je u kvaru"
	BezMjerenjaCekaRucno      = "vrijednosti mjernog uređaja čekaju ručno očitanje"
	BezMjerenjaKvarICekaRucno = "mjerni uređaj je u kvaru i čeka ručno očitanje"
	BezMjerenjaNeProvjereno   = "mjerenja se sad ne daju provjeriti"
	// BezMjerenjaRazlikaRucno je samo razlog polaska od kvara
	// (PolaziOdKvara): lanac je krenuo od očitanja uređaja koje se od
	// ručnog iz istog sata razlikuje više od models.NajveciIspravak, a
	// program kvar još nije prepoznao.
	BezMjerenjaRazlikaRucno = pomocnik.RazlogRazlikaRucno
)

// razlogBezMjerenja kaže zašto letva u zadnja 24 h nema mjerenja koje
// prognoza uzima, kad su sva očitanja prozora (sva, bez ručnih koja ne
// ulaze) poznata: nema nijednog (ili je upisana samo procjena), zadnje čeka
// ručno očitanje, stanje čekanja se ne da provjeriti, ili ih je sito
// izbacilo kao kvar (ručna oznaka, gornja granica letve, kvar koji
// potvrđuje susjed).
func (h *PrognozeHandler) razlogBezMjerenja(ctx context.Context, st models.Station, sva []models.Reading, p *prognoza.Prosijano, procjena bool, do time.Time) string {
	z := zadnjeSVodostajem(sva)
	if z == nil {
		return razlogBezOcitanja(procjena)
	}
	return h.razlogBezMjerenjaZa(ctx, st, *z, p, do)
}

// razlogBezOcitanja razlikuje prozor bez ikakvog vodostaja od prozora u
// kojem je upisana samo ručna procjena.
func razlogBezOcitanja(procjena bool) string {
	if procjena {
		return BezMjerenjaProcjena
	}
	return BezMjerenja24h
}

// razlogBezMjerenjaZa provjerava je li očitanje z pod ručnom oznakom kvara
// i čeka li ručno očitanje; kad se stanje čekanja ne da pročitati, vraća
// BezMjerenjaNeProvjereno umjesto kvara.
func (h *PrognozeHandler) razlogBezMjerenjaZa(ctx context.Context, st models.Station, z models.Reading, p *prognoza.Prosijano, do time.Time) string {
	stanje, err := h.readings.StanjeIspravkaSGreskom(ctx, st.ID.String(), do)
	if err != nil {
		h.greske.zapisi(time.Now(), "stanje ispravka", "prognoze, stanje ispravka %s: %v", st.Code, err)
		return BezMjerenjaNeProvjereno
	}
	c := stanje.Cekanje()
	ceka := c.Ceka() && satOcitanjaWeb(z.MeasuredAt) >= satOcitanjaWeb(c.Od) // sito čekanje računa od punog sata
	return razlogKvaraICekanja(p != nil && p.OznacenKvar(z.MeasuredAt), ceka)
}

// razlogKvaraICekanja slaže razlog kad očitanje uređaja nije uzeto: kad je
// pod ručnom oznakom kvara i istodobno čeka ručno očitanje, prvo navodi
// kvar, a čekanje dodaje iza njega.
func razlogKvaraICekanja(oznacen, ceka bool) string {
	switch {
	case oznacen && ceka:
		return BezMjerenjaKvarICekaRucno
	case ceka:
		return BezMjerenjaCekaRucno
	}
	return BezMjerenjaKvar
}

// razlogPolaska kaže zašto lanac polazi od očitanja uređaja x
// (lanacIzKvara): kao razlogBezMjerenja, a kad sito x nije izbacilo ni vidi
// u kvaru, nego se samo ne slaže s ručnim, BezMjerenjaRazlikaRucno.
func (h *PrognozeHandler) razlogPolaska(ctx context.Context, st models.Station, x models.Reading, p prognoza.Prosijano, do time.Time) string {
	r := h.razlogBezMjerenja(ctx, st, []models.Reading{x}, &p, false, do)
	if r == BezMjerenjaKvar && !p.Izbaceno(x.MeasuredAt) && !p.UKvaru(x.MeasuredAt) {
		return BezMjerenjaRazlikaRucno
	}
	return r
}

var kratkiRazlozi = map[string]string{
	BezMjerenja24h:            "nema mjerenja 24 h",
	BezMjerenjaProcjena:       "samo procjena",
	BezMjerenjaKvar:           "mjerni uređaj u kvaru",
	BezMjerenjaCekaRucno:      "čeka ručno očitanje",
	BezMjerenjaKvarICekaRucno: "mjerni uređaj u kvaru, čeka ručno očitanje",
	BezMjerenjaNeProvjereno:   "ne da se provjeriti",
}

// kratkiRazlog je razlog bez mjerenja kako stane na karticu letve, i na
// mobitelu
func kratkiRazlog(razlog string) string {
	if k, ima := kratkiRazlozi[razlog]; ima {
		return k
	}
	return razlog
}

// bezMjerenjaRecenica je „nije izmjereno: razlog”, a kad se mjerenja ne
// daju provjeriti „nije provjereno: razlog”: za oblačić profila i izvoz.
func bezMjerenjaRecenica(razlog string) string {
	if razlog == BezMjerenjaNeProvjereno {
		return "nije provjereno: " + razlog
	}
	return "nije izmjereno: " + razlog
}

// bezMjerenjaOblacic je oblačić uz natpis „nije izmjereno”: ne tvrdi da
// broj nije mjerenje kad se to ne da provjeriti.
func bezMjerenjaOblacic(razlog string) string {
	if razlog == BezMjerenjaNeProvjereno {
		return "Nije provjereno: " + razlog + ". Prognoza polazi od ovog broja."
	}
	return "Ovo nije mjerenje vode, nego broj od kojeg prognoza polazi: " + razlog + "."
}

// bezMjerenjaNatpis su dva retka uz „sada” letve kojoj u satu izdanja stoji
// broj lanca jer mjerenja nema: „nije izmjereno” i kratki razlog. Broj ne
// zove izračunatim: kad lanac uzima kvar, to je baš očitanje uređaja.
// Prazno kad je u „sada” mjerenje.
func bezMjerenjaNatpis(l PregledLetve) (naslov, razlog string) {
	switch l.BezMjerenja {
	case "":
		return "", ""
	case BezMjerenjaNeProvjereno:
		return "nije provjereno", kratkiRazlog(l.BezMjerenja)
	}
	return "nije izmjereno", kratkiRazlog(l.BezMjerenja)
}

// uzmiMjerenje upisuje zadnje mjerenje letve u „sada”. Izmjereno u satu
// izdanja (zaokruženo na sat, kao mjerenja na profilu) ostavlja broj lanca
// samo kad se s njim slaže na manje od centimetra; inače i ono ide u
// „sada”, kao mjerenje iz ranijeg sata, da broj lanca ne stoji uz vrijeme
// mjerenja. Izračunati broj pamti se samo kad se od mjerenja razlikuje
// barem za centimetar: vrh lanca koji kasni drži upravo zadnje mjerenje.
func (l *PregledLetve) uzmiMjerenje(z models.Reading, racun float64, izdano time.Time) {
	l.SadaKad, l.SadaRucno = z.MeasuredAt, z.Source == models.ReadingSourceManual
	mjereno := float64(*z.LevelCm)
	razlikuje := math.Abs(racun-mjereno) >= 1
	if math.Round(z.MeasuredAt.Sub(izdano).Hours()) == 0 && !razlikuje {
		return
	}
	if razlikuje {
		l.Izracunato = map[string]float64{"vodostaj": racun}
		if q, ima := l.Sada["protok"]; ima {
			l.Izracunato["protok"] = q
		}
		delete(l.Sada, "protok")
	}
	l.Sada["vodostaj"] = mjereno
	if z.FlowM3s != nil {
		l.Sada["protok"] = *z.FlowM3s
	}
}

// polazisteLanca je broj od kojeg je lanac krenuo u satu izdanja: Izracunato
// kad se od „sada” razlikuje, inače Sada. Promjena prognoze letve broji se
// od njega: kad je „sada” zadnje dobro mjerenje, a lanac je krenuo od
// kvara, razlika prema „sada” bila bi cijeli iznos kvara.
func (l PregledLetve) polazisteLanca(velicina string) (float64, bool) {
	if v, ima := l.Izracunato[velicina]; ima {
		return v, true
	}
	v, ima := l.Sada[velicina]
	return v, ima
}

// zadnjeSVodostajem je najkasnije očitanje s vodostajem; nil kad ga nema.
func zadnjeSVodostajem(rs []models.Reading) *models.Reading {
	var z *models.Reading
	for i := range rs {
		if rs[i].LevelCm != nil && (z == nil || rs[i].MeasuredAt.After(z.MeasuredAt)) {
			z = &rs[i]
		}
	}
	return z
}

// izmjerenoKad je natpis „izmjereno u 18:10” ili „ručno očitanje u 18:10” uz
// „sada” letve koja u satu izdanja nije izmjerena; prazno kad jest ili kad se
// ne zna. Dan se piše samo kad nije dan izdanja.
func izmjerenoKad(l PregledLetve, izdano time.Time) string {
	if l.SadaKad.IsZero() || math.Round(l.SadaKad.Sub(izdano).Hours()) == 0 {
		return ""
	}
	return mjerenjeKad(l, izdano)
}

// mjerenjeKad je kako je i kad mjereno ono što stoji u „sada”.
func mjerenjeKad(l PregledLetve, izdano time.Time) string {
	kako := "izmjereno"
	if l.SadaRucno {
		kako = "ručno očitanje"
	}
	t, iz := l.SadaKad.In(models.Zagreb), izdano.In(models.Zagreb)
	if t.YearDay() != iz.YearDay() || t.Year() != iz.Year() {
		return fmt.Sprintf("%s %d. %d. u %s", kako, t.Day(), int(t.Month()), t.Format("15:04"))
	}
	return kako + " u " + t.Format("15:04")
}

// sadaNatpis je izmjerenoKad za karticu. Kad vrijednosti uređaja prognoza ne
// uzima, piše i uz ručno očitanje iz sata izdanja, da se vidi odakle je broj.
func sadaNatpis(l PregledLetve, izdano time.Time) string {
	if l.StanjeUredjaja != "" && l.SadaRucno {
		return mjerenjeKad(l, izdano)
	}
	return izmjerenoKad(l, izdano)
}

// izracunatoZa je natpis „izračunato za 19:00: 94 cm”: broj koji je lanac
// za sat izdanja izračunao iz uzvodnih letvi; prazno kad ga nema. Kad lanac
// polazi od očitanja iz kvara (PolaziOdKvara), broj nije izračunat, pa piše
// „prognoza polazi od 1.400 cm, mjerni uređaj je u kvaru”.
func izracunatoZa(l PregledLetve, izdano time.Time) string {
	v, ima := l.Izracunato["vodostaj"]
	switch {
	case !ima:
		return ""
	case l.PolaziOdKvara == BezMjerenjaCekaRucno:
		return fmt.Sprintf("prognoza polazi od %s cm, mjerni uređaj čeka ručno očitanje", cmPrognoze(v))
	case l.PolaziOdKvara != "":
		return fmt.Sprintf("prognoza polazi od %s cm, %s", cmPrognoze(v), l.PolaziOdKvara)
	}
	return fmt.Sprintf("izračunato za %s: %s cm", izdano.In(models.Zagreb).Format("15:04"), cmPrognoze(v))
}

// izracunatoOblacic je oblačić uz natpis izracunatoZa. Kad se uređaj ne
// slaže s ručnim, krivo može biti i ručno, pa ne kaže da broj nije
// mjerenje vode.
func izracunatoOblacic(l PregledLetve) string {
	switch l.PolaziOdKvara {
	case BezMjerenjaRazlikaRucno:
		return pomocnik.RecenicaRazlikaRucno
	case "":
		if l.StanjeUredjaja != "" {
			return "Vrijednosti mjernog uređaja prognoza ne uzima, pa je ovaj broj izračunat iz susjednih letvi."
		}
		return "Letva u satu izdanja još nije javila mjerenje. Ovaj broj je izračunat iz letvi uzvodno."
	}
	return "Ovaj broj nije izračunat ni izmjeren: dolazi od očitanja mjernog uređaja, a ono nije mjerenje vode. " +
		"Prognoza polazi od njega."
}

// opisiSada upisuje natpise uz „sada” na kartice letvi (isti redoslijed kao
// letve).
func opisiSada(opisane []LetvaPrognoze, letve []PregledLetve, izdano time.Time) {
	for i := range opisane {
		opisane[i].SadaIzmjereno = sadaNatpis(letve[i], izdano)
		opisane[i].SadaStanjeUredjaja = letve[i].StanjeUredjaja
		opisane[i].SadaIzracunato = izracunatoZa(letve[i], izdano)
		opisane[i].SadaPolazisteV = letve[i].Polaziste
		opisane[i].SadaIzracunatoOblacic = izracunatoOblacic(letve[i])
		opisane[i].SadaOblacic = bezMjerenjaOblacic(letve[i].BezMjerenja)
		opisane[i].SadaBezMjerenja, opisane[i].SadaRazlog = bezMjerenjaNatpis(letve[i])
		opisane[i].SadaRazlogDugi = letve[i].BezMjerenja
		opisane[i].SadaPolaziOdKvara = letve[i].PolaziOdKvara
		// broj i cm u istom retku, i na mobitelu
		opisane[i].SadaUredjaj = strings.Replace(letve[i].UredjajNeSlaze, " cm", "\u00a0cm", 1)
	}
}

// zapisiPolaziste upisuje u Polaziste vodostaj od kojeg je prognoza krenula
// kad je letva u satu izdanja izmjerena, a nijedno dobro očitanje iz tog sata
// nije taj broj: očitanje je poslije ispravljeno ili je stiglo iza izdanja.
// Kad je u „sada” samo noviji broj istog sata (desetminutna očitanja), ne
// upisuje ništa.
func (l *PregledLetve) zapisiPolaziste(sva []models.Reading, p *prognoza.Prosijano, izdano time.Time) {
	v, ima := l.Izracunato["vodostaj"]
	if !ima || izmjerenoKad(*l, izdano) != "" {
		return
	}
	var sito prognoza.Prosijano
	if p != nil {
		sito = *p
	}
	if !dobroUSatuIzdanja(sva, sito, izdano, v) {
		l.Polaziste = &v
	}
}

// napomenaSada su rečenice za izvoz: kojim letvama je u retku „Sada” zadnje
// mjerenje, a ne sat izdanja, kojima ondje stoji broj od kojeg prognoza
// polazi jer mjerenja nema, kojima je mjerenje iz sata izdanja, a prognoza
// polazi od očitanja uređaja, i kojima prognoza uređaj ne uzima.
func napomenaSada(letve []LetvaPrognoze) string {
	var ranije, bez, polazi, uredjaj []string
	for _, x := range letve {
		ime, _ := imeIDrzava(x.Naziv)
		switch {
		case x.SadaRazlogDugi != "":
			bez = append(bez, ime+" ("+x.SadaRazlogDugi+")")
		case x.SadaStanjeUredjaja != "":
			uredjaj = append(uredjaj, ime+": "+strings.Join(neprazno(x.SadaIzmjereno, x.SadaIzracunato, x.SadaStanjeUredjaja), ", "))
		case x.SadaIzmjereno != "":
			d := ime + ": " + x.SadaIzmjereno
			if x.SadaIzracunato != "" {
				d += " (" + x.SadaIzracunato + ")"
			}
			ranije = append(ranije, d)
		case x.SadaPolaziOdKvara != "":
			polazi = append(polazi, ime+" ("+x.SadaPolaziOdKvara+")")
		}
	}
	var b strings.Builder
	if len(ranije) > 0 {
		b.WriteString("\nU satu izdanja nisu izmjerene sve letve, pa je u retku „Sada” zadnje mjerenje. " +
			strings.Join(ranije, "; ") + ".")
	}
	if len(bez) > 0 {
		b.WriteString("\nU retku „Sada” je broj od kojeg prognoza polazi, a ne potvrđeno mjerenje, za letve: " +
			strings.Join(bez, "; ") + ".")
	}
	if len(polazi) > 0 {
		b.WriteString("\nPrognoza polazi od očitanja mjernog uređaja, a ne od mjerenja, za letve: " +
			strings.Join(polazi, "; ") + ".")
	}
	if len(uredjaj) > 0 {
		b.WriteString("\nVrijednosti mjernog uređaja prognoza ne uzima, pa je u retku „Sada” zadnje dobro očitanje. " +
			strings.Join(uredjaj, "; ") + ".")
	}
	return b.String()
}
