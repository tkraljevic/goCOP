package pomocnik

import (
	"context"
	"errors"
	"testing"
	"time"
)

// lazneSkupine vraćaju zadane skupine i pamte za koje su izdanje pitane
type lazneSkupine struct {
	s      []SkupinaTudih
	greska error
	izdano time.Time
}

func (l *lazneSkupine) Skupine(_ context.Context, izdano time.Time) ([]SkupinaTudih, error) {
	l.izdano = izdano
	return l.s, l.greska
}

// servisSkupina je servis s alatima prognoze i zadanim skupinama
func (o *okolinaOcitanja) servisSkupina(t *testing.T, p Prognoze, s SkupineTudih) *Servis {
	t.Helper()
	sat := func() time.Time { return izdanoProbe.Add(time.Hour) }
	sv, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza),
		Alati: AlatiPrognoze(IzvoriPrognoze{Letve: o.letve, Prognoze: p, Sat: sat, Skupine: s})})
	if err != nil {
		t.Fatal(err)
	}
	return sv
}

// compare_forecasts bez letve: skupine po danima u 7 h, s rečenicom koja je
// prognoza viša, preračunom na drugu obalu, rečenicom o prenesenoj
// prognozi i o vremenu dolaska vala. Letve i brojevi su izmišljeni.
func TestCompareForecastsSkupine(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	sat := func(h int) time.Time { return izdanoProbe.Add(time.Duration(h) * time.Hour) }
	lp := &laznaPrognoza{svih: []LetvaUIzdanju{{Letva: "p-ravnica", Izdanje: valIzdanja()}}, tude: []TudaPrognoza{
		{Izvor: "hidmet.gov.rs", Oznaka: "RS", Naslov: "Srpska",
			UIzdanju: &TudeIzdanje{Izdano: sat(-19), Tocke: []TudaTocka{{Kad: sat(24), Cm: 200}, {Kad: sat(48), Cm: 300}}},
			Poslije:  &TudeIzdanje{Izdano: sat(2), Tocke: []TudaTocka{{Kad: sat(24), Cm: 284}}}},
		{Izvor: "x", Oznaka: "XX", UIzdanju: &TudeIzdanje{Izdano: sat(-1), Tocke: []TudaTocka{{Kad: sat(72), Cm: 304}}}},
	}}
	od, do := sat(-30), sat(-1)
	ls := &lazneSkupine{s: []SkupinaTudih{
		{Letve: []LetvaSkupine{
			{Letva: "p-ravnica", DrugaObala: "p-brdo", ImeDruge: "Brdo",
				NaDrugu: RazlikaObale{Cm: 21, Sati: 30, Rasap: 1.24, Od: od, Do: do, Ima: true}},
			{Letva: "p-brdo", PrenesenoS: []string{"Ravnica"}, DrugaObala: "p-ravnica", ImeDruge: "Ravnica",
				NaDrugu: RazlikaObale{Cm: -21, Sati: 30, Ima: true}}, {Letva: "nema-je"}}},
		{Letve: []LetvaSkupine{{Letva: "p-tiho", DrugaObala: "p-brdo", ImeDruge: "Brdo", NaDrugu: RazlikaObale{Sati: 3}}}},
	}}
	s := o.servisSkupina(t, lp, ls)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorSkupina](t, s, k, "compare_forecasts", `{}`)
	if !ls.izdano.Equal(izdanoProbe) || !out.Issue.IssuedAt.Equal(izdanoProbe) || len(out.Groups) != 2 || out.Note != "" {
		t.Fatalf("skupine: %+v, izdanje %v", out, ls.izdano)
	}
	g := out.Groups[0]
	if len(g.Group) != 2 || g.Group[0] != "Ravnica" || g.Group[1] != "Brdo" || len(g.Compared) != 2 {
		t.Fatalf("prva skupina: %+v", g)
	}
	r := g.Compared[0]
	if r.Station != "Ravnica" || r.Code != "p-ravnica" || r.Note != "" ||
		r.OtherBank == nil || *r.OtherBank.AddCm != 21 || *r.OtherBank.SpreadCm != 1.2 || r.OtherBank.Hours != 30 ||
		!r.OtherBank.To.Equal(do) || r.OtherBank.Station != "Brdo" || r.OtherBank.Note != "Tuđa prognoza preračunata je i na "+
		"letvu preko puta, Brdo: dodano je +21 cm. To je uobičajena razlika vodostaja tih dviju letava za 30 zajedničkih sati u zadnjih 14 dana." {
		t.Errorf("Ravnica: %+v %+v", r, r.OtherBank)
	}
	if len(r.Days) != 3 || len(r.Days[0].Foreign) != 1 || len(r.Days[2].Foreign) != 1 {
		t.Fatalf("dani: %+v", r.Days)
	}
	d1, d2, d3 := r.Days[0].Foreign[0], r.Days[1].Foreign[0], r.Days[2].Foreign[0]
	if d1.LevelCm != 284 || d1.IssuedAt != nil || *d1.MinusOursCm != 10 || d1.Says != "srpska je za 10 cm viša od naše" ||
		*d1.OnOtherBankCm != 305 || d1.Timing != napomenaVremenaVala {
		t.Errorf("1. dan: %+v", d1)
	}
	if d2.LevelCm != 300 || !d2.IssuedAt.Equal(sat(-19)) || *d2.MinusOursCm != 2 || d2.Timing != "" ||
		d3.Says != "tuđa je jednaka našoj" || d3.IssuedAt != nil {
		t.Errorf("2. i 3. dan: %+v %+v", d2, d3)
	}
	if len(out.ForeignIssues) != 2 || out.ForeignIssues[0].Country != "RS" || !out.ForeignIssues[0].IssuedAt.Equal(sat(2)) ||
		!out.ForeignIssues[1].IssuedAt.Equal(sat(-1)) {
		t.Errorf("izdanja tuđih: %+v", out.ForeignIssues)
	}
	// Brdo nije u izdanju: tuđa je tu, ali bez naše nema ni razlike. Naša
	// je prenesena, pa preračuna preko puta nema.
	if b := g.Compared[1]; len(b.Days) == 0 || b.Days[0].Foreign[0].MinusOursCm != nil || b.Days[0].Foreign[0].Says != "" ||
		b.OtherBank != nil || b.Days[0].Foreign[0].OnOtherBankCm != nil ||
		b.Note != "Naša prognoza ove letve prenesena je s naše letve Ravnica, pa se tuđa uspoređuje s našom na istoj letvi i preračun ne treba." {
		t.Errorf("Brdo: %+v", b)
	}
	if ob := out.Groups[1].Compared[0].OtherBank; ob == nil || ob.AddCm != nil ||
		ob.Note != "Premalo zajedničkih sati s letvom Brdo u zadnjih 14 dana (3), pa se tuđa vrijednost na nju ne preračunava." ||
		out.Groups[1].Compared[0].Days[0].Foreign[0].OnOtherBankCm != nil {
		t.Errorf("bez razlike obala: %+v", out.Groups[1])
	}

	// bez tuđih prognoza i bez izvora skupina
	lp.tude = nil
	if out := pozovi[OdgovorSkupina](t, s, k, "compare_forecasts", `{}`); len(out.Groups) != 0 || out.Note != porukaPrazneSkupine {
		t.Errorf("bez tuđih: %+v", out)
	}
	if out := pozovi[OdgovorSkupina](t, o.servisSkupina(t, lp, nil), k, "compare_forecasts", `{}`); out.Note != porukaBezSkupina {
		t.Errorf("bez skupina: %+v", out)
	}
	ls.greska = errors.New("izmišljen kvar")
	greskaAlata(t, s, k, "compare_forecasts", `{}`, nil)
	greskaAlata(t, s, k, "compare_forecasts", `{"issued_at":"jučer"}`, nil)
	greskaAlata(t, s, k, "compare_forecasts", `{"station":2}`, nil)
	lp.greska = ErrBezIzdanja
	greskaAlata(t, s, k, "compare_forecasts", `{}`, ErrBezIzdanja)
}

// Prazno izdanje nema letve; recenicaRazlike i uPojasu bez brojeva
func TestSkupineRubno(t *testing.T) {
	if l := izdanjeLetveIz(nil, "p-x"); !l.Izdano.IsZero() {
		t.Errorf("prazno izdanje: %+v", l)
	}
	if recenicaRazlike("HU", nil) != "" || uPojasu(1, NasaDanaJa{}) {
		t.Error("bez brojeva")
	}
	d := -3.0
	if recenicaRazlike("HU", &d) != "mađarska je za 3 cm niža od naše" {
		t.Error(recenicaRazlike("HU", &d))
	}
}

// Odgovor bez letve mora ostati daleko ispod granice rezultata: dvanaest
// letava (više nego danas ima tuđih prognoza) s mađarskom i srpskom
// prognozom za isti dan, sedam dana, uz preračun preko puta, najviše 40 KB
// od 64. Brojevi su izmišljeni.
func TestSkupineVelicina(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	sat := func(h int) time.Time { return izdanoProbe.Add(time.Duration(h) * time.Hour) }
	izd := valIzdanja()
	izd.Dani = nil
	var tocke []TudaTocka
	for d := 1; d <= 7; d++ {
		izd.Dani = append(izd.Dani, StupacDana{Naslov: "dan", Kad: sat(24 * d)})
		tocke = append(tocke, TudaTocka{Kad: sat(24 * d), Cm: float64(250 + 7*d), PlusMin: 12})
	}
	lp := &laznaPrognoza{svih: []LetvaUIzdanju{{Letva: "p-ravnica", Izdanje: izd}}, tude: []TudaPrognoza{
		{Izvor: "hydroinfo.hu", Oznaka: "HU", Poslije: &TudeIzdanje{Izdano: sat(2), Tocke: tocke}},
		{Izvor: "hidmet.gov.rs", Oznaka: "RS", UIzdanju: &TudeIzdanje{Izdano: sat(-19), Tocke: tocke}},
	}}
	var letve []LetvaSkupine
	for range 12 {
		letve = append(letve, LetvaSkupine{Letva: "p-ravnica", DrugaObala: "p-brdo", ImeDruge: "Brdo",
			NaDrugu: RazlikaObale{Cm: 21, Sati: 336, Rasap: 3.4, Od: sat(-336), Do: sat(-1), Ima: true}})
	}
	s := o.servisSkupina(t, lp, &lazneSkupine{s: []SkupinaTudih{{Letve: letve}}})
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorSkupina](t, s, k, "compare_forecasts", `{}`)
	rez, err := s.JSONRezultata(out)
	if err != nil || len(out.Groups[0].Compared) != 12 || len(out.Groups[0].Compared[0].Days) != 7 {
		t.Fatalf("odgovor: %v, %+v", err, out)
	}
	if n := len(rez); n > 40<<10 {
		t.Errorf("odgovor ima %d bajtova, a smije najviše 40 KB", n)
	}
}

// Kad čitanje letve u skupini padne, usporedba vraća grešku umjesto da tiho
// preskoči skupinu i javi da tuđih prognoza nema.
func TestSkupineGreskaCitanjaLetve(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	lp := &laznaPrognoza{svih: []LetvaUIzdanju{{Letva: "p-ravnica", Izdanje: valIzdanja()}}}
	ls := &lazneSkupine{s: []SkupinaTudih{{Letve: []LetvaSkupine{{Letva: "p-ravnica"}}}}}
	s := o.servisSkupina(t, lp, ls)
	if _, err := o.baza.Exec(`ALTER TABLE section_stations RENAME TO section_stations_negdje`); err != nil {
		t.Fatal(err)
	}
	greskaAlata(t, s, izmisljeni("aanic", vodocuvar()), "compare_forecasts", `{}`, nil)
}
