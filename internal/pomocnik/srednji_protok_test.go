package pomocnik

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// krajnostiSaSrednjim su izmišljene krajnosti koje znaju i srednji protok
type krajnostiSaSrednjim struct {
	lazneKrajnosti
	srednji models.SrednjiProtok
	greska  error
}

func (k *krajnostiSaSrednjim) SrednjiProtok(context.Context, models.Station) (models.SrednjiProtok, error) {
	return k.srednji, k.greska
}

// izmisljeniSrednji: ožujak i godina s dovoljno punih godina, srpanj s tri
func izmisljeniSrednji() models.SrednjiProtok {
	var s models.SrednjiProtok
	s.Dana = 9000
	s.Godisnji = models.SrednjakGodina{Srednjak: 431.6, Od: 2001, Do: 2024, Godina: 22}
	s.Mjesecni[2] = models.SrednjakGodina{Srednjak: 113.84, Od: 2001, Do: 2024, Godina: 22}
	s.Mjesecni[6] = models.SrednjakGodina{Od: 2020, Do: 2023, Godina: 3}
	return s
}

// get_station uz sadašnji protok 87,654 m³/s u ožujku kaže koliko je manji
// od srednjeg za ožujak; za srpanj (month 7) nema broja, a mjesec izvan
// 1–12 je greška upita. Brojevi su izmišljeni.
func TestGetStationSrednjiProtok(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	kr := &krajnostiSaSrednjim{lazneKrajnosti: lazneKrajnosti{protok: &ProtokOcitanja{M3s: 87.654}}, srednji: izmisljeniSrednji()}
	s := o.servisSKrajnostima(t, kr)
	k := izmisljeni("aanic", vodocuvar())

	l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`)
	m := l.MeanFlow
	if m == nil || m.Month != "ožujak" || *m.MonthM3s != 114 || m.MonthYears != "2001.–2024." || m.MonthYearCount != 22 ||
		*m.YearM3s != 432 || m.YearYears != "2001.–2024." || m.YearCount != 22 {
		t.Fatalf("srednji protok %+v", m)
	}
	if want := "Sadašnji protok je 88 m³/s, za 23 % manji od višegodišnjeg srednjeg protoka za ožujak, 114 m³/s (2001.–2024., 22 godine)."; m.Text != want {
		t.Errorf("rečenica\n%s\nželi\n%s", m.Text, want)
	}
	srpanj := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica","month":7}`).MeanFlow
	if srpanj == nil || srpanj.MonthM3s != nil || srpanj.MonthYearCount != 3 ||
		srpanj.Text != "Za srpanj višegodišnjeg srednjeg protoka još nema: letva ima samo 3 potpuno izmjerena srpnja, a treba ih najmanje 5." {
		t.Errorf("srpanj %+v", srpanj)
	}
	if _, err := pozoviJSON(t, s, k, "get_station", `{"station":"p-ravnica","month":13}`); err == nil {
		t.Error("mjesec 13 prošao")
	}
	kr.greska = errors.New("izmišljeni kvar arhive")
	if l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`); l.MeanFlow != nil {
		t.Errorf("uz kvar arhive srednji protok %+v", l.MeanFlow)
	}
}

// Postotak se računa iz nezaokruženog protoka: 14,5 prema srednjaku 14,6
// je manji, iako se oba pišu kao 15. Brojevi su izmišljeni.
func TestSrednjiProtokIzNezaokruzenog(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	sr := izmisljeniSrednji()
	sr.Mjesecni[2].Srednjak = 14.6
	kr := &krajnostiSaSrednjim{lazneKrajnosti: lazneKrajnosti{protok: &ProtokOcitanja{M3s: 14.5}}, srednji: sr}
	l := pozovi[LetvaJa](t, o.servisSKrajnostima(t, kr), izmisljeni("aanic", vodocuvar()), "get_station", `{"station":"p-ravnica"}`)
	want := "Sadašnji protok je 15 m³/s, za 1 % manji od višegodišnjeg srednjeg protoka za ožujak, 15 m³/s (2001.–2024., 22 godine)."
	if l.MeanFlow == nil || l.MeanFlow.Text != want {
		t.Errorf("rečenica %+v", l.MeanFlow)
	}
}

// Rečenice: drugi mjesec bez usporedbe, jednak, veći, bez dana nil
func TestRecenicaSrednjeg(t *testing.T) {
	s := izmisljeniSrednji()
	if o := srednjiProtokJa(s, 3, new(200.0), false); o.Text != "Višegodišnji srednji protok za ožujak je 114 m³/s (2001.–2024., 22 godine)." {
		t.Errorf("drugi mjesec: %q", o.Text)
	}
	if o := srednjiProtokJa(s, 3, new(114.0), true); o.Text != "Sadašnji protok je 114 m³/s, otprilike jednak višegodišnjem srednjem protoku za ožujak, 114 m³/s (2001.–2024., 22 godine)." {
		t.Errorf("jednak: %q", o.Text)
	}
	if o := srednjiProtokJa(s, 3, new(1234.0), true); o.Text != "Sadašnji protok je 1.234 m³/s, za 984 % veći od višegodišnjeg srednjeg protoka za ožujak, 114 m³/s (2001.–2024., 22 godine)." {
		t.Errorf("veći: %q", o.Text)
	}
	if o := srednjiProtokJa(models.SrednjiProtok{}, 3, nil, true); o != nil {
		t.Errorf("bez dana: %+v", o)
	}
	if o := srednjiProtokJa(s, 3, nil, true); o.YearText != "Višegodišnji srednji godišnji protok je 432 m³/s (2001.–2024., 22 godine)." {
		t.Errorf("godina: %q", o.YearText)
	}
	for n, want := range map[int]string{
		0: "Višegodišnjeg srednjeg godišnjeg protoka još nema: letva nema nijednu potpuno izmjerenu godinu, a treba ih najmanje 5.",
		1: "Višegodišnjeg srednjeg godišnjeg protoka još nema: letva ima samo 1 potpuno izmjerenu godinu, a treba ih najmanje 5.",
		3: "Višegodišnjeg srednjeg godišnjeg protoka još nema: letva ima samo 3 potpuno izmjerene godine, a treba ih najmanje 5.",
	} {
		if got := recenicaGodisnjeg(models.SrednjakGodina{Godina: n}); got != want {
			t.Errorf("%d godina: %q", n, got)
		}
	}
	veljaca := mjeseciHR[1]
	for n, want := range map[int]string{0: "nema nijednu potpuno izmjerenu veljaču", 1: "ima samo 1 potpuno izmjerenu veljaču",
		2: "ima samo 2 potpuno izmjerene veljače", 4: "ima samo 4 potpuno izmjerene veljače"} {
		if got := veljaca.izmjereniHR(n); got != want {
			t.Errorf("veljača %d: %q", n, got)
		}
	}
	for n, want := range map[int]string{0: "nema nijedan potpuno izmjeren studeni", 1: "ima samo 1 potpuno izmjeren studeni",
		3: "ima samo 3 potpuno izmjerena studenoga"} {
		if got := mjeseciHR[10].izmjereniHR(n); got != want {
			t.Errorf("studeni %d: %q", n, got)
		}
	}
	var ss models.SrednjiProtok
	ss.Dana, ss.Mjesecni[1] = 10, models.SrednjakGodina{Srednjak: 50, Od: 2001, Do: 2010, Godina: 10}
	if o := srednjiProtokJa(ss, 2, new(40.0), true); o.Text != "Sadašnji protok je 40 m³/s, za 20 % manji od višegodišnjeg srednjeg protoka za veljaču, 50 m³/s (2001.–2010., 10 godina)." {
		t.Errorf("veljača: %q", o.Text)
	}
	if g := godineHR(models.SrednjakGodina{Od: 2020, Do: 2020}); g != "2020." {
		t.Errorf("jedna godina %q", g)
	}
	sad := time.Date(2026, 12, 13, 22, 0, 0, 0, time.UTC)
	if m, ovaj, err := mjesecUpita(0, sad); m != 12 || !ovaj || err != nil {
		t.Errorf("zadani mjesec %d %v %v", m, ovaj, err)
	}
	if m, ovaj, err := mjesecUpita(3, sad); m != 3 || ovaj || err != nil {
		t.Errorf("ožujak %d %v %v", m, ovaj, err)
	}
}

// Mali protok ispod 10 m³/s piše se s decimalama, kao u polju, a ne kao 0
func TestSrednjiProtokMali(t *testing.T) {
	var s models.SrednjiProtok
	s.Dana = 3000
	s.Godisnji = models.SrednjakGodina{Srednjak: 0.454, Od: 2011, Do: 2020, Godina: 10}
	s.Mjesecni[2] = models.SrednjakGodina{Srednjak: 0.448, Od: 2011, Do: 2020, Godina: 10}
	o := srednjiProtokJa(s, 3, nil, true)
	if *o.MonthM3s != 0.45 || o.Text != "Višegodišnji srednji protok za ožujak je 0,45 m³/s (2011.–2020., 10 godina)." {
		t.Errorf("mjesec %v %q", *o.MonthM3s, o.Text)
	}
	if o.YearText != "Višegodišnji srednji godišnji protok je 0,45 m³/s (2011.–2020., 10 godina)." {
		t.Errorf("godina %q", o.YearText)
	}
	if o := srednjiProtokJa(s, 3, new(0.3), true); !strings.HasPrefix(o.Text, "Sadašnji protok je 0,3 m³/s, za 33 % manji") {
		t.Errorf("sadašnji mali %q", o.Text)
	}
}

// „Otprilike jednak” vrijedi dok razlika zaokružena na cijeli postotak
// nije barem 1 %: 0,4 % je jednak, 0,6 % je za 1 % manji ili veći
func TestSrednjiProtokGranicaJednakog(t *testing.T) {
	var s models.SrednjiProtok
	s.Dana = 3000
	s.Mjesecni[2] = models.SrednjakGodina{Srednjak: 1000, Od: 2011, Do: 2020, Godina: 10}
	for sada, want := range map[float64]string{
		996:  "otprilike jednak višegodišnjem srednjem protoku za ožujak",
		1004: "otprilike jednak višegodišnjem srednjem protoku za ožujak",
		994:  "za 1 % manji od višegodišnjeg srednjeg protoka za ožujak",
		1006: "za 1 % veći od višegodišnjeg srednjeg protoka za ožujak",
	} {
		if o := srednjiProtokJa(s, 3, new(sada), true); !strings.Contains(o.Text, want) {
			t.Errorf("%v: %q", sada, o.Text)
		}
	}
}
