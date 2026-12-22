package web

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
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
// Očitanja koja prognoza izbacuje (sito) ne ulaze. Kad je zadnje mjerenje iz
// sata u kojem je sito prepoznalo kvar mjernog uređaja, i kvar koji lanac
// uzima, „sada” ostaje broj lanca: očitanje iz kvara nije mjerenje vode.
// Isto je kad letva u zadnja 24 h nema mjerenja; tada BezMjerenja kaže
// zašto, da se broj lanca ne pokaže kao mjerenje.
// Letva bez očitanja u registru i akumulacija ostaju kakve jesu.
func (h *PrognozeHandler) sadaMjerenjem(ctx context.Context, postaje map[string]models.Station,
	letve []PregledLetve, izdano time.Time) {
	if h.readings == nil {
		return
	}
	od, do := izdano.Add(-SadaUnatrag), izdano.Add(30*time.Minute)
	for i := range letve {
		l := &letve[i]
		racun, ima := l.Sada["vodostaj"]
		st, imaSt := postaje[l.Letva]
		if !ima || !imaSt || jeAkumulacija(st) {
			continue
		}
		rs, err := h.mjerenja(ctx, st, od, do)
		if err != nil {
			continue
		}
		switch z := zadnjeSVodostajem(rs); {
		case z == nil:
			l.BezMjerenja = BezMjerenja24h
		case h.izKvara(ctx, st, *z, od, do):
			l.BezMjerenja = BezMjerenjaKvar
		default:
			l.uzmiMjerenje(*z, racun, izdano)
		}
	}
}

// Razlozi zbog kojih u „sada” letve stoji broj lanca, a ne mjerenje
// (PregledLetve.BezMjerenja).
const (
	BezMjerenja24h  = "u zadnja 24 h nema mjerenja"
	BezMjerenjaKvar = "mjerni uređaj je u kvaru"
)

// bezMjerenjaNatpis je natpis uz „sada” letve kojoj u satu izdanja stoji
// broj lanca jer mjerenja nema; prazno kad je u „sada” mjerenje
func bezMjerenjaNatpis(l PregledLetve) string {
	if l.BezMjerenja == "" {
		return ""
	}
	return "izračunato, " + l.BezMjerenja
}

// izKvara javlja je li očitanje z letve iz sata u kojem je sito prepoznalo
// kvar mjernog uređaja (mjerenjaBezKvara ga nema). Kad se to ne da
// provjeriti, kaže da jest.
func (h *PrognozeHandler) izKvara(ctx context.Context, st models.Station, z models.Reading, od, do time.Time) bool {
	bez, err := h.mjerenjaBezKvara(ctx, st, od, do)
	return err != nil || !slices.ContainsFunc(bez, func(rd models.Reading) bool { return rd.MeasuredAt.Equal(z.MeasuredAt) })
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
// za sat izdanja izračunao iz uzvodnih letvi; prazno kad ga nema.
func izracunatoZa(l PregledLetve, izdano time.Time) string {
	v, ima := l.Izracunato["vodostaj"]
	if !ima {
		return ""
	}
	return fmt.Sprintf("izračunato za %s: %s cm", izdano.In(models.Zagreb).Format("15:04"), brojHRf(v, 0))
}

// opisiSada upisuje natpise uz „sada” na kartice letvi (isti redoslijed kao
// letve).
func opisiSada(opisane []LetvaPrognoze, letve []PregledLetve, izdano time.Time) {
	for i := range opisane {
		opisane[i].SadaIzmjereno = izmjerenoKad(letve[i], izdano)
		opisane[i].SadaIzracunato = izracunatoZa(letve[i], izdano)
		opisane[i].SadaBezMjerenja = bezMjerenjaNatpis(letve[i])
	}
}

// napomenaSada je rečenica za izvoz: kojim letvama je u retku „Sada” zadnje
// mjerenje, a ne sat izdanja.
func napomenaSada(letve []LetvaPrognoze) string {
	var dijelovi []string
	for _, x := range letve {
		if x.SadaIzmjereno == "" {
			continue
		}
		ime, _ := imeIDrzava(x.Naziv)
		d := ime + ": " + x.SadaIzmjereno
		if x.SadaIzracunato != "" {
			d += " (" + x.SadaIzracunato + ")"
		}
		dijelovi = append(dijelovi, d)
	}
	if len(dijelovi) == 0 {
		return ""
	}
	return "\nU satu izdanja nisu izmjerene sve letve, pa je u retku „Sada” zadnje mjerenje. " +
		strings.Join(dijelovi, "; ") + "."
}
