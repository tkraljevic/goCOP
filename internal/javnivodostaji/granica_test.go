package javnivodostaji

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/skok"
)

// granicaProbne je granica izmišljene letve: najviši zabilježeni 700 cm, pa
// s automatskog izvora prima do 800 cm.
func granicaProbne(context.Context, string) (models.GranicaLetve, bool) {
	return models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm}, true
}

// poljaOdbacenih su razlozi zabilježenih odbačenih vrijednosti, redom.
func poljaOdbacenih(o []models.OdbacenaVrijednost) []string {
	out := make([]string, len(o))
	for i, x := range o {
		out[i] = x.Polje
	}
	return out
}

// Mjerni uređaj u kvaru penje se u stepenicama pa stane daleko iznad svega
// što je letva ikad imala: 60, 62, 190, 520, sat bez vrijednosti, 1210, 1340,
// 1338. Ne upisuje se ni jedna vrijednost iznad granice letve ni stepenice
// koje su do nje dovele, i to odmah, bez čekanja da niz stane. Vrijednosti
// su izmišljene.
func TestKvarIznadGraniceLetveNijeUpisan(t *testing.T) {
	sat := time.Now().UTC().Truncate(time.Hour)
	redak := func(prije, cm int) Redak {
		return Redak{Kad: sat.Add(-time.Duration(prije) * time.Hour), LevelCm: intPtr(cm)}
	}
	u, sp, st := probnaLetva([]Redak{redak(7, 60), redak(6, 62), redak(5, 190), redak(4, 520), redak(2, 1210), redak(1, 1340), redak(0, 1338)})
	u.Granica = granicaProbne
	s := u.Preuzmi(context.Background(), st)
	if s.Greska != "" || s.Novih != 2 || s.Skokova != 2 || s.Odbaceno != 3 || s.Ceka != 0 {
		t.Fatalf("stanje %+v", s)
	}
	if got := sp.upisaniCm(); !slices.Equal(got, []int{60, 62}) {
		t.Errorf("upisano %v", got)
	}
	iznad := models.PoljeIznadNajviseg
	if got := poljaOdbacenih(sp.odbaceno); !slices.Equal(got, []string{models.PoljeSkok, models.PoljeSkok, iznad, iznad, iznad}) {
		t.Fatalf("odbačeno %+v", sp.odbaceno)
	}
	if o := sp.odbaceno[2]; o.Opis != "1210 cm (najviši zabilježeni je 700 cm)" || o.Izvor != Podrijetlo || !o.Kad.Equal(sat.Add(-2*time.Hour)) {
		t.Errorf("zapis %+v", o)
	}
	if c := u.cekaju[st.ID.String()]; len(c.ocitanja) != 0 {
		t.Errorf("čeka %d", len(c.ocitanja))
	}
}

// Kad je granica letve odmjerena od najvišeg praga obrane, zapis o odbačenoj
// vrijednosti kaže prag, a ne najviši zabilježeni vodostaj. Vrijednost do
// 100 cm iznad najvišeg praga upisuje se. Vrijednosti su izmišljene.
func TestGranicaOdPragaUZapisuOdbacenog(t *testing.T) {
	sat := time.Now().UTC().Truncate(time.Hour)
	redak := func(prije, cm int) Redak {
		return Redak{Kad: sat.Add(-time.Duration(prije) * time.Hour), LevelCm: intPtr(cm)}
	}
	u, sp, st := probnaLetva([]Redak{redak(3, 700), redak(2, 750), redak(1, 790), redak(0, 1340)})
	u.Granica = func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm, OdPraga: true}, true
	}
	s := u.Preuzmi(context.Background(), st)
	if s.Greska != "" || s.Novih != 3 || s.Odbaceno != 1 || !slices.Equal(sp.upisaniCm(), []int{700, 750, 790}) {
		t.Fatalf("stanje %+v, upisano %v", s, sp.upisaniCm())
	}
	if len(sp.odbaceno) != 1 || sp.odbaceno[0].Opis != "1340 cm (više od 100 cm iznad najvišeg praga obrane, 700 cm)" {
		t.Errorf("odbačeno %+v", sp.odbaceno)
	}
}

// Stepenice čekaju dok se ne zna kamo vode; čim stigne vrijednost iznad
// granice letve, odbacuju se, a ne nakon šest sati.
func TestStepenicePredGranicomOdbaceneCimStigneKvar(t *testing.T) {
	sat := time.Now().UTC().Truncate(time.Hour)
	redak := func(prije, cm int) Redak {
		return Redak{Kad: sat.Add(-time.Duration(prije) * time.Hour), LevelCm: intPtr(cm)}
	}
	u, sp, st := probnaLetva([]Redak{redak(4, 60), redak(3, 62), redak(2, 190), redak(1, 520)})
	u.Granica = granicaProbne
	if s := u.Preuzmi(context.Background(), st); s.Novih != 2 || s.Ceka != 2 || s.Skokova != 0 || s.Odbaceno != 0 {
		t.Fatalf("prvi krug %+v", s)
	}
	u.Izvori = []Izvor{probniIzvor{naziv: Podrijetlo, redci: []Redak{redak(0, 1210)}}}
	for _, o := range sp.upisano {
		sp.razine[o.MeasuredAt.Unix()] = *o.LevelCm
	}
	s := u.Preuzmi(context.Background(), st)
	if s.Novih != 0 || s.Ceka != 0 || s.Skokova != 2 || s.Odbaceno != 1 {
		t.Fatalf("drugi krug %+v", s)
	}
	if got := sp.upisaniCm(); !slices.Equal(got, []int{60, 62}) {
		t.Errorf("upisano %v", got)
	}
}

// Bez granice (letva bez najvišeg zabilježenog u registru) sve ostaje kao
// prije: isti niz stane na novoj razini i upiše se. Tako se ponaša i pravi
// val na letvi s granicom dok je ispod nje.
func TestBezGraniceLetveNistaSeNeMijenja(t *testing.T) {
	sat := time.Now().UTC().Truncate(time.Hour)
	redak := func(prije, cm int) Redak {
		return Redak{Kad: sat.Add(-time.Duration(prije) * time.Hour), LevelCm: intPtr(cm)}
	}
	redci := []Redak{redak(5, 60), redak(4, 62), redak(3, 190), redak(2, 520), redak(1, 524), redak(0, 525)}
	for ime, granica := range map[string]func(context.Context, string) (models.GranicaLetve, bool){
		"nema je": nil, "letva je nema": func(context.Context, string) (models.GranicaLetve, bool) { return models.GranicaLetve{}, false }, "ispod granice": granicaProbne,
	} {
		u, sp, st := probnaLetva(redci)
		u.Granica = granica
		if s := u.Preuzmi(context.Background(), st); s.Novih != 6 || s.Skokova != 0 || s.Odbaceno != 0 || len(sp.odbaceno) != 0 {
			t.Errorf("%s: %+v", ime, s)
		}
	}
}

// Vodostaj iznad granice upisan prije nje nije razina od koje se mjeri: prva
// ispravna vrijednost nakon kvara upisuje se, a ne čeka kao skok.
func TestUpisanoIznadGraniceNijeRazina(t *testing.T) {
	kad := func(h int) time.Time { return time.Date(2026, 11, 3, h, 0, 0, 0, time.UTC) }
	razine := uRasponu(map[int64]int{kad(1).Unix(): 61, kad(2).Unix(): 1340, kad(3).Unix(): 1338}, false, 800)
	if len(razine) != 1 || razine[kad(1).Unix()] != 61 {
		t.Fatalf("razine %v", razine)
	}
	rd := models.Reading{StationID: "s", MeasuredAt: kad(4), LevelCm: intPtr(63), Origin: Podrijetlo}
	upis, ceka, odb := razvrstajSkokove([]models.Reading{rd}, razine, 100, &models.GranicaLetve{Cm: 800}, kad(5), nil)
	if len(upis) != 1 || len(ceka) != 0 || len(odb) != 0 {
		t.Errorf("upis %d, čeka %d, odbačeno %d", len(upis), len(ceka), len(odb))
	}
	if got := uRasponu(map[int64]int{1: 1340}, false, skok.BezGranice); len(got) != 1 {
		t.Errorf("bez granice %v", got)
	}
}

// Razlika veća od 150 cm nije odstupanje nego kvar uređaja i nikad ne postaje
// ispravak. Jedna ne mijenja ispravak koji vrijedi (može biti tipkarska
// greška), a dvije zaredom ga ukidaju.
func TestPrevelikaRazlikaNijeIspravak(t *testing.T) {
	p := func(v int) *int { return &v }
	for _, s := range []struct {
		ime              string
		razlika, vrijedi int
		prethodna        *int
		htio             int
	}{
		{"dvije velike razlike, ispravka nema", -1180, 0, p(-1179), 0},
		{"prva velika, ispravka nema", -1180, 0, nil, 0},
		{"prva velika, ispravak vrijedi", -1180, -40, p(-41), -40},
		{"druga velika, ispravak prestaje", -1180, -40, p(-1179), 0},
		{"velika u plusu", 400, 0, p(401), 0},
		{"na samoj granici se još ispravlja", -150, 0, p(-148), -150},
		{"tik iznad granice ne", -151, 0, p(-150), 0},
	} {
		if got := noviIspravak(s.razlika, s.vrijedi, s.prethodna); got != s.htio {
			t.Errorf("%s: %d, želim %d", s.ime, got, s.htio)
		}
	}
	// ispravak veći od granice upisan prije nje ne prenosi se dalje
	if got := pocetniIspravak(time.Time{}, []models.UpisanoOcitanje{preuzeto(0, 1, 160, 1340)}, bezUmjerenja); got != 0 {
		t.Errorf("stari veliki ispravak: %d", got)
	}
	if got := pocetniIspravak(time.Time{}, []models.UpisanoOcitanje{preuzeto(0, 1, 312, 355)}, bezUmjerenja); got != -43 {
		t.Errorf("obični ispravak: %d", got)
	}
}

// Dva ručna očitanja zaredom uz uređaj u kvaru koji i dalje pokazuje vrijednost
// ispod granice letve (ili letva granice nema): ništa se ne ispravlja, novi
// retci ostaju kakve ih je uređaj dao, a upisana očitanja se ne diraju.
func TestKvarUredjajaSeNeIspravljaPoRucnom(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero"}
	upisano := preuzeto(1, 1, 640, 640)
	sp := &probnoSpremiste{vodostaji: []models.UpisanoOcitanje{rucno(0, 160), rucno(1, 161), upisano}}
	u := NoviUvoznik(sp, nil)
	u.Zapisnik = func(string, ...any) {}
	redci := satniRedci(0, 30, 640)
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil {
		t.Fatal(err)
	}
	if r := redci[26]; *r.LevelCm != 640 || r.SirovoCm != nil || len(sp.ispravljeno) != 0 {
		t.Errorf("redak %d, sirovo %v, usklađeno %+v", *r.LevelCm, r.SirovoCm, sp.ispravljeno)
	}
}

// Ispravak se ne izvodi iz vrijednosti uređaja iznad granice letve ni iz one
// koja je letvi već odbačena: ručno očitanje uz takvu vrijednost ne mijenja
// ništa. Ispravak koji je vrijedio prije kvara ostaje, a upisano očitanje s
// vrijednošću uređaja iznad granice ne dira se.
func TestIspravakNeIzKvaraUredjaja(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero"}
	staro := preuzeto(1, 2, 160, 1340) // upisano prije granice: uređaj 1340, „ispravljeno” na 160
	for _, x := range []struct {
		ime      string
		uredjaj  int
		odbaceno []models.OdbacenaVrijednost
	}{
		{"uređaj iznad granice", 1340, nil},
		{"sat ručnog očitanja već odbačen", 640, []models.OdbacenaVrijednost{{Kad: uSat(0, 0)}, {Kad: uSat(1, 0)}}},
	} {
		redci := satniRedci(0, 30, x.uredjaj)
		sp := &probnoSpremiste{vodostaji: []models.UpisanoOcitanje{rucno(0, 160), rucno(1, 161), staro}, odbaceno: x.odbaceno}
		u := NoviUvoznik(sp, nil)
		u.Zapisnik = func(string, ...any) {}
		u.Granica = granicaProbne
		if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil {
			t.Fatal(err)
		}
		if r := redci[26]; *r.LevelCm != x.uredjaj || r.SirovoCm != nil {
			t.Errorf("%s: redak %d, sirovo %v", x.ime, *r.LevelCm, r.SirovoCm)
		}
		if len(sp.ispravljeno) != 0 {
			t.Errorf("%s: usklađeno %+v", x.ime, sp.ispravljeno)
		}
	}
	// ispravak potvrđen prije kvara vrijedi i dalje
	sp := &probnoSpremiste{vodostaji: []models.UpisanoOcitanje{preuzeto(0, 1, 312, 355), rucno(1, 160), rucno(2, 161)}}
	u := NoviUvoznik(sp, nil)
	u.Granica = granicaProbne
	redci := satniRedci(1, 30, 1340)
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil {
		t.Fatal(err)
	}
	if r := redci[29]; *r.LevelCm != 1340-43 || r.SirovoCm == nil || *r.SirovoCm != 1340 {
		t.Errorf("ispravak prije kvara: %d, sirovo %v", *r.LevelCm, r.SirovoCm)
	}
	// redak bez vodostaja i redak izvan raspona također ne ulaze; ručno ostaje
	if valjani, valjana := zaIspravak(&st, []Redak{{Kad: uSat(0, 0)}, {Kad: uSat(0, 1), LevelCm: intPtr(5000)}}, []models.UpisanoOcitanje{rucno(0, 1340), staro}, nil, 800); len(valjani) != 0 || len(valjana) != 1 || !valjana[0].Rucno {
		t.Errorf("zaIspravak: %+v, %+v", valjani, valjana)
	}
}
