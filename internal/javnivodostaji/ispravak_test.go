package javnivodostaji

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Letve i vodostaji u ovim testovima su izmišljeni.

const probnoPodrijetlo = "vodostaji.voda.hr"

var pocetakIspravka = time.Date(2026, 11, 17, 6, 0, 0, 0, time.UTC) // 7 h po našem

// uSat je trenutak dan i sat nakon početka.
func uSat(dan, sat int) time.Time {
	return pocetakIspravka.Add(time.Duration(dan*24+sat) * time.Hour)
}

func rucno(dan, cm int) models.UpisanoOcitanje {
	return models.UpisanoOcitanje{ID: uuid.New(), Kad: uSat(dan, 0), Cm: cm, Rucno: true}
}

// preuzeto je upisano očitanje s izvora: cm je upisano, sirovo vrijednost
// mjernog uređaja (isto kad nije ispravljano).
func preuzeto(dan, sat, cm, sirovo int) models.UpisanoOcitanje {
	o := models.UpisanoOcitanje{ID: uuid.New(), Kad: uSat(dan, sat), Cm: cm, Podrijetlo: probnoPodrijetlo}
	if sirovo != cm {
		o.SirovoCm = &sirovo
	}
	return o
}

// satniRedci su retci izvora od zadanog dana, svaki sat ista vrijednost.
func satniRedci(odDana, sati, cm int) []Redak {
	out := make([]Redak, 0, sati)
	for h := range sati {
		out = append(out, Redak{Kad: uSat(odDana, h), LevelCm: intPtr(cm)})
	}
	return out
}

// Ispravak počinje tek kad razliku potvrde dva uzastopna ručna očitanja,
// razlika unutar točnosti ne ispravlja se, a jedna tipkarska greška ne mijenja
// ispravak koji već vrijedi.
func TestNoviIspravak(t *testing.T) {
	p := func(v int) *int { return &v }
	for _, s := range []struct {
		ime              string
		razlika, vrijedi int
		prethodna        *int
		htio             int
	}{
		{"unutar točnosti", -5, 0, nil, 0},
		{"prvo očitanje čeka potvrdu", -43, 0, nil, 0},
		{"drugo potvrđuje prvo", -44, 0, p(-43), -44},
		{"drugo se ne slaže s prvim", -43, 0, p(-103), 0},
		{"prethodno je bilo unutar točnosti", -12, 0, p(-4), 0},
		{"slaže se s ispravkom koji vrijedi", -40, -43, p(-103), -40},
		{"tipkarska greška ne mijenja ispravak", -103, -43, p(-43), -43},
		{"uređaj je popravljen", 2, -43, p(-43), 0},
		{"uređaj je skočio, prvo očitanje", -20, -43, p(-43), -43},
		{"uređaj je skočio, drugo potvrđuje", -21, -43, p(-20), -21},
	} {
		if got := noviIspravak(s.razlika, s.vrijedi, s.prethodna); got != s.htio {
			t.Errorf("%s: %d, želim %d", s.ime, got, s.htio)
		}
	}
}

// Plan iz ručnih očitanja: mjerni uređaj pokazuje 355, mjeritelj tri dana
// zaredom čita 312, 313 i 311. Ispravak vrijedi od drugog očitanja.
func TestPlanIspravkaOdDrugogOcitanja(t *testing.T) {
	upisana := []models.UpisanoOcitanje{rucno(0, 312), rucno(1, 313), rucno(2, 311)}
	plan := sloziPlanIspravka(upisana, satniRedci(0, 60, 355), probnoPodrijetlo, time.Time{}, bezUmjerenja, nil)
	for _, s := range []struct {
		kad  time.Time
		htio int
	}{
		{uSat(0, 5), 0}, {uSat(1, 0), 0}, {uSat(1, 1), -42}, {uSat(2, 0), -42}, {uSat(2, 3), -44},
	} {
		if got := plan.pomakU(s.kad); got != s.htio {
			t.Errorf("%v: ispravak %d, želim %d", s.kad, got, s.htio)
		}
	}
	// samo jedno ručno očitanje ne ispravlja ništa
	if plan := sloziPlanIspravka(upisana[:1], satniRedci(0, 30, 355), probnoPodrijetlo, time.Time{}, bezUmjerenja, nil); len(plan) != 1 || plan[0].pomak != 0 {
		t.Errorf("jedno očitanje: plan %+v", plan)
	}
}

// Ispravak nadživi raspon ručnih očitanja: bez novog ručnog vrijedi onaj
// kojim je ispravljeno zadnje preuzeto očitanje. Ručno očitanje bez
// vrijednosti mjernog uređaja u blizini se preskače, a tuđi izvor ne broji.
func TestPlanIspravkaBezNovogRucnog(t *testing.T) {
	upisana := []models.UpisanoOcitanje{preuzeto(0, 1, 312, 355), preuzeto(0, 2, 313, 356),
		{ID: uuid.New(), Kad: uSat(0, 3), Cm: 500, Podrijetlo: "zalijepljeno"}}
	plan := sloziPlanIspravka(upisana, satniRedci(1, 5, 357), probnoPodrijetlo, time.Time{}, bezUmjerenja, nil)
	if got := plan.pomakU(uSat(1, 2)); got != -43 {
		t.Errorf("ispravak %d, želim -43", got)
	}
	// ručno očitanje daleko od svakog mjerenja uređaja: ne zna se razlika
	upisana = append(upisana, models.UpisanoOcitanje{ID: uuid.New(), Kad: uSat(5, 0), Cm: 300, Rucno: true})
	plan = sloziPlanIspravka(upisana, satniRedci(1, 5, 357), probnoPodrijetlo, time.Time{}, bezUmjerenja, nil)
	if len(plan) != 1 || plan[0].pomak != -43 {
		t.Errorf("ručno bez mjerenja uređaja promijenilo je plan: %+v", plan)
	}
}

// Vrijednost mjernog uređaja uz ručno očitanje: najbliži redak izvora unutar
// pola sata, inače najbliže upisano preuzeto očitanje unutar sat i pol, i to
// njegova sirova vrijednost.
func TestSirovoU(t *testing.T) {
	redci := []Redak{{Kad: uSat(0, 0).Add(-20 * time.Minute), LevelCm: intPtr(353)}, {Kad: uSat(0, 0).Add(10 * time.Minute), LevelCm: intPtr(355)},
		{Kad: uSat(0, 0), TempC: floatPtr(4)}}
	if v, ima := sirovoU(uSat(0, 0), redci, nil, bezUmjerenja); !ima || v != 355 {
		t.Errorf("iz redaka: %d %v", v, ima)
	}
	preuzeta := []models.UpisanoOcitanje{preuzeto(0, 1, 312, 356)}
	if v, ima := sirovoU(uSat(0, 0), redci[:1][:0], preuzeta, bezUmjerenja); !ima || v != 356 {
		t.Errorf("iz upisanog: %d %v", v, ima)
	}
	if _, ima := sirovoU(uSat(0, 4), nil, preuzeta, bezUmjerenja); ima {
		t.Error("očitanje tri sata dalje uzeto je kao istodobno")
	}
}

// Preuzimanje ispravlja nove retke i usklađuje one koji su upisani prije nego
// što je ručno očitanje stiglo. Sirova vrijednost ostaje uz očitanje.
func TestPreuzimanjeIspravljaPoRucnom(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero", JavniURL: "https://mvodostaji.voda.hr/Home/PregledVodostajaPostaje?sektorID=2&bpID=0&postajaID=1", JavniUvoz: true}
	kasno := preuzeto(1, 1, 355, 355) // upisano prije nego što je mjeritelj upisao drugo očitanje
	sp := &probnoSpremiste{letve: []models.Station{st}, postojeca: map[int64]bool{},
		vodostaji: []models.UpisanoOcitanje{rucno(0, 312), rucno(1, 313), kasno}}
	u := NoviUvoznik(sp, nil)
	var dnevnik []string
	u.Zapisnik = func(f string, a ...any) { dnevnik = append(dnevnik, f) }
	redci := satniRedci(0, 30, 355)
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil {
		t.Fatal(err)
	}
	if r := redci[10]; *r.LevelCm != 355 || r.SirovoCm != nil {
		t.Errorf("prije potvrde: %d, sirovo %v", *r.LevelCm, r.SirovoCm)
	}
	if r := redci[26]; *r.LevelCm != 313 || r.SirovoCm == nil || *r.SirovoCm != 355 {
		t.Errorf("poslije potvrde: %d, sirovo %v", *r.LevelCm, r.SirovoCm)
	}
	if len(sp.ispravljeno) != 1 || sp.ispravljeno[0].ID != kasno.ID || sp.ispravljeno[0].LevelCm != 313 || *sp.ispravljeno[0].SirovoCm != 355 {
		t.Errorf("usklađeno: %+v", sp.ispravljeno)
	}
	if len(dnevnik) != 1 || !strings.Contains(dnevnik[0], "ispravak po ručnom očitanju") {
		t.Errorf("dnevnik: %v", dnevnik)
	}
	if rd := Ocitanje(&st, redci[26], probnoPodrijetlo); rd.IspravakPoRucnom(models.Umjerenje{}) != -42 {
		t.Errorf("očitanje nosi ispravak %d, želim -42", rd.IspravakPoRucnom(models.Umjerenje{}))
	}
}

// Kad se ručno očitanje opet složi s mjernim uređajem, ispravak prestaje i već
// upisana ispravljena očitanja poslije njega vraćaju se na sirovu vrijednost.
func TestIspravakPrestaje(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero"}
	ispravljeno := preuzeto(1, 2, 312, 355)
	sp := &probnoSpremiste{vodostaji: []models.UpisanoOcitanje{preuzeto(0, 1, 312, 355), rucno(1, 353), ispravljeno}}
	u := NoviUvoznik(sp, nil)
	u.Zapisnik = func(string, ...any) {}
	redci := satniRedci(1, 6, 355)
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil {
		t.Fatal(err)
	}
	if r := redci[4]; *r.LevelCm != 355 || r.SirovoCm != nil {
		t.Errorf("nakon popravka uređaja: %d, sirovo %v", *r.LevelCm, r.SirovoCm)
	}
	if len(sp.ispravljeno) != 1 || sp.ispravljeno[0].LevelCm != 355 || sp.ispravljeno[0].SirovoCm != nil {
		t.Errorf("usklađeno: %+v", sp.ispravljeno)
	}
}

// Bez redaka s vodostajem nema što ispravljati; greška baze prekida
// preuzimanje letve, da se ne upiše neispravljena vrijednost.
func TestIspravakRubovi(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero", JavniURL: "https://mvodostaji.voda.hr/Home/PregledVodostajaPostaje?sektorID=2&bpID=34&postajaID=424", JavniUvoz: true}
	sp := &probnoSpremiste{letve: []models.Station{st}, greskaVodostaja: errors.New("baza ne odgovara")}
	u := NoviUvoznik(sp, nil)
	var dnevnik []string
	u.Zapisnik = func(f string, a ...any) { dnevnik = append(dnevnik, f) }
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, []Redak{{Kad: uSat(0, 0), TempC: floatPtr(3)}}); err != nil {
		t.Errorf("retci bez vodostaja: %v", err)
	}
	u.Client.HTTP = &http.Client{Transport: probniPrijenos{probnaTablica}}
	s := u.Preuzmi(context.Background(), &st)
	if s.Greska != "baza ne odgovara" || len(sp.upisano) != 0 || !slices.ContainsFunc(dnevnik, func(d string) bool { return strings.Contains(d, "ispravak po ručnom očitanju: %v") }) {
		t.Errorf("greška baze: stanje %+v, upisano %d, dnevnik %v", s, len(sp.upisano), dnevnik)
	}
	// greška pri usklađivanju upisanih isto prekida
	sp.greskaVodostaja, sp.greskaIspravka = nil, errors.New("upis ne ide")
	sp.vodostaji = []models.UpisanoOcitanje{rucno(0, 312), rucno(1, 313), preuzeto(1, 1, 355, 355)}
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, satniRedci(0, 30, 355)); err == nil {
		t.Error("greška usklađivanja nije javljena")
	}
}

// Ispravak koji su potvrdila dva ručna očitanja vrijedi do sljedećeg ručnog i
// kad prvo od njih ispadne iz raspona od deset dana (rasponIspravka), a dva
// ručna razmaknuta više od raspona ne potvrđuju se. Ide kroz pravu bazu:
// mjerni uređaj stalno pokazuje 355, povijest su ispravci s kojima su preuzeta
// očitanja već upisana (svaki sat od tjedan dana prije prvog ručnog), a krug
// je prvi od šest sati novog preuzimanja. Preuzeta upisana poslije zadnjeg
// ručnog nose isti ispravak kao novi retci.
func TestIspravakNadziviRaspon(t *testing.T) {
	potvrda := planIspravka{{}, {od: uSat(1, 0), pomak: -42}}
	dvaRucna := []models.UpisanoOcitanje{rucno(0, 312), rucno(1, 313)}
	for _, s := range []struct {
		ime      string
		rucna    []models.UpisanoOcitanje
		povijest planIspravka
		krug     time.Time
		htio     int
	}{
		{"oba potvrdna u rasponu", dvaRucna, potvrda, uSat(5, 1), -42},
		{"prvo izvan, drugo u rasponu", dvaRucna, potvrda, uSat(10, 1), -42},
		{"prvo izvan, u međuvremenu upisano bez ispravka", dvaRucna,
			planIspravka{{}, {od: uSat(1, 0), pomak: -42}, {od: uSat(10, 0)}}, uSat(10, 12), -42},
		{"oba izvan raspona", dvaRucna, potvrda, uSat(11, 1), -42},
		{"razmaknuta više od raspona, prvo izvan", []models.UpisanoOcitanje{rucno(0, 312), rucno(11, 313)},
			planIspravka{{}}, uSat(11, 1), 0},
		{"razmaknuta više od raspona, oba u rasponu", []models.UpisanoOcitanje{rucno(0, 312), {Kad: uSat(10, 3), Cm: 313, Rucno: true}},
			planIspravka{{}}, uSat(10, 0), 0},
		{"stari ispravak pa nova potvrda", []models.UpisanoOcitanje{rucno(-6, 335), rucno(-5, 336), rucno(0, 312), rucno(1, 313)},
			planIspravka{{}, {od: uSat(-5, 0), pomak: -19}, {od: uSat(1, 0), pomak: -42}}, uSat(10, 1), -42},
	} {
		t.Run(s.ime, func(t *testing.T) {
			p := novoPreuzimanjeUBazu(t)
			ctx := context.Background()
			var preuzeta []models.Reading
			for kad := uSat(-7, 0); kad.Before(s.krug); kad = kad.Add(time.Hour) {
				o := models.Reading{ID: uuid.New(), StationID: p.st.ID.String(), MeasuredAt: kad, LevelCm: intPtr(355 + s.povijest.pomakU(kad)),
					Source: models.ReadingSourceImport, Origin: probnoPodrijetlo}
				if *o.LevelCm != 355 {
					o.SirovoCm = intPtr(355)
				}
				preuzeta = append(preuzeta, o)
			}
			if _, err := p.ocitanja.ImportBatch(ctx, preuzeta); err != nil {
				t.Fatal(err)
			}
			for _, r := range s.rucna {
				if err := p.ocitanja.Create(ctx, &models.Reading{StationID: p.st.ID.String(), MeasuredAt: r.Kad, LevelCm: intPtr(r.Cm), Source: models.ReadingSourceManual}); err != nil {
					t.Fatal(err)
				}
			}
			redci := make([]Redak, 6)
			for i := range redci {
				redci[i] = Redak{Kad: s.krug.Add(time.Duration(i) * time.Hour), LevelCm: intPtr(355)}
			}
			if err := p.u.ispraviPoRucnom(ctx, p.st, probnoPodrijetlo, redci); err != nil {
				t.Fatal(err)
			}
			for _, r := range redci {
				if *r.LevelCm != 355+s.htio {
					t.Errorf("redak %v: %d, želim %d", r.Kad, *r.LevelCm, 355+s.htio)
				}
			}
			zadnje := s.rucna[len(s.rucna)-1].Kad
			if n := p.broj(t, `SELECT COUNT(*) FROM readings WHERE station_id = ? AND source = ? AND measured_at > ?
				AND level_cm - COALESCE(sirovo_cm, level_cm) != ?`, p.st.ID.String(), models.ReadingSourceImport, zadnje.UTC(), s.htio); n != 0 {
				t.Errorf("%d preuzetih poslije zadnjeg ručnog nema ispravak %d", n, s.htio)
			}
		})
	}
}

// izvorSutio je dokaz ispada u testovima: ovo računalo je u 17 h prvog dana,
// deset sati nakon zadnjeg očitanja u 7 h, uspješno preuzelo letvu, a izvor
// nije dao ništa novije.
var izvorSutio = []models.Preuzimanje{{Kad: uSat(0, 10), Zadnje: uSat(0, 0)}}

// bezUmjerenja je preračun letve bez umjerenja mjernog uređaja.
func bezUmjerenja(cm int) int { return cm }

// Letva s umjerenjem (uređaj = 300 + 0,6 · letva): uređaj pokazuje 600, a to
// je 500 cm na letvi. Preuzeto se preračuna i prije ikakvog ručnog očitanja,
// a očitanje upisano prije umjerenja ne nosi ispravak koji bi se prenio dalje.
// Ručno koje se slaže s preračunatim ne pokreće ispravak.
func TestUmjerenjeUredjaja(t *testing.T) {
	ods, nag := 300.0, 0.6
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero", UmjerenjeOdsjecak: &ods, UmjerenjeNagib: &nag}
	sp := &probnoSpremiste{vodostaji: []models.UpisanoOcitanje{preuzeto(0, 1, 600, 600), rucno(1, 498), rucno(2, 502)}}
	u := NoviUvoznik(sp, nil)
	u.Zapisnik = func(string, ...any) {}
	redci := satniRedci(0, 60, 600)
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{2, 30, 59} {
		if r := redci[i]; *r.LevelCm != 500 || r.SirovoCm == nil || *r.SirovoCm != 600 {
			t.Errorf("redak %d: %d, sirovo %v; želim 500 uz uređaj 600", i, *r.LevelCm, r.SirovoCm)
		}
	}
	if len(sp.ispravljeno) != 0 {
		t.Errorf("usklađeno: %+v, želim ništa", sp.ispravljeno)
	}

	// Kad ručno odstupa i od preračunatog, ispravak se računa od preračunatog.
	sp = &probnoSpremiste{vodostaji: []models.UpisanoOcitanje{rucno(1, 480), rucno(2, 481)}}
	u = NoviUvoznik(sp, nil)
	u.Zapisnik = func(string, ...any) {}
	redci = satniRedci(0, 60, 600)
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil {
		t.Fatal(err)
	}
	if r := redci[50]; *r.LevelCm != 481 || *r.SirovoCm != 600 {
		t.Errorf("uz ispravak po ručnom: %d, sirovo %d; želim 481 uz uređaj 600", *r.LevelCm, *r.SirovoCm)
	}
}

// Retku ispravljenom po ručnom očitanju protok izvora zamijeni se našim iz
// ispravljenog vodostaja, a protok izvora ostaje u bilješci; bez krivulje
// protok izvora ostaje uz bilješku (Odluke (5. 12. 2026.)). Već upisana
// očitanja usklađuju se s istim krivuljama.
func TestPreuzimanjeProtokUzIspravak(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero"}
	// Q = 100·H + 50 (H u metrima) od 0 do 400 cm
	krivulje := []models.HQKrivulja{{Letva: "jezero", VrijediOd: "2026-01-01", Odsjecci: []models.HQOdsjecak{
		{OdCm: 0, DoCm: 400, Oblik: models.OblikPolinom, P2: 100, P3: 50}}}}
	preuzmi := func(k KrivuljeLetve) ([]Redak, *probnoSpremiste) {
		t.Helper()
		sp := &probnoSpremiste{vodostaji: []models.UpisanoOcitanje{rucno(0, 312), rucno(1, 313), preuzeto(1, 1, 355, 355)}}
		u := NoviUvoznik(sp, nil)
		u.Zapisnik = func(string, ...any) {}
		u.Krivulje = k
		redci := satniRedci(0, 30, 355)
		for i := range redci {
			redci[i].FlowM3s, redci[i].FlowMetoda, redci[i].FlowBiljeska = floatPtr(404.5), models.FlowMethodKrivulja, "krivulja izmišljene službe"
		}
		if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, redci); err != nil {
			t.Fatal(err)
		}
		u.protokIzKrivulje(context.Background(), &st, redci)
		return redci, sp
	}

	redci, sp := preuzmi(func(context.Context, string) ([]models.HQKrivulja, error) { return krivulje, nil })
	if r := redci[10]; *r.FlowM3s != 404.5 || r.FlowBiljeska != "krivulja izmišljene službe" {
		t.Errorf("prije potvrde protok izvora ostaje: %v %q", *r.FlowM3s, r.FlowBiljeska)
	}
	r := redci[26]
	if q := models.ProtokIzvora(r.FlowM3s, r.FlowMetoda, r.FlowBiljeska); r.FlowM3s == nil || *r.FlowM3s < 362.99 || *r.FlowM3s > 363.01 ||
		!models.ProtokIzNaseKrivulje(r.FlowMetoda, r.FlowBiljeska) || q == nil || *q != 404.5 {
		t.Errorf("poslije potvrde: vodostaj %d, protok %v, bilješka %q", *r.LevelCm, ispisQ(r.FlowM3s), r.FlowBiljeska)
	}
	if len(sp.ispravljeno) != 1 || sp.ispravljeno[0].PomakCm != -42 || len(sp.krivuljeIspravka) != 1 {
		t.Errorf("usklađeno %+v uz %d krivulja", sp.ispravljeno, len(sp.krivuljeIspravka))
	}

	redci, sp = preuzmi(nil)
	if r := redci[26]; *r.FlowM3s != 404.5 || r.FlowBiljeska != "krivulja izmišljene službe; "+models.BiljeskaNeispravljenogUredjaja {
		t.Errorf("bez krivulje: protok %v, bilješka %q", *r.FlowM3s, r.FlowBiljeska)
	}
	if sp.krivuljeIspravka != nil {
		t.Errorf("bez krivulja usklađeno je uz %d krivulja", len(sp.krivuljeIspravka))
	}
}

// ispisQ je protok za poruku testa.
func ispisQ(q *float64) any {
	if q == nil {
		return "bez protoka"
	}
	return *q
}

// Ispad mjernog uređaja (izmišljeni brojevi): prije ispada vrijedi ispravak
// −30, uređaj zatim ne javlja 23 sata. Poslije ispada pokazuje 339 u 7 h i
// 337 u 8 h, a mjeritelj čita 318. Ručno u 7:40 uspoređuje se s uređajem u
// 8 h (najbliže) i daje −19. To je 11 cm od −30, pa bi bez pravila o ispadu
// ispravak ostao −30 do drugog ručnog. Poslije ispada stari ispravak nije
// potvrda: −19 vrijedi odmah i od kraja ispada, pa se usklađuju već upisana
// očitanja u 7 h i u 8 h. Drugo ručno bez novog ispada opet traži potvrdu.
func TestRucnoNakonIspadaOdmahPostavljaIspravak(t *testing.T) {
	preuzeta := []models.UpisanoOcitanje{preuzeto(0, 0, 270, 300), preuzeto(1, 0, 309, 339), preuzeto(1, 1, 307, 337)}
	rucnoU := func(kad time.Time, cm int) models.UpisanoOcitanje {
		return models.UpisanoOcitanje{ID: uuid.New(), Kad: kad, Cm: cm, Rucno: true}
	}
	u740 := append(slices.Clone(preuzeta), rucnoU(uSat(1, 0).Add(40*time.Minute), 318))
	plan := sloziPlanIspravka(u740, nil, probnoPodrijetlo, time.Time{}, bezUmjerenja, izvorSutio)
	if got := plan.pomakU(uSat(1, 1)); got != -19 {
		t.Errorf("ručno poslije ispada: ispravak u 8 h %d, želim −19 odmah (plan %+v)", got, plan)
	}
	p := plan.zaUpisana(u740, probnoPodrijetlo, models.Umjerenje{})
	if len(p) != 2 || p[0].LevelCm != 320 || p[1].LevelCm != 318 || p[1].PomakCm != -19 {
		t.Errorf("usklađeno %+v, želim 7 h na 320 i 8 h na 318 (−19)", p)
	}
	// Uređaj javlja svaki sat do idućeg jutra: drugo ručno s razlikom −35
	// (16 cm od −19) čeka potvrdu, jer ispada nije bilo.
	dalje := slices.Clone(u740)
	for h := 2; h <= 24; h++ {
		dalje = append(dalje, preuzeto(1, h, 318, 337))
	}
	dalje = append(dalje, rucnoU(uSat(2, 0), 302))
	plan = sloziPlanIspravka(dalje, nil, probnoPodrijetlo, time.Time{}, bezUmjerenja, izvorSutio)
	if got := plan.pomakU(uSat(2, 0).Add(time.Hour)); got != -19 {
		t.Errorf("drugo ručno bez ispada: ispravak %d, želim −19 dok se −35 ne potvrdi", got)
	}
	// Poslije ispada razlika unutar točnosti ukida ispravak, a kvar uređaja
	// (više od NajveciIspravak) ga ne mijenja.
	for _, s := range []struct {
		cm, htio int
	}{{335, 0}, {100, -30}} {
		u := append(slices.Clone(preuzeta), rucnoU(uSat(1, 0).Add(40*time.Minute), s.cm))
		if got := sloziPlanIspravka(u, nil, probnoPodrijetlo, time.Time{}, bezUmjerenja, izvorSutio).pomakU(uSat(1, 1)); got != s.htio {
			t.Errorf("ručno %d poslije ispada: ispravak %d, želim %d", s.cm, got, s.htio)
		}
	}
}

// Uređaj šuti do 8 h, a mjeritelj očita u 7:40 (izmišljeni brojevi). Ručno
// se uspoređuje s uređajem u 8 h, pa se ispad broji do 8 h, a ne do ručnog:
// novi ispravak −19 vrijedi odmah.
func TestRucnoPrijeNegoSeUredjajJavio(t *testing.T) {
	upisana := []models.UpisanoOcitanje{preuzeto(0, 0, 270, 300), preuzeto(1, 1, 307, 337),
		{ID: uuid.New(), Kad: uSat(1, 0).Add(40 * time.Minute), Cm: 318, Rucno: true}}
	plan := sloziPlanIspravka(upisana, nil, probnoPodrijetlo, time.Time{}, bezUmjerenja, izvorSutio)
	if got := plan.pomakU(uSat(1, 2)); got != -19 {
		t.Errorf("ispravak %d, želim −19 odmah (plan %+v)", got, plan)
	}
}

// Ispad je počeo prije raspona od deset dana, a ručno poslije ispada je u
// rasponu (izmišljeni brojevi). Zadnje preuzeto prije raspona pokazuje
// početak ispada, pa novi ispravak −19 ostaje i kad početak ispadne iz
// raspona.
func TestIspadPrijeRaspona(t *testing.T) {
	upisana := []models.UpisanoOcitanje{preuzeto(0, 0, 270, 300), preuzeto(1, 1, 318, 337),
		{ID: uuid.New(), Kad: uSat(1, 1), Cm: 318, Rucno: true}, preuzeto(1, 2, 318, 337)}
	plan := sloziPlanIspravka(upisana, nil, probnoPodrijetlo, uSat(0, 12), bezUmjerenja, izvorSutio)
	if got := plan.pomakU(uSat(1, 3)); got != -19 {
		t.Errorf("ispravak %d, želim −19 (plan %+v)", got, plan)
	}
	// bez ispada: zadnje preuzeto prije raspona sat prije njega, pa ručno čeka potvrdu
	upisana[0] = preuzeto(0, 11, 270, 300)
	upisana = append(upisana, preuzeto(0, 12, 270, 300), preuzeto(0, 18, 270, 300), preuzeto(1, 0, 307, 337))
	plan = sloziPlanIspravka(upisana, nil, probnoPodrijetlo, uSat(0, 12), bezUmjerenja, izvorSutio)
	if got := plan.pomakU(uSat(1, 3)); got != -30 {
		t.Errorf("bez ispada: ispravak %d, želim −30 (plan %+v)", got, plan)
	}
}

// Ispad je završio prije početka raspona, a prvo ručno poslije njega je u
// rasponu (izmišljeni brojevi): ručno prije ispada potvrdilo je −30, uređaj
// je šutio od 8 h prvog dana do 13 h drugog, a raspon počinje u 19 h.
// Spremište daje sva preuzeta od ručnog prije raspona, pa se ispad vidi i
// novo ručno odmah postavlja −19.
func TestIspadZavrsioPrijeRaspona(t *testing.T) {
	upisana := []models.UpisanoOcitanje{rucno(-1, 270), preuzeto(-1, 0, 270, 300), preuzeto(-1, 1, 270, 300)}
	for h := 6; h <= 25; h++ {
		upisana = append(upisana, preuzeto(0, h, 307, 337))
	}
	upisana = append(upisana, models.UpisanoOcitanje{ID: uuid.New(), Kad: uSat(1, 1), Cm: 318, Rucno: true})
	dokaz := []models.Preuzimanje{{Kad: uSat(-1, 10), Zadnje: uSat(-1, 1)}}
	plan := sloziPlanIspravka(upisana, nil, probnoPodrijetlo, uSat(0, 12), bezUmjerenja, dokaz)
	if got := plan.pomakU(uSat(1, 2)); got != -19 {
		t.Errorf("ispravak %d, želim −19 odmah (plan %+v)", got, plan)
	}
}

// Laptop je za vrijeme ispada bio ugašen, a server je dokazao ispad
// (izmišljeni brojevi, kao u TestIspadSamoUzDokazPreuzimanja). Laptop je
// preuzeta od kraja ispada upisao po starom pravilu (−30), a server ih
// jednom ispravi na −19, i ono u trenutku ručnog. Poslije toga ni laptop ni
// server ne mijenjaju očitanja onog drugog, a drugo ručno koje potvrđuje
// −19 izjednači ih.
func TestRazlicitoSaznanjeNePrepisujeTudje(t *testing.T) {
	upisana := []models.UpisanoOcitanje{preuzeto(0, 0, 270, 300), preuzeto(1, 1, 307, 337),
		{ID: uuid.New(), Kad: uSat(1, 1), Cm: 318, Rucno: true}}
	for h := 2; h <= 6; h++ {
		upisana = append(upisana, preuzeto(1, h, 307, 337))
	}
	laptop := []models.Preuzimanje{{Kad: uSat(1, 1).Add(10 * time.Minute), Zadnje: uSat(1, 1)}}
	uskladi := func(upisana []models.UpisanoOcitanje, preuzimanja []models.Preuzimanje) []models.IspravljenoOcitanje {
		return sloziPlanIspravka(upisana, nil, probnoPodrijetlo, time.Time{}, bezUmjerenja, preuzimanja).
			zaUpisana(upisana, probnoPodrijetlo, models.Umjerenje{})
	}
	if p := uskladi(upisana, laptop); len(p) != 0 {
		t.Errorf("laptop prepravlja svoja očitanja: %+v", p)
	}
	server := uskladi(upisana, izvorSutio)
	if len(server) != 6 || server[0].PomakCm != -19 {
		t.Fatalf("server: %+v, želim šest očitanja na −19", server)
	}
	upisana = primijeni(upisana, server)
	for ime, preuzimanja := range map[string][]models.Preuzimanje{"laptop": laptop, "server": izvorSutio} {
		if p := uskladi(upisana, preuzimanja); len(p) != 0 {
			t.Errorf("%s vraća očitanja drugog računala: %+v", ime, p)
		}
	}
	// drugo ručno potvrđuje −19: od njega oba računala računaju isto
	for h := 7; h <= 24; h++ {
		upisana = append(upisana, preuzeto(1, h, 318, 337))
	}
	upisana = append(upisana, rucno(2, 318), preuzeto(2, 1, 307, 337))
	for ime, preuzimanja := range map[string][]models.Preuzimanje{"laptop": laptop, "server": izvorSutio} {
		p := uskladi(upisana, preuzimanja)
		if len(p) != 1 || p[0].LevelCm != 318 {
			t.Errorf("%s poslije potvrde: %+v, želim samo novo očitanje na 318", ime, p)
		}
	}
}

// primijeni upisuje ispravljena očitanja u kopiju upisanih.
func primijeni(upisana []models.UpisanoOcitanje, ispravljena []models.IspravljenoOcitanje) []models.UpisanoOcitanje {
	out := slices.Clone(upisana)
	for _, i := range ispravljena {
		for k := range out {
			if out[k].ID == i.ID {
				out[k].Cm, out[k].SirovoCm = i.LevelCm, i.SirovoCm
			}
		}
	}
	return out
}

// Rupa u očitanjima od 7 h do 8 h idućeg dana, ispravak −30, ručno 318 uz
// uređaj 337 (izmišljeni brojevi). Kad je ovo računalo bilo ugašeno, a
// uređaj je radio, rupa nije ispad: vrijedi staro pravilo i −19 čeka
// potvrdu drugog ručnog. Kad je računalo radilo, a izvor nije dao ništa
// novo, rupa je ispad i −19 vrijedi odmah.
func TestIspadSamoUzDokazPreuzimanja(t *testing.T) {
	upisana := []models.UpisanoOcitanje{preuzeto(0, 0, 270, 300), preuzeto(1, 1, 307, 337),
		{ID: uuid.New(), Kad: uSat(1, 1), Cm: 318, Rucno: true}}
	for _, s := range []struct {
		ime         string
		preuzimanja []models.Preuzimanje
		htio        int
	}{
		{"računalo je bilo ugašeno, uređaj je radio", []models.Preuzimanje{{Kad: uSat(0, 0).Add(10 * time.Minute), Zadnje: uSat(0, 0)},
			{Kad: uSat(1, 1).Add(10 * time.Minute), Zadnje: uSat(1, 1)}}, -30},
		{"računalo je radilo, izvor je šutio", []models.Preuzimanje{{Kad: uSat(0, 3), Zadnje: uSat(0, 0)},
			{Kad: uSat(0, 7), Zadnje: uSat(0, 0)}, {Kad: uSat(1, 1).Add(10 * time.Minute), Zadnje: uSat(1, 1)}}, -19},
		{"preuzimanje u rupi prerano, prije šest sati šutnje", []models.Preuzimanje{{Kad: uSat(0, 5), Zadnje: uSat(0, 0)}}, -30},
		{"izvor je u rupi dao novije očitanje", []models.Preuzimanje{{Kad: uSat(0, 10), Zadnje: uSat(0, 9)}}, -30},
	} {
		plan := sloziPlanIspravka(upisana, nil, probnoPodrijetlo, time.Time{}, bezUmjerenja, s.preuzimanja)
		if got := plan.pomakU(uSat(1, 2)); got != s.htio {
			t.Errorf("%s: ispravak %d, želim %d", s.ime, got, s.htio)
		}
	}
}

// Preuzimanje bilježi da je izvor odgovorio i koje je najnovije očitanje
// dao. Kad se trag preuzimanja ne da ni zabilježiti ni pročitati, ispravak
// se ne slaže i ništa se ne upisuje, da se ne izmisli ni ne propusti ispad.
func TestPreuzimanjeBiljeziOdgovorIzvora(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero", JavniURL: "https://mvodostaji.voda.hr/Home/PregledVodostajaPostaje?sektorID=2&bpID=34&postajaID=424", JavniUvoz: true}
	sp := &probnoSpremiste{letve: []models.Station{st}, postojeca: map[int64]bool{}}
	u := NoviUvoznik(sp, nil)
	u.Client.HTTP = &http.Client{Transport: probniPrijenos{probnaTablica}}
	var dnevnik []string
	u.Zapisnik = func(f string, a ...any) { dnevnik = append(dnevnik, f) }
	s := u.Preuzmi(context.Background(), &st)
	if len(sp.preuzimanja) != 1 || !sp.preuzimanja[0].Kad.Equal(s.Kad) || !sp.preuzimanja[0].Zadnje.Equal(s.ZadnjeKad) {
		t.Errorf("trag preuzimanja %+v, stanje %+v", sp.preuzimanja, s)
	}
	sp.greskaPreuzimanja, sp.upisano = errors.New("disk je pun"), nil
	s = u.Preuzmi(context.Background(), &st)
	if s.Greska != "disk je pun" || len(sp.upisano) != 0 ||
		!slices.ContainsFunc(dnevnik, func(d string) bool { return strings.Contains(d, "preuzimanje se ne da zabilježiti") }) {
		t.Errorf("greška traga: stanje %+v, upisano %d, dnevnik %v", s, len(sp.upisano), dnevnik)
	}
}

// Odluke (22. 12. 2026.): vrijednost koju upis odbaci ne kaže da je
// uređaj radio. Uređaj koji satima šalje samo takve (izmišljeni brojevi)
// šuti kao u ispadu, pa ga računalo broji kao dokazani ispad.
func TestOdbacenoNijeRadUredjaja(t *testing.T) {
	st := models.Station{ID: uuid.New(), Code: "jezero"}
	sp := &probnoSpremiste{}
	u := NoviUvoznik(sp, nil)
	u.Granica = func(context.Context, string) (models.GranicaLetve, bool) { return models.GranicaLetve{Cm: 500}, true }
	cm := func(v int) *int { return &v }
	sada := uSat(0, 12)
	redci := []Redak{{Kad: uSat(0, 0), LevelCm: cm(300)}, {Kad: uSat(0, 1), LevelCm: cm(models.VodostajNajmanjeCm - 1)},
		{Kad: uSat(0, 2), LevelCm: cm(900)}, {Kad: uSat(0, 3)}, {Kad: uSat(0, 4), LevelCm: cm(models.VodostajNajviseCm + 1)}}
	rezerva := []Redak{{Kad: sada.Add(3 * time.Hour), LevelCm: cm(300)}, {Kad: uSat(0, 5), LevelCm: cm(models.VodostajNajmanjeCm - 7)}}
	u.zabiljeziPreuzimanje(context.Background(), &st, sada, redci, rezerva)
	u.zabiljeziPreuzimanje(context.Background(), &st, uSat(0, 13), rezerva[1:])
	if len(sp.preuzimanja) != 2 || !sp.preuzimanja[0].Zadnje.Equal(uSat(0, 0)) || !sp.preuzimanja[1].Zadnje.IsZero() {
		t.Fatalf("preuzimanja %+v, želim zadnje u 0 h pa nijedno", sp.preuzimanja)
	}
	if !models.DokazanIspad(uSat(0, 0), uSat(0, 14), sp.preuzimanja) {
		t.Error("uređaj koji šalje samo odbačene vrijednosti nije u ispadu")
	}
	// bez gornje granice letve prolazi sve u rasponu
	u.Granica = nil
	u.zabiljeziPreuzimanje(context.Background(), &st, sada, redci)
	if z := sp.preuzimanja[2].Zadnje; !z.Equal(uSat(0, 2)) {
		t.Errorf("bez granice zadnje %v, želim 2 h", z)
	}
}

// Preuzimanje sudi o vrijednosti onako kako je vidi upis: umjerenu i
// ispravljenu po ručnom. Uređaj čiju vrijednost tek umjerenje ili ispravak
// +40 cm podigne iznad gornje granice letve nije radio, iako bi njegovu
// sirovu vrijednost upis primio; uz višu granicu radi (izmišljeni brojevi).
func TestPreuzimanjeSudiKaoUpis(t *testing.T) {
	umjerenje := func(st *models.Station) { st.UmjerenjeOdsjecak, st.UmjerenjeNagib = floatPtr(0), floatPtr(0.5) }
	ispravak := func() []models.UpisanoOcitanje {
		return []models.UpisanoOcitanje{rucno(0, 190), rucno(1, 190), preuzeto(0, 0, 150, 150), preuzeto(1, 0, 150, 150)}
	}
	for _, s := range []struct {
		ime              string
		letva            func(*models.Station)
		vodostaji        []models.UpisanoOcitanje
		uredjaj, granica int
		upis             int // vodostaj koji upis vidi; 0 kad ga odbaci
	}{
		{"umjerenje, iznad granice", umjerenje, nil, 90, 150, 0},
		{"umjerenje, ispod granice", umjerenje, nil, 90, 200, 180},
		{"ispravak +40, iznad granice", nil, ispravak(), 150, 180, 0},
		{"ispravak +40, ispod granice", nil, ispravak(), 150, 200, 190},
	} {
		st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero", JavniURL: "https://primjer.hr/jezero", JavniUvoz: true}
		if s.letva != nil {
			s.letva(&st)
		}
		sp := &probnoSpremiste{letve: []models.Station{st}, postojeca: map[int64]bool{}, vodostaji: s.vodostaji}
		u := NoviUvoznik(sp, nil)
		u.Granica = func(context.Context, string) (models.GranicaLetve, bool) {
			return models.GranicaLetve{Cm: s.granica}, true
		}
		// retci iza drugog ručnog, od kojeg vrijedi ispravak
		u.Izvori = []Izvor{probniIzvor{naziv: probnoPodrijetlo, redci: satniRedci(1, 4, s.uredjaj)[1:]}}
		u.Preuzmi(context.Background(), &st)
		if len(sp.preuzimanja) != 1 {
			t.Fatalf("%s: preuzimanja %+v", s.ime, sp.preuzimanja)
		}
		zadnje := sp.preuzimanja[0].Zadnje
		switch {
		case s.upis == 0 && (!zadnje.IsZero() || len(sp.upisano) != 0):
			t.Errorf("%s: uređaj je radio do %v, upisano %d", s.ime, zadnje, len(sp.upisano))
		case s.upis != 0 && (!zadnje.Equal(uSat(1, 3)) || len(sp.upisano) != 3 || *sp.upisano[2].LevelCm != s.upis):
			t.Errorf("%s: zadnje %v, upisano %+v", s.ime, zadnje, sp.upisano)
		}
	}
}

// ispadPaUredjaj su upisana očitanja letve kojoj je ispravak −30 potvrdilo
// ručno očitanje dan prije ispada (izmišljeni brojevi): uređaj zatim šuti od
// 7 h do 17 h, a od tada javlja svaki sat 337 i upisan je po starom
// ispravku (307). Ručno idućeg jutra u 7 h čita 335, dakle uređaj je opet
// točan.
func ispadPaUredjaj() []models.UpisanoOcitanje {
	upisana := []models.UpisanoOcitanje{rucno(-2, 270), preuzeto(-2, 0, 300, 300), rucno(-1, 270), preuzeto(-1, 0, 270, 300)}
	for h := 1; h <= 24; h++ {
		upisana = append(upisana, preuzeto(-1, h, 270, 300))
	}
	for h := 34; h <= 48; h++ {
		upisana = append(upisana, preuzeto(-1, h, 307, 337))
	}
	return append(upisana, rucno(1, 335), preuzeto(1, 1, 337, 337))
}

// Odluke (19. 12. 2026.): ručno poslije dokazanog ispada ispravlja i
// očitanja od kraja ispada do sebe, jer se uređaj u međuvremenu nije
// mijenjao. Računalo bez dokaza ta očitanja ne dira, ni prije ni poslije
// nego ih računalo s dokazom ispravi, pa jedno drugome ne vraćaju zapis.
func TestIspravakOdKrajaIspada(t *testing.T) {
	upisana := ispadPaUredjaj()
	server := []models.Preuzimanje{{Kad: uSat(0, 7), Zadnje: uSat(0, 0)}}
	laptop := []models.Preuzimanje{{Kad: uSat(1, 0).Add(10 * time.Minute), Zadnje: uSat(1, 0)}}
	uskladi := func(upisana []models.UpisanoOcitanje, preuzimanja []models.Preuzimanje) []models.IspravljenoOcitanje {
		return sloziPlanIspravka(upisana, nil, probnoPodrijetlo, time.Time{}, bezUmjerenja, preuzimanja).
			zaUpisana(upisana, probnoPodrijetlo, models.Umjerenje{})
	}
	p := uskladi(upisana, server)
	if len(p) != 15 {
		t.Fatalf("server je uskladio %d očitanja, želim 15 od kraja ispada do ručnog", len(p))
	}
	for _, i := range p {
		if i.LevelCm != 337 || i.PomakCm != 0 || i.SirovoCm != nil {
			t.Fatalf("server: %+v, želim vrijednost uređaja bez ispravka", i)
		}
	}
	if l := uskladi(upisana, laptop); len(l) != 0 {
		t.Errorf("laptop bez dokaza prepravlja očitanja od kraja ispada: %+v", l)
	}
	upisana = primijeni(upisana, p)
	for ime, preuzimanja := range map[string][]models.Preuzimanje{"laptop": laptop, "server": server} {
		if l := uskladi(upisana, preuzimanja); len(l) != 0 {
			t.Errorf("%s poslije ispravka mijenja očitanja: %+v", ime, l)
		}
	}
	plan := sloziPlanIspravka(upisana, nil, probnoPodrijetlo, time.Time{}, bezUmjerenja, laptop)
	if got := plan.pomakU(uSat(1, 2)); got != 0 {
		t.Errorf("laptop poslije ručnog: ispravak %d, želim 0", got)
	}
}

// Uređaj je poslije ispada javljao dvanaest dana bez ručnog očitanja
// (izmišljeni brojevi). Novi ispravak tada ne seže dalje od deset dana
// prije ručnog: starija očitanja ostaju kakva jesu.
func TestIspravakOdKrajaIspadaNajviseDesetDana(t *testing.T) {
	upisana := []models.UpisanoOcitanje{preuzeto(0, 0, 270, 300)}
	for h := 8; h <= 12*24; h++ {
		upisana = append(upisana, preuzeto(0, h, 307, 337))
	}
	upisana = append(upisana, rucno(12, 335))
	server := []models.Preuzimanje{{Kad: uSat(0, 7), Zadnje: uSat(0, 0)}}
	plan := sloziPlanIspravka(upisana, nil, probnoPodrijetlo, time.Time{}, bezUmjerenja, server)
	if len(plan) != 2 || !plan[1].od.Equal(uSat(2, 0)) || plan[1].pomak != 0 {
		t.Fatalf("plan %+v, želim 0 od desetog dana prije ručnog", plan)
	}
	p := plan.zaUpisana(upisana, probnoPodrijetlo, models.Umjerenje{})
	if len(p) != 10*24 {
		t.Errorf("usklađeno %d očitanja, želim %d", len(p), 10*24)
	}
}

// Uz dvije rupe vrijedi početak prve duge rupe, bez obzira na to za koju
// rupu računalo ima dokaz: uz ijedan dokazani ispad to je ispad, a bez njega
// nepoznato, i kad je uređaj u prvoj rupi radio, a za drugu se ne zna.
func TestStanjeIzmedjuPocetakRupe(t *testing.T) {
	vremena := []time.Time{uSat(0, 0), uSat(0, 10), uSat(0, 11), uSat(1, 0), uSat(1, 1)}
	prva := models.Preuzimanje{Kad: uSat(0, 7), Zadnje: uSat(0, 0)}
	druga := models.Preuzimanje{Kad: uSat(0, 20), Zadnje: uSat(0, 11)}
	radila := models.Preuzimanje{Kad: uSat(0, 5), Zadnje: uSat(0, 3)}
	for _, s := range []struct {
		ime   string
		dokaz []models.Preuzimanje
		zelim models.Rupa
	}{
		{"obje dokazane", []models.Preuzimanje{prva, druga}, models.RupaIspad},
		{"dokazana prva", []models.Preuzimanje{prva}, models.RupaIspad},
		{"dokazana druga", []models.Preuzimanje{druga}, models.RupaIspad},
		{"bez dokaza", nil, models.RupaNepoznata},
		{"u prvoj radio, druga nepoznata", []models.Preuzimanje{radila}, models.RupaNepoznata},
	} {
		if r, od := stanjeIzmedju(vremena, time.Time{}, uSat(1, 1), s.dokaz); r != s.zelim || !od.Equal(uSat(0, 0)) {
			t.Errorf("%s: %v od %v, želim %v od 0 h", s.ime, r, od, s.zelim)
		}
	}
	if r, _ := stanjeIzmedju(vremena, uSat(1, 0), uSat(1, 1), nil); r != models.RupaUredjajRadio {
		t.Errorf("bez rupe: %v", r)
	}
}

// dvijeRupe su upisana očitanja letve kojoj je ispravak −30 potvrdilo ručno
// (izmišljeni brojevi): uređaj šuti od 0 h do 8 h i od 10 h do 18 h, u
// međuvremenu javlja 337 upisano po starom ispravku (307), a ručno idućeg
// jutra čita 335.
func dvijeRupe() []models.UpisanoOcitanje {
	upisana := []models.UpisanoOcitanje{rucno(-2, 270), preuzeto(-2, 0, 300, 300), rucno(-1, 270), preuzeto(-1, 0, 270, 300)}
	for h := 1; h <= 24; h++ {
		upisana = append(upisana, preuzeto(-1, h, 270, 300))
	}
	for _, h := range []int{32, 33, 34, 42, 43, 44, 45, 46, 47, 48} {
		upisana = append(upisana, preuzeto(-1, h, 307, 337))
	}
	return append(upisana, rucno(1, 335), preuzeto(1, 1, 337, 337))
}

// Dvije rupe dulje od šest sati između dva ručna, a računala imaju dokaz
// za različite rupe. Svako s dokazom računa od prve rupe, pa novi ispravak
// dobiju i sati između rupa, a od drugog kruga nijedno računalo ne
// prepravlja očitanja, kojim god redom rade. Računalo bez dokaza, i ono
// kojem je u prvoj rupi uređaj radio, a za drugu ne zna, unatrag ne piše.
func TestDvijeRupeRazlicitDokaz(t *testing.T) {
	prva := models.Preuzimanje{Kad: uSat(0, 7), Zadnje: uSat(0, 0)}
	druga := models.Preuzimanje{Kad: uSat(0, 17), Zadnje: uSat(0, 10)}
	radila := models.Preuzimanje{Kad: uSat(0, 5), Zadnje: uSat(0, 3)}
	uskladi := func(upisana []models.UpisanoOcitanje, preuzimanja []models.Preuzimanje) []models.IspravljenoOcitanje {
		return sloziPlanIspravka(upisana, nil, probnoPodrijetlo, time.Time{}, bezUmjerenja, preuzimanja).
			zaUpisana(upisana, probnoPodrijetlo, models.Umjerenje{})
	}
	for _, s := range []struct {
		ime  string
		a, b []models.Preuzimanje
	}{
		{"prva i druga", []models.Preuzimanje{prva}, []models.Preuzimanje{druga}},
		{"obje i druga", []models.Preuzimanje{prva, druga}, []models.Preuzimanje{druga}},
		{"obje i prva", []models.Preuzimanje{prva, druga}, []models.Preuzimanje{prva}},
		{"prva i bez dokaza", []models.Preuzimanje{prva}, nil},
		{"druga i radila u prvoj", []models.Preuzimanje{druga}, []models.Preuzimanje{radila}},
	} {
		for _, red := range [][2][]models.Preuzimanje{{s.a, s.b}, {s.b, s.a}} {
			upisana := dvijeRupe()
			upisana = primijeni(upisana, uskladi(upisana, red[0]))
			upisana = primijeni(upisana, uskladi(upisana, red[1]))
			for _, h := range []int{8, 9} {
				if cm := preuzetoU(upisana, uSat(0, h)); cm != 337 {
					t.Errorf("%s: između rupa u %d h upisano %d, želim vrijednost po novom ispravku", s.ime, h, cm)
				}
			}
			for i, preuzimanja := range red {
				if p := uskladi(upisana, preuzimanja); len(p) != 0 {
					t.Errorf("%s: računalo %d u drugom krugu prepravlja %d očitanja", s.ime, i+1, len(p))
				}
			}
		}
	}
	for _, preuzimanja := range [][]models.Preuzimanje{nil, {radila}} {
		upisana := dvijeRupe()
		for _, p := range uskladi(upisana, preuzimanja) {
			if kad := kadOcitanja(upisana, p.ID); kad.Before(uSat(1, 0)) {
				t.Errorf("računalo bez dokaza ispada prepravlja očitanje iz %v", kad)
			}
		}
	}
}

// preuzetoU je upisani vodostaj preuzetog očitanja u trenutku kad; 0 kad
// ga nema.
func preuzetoU(upisana []models.UpisanoOcitanje, kad time.Time) int {
	for _, o := range upisana {
		if !o.Rucno && o.Kad.Equal(kad) {
			return o.Cm
		}
	}
	return 0
}

// kadOcitanja je vrijeme upisanog očitanja id.
func kadOcitanja(upisana []models.UpisanoOcitanje, id uuid.UUID) time.Time {
	for _, o := range upisana {
		if o.ID == id {
			return o.Kad
		}
	}
	return time.Time{}
}
