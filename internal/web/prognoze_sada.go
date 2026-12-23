package web

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// SadaUnatrag je koliko se unatrag od sata izdanja traži zadnje mjerenje za
// „sada”. Letva koja kasni dulje nema ni prognoze (ZaostatakBezPrognoze).
const SadaUnatrag = 24 * time.Hour

// sadaMjerenjem stavlja u „sada” zadnje mjerenje letve do sata izdanja.
// Letva koja u satu izdanja još nije javila mjerenje ondje u izdanju ima broj
// koji je lanac izračunao iz uzvodnih letvi. Taj broj ne smije izgledati kao
// mjerenje, pa ostaje u Izracunato, a u Sada ide mjerenje s vremenom
// (SadaKad).
//
// Očitanja koja prognoza izbacuje (sito) ne ulaze, a u istom satu ručno ima
// prednost pred automatskim. Kad u zadnja 24 h nema nijednog mjerenja koje
// prognoza uzima, ili je zadnje iz sata u kojem je sito prepoznalo kvar
// mjernog uređaja (i kvar koji lanac uzima), „sada” ostaje broj lanca, a
// BezMjerenja kaže zašto (razlogBezMjerenja). Isto je kad se očitanja ili
// sito ne daju pročitati. Kad je u „sada” mjerenje, a lanac polazi od
// očitanja uređaja koje je sito poslije izbacilo (izdanje starije od
// oznake kvara), PolaziOdKvara kaže zašto. Letva bez očitanja u registru i
// akumulacija ostaju kakve jesu.
func (h *PrognozeHandler) sadaMjerenjem(ctx context.Context, postaje map[string]models.Station,
	letve []PregledLetve, izdano time.Time) {
	if h.readings == nil {
		return
	}
	for i := range letve {
		l := &letve[i]
		racun, ima := l.Sada["vodostaj"]
		st, imaSt := postaje[l.Letva]
		if ima && imaSt && !jeAkumulacija(st) {
			h.sadaLetve(ctx, st, l, racun, izdano)
		}
	}
}

// sadaLetve upisuje u „sada” letve l zadnje mjerenje koje prognoza uzima,
// ili razlog zašto ga nema (sadaMjerenjem); racun je broj lanca.
func (h *PrognozeHandler) sadaLetve(ctx context.Context, st models.Station, l *PregledLetve, racun float64, izdano time.Time) {
	od, do := izdano.Add(-SadaUnatrag), izdano.Add(30*time.Minute)
	sva, p, err := h.ocitanjaISito(ctx, st, od, do)
	if err != nil {
		l.BezMjerenja = BezMjerenjaNeProvjereno
		return
	}
	uzima := bezAutomatskihUzRucno(slices.Clone(sva))
	if p != nil {
		uzima = bezAutomatskih(uzima, p.Izbaceno)
	}
	switch z := zadnjeSVodostajem(uzima); {
	case z == nil:
		l.BezMjerenja = h.razlogBezMjerenja(ctx, st, sva, do)
	case p != nil && z.Source != models.ReadingSourceManual && p.UKvaru(z.MeasuredAt):
		l.BezMjerenja = BezMjerenjaKvar
	default:
		l.uzmiMjerenje(*z, racun, izdano)
		if r, racuna := l.Izracunato["vodostaj"]; racuna && p != nil {
			if x := lanacIzKvara(sva, *p, r); x != nil {
				l.PolaziOdKvara = h.razlogBezMjerenja(ctx, st, []models.Reading{*x}, do)
			}
		}
	}
}

// bezAutomatskihUzRucno miče automatska očitanja iz sati u kojima je i
// ručno: u istom satu ručno ima prednost, a sito sat s ručnim ne gleda kao
// automatski, pa bi automatsko iz kvara prošlo kao mjerenje.
func bezAutomatskihUzRucno(rs []models.Reading) []models.Reading {
	rucni := map[int64]bool{}
	for _, rd := range rs {
		if rd.Source == models.ReadingSourceManual && rd.LevelCm != nil {
			rucni[satOcitanjaWeb(rd.MeasuredAt)] = true
		}
	}
	return slices.DeleteFunc(rs, func(rd models.Reading) bool {
		return rd.Source != models.ReadingSourceManual && rucni[satOcitanjaWeb(rd.MeasuredAt)]
	})
}

// satOcitanjaWeb je puni sat najbliži trenutku t, kao sat očitanja u lancu.
func satOcitanjaWeb(t time.Time) int64 { return int64(math.Round(float64(t.Unix()) / 3600)) }

// lanacIzKvara je zadnje očitanje s vodostajem do izdanja, kad ga
// sito izbacuje ili je u kvaru, a broj lanca racun je baš ono (manje od
// centimetra razlike): lanac tada polazi od očitanja iz kvara, i kad je
// izdanje starije od oznake kvara ili uređaj kasni nekoliko sati. Nil kad
// ga nema; skok koji ni lanac nije uzeo ne vrijedi, jer je broj lanca tada
// izračunat. Ručno očitanje koje je zadnje stoji i u „sada”, pa se od broja
// lanca razlikuje (inače Izracunato ne bi bilo) i ne prođe.
func lanacIzKvara(sva []models.Reading, p prognoza.Prosijano, racun float64) *models.Reading {
	x := zadnjeSVodostajem(sva)
	if x == nil || math.Abs(float64(*x.LevelCm)-racun) >= 1 || !(p.Izbaceno(x.MeasuredAt) || p.UKvaru(x.MeasuredAt)) {
		return nil
	}
	return x
}

// Razlozi zbog kojih u „sada” letve stoji broj lanca, a ne mjerenje
// (PregledLetve.BezMjerenja). Alati ih pišu kakvi jesu, a kartica kraće
// (kratkiRazlog).
const (
	BezMjerenja24h          = "u zadnja 24 h nema mjerenja"
	BezMjerenjaKvar         = "mjerni uređaj je u kvaru"
	BezMjerenjaCekaRucno    = "vrijednosti mjernog uređaja čekaju ručno očitanje"
	BezMjerenjaNeProvjereno = "mjerenja se sad ne daju provjeriti"
)

// razlogBezMjerenja kaže zašto letva u zadnja 24 h nema mjerenja koje
// prognoza uzima, kad su sva očitanja prozora (sva, bez ručnih koja ne
// ulaze) poznata: nema nijednog, zadnje čeka ručno očitanje, ili ih je sito
// izbacilo kao kvar (ručna oznaka, gornja granica letve, kvar koji potvrđuje
// susjed).
func (h *PrognozeHandler) razlogBezMjerenja(ctx context.Context, st models.Station, sva []models.Reading, do time.Time) string {
	z := zadnjeSVodostajem(sva)
	if z == nil {
		return BezMjerenja24h
	}
	if c := h.readings.StanjeIspravka(ctx, st.ID.String(), do).Cekanje(); c.Ceka() && !z.MeasuredAt.Before(c.Od) {
		return BezMjerenjaCekaRucno
	}
	return BezMjerenjaKvar
}

// kratkiRazlog je razlog bez mjerenja kako stane na karticu letve, i na
// mobitelu
func kratkiRazlog(razlog string) string {
	switch razlog {
	case BezMjerenja24h:
		return "nema mjerenja 24 h"
	case BezMjerenjaKvar:
		return "mjerni uređaj u kvaru"
	case BezMjerenjaCekaRucno:
		return "čeka ručno očitanje"
	case BezMjerenjaNeProvjereno:
		return "ne da se provjeriti"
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
	l.SadaKad = z.MeasuredAt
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

// izmjerenoKad je natpis „izmjereno u 18:10” uz „sada” letve koja u satu
// izdanja nije izmjerena; prazno kad jest ili kad se ne zna. Dan se piše
// samo kad nije dan izdanja.
func izmjerenoKad(l PregledLetve, izdano time.Time) string {
	if l.SadaKad.IsZero() || math.Round(l.SadaKad.Sub(izdano).Hours()) == 0 {
		return ""
	}
	t, iz := l.SadaKad.In(models.Zagreb), izdano.In(models.Zagreb)
	if t.YearDay() != iz.YearDay() || t.Year() != iz.Year() {
		return fmt.Sprintf("izmjereno %d. %d. u %s", t.Day(), int(t.Month()), t.Format("15:04"))
	}
	return "izmjereno u " + t.Format("15:04")
}

// izracunatoZa je natpis „izračunato za 19:00: 94 cm”: broj koji je lanac
// za sat izdanja izračunao iz uzvodnih letvi; prazno kad ga nema. Kad lanac
// polazi od očitanja iz kvara (PolaziOdKvara), broj nije izračunat, pa piše
// „prognoza polazi od 1400 cm, mjerni uređaj je u kvaru”.
func izracunatoZa(l PregledLetve, izdano time.Time) string {
	v, ima := l.Izracunato["vodostaj"]
	switch {
	case !ima:
		return ""
	case l.PolaziOdKvara == BezMjerenjaCekaRucno:
		return fmt.Sprintf("prognoza polazi od %s cm, mjerni uređaj čeka ručno očitanje", brojHRf(v, 0))
	case l.PolaziOdKvara != "":
		return fmt.Sprintf("prognoza polazi od %s cm, %s", brojHRf(v, 0), l.PolaziOdKvara)
	}
	return fmt.Sprintf("izračunato za %s: %s cm", izdano.In(models.Zagreb).Format("15:04"), brojHRf(v, 0))
}

// izracunatoOblacic je oblačić uz natpis izracunatoZa
func izracunatoOblacic(l PregledLetve) string {
	if l.PolaziOdKvara != "" {
		return "Ovaj broj nije izračunat ni izmjeren: to je očitanje mjernog uređaja od kojeg prognoza polazi, " +
			"a ono nije mjerenje vode."
	}
	return "Letva u satu izdanja još nije javila mjerenje. Ovaj broj je izračunat iz letvi uzvodno."
}

// opisiSada upisuje natpise uz „sada” na kartice letvi (isti redoslijed kao
// letve).
func opisiSada(opisane []LetvaPrognoze, letve []PregledLetve, izdano time.Time) {
	for i := range opisane {
		opisane[i].SadaIzmjereno = izmjerenoKad(letve[i], izdano)
		opisane[i].SadaIzracunato = izracunatoZa(letve[i], izdano)
		opisane[i].SadaIzracunatoOblacic = izracunatoOblacic(letve[i])
		opisane[i].SadaOblacic = bezMjerenjaOblacic(letve[i].BezMjerenja)
		opisane[i].SadaBezMjerenja, opisane[i].SadaRazlog = bezMjerenjaNatpis(letve[i])
		opisane[i].SadaRazlogDugi = letve[i].BezMjerenja
		opisane[i].SadaPolaziOdKvara = letve[i].PolaziOdKvara
	}
}

// napomenaSada su rečenice za izvoz: kojim letvama je u retku „Sada” zadnje
// mjerenje, a ne sat izdanja, i kojima ondje stoji broj od kojeg prognoza
// polazi jer mjerenja nema.
func napomenaSada(letve []LetvaPrognoze) string {
	var ranije, bez []string
	for _, x := range letve {
		ime, _ := imeIDrzava(x.Naziv)
		switch {
		case x.SadaRazlogDugi != "":
			bez = append(bez, ime+" ("+x.SadaRazlogDugi+")")
		case x.SadaIzmjereno != "":
			d := ime + ": " + x.SadaIzmjereno
			if x.SadaIzracunato != "" {
				d += " (" + x.SadaIzracunato + ")"
			}
			ranije = append(ranije, d)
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
	return b.String()
}
