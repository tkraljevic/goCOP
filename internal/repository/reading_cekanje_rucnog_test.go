package repository

import (
	"bytes"
	"context"
	"errors"
	"log"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// okolinaCekanja su dvije letve s uključenim preuzimanjem (izmišljeni
// brojevi): jezero s ispravkom −30, bara bez ispravka.
type okolinaCekanja struct {
	t            *testing.T
	ctx          context.Context
	readings     *ReadingRepository
	sp           *JavniSpremiste
	jezero, bara *models.Station
}

func novaOkolinaCekanja(t *testing.T) (*okolinaCekanja, func()) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ceka.db"))
	if err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	readings := NewReadingRepository(baza, rec)
	o := &okolinaCekanja{t: t, ctx: context.Background(), readings: readings, sp: NewJavniSpremiste(baza, readings)}
	url := "https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID="
	o.jezero = &models.Station{ID: uuid.New(), Code: "jezero", Name: "Jezero", JavniURL: url + "1", JavniUvoz: true}
	o.bara = &models.Station{ID: uuid.New(), Code: "bara", Name: "Bara", JavniURL: url + "2", JavniUvoz: true}
	for _, st := range []*models.Station{o.jezero, o.bara} {
		if err := NewStationRepository(baza, rec).CreateStation(o.ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	return o, func() { baza.Close() }
}

// preuzeto upisuje preuzeta očitanja letve u zadanim satima: upisano 270,
// a uređaj 300 kad je pomak −30.
func (o *okolinaCekanja) preuzeto(st *models.Station, pomak int, sati ...time.Time) {
	o.t.Helper()
	var preuzeta []models.Reading
	for _, kad := range sati {
		upisano, sirovo := 270, 270-pomak
		r := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad, LevelCm: &upisano,
			Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"}
		if pomak != 0 {
			r.SirovoCm = &sirovo
		}
		preuzeta = append(preuzeta, r)
	}
	if _, err := o.sp.Upisi(o.ctx, preuzeta); err != nil {
		o.t.Fatal(err)
	}
}

// rucno upisuje ručno očitanje letve.
func (o *okolinaCekanja) rucno(st *models.Station, kad time.Time, cm int) {
	o.t.Helper()
	o.rucnoS(st, kad, cm, "", "")
}

// rucnoS upisuje ručno očitanje letve sa zadanom kvalitetom i vrstom
// bilješke.
func (o *okolinaCekanja) rucnoS(st *models.Station, kad time.Time, cm int, kvaliteta, vrsta string) {
	o.t.Helper()
	if err := o.readings.Create(o.ctx, &models.Reading{StationID: st.ID.String(), MeasuredAt: kad, LevelCm: &cm,
		Source: models.ReadingSourceManual, Quality: kvaliteta, VrstaBiljeske: vrsta}); err != nil {
		o.t.Fatal(err)
	}
}

// dokaz bilježi uspješno preuzimanje u rupi: izvor nije dao ništa novije
// od zadnje.
func (o *okolinaCekanja) dokaz(st *models.Station, kad, zadnje time.Time) {
	o.t.Helper()
	if err := o.sp.ZabiljeziPreuzimanje(o.ctx, st.ID.String(), models.Preuzimanje{Kad: kad, Zadnje: zadnje}); err != nil {
		o.t.Fatal(err)
	}
}

// ceka provjerava čekanje letve po šifri i u popisu svih letvi.
func (o *okolinaCekanja) ceka(opis string, sada time.Time, want map[string]models.CekanjeRucnog) {
	o.t.Helper()
	g, err := o.readings.CekanjaRucnog(o.ctx, sada)
	if err != nil || !maps.EqualFunc(g, want, jednakoCekanje) {
		o.t.Errorf("%s: čekanja %v (%v), želim %v", opis, g, err, want)
	}
	poPostaji, err := o.readings.CekanjaRucnogPoPostaji(o.ctx, sada)
	for _, st := range []*models.Station{o.jezero, o.bara} {
		c, err := o.readings.CekanjeRucnog(o.ctx, st.Code, sada)
		if err != nil || !jednakoCekanje(c, want[st.Code]) {
			o.t.Errorf("%s: %s čeka %+v (%v), želim %+v", opis, st.Code, c, err, want[st.Code])
		}
		if c, ima := poPostaji[st.ID.String()]; ima != c.Ceka() || !jednakoCekanje(c, want[st.Code]) {
			o.t.Errorf("%s: po postaji %s čeka %+v, želim %+v", opis, st.Code, c, want[st.Code])
		}
	}
	if err != nil || len(poPostaji) != len(want) {
		o.t.Errorf("%s: po postaji %v (%v)", opis, poPostaji, err)
	}
}

func jednakoCekanje(a, b models.CekanjeRucnog) bool { return a.Od.Equal(b.Od) && a.Stanje == b.Stanje }

// Poslije ispada: ručno očitanje, pa preuzeta očitanja svaki sat s dvije
// rupe dulje od šest sati, a dokaz ima samo druga. Jezero s ispravkom čeka
// od kraja prve rupe, bara bez ispravka ne čeka. Čekanje traje dok
// poslije ručnog nema preuzetog očitanja, a tek s njim završi, ili dok
// zadnje ručno ne postane starije od deset dana. Letva koje nema ne čeka.
func TestCekanjeNakonIspada(t *testing.T) {
	o, kraj := novaOkolinaCekanja(t)
	defer kraj()
	pocetak := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	rok := models.RokCekanjaRucnogDana * 24
	var sati []time.Time
	for h := 0; h <= rok; h++ {
		if (h > 20 && h < 30) || (h > 35 && h < 45) {
			continue
		}
		sati = append(sati, sat(h))
	}
	o.preuzeto(o.jezero, -30, sati...)
	o.preuzeto(o.bara, 0, sati...)
	o.rucno(o.jezero, sat(10), 270)
	o.rucno(o.bara, sat(10), 270)
	o.ceka("bez dokaza", sat(50), map[string]models.CekanjeRucnog{})
	o.dokaz(o.jezero, sat(43), sat(35))
	o.dokaz(o.bara, sat(43), sat(35))
	nakon := models.CekanjeRucnog{Od: sat(30), Stanje: models.NakonIspada}
	o.ceka("dokaz za drugu rupu", sat(50), map[string]models.CekanjeRucnog{"jezero": nakon})
	o.ceka("sat prije roka", sat(rok+9), map[string]models.CekanjeRucnog{"jezero": nakon})
	o.ceka("ručno starije od roka", sat(rok+10), map[string]models.CekanjeRucnog{})
	if c, err := o.readings.CekanjeRucnog(o.ctx, "nema-je", sat(50)); err != nil || c.Ceka() {
		t.Errorf("letva koje nema: %+v (%v)", c, err)
	}
	o.rucno(o.jezero, sat(rok).Add(20*time.Minute), 270)
	o.ceka("ručno bez preuzetog iza sebe", sat(rok+1), map[string]models.CekanjeRucnog{"jezero": nakon})
	o.preuzeto(o.jezero, -30, sat(rok+1))
	o.ceka("preuzeto poslije ručnog", sat(rok+1), map[string]models.CekanjeRucnog{})
}

// Razlika prema uređaju (izmišljeni brojevi, bara bez ispravka, uređaj
// 270): ručno 20 cm dalje čeka drugo ručno od sebe; ručno 200 cm dalje
// čeka od sebe, a iduće takvo od prvog u nizu; nova manja razlika iza niza
// čeka od prvog u nizu; ručno koje se slaže s uređajem čekanje završi.
// Nova razlika ne čeka kad je ručno starije od deset dana, a razlika veća
// od 150 cm čeka i tada.
func TestCekanjeRazlike(t *testing.T) {
	o, kraj := novaOkolinaCekanja(t)
	defer kraj()
	pocetak := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	var sati []time.Time
	for h := 0; h <= 200; h++ {
		sati = append(sati, sat(h))
	}
	o.preuzeto(o.bara, 0, sati...)
	o.rucno(o.bara, sat(24), 290)
	o.ceka("nova razlika", sat(30), map[string]models.CekanjeRucnog{"bara": {Od: sat(24), Stanje: models.CekaDrugoRucno}})
	rok := time.Duration(models.RokCekanjaRucnogDana) * 24 * time.Hour
	o.ceka("nova razlika starija od roka", sat(24).Add(rok), map[string]models.CekanjeRucnog{})
	o.rucno(o.bara, sat(48), 470)
	velika := models.CekanjeRucnog{Od: sat(48), Stanje: models.RazlikaVecaOd150}
	o.ceka("razlika veća od 150", sat(50), map[string]models.CekanjeRucnog{"bara": velika})
	o.ceka("razlika veća od 150 starija od roka", sat(48).Add(2*rok), map[string]models.CekanjeRucnog{"bara": velika})
	o.rucno(o.bara, sat(72), 470)
	o.ceka("dvije velike razlike", sat(80), map[string]models.CekanjeRucnog{"bara": velika})
	o.rucno(o.bara, sat(96), 290)
	o.ceka("nova razlika iza velikih", sat(100), map[string]models.CekanjeRucnog{"bara": {Od: sat(48), Stanje: models.CekaDrugoRucno}})
	o.rucno(o.bara, sat(120), 272)
	o.ceka("ručno se slaže s uređajem", sat(130), map[string]models.CekanjeRucnog{})
}

// Preračunato ručno očitanje i procjena ne završavaju čekanje i ne
// postavljaju ispravak, ni poslije ispada ni uz razliku prema uređaju, i
// kad iza njih ima preuzetih očitanja. Pouzdano ručno čekanje završi.
func TestNepouzdanoRucnoNeZavrsavaCekanje(t *testing.T) {
	o, kraj := novaOkolinaCekanja(t)
	defer kraj()
	pocetak := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	var sati []time.Time
	for h := 0; h <= 100; h++ {
		if h <= 20 || h >= 30 {
			sati = append(sati, sat(h))
		}
	}
	o.preuzeto(o.jezero, -30, sati...)
	o.preuzeto(o.bara, 0, sati...)
	o.rucno(o.jezero, sat(10), 270)
	o.dokaz(o.jezero, sat(28), sat(20))
	o.rucno(o.bara, sat(10), 290)
	cekaju := map[string]models.CekanjeRucnog{"jezero": {Od: sat(30), Stanje: models.NakonIspada},
		"bara": {Od: sat(10), Stanje: models.CekaDrugoRucno}}
	o.ceka("prije nepouzdanog ručnog", sat(40), cekaju)
	for i, nepouzdano := range []struct{ kvaliteta, vrsta string }{
		{models.QualityReconstructed, ""}, {"", models.BiljeskaProcjena}, {models.QualityUncertain, ""},
	} {
		kad := sat(50 + 10*i)
		o.rucnoS(o.jezero, kad, 270, nepouzdano.kvaliteta, nepouzdano.vrsta)
		o.rucnoS(o.bara, kad, 272, nepouzdano.kvaliteta, nepouzdano.vrsta)
		o.ceka("ručno "+nepouzdano.kvaliteta+nepouzdano.vrsta, kad.Add(2*time.Hour), cekaju)
		if s, err := o.readings.StanjeIspravka(o.ctx, o.jezero.ID.String(), kad.Add(2*time.Hour)); err != nil || !s.RucnoKad.Equal(sat(10)) {
			t.Errorf("ručno %+v postavlja ispravak: %+v (%v)", nepouzdano, s, err)
		}
	}
	o.rucno(o.jezero, sat(90), 270)
	o.rucno(o.bara, sat(90), 272)
	o.ceka("pouzdano ručno", sat(92), map[string]models.CekanjeRucnog{})
}

// Greške čitanja javljaju se, a ne pretvaraju u „ne čeka”.
func TestCekanjeGreske(t *testing.T) {
	o, kraj := novaOkolinaCekanja(t)
	defer kraj()
	sada := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	o.preuzeto(o.jezero, -30, sada.Add(-30*time.Hour), sada)
	prekinut, prekini := context.WithCancel(o.ctx)
	prekini()
	if _, err := o.readings.CekanjeRucnog(prekinut, "jezero", sada); err == nil {
		t.Error("prekinuto čitanje letve nije javilo grešku")
	}
	if _, err := o.readings.CekanjaRucnog(prekinut, sada); err == nil {
		t.Error("prekinuto čitanje letvi nije javilo grešku")
	}
	if _, err := o.readings.db.Exec(`DROP TABLE preuzimanja_letve`); err != nil {
		t.Fatal(err)
	}
	if _, err := o.readings.CekanjaRucnog(o.ctx, sada); err == nil {
		t.Error("stanje bez tablice preuzimanja nije javilo grešku")
	}
}

// Letva kojoj se stanje ne da pročitati (npr. vodostaj koji nije cijeli
// broj) ne zaustavlja ostale: popis ima čekanje ostalih letvi, a greška
// kaže koja letva nije pročitana.
func TestCekanjeJedneLetveNeZaustavljaOstale(t *testing.T) {
	o, kraj := novaOkolinaCekanja(t)
	defer kraj()
	sada := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	o.preuzeto(o.jezero, 0, sada.Add(-3*time.Hour), sada.Add(-2*time.Hour), sada.Add(-time.Hour))
	o.rucno(o.jezero, sada.Add(-2*time.Hour), 470)
	jezero, err := o.readings.CekanjeRucnog(o.ctx, "jezero", sada)
	if err != nil || !jezero.Ceka() {
		t.Fatalf("jezero ne čeka: %+v %v", jezero, err)
	}
	o.preuzeto(o.bara, 0, sada.Add(-3*time.Hour), sada.Add(-2*time.Hour), sada.Add(-time.Hour))
	o.rucno(o.bara, sada.Add(-2*time.Hour), 270)
	if _, err := o.readings.db.Exec(`UPDATE readings SET level_cm = 271.5 WHERE station_id = ? AND source = ?`,
		o.bara.ID.String(), models.ReadingSourceManual); err != nil {
		t.Fatal(err)
	}
	g, err := o.readings.CekanjaRucnog(o.ctx, sada)
	var lose models.GreskeCekanja
	if !errors.As(err, &lose) || len(lose) != 1 || lose["bara"] == nil {
		t.Fatalf("greška letve bara: %v", err)
	}
	if len(g) != 1 || !jednakoCekanje(g["jezero"], jezero) {
		t.Errorf("uz grešku letve bara čekanja %v", g)
	}
	poPostaji, err := o.readings.CekanjaRucnogPoPostaji(o.ctx, sada)
	if !errors.As(err, &lose) || lose[o.bara.ID.String()] == nil || len(poPostaji) != 1 {
		t.Errorf("po postaji %v (%v)", poPostaji, err)
	}
}

// Od kojeg se ručnog niz s uređajem ne slaže: samo račun prognoze gleda i
// ručna ispred onoga od kojega se čeka. Niz prekida ručno koje je razliku
// potvrdilo i ručno uz koje uređaj nije javljao, a nepouzdano ručno ga ni
// prekida ni produljuje. Razlika se mjeri prema ispravku koji je vrijedio
// poslije tog ručnog, i kad je ispravak u međuvremenu ukinut.
func TestRucnaZaredomNeSlazuSe(t *testing.T) {
	pocetak := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	sat := func(h float64) time.Time { return pocetak.Add(time.Duration(h * float64(time.Hour))) }
	type ocitano struct {
		h                float64
		cm               int
		kvaliteta, vrsta string
	}
	for ime, x := range map[string]struct {
		rucna     []ocitano
		ispravak  [2]int // od prvog do drugog sata uređaj je ispravljen za +30
		rupa      [2]int // sati u kojima uređaj šuti
		od, prvo  float64
		stanje    models.StanjeCekanja
		bezRanije bool
	}{
		"samo zadnje":            {rucna: []ocitano{{h: 10, cm: 271}, {h: 20, cm: 300}}, od: 20, prvo: 20, stanje: models.CekaDrugoRucno, bezRanije: true},
		"jedino":                 {rucna: []ocitano{{h: 20, cm: 300}}, od: 20, prvo: 20, stanje: models.CekaDrugoRucno, bezRanije: true},
		"tri zaredom":            {rucna: []ocitano{{h: 5, cm: 290}, {h: 10, cm: 271}, {h: 20, cm: 300}, {h: 23, cm: 320}, {h: 26, cm: 340}}, od: 26, prvo: 20, stanje: models.CekaDrugoRucno},
		"potvrda prekida":        {rucna: []ocitano{{h: 10, cm: 271}, {h: 20, cm: 300}, {h: 23, cm: 302}, {h: 26, cm: 330}}, ispravak: [2]int{24, 30}, od: 26, prvo: 26, stanje: models.CekaDrugoRucno, bezRanije: true},
		"uređaj je šutio":        {rucna: []ocitano{{h: 17, cm: 300}, {h: 20.5, cm: 320}, {h: 26, cm: 340}}, rupa: [2]int{19, 22}, od: 26, prvo: 26, stanje: models.CekaDrugoRucno, bezRanije: true},
		"veća od 150":            {rucna: []ocitano{{h: 10, cm: 271}, {h: 17, cm: 300}, {h: 20, cm: 440}, {h: 23, cm: 460}}, od: 20, prvo: 17, stanje: models.RazlikaVecaOd150},
		"ukinut ispravak":        {rucna: []ocitano{{h: 10, cm: 271}, {h: 17, cm: 270}, {h: 20, cm: 440}, {h: 23, cm: 460}}, ispravak: [2]int{5, 24}, od: 20, prvo: 20, stanje: models.RazlikaVecaOd150, bezRanije: true},
		"nepouzdano usred niza":  {rucna: []ocitano{{h: 10, cm: 271}, {h: 17, cm: 300}, {h: 20, cm: 271, vrsta: models.BiljeskaNepouzdano}, {h: 23, cm: 320}, {h: 26, cm: 340}}, od: 26, prvo: 17, stanje: models.CekaDrugoRucno},
		"nepouzdano ispred niza": {rucna: []ocitano{{h: 10, cm: 271}, {h: 14, cm: 330, kvaliteta: models.QualityUncertain}, {h: 17, cm: 300}, {h: 20, cm: 320}}, od: 20, prvo: 17, stanje: models.CekaDrugoRucno},
		"velika među manjima":    {rucna: []ocitano{{h: 10, cm: 271}, {h: 17, cm: 300}, {h: 20, cm: 440}, {h: 23, cm: 320}, {h: 26, cm: 340}}, od: 26, prvo: 17, stanje: models.CekaDrugoRucno},
	} {
		t.Run(ime, func(t *testing.T) {
			o, kraj := novaOkolinaCekanja(t)
			defer kraj()
			for h := range 30 {
				pomak := 0
				if h >= x.ispravak[0] && h < x.ispravak[1] {
					pomak = 30
				}
				if x.rupa == [2]int{} || h < x.rupa[0] || h > x.rupa[1] {
					o.preuzeto(o.bara, pomak, sat(float64(h)))
				}
			}
			for _, r := range x.rucna {
				o.rucnoS(o.bara, sat(r.h), r.cm, r.kvaliteta, r.vrsta)
			}
			c, err := o.readings.CekanjeRucnogZaPrognozu(o.ctx, o.bara.Code, sat(30))
			if err != nil || !c.Od.Equal(sat(x.od)) || c.Stanje != x.stanje || !c.PrvoRucno().Equal(sat(x.prvo)) || c.NeSlazuSeOd.IsZero() != x.bezRanije {
				t.Errorf("%+v (%v)", c, err)
			}
			if b, err := o.readings.CekanjeRucnog(o.ctx, o.bara.Code, sat(30)); err != nil || !b.Od.Equal(c.Od) || b.Stanje != c.Stanje || !b.NeSlazuSeOd.IsZero() {
				t.Errorf("čekanje bez niza ispred: %+v (%v)", b, err)
			}
			ctx, otkazi := context.WithCancel(o.ctx)
			otkazi()
			if _, err := o.readings.neSlazuSeOd(ctx, o.bara.ID.String(), sat(x.od)); !errors.Is(err, context.Canceled) {
				t.Errorf("prekinuto čitanje: %v", err)
			}
		})
	}
}

// Preuzeto očitanje kojem je vodostaj promijenio čovjek ne kaže koji je
// ispravak vrijedio: gleda se iduće. Ručno u 23 h razliku je potvrdilo, pa
// niz počinje tek ručnim od kojega se čeka, i kad je čovjek poslije njega
// promijenio prvo preuzeto očitanje. Brojevi su izmišljeni.
func TestRucnaZaredomPromijenjenoPreuzeto(t *testing.T) {
	pocetak := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	o, kraj := novaOkolinaCekanja(t)
	defer kraj()
	for h := range 30 {
		pomak := 0
		if h >= 24 {
			pomak = 30
		}
		o.preuzeto(o.bara, pomak, sat(h))
	}
	for h, cm := range map[int]int{10: 271, 20: 300, 23: 302, 26: 330} {
		o.rucno(o.bara, sat(h), cm)
	}
	svi, err := o.readings.List(o.ctx, ReadingFilter{StationID: o.bara.ID.String(), From: sat(24), To: sat(24)})
	if err != nil || len(svi) != 1 {
		t.Fatalf("preuzeto u 24 h: %d (%v)", len(svi), err)
	}
	promijenjeno := 400
	svi[0].LevelCm = &promijenjeno
	if err := o.readings.Update(o.ctx, &svi[0]); err != nil {
		t.Fatal(err)
	}
	c, err := o.readings.CekanjeRucnogZaPrognozu(o.ctx, o.bara.Code, sat(30))
	if err != nil || !c.Od.Equal(sat(26)) || !c.NeSlazuSeOd.IsZero() {
		t.Errorf("%+v (%v), želim čekanje od 26 h bez ranijih ručnih", c, err)
	}
}

// Ručno iz označenog kvara ne ulazi u niz koji se s uređajem ne slaže, ni
// ono uz koje je najbliža vrijednost uređaja iz kvara: preskače se, a niz se
// traži dalje. Bez oznake ulazi kao i svako drugo. Uređaj javlja 270 cm, a od
// 14 do 20 h 700. Brojevi su izmišljeni.
func TestRucnaZaredomPreskociKvar(t *testing.T) {
	pocetak := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	sat := func(h float64) time.Time { return pocetak.Add(time.Duration(h * float64(time.Hour))) }
	for ime, x := range map[string]struct {
		rucna    map[float64]int
		oznacen  bool
		od, prvo float64
	}{
		"iz označenog kvara":            {map[float64]int{10: 271, 17: 272, 26: 300}, true, 26, 26},
		"bez oznake":                    {map[float64]int{10: 271, 17: 272, 26: 300}, false, 17, 17},
		"uz uređaj iz kvara":            {map[float64]int{10: 271, 13.6: 272, 26: 300}, true, 26, 26},
		"kvar između dva neslaganja":    {map[float64]int{5: 271, 10: 290, 17: 272, 26: 300}, true, 26, 10},
		"neslaganje izvan kvara ostaje": {map[float64]int{10: 271, 17: 272, 23: 300, 26: 330}, true, 26, 23},
	} {
		t.Run(ime, func(t *testing.T) {
			o, kraj := novaOkolinaCekanja(t)
			defer kraj()
			for h := range 30 {
				o.preuzeto(o.bara, 0, sat(float64(h)))
			}
			if _, err := o.readings.db.Exec(`UPDATE readings SET level_cm = 700 WHERE measured_at BETWEEN ? AND ?`, sat(14), sat(20)); err != nil {
				t.Fatal(err)
			}
			for h, cm := range x.rucna {
				o.rucno(o.bara, sat(h), cm)
			}
			if x.oznacen {
				do := sat(20.5)
				k := &models.KvarUredjaja{Letva: "bara", Od: sat(14), Do: &do, Razlog: "proba", Oznacio: "Pero Perić", OznacioID: "pero"}
				if err := NewKvarUredjajaRepository(o.readings.db, o.readings.rec).Oznaci(o.ctx, k, sat(30)); err != nil {
					t.Fatal(err)
				}
			}
			c, err := o.readings.CekanjeRucnogZaPrognozu(o.ctx, "bara", sat(30))
			if err != nil || !c.Od.Equal(sat(x.od)) || !c.PrvoRucno().Equal(sat(x.prvo)) {
				t.Errorf("%+v (%v), želim čekanje od %v h i niz od %v h", c, err, x.od, x.prvo)
			}
		})
	}
}

// Niz ručnih ispred traži se samo kad letva čeka zbog razlike. Letva koja
// čeka poslije ispada, koja ne čeka ili koje nema daje račun prognoze isto
// čekanje kao i inače, a greška čitanja se javlja.
func TestCekanjeZaPrognozuBezRazlike(t *testing.T) {
	o, kraj := novaOkolinaCekanja(t)
	defer kraj()
	pocetak := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	for h := range 28 {
		if h > 12 && h < 21 {
			continue // ispad
		}
		pomak := -30
		if h == 11 {
			pomak = 0 // ispravak iza ručnog u 10 h još nije vrijedio
		}
		o.preuzeto(o.jezero, pomak, sat(h))
		o.preuzeto(o.bara, 0, sat(h))
	}
	o.rucno(o.jezero, sat(10), 270)
	o.dokaz(o.jezero, sat(20), sat(12))
	for letva, zelim := range map[string]models.CekanjeRucnog{
		"jezero":  {Od: sat(21), Stanje: models.NakonIspada},
		"bara":    {},
		"nema-je": {},
	} {
		c, err := o.readings.CekanjeRucnogZaPrognozu(o.ctx, letva, sat(28))
		if err != nil || !jednakoCekanje(c, zelim) || !c.NeSlazuSeOd.IsZero() {
			t.Errorf("%s: %+v (%v), želim %+v", letva, c, err, zelim)
		}
		if b, err := o.readings.CekanjeRucnog(o.ctx, letva, sat(28)); err != nil || !jednakoCekanje(b, c) {
			t.Errorf("%s: čekanje %+v (%v), a za prognozu %+v", letva, b, err, c)
		}
	}
	kraj()
	if _, err := o.readings.CekanjeRucnogZaPrognozu(o.ctx, "jezero", sat(28)); err == nil {
		t.Error("zatvorena baza nije javila grešku")
	}
}

// Kad se ranija ručna očitanja ne daju pročitati, letva i dalje čeka: gubi
// se samo podatak o nizu ispred, a greška ide u dnevnik. Neispravan redak
// ne smije proći kao ručno od nula centimetara. Neispravno ručno je dublje
// od dvadeset zadnjih, koja čita i stanje ispravka.
func TestCekanjeOstajeKadRanijaRucnaNeProcita(t *testing.T) {
	pocetak := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	for ime, x := range map[string]struct {
		izvor string
		h     int // sat čiji vodostaj nije cijeli broj
	}{
		"ručno":           {models.ReadingSourceManual, 3},
		"uređaj uz ručno": {models.ReadingSourceImport, 10},
	} {
		t.Run(ime, func(t *testing.T) {
			o, kraj := novaOkolinaCekanja(t)
			defer kraj()
			for h := range 30 {
				o.preuzeto(o.bara, 0, sat(h))
			}
			for h := 3; h <= 24; h++ {
				o.rucno(o.bara, sat(h), 300)
			}
			if _, err := o.readings.db.Exec(`UPDATE readings SET level_cm = 290.5 WHERE station_id = ? AND source = ? AND measured_at = ?`,
				o.bara.ID.String(), x.izvor, sat(x.h)); err != nil {
				t.Fatal(err)
			}
			var dnevnik bytes.Buffer
			prije := log.Writer()
			log.SetOutput(&dnevnik)
			defer log.SetOutput(prije)
			c, err := o.readings.CekanjeRucnogZaPrognozu(o.ctx, o.bara.Code, sat(30))
			if zelim := (models.CekanjeRucnog{Od: sat(24), Stanje: models.CekaDrugoRucno}); err != nil || !c.Od.Equal(zelim.Od) || c.Stanje != zelim.Stanje || !c.NeSlazuSeOd.IsZero() {
				t.Errorf("%+v (%v), želim %+v", c, err, zelim)
			}
			if !strings.Contains(dnevnik.String(), o.bara.Code) {
				t.Errorf("dnevnik bez greške: %q", dnevnik.String())
			}
		})
	}
}
