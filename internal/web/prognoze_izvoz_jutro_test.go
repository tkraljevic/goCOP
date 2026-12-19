package web

import (
	"context"
	"database/sql"
	"math"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// satIzvoza je sat izdavanja u testovima izvoza: 5. 9. 2026. u 8:00 UTC, kao
// broj sati od 1970.
const satIzvoza = int64(496832)

// Izmjereno uz izdane prognoze čita se po letvi, od prvog do zadnjeg ciljnog
// sata i pola sata oko njih. Očitanje koje nije na puni sat pripisuje se
// najbližem satu, a od više očitanja istog sata vrijedi ono najbliže. Protok
// se uzima samo gdje je izmjeren. Letva koje nema u registru se preskače, kao
// i letva čija se očitanja ne daju pročitati. Sve letve i brojke su izmišljene.
func TestMjerenoZaIzvozPoSatu(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izvoz.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	stanice := repository.NewStationRepository(baza, rec)
	ocitanja := repository.NewReadingRepository(baza, rec)
	ctx := context.Background()
	postaje := map[string]models.Station{}
	for _, kod := range []string{"primjerovo", "drugovo"} {
		st := models.Station{ID: uuid.New(), Code: kod, Name: kod, Watercourse: "Primjerica", Stationing: "rkm 10,0"}
		if err := stanice.CreateStation(ctx, &st); err != nil {
			t.Fatal(err)
		}
		postaje[kod] = st
	}
	osam := time.Unix(satIzvoza*3600, 0).UTC()
	protok := 410.5
	for _, o := range []struct {
		odmak  time.Duration
		cm     int
		protok *float64
	}{
		{-31 * time.Minute, 99, nil},             // prije prozora: ne čita se
		{-20 * time.Minute, 118, nil},            // 8 h, ali dalje od očitanja u 8:00
		{0, 120, nil},                            // točno u 8 h
		{10 * time.Minute, 125, nil},             // 8 h, dalje od očitanja u 8:00
		{50 * time.Minute, 131, &protok},         // 9 h, deset minuta prije
		{80 * time.Minute, 133, nil},             // 9 h, dvadeset minuta poslije
		{2*time.Hour + 25*time.Minute, 140, nil}, // 10 h
		{2*time.Hour + 40*time.Minute, 150, nil}, // poslije prozora: ne čita se
	} {
		cm := o.cm
		if err := ocitanja.Create(ctx, &models.Reading{StationID: postaje["primjerovo"].ID.String(), MeasuredAt: osam.Add(o.odmak),
			LevelCm: &cm, FlowM3s: o.protok, Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	izdane := []prognoza.Izdana{
		{Letva: "primjerovo", Velicina: "vodostaj", Izdano: satIzvoza, Ciljni: satIzvoza + 2},
		{Letva: "primjerovo", Velicina: "vodostaj", Izdano: satIzvoza, Ciljni: satIzvoza},
		{Letva: "primjerovo", Velicina: "protok", Izdano: satIzvoza, Ciljni: satIzvoza + 1},
		{Letva: "drugovo", Velicina: "vodostaj", Izdano: satIzvoza, Ciljni: satIzvoza + 1},
		{Letva: "nepoznata", Velicina: "vodostaj", Izdano: satIzvoza, Ciljni: satIzvoza},
	}
	h := &PrognozeHandler{readings: service.NewReadingService(ocitanja, stanice, nil, nil, nil)}
	zeli := map[prognoza.Izvor]map[int64]float64{
		{Letva: "primjerovo", Velicina: "vodostaj"}: {satIzvoza: 120, satIzvoza + 1: 131, satIzvoza + 2: 140},
		{Letva: "primjerovo", Velicina: "protok"}:   {satIzvoza + 1: 410.5},
		{Letva: "drugovo", Velicina: "vodostaj"}:    {},
		{Letva: "drugovo", Velicina: "protok"}:      {},
	}
	if dobio, razlozi := h.mjerenoZaIzvoz(ctx, postaje, izdane); !reflect.DeepEqual(dobio, zeli) || len(razlozi) != 0 {
		t.Errorf("izmjereno %v, želi %v; razlozi %v", dobio, zeli, razlozi)
	}

	// Bez izdanih prognoza i bez očitanja nema se što čitati.
	if dobio, _ := h.mjerenoZaIzvoz(ctx, postaje, nil); len(dobio) != 0 {
		t.Errorf("bez izdanih: %v", dobio)
	}
	if dobio, _ := (&PrognozeHandler{}).mjerenoZaIzvoz(ctx, postaje, izdane); dobio == nil || len(dobio) != 0 {
		t.Errorf("bez očitanja: %v", dobio)
	}

	// Očitanja koja se ne daju pročitati ne ruše izvoz: letva ostaje bez izmjerenog.
	zatvorena, err := db.OpenDB(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	k := &PrognozeHandler{readings: service.NewReadingService(repository.NewReadingRepository(zatvorena, rec), nil, nil, nil, nil)}
	dobio, razlozi := k.mjerenoZaIzvoz(ctx, postaje, izdane)
	if len(dobio) != 0 || razlozi["primjerovo"] != RazlogBezProvjere || razlozi["drugovo"] != RazlogBezProvjere || len(razlozi) != 2 {
		t.Errorf("iz zatvorene baze: %v, razlozi %v", dobio, razlozi)
	}
}

// U izvozu izdanja zadnji stupac nosi izmjereno za ciljni sat: vodostaj uz
// prognozu vodostaja, protok uz prognozu protoka, a prazno gdje očitanja nema.
func TestIzvozIzdanjaSIzmjerenim(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izvoz.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	stanice := repository.NewStationRepository(baza, rec)
	ocitanja := repository.NewReadingRepository(baza, rec)
	ctx := context.Background()
	st := models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo", Watercourse: "Primjerica", Stationing: "rkm 10,0"}
	if err := stanice.CreateStation(ctx, &st); err != nil {
		t.Fatal(err)
	}
	cm, protok := -93, 512.25
	if err := ocitanja.Create(ctx, &models.Reading{StationID: st.ID.String(), MeasuredAt: time.Unix((satIzvoza+24)*3600, 0).UTC().Add(5 * time.Minute),
		LevelCm: &cm, FlowM3s: &protok, Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(t.TempDir(), "p.db")
	pdb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if err := prognoza.SpremiIzdane(pdb, []prognoza.Izdana{
		{Letva: "primjerovo", Velicina: "vodostaj", Izdano: satIzvoza, Ciljni: satIzvoza + 12, Vrijednost: -97, Dolje: -99, Gore: -95, Model: "lanac-1"},
		{Letva: "primjerovo", Velicina: "vodostaj", Izdano: satIzvoza, Ciljni: satIzvoza + 24, Vrijednost: -95.26, Dolje: -101, Gore: -89, Model: "lanac-1"},
		{Letva: "primjerovo", Velicina: "protok", Izdano: satIzvoza, Ciljni: satIzvoza + 24, Vrijednost: 500, Dolje: 480, Gore: 520, Model: "lanac-1", Racunata: true},
	}); err != nil {
		t.Fatal(err)
	}
	pdb.Close()
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := &PrognozeHandler{citac: func() *CitacPrognoza { return c },
		stations: service.NewStationService(stanice, nil, service.NewSSEBroker()),
		readings: service.NewReadingService(ocitanja, stanice, nil, nil, nil)}
	w := httptest.NewRecorder()
	prije := time.Now().UTC().Format("2006-01-02 15:04")
	h.IzvoziIzdanja(w, httptest.NewRequest("GET", "/prognoze/izdanja.csv?od=2026-09-01&do=2026-09-30", nil))
	poslije := time.Now().UTC().Format("2006-01-02 15:04")
	tijelo := w.Body.String()
	// Razlog je prazan, a vrijeme izvoza je u svakom retku.
	for _, mora := range []string{
		"2026-09-05 08:00;primjerovo;vodostaj;2026-09-05 20:00;12;-97;-99;-95;lanac-1;ne;;;",
		"2026-09-05 08:00;primjerovo;vodostaj;2026-09-06 08:00;24;-95.3;-101;-89;lanac-1;ne;-93;;",
		"2026-09-05 08:00;primjerovo;protok;2026-09-06 08:00;24;500;480;520;lanac-1;da;512.3;;",
	} {
		if !strings.Contains(tijelo, mora+prije+"\n") && !strings.Contains(tijelo, mora+poslije+"\n") {
			t.Errorf("nema retka %q s vremenom izvoza u:\n%s", mora, tijelo)
		}
	}
}

// arhivaDnevnih pravi praznu arhivu s tablicama koje čitanje traži i vraća
// njezin put; dnevne vrijednosti upisuje upisiDnevne.
func arhivaDnevnih(t *testing.T) string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Exec(`
		CREATE TABLE nizovi (id INTEGER PRIMARY KEY, sliv TEXT NOT NULL DEFAULT 'drava',
			letva TEXT NOT NULL, izvor TEXT NOT NULL, velicina TEXT NOT NULL, vrsta TEXT NOT NULL,
			od TEXT NOT NULL DEFAULT '', do TEXT NOT NULL DEFAULT '', zapisa INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE spoj (letva TEXT NOT NULL, velicina TEXT NOT NULL, korak TEXT NOT NULL,
			vrijeme INTEGER NOT NULL, vrijednost REAL NOT NULL, izvor TEXT NOT NULL,
			vrsta TEXT NOT NULL DEFAULT 'trenutna', tocnost REAL NOT NULL DEFAULT 0,
			PRIMARY KEY (letva, velicina, korak, vrijeme)) WITHOUT ROWID;`); err != nil {
		t.Fatal(err)
	}
	return put
}

// upisiDnevne upisuje u arhivu dnevne vrijednosti letve, dan za danom od
// zadanog dana.
func upisiDnevne(t *testing.T, put, letva, velicina string, od time.Time, vrijednosti ...float64) {
	t.Helper()
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for i, v := range vrijednosti {
		if _, err := a.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor) VALUES (?, ?, 'dnevni', ?, ?, 'proba')`,
			letva, velicina, od.AddDate(0, 0, i).Unix(), v); err != nil {
			t.Fatal(err)
		}
	}
}

// puta vraća n jednakih vrijednosti.
func puta(n int, v float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

// Uobičajena voda letve je medijan dnevnih vodostaja zadnjih deset punih
// godina, uz srednjak. Letva s manje od 180 dana u tom razdoblju uzima cijeli
// svoj niz, a letva koja ni tako nema 180 dana ostaje bez uobičajene vode.
// Akumulacija se mjeri u koti. Izračunato se pamti dok je arhiva ista; nova
// arhiva računa iznova. Sve letve i brojke su izmišljene.
func TestUobicajenaVodaIzArhive(t *testing.T) {
	ctx := context.Background()
	postaje := map[string]models.Station{
		"primjerovo": {Code: "primjerovo"}, "kratka": {Code: "kratka"}, "malo": {Code: "malo"}, "gvb-primjer": {Code: "gvb-primjer"},
	}
	letve := []string{"primjerovo", "kratka", "malo", "gvb-primjer", "nepoznata"}
	h := &PrognozeHandler{}
	if dobio := h.uobicajeno(ctx, postaje, letve); dobio != nil {
		t.Errorf("bez arhive: %v", dobio)
	}
	h.SetArhiva(func() *repository.ArhivaRepository { return nil })
	if dobio := h.uobicajeno(ctx, postaje, letve); dobio != nil {
		t.Errorf("arhiva nije otvorena: %v", dobio)
	}

	put := arhivaDnevnih(t)
	do := time.Date(time.Now().In(models.Zagreb).Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	od := do.AddDate(-UobicajenoGodina, 0, 0)
	// primjerovo: 200 dana u razdoblju; dan izvan razdoblja na svakom kraju ne ulazi.
	upisiDnevne(t, put, "primjerovo", "vodostaj", do.AddDate(0, 0, -200), append(append(puta(100, 50), puta(99, 60)...), 1060)...)
	upisiDnevne(t, put, "primjerovo", "vodostaj", do, 9999)
	upisiDnevne(t, put, "primjerovo", "vodostaj", od.AddDate(0, 0, -1), 9999)
	// kratka: 100 dana u razdoblju, 120 prije njega.
	upisiDnevne(t, put, "kratka", "vodostaj", do.AddDate(0, 0, -100), puta(100, 70)...)
	upisiDnevne(t, put, "kratka", "vodostaj", od.AddDate(0, 0, -400), puta(120, 30)...)
	// malo: 179 dana ukupno.
	upisiDnevne(t, put, "malo", "vodostaj", do.AddDate(0, 0, -100), puta(100, 20)...)
	upisiDnevne(t, put, "malo", "vodostaj", od.AddDate(0, 0, -400), puta(79, 10)...)
	// akumulacija ima i kotu i vodostaj; vrijedi kota.
	upisiDnevne(t, put, "gvb-primjer", "kota", do.AddDate(0, 0, -180), puta(180, 14800)...)
	upisiDnevne(t, put, "gvb-primjer", "vodostaj", do.AddDate(0, 0, -180), puta(180, 5)...)

	otvori := func() *repository.ArhivaRepository {
		t.Helper()
		arh, err := repository.OpenArhiva(put)
		if err != nil || arh == nil {
			t.Fatalf("arhiva: %v", err)
		}
		t.Cleanup(func() { arh.Close() })
		return arh
	}
	zaokruzi := func(m map[string]Sredina) map[string]Sredina {
		out := map[string]Sredina{}
		for l, s := range m {
			out[l] = Sredina{Medijan: math.Round(s.Medijan*100) / 100, Srednjak: math.Round(s.Srednjak*100) / 100}
		}
		return out
	}
	arh := otvori()
	h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	prvo := map[string]Sredina{
		"primjerovo":  {Medijan: 55, Srednjak: 60},
		"kratka":      {Medijan: 30, Srednjak: 48.18},
		"gvb-primjer": {Medijan: 14800, Srednjak: 14800},
	}
	if dobio := zaokruzi(h.uobicajeno(ctx, postaje, letve)); !reflect.DeepEqual(dobio, prvo) {
		t.Errorf("uobičajena voda %v, želi %v", dobio, prvo)
	}
	if dobio := h.uobicajeno(ctx, postaje, nil); dobio == nil || len(dobio) != 0 {
		t.Errorf("bez letvi: %v", dobio)
	}

	// Ista arhiva: ni letva koja je u međuvremenu dobila dovoljno dana ni
	// promijenjeni niz ne čitaju se iznova.
	upisiDnevne(t, put, "malo", "vodostaj", do.AddDate(0, 0, -150), puta(10, 20)...)
	upisiDnevne(t, put, "primjerovo", "vodostaj", do.AddDate(0, 0, -300), puta(100, 10)...)
	if dobio := zaokruzi(h.uobicajeno(ctx, postaje, letve)); !reflect.DeepEqual(dobio, prvo) {
		t.Errorf("zapamćeno %v, želi %v", dobio, prvo)
	}

	// Nova arhiva (zamijenjena datoteka): sve se računa iznova.
	nova := otvori()
	h.SetArhiva(func() *repository.ArhivaRepository { return nova })
	drugo := map[string]Sredina{
		"primjerovo":  {Medijan: 50, Srednjak: 43.33},
		"kratka":      {Medijan: 30, Srednjak: 48.18},
		"malo":        {Medijan: 20, Srednjak: 15.82},
		"gvb-primjer": {Medijan: 14800, Srednjak: 14800},
	}
	if dobio := zaokruzi(h.uobicajeno(ctx, postaje, letve)); !reflect.DeepEqual(dobio, drugo) {
		t.Errorf("nova arhiva %v, želi %v", dobio, drugo)
	}

	// Arhiva koja se ne da pročitati: letva ostaje bez uobičajene vode, ali se
	// ne pamti kao letva bez niza, pa iduće otvaranje pokušava ponovno.
	zatvorena := otvori()
	zatvorena.Close()
	k := &PrognozeHandler{}
	k.SetArhiva(func() *repository.ArhivaRepository { return zatvorena })
	if dobio := k.uobicajeno(ctx, postaje, letve); len(dobio) != 0 || len(k.uobicajena.nema) != 0 || len(k.uobicajena.cm) != 0 {
		t.Errorf("zatvorena arhiva: %v, bez niza %v, zapamćeno %v", dobio, k.uobicajena.nema, k.uobicajena.cm)
	}
}
