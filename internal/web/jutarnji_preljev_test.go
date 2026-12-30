package web

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Letve, dionice i kote u ovim testovima su izmišljeni.

func TestKotaPreljeva(t *testing.T) {
	for naziv, zeli := range map[string]float64{
		"preljev : 101,50 m n.J.m.":                     101.5,
		"preljev: 102.700 m n.J.m. Qmax= 1,11 m3/s":     102.7,
		"preljev: 103,33 m n.J.m.* Qmax = 2,22 m3/s":    103.33,
		"preljev: 104,50m n.J.m. Qmax = 3,33 m3/s":      104.5,
		"Preljev 1205 m n. J. m.":                       1205,
		"preljev: Qmax = 3,33 m3/s":                     0,
		"preljev: 1.205 m n.J.m.":                       0, // 1,205 ili 1205
		"preljev: 1.205,00 m n.J.m.":                    0,
		"preljev: 101,50 – 102,00 m n.J.m.":             0,
		"preljev: 101,50 m n.J.m., gornji 102 m n.J.m.": 0,
		"preljev: 105,5 m":                              0,
		"preljevna građevina u km 1,2, 101,50 m n.J.m.": 0,
	} {
		if kota, ok := kotaPreljeva(naziv); kota != zeli || ok != (zeli > 0) {
			t.Errorf("„%s”: %g %v, želim %g", naziv, kota, ok, zeli)
		}
	}
}

func TestKotePreljeva(t *testing.T) {
	dio := func(objekti []string, letve ...string) models.SectionPart {
		p := models.SectionPart{StationIDs: letve, Gauges: []models.GaugeItem{{StationName: "Prema Pravilniku akumulacije"}}}
		for _, o := range objekti {
			p.Objects = append(p.Objects, models.PartObject{Name: o})
		}
		return p
	}
	dionice := []models.Section{
		{Code: "P.1.1", Parts: []models.SectionPart{
			dio([]string{"most", "preljev: 101,50 m n.J.m."}, "luka"),
			dio([]string{"preljev: 102.700 m n.J.m."}, "brod", "brod"),
			dio([]string{"most", "ustava"}, "kula")}},
		{Code: "P.1.2", Parts: []models.SectionPart{
			dio([]string{"preljev: 103 m n.J.m.", "preljev: 104 m n.J.m."}, "dva-preljeva"),
			dio([]string{"preljev: 103 m n.J.m."}, "prva", "druga"),
			dio([]string{"preljev: 103 m n.J.m."}),
			dio([]string{"preljev: visok"}, "necitko"),
			dio([]string{"preljev: 101,50 m n.J.m."}, "luka"),
			dio([]string{"preljev: 105 m n.J.m."}, "sporna")}},
		{Code: "P.1.3", Parts: []models.SectionPart{dio([]string{"preljev: 106 m n.J.m."}, "sporna"), dio([]string{"preljev: 105 m n.J.m."}, "sporna")}},
	}
	if got := kotePreljeva(dionice); !maps.Equal(got, map[string]float64{"luka": 101.5, "brod": 102.7}) {
		t.Errorf("kote %v", got)
	}
}

func TestNapomenaPreljeva(t *testing.T) {
	kota := func(v float64) *float64 { return &v }
	stupac := func(ime string, preljev, nula *float64) stupacJutra {
		return stupacJutra{letvaJutra: letvaJutra{Preljev: preljev, Letva: models.Station{Code: ime, Name: ime, ZeroDatum: nula, ZeroDatumSystem: "TRST"}}}
	}
	nadMorem := stupac("Kula", kota(120), kota(100))
	nadMorem.Letva.KotaNM = true
	stupci := []stupacJutra{stupac("Luka", kota(101.5), kota(92.804)), stupac("Bara", nil, kota(90)), stupac("Brod", kota(102.7), nil), stupac("Greda", kota(99.125), kota(100)), nadMorem, stupac("Jezero", kota(130), kota(0))}
	zeli := "Preljev: Luka 101,50 m n. J. m. (+870 cm na letvi), Brod 102,70 m n. J. m., Greda 99,125 m n. J. m. (-88 cm na letvi), Kula 120,00 m n. J. m., Jezero 130,00 m n. J. m."
	if got := napomenaPreljeva(stupci); len(got) != 1 || got[0] != zeli {
		t.Errorf("%q, želim %q", got, zeli)
	}
	if got := napomenaPreljeva(stupci[1:2]); got != nil {
		t.Errorf("bez preljeva piše %q", got)
	}
}

// Dok letva nije ugrađena, kota nule joj je 0, a vodostaj i pragovi su kota vode
// u cm. To piše ispod tablice jednom, a i peteroznamenkast broj stane u stupac.
func TestPrivremenaNula(t *testing.T) {
	r := mjesecP(t)
	tab := tablicaP(r, func(int, int) jutroDana { return jutroDana{Ima: true, Cm: 12850} })
	nula, prag := 0.0, 13050
	for i := range tab.Stupci {
		tab.Stupci[i].Letva.KotaNM = i > 0
	}
	letva := &tab.Stupci[0].Letva
	letva.Name, letva.ZeroDatum, letva.ZeroDatumSystem, letva.KotaNM = "Jezero", &nula, "TRST", true
	letva.Prep = models.Threshold{Cm: &prag}
	n := napomeneNule(tab.Stupci)
	if len(n) != 2 || n[0] != "Kota nule je privremeno 0 m n. J. m., pa je vodostaj kota vode u cm: Jezero." || strings.Contains(n[1], "Jezero") {
		t.Errorf("napomene %q", n)
	}
	l := knjigaJutara(tab, ZaglavljeIzvoza{}).Listovi[0]
	if c := celijeRetka(t, l, "Kota nule (m, Trst)")[1]; !c.JeBroj || c.Broj != 0 {
		t.Errorf("kota nule %+v", c)
	}
	if c := celijeRetka(t, l, "P.S.")[1]; c.Broj != 13050 {
		t.Errorf("prag %+v", c)
	}
	if najuzaLetva < sirinaRijeci("12850")+1 {
		t.Error("peteroznamenkast vodostaj ne stane u najuži stupac")
	}
	if n := napomeneNule(tab.Stupci[:0]); n != nil {
		t.Errorf("bez letava %q", n)
	}
}

// Preljev s dionice piše ispod tablice područja, samo za letvu koja u njoj ima
// stupac; tablica rijeka ga ne navodi.
func TestJutarnjiXLSXPreljev(t *testing.T) {
	o := novaOkolinaJutara(t)
	var druga string
	if err := o.baza.QueryRow(`SELECT id FROM stations WHERE code = 'p-luka'`).Scan(&druga); err != nil {
		t.Fatal(err)
	}
	dijelovi, err := json.Marshal([]models.SectionPart{
		{Seq: 1, StationIDs: []string{o.brod.ID.String()}, Objects: []models.PartObject{{Name: "preljev: 101,50 m n.J.m. Qmax = 1,11 m3/s"}}},
		{Seq: 2, StationIDs: []string{druga}, Objects: []models.PartObject{{Name: "preljev: 102,50 m n.J.m."}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`UPDATE sections SET parts = ? WHERE code = 'P.1.1'`, string(dijelovi)); err != nil {
		t.Fatal(err)
	}
	for _, tablica := range []string{tablicaMjerodavne, tablicaMali} {
		if x := xlsxTekst(t, o.trazi("1", tablica, razdoblje30Dana).Body.Bytes()); !strings.Contains(x, "Preljev: Primjerski Brod 101,50 m n. J. m.<") || strings.Contains(x, "102,50") {
			t.Errorf("%s: preljev nije naveden kako treba", tablica)
		}
	}
	if x := xlsxTekst(t, o.trazi("P", tablicaRijeke, razdoblje30Dana).Body.Bytes()); strings.Contains(x, "Preljev") {
		t.Error("tablica rijeka navodi preljev")
	}
}

// Ručno upisana kota ulazi u tablicu samo letvi kojoj je vodostaj kota; drugoj je
// isti broj pogreška u upisu.
func TestRucnaKotaUlazi(t *testing.T) {
	nula, prava := 0.0, 101.5
	dani := daniOdDo(danP(2, 1), danP(2, 3))
	procjena := ocitanjeP(uDanu(dani[1], 7, 0), 12900, models.ReadingSourceManual)
	procjena.VrstaBiljeske = models.BiljeskaProcjena
	iz := izvoriJutra{ocitanja: popisOcitanja(ocitanjeP(uDanu(dani[0], 14, 0), 12850, models.ReadingSourceManual), procjena,
		ocitanjeP(uDanu(dani[2], 7, 0), 45000, models.ReadingSourceManual))}
	for ime, x := range map[string]struct {
		st models.Station
		cm float64
	}{
		"privremena nula": {models.Station{ZeroDatum: &nula, ZeroDatumSystem: "TRST"}, 12850},
		"oznaka kote":     {models.Station{KotaNM: true}, 12850},
		"obična letva":    {models.Station{ZeroDatum: &prava, ZeroDatumSystem: "TRST"}, 0},
	} {
		x.st.ID, x.st.Code = uuid.New(), "p-jezero"
		jutra, _ := iz.jutraLetve(context.Background(), x.st, dani)
		if jutra[0].Cm != x.cm || jutra[0].Ima != (x.cm > 0) || jutra[1].Ima || jutra[2].Ima {
			t.Errorf("%s: %+v", ime, jutra)
		}
	}
}
