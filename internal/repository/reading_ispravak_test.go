package repository

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Letve i vodostaji u ovom testu su izmišljeni.

// Ispravak telemetrije kroz bazu: preuzeto očitanje nosi sirovu vrijednost,
// usklađivanje mijenja samo preuzeta očitanja i ostavlja verziju, a stanje
// letve kaže ispravak zadnjeg preuzetog očitanja i zadnje ručno uz vrijednost
// uređaja.
func TestIspravakTelemetrijeUBazi(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ispravak.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	stations := NewStationRepository(baza, rec)
	readings := NewReadingRepository(baza, rec)
	sp := NewJavniSpremiste(baza, readings)
	ctx := context.Background()
	jezero := &models.Station{ID: uuid.New(), Code: "jezero", Name: "Jezero", JavniURL: "https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID=1", JavniUvoz: true}
	bez := &models.Station{ID: uuid.New(), Code: "bez-preuzimanja", Name: "Bez preuzimanja"}
	for _, st := range []*models.Station{jezero, bez} {
		if err := stations.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	sada := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return sada.Add(time.Duration(h) * time.Hour) }
	p := func(v int) *int { return &v }
	preuzeto := func(h, cm int, sirovo *int) models.Reading {
		return models.Reading{ID: uuid.New(), StationID: jezero.ID.String(), MeasuredAt: sat(h), LevelCm: p(cm), SirovoCm: sirovo,
			Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"}
	}
	staro, prije, poslije := preuzeto(-30*24, 335, nil), preuzeto(-7, 355, nil), preuzeto(-4, 312, p(355))
	if n, err := sp.Upisi(ctx, []models.Reading{staro, prije, poslije}); err != nil || n != 3 {
		t.Fatalf("upis preuzetih: %d (%v)", n, err)
	}
	rucno := &models.Reading{StationID: jezero.ID.String(), MeasuredAt: sat(-6), LevelCm: p(312), Source: models.ReadingSourceManual}
	if err := readings.Create(ctx, rucno); err != nil {
		t.Fatal(err)
	}

	// vodostaji razdoblja, redom, uz zadnji preuzeti prije njega
	v, err := sp.Vodostaji(ctx, jezero.ID.String(), sat(-10), sat(0))
	if err != nil || len(v) != 4 {
		t.Fatalf("vodostaji: %d (%v)", len(v), err)
	}
	if v[0].ID != staro.ID || v[1].ID != prije.ID || !v[2].Rucno || v[2].Cm != 312 || v[3].Sirovo() != 355 || v[3].Podrijetlo != "vodostaji.voda.hr" {
		t.Errorf("vodostaji: %+v", v)
	}

	// usklađivanje: preuzeto se mijenja, ručno i nepostojeće ne
	if err := sp.Ispravi(ctx, nil, nil); err != nil {
		t.Errorf("prazno usklađivanje: %v", err)
	}
	err = sp.Ispravi(ctx, []models.IspravljenoOcitanje{{ID: prije.ID, LevelCm: 312, SirovoCm: p(355)},
		{ID: rucno.ID, LevelCm: 1, SirovoCm: p(2)}, {ID: uuid.New(), LevelCm: 5}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	nazad, err := readings.Get(ctx, prije.ID)
	if err != nil || nazad == nil || *nazad.LevelCm != 312 || nazad.IspravakPoRucnom(models.Umjerenje{}) != -43 {
		t.Fatalf("usklađeno očitanje: %+v (%v)", nazad, err)
	}
	if r, err := readings.Get(ctx, rucno.ID); err != nil || r == nil || *r.LevelCm != 312 || r.SirovoCm != nil {
		t.Errorf("ručno očitanje je promijenjeno: %+v (%v)", r, err)
	}
	var verzija int
	if err := baza.QueryRow(`SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityReadings, prije.ID.String()).Scan(&verzija); err != nil || verzija != 2 {
		t.Errorf("verzija usklađenog očitanja: %d (%v)", verzija, err)
	}

	// stanje letve i popis ispravaka
	ispravci, err := readings.IspravciTelemetrije(ctx)
	if err != nil || len(ispravci) != 1 || ispravci[jezero.ID.String()] != -43 {
		t.Errorf("ispravci: %v (%v)", ispravci, err)
	}
	s, err := readings.StanjeIspravka(ctx, jezero.ID.String(), sada)
	if err != nil || s.PomakCm != -43 || !s.ImaRucno || s.RucnoCm != 312 || s.SirovoCm != 355 || !s.RucnoKad.Equal(sat(-6)) {
		t.Errorf("stanje: %+v (%v)", s, err)
	}
	// letva bez očitanja i ručno očitanje daleko od svakog mjerenja uređaja;
	// bez ručnog očitanja ono je i staro, pa ništa ne čeka
	bezRucnog := models.StanjeIspravka{RucnoStaro: true}
	if s, err := readings.StanjeIspravka(ctx, bez.ID.String(), sada); err != nil || s != bezRucnog {
		t.Errorf("letva bez očitanja: %+v (%v)", s, err)
	}
	daleko := &models.Reading{StationID: bez.ID.String(), MeasuredAt: sat(-3), LevelCm: p(50), Source: models.ReadingSourceManual}
	if err := readings.Create(ctx, daleko); err != nil {
		t.Fatal(err)
	}
	// ručno bez preuzetog iza sebe još nije ispravilo uređaj, pa se ne gleda
	if s, err := readings.StanjeIspravka(ctx, bez.ID.String(), sada); err != nil || s != bezRucnog {
		t.Errorf("ručno bez preuzetog iza sebe: %+v (%v)", s, err)
	}
	if _, err := readings.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: bez.ID.String(), MeasuredAt: sat(-1), LevelCm: p(60),
		Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"}}); err != nil {
		t.Fatal(err)
	}
	if s, err := readings.StanjeIspravka(ctx, bez.ID.String(), sada); err != nil || s.ImaRucno || s.RucnoCm != 50 {
		t.Errorf("ručno bez mjerenja uređaja: %+v (%v)", s, err)
	}
}

// Uz vodostaje razdoblja dolazi i zadnje ručno iz deset dana prije njega, sa
// svim preuzetima od onog prije njega do razdoblja: po njima se zna je li
// prvo ručno u razdoblju potvrdilo ispravak i je li u međuvremenu bio ispad.
// Starije ručno i starija preuzeta ne dolaze, a isto očitanje ne dolazi
// dvaput.
func TestVodostajiSaZadnjimRucnimPrijeRazdoblja(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ispravak.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	readings := NewReadingRepository(baza, rec)
	sp := NewJavniSpremiste(baza, readings)
	ctx := context.Background()
	jezero := &models.Station{ID: uuid.New(), Code: "jezero", Name: "Jezero", JavniURL: "https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID=1", JavniUvoz: true}
	if err := NewStationRepository(baza, rec).CreateStation(ctx, jezero); err != nil {
		t.Fatal(err)
	}
	sada := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return sada.Add(time.Duration(h) * time.Hour) }
	p := func(v int) *int { return &v }
	ids := map[uuid.UUID]int{}
	var preuzeta []models.Reading
	for _, h := range []int{-102, -101, -99, -98, -20, -5} {
		o := models.Reading{ID: uuid.New(), StationID: jezero.ID.String(), MeasuredAt: sat(h), LevelCm: p(355), Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"}
		ids[o.ID] = h
		preuzeta = append(preuzeta, o)
	}
	if _, err := sp.Upisi(ctx, preuzeta); err != nil {
		t.Fatal(err)
	}
	for _, h := range []int{-400, -100, -3} {
		r := &models.Reading{StationID: jezero.ID.String(), MeasuredAt: sat(h), LevelCm: p(312), Source: models.ReadingSourceManual}
		if err := readings.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
		ids[r.ID] = h
	}
	sati := func(od, do int) []int {
		v, err := sp.Vodostaji(ctx, jezero.ID.String(), sat(od), sat(do))
		if err != nil {
			t.Fatal(err)
		}
		out := make([]int, 0, len(v))
		for _, o := range v {
			out = append(out, ids[o.ID])
		}
		return out
	}
	// od preuzetog prije zadnjeg ručnog do razdoblja sva preuzeta, da se vidi ispad
	if got := sati(-10, 0); !slices.Equal(got, []int{-101, -100, -99, -98, -20, -5, -3}) {
		t.Errorf("razdoblje −10…0 h: %v", got)
	}
	// prvo preuzeto prije ručnog ujedno je zadnje prije razdoblja
	if got := sati(-99, -90); !slices.Equal(got, []int{-101, -100, -99, -98}) {
		t.Errorf("razdoblje −99…−90 h: %v", got)
	}
}

// Zatvorena baza javlja grešku na svakom upitu ispravka.
func TestIspravakTelemetrijeGreskeBaze(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ispravak.db"))
	if err != nil {
		t.Fatal(err)
	}
	readings := NewReadingRepository(baza, ledger.New(baza, "test"))
	sp := NewJavniSpremiste(baza, readings)
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := sp.Vodostaji(ctx, "x", time.Now(), time.Now()); err == nil {
		t.Error("Vodostaji: bez greške")
	}
	if err := sp.Ispravi(ctx, []models.IspravljenoOcitanje{{ID: uuid.New()}}, nil); err == nil {
		t.Error("Ispravi: bez greške")
	}
	if _, err := readings.IspravciTelemetrije(ctx); err == nil {
		t.Error("IspravciTelemetrije: bez greške")
	}
	if _, err := readings.StanjeIspravka(ctx, "x", time.Now()); err == nil {
		t.Error("StanjeIspravka: bez greške")
	}
	if _, _, _, err := readings.uredjajUz(ctx, letvaStanja{id: "x"}, time.Now()); err == nil {
		t.Error("uredjajUz: bez greške")
	}
}

// Greške usred posla: vrijednost koja se ne da pročitati kao cijeli broj
// prekida čitanje stanja, a upis koji ne prođe ili knjiga koje nema vraćaju
// usklađivanje na staro.
func TestIspravakTelemetrijeGreskeUsredPosla(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ispravak.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	stations := NewStationRepository(baza, rec)
	readings := NewReadingRepository(baza, rec)
	ctx := context.Background()
	jezero := &models.Station{ID: uuid.New(), Code: "jezero", Name: "Jezero", JavniURL: "https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID=1", JavniUvoz: true}
	if err := stations.CreateStation(ctx, jezero); err != nil {
		t.Fatal(err)
	}
	sada := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	cm := 335
	dobro := models.Reading{ID: uuid.New(), StationID: jezero.ID.String(), MeasuredAt: sada.Add(-2 * time.Hour), LevelCm: &cm, Source: models.ReadingSourceImport}
	if _, err := readings.ImportBatch(ctx, []models.Reading{dobro}); err != nil {
		t.Fatal(err)
	}
	ispravak := []models.IspravljenoOcitanje{{ID: dobro.ID, LevelCm: 295, SirovoCm: &cm}}

	// knjiga koje nema: izmjena se ne smije zadržati
	if _, err := baza.Exec(`ALTER TABLE record_versions RENAME TO sklonjeno`); err != nil {
		t.Fatal(err)
	}
	if err := readings.IspraviTelemetriju(ctx, ispravak, nil); err == nil {
		t.Error("bez knjige: bez greške")
	}
	if r, err := readings.Get(ctx, dobro.ID); err != nil || *r.LevelCm != 335 {
		t.Errorf("izmjena bez verzije je ostala: %+v (%v)", r, err)
	}
	if _, err := baza.Exec(`ALTER TABLE sklonjeno RENAME TO record_versions`); err != nil {
		t.Fatal(err)
	}
	// stupac kojeg nema: ni čitanje očitanja ne prolazi
	if _, err := baza.Exec(`ALTER TABLE readings RENAME COLUMN source TO izvor`); err != nil {
		t.Fatal(err)
	}
	if err := readings.IspraviTelemetriju(ctx, ispravak, nil); err == nil {
		t.Error("bez stupca izvora: bez greške")
	}
	if _, err := baza.Exec(`ALTER TABLE readings RENAME COLUMN izvor TO source`); err != nil {
		t.Fatal(err)
	}
	// upis koji baza odbije
	if _, err := baza.Exec(`CREATE TRIGGER bez_izmjene BEFORE UPDATE OF level_cm ON readings BEGIN SELECT RAISE(ABORT, 'ne'); END`); err != nil {
		t.Fatal(err)
	}
	if err := readings.IspraviTelemetriju(ctx, ispravak, nil); err == nil {
		t.Error("odbijen upis: bez greške")
	}
	if _, err := baza.Exec(`DROP TRIGGER bez_izmjene`); err != nil {
		t.Fatal(err)
	}

	// vrijednosti koje nisu cijeli broj
	ubaci := func(izvor string, sati int, vodostaj, sirovo any) {
		t.Helper()
		if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, sirovo_cm, source, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, uuid.NewString(), jezero.ID.String(), sada.Add(time.Duration(sati)*time.Hour), vodostaj, sirovo, izvor, sada, sada); err != nil {
			t.Fatal(err)
		}
	}
	// tekst nije mogući vodostaj, pa ga uvjet za ručno ni ne pušta; broj s
	// decimalom pušta, a ne da se pročitati kao cijeli broj
	ubaci(models.ReadingSourceManual, -2, 325.5, nil)
	ubaci(models.ReadingSourceImport, -1, 335, 335)
	if _, err := readings.StanjeIspravka(ctx, jezero.ID.String(), sada); err == nil {
		t.Error("ručno očitanje koje nije cijeli broj: bez greške")
	}
	if _, err := baza.Exec(`UPDATE readings SET level_cm = 325 WHERE source = ?`, models.ReadingSourceManual); err != nil {
		t.Fatal(err)
	}
	ubaci(models.ReadingSourceImport, 0, 335.5, 335)
	if _, err := readings.IspravciTelemetrije(ctx); err == nil {
		t.Error("ispravak koji nije cijeli broj: bez greške u popisu")
	}
	if _, err := readings.StanjeIspravka(ctx, jezero.ID.String(), sada); err == nil {
		t.Error("ispravak koji nije cijeli broj: bez greške u stanju")
	}
	ubaci(models.ReadingSourceImport, -5, 334.5, nil)
	if _, _, _, err := readings.uredjajUz(ctx, letvaStanja{id: jezero.ID.String()}, sada.Add(-5*time.Hour)); err == nil {
		t.Error("vrijednost uređaja koja nije cijeli broj: bez greške")
	}
}

// Ispad mjernog uređaja u stanju letve (izmišljeni brojevi): preuzeta
// očitanja svaki sat uz ispravak −30, pa 12 sati ništa. Rupa je ispad tek kad
// je ovo računalo u njoj uspješno preuzelo letvu, a izvor nije dao ništa
// novo. Bez ručnog poslije ispada stanje kaže ispad; ručno poslije ispada ga
// briše, a ručno upisano usred ispada ne, jer je uređaj proradio tek poslije
// njega.
func TestStanjeIspravkaNakonIspada(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ispad.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	readings := NewReadingRepository(baza, rec)
	sp := NewJavniSpremiste(baza, readings)
	ctx := context.Background()
	jezero := &models.Station{ID: uuid.New(), Code: "jezero", Name: "Jezero", JavniURL: "https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID=1", JavniUvoz: true}
	if err := NewStationRepository(baza, rec).CreateStation(ctx, jezero); err != nil {
		t.Fatal(err)
	}
	sada := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return sada.Add(time.Duration(h) * time.Hour) }
	p := func(v int) *int { return &v }
	var preuzeta []models.Reading
	for h := -30; h <= 0; h++ {
		if h > -20 && h < -8 {
			continue
		}
		preuzeta = append(preuzeta, models.Reading{ID: uuid.New(), StationID: jezero.ID.String(), MeasuredAt: sat(h), LevelCm: p(270), SirovoCm: p(300),
			Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"})
	}
	if _, err := sp.Upisi(ctx, preuzeta); err != nil {
		t.Fatal(err)
	}
	// bez dokaza da je izvor šutio rupa nije ispad: računalo je možda bilo ugašeno
	if s, err := readings.StanjeIspravka(ctx, jezero.ID.String(), sada); err != nil || !s.IspadDo.IsZero() || s.CekaRucnoNakonIspada() {
		t.Errorf("bez dokaza: %+v (%v)", s, err)
	}
	// preuzimanje starije od 90 dana briše se kad se zabilježi novo
	for _, p := range []models.Preuzimanje{{Kad: sat(-91 * 24)}, {Kad: sat(-12), Zadnje: sat(-20)}} {
		if err := sp.ZabiljeziPreuzimanje(ctx, jezero.ID.String(), p); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := sp.Preuzimanja(ctx, jezero.ID.String(), sat(-100*24)); err != nil || len(p) != 1 || !p[0].Kad.Equal(sat(-12)) || !p[0].Zadnje.Equal(sat(-20)) {
		t.Errorf("preuzimanja: %+v (%v)", p, err)
	}
	// letva bez ijednog ručnog očitanja ne čeka ga (Odluke (22. 12. 2026.))
	s, err := readings.StanjeIspravka(ctx, jezero.ID.String(), sada)
	if err != nil || !s.IspadOd.Equal(sat(-20)) || !s.IspadDo.Equal(sat(-8)) || s.CekaRucnoNakonIspada() || !s.BezRucnogDulje() {
		t.Errorf("bez ručnog: %+v (%v)", s, err)
	}
	rucnoU := func(kad time.Time) {
		if err := readings.Create(ctx, &models.Reading{StationID: jezero.ID.String(), MeasuredAt: kad, LevelCm: p(275), Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	rucnoU(sat(-12))
	if s, err := readings.StanjeIspravka(ctx, jezero.ID.String(), sada); err != nil || !s.IspadDo.Equal(sat(-8)) {
		t.Errorf("ručno usred ispada: %+v (%v)", s, err)
	}
	// ručno 20 minuta prije nego se uređaj javio uspoređuje se s njegovom
	// prvom vrijednošću, pa je već postavilo ispravak i ništa ne čeka
	rucnoU(sat(-8).Add(-20 * time.Minute))
	if s, err := readings.StanjeIspravka(ctx, jezero.ID.String(), sada); err != nil || !s.IspadDo.IsZero() || s.CekaRucnoNakonIspada() {
		t.Errorf("ručno prije nego se uređaj javio: %+v (%v)", s, err)
	}
	rucnoU(sat(-5))
	if s, err := readings.StanjeIspravka(ctx, jezero.ID.String(), sada); err != nil || !s.IspadDo.IsZero() || s.CekaRucnoNakonIspada() {
		t.Errorf("ručno poslije ispada: %+v (%v)", s, err)
	}
	prekinut, prekini := context.WithCancel(ctx)
	prekini()
	if err := readings.ispadiPoslije(prekinut, jezero.ID.String(), sat(-10), &models.StanjeIspravka{}); err == nil {
		t.Error("prekinuto čitanje ispada nije javilo grešku")
	}
}

// Ručno očitanje dok je uređaj označen kao pokvaren (izmišljeni brojevi) ne
// daje razliku: stranica letve ne čeka potvrdu, kao što ni račun ispravka od
// njega ne polazi. Isto vrijedi za ručno odmah iza kvara, uz koje je
// najbliža vrijednost uređaja iz kvara. Tuđa oznaka ne smeta.
func TestStanjeIspravkaIzvanKvara(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	readings, oznake := NewReadingRepository(baza, rec), NewKvarUredjajaRepository(baza, rec)
	sp := NewJavniSpremiste(baza, readings)
	ctx := context.Background()
	jezero := &models.Station{ID: uuid.New(), Code: "jezero", Name: "Jezero", JavniURL: "https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID=1", JavniUvoz: true}
	if err := NewStationRepository(baza, rec).CreateStation(ctx, jezero); err != nil {
		t.Fatal(err)
	}
	id := jezero.ID.String()
	sada := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return sada.Add(time.Duration(h) * time.Hour) }
	p := func(v int) *int { return &v }
	var preuzeta []models.Reading
	for h := -30; h <= 0; h++ {
		preuzeta = append(preuzeta, models.Reading{ID: uuid.New(), StationID: id, MeasuredAt: sat(h), LevelCm: p(400),
			Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"})
	}
	if _, err := sp.Upisi(ctx, preuzeta); err != nil {
		t.Fatal(err)
	}
	rucno := func(kad time.Time) {
		if err := readings.Create(ctx, &models.Reading{StationID: id, MeasuredAt: kad, LevelCm: p(300), Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	ceka := func(kada string, htio bool, uKvaru time.Time) {
		t.Helper()
		if s, err := readings.StanjeIspravka(ctx, id, sada); err != nil || s.CekaPotvrdu() != htio || s.ImaRucno != htio || !s.RucnoUKvaru.Equal(uKvaru) {
			t.Errorf("%s: %+v (%v), želim čekanje %v i ručno iz kvara %v", kada, s, err, htio, uKvaru)
		}
	}
	oznaci := func(letva string, od, do time.Time) {
		if err := oznake.Oznaci(ctx, &models.KvarUredjaja{Letva: letva, Od: od, Do: &do, Oznacio: "Probni Dežurni"}, sada); err != nil {
			t.Fatal(err)
		}
	}
	rucno(sat(-20))
	ceka("bez oznake", true, time.Time{})
	oznaci("druga-letva", sat(-25), sat(0))
	ceka("oznaka druge letve", true, time.Time{})
	oznaci("jezero", sat(-25), sat(-15))
	ceka("ručno u kvaru", false, sat(-20))
	odmahIza := sat(-15).Add(20 * time.Minute)
	rucno(odmahIza)
	ceka("ručno odmah iza kvara", false, odmahIza)
	rucno(sat(-10))
	ceka("ručno poslije kvara", true, sat(-20))

	kvar, err := sp.OznakeKvara(ctx, id)
	if err != nil || len(kvar) != 1 || !kvar[0].Od.Equal(sat(-25)) || !kvar[0].Do.Equal(sat(-15)) {
		t.Errorf("oznake kvara: %+v (%v)", kvar, err)
	}
	if err := oznake.Oznaci(ctx, &models.KvarUredjaja{Letva: "jezero", Od: sat(-2)}, sada); err != nil {
		t.Fatal(err)
	}
	if kvar, err := sp.OznakeKvara(ctx, id); err != nil || len(kvar) != 2 || !kvar[1].Do.IsZero() {
		t.Errorf("uređaj još u kvaru: %+v (%v)", kvar, err)
	}
	if _, err := baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.OznakeKvara(ctx, id); err == nil {
		t.Error("oznake se ne daju pročitati: bez greške")
	}
	if _, err := readings.StanjeIspravka(ctx, id, sada); err == nil {
		t.Error("stanje bez oznaka: bez greške")
	}
}
