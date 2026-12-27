package web

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

func tekstKnjigeLetve(t *testing.T, iz IzvjesceLetve) string {
	t.Helper()
	var b bytes.Buffer
	if err := KnjigaLetve(iz, ZaglavljeIzvoza{
		Organizacija: "Hrvatske vode", Odjel: "VGO Osijek", Centar: "COP Osijek",
	}).Zapisi(&b); err != nil {
		t.Fatalf("sastavljanje xlsx: %v", err)
	}
	redci, err := procitajXLSX(b.Bytes())
	if err != nil {
		t.Fatalf("čitanje sastavljenog xlsx: %v", err)
	}
	var sve []string
	for _, red := range redci {
		sve = append(sve, red...)
	}
	return strings.Join(sve, "\n")
}

func TestExcelLetvePreslikavaTriStranice(t *testing.T) {
	tests := []struct {
		dio      string
		pripremi func(*IzvjesceLetve)
		mora     []string
		neSmije  []string
	}{
		{
			dio: izvjesceKartica,
			mora: []string{"LETVA X-LETVA", "Pragovi obrane od poplava",
				"Kota nule vodomjera", "Zabilježeni ekstremi"},
			neSmije: []string{"Povratni vodostaji", "Valovi obrane u nizu"},
		},
		{
			dio: izvjesceHistorijat,
			mora: []string{"HISTORIJAT LETVE X-LETVA", "Povratni vodostaji",
				"25 godina", "Valovi obrane u nizu"},
			neSmije: []string{"Pragovi obrane od poplava", "Kota nule vodomjera"},
		},
		{
			dio: izvjesceOcitanja,
			pripremi: func(iz *IzvjesceLetve) {
				iz.OcitanjaOpis = "zadnjih 30 dana"
				iz.Ocitanja = probnaOcitanja(time.Date(2026, 9, 8, 7, 0, 0, 0, models.Zagreb))
			},
			mora: []string{"OČITANJA LETVE X-LETVA", "zadnjih 30 dana",
				"660", "Ivan Horvat", "očitano s letve"},
			neSmije: []string{"Povratni vodostaji", "Pragovi obrane od poplava"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.dio, func(t *testing.T) {
			iz := probnoIzvjesce(t)
			iz.Dio = tc.dio
			if tc.pripremi != nil {
				tc.pripremi(&iz)
			}
			s := tekstKnjigeLetve(t, iz)
			for _, want := range tc.mora {
				if !strings.Contains(s, want) {
					t.Errorf("Excel %s nema %q", tc.dio, want)
				}
			}
			for _, ne := range tc.neSmije {
				if strings.Contains(s, ne) {
					t.Errorf("Excel %s nosi %q s druge stranice", tc.dio, ne)
				}
			}
		})
	}
}

func TestImeExcelIzvjescaRazlikujePoglede(t *testing.T) {
	st := models.Station{Code: "x-letva"}
	kad := time.Date(2026, 9, 13, 12, 0, 0, 0, models.Zagreb)
	vidjeno := map[string]bool{}
	for _, dio := range []string{izvjesceKartica, izvjesceHistorijat, izvjesceOcitanja} {
		ime := imeIzvjesca(st, kad, dio)
		if !strings.HasSuffix(ime, ".xlsx") {
			t.Errorf("ime nije Excel datoteka: %q", ime)
		}
		if vidjeno[ime] {
			t.Errorf("pogledi dijele ime %q", ime)
		}
		vidjeno[ime] = true
	}
}

// Excel historijata nosi što i stranica: za svaki od najviših valova kada bi
// po vodostaju počeo i završio svaki dosegnuti stupanj, ne samo početak i
// kraj vala i najviši stupanj (Odluke (8. 10. 2026.), pitanje 14).
func TestExcelHistorijataNosiVremenaSvakogStupnjaVala(t *testing.T) {
	iz := probnoIzvjesce(t)
	iz.Dio = izvjesceHistorijat
	iz.Sastavio = "Pero Perić"
	if len(iz.Valovi) != 1 || iz.Valovi[0].NajviseDosegnuto() != models.PhaseEmergency {
		t.Fatalf("priprema testa: %d valova", len(iz.Valovi))
	}
	s := tekstKnjigeLetve(t, iz)
	v := iz.Valovi[0]
	for _, z := range iz.ValoviZbroj {
		if !strings.Contains(s, z.Stupanj.Label()) {
			t.Errorf("u tablici valova nema stupca %s", z.Stupanj.Label())
		}
		st := v.StupanjZa(z.Stupanj)
		if st == nil {
			continue
		}
		vrijeme := st.PoceloHR() + " → " + st.ZavrsiloHR()
		if !strings.Contains(s, vrijeme) {
			t.Errorf("Excel nema kada bi %s počelo i završilo (%s)", z.Stupanj.Label(), vrijeme)
		}
	}
}

// Tablica valova u Excelu stane u list i za stupanj prekinut u valu kaže u
// koliko navrata, a za nedosegnuti stavlja crticu, kao i stranica.
func TestTablicaValovaStaneUListIBrojiNavrate(t *testing.T) {
	cm := func(v int) *int { return &v }
	st := models.Station{Prep: models.Threshold{Cm: cm(310)}, Regular: models.Threshold{Cm: cm(520)},
		Emergency: models.Threshold{Cm: cm(680)}, State: models.Threshold{Cm: cm(830)}}
	pragovi := st.PragoviObrane()
	poc := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
	var niz []models.HidroTocka
	for _, d := range []struct{ sati, cm int }{{1, 100}, {24, 400}, {36, 600}, {12, 400}, {36, 600}, {24, 400}, {1, 100}} {
		for i := 0; i < d.sati; i++ {
			niz = append(niz, models.HidroTocka{Kad: poc.Add(time.Duration(len(niz)) * time.Hour), Vrijednost: float64(d.cm)})
		}
	}
	valovi := models.Valovi(niz, pragovi)
	zbroj := models.ZbrojValova(valovi, pragovi)
	glave, redci := tablicaValova(valovi, zbroj)
	if len(glave) != stupacaLetve || len(redci) != 1 || len(redci[0]) != len(glave) {
		t.Fatalf("stupaca %d (list ima %d), redaka %d", len(glave), stupacaLetve, len(redci))
	}
	redovna := valovi[0].StupanjZa(models.PhaseRegular)
	if redovna == nil || redovna.Navrata != 2 {
		t.Fatal("priprema testa: redovna obrana mora biti u dva navrata")
	}
	if c := redci[0][6]; glave[6] != models.PhaseRegular.Label() ||
		!strings.Contains(c, redovna.PoceloHR()+" → "+redovna.ZavrsiloHR()) || !strings.Contains(c, "u 2 navrata") {
		t.Errorf("stupac %s: %q", glave[6], c)
	}
	if glave[7] != models.PhaseEmergency.Label() || redci[0][7] != "—" {
		t.Errorf("nedosegnuta izvanredna obrana: %q", redci[0][7])
	}
}

// Excel historijata nosi i ostale odjeljke stranice: promjene kote nule, niz
// mjerenja, odakle podaci dolaze, krivulje protoka i proglašene obrane.
func TestExcelHistorijataNosiOstaleOdjeljkeStranice(t *testing.T) {
	iz := probnoIzvjesce(t)
	iz.Dio = izvjesceHistorijat
	iz.Sastavio = "Ana Anić"
	kota := 89.947
	iz.Station.ZeroDatumHistory = []models.ZeroDatumChange{
		{Datum: &kota, System: "TRST"},
		{ValidFrom: "2015-03-01", Datum: &kota, System: "HVRS71", Note: "novi elaborat"},
	}
	iz.Sazetak = []models.SazetakVelicine{{Velicina: "vodostaj", Od: "1950-01-01", Do: "2026-09-30",
		Zapisa: 46000, Srednjak: 300.5, Min: -60, MinNa: "1950-10-20", Max: 780, MaxNa: "1970-04-10"}}
	iz.Spojevi = []models.SpojDoseg{{Velicina: "vodostaj", Korak: "dnevni", Od: "1950-01-01", Do: "2026-09-30",
		Zapisa: 100, Dijelovi: []models.SpojDio{{Izvor: "his2000", Zapisa: 100}}}}
	iz.Krivulje = []models.HQKrivulja{
		{VrijediOd: "2010-01-01", VrijediDo: "2019-12-31", Izvor: "DHMZ", Odsjecci: []models.HQOdsjecak{{OdCm: -100, DoCm: 300}}},
		{VrijediOd: "2020-01-01", Izvor: "DHMZ", Odsjecci: []models.HQOdsjecak{{OdCm: -100, DoCm: 300}, {OdCm: 300, DoCm: 900}}},
	}
	kraj := time.Date(2024, 6, 9, 10, 0, 0, 0, time.UTC)
	iz.Episodes = []models.DefenseEpisode{{SectionCode: "P.1.1", Phase: models.PhaseRegular,
		StartedAt: time.Date(2024, 6, 3, 8, 0, 0, 0, time.UTC), EndedAt: &kraj}}
	s := tekstKnjigeLetve(t, iz)
	for _, want := range []string{
		"Promjene kote nule", "od početka mjerenja", "1.\u00a03.\u00a02015.", "HVRS71", "novi elaborat",
		"Niz mjerenja", "Vodostaj", "1.\u00a01.\u00a01950. – 30.\u00a09.\u00a02026.",
		"Odakle podaci dolaze", "dnevni", models.NazivIzvora("his2000"),
		"Krivulje protoka", "1.\u00a01.\u00a02010. – 31.\u00a012.\u00a02019.", "1.\u00a01.\u00a02020. – do danas", "-100 do 300 cm\n300 do 900 cm",
		"Proglašene obrane", "P.1.1", "3.\u00a06.\u00a02024. 10:00", "9.\u00a06.\u00a02024. 12:00", models.PhaseRegular.Label(),
	} {
		if !strings.Contains(s, want) {
			t.Errorf("u Excelu historijata nema %q", want)
		}
	}
}

// Svi datumi u sva tri Excela letve (kartica, historijat, očitanja) pišu se
// zajedničkim zapisom s neprelomivim razmakom (U+00A0): 2. 1. 2006.,
// 2. 1. 2006. u 7 h za satne valove i 2. 1. 2006. 15:04 za točno vrijeme;
// bez oblika 02.01.2006. i 2.1.2006. 07h.
func TestExcelLetveJedinstveniDatumi(t *testing.T) {
	// Kartica: ekstremi i vrijeme sastavljanja; nepročitan tekst ostaje kakav jest.
	izK := probnoIzvjesce(t)
	izK.Dio = izvjesceKartica
	izK.Station.Extremes[0].OnDate = "2010-05-02"
	izK.Station.Extremes[1].OnDate = "oko 1970."
	sK := tekstKnjigeLetve(t, izK)
	for _, want := range []string{"2.\u00a05.\u00a02010.", "oko 1970.", "9.\u00a09.\u00a02026. 11:00"} {
		if !strings.Contains(sK, want) {
			t.Errorf("kartica nema %q", want)
		}
	}
	if strings.Contains(sK, "09.09.2026.") {
		t.Errorf("kartica još sadrži zapis 02.01.2006.")
	}

	// Historijat: satni val ima „2. 1. 2006. u 7 h” s U+00A0.
	izH := probnoIzvjesce(t)
	izH.Dio = izvjesceHistorijat
	sH := tekstKnjigeLetve(t, izH)
	if !strings.Contains(sH, "u\u00a0") || !strings.Contains(sH, "\u00a0h") {
		t.Errorf("historijat nema zapis sata vala s U+00A0")
	}

	// Očitanja: vrijeme očitanja i vrijeme sastavljanja.
	izO := probnoIzvjesce(t)
	izO.Dio = izvjesceOcitanja
	izO.Ocitanja = probnaOcitanja(time.Date(2026, 9, 8, 7, 0, 0, 0, models.Zagreb))
	sO := tekstKnjigeLetve(t, izO)
	for _, want := range []string{"8.\u00a09.\u00a02026. 07:00", "9.\u00a09.\u00a02026. 11:00"} {
		if !strings.Contains(sO, want) {
			t.Errorf("očitanja nemaju %q", want)
		}
	}
	if strings.Contains(sO, "08.09.2026.") {
		t.Errorf("očitanja još sadrže zapis 02.01.2006.")
	}
}

// Kad val dodiruje rub niza ili rupu u podacima dulju od tri dana, Excel
// historijata uz trajanja stavlja znak + i objašnjenje ispod tablice; kad
// takvog vala nema, ni znaka ni objašnjenja nema.
func TestExcelHistorijataZnakPlusNaRubuVala(t *testing.T) {
	const objasnjenje = "Znak + znači da val dodiruje rub niza ili rupu u podacima dulju od tri dana i da je trajanje najmanje toliko."

	// Bez ruba: izvještaj ostaje isti, bez znaka + i bez objašnjenja.
	bezRuba := probnoIzvjesce(t)
	bezRuba.Dio = izvjesceHistorijat
	sBez := tekstKnjigeLetve(t, bezRuba)
	if strings.Contains(sBez, objasnjenje) || strings.Contains(sBez, " h +") {
		t.Errorf("izvještaj bez ruba ne smije imati znak + ni objašnjenje")
	}

	// S valom na rubu niza (niz počinje već iznad praga pripremnog stanja):
	cm := func(v int) *int { return &v }
	st := models.Station{
		Code: "gornja-magla", Name: "Gornja Magla",
		Prep:    models.Threshold{Cm: cm(250)},
		Regular: models.Threshold{Cm: cm(400)},
	}
	pragovi := st.PragoviObrane()
	poc := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)
	var niz []models.HidroTocka
	for i := 0; i < 30; i++ {
		niz = append(niz, models.HidroTocka{Kad: poc.Add(time.Duration(i) * time.Hour), Vrijednost: 320})
	}
	niz = append(niz, models.HidroTocka{Kad: poc.Add(30 * time.Hour), Vrijednost: 150})
	valovi := models.Valovi(niz, pragovi)
	zbroj := models.ZbrojValova(valovi, pragovi)
	if len(valovi) != 1 || !valovi[0].NaRubu() || !zbroj[0].NaRubu {
		t.Fatalf("priprema testa: val na rubu nije označen (%+v, %+v)", valovi, zbroj)
	}

	iz := IzvjesceLetve{
		Dio:         izvjesceHistorijat,
		Station:     st,
		Valovi:      valovi,
		ValoviZbroj: zbroj,
		ValoviNiz:   models.RazdobljeNiza{Od: poc, Do: poc.Add(30 * time.Hour), Zapisa: len(niz)},
		Sastavio:    "Ivana Ivić",
		Kad:         time.Date(2026, 9, 9, 11, 0, 0, 0, models.Zagreb),
	}
	s := tekstKnjigeLetve(t, iz)
	pr := valovi[0].StupanjZa(models.PhasePrep)
	for _, want := range []string{
		zbroj[0].UkupnoHR() + " +",
		zbroj[0].UkupnoIznadHR() + " +",
		zbroj[0].NajduljeHR() + " +",
		brojHR(pr.Sati()) + " h +",
		objasnjenje,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("Excel s rubnim valom nema %q", want)
		}
	}
	// Stupanj koji nije dosegnut nema znak +.
	if strings.Contains(s, "— +") {
		t.Error("nedosegnuti stupanj ne smije dobiti znak +")
	}
}
