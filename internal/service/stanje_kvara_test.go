package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Stanje kvara mjernog uređaja za akt, izvješće u 07:00 i list dnevnika
// (Odluke (23. 12. 2026.)). Letva Ravnica i svi brojevi su izmišljeni.

type probnaMjerila struct {
	kvarovi []plato.Kvar // kvarovi razdoblja, za dokumente
	kvar    *plato.Kvar  // kvar koji traje, za popise letava
	err     error
	izuzeta bool
	pitanja int
	od, do  time.Time // razdoblje koje je provjera zadnje tražila
}

func (m *probnaMjerila) KvaroviRazdoblja(_ context.Context, _ string, od, do time.Time) ([]plato.Kvar, error) {
	m.pitanja++
	m.od, m.do = od, do
	return m.kvarovi, m.err
}

func (m *probnaMjerila) Stanje(context.Context, string) (*plato.Kvar, error) {
	m.pitanja++
	return m.kvar, m.err
}

// kvarOd je kvar koji je prepoznao program od sata od do kraja dana.
func kvarOd(od time.Time) []plato.Kvar {
	return []plato.Kvar{{Od: od, Do: uSat(23, 0)}}
}

func (m *probnaMjerila) Izuzeta(context.Context, string) bool { return m.izuzeta }

type probnoCekanje struct {
	c   models.CekanjeRucnog
	err error
}

func (p probnoCekanje) CekanjeRucnog(context.Context, string, time.Time) (models.CekanjeRucnog, error) {
	return p.c, p.err
}

var (
	ravnica  = &models.Station{Code: "ravnica", Name: "Ravnica", Watercourse: "Ravna"}
	danKvara = time.Date(2026, 12, 23, 0, 0, 0, 0, models.Zagreb)
)

func uSat(sat, minuta int) time.Time {
	return danKvara.Add(time.Duration(sat)*time.Hour + time.Duration(minuta)*time.Minute)
}

func ocitanjeKvara(cm int, kad time.Time, izvor string) models.Reading {
	v := cm
	return models.Reading{LevelCm: &v, MeasuredAt: kad.UTC(), Source: izvor}
}

func uredjaja(cm int, kad time.Time) models.Reading {
	return ocitanjeKvara(cm, kad, models.ReadingSourceAutomatic)
}

func rucno(cm int, kad time.Time) models.Reading {
	return ocitanjeKvara(cm, kad, models.ReadingSourceManual)
}

func oznakaOd(od time.Time, do *time.Time) OznakeKvara {
	return func(context.Context, string) ([]models.KvarUredjaja, error) {
		return []models.KvarUredjaja{{Letva: "ravnica", Od: od, Do: do}}, nil
	}
}

// kvarLetveIz je stanje letve iz zadanih izvora, s nepomičnim satom.
func kvarLetveIz(m MjerilaKvara, oz OznakeKvara, c CekanjaRucnog) KvarLetve {
	p := NovaProvjeraKvara(m, oz, c)
	p.sada = func() time.Time { return uSat(12, 0) }
	return p.Letve(context.Background(), ravnica, danKvara, danKvara.AddDate(0, 0, 1))
}

func TestSlucajKvaraPoOcitanju(t *testing.T) {
	kraj := uSat(8, 0)
	for _, s := range []struct {
		ime    string
		k      KvarLetve
		o      models.Reading
		slucaj SlucajKvara
		razlog string
	}{
		{"bez provjere", (*ProvjeraKvara)(nil).Letve(context.Background(), ravnica, danKvara, uSat(12, 0)), uredjaja(412, uSat(7, 0)), BezKvara, ""},
		{"uređaj pod oznakom", kvarLetveIz(nil, oznakaOd(uSat(5, 0), &kraj), nil), uredjaja(412, uSat(7, 0)), KvarOznacen, RazlogKvaraOperatera},
		{"uređaj poslije zatvorene oznake", kvarLetveIz(nil, oznakaOd(uSat(5, 0), &kraj), nil), uredjaja(412, uSat(9, 0)), BezKvara, ""},
		{"ručno pod oznakom", kvarLetveIz(nil, oznakaOd(uSat(5, 0), nil), nil), rucno(405, uSat(7, 0)), BezKvara, ""},
		{"prepoznat kvar", kvarLetveIz(&probnaMjerila{kvarovi: kvarOd(uSat(6, 0))}, nil, nil), uredjaja(412, uSat(7, 0)), KvarNepotvrden, RazlogVjerojatnogKvara},
		{"prije prepoznatog kvara", kvarLetveIz(&probnaMjerila{kvarovi: kvarOd(uSat(6, 0))}, nil, nil), uredjaja(400, uSat(5, 0)), BezKvara, ""},
		{"voda ispod dosega", kvarLetveIz(&probnaMjerila{kvarovi: []plato.Kvar{{Od: uSat(6, 0), Do: uSat(23, 0), NaDnu: true}}}, nil, nil), uredjaja(12, uSat(7, 0)), KvarNepotvrden, RazlogVodeIspodDosega},
		{"uređaj se vratio poslije kvara", kvarLetveIz(&probnaMjerila{kvarovi: []plato.Kvar{{Od: uSat(6, 0), Do: uSat(23, 0), CekaRucno: models.NakonIspada}}}, nil, nil), uredjaja(412, uSat(7, 0)), KvarNepotvrden, RazlogCekanjaRucnog},
		{"čeka ručno", kvarLetveIz(&probnaMjerila{}, nil, probnoCekanje{c: models.CekanjeRucnog{Od: uSat(6, 0), Stanje: models.NakonIspada}}), uredjaja(412, uSat(7, 0)), KvarNepotvrden, RazlogCekanjaRucnog},
		{"ručno uz čekanje", kvarLetveIz(&probnaMjerila{}, nil, probnoCekanje{c: models.CekanjeRucnog{Od: uSat(6, 0)}}), rucno(405, uSat(7, 0)), BezKvara, ""},
		{"provjera ne radi", kvarLetveIz(&probnaMjerila{err: errors.New("arhiva")}, nil, nil), uredjaja(412, uSat(7, 0)), KvarNeprovjeren, RazlogProvjeraNeRadi},
		{"čekanje se ne da pročitati", kvarLetveIz(&probnaMjerila{}, nil, probnoCekanje{err: errors.New("baza")}), uredjaja(412, uSat(7, 0)), KvarNeprovjeren, RazlogProvjeraNeRadi},
		{"oznake se ne daju pročitati", kvarLetveIz(&probnaMjerila{}, func(context.Context, string) ([]models.KvarUredjaja, error) { return nil, errors.New("baza") }, nil), uredjaja(412, uSat(7, 0)), KvarNeprovjeren, RazlogProvjeraNeRadi},
		{"ručno kad provjera ne radi", kvarLetveIz(&probnaMjerila{err: errors.New("arhiva")}, nil, nil), rucno(405, uSat(7, 0)), BezKvara, ""},
		{"izuzeta letva", kvarLetveIz(&probnaMjerila{kvarovi: kvarOd(uSat(6, 0)), izuzeta: true}, nil, nil), uredjaja(412, uSat(7, 0)), BezKvara, ""},
		{"oznaka kao prepoznat kvar", kvarLetveIz(&probnaMjerila{kvarovi: []plato.Kvar{{Od: uSat(6, 0), Do: uSat(23, 0), Oznaka: &plato.Oznaka{}}}}, nil, nil), uredjaja(412, uSat(7, 0)), BezKvara, ""},
	} {
		if got := s.k.Za(s.o); got.Slucaj != s.slucaj || got.Razlog != s.razlog {
			t.Errorf("%s: %+v, očekivano %v %q", s.ime, got, s.slucaj, s.razlog)
		}
	}
}

// Stanje kvara čita se jednom po letvi, ne po očitanju.
func TestKvarLetveCitaSeJednom(t *testing.T) {
	m := &probnaMjerila{err: errors.New("arhiva")}
	k := kvarLetveIz(m, nil, nil)
	for i := range 5 {
		k.Za(uredjaja(400+i, uSat(5+i, 0)))
	}
	if m.pitanja != 1 {
		t.Errorf("stanje kvara pročitano %d puta", m.pitanja)
	}
}

func TestVodostajU7KadJeUredjajUKvaru(t *testing.T) {
	sedam := uSat(7, 0)
	b := kvarLetveIz(&probnaMjerila{kvarovi: kvarOd(uSat(6, 0))}, nil, nil)
	a := kvarLetveIz(nil, oznakaOd(uSat(6, 30), nil), nil)
	c := kvarLetveIz(&probnaMjerila{err: errors.New("arhiva")}, nil, nil)
	ac := kvarLetveIz(&probnaMjerila{err: errors.New("arhiva")}, oznakaOd(uSat(6, 30), nil), nil)
	for _, s := range []struct {
		ime                   string
		k                     KvarLetve
		rds                   []models.Reading
		vrijednost, sat, napo string
	}{
		{"bez kvara", KvarLetve{}, []models.Reading{uredjaja(405, uSat(6, 0)), uredjaja(412, uSat(7, 0))}, "+412", "07:00", ""},
		{"A, dobro očitanje prije oznake", a, []models.Reading{uredjaja(405, uSat(6, 0)), uredjaja(412, uSat(7, 0))}, "+405", "06:00", RazlogKvaraOperatera},
		{"A, samo pod oznakom", a, []models.Reading{uredjaja(412, uSat(7, 0))}, "", "07:00", RazlogKvaraOperatera},
		{"A, ručno očitanje", a, []models.Reading{rucno(408, uSat(8, 0)), uredjaja(412, uSat(7, 0))}, "+408", "08:00", ""},
		{"B", b, []models.Reading{uredjaja(412, uSat(7, 0))}, "", "07:00", "nije potvrđeno: " + RazlogVjerojatnogKvara},
		{"B, ručno usred kvara", b, []models.Reading{uredjaja(412, uSat(7, 0)), rucno(398, uSat(8, 30))}, "+398", "08:30", ""},
		{"C", c, []models.Reading{uredjaja(412, uSat(7, 0))}, "+412", "07:00", "nije provjereno: " + RazlogProvjeraNeRadi},
		{"A i C, očitanje prije oznake", ac, []models.Reading{uredjaja(405, uSat(6, 0)), uredjaja(412, uSat(7, 0))}, "+405", "06:00", "nije provjereno: " + RazlogKvaraOperatera},
		{"A i C, ručno očitanje", ac, []models.Reading{uredjaja(405, uSat(6, 0)), rucno(408, uSat(8, 30)), uredjaja(412, uSat(7, 0))}, "+408", "08:30", ""},
		{"bez očitanja", b, nil, "", "07:00", ""},
	} {
		v := models.VodostajUIzvjescu{Sat: "07:00"}
		vodostajU7(&v, s.rds, sedam, s.k)
		if v.Vrijednost != s.vrijednost || v.Sat != s.sat || v.Napomena != s.napo {
			t.Errorf("%s: %q u %s, napomena %q", s.ime, v.Vrijednost, v.Sat, v.Napomena)
		}
	}
}

func TestVodostajNaListuKadJeUredjajUKvaru(t *testing.T) {
	pocetak, kraj := danKvara, danKvara.AddDate(0, 0, 1)
	b := kvarLetveIz(&probnaMjerila{kvarovi: kvarOd(uSat(5, 0))}, nil, nil)
	a := kvarLetveIz(nil, oznakaOd(uSat(6, 30), nil), nil)
	aOdJucer := kvarLetveIz(nil, oznakaOd(danKvara.Add(-40*time.Hour), nil), nil)
	c := kvarLetveIz(&probnaMjerila{err: errors.New("arhiva")}, nil, nil)
	ac := kvarLetveIz(&probnaMjerila{err: errors.New("arhiva")}, oznakaOd(uSat(6, 30), nil), nil)
	jucer := danKvara.Add(-36 * time.Hour)
	for _, s := range []struct {
		ime string
		k   KvarLetve
		rds []models.Reading
		tko string
	}{
		{"bez kvara", KvarLetve{}, []models.Reading{uredjaja(412, uSat(7, 0))}, "Ravna - Ravnica: 412 cm"},
		{"bez kvara, starije", KvarLetve{}, []models.Reading{uredjaja(412, jucer)}, "Ravna - Ravnica: 412 cm (21.12.)"},
		{"A, dobro na dan lista", a, []models.Reading{uredjaja(398, uSat(6, 0)), uredjaja(412, uSat(7, 0))}, "Ravna - Ravnica: 398 cm (mjerni uređaj je u kvaru)"},
		{"A, samo pod oznakom", a, []models.Reading{uredjaja(412, uSat(7, 0))}, "Ravna - Ravnica: — (mjerni uređaj je u kvaru)"},
		{"A, starije ne ide", aOdJucer, []models.Reading{uredjaja(412, jucer)}, "Ravna - Ravnica: — (mjerni uređaj je u kvaru)"},
		{"A, ručno na dan lista", a, []models.Reading{uredjaja(412, uSat(9, 0)), rucno(405, uSat(8, 0))}, "Ravna - Ravnica: 405 cm"},
		{"B", b, []models.Reading{uredjaja(412, uSat(7, 0))}, "Ravna - Ravnica: — (nije potvrđeno: mjerni uređaj je vjerojatno u kvaru)"},
		{"B, ručno usred kvara", b, []models.Reading{uredjaja(412, uSat(9, 0)), rucno(401, uSat(8, 0))}, "Ravna - Ravnica: 401 cm"},
		{"C", c, []models.Reading{uredjaja(412, uSat(7, 0))}, "Ravna - Ravnica: 412 cm (nije provjereno)"},
		{"A i C, očitanje prije oznake", ac, []models.Reading{uredjaja(398, uSat(6, 0)), uredjaja(412, uSat(7, 0))}, "Ravna - Ravnica: 398 cm (nije provjereno: mjerni uređaj je u kvaru)"},
		{"A i C, samo pod oznakom", ac, []models.Reading{uredjaja(412, uSat(7, 0))}, "Ravna - Ravnica: — (mjerni uređaj je u kvaru)"},
		{"C, starije", c, []models.Reading{uredjaja(412, jucer)}, "Ravna - Ravnica: 412 cm (21.12., nije provjereno)"},
		{"bez očitanja", b, nil, ""},
	} {
		got := ""
		if r := vodostajLetve(ravnica, s.rds, pocetak, kraj, s.k); len(r) == 1 {
			got = r[0]
		}
		if got != s.tko {
			t.Errorf("%s: %q, očekivano %q", s.ime, got, s.tko)
		}
	}
}

// Napomena koju dokument piše uz kvar prepoznaje se u sva tri slučaja, a
// tekst koji je netko sam upisao nije takva napomena, ni kad spominje kvar.
func TestNapomenaKvaraNijeUpisanTekst(t *testing.T) {
	for _, s := range []StanjeOcitanja{
		{Slucaj: KvarOznacen, Razlog: RazlogKvaraOperatera},
		{Slucaj: KvarNepotvrden, Razlog: RazlogCekanjaRucnog},
		{Slucaj: KvarNeprovjeren, Razlog: RazlogProvjeraNeRadi},
	} {
		if n := s.Napomena(); !NapomenaKvara(n) {
			t.Errorf("napomena programa %q nije prepoznata", n)
		}
	}
	for _, n := range []string{"", StanjeOcitanja{}.Napomena(), "uređaj stoji od jutra", "nije potvrđeno", "mjerni uređaj je u kvaru od jučer"} {
		if NapomenaKvara(n) {
			t.Errorf("upisan tekst %q prepoznat kao napomena programa", n)
		}
	}
}

// Sektorsko izvješće prepisuje napomenu uz vodostaj, i kad vrijednosti nema.
func TestNapomenaVodostajaUSektorskomTekstu(t *testing.T) {
	got := vodostajiTekst([]models.VodostajUIzvjescu{
		{Postaja: "Ravna – Ravnica", Sat: "07:00", Vrijednost: "+412", Jedinica: "cm", Napomena: "nije provjereno: " + RazlogProvjeraNeRadi},
		{Postaja: "Ravna – Dolac", Sat: "07:00", Napomena: RazlogKvaraOperatera},
		{Postaja: "Ravna – Brdo", Sat: "07:00"},
		{Postaja: "Ravna – Most", Sat: "07:00", Vrijednost: "+250", Jedinica: "cm"},
	})
	want := "Ravna – Ravnica 07:00 +412 cm (nije provjereno: kvar mjernog uređaja nije provjeren); Ravna – Dolac — (mjerni uređaj je u kvaru); Ravna – Most 07:00 +250 cm"
	if got != want {
		t.Errorf("tekst:\n%q\n%q", got, want)
	}
}

// Kvar dokumenta čita se i iz očitanja poslije njegova razdoblja, do sada,
// ali najviše dva tjedna iza kraja: dokument od prije mjesec dana ne smije
// izgubiti svoj dan zbog granice čitanja unatrag.
func TestKrajCitanjaKvaraDokumenta(t *testing.T) {
	do := uSat(9, 0)
	for _, c := range []struct {
		ime        string
		sada, zele time.Time
	}{
		{"složen poslijepodne", uSat(16, 0), uSat(16, 0)},
		{"star dokument", do.Add(30 * 24 * time.Hour), do.Add(plato.ProzorStanja)},
		{"dokument za danas, dan traje", uSat(8, 0), do},
	} {
		m := &probnaMjerila{}
		p := NovaProvjeraKvara(m, nil, nil)
		p.sada = func() time.Time { return c.sada }
		p.Letve(context.Background(), &models.Station{Code: "x-letva"}, uSat(5, 0), do)
		if !m.od.Equal(uSat(5, 0)) || !m.do.Equal(c.zele) {
			t.Errorf("%s: čita od %v do %v, želim do %v", c.ime, m.od, m.do, c.zele)
		}
	}
}

// Je li uređaj letve sada označen kao pokvaren gleda se po oznaci koja
// traje: ručno očitanje iz ranije, zatvorene oznake ne skriva novu. Ručno
// poslije početka oznake koja traje vrijedi kao zadnje.
func TestUredjajOznacenPoOznaciKojaTraje(t *testing.T) {
	oznaka := func(od int, do ...int) models.KvarUredjaja {
		z := models.KvarUredjaja{Letva: "ravnica", Od: uSat(od, 0)}
		if len(do) > 0 {
			kraj := uSat(do[0], 0)
			z.Do = &kraj
		}
		return z
	}
	stara, nova := oznaka(2, 4), oznaka(9)
	for _, s := range []struct {
		ime     string
		oznake  []models.KvarUredjaja
		zadnje  models.Reading
		oznacen bool
	}{
		{"ručno iz zatvorene oznake", []models.KvarUredjaja{stara, nova}, rucno(520, uSat(3, 0)), true},
		{"isto, oznake drugim redom", []models.KvarUredjaja{nova, stara}, rucno(520, uSat(3, 0)), true},
		{"ručno između oznaka", []models.KvarUredjaja{stara, nova}, rucno(520, uSat(6, 0)), true},
		{"ručno u satu početka nove", []models.KvarUredjaja{stara, nova}, rucno(520, uSat(8, 40)), false},
		{"ručno poslije početka nove", []models.KvarUredjaja{stara, nova}, rucno(520, uSat(10, 0)), false},
		{"ručno u ranijoj od dviju koje traju", []models.KvarUredjaja{nova, oznaka(5)}, rucno(520, uSat(7, 0)), false},
		{"uređaj iz zatvorene oznake, nove nema", []models.KvarUredjaja{stara}, uredjaja(520, uSat(3, 0)), true},
		{"ručno iz zatvorene oznake, nove nema", []models.KvarUredjaja{stara}, rucno(520, uSat(3, 0)), false},
		{"bez oznaka", nil, uredjaja(520, uSat(3, 0)), false},
	} {
		if got := KvarIz(s.oznake, false, UredjajLetve{}).UredjajOznacen(s.zadnje, uSat(12, 0)); got != s.oznacen {
			t.Errorf("%s: %v, očekivano %v", s.ime, got, s.oznacen)
		}
	}
}

// Kad ručno očitanje i vrijednost uređaja stoje uz isti trenutak, izvješće i
// list uzimaju ručno, kojim god ga redom baza vrati. Ručno koje je operater
// označio kao nepouzdano nema tu prednost. U izvješću isto vrijedi za dva
// očitanja jednako daleko od sedam.
func TestDokumentUzimaRucnoIzIstogTrenutka(t *testing.T) {
	sedam := uSat(7, 0)
	nepouzdano := rucno(395, sedam)
	nepouzdano.Quality = models.QualityUncertain
	for _, s := range []struct {
		ime             string
		rds             []models.Reading
		izvjesce, naDan string
	}{
		{"ručno i uređaj", []models.Reading{uredjaja(410, sedam), rucno(395, sedam)}, "+395", "Ravna - Ravnica: 395 cm"},
		{"nepouzdano ručno i uređaj", []models.Reading{uredjaja(410, sedam), nepouzdano}, "+410", "Ravna - Ravnica: 410 cm"},
		{"jednako daleko od sedam", []models.Reading{uredjaja(410, uSat(7, 10)), rucno(395, uSat(6, 50))}, "+395", "Ravna - Ravnica: 410 cm"},
		{"uređaj bliže i kasnije", []models.Reading{uredjaja(410, sedam), rucno(395, uSat(6, 50))}, "+410", "Ravna - Ravnica: 410 cm"},
	} {
		for _, rds := range [][]models.Reading{s.rds, {s.rds[1], s.rds[0]}} {
			var v models.VodostajUIzvjescu
			vodostajU7(&v, rds, sedam, KvarLetve{})
			if v.Vrijednost != s.izvjesce {
				t.Errorf("%s: u izvješću %s, želim %s", s.ime, v.Vrijednost, s.izvjesce)
			}
			if got := vodostajLetve(ravnica, rds, danKvara, danKvara.AddDate(0, 0, 1), KvarLetve{}); len(got) != 1 || got[0] != s.naDan {
				t.Errorf("%s: na listu %v, želim %s", s.ime, got, s.naDan)
			}
		}
	}
}
