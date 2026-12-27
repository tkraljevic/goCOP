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
			NajmanjiQ: &KrajnostProtoka{M3s: 3.14159, Dan: "2003-08-21", Izvor: "proba"},
			NizOd:     "1990-01-01", NizDo: "2026-03-01", OcitanjaOd: "2025-06-01", ProtokOd: "1995-01-01", ProtokDo: "2026-02-28"},
		"p-brdo": {Najvisi: &KrajnostVodostaja{Cm: 180, Dan: "2026-02-01", Odakle: "očitanja"}, OcitanjaOd: "2026-01-01", Izostavljeno: "Izostavljeno je 12 očitanja koja su kvar mjernog uređaja."},
	}}
	s := o.servisSKrajnostima(t, kr)
	k := izmisljeni("aanic", vodocuvar())

	l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`)
	if l.Latest == nil || l.Latest.LevelCm == nil || *l.Latest.LevelCm != 420 || l.Latest.Source != IzvorRucno || !l.Latest.At.Equal(o.rucno.MeasuredAt) ||
		l.Latest.FlowM3s == nil || *l.Latest.FlowM3s != 88 || l.Latest.FlowHow != ProtokIzKrivulje {
		t.Errorf("zadnje %+v", l.Latest)
	}
	if l.Latest.AgeHours != 2 || l.Latest.Stale {
		t.Errorf("očitanje od prije 2 h ne kasni: %+v", l.Latest)
	}
	// prethodno je sat prije, pa ni promjene za 24 h ni trenda: to kažu riječi
	if l.Latest.Trend != trendNepoznat || l.Latest.TrendBasis != nemaTrendaOcitan || l.Latest.Change24hCm != nil ||
		l.Latest.Change24hUnknown != nemaDanPrije {
		t.Errorf("tijek %+v", l.Latest.TijekJa)
	}
	// 420 cm: redovna obrana (400) dosegnuta za 20 cm, do izvanredne (500) 80 cm
	if v := l.VsThresholds; v == nil || *v.LevelCm != 420 || v.Reached != "prag redovne obrane" || *v.AboveReachedCm != 20 ||
		v.Next != "prag izvanredne obrane" || *v.NextCm != 500 || *v.ToNextCm != 80 || v.Note != "" {
		t.Errorf("prema pragovima %+v", l.VsThresholds)
	}
	if kr.uz == nil || kr.uz.ID != o.rucno.ID {
		t.Errorf("protok je tražen uz %+v, a ne uz zadnje očitanje", kr.uz)
	}
	// razdoblje od početka niza do zadnjeg očitanja (10. 3.), kasnijeg od kraja niza
	razdoblje := "u nizu od 1. 1. 1990. do 10. 3. 2026."
	if l.Highest == nil || *l.Highest != (VodostajJa{LevelCm: 612, Date: "2014-09-15", Period: razdoblje, Source: "proba", From: "arhiva", FlowM3s: l.Highest.FlowM3s}) ||
		l.Highest.FlowM3s == nil || *l.Highest.FlowM3s != 1235 {
		t.Errorf("najviši %+v", l.Highest)
	}
	if l.Lowest == nil || l.Lowest.LevelCm != -42 || l.Lowest.FlowM3s != nil || l.Lowest.Period != razdoblje {
		t.Errorf("najniži %+v: bez izmjerenog protoka toga dana protoka nema", l.Lowest)
	}
	razdobljeQ := "u nizu od 1. 1. 1995. do 28. 2. 2026."
	if l.HighestFlow == nil || *l.HighestFlow != (ProtokNizJa{FlowM3s: 1301, Date: "2014-09-16", Period: razdobljeQ, Source: "proba"}) ||
		l.LowestFlow == nil || l.LowestFlow.FlowM3s != 3.1 || l.LowestFlow.Period != razdobljeQ || l.ExtremesNote != "" {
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
	// imena polja koja model čita: zadnje očitanje je latest, a ne now
	for kljuc, treba := range map[string]bool{`"latest":`: true, `"period":`: true, `"now":`: false} {
		if strings.Contains(string(surovo), kljuc) != treba {
			t.Errorf("ključ %s u odgovoru: %v, očekivano %v", kljuc, !treba, treba)
		}
	}

	// letva bez arhive: krajnosti iz očitanja, a razdoblje kaže otkad do
	// zadnjeg očitanja (8. 3. po našem vremenu); napomena kaže koliko je
	// očitanja izostavljeno kao kvar mjernog uređaja
	kr.protok = &ProtokOcitanja{M3s: 4.5, Izvan: true}
	brdo := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-brdo"}`)
	if brdo.Latest == nil || brdo.Latest.FlowHow != ProtokIzvanKrivulje || *brdo.Latest.FlowM3s != 4.5 ||
		brdo.Highest == nil || brdo.Highest.Period != "u očitanjima od 1. 1. 2026. do 8. 3. 2026." || brdo.Lowest != nil ||
		brdo.ExtremesNote != "Izostavljeno je 12 očitanja koja su kvar mjernog uređaja." {
		t.Errorf("Brdo %+v %+v %q", brdo.Latest, brdo.Highest, brdo.ExtremesNote)
	}
	// očitanje od prije 40 h kasni, kao u get_latest_readings
	if brdo.Latest.AgeHours != 40 || !brdo.Latest.Stale {
		t.Errorf("Brdo: očitanje od prije 40 h kasni: %+v", brdo.Latest)
	}
	// izmjereni protok uz očitanje
	kr.protok = &ProtokOcitanja{M3s: 12.5, Izmjeren: true}
	if l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`); l.Latest.FlowHow != ProtokIzmjeren || *l.Latest.FlowM3s != 13 {
		t.Errorf("izmjereni protok %+v", l.Latest)
	}
	// bez protoka i bez krajnosti: napomena da nisu poznate
	kr.protok = nil
	tiho := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-tiho"}`)
	if tiho.Latest != nil || tiho.Highest != nil || tiho.ExtremesNote != napomenaBezKrajnosti {
		t.Errorf("Tiho %+v %q", tiho.Latest, tiho.ExtremesNote)
	}
	daleko := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"q-daleko"}`)
	if daleko.Latest == nil || daleko.Latest.FlowM3s != nil || daleko.Latest.FlowHow != "" {
		t.Errorf("Daleko bez protoka %+v", daleko.Latest)
	}
}

// Čvor bez stranica letve: sadašnji vodostaj ima, protoka i krajnosti nema,
// a napomena to kaže
func TestGetStationBezKrajnosti(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	l := pozovi[LetvaJa](t, o.servis(t, nil), izmisljeni("aanic", vodocuvar()), "get_station", `{"station":"p-ravnica"}`)
	if l.Latest == nil || l.Latest.LevelCm == nil || *l.Latest.LevelCm != 420 || l.Latest.FlowM3s != nil || l.Highest != nil || l.ExtremesNote != napomenaBezKrajnosti {
		t.Errorf("bez krajnosti %+v %q", l.Latest, l.ExtremesNote)
	}
}

// Razdoblje krajnosti: kasniji od dva dana (prazan se ne bira) i datum
// napisan po hrvatski; ono što nije datum ostaje kako jest
func TestRazdobljeDaniIDatum(t *testing.T) {
	for _, sl := range []struct{ a, b, kasniji string }{
		{"", "2026-10-24", "2026-10-24"},
		{"2026-10-24", "2026-11-01", "2026-11-01"},
		{"2026-11-01", "2026-10-24", "2026-11-01"},
	} {
		if g := kasnijiDan(sl.a, sl.b); g != sl.kasniji {
			t.Errorf("kasnijiDan(%q, %q) = %q, želim %q", sl.a, sl.b, g, sl.kasniji)
		}
	}
	if g := datumHR("2026-10-24"); g != "24. 10. 2026." {
		t.Errorf("datumHR: %q", g)
	}
	if g := datumHR("nije datum"); g != "nije datum" {
		t.Errorf("datumHR bez datuma: %q", g)
	}
}

// Niz s preračunatim dijelom: najviši i najniži ostaju izmjereni, s
// razdobljem izmjerenog, a preračunate krajnosti idu u zasebna polja s
// letvom s koje su preračunate i napomenom. Letva bez preračuna tih polja
// nema. Letve i brojevi su izmišljeni.
func TestGetStationPreracunato(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	kr := &lazneKrajnosti{krajnosti: map[string]KrajnostiLetve{
		"p-ravnica": {
			Najvisi: &KrajnostVodostaja{Cm: 612, Dan: "2013-06-14", Izvor: "proba", Odakle: "arhiva"},
			Najnizi: &KrajnostVodostaja{Cm: -42, Dan: "2003-08-20", Izvor: "proba", Odakle: "arhiva"},
			NizOd:   "2001-01-01", NizDo: "2026-03-01",
			PreracunVodostaja: &PreracunNiza{Od: "1901-01-01", Do: "2000-12-31",
				Najvisi: &KrajnostPreracuna{Vrijednost: 655.4, Dan: "1965-06-20", Izvor: "preracun-p-brdo"},
				Najnizi: &KrajnostPreracuna{Vrijednost: -80, Dan: "1947-10-01", Izvor: "preracun-mohacs-izvan"}},
			PreracunProtoka: &PreracunNiza{Od: "1950-01-01", Do: "2000-12-31",
				Najvisi: &KrajnostPreracuna{Vrijednost: 1876.2, Dan: "1965-06-21", Izvor: "preracun-hq"},
				Najnizi: &KrajnostPreracuna{Vrijednost: 2.345, Dan: "1947-10-02", Izvor: "preracun-hq-izvan"}}},
	}}
	s := o.servisSKrajnostima(t, kr)
	k := izmisljeni("aanic", vodocuvar())

	l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`)
	if l.Highest == nil || l.Highest.LevelCm != 612 || l.Highest.Period != "u nizu od 1. 1. 2001. do 10. 3. 2026." {
		t.Errorf("najviši izmjereni %+v", l.Highest)
	}
	vodostaj := "preračunato od 1. 1. 1901. do 31. 12. 2000."
	if l.HighestReconstructed == nil || *l.HighestReconstructed != (PreracunVodostajaJa{LevelCm: 655,
		PreracunJa: PreracunJa{Date: "1965-06-20", FromStation: "Brdo", Period: vodostaj, Note: napomenaSaSusjedne}}) {
		t.Errorf("najviši preračunati %+v", l.HighestReconstructed)
	}
	if l.LowestReconstructed == nil || *l.LowestReconstructed != (PreracunVodostajaJa{LevelCm: -80,
		PreracunJa: PreracunJa{Date: "1947-10-01", FromStation: "Mohacs", Period: vodostaj, Note: napomenaSaSusjedne + napomenaIzvanOdnosa}}) {
		t.Errorf("najniži preračunati %+v", l.LowestReconstructed)
	}
	protok := "preračunato od 1. 1. 1950. do 31. 12. 2000."
	if l.HighestFlowReconstructed == nil || *l.HighestFlowReconstructed != (PreracunProtokaJa{FlowM3s: 1876,
		PreracunJa: PreracunJa{Date: "1965-06-21", Period: protok, Note: napomenaIzKrivulje}}) ||
		l.LowestFlowReconstructed == nil || l.LowestFlowReconstructed.FlowM3s != 2.3 ||
		l.LowestFlowReconstructed.Note != napomenaIzKrivulje+napomenaIzvanKrivulj || l.LowestFlowReconstructed.FromStation != "" {
		t.Errorf("protoci preračunati %+v %+v", l.HighestFlowReconstructed, l.LowestFlowReconstructed)
	}

	// preračun bez najnižeg (akumulacija, elektrana): samo najviši
	jedan := &KrajnostPreracuna{Vrijednost: 12.5, Dan: "1980-04-01", Izvor: "preracun-p-brdo"}
	kr.krajnosti["p-ravnica"] = KrajnostiLetve{NizOd: "2001-01-01", NizDo: "2026-03-01",
		PreracunVodostaja: &PreracunNiza{Od: "1980-01-01", Do: "2000-12-31", Najvisi: jedan},
		PreracunProtoka:   &PreracunNiza{Od: "1980-01-01", Do: "2000-12-31", Najvisi: jedan}}
	akumulacija := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`)
	if akumulacija.HighestReconstructed == nil || akumulacija.LowestReconstructed != nil ||
		akumulacija.HighestFlowReconstructed == nil || akumulacija.LowestFlowReconstructed != nil {
		t.Errorf("bez najnižeg %+v %+v", akumulacija.LowestReconstructed, akumulacija.LowestFlowReconstructed)
	}

	// samo izmjereno: polja preračuna nema ni u odgovoru
	kr.krajnosti["p-ravnica"] = KrajnostiLetve{Najvisi: &KrajnostVodostaja{Cm: 612, Dan: "2013-06-14", Odakle: "arhiva"},
		NizOd: "2001-01-01", NizDo: "2026-03-01"}
	bez := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`)
	surovo, err := json.Marshal(bez)
	if err != nil {
		t.Fatal(err)
	}
	if bez.Highest == nil || strings.Contains(string(surovo), "reconstructed") {
		t.Errorf("bez preračuna: %s", surovo)
	}
}

// Naziv susjedne letve koja se ne da pročitati piše se šifrom, a odgovor
// alata ostaje.
func TestImeLetveKadSeNeDaProcitati(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	iz := IzvoriOcitanja{Letve: o.letve}
	ctx := context.Background()
	if ime := iz.imeLetve(ctx, "p-ravnica"); ime != "Ravnica" {
		t.Errorf("poznata letva: %q", ime)
	}
	if _, err := o.baza.Exec(`ALTER TABLE section_stations RENAME TO section_stations_negdje`); err != nil {
		t.Fatal(err)
	}
	if ime := iz.imeLetve(ctx, "p-ravnica"); ime != "P-ravnica" {
		t.Errorf("letva koja se ne da pročitati: %q", ime)
	}
	if ime := iz.imeLetve(ctx, ""); ime != "" {
		t.Errorf("bez šifre: %q", ime)
	}
}
