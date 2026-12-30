package web

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// rijekaSKvarom je izmišljena rijeka u bazi čvora: Gornja (rkm 200), Srednja
// (rkm 175) i Donja (rkm 100). Stranica čita očitanja iz baze, a sito iz iste
// baze prepoznaje kvar pravim pravilima (prognoza.Sito, plato.Procjenitelj
// bez arhive). Brojevi su izmišljeni.
type rijekaSKvarom struct {
	t        *testing.T
	baza     *sql.DB
	ocitanja *repository.ReadingRepository
	h        *PrognozeHandler
	sito     *prognoza.Sito
	postaje  map[string]models.Station
}

func novaRijekaSKvarom(t *testing.T) *rijekaSKvarom {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = baza.Close() // privremena baza testa, briše je t.TempDir
	})
	rec := ledger.New(baza, "test")
	stanice := repository.NewStationRepository(baza, rec)
	r := &rijekaSKvarom{t: t, baza: baza, ocitanja: repository.NewReadingRepository(baza, rec), postaje: map[string]models.Station{}}
	kota := 80.0
	for kod, km := range map[string]string{"gornja": "rkm 200,0", "srednja": "rkm 175,0", "donja": "rkm 100,0"} {
		st := models.Station{ID: uuid.New(), Code: kod, Name: "Letva " + kod, Watercourse: "Primjerica",
			WatercourseCode: "primjerica", Stationing: km, ZeroDatum: &kota}
		if err := stanice.CreateStation(context.Background(), &st); err != nil {
			t.Fatal(err)
		}
		r.postaje[kod] = st
	}
	r.sito = prognoza.NovoSito(baza, nil, plato.Novi(baza, nil, nil, nil))
	r.h = &PrognozeHandler{readings: service.NewReadingService(r.ocitanja, stanice, nil, nil, nil)}
	r.h.SetSito(func() SitoOcitanja { return r.sito })
	r.h.SetSitoIzvoza(func() SitoIzvoza { return r.sito })
	return r
}

func (r *rijekaSKvarom) upisi(letva string, kad time.Time, cm int, izvor string) {
	r.t.Helper()
	if err := r.ocitanja.Create(context.Background(), &models.Reading{StationID: r.postaje[letva].ID.String(),
		MeasuredAt: kad, LevelCm: &cm, Source: izvor}); err != nil {
		r.t.Fatal(err)
	}
}

// satno upisuje automatska satna očitanja letve od od do do; cm daje
// vrijednost sata.
func (r *rijekaSKvarom) satno(letva string, od, do time.Time, cm func(time.Time) int) {
	r.t.Helper()
	for kad := od; !kad.After(do); kad = kad.Add(time.Hour) {
		r.upisi(letva, kad, cm(kad), models.ReadingSourceImport)
	}
}

// uKvaru daje vrijednosti Srednje: 120 cm, a od od do do (uključivo) mjerni
// uređaj javlja 1400 cm.
func uKvaru(od, do time.Time) func(time.Time) int {
	return func(kad time.Time) int {
		if !kad.Before(od) && !kad.After(do) {
			return 1400
		}
		return 120
	}
}

func mirno(cm int) func(time.Time) int { return func(time.Time) int { return cm } }

// Srednjoj je mjerni uređaj 12 sati javljao 1400 cm umjesto 120, pa se
// vratio, a Gornja je cijelo vrijeme mirovala. Lanac ta očitanja ne uzima.
// Bez sita je srednjak dana ipak računao s njima, pa je Srednja uz miran
// satni lanac u danima iz susjeda pokazala porast od šest metara. Sa sitom
// nema dovoljno sati za srednjak, pa dani iz susjeda kreću od satnog lanca
// u satu izdanja (100 cm), a ne od očitanja u kvaru.
func TestKvarMjerilaNeUlaziUDaneIzSusjeda(t *testing.T) {
	u, _ := probaMedjuletve(t)
	izdano := time.Unix(u.izdanoH*3600, 0).UTC()
	r := novaRijekaSKvarom(t)
	u.postaje = r.postaje
	r.satno("srednja", izdano.Add(-47*time.Hour), izdano, uKvaru(izdano.Add(-14*time.Hour), izdano.Add(-3*time.Hour)))
	r.satno("gornja", izdano.Add(-47*time.Hour), izdano, mirno(60))
	ctx := context.Background()

	bezSita := &PrognozeHandler{readings: r.h.readings}
	u.srednjak = bezSita.srednjaciDana(ctx, r.postaje, izdano)
	if s := u.srednjak["srednja"]; math.Abs(s-760) > 1e-9 {
		t.Fatalf("bez sita srednjak %g, želim 760 (pola sati u kvaru)", s)
	}
	if n := prikazIzdanja(u)["srednja"]; n.Cm[120].Vrijednost < 700 || n.Cm[24].Susjedi == 0 {
		t.Errorf("bez sita peti dan %g cm (susjedi %g): proba ne pokazuje grešku", n.Cm[120].Vrijednost, n.Cm[24].Susjedi)
	}

	u.srednjak = r.h.srednjaciDana(ctx, r.postaje, izdano)
	if s, ima := u.srednjak["srednja"]; ima {
		t.Fatalf("sa sitom srednjak %g, a 12 sati mjerenja nije dovoljno", s)
	}
	n := prikazIzdanja(u)["srednja"]
	for _, h := range []int{24, 96, 120} {
		if !n.Cm[h].Ima || n.Cm[h].Vrijednost > 300 || n.Cm[h].Susjedi == 0 {
			t.Errorf("sat %d: %+v, želim dio iz susjeda od satnog lanca, bez kvara", h, n.Cm[h])
		}
	}
}

// Srednjoj mjerni uređaj od 14 sati prije izdanja do zadnjeg sata prije
// izdanja javlja 1400 cm, a u satu izdanja još ništa. Kvar se ne vraća, pa
// ga sito prepoznaje po gornjoj granici letve, kao u programu (najviši
// zabilježeni 300 cm). U „sada” je zato zadnje dobro mjerenje (120 cm,
// 15 sati prije izdanja), a dani iz susjeda kreću od satnog lanca u satu
// izdanja (100 cm).
func TestKvarMjerilaDoIzdanjaNijeSada(t *testing.T) {
	u, _ := probaMedjuletve(t)
	u.nacin = models.PrognozaKombinacija
	izdano := time.Unix(u.izdanoH*3600, 0).UTC()
	r := novaRijekaSKvarom(t)
	r.sito.SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 300 + models.IznadNajvisegCm}, true
	})
	u.postaje = r.postaje
	r.satno("srednja", izdano.Add(-47*time.Hour), izdano.Add(-time.Hour), uKvaru(izdano.Add(-14*time.Hour), izdano))
	r.satno("gornja", izdano.Add(-47*time.Hour), izdano, mirno(60))
	ctx := context.Background()

	bez, _ := probaMedjuletve(t)
	(&PrognozeHandler{readings: r.h.readings}).sadaMjerenjem(ctx, r.postaje, bez.pregled, izdano, time.Time{})
	if v := bez.pregled[1].Sada["vodostaj"]; v != 1400 {
		t.Fatalf("bez sita sada %g: proba ne pokazuje grešku", v)
	}

	r.h.sadaMjerenjem(ctx, r.postaje, u.pregled, izdano, time.Time{})
	l := u.pregled[1]
	if l.Sada["vodostaj"] != 120 || !l.SadaKad.Equal(izdano.Add(-15*time.Hour)) || l.Izracunato["vodostaj"] != 100 {
		t.Fatalf("sada %v u %s, izračunato %v: želim 120 cm 15 sati prije izdanja i lanac 100",
			l.Sada, l.SadaKad, l.Izracunato)
	}
	u.srednjak = r.h.srednjaciDana(ctx, r.postaje, izdano)
	if s, ima := u.srednjak["srednja"]; ima {
		t.Fatalf("srednjak %g, a deset sati mjerenja nije dovoljno", s)
	}
	provjeriPolazisteLanca(t, prikazIzdanja(u)["srednja"])
}

// Kvar od četiri sata ostavlja dovoljno mjerenja: srednjak se računa samo
// iz njih. Ručno očitanje usred kvara ostaje mjerenje.
func TestSrednjakDanaBezSatiKvara(t *testing.T) {
	izmisljeniSusjedi(t)
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-47*time.Hour), izdano, uKvaru(izdano.Add(-8*time.Hour), izdano.Add(-5*time.Hour)))
	r.satno("gornja", izdano.Add(-47*time.Hour), izdano, mirno(60))
	ctx := context.Background()
	if s := r.h.srednjaciDana(ctx, r.postaje, izdano); s["srednja"] != 120 {
		t.Errorf("srednjak %v, želim 120 iz dvadeset sati mjerenja", s)
	}
	od, do := izdano.Add(-10*time.Hour), izdano
	r.upisi("srednja", izdano.Add(-6*time.Hour-40*time.Minute), 118, models.ReadingSourceManual)
	rs, err := r.h.mjerenja(ctx, r.postaje["srednja"], od, do)
	if err != nil || len(rs) != 8 {
		t.Fatalf("mjerenja %d %v, želim sedam automatskih i ručno", len(rs), err)
	}
	for _, rd := range rs {
		if *rd.LevelCm == 1400 {
			t.Errorf("očitanje iz kvara u %s je mjerenje", rd.MeasuredAt)
		}
	}
}

// Srednjoj mjerni uređaj zadnjih 14 sati javlja 1400 cm umjesto 120, a
// Gornja za to vrijeme ne javlja ništa, pa kvar ne potvrđuje nijedna
// susjedna letva. Lanac takva očitanja uzima (Odluke (25. 10. 2026.)), ali
// srednjak dana ne: bez njih ostane deset sati, premalo za srednjak, pa
// dnevni dio kreće od lanca u satu izdanja.
func TestSrednjakDanaPreskaceKvarKojiLanacUzima(t *testing.T) {
	izmisljeniSusjedi(t)
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, uKvaru(izdano.Add(-13*time.Hour), izdano))
	ctx := context.Background()
	rs, err := r.h.mjerenja(ctx, r.postaje["srednja"], izdano.Add(-23*time.Hour-30*time.Minute), izdano)
	if err != nil || len(rs) != 24 {
		t.Fatalf("lanac uzima %d očitanja %v, želim svih 24", len(rs), err)
	}
	if s, ima := r.h.srednjaciDana(ctx, r.postaje, izdano)["srednja"]; ima {
		t.Errorf("srednjak %g računa i sate u kvaru", s)
	}
}

// Srednjoj mjerni uređaj zadnjih 14 sati javlja 1400 cm, a nijedna susjedna
// letva kvar ne potvrđuje, pa lanac polazi od 1400. U „sada” tada ostaje
// broj lanca uz „nije izmjereno”, i kad uređaj u kvaru kasni nekoliko sati:
// natpis ne smije reći da je broj izračunat. Bez kvara u „sada” ide
// mjerenje iz sata izdanja, a broj lanca uz oznaku izračunatog.
func TestSadaBezOcitanjaIzKvara(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	for _, kasni := range []time.Duration{0, 3 * time.Hour} {
		r := novaRijekaSKvarom(t)
		r.satno("srednja", izdano.Add(-71*time.Hour), izdano.Add(-kasni), uKvaru(izdano.Add(-13*time.Hour-kasni), izdano))
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 1400}}}
		r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
		l := letve[0]
		if l.Sada["vodostaj"] != 1400 || l.Izracunato != nil || l.BezMjerenja != BezMjerenjaKvar {
			t.Errorf("u kvaru, kasni %s: sada %v, izračunato %v, bez %q", kasni, l.Sada, l.Izracunato, l.BezMjerenja)
		}
		if g := izracunatoZa(l, izdano); g != "" {
			t.Errorf("u kvaru, kasni %s: natpis %q", kasni, g)
		}
	}
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, mirno(120))
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 125}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	l := letve[0]
	if l.Sada["vodostaj"] != 120 || l.Izracunato["vodostaj"] != 125 || !l.SadaKad.Equal(izdano) || l.BezMjerenja != "" {
		t.Errorf("bez kvara: sada %v, izračunato %v, izmjereno %s, bez %q", l.Sada, l.Izracunato, l.SadaKad, l.BezMjerenja)
	}
	if g := izracunatoZa(l, izdano); g != "izračunato za 11:00: 125 cm" {
		t.Errorf("bez kvara: natpis %q", g)
	}
	if g := izracunatoOblacic(l); !strings.Contains(g, "izračunat iz letvi uzvodno") {
		t.Errorf("bez kvara: oblačić %q", g)
	}
	// Lanac je uzeo zdravo očitanje uređaja iz sata izdanja, koje je bliže
	// punom satu od ručnog deset minuta prije. Ono ostaje i u „sada”, bez
	// natpisa: ručno ima prednost samo kad je bliže ili kad je uređaj u kvaru.
	r = novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, mirno(120))
	r.rucno(izdano.Add(-10*time.Minute), 130)
	letve = []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 120}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.Sada["vodostaj"] != 120 || !l.SadaKad.Equal(izdano) || l.Izracunato != nil || l.PolaziOdKvara != "" ||
		izracunatoZa(l, izdano) != "" {
		t.Errorf("bez kvara, ručno u istom satu: %+v", l)
	}
}

// Ručno očitanje 20 minuta prije izdanja ostaje u „sada” i kad je mjerni
// uređaj u kvaru: sito izbacuje samo automatska očitanja. Ručno se od
// uređaja razlikuje više od 150 cm, pa vrijednosti uređaja čekaju ručno.
func TestSadaRucnoUzKvar(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, uKvaru(izdano.Add(-13*time.Hour), izdano))
	cm := 130
	if err := r.ocitanja.Create(context.Background(), &models.Reading{StationID: r.postaje["srednja"].ID.String(),
		MeasuredAt: izdano.Add(-20 * time.Minute), LevelCm: &cm, Source: models.ReadingSourceManual,
		Quality: models.PouzdaneKvalitete[0], VrstaBiljeske: models.PouzdaneVrsteRucnog[0]}); err != nil {
		t.Fatal(err)
	}
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 1400}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.Sada["vodostaj"] != 130 || !l.SadaKad.Equal(izdano.Add(-20*time.Minute)) || l.BezMjerenja != "" ||
		l.PolaziOdKvara != BezMjerenjaCekaRucno {
		t.Errorf("ručno uz kvar: %+v", l)
	}
	if g := izracunatoZa(letve[0], izdano); g != "prognoza polazi od 1.400 cm, mjerni uređaj čeka ručno očitanje" {
		t.Errorf("natpis %q", g)
	}
}

// rucno upisuje pouzdano ručno očitanje Srednje
func (r *rijekaSKvarom) rucno(kad time.Time, cm int) {
	r.t.Helper()
	if err := r.ocitanja.Create(context.Background(), &models.Reading{StationID: r.postaje["srednja"].ID.String(),
		MeasuredAt: kad, LevelCm: &cm, Source: models.ReadingSourceManual,
		Quality: models.PouzdaneKvalitete[0], VrstaBiljeske: models.PouzdaneVrsteRucnog[0]}); err != nil {
		r.t.Fatal(err)
	}
}

// Mjerni uređaj Srednje je u kvaru (1400 cm), a vodočuvar je očitao letvu
// deset minuta prije izdanja (130 cm), u istom satu u kojem je uređaj javio
// kvar. Uređaj je bliže punom satu, ali je u kvaru, pa ručno ima prednost:
// u „sada” je 130 cm, a ne 1400.
func TestSadaRucnoIAutomatskoUIstomSatu(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, uKvaru(izdano.Add(-13*time.Hour), izdano))
	r.rucno(izdano.Add(-10*time.Minute), 130)
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 130}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.Sada["vodostaj"] != 130 || !l.SadaKad.Equal(izdano.Add(-10*time.Minute)) || l.BezMjerenja != "" ||
		l.PolaziOdKvara != "" {
		t.Errorf("ručno i automatsko u istom satu: %+v", l)
	}
}

// Izdanje je starije od ručne oznake kvara, mjerni uređaj kasni tri sata,
// a vodočuvar je letvu očitao dva sata prije izdanja, pa lanac polazi od
// ručnog (130 cm). Ručno očitanje nije očitanje uređaja iz kvara, i kad ga
// oznaka pokriva: natpis ne smije reći da prognoza polazi od kvara.
func TestSadaRucnoPodOznakomNijeKvar(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano.Add(-3*time.Hour), uKvaru(izdano.Add(-4*time.Hour), izdano))
	oznaka := izdano.Add(-4 * time.Hour)
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, NULL, 'plovak zapeo', 'Ana Anić', ?, ?)`, oznaka, izdano.Add(time.Hour), izdano.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r.rucno(izdano.Add(-2*time.Hour), 130)
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 130}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.Sada["vodostaj"] != 130 || l.PolaziOdKvara != "" || izracunatoZa(l, izdano) != "" {
		t.Errorf("ručno pod oznakom: %+v, natpis %q", l, izracunatoZa(l, izdano))
	}
}

// Mjerni uređaj u satu izdanja javi jedan skok od 1400 cm, koji ni lanac
// ne uzima, pa je broj lanca (125) izračunat: natpis ga tako i zove. Kad je
// broj lanca baš skok (izdanje starije od pravila), natpis kaže da prognoza
// polazi od očitanja iz kvara.
func TestSadaSkokUSatuIzdanja(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	for racun, natpis := range map[float64]string{
		125:  "izračunato za 11:00: 125 cm",
		1400: "prognoza polazi od 1.400 cm, mjerni uređaj je u kvaru",
	} {
		r := novaRijekaSKvarom(t)
		r.satno("srednja", izdano.Add(-71*time.Hour), izdano, uKvaru(izdano, izdano))
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": racun}}}
		r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
		l := letve[0]
		if l.Sada["vodostaj"] != 120 || !l.SadaKad.Equal(izdano.Add(-time.Hour)) {
			t.Errorf("lanac %v: %+v", racun, l)
		}
		if g := izracunatoZa(l, izdano); g != natpis {
			t.Errorf("lanac %v: natpis %q, želim %q", racun, g, natpis)
		}
	}
}

// Izdanje je izdano prije ručne oznake kvara, pa je lanac uzeo 1400 cm kao
// mjerenje. Oznaka sad pokriva sat izdanja, pa uz broj lanca piše da
// prognoza polazi od očitanja iz kvara.
func TestSadaIzdanjeStarijeOdOznake(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, uKvaru(izdano.Add(-time.Hour), izdano))
	oznaka := izdano.Add(-time.Hour)
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, NULL, 'plovak zapeo', 'Ana Anić', ?, ?)`, oznaka, izdano.Add(time.Hour), izdano.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 1400}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	l := letve[0]
	if l.Sada["vodostaj"] != 120 || l.PolaziOdKvara != BezMjerenjaKvar || l.BezMjerenja != "" {
		t.Errorf("izdanje starije od oznake: %+v", l)
	}
	if g := izracunatoZa(l, izdano); g != "prognoza polazi od 1.400 cm, mjerni uređaj je u kvaru" {
		t.Errorf("natpis %q", g)
	}
	if g := izracunatoOblacic(l); !strings.Contains(g, "nije izračunat ni izmjeren") {
		t.Errorf("oblačić %q", g)
	}
	opisane := make([]LetvaPrognoze, 1)
	opisiSada(opisane, letve, izdano)
	if o := opisane[0]; o.SadaIzracunatoOblacic != izracunatoOblacic(l) || o.SadaPolaziOdKvara != BezMjerenjaKvar ||
		o.SadaBezMjerenja != "" {
		t.Errorf("kartica: %+v", o)
	}
}

// Isto, a mjerni uređaj kasni tri sata: zadnje očitanje (1400 cm) je od
// tri sata prije izdanja, i od njega je lanac krenuo. Natpis i tada kaže
// da prognoza polazi od očitanja iz kvara, a ne da je broj izračunat.
func TestSadaIzdanjeStarijeOdOznakeUredjajKasni(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano.Add(-3*time.Hour), uKvaru(izdano.Add(-4*time.Hour), izdano))
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, NULL, 'plovak zapeo', 'Ana Anić', ?, ?)`, izdano.Add(-4*time.Hour), izdano.Add(time.Hour), izdano.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 1400}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	l := letve[0]
	if l.Sada["vodostaj"] != 120 || !l.SadaKad.Equal(izdano.Add(-5*time.Hour)) || l.PolaziOdKvara != BezMjerenjaKvar {
		t.Errorf("uređaj kasni: %+v", l)
	}
	if g := izracunatoZa(l, izdano); g != "prognoza polazi od 1.400 cm, mjerni uređaj je u kvaru" {
		t.Errorf("natpis %q", g)
	}
}

// Ručna oznaka kvara Srednje počela je 30 sati prije izdanja, a mjerni
// uređaj i dalje javlja svaki sat. Sito izbaci cijeli prozor od 24 h, pa u
// „sada” ostaje broj lanca, a razlog je kvar, ne „nema mjerenja”.
func TestSadaPodOznakomDuljomOdDana(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, mirno(120))
	oznaka := izdano.Add(-30 * time.Hour)
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, NULL, 'plovak zapeo', 'Ana Anić', ?, ?)`, oznaka, oznaka, oznaka); err != nil {
		t.Fatal(err)
	}
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 125}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.BezMjerenja != BezMjerenjaKvar || l.Sada["vodostaj"] != 125 || !l.SadaKad.IsZero() {
		t.Errorf("pod oznakom: %+v", l)
	}
}

// Mjerni uređaj Srednje je pod otvorenom oznakom kvara dva dana, a letva se
// očitava ručno. Kartica kaže da je očitanje ručno i od kada je uređaj u
// kvaru, i kad je ručno iz sata izdanja. Oblačić ne tvrdi da letva nije
// javila mjerenje. Bez oznake toga nema. Brojevi su izmišljeni.
func TestSadaRucnoPodOznakomKvara(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC) // 11 h po našem
	const kvar = "mjerni uređaj je u kvaru od 10. 10. u 0 h"
	for _, s := range []struct {
		ime            string
		oznaka         bool
		prije          time.Duration
		natpis, stanje string
		oblacic        string
	}{
		{"ručno dva sata prije", true, 2 * time.Hour, "ručno očitanje u 09:00", kvar, "izračunat iz susjednih letvi"},
		{"ručno jučer", true, 20 * time.Hour, "ručno očitanje 11. 10. u 15:00", kvar, "izračunat iz susjednih letvi"},
		{"ručno u satu izdanja", true, 10 * time.Minute, "ručno očitanje u 10:50", kvar, "izračunat iz susjednih letvi"},
		{"bez oznake", false, 10 * time.Minute, "", "", "još nije javila mjerenje"},
	} {
		r := novaRijekaSKvarom(t)
		r.satno("srednja", izdano.Add(-71*time.Hour), izdano, mirno(120))
		r.rucno(izdano.Add(-s.prije), 130)
		if od := time.Date(2026, 10, 9, 22, 0, 0, 0, time.UTC); s.oznaka {
			if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
				VALUES ('o1', 'srednja', ?, NULL, 'plovak zapeo', 'Ana Anić', ?, ?)`, od, od, od); err != nil {
				t.Fatal(err)
			}
		}
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 125}}}
		r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, izdano)
		opisane := make([]LetvaPrognoze, 1)
		opisiSada(opisane, letve, izdano)
		o := opisane[0]
		if o.SadaIzmjereno != s.natpis || o.SadaStanjeUredjaja != s.stanje || !strings.Contains(o.SadaIzracunatoOblacic, s.oblacic) {
			t.Errorf("%s: %q, %q, oblačić %q (%+v)", s.ime, o.SadaIzmjereno, o.SadaStanjeUredjaja, o.SadaIzracunatoOblacic, letve[0])
		}
	}
}

// Kad uređaj nije pod ručnom oznakom, a njegove vrijednosti poslije dobrog
// očitanja prognoza ne uzima, kartica kaže zašto: provjera je izbacila skok u
// zadnjem satu, ili se ručno od uređaja razlikuje toliko da vrijednosti
// uređaja čekaju novo ručno. Brojevi su izmišljeni.
func TestSadaKasnijeVrijednostiNisuUzete(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	skok := novaRijekaSKvarom(t)
	skok.satno("srednja", izdano.Add(-71*time.Hour), izdano, uKvaru(izdano, izdano))
	ceka := novaRijekaSKvarom(t)
	ceka.satno("srednja", izdano.Add(-71*time.Hour), izdano, mirno(120))
	ceka.rucno(izdano.Add(-5*time.Hour), 400)
	ceka.sito.SCekanjemRucnog(func(ctx context.Context, letva string) (models.CekanjeRucnog, error) {
		return ceka.ocitanja.CekanjeRucnog(ctx, letva, izdano)
	})
	for _, s := range []struct {
		ime   string
		r     *rijekaSKvarom
		sada  float64
		zelim string
	}{
		{"skok", skok, 120, "kasnije vrijednosti mjernog uređaja nisu uzete"},
		{"čeka ručno", ceka, 400, BezMjerenjaCekaRucno},
	} {
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": s.sada + 5}}}
		s.r.h.sadaMjerenjem(context.Background(), s.r.postaje, letve, izdano, izdano)
		if l := letve[0]; l.Sada["vodostaj"] != s.sada || l.StanjeUredjaja != s.zelim {
			t.Errorf("%s: %+v", s.ime, l)
		}
	}
}

// Ručno očitanje Srednje 30 sati prije izdanja od mjernog uređaja se
// razlikuje za 280 cm, pa njegove vrijednosti čekaju novo ručno očitanje i
// sito ih izbacuje. U „sada” ostaje broj lanca, a razlog je čekanje.
func TestSadaKadUredjajCekaRucno(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, mirno(120))
	cm := 400
	if err := r.ocitanja.Create(context.Background(), &models.Reading{StationID: r.postaje["srednja"].ID.String(),
		MeasuredAt: izdano.Add(-30 * time.Hour), LevelCm: &cm, Source: models.ReadingSourceManual,
		Quality: models.PouzdaneKvalitete[0], VrstaBiljeske: models.PouzdaneVrsteRucnog[0]}); err != nil {
		t.Fatal(err)
	}
	r.sito.SCekanjemRucnog(func(ctx context.Context, letva string) (models.CekanjeRucnog, error) {
		return r.ocitanja.CekanjeRucnog(ctx, letva, izdano)
	})
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 125}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.BezMjerenja != BezMjerenjaCekaRucno || l.Sada["vodostaj"] != 125 {
		t.Errorf("čeka ručno: %+v", l)
	}
}

// pokvarenoSito ne zna prosijati očitanja.
type pokvarenoSito struct{}

func (pokvarenoSito) Prosij(context.Context, string, time.Time, time.Time) (prognoza.Prosijano, error) {
	return prognoza.Prosijano{}, errors.New("sito se ne da pročitati")
}

// Kad se sito ne da pročitati, broj lanca ne ide kao mjerenje: razlog kaže
// da se mjerenja sad ne daju provjeriti.
func TestSadaKadSeSitoNeDaProcitati(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, mirno(120))
	r.h.SetSito(func() SitoOcitanja { return pokvarenoSito{} })
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 125}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.BezMjerenja != BezMjerenjaNeProvjereno || l.Sada["vodostaj"] != 125 {
		t.Errorf("sito se ne da pročitati: %+v", l)
	}
}

// S pravim sitom: kad se čekanje ručnog ne da pročitati, vrijednost
// uređaja ne ide kao mjerenje, a sljedeće čitanje pita sito ponovno.
func TestSadaKadSeOznakeNeDajuProcitati(t *testing.T) {
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, mirno(120))
	pokvareno := true
	r.sito.SCekanjemRucnog(func(context.Context, string) (models.CekanjeRucnog, error) {
		if pokvareno {
			return models.CekanjeRucnog{}, errors.New("stanje se ne da pročitati")
		}
		return models.CekanjeRucnog{}, nil
	})
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 125}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.BezMjerenja != BezMjerenjaNeProvjereno || l.Sada["vodostaj"] != 125 {
		t.Errorf("oznake se ne daju pročitati: %+v", l)
	}
	pokvareno = false
	letve = []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 125}}}
	r.h.sadaMjerenjem(context.Background(), r.postaje, letve, izdano, time.Time{})
	if l := letve[0]; l.BezMjerenja != "" || l.Sada["vodostaj"] != 120 {
		t.Errorf("greška je zapamćena: %+v", l)
	}
}

// sitoOd pamti od kada je sito zadnji put gledalo očitanja.
type sitoOd struct {
	SitoOcitanja
	od time.Time
}

func (s *sitoOd) Prosij(ctx context.Context, letva string, od, do time.Time) (prognoza.Prosijano, error) {
	s.od = od
	return s.SitoOcitanja.Prosij(ctx, letva, od, do)
}

// Sito za srednjak dana gleda bar plato.NajkraceTrajanje prije prvog sata
// srednjaka. Kvar koji je počeo ranije prepoznavač tada vidi kao dovoljno
// dug niz iste vrijednosti na početku prozora i potraži mu početak u
// starijim očitanjima. Kraći komad kvara na početku prozora ne bi
// prepoznao, pa bi ti sati ušli u srednjak.
func TestSitoSrednjakaSezePrijeNajkracegKvara(t *testing.T) {
	izmisljeniSusjedi(t)
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-23*time.Hour), izdano, mirno(120))
	s := &sitoOd{SitoOcitanja: r.sito}
	r.h.SetSito(func() SitoOcitanja { return s })
	r.h.srednjaciDana(context.Background(), r.postaje, izdano)
	prvi := izdano.Add(-23*time.Hour - 30*time.Minute)
	if s.od.IsZero() || s.od.After(prvi.Add(-plato.NajkraceTrajanje)) {
		t.Errorf("sito gleda od %s, a prvi sat srednjaka je %s", s.od, prvi)
	}
}

// sitoSGreskom je sito koje se ne da pročitati.
type sitoSGreskom struct{}

func (sitoSGreskom) Prosij(context.Context, string, time.Time, time.Time) (prognoza.Prosijano, error) {
	return prognoza.Prosijano{}, errors.New("baza je zauzeta")
}

// Bez sita stranica uzima sva očitanja; kad se sito ne da pročitati, letva
// ostaje bez vrijednosti.
func TestMjerenjaBezSitaISGreskom(t *testing.T) {
	izmisljeniSusjedi(t)
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-23*time.Hour), izdano, mirno(120))
	ctx := context.Background()
	r.h.SetSito(func() SitoOcitanja { return nil })
	if rs, err := r.h.mjerenja(ctx, r.postaje["srednja"], izdano.Add(-5*time.Hour), izdano); err != nil || len(rs) != 6 {
		t.Errorf("bez sita %d %v", len(rs), err)
	}
	r.h.SetSito(func() SitoOcitanja { return sitoSGreskom{} })
	if s := r.h.srednjaciDana(ctx, r.postaje, izdano); len(s) != 0 {
		t.Errorf("sito s greškom: srednjaci %v", s)
	}
	s := &Server{}
	s.SetSitoPrognoze(sitoSGreskom{})
	if s.trenutnoSito() == nil {
		t.Error("poslužitelj nije zapamtio sito")
	}
	s.SetSitoIzvoza(r.sito)
	if s.sitoIzvoza != r.sito {
		t.Error("poslužitelj nije zapamtio sito izvoza")
	}
}

// Uzdužni profil: Srednjoj je mjerni uređaj od ponoći do 8 h javljao 1400 cm.
// Jutarnja točka ne smije biti to očitanje, a ni mjerilo crteža ga ne smije
// vidjeti. Letva bez drugog očitanja jutra nema; kad je čovjek očita u 7:20,
// jutro je njegovo očitanje.
func TestKvarMjerilaNijeJutroProfila(t *testing.T) {
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	sada := dan.Add(11*time.Hour + 30*time.Minute)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-40*time.Hour), dan.Add(11*time.Hour), uKvaru(dan, dan.Add(8*time.Hour)))
	r.satno("gornja", dan.Add(-40*time.Hour), dan.Add(11*time.Hour), mirno(60))
	ctx := context.Background()
	letve := []string{"gornja", "srednja"}

	bezSita := &PrognozeHandler{readings: r.h.readings}
	if j := bezSita.jutarnje(ctx, r.postaje, letve, sada); j.Cm["srednja"] != 1400 {
		t.Fatalf("bez sita jutro %v: proba ne pokazuje grešku", j.Cm)
	}
	j := r.h.jutarnje(ctx, r.postaje, letve, sada)
	if cm, ima := j.Cm["srednja"]; ima || !j.Dan.Equal(dan) || j.Cm["gornja"] != 60 {
		t.Errorf("jutro %v (dan %s), srednja %g: letva u kvaru čeka očitanje", j.Cm, j.Dan, cm)
	}
	pregled := []PregledLetve{{Letva: "gornja"}, {Letva: "srednja"}}
	izdano := dan.Add(11 * time.Hour)
	if m := bezSita.mjerenoUnatrag(ctx, r.postaje, pregled, izdano)["srednja"]; m[-4] != 1400 {
		t.Fatalf("bez sita mjerilo %v: proba ne pokazuje grešku", m)
	}
	m := r.h.mjerenoUnatrag(ctx, r.postaje, pregled, izdano)["srednja"]
	if _, ima := m[-4]; ima || m[-1] != 120 || m[-20] != 120 {
		t.Errorf("mjerilo crteža vidi kvar: %v", m)
	}

	r.upisi("srednja", dan.Add(7*time.Hour+20*time.Minute), 118, models.ReadingSourceManual)
	j = r.h.jutarnje(ctx, r.postaje, letve, sada)
	if j.Cm["srednja"] != 118 || !j.Kad["srednja"].Equal(dan.Add(7*time.Hour+20*time.Minute)) {
		t.Errorf("jutro %v u %s, želim ručno očitanje 118 cm u 7:20", j.Cm, j.Kad["srednja"])
	}
}

// brojiloSita broji koliko je puta sito pitano.
type brojiloSita struct {
	SitoOcitanja
	pitano int
}

func (b *brojiloSita) Prosij(ctx context.Context, letva string, od, do time.Time) (prognoza.Prosijano, error) {
	b.pitano++
	return b.SitoOcitanja.Prosij(ctx, letva, od, do)
}

// Jutro, srednjak dana i mjerilo crteža pitaju sito za istu letvu; odgovor
// se pamti, pa ga jedno otvaranje stranice traži jednom. Očitanje koje je
// stiglo poslije traži novi odgovor: kvar koji je upravo stigao ne smije
// proći kao mjerenje zato što ga zapamćeni odgovor nije vidio.
func TestSitoSePamtiDoNovogOcitanja(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(11 * time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-70*time.Hour), izdano, mirno(120))
	r.satno("gornja", dan.Add(-70*time.Hour), dan.Add(13*time.Hour), mirno(60))
	b := &brojiloSita{SitoOcitanja: r.sito}
	r.h.SetSito(func() SitoOcitanja { return b })
	ctx := context.Background()
	samoSrednja := map[string]models.Station{"srednja": r.postaje["srednja"]}
	otvori := func(sada time.Time) Jutro {
		t.Helper()
		j := r.h.jutarnje(ctx, samoSrednja, []string{"srednja"}, sada)
		if s := r.h.srednjaciDana(ctx, samoSrednja, izdano); s["srednja"] != 120 {
			t.Errorf("srednjak %v, želim 120", s)
		}
		if m := r.h.mjerenoUnatrag(ctx, samoSrednja, []PregledLetve{{Letva: "srednja"}}, izdano)["srednja"]; m[-47] != 120 {
			t.Errorf("mjerilo crteža %v", m)
		}
		return j
	}
	if j := otvori(izdano.Add(30 * time.Minute)); b.pitano != 1 || j.Cm["srednja"] != 120 {
		t.Fatalf("sito pitano %d puta (jutro %v), želim jednom za cijelu stranicu", b.pitano, j.Cm)
	}
	if otvori(izdano.Add(40 * time.Minute)); b.pitano != 1 {
		t.Errorf("drugo otvaranje pita sito ponovno: %d", b.pitano)
	}

	// u 12 h stiže očitanje 1400 cm: skok koji još nitko nije potvrdio
	r.upisi("srednja", dan.Add(12*time.Hour), 1400, models.ReadingSourceImport)
	rs, err := r.h.mjerenja(ctx, r.postaje["srednja"], dan.Add(9*time.Hour), dan.Add(12*time.Hour))
	if err != nil || b.pitano != 2 {
		t.Fatalf("novo očitanje nije tražilo sito: pitano %d, %v", b.pitano, err)
	}
	for _, rd := range rs {
		if *rd.LevelCm == 1400 {
			t.Errorf("očitanje u %s prošlo je kao mjerenje", rd.MeasuredAt)
		}
	}
	if len(rs) != 3 {
		t.Errorf("mjerenja %d, želim tri (9, 10 i 11 h)", len(rs))
	}
}

// Nalaz pregleda #1120: uređaj 24 sata javlja 300 cm, a u jednom satu
// stoji i ručna procjena od 540 cm, upisana poslije uređaja. Procjena nije
// mjerenje: ne ulazi u srednjak dana ni u mjerenja, ni bez sita. Ručno
// preračunato ne ulazi ni bez vodostaja, a pouzdano ručno i uvezena
// rekonstrukcija ostaju. Brojevi su izmišljeni.
func TestRucnaProcjenaNijeMjerenje(t *testing.T) {
	izmisljeniSusjedi(t)
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-23*time.Hour), izdano, mirno(300))
	r.satno("gornja", izdano.Add(-23*time.Hour), izdano, mirno(60))
	ctx := context.Background()
	upisi := func(kad time.Time, cm *int, kvaliteta, vrsta string) {
		t.Helper()
		if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: kad,
			LevelCm: cm, Quality: kvaliteta, VrstaBiljeske: vrsta, Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	procjena, pouzdano := 540, 302
	temp := 6.0
	upisi(izdano.Add(-6*time.Hour), &procjena, "", models.BiljeskaProcjena)
	upisi(izdano.Add(-3*time.Hour), &pouzdano, models.QualityMeasured, "")
	if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: izdano.Add(-2 * time.Hour),
		TempC: &temp, Quality: models.QualityReconstructed, Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}
	uvezeno := 300
	if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: izdano.Add(-90 * time.Minute),
		LevelCm: &uvezeno, Quality: models.QualityReconstructed, Source: models.ReadingSourceImport}); err != nil {
		t.Fatal(err)
	}
	if s := r.h.srednjaciDana(ctx, r.postaje, izdano); math.Abs(s["srednja"]-300) > 0.5 {
		t.Errorf("srednjak %v, želim 300 bez procjene", s["srednja"])
	}
	for _, sito := range []bool{true, false} {
		if !sito {
			r.h.SetSito(func() SitoOcitanja { return nil })
		}
		rs, err := r.h.mjerenja(ctx, r.postaje["srednja"], izdano.Add(-7*time.Hour), izdano)
		if err != nil || len(rs) != 10 {
			t.Errorf("sito %v: mjerenja %d (%v), želim osam sati uređaja, pouzdano ručno i uvezenu rekonstrukciju", sito, len(rs), err)
		}
		for _, rd := range rs {
			if rd.LevelCm == nil || *rd.LevelCm == procjena {
				t.Errorf("sito %v: u mjerenjima je %+v", sito, rd)
			}
		}
	}
}

// Poslužitelj sito izvoza predaje ruti izvoza izdanja: bez toga bi izvoz
// ostao bez sita koje čeka učenje letve, a svi drugi testovi bi prolazili.
func TestRutaIzvozaDobivaSitoIzvoza(t *testing.T) {
	_, baza := cvorIBazaZaWeb(t, "ured-test")
	rec := ledger.New(baza, "ured-test")
	korisnici := repository.NewUserRepository(baza, rec)
	auth := service.NewAuthService(korisnici, repository.NewSessionRepository(baza))
	s, err := NewServer("", auth, service.NewUserService(korisnici, auth, service.NewSSEBroker()), nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, SupportContact{}, nil, nil, nil, rec, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := novaRijekaSKvarom(t)
	if s.prognozeH.sitoIzvoza() != nil {
		t.Fatal("ruta izvoza ima sito prije nego što ga je poslužitelj dobio")
	}
	s.SetSitoIzvoza(r.sito)
	if s.prognozeH.sitoIzvoza() != r.sito {
		t.Error("ruta izvoza nije dobila sito izvoza")
	}
}

// Ručno se razdvaja kao u lancu (nalaz pregleda #1120): uz procjenu
// izmjereni protok ostaje, bez vodostaja, a protok iz naše krivulje ne;
// preračunato ručno ne ostaje nigdje, a automatsko i pouzdano ručno
// ostaju kakva jesu. Brojevi su izmišljeni.
func TestRucnoZaRacunKaoLanac(t *testing.T) {
	cm, q := 300, 75.0
	rucno := func(kvaliteta, vrsta, metoda, biljeska string) models.Reading {
		return models.Reading{Source: models.ReadingSourceManual, LevelCm: &cm, FlowM3s: &q, Quality: kvaliteta,
			VrstaBiljeske: vrsta, FlowMethod: metoda, FlowNote: biljeska}
	}
	ostaju, samoProtok := rucnoZaRacun([]models.Reading{
		{Source: models.ReadingSourceImport, LevelCm: &cm, Quality: models.QualityUncertain},
		rucno("", "", "", ""),
		rucno("", models.BiljeskaProcjena, models.FlowMethodADCP, ""),
		rucno("", models.BiljeskaIznad, models.FlowMethodKrivulja, models.BiljeskaNaseKrivulje),
		rucno(models.QualityReconstructed, "", models.FlowMethodADCP, ""),
	})
	if len(ostaju) != 2 || ostaju[0].Source != models.ReadingSourceImport || ostaju[1].VrstaBiljeske != "" {
		t.Errorf("ostaju %+v; želim automatsko i pouzdano ručno", ostaju)
	}
	if len(samoProtok) != 1 || samoProtok[0].LevelCm != nil || samoProtok[0].FlowMethod != models.FlowMethodADCP {
		t.Errorf("samo protok %+v; želim izmjereni protok uz procjenu, bez vodostaja", samoProtok)
	}
}
