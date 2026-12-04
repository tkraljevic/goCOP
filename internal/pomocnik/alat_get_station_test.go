package pomocnik

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gocop/internal/models"
)

// lazneKrajnosti su izmišljene krajnosti po šifri letve; protok uz
// očitanje je zadani, a zapamti koje je očitanje dobio
type lazneKrajnosti struct {
	protok    *ProtokOcitanja
	krajnosti map[string]KrajnostiLetve
	uz        *models.Reading
}

func (l *lazneKrajnosti) Protok(_ context.Context, _ models.Station, rd models.Reading) *ProtokOcitanja {
	l.uz = &rd
	return l.protok
}

func (l *lazneKrajnosti) Krajnosti(_ context.Context, st models.Station) KrajnostiLetve {
	return l.krajnosti[st.Code]
}

// servisSKrajnostima je servis s alatima očitanja i zadanim krajnostima
func (o *okolinaOcitanja) servisSKrajnostima(t *testing.T, k Krajnosti) *Servis {
	t.Helper()
	iz := o.izvori(nil)
	iz.Krajnosti = k
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Alati: AlatiOcitanja(iz)})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// get_station u jednom pozivu: zadnji vodostaj s protokom, najviši i
// najniži izmjereni s protokom istog dana, najveći i najmanji protok.
// Brojevi su izmišljeni.
func TestGetStationSadaIKrajnosti(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	q := 1234.5
	kr := &lazneKrajnosti{protok: &ProtokOcitanja{M3s: 87.654}, krajnosti: map[string]KrajnostiLetve{
		"p-ravnica": {
			Najvisi:   &KrajnostVodostaja{Cm: 612, Dan: "2014-09-15", Izvor: "proba", Odakle: "arhiva", Q: &q},
			Najnizi:   &KrajnostVodostaja{Cm: -42, Dan: "2003-08-20", Izvor: "proba", Odakle: "arhiva"},
			NajveciQ:  &KrajnostProtoka{M3s: 1301.4, Dan: "2014-09-16", Izvor: "proba"},
			NajmanjiQ: &KrajnostProtoka{M3s: 3.14159, Dan: "2003-08-21", Izvor: "proba"}},
		"p-brdo": {Najvisi: &KrajnostVodostaja{Cm: 180, Dan: "2026-02-01", Odakle: "očitanja"}, EvidencijaOd: "1. 1. 2026."},
	}}
	s := o.servisSKrajnostima(t, kr)
	k := izmisljeni("aanic", vodocuvar())

	l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`)
	if l.Now == nil || l.Now.LevelCm != 420 || l.Now.Source != IzvorRucno || !l.Now.At.Equal(o.rucno.MeasuredAt) ||
		l.Now.FlowM3s == nil || *l.Now.FlowM3s != 87.7 || l.Now.FlowHow != ProtokIzKrivulje {
		t.Errorf("sada %+v", l.Now)
	}
	if kr.uz == nil || kr.uz.ID != o.rucno.ID {
		t.Errorf("protok je tražen uz %+v, a ne uz zadnje očitanje", kr.uz)
	}
	if l.Highest == nil || *l.Highest != (VodostajJa{LevelCm: 612, Date: "2014-09-15", Source: "proba", From: "arhiva", FlowM3s: l.Highest.FlowM3s}) ||
		l.Highest.FlowM3s == nil || *l.Highest.FlowM3s != 1235 {
		t.Errorf("najviši %+v", l.Highest)
	}
	if l.Lowest == nil || l.Lowest.LevelCm != -42 || l.Lowest.FlowM3s != nil {
		t.Errorf("najniži %+v: bez izmjerenog protoka toga dana protoka nema", l.Lowest)
	}
	if l.HighestFlow == nil || *l.HighestFlow != (ProtokNizJa{FlowM3s: 1301, Date: "2014-09-16", Source: "proba"}) ||
		l.LowestFlow == nil || l.LowestFlow.FlowM3s != 3.14 || l.ExtremesNote != "" {
		t.Errorf("protoci %+v %+v, napomena %q", l.HighestFlow, l.LowestFlow, l.ExtremesNote)
	}
	if l.Record == nil || *l.Record.Cm != 650 {
		t.Errorf("rekord iz registra ostaje: %+v", l.Record)
	}
	surovo, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	for _, zabranjeno := range []string{"odsje", "raspon", "coef", "range"} { // krivulja nikad u odgovor
		if strings.Contains(strings.ToLower(string(surovo)), zabranjeno) {
			t.Errorf("u odgovoru je %q", zabranjeno)
		}
	}

	// letva bez arhive: krajnosti iz kratke evidencije, uz napomenu
	kr.protok = &ProtokOcitanja{M3s: 4.5, Izvan: true}
	brdo := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-brdo"}`)
	if brdo.Now == nil || brdo.Now.FlowHow != ProtokIzvanKrivulje || *brdo.Now.FlowM3s != 4.5 ||
		brdo.Highest == nil || brdo.Lowest != nil || !strings.Contains(brdo.ExtremesNote, "1. 1. 2026.") {
		t.Errorf("Brdo %+v %+v %q", brdo.Now, brdo.Highest, brdo.ExtremesNote)
	}
	// izmjereni protok uz očitanje
	kr.protok = &ProtokOcitanja{M3s: 12.5, Izmjeren: true}
	if l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`); l.Now.FlowHow != ProtokIzmjeren || *l.Now.FlowM3s != 12.5 {
		t.Errorf("izmjereni protok %+v", l.Now)
	}
	// bez protoka i bez krajnosti: napomena da nisu poznate
	kr.protok = nil
	tiho := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-tiho"}`)
	if tiho.Now != nil || tiho.Highest != nil || tiho.ExtremesNote != napomenaBezKrajnosti {
		t.Errorf("Tiho %+v %q", tiho.Now, tiho.ExtremesNote)
	}
	daleko := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"q-daleko"}`)
	if daleko.Now == nil || daleko.Now.FlowM3s != nil || daleko.Now.FlowHow != "" {
		t.Errorf("Daleko bez protoka %+v", daleko.Now)
	}
}

// Čvor bez stranica letve: sadašnji vodostaj ima, protoka i krajnosti nema,
// a napomena to kaže
func TestGetStationBezKrajnosti(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	l := pozovi[LetvaJa](t, o.servis(t, nil), izmisljeni("aanic", vodocuvar()), "get_station", `{"station":"p-ravnica"}`)
	if l.Now == nil || l.Now.LevelCm != 420 || l.Now.FlowM3s != nil || l.Highest != nil || l.ExtremesNote != napomenaBezKrajnosti {
		t.Errorf("bez krajnosti %+v %q", l.Now, l.ExtremesNote)
	}
}

func TestZaokruziProtok(t *testing.T) {
	for q, ocekivano := range map[float64]float64{1234.5: 1235, 87.654: 87.7, 3.14159: 3.14, -0.456: -0.46, 0: 0} {
		if z := zaokruziProtok(q); z != ocekivano {
			t.Errorf("%v → %v, očekivano %v", q, z, ocekivano)
		}
	}
}
