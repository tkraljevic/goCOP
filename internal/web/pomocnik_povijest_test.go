package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// danPovijesti je ponoć izmišljenog dana u našem vremenu
func danPovijesti(m time.Month, d int) time.Time {
	return time.Date(2026, m, d, 0, 0, 0, 0, models.Zagreb)
}

// arhivaPovijesti je mala arhiva s izmišljenim nizom letve p-ravnica:
// dnevni od 1. 1. do 28. 2. 2026. (oko 200, s valom 10.–14. 1. do 420) i
// satni od 1. do 5. 3. (250, pa 4. 3. raste od 300 do 346, 5. 3. stoji na 345)
func arhivaPovijesti(t *testing.T) *repository.ArhivaRepository {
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
	upisi := func(korak string, kad time.Time, v float64) {
		if _, err := a.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor) VALUES ('p-ravnica', 'vodostaj', ?, ?, ?, 'proba')`,
			korak, kad.Unix(), v); err != nil {
			t.Fatal(err)
		}
	}
	val := map[int]float64{10: 320, 11: 350, 12: 420, 13: 380, 14: 310}
	for d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); d.Month() < 3; d = d.AddDate(0, 0, 1) {
		v, ima := val[d.Day()]
		if !ima || d.Month() != 1 {
			v = 200
		}
		upisi("dnevni", d, v)
	}
	for h := 0; h < 5*24; h++ {
		kad := danPovijesti(3, 1).Add(time.Duration(h) * time.Hour)
		v := 250.0
		switch kad.In(models.Zagreb).Day() {
		case 4:
			v = 300 + 2*float64(kad.In(models.Zagreb).Hour())
		case 5:
			v = 345
		}
		upisi("satni", kad, v)
	}
	arh, err := repository.OpenArhiva(put)
	if err != nil || arh == nil {
		t.Fatalf("arhiva: %v", err)
	}
	t.Cleanup(func() { arh.Close() })
	return arh
}

// posluziteljPovijesti je poslužitelj sa stranicama letve: izmišljena letva
// p-ravnica s pragovima, arhiva po izboru i dva očitanja (6. 3. u 7 h 340,
// 5. 3. u 7 h 150)
func posluziteljPovijesti(t *testing.T, arh *repository.ArhivaRepository) (*Server, models.Station) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "povijest.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "cvor-p")
	postaje := repository.NewStationRepository(baza, rec)
	citanja := repository.NewReadingRepository(baza, rec)
	ctx := context.Background()
	st := models.Station{ID: uuid.New(), Code: "p-ravnica", Name: "Ravnica", Watercourse: "Ravna",
		Prep: models.Threshold{Cm: new(300)}, Regular: models.Threshold{Cm: new(400)}, Emergency: models.Threshold{Cm: new(500)}}
	if err := postaje.CreateStation(ctx, &st); err != nil {
		t.Fatal(err)
	}
	for kad, cm := range map[time.Time]int{danPovijesti(3, 6).Add(7 * time.Hour): 340, danPovijesti(3, 5).Add(7 * time.Hour): 150} {
		if err := citanja.Create(ctx, &models.Reading{StationID: st.ID.String(), MeasuredAt: kad.UTC(), LevelCm: new(cm),
			Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	h := NewStationsHandler(service.NewStationService(postaje, nil, nil), nil)
	h.SetReadingService(service.NewReadingService(citanja, postaje, nil, nil, nil))
	if arh != nil {
		h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	}
	return &Server{stationsH: h}, st
}

// Povijest za pomoćnika: krajnosti su iste kao na kartici letve (arhiva i
// očitanja koja je nadmašuju), sadašnji vodostaj je novije od očitanja i
// arhive, zadnji put na razini gleda dane najboljeg niza (satni gdje ga ima),
// valovi su valovi historijata
func TestPovijestPomocnika(t *testing.T) {
	arh := arhivaPovijesti(t)
	s, st := posluziteljPovijesti(t, arh)
	ctx := context.Background()
	p, err := s.PovijestPomocnika().Povijest(ctx, st, pomocnik.UpitPovijesti{})
	if err != nil {
		t.Fatal(err)
	}
	sazetak, err := arh.SazetakZapamcen(ctx, st.Code)
	if err != nil {
		t.Fatal(err)
	}
	kartica, _ := s.stationsH.krajnostiLetve(ctx, st, sazetak)
	if !p.ImaArhive || p.Niz == nil || p.Niz.Od != "2026-01-01" || p.Niz.Do != "2026-02-28" || len(p.Krajnosti) != len(kartica) {
		t.Fatalf("niz i krajnosti: %+v %+v, kartica %+v", p, p.Niz, kartica)
	}
	for i := range kartica {
		if p.Krajnosti[i] != kartica[i] {
			t.Errorf("krajnost %d: %+v, na kartici %+v", i, p.Krajnosti[i], kartica[i])
		}
	}
	if p.Krajnosti[0].LevelCm != 420 || p.Krajnosti[0].OnDate != "2026-01-12" || p.Krajnosti[len(p.Krajnosti)-1].Odakle != "očitanja" {
		t.Errorf("krajnosti: %+v", p.Krajnosti)
	}
	if p.Sada == nil || p.Sada.Cm != 340 || p.Sada.Izvor != "očitanja" || p.Razina == nil || *p.Razina != 340 {
		t.Errorf("sada: %+v, razina %v", p.Sada, p.Razina)
	}
	if len(p.ZadnjiPut) != 2 {
		t.Fatalf("zadnji put: %+v", p.ZadnjiPut)
	}
	if z := p.ZadnjiPut[0]; z.Ispod || !z.SadaJest || !z.Od.Equal(danPovijesti(3, 4)) || !z.Ima ||
		!z.Kad.Equal(danPovijesti(1, 13)) || z.Cm != 380 || !z.DoDana.Equal(danPovijesti(3, 5)) {
		t.Errorf("iznad: %+v", z)
	}
	if z := p.ZadnjiPut[1]; !z.Ispod || z.SadaJest || !z.Kad.Equal(danPovijesti(3, 4)) || z.Cm != 300 {
		t.Errorf("ispod: %+v", z)
	}
	if len(p.Valovi) != 2 || p.Valovi[0].VrhCm != 346 || p.Valovi[1].VrhCm != 420 || len(p.ZbrojValova) != 3 ||
		p.ZbrojValova[0].Valova != 2 {
		t.Errorf("valovi: %+v, zbroj %+v", p.Valovi, p.ZbrojValova)
	}

	// zadana razina, jedan smjer, do zadanog dana
	razina := 400.0
	p, err = s.PovijestPomocnika().Povijest(ctx, st, pomocnik.UpitPovijesti{Razina: &razina, Smjer: pomocnik.SmjerIznad,
		Do: danPovijesti(2, 1).Add(24*time.Hour - time.Second)})
	if err != nil || len(p.ZadnjiPut) != 1 || p.ZadnjiPut[0].SadaJest || !p.ZadnjiPut[0].Kad.Equal(danPovijesti(1, 12)) ||
		!p.ZadnjiPut[0].DoDana.Equal(danPovijesti(2, 1)) {
		t.Errorf("do 1. 2.: %+v, %v", p.ZadnjiPut, err)
	}
	p, err = s.PovijestPomocnika().Povijest(ctx, st, pomocnik.UpitPovijesti{Razina: &razina, Smjer: pomocnik.SmjerIspod})
	if err != nil || len(p.ZadnjiPut) != 1 || !p.ZadnjiPut[0].Ispod || !p.ZadnjiPut[0].SadaJest || !p.ZadnjiPut[0].Od.Equal(danPovijesti(1, 13)) ||
		!p.ZadnjiPut[0].Kad.Equal(danPovijesti(1, 11)) {
		t.Errorf("ispod 400: %+v, %v", p.ZadnjiPut, err)
	}

	// letva bez pragova: bez valova
	st.Prep, st.Regular, st.Emergency = models.Threshold{}, models.Threshold{}, models.Threshold{}
	if p, err := s.PovijestPomocnika().Povijest(ctx, st, pomocnik.UpitPovijesti{}); err != nil || p.Valovi != nil || p.ZbrojValova != nil {
		t.Errorf("bez pragova: %+v, %v", p, err)
	}

	// niz se ne da pročitati: greška
	if err := arh.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PovijestPomocnika().Povijest(ctx, st, pomocnik.UpitPovijesti{Razina: &razina}); err == nil {
		t.Error("zatvorena arhiva bez greške")
	}
}

// Letva bez arhive: krajnosti su samo iz očitanja, sadašnji vodostaj iz
// očitanja, bez zadnjeg puta i valova; poslužitelj bez stranica letve javlja
// grešku
func TestPovijestBezArhive(t *testing.T) {
	s, st := posluziteljPovijesti(t, nil)
	ctx := context.Background()
	p, err := s.PovijestPomocnika().Povijest(ctx, st, pomocnik.UpitPovijesti{})
	if err != nil || p.ImaArhive || p.Niz != nil || len(p.Krajnosti) != 2 || p.Sada == nil || p.Sada.Cm != 340 ||
		p.ZadnjiPut != nil || p.Valovi != nil {
		t.Errorf("bez arhive: %+v, %v", p, err)
	}
	// bez očitanja i arhive nema ni sadašnjeg vodostaja
	s.stationsH.readingService = nil
	if p, err := s.PovijestPomocnika().Povijest(ctx, st, pomocnik.UpitPovijesti{}); err != nil || p.Sada != nil || p.Razina != nil {
		t.Errorf("bez očitanja: %+v, %v", p, err)
	}
	if _, err := (&Server{}).PovijestPomocnika().Povijest(ctx, st, pomocnik.UpitPovijesti{}); !errors.Is(err, errBezStranicaLetve) {
		t.Errorf("bez stranica letve: %v", err)
	}
}

// Sadašnji vodostaj: novije od zadnjeg očitanja i zadnje vrijednosti arhive;
// bez očitanja i uz grešku očitanja ostaje arhiva
func TestZadnjeLetve(t *testing.T) {
	arh := arhivaPovijesti(t)
	s, st := posluziteljPovijesti(t, arh)
	ctx := context.Background()
	if v, _, err := zadnjeLetve(ctx, s.stationsH, arh, st); err != nil || v == nil || v.Cm != 340 || v.Izvor != "očitanja" {
		t.Errorf("novije očitanje: %+v", v)
	}
	staro := st
	staro.ID = uuid.New() // bez očitanja
	if v, _, err := zadnjeLetve(ctx, s.stationsH, arh, staro); err != nil || v == nil || v.Cm != 345 || !strings.HasPrefix(v.Izvor, "arhiva") {
		t.Errorf("samo arhiva: %+v", v)
	}
	zatvorena, err := db.OpenDB(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	s.stationsH.readingService = service.NewReadingService(repository.NewReadingRepository(zatvorena, nil), nil, nil, nil, nil)
	// uz grešku čitanja ostaje arhiva, a greška se javlja
	if v, _, err := zadnjeLetve(ctx, s.stationsH, arh, st); err == nil || v == nil || v.Cm != 345 {
		t.Errorf("greška očitanja: %+v, %v", v, err)
	}
	// letva koje nema u arhivi: zadnje očitanje
	s2, st2 := posluziteljPovijesti(t, arh)
	if v, _, err := zadnjeLetve(ctx, s2.stationsH, arh, models.Station{ID: st2.ID, Code: "nema-u-arhivi"}); err != nil || v == nil || v.Cm != 340 {
		t.Errorf("letva bez arhive s očitanjem: %+v", v)
	}
}

// zadnjeOcitanje i zadnjeLetve preskaču vrijednosti mjernog uređaja u kvaru
// (ručna oznaka, prepoznati kvar, čekanje ručnog) i ne uzimaju neprovjerenu
// vrijednost uređaja; ručno očitanje uvijek prolazi.
func TestZadnjeOcitanjePreskaceKvarUredjaja(t *testing.T) {
	arh := arhivaPovijesti(t)
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "povijest-kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	postaje := repository.NewStationRepository(baza, rec)
	rr := repository.NewReadingRepository(baza, rec)
	st := models.Station{ID: uuid.New(), Code: "p-ravnica", Name: "Ravnica"}
	if err := postaje.CreateStation(ctx, &st); err != nil {
		t.Fatal(err)
	}
	h := NewStationsHandler(service.NewStationService(postaje, nil, nil), nil)
	h.SetReadingService(service.NewReadingService(rr, postaje, nil, nil, nil))
	sad := time.Now().UTC().Truncate(time.Hour)
	upisi := func(prije time.Duration, cm int, izvor string) {
		v := cm
		rd := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sad.Add(-prije), LevelCm: &v, Source: izvor}
		if izvor == models.ReadingSourceManual {
			if err := rr.Create(ctx, &rd); err != nil {
				t.Fatal(err)
			}
			return
		}
		if _, err := rr.ImportBatch(ctx, []models.Reading{rd}); err != nil {
			t.Fatal(err)
		}
	}
	upisi(3*time.Hour, 330, models.ReadingSourceManual)
	upisi(time.Hour, 950, models.ReadingSourceImport)

	// 1. Prepoznati kvar (B): preskače 950 cm i vraća ručno 330 cm
	kv := mjerilaPoLetviRazdoblje{
		razdoblje: map[string][]plato.Kvar{
			st.Code: {{Vrsta: plato.Zaglavljen, Od: sad.Add(-2 * time.Hour), Do: sad, Cm: 950, Traje: true}},
		},
	}
	h.SetProvjeraKvara(func() *service.ProvjeraKvara {
		return service.NovaProvjeraKvara(kv, nil, nil)
	})
	if v, _, err := zadnjeOcitanje(ctx, h, st); err != nil || v == nil || v.Cm != 330 {
		t.Fatalf("uz prepoznati kvar: %+v, očekivano 330", v)
	}

	// 2. Greška provjere (C) uz uređaj: ne uzima neprovjerenu vrijednost, pada na arhivu
	kvErr := mjerilaPoLetviRazdoblje{err: map[string]error{st.Code: errors.New("arhiva")}}
	h.SetProvjeraKvara(func() *service.ProvjeraKvara {
		return service.NovaProvjeraKvara(kvErr, nil, nil)
	})
	if v, _, err := zadnjeOcitanje(ctx, h, st); err != nil || v != nil {
		t.Fatalf("uz grešku provjere: %+v, očekivano nil", v)
	}
	if v, _, err := zadnjeLetve(ctx, h, arh, st); err != nil || v == nil || !strings.HasPrefix(v.Izvor, "arhiva") {
		t.Fatalf("zadnjeLetve uz grešku provjere: %+v", v)
	}

	// 3. Najnovije je ručno (335 cm): prolazi i kad provjera kvara ne radi
	upisi(10*time.Minute, 335, models.ReadingSourceManual)
	if v, _, err := zadnjeOcitanje(ctx, h, st); err != nil || v == nil || v.Cm != 335 {
		t.Fatalf("najnovije ručno uz grešku provjere: %+v, očekivano 335", v)
	}
}

// Dani niza: najviši i najniži po našem danu, do zadanog trenutka; zadnji
// put na razini prekida dan bez podataka
func TestZadnjiPutRazine(t *testing.T) {
	tocka := func(m time.Month, d, h int, v float64) models.HidroTocka {
		return models.HidroTocka{Kad: danPovijesti(m, d).Add(time.Duration(h) * time.Hour).UTC(), Vrijednost: v}
	}
	dani := daniNiza([]models.HidroTocka{tocka(1, 1, 0, 10), tocka(1, 1, 23, 30), tocka(1, 2, 5, 50),
		tocka(1, 4, 1, 60), tocka(1, 5, 1, 70)}, time.Time{})
	if len(dani) != 4 || dani[0].min != 10 || dani[0].max != 30 || !dani[0].dan.Equal(danPovijesti(1, 1)) {
		t.Fatalf("dani: %+v", dani)
	}
	if d := daniNiza([]models.HidroTocka{tocka(1, 1, 0, 10), tocka(1, 2, 0, 20)}, danPovijesti(1, 1).Add(time.Hour)); len(d) != 1 {
		t.Errorf("do trenutka: %+v", d)
	}
	// 4. i 5. 1. su na razini, 3. 1. nema podataka: niz počinje 4. 1., prije
	// toga 2. 1.
	if z := zadnjiPut(dani, 50, false); !z.SadaJest || !z.Od.Equal(danPovijesti(1, 4)) || !z.Kad.Equal(danPovijesti(1, 2)) || z.Cm != 50 {
		t.Errorf("iznad 50: %+v", z)
	}
	if z := zadnjiPut(dani, 5, false); !z.SadaJest || !z.Od.Equal(danPovijesti(1, 4)) || !z.Ima {
		t.Errorf("iznad 5 (prekid dana): %+v", z)
	}
	if z := zadnjiPut(dani, 100, false); z.SadaJest || z.Ima || !z.DoDana.Equal(danPovijesti(1, 5)) {
		t.Errorf("nikad iznad 100: %+v", z)
	}
	if z := zadnjiPut(dani, 20, true); z.SadaJest || !z.Ima || !z.Kad.Equal(danPovijesti(1, 1)) || z.Cm != 10 {
		t.Errorf("ispod 20: %+v", z)
	}
	if z := zadnjiPut(nil, 20, true); z.Ima || z.SadaJest || !z.DoDana.IsZero() {
		t.Errorf("prazan niz: %+v", z)
	}
	if z := zadnjiPutovi(dani, 20, ""); len(z) != 2 || z[0].Ispod || !z[1].Ispod {
		t.Errorf("oba smjera: %+v", z)
	}
}

// Uzdužni profil za pomoćnika je profil sa stranice Prognoze: isti vodotok,
// iste letve nizvodno, isto jutro, nula i vrijednosti u terminima; ime
// vodotoka bez obzira na velika slova i kvačice
func TestProfilZaPomocnika(t *testing.T) {
	h := rukovateljSProfilom(t)
	s := &Server{prognoze: h.citacBaze(), prognozeH: h}
	ctx := context.Background()
	p, err := s.PrognozePomocnika().Profil(ctx, " brodska RIJEKA ", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	stranica := h.podaci(httptest.NewRequest(http.MethodGet, "/prognoze", nil), "")
	if len(stranica.Profili) != 1 {
		t.Fatalf("stranica: %d profila", len(stranica.Profili))
	}
	sp := stranica.Profili[0]
	if p.Voda != sp.Ime || p.Jutro != sp.JutroOpis || p.Nula != sp.NulaKratko || p.Pad != sp.Pad ||
		len(p.Termini) != len(stranica.Termini) || p.Izdanje.Izdano.IsZero() || p.Izdanje.Nacin == "" {
		t.Errorf("profil: %+v, stranica %+v", p, sp)
	}
	for i, tm := range stranica.Termini {
		if p.Termini[i].Oznaka != tm.Oznaka || p.Termini[i].Doseg != tm.Doseg ||
			!p.Termini[i].Kad.Equal(p.Izdanje.Izdano.Add(time.Duration(tm.Doseg)*time.Hour)) {
			t.Errorf("termin %d: %+v, stranica %+v", i, p.Termini[i], tm)
		}
	}
	if len(p.Letve) != 2 || p.Letve[0].Sifra != "belisce" || p.Letve[1].Sifra != "donji-miholjac" {
		t.Fatalf("letve: %+v", p.Letve)
	}
	for i, l := range sp.Letve {
		pl := p.Letve[i]
		if pl.Sifra != l.Letva || pl.Rkm != l.Rkm || pl.JutroCm != l.JutroCm || pl.NulaCm != l.UobicajenoCm ||
			pl.Razina != l.Razina || len(pl.Termini) != len(l.Cm) {
			t.Errorf("letva %d: %+v, stranica %+v", i, pl, l)
		}
		for d, cm := range l.Cm {
			if pl.Termini[d].Cm != cm {
				t.Errorf("letva %s, doseg %d: %v, stranica %v", l.Letva, d, pl.Termini[d].Cm, cm)
			}
		}
	}

	_, err = s.PrognozePomocnika().Profil(ctx, "Dunav", time.Time{})
	if !errors.Is(err, pomocnik.ErrNemaProfila) || !strings.Contains(err.Error(), "Brodska rijeka") {
		t.Errorf("nepoznat vodotok: %v", err)
	}
	if _, err := s.PrognozePomocnika().Profil(ctx, "Brodska rijeka", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)); !errors.Is(err, pomocnik.ErrBezIzdanja) {
		t.Errorf("sat bez izdanja: %v", err)
	}
	if _, err := (&Server{}).PrognozePomocnika().Profil(ctx, "Brodska rijeka", time.Time{}); !errors.Is(err, errBezBazePrognoza) {
		t.Errorf("bez baze prognoza: %v", err)
	}
	if _, err := profilVodotoka(nil, "Drava"); !errors.Is(err, errBezProfila) {
		t.Errorf("izdanje bez profila: %v", err)
	}
	var nema *pomocnik.GreskaUpita
	if _, err := profilVodotoka(nil, "Drava"); !errors.As(err, &nema) || !strings.Contains(err.Error(), "dvije letve") {
		t.Errorf("bez profila mora ići modelu kao poruka, ne kao kvar: %v", err)
	}
}

// Letva profila za pomoćnika: točka ušća se preskače, a vrijednost bez
// granica prognoze (sada) ima raspon jednak vrijednosti
func TestLetvaUzduznog(t *testing.T) {
	l := letvaUzduznog(LetvaProfila{Letva: "p", Naziv: "P", Rkm: 10, JutroCm: 100, UobicajenoCm: 90,
		Cm: map[int]float64{0: 101, 12: 110}, Granice: map[int][2]float64{12: {105, 115}}})
	if l.Termini[0] != (pomocnik.VrijednostTermina{Cm: 101, Dolje: 101, Gore: 101}) ||
		l.Termini[12] != (pomocnik.VrijednostTermina{Cm: 110, Dolje: 105, Gore: 115}) {
		t.Errorf("termini: %+v", l.Termini)
	}
	if l.SadaKad != nil || l.SadaRacunCm != nil {
		t.Errorf("izmjereno u satu izdanja: %v %v", l.SadaKad, l.SadaRacunCm)
	}
	// letva koja u satu izdanja nije izmjerena nosi vrijeme mjerenja i izračunati broj
	kad := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	l = letvaUzduznog(LetvaProfila{Letva: "p", Cm: map[int]float64{0: 58}, sadaKad: kad, sadaRacun: new(94.0)})
	if l.SadaKad == nil || !l.SadaKad.Equal(kad) || *l.SadaRacunCm != 94 {
		t.Errorf("nije izmjereno: %v %v", l.SadaKad, l.SadaRacunCm)
	}
}

// Letva profila kojoj u „sada” nije mjerenje nema faze obrane od tog broja,
// oblačić kaže da nije izmjereno, a alat dobiva razlog. Letve i brojevi su
// izmišljeni.
func TestProfilSadaBezMjerenja(t *testing.T) {
	kota, prag := 80.0, 200
	postaje := map[string]models.Station{}
	for kod, km := range map[string]string{"x-gornja": "rkm 200,0", "x-donja": "rkm 100,0"} {
		postaje[kod] = models.Station{ID: uuid.New(), Code: kod, Name: "Letva " + kod, Watercourse: "Primjerica",
			WatercourseCode: "primjerica", Stationing: km, ZeroDatum: &kota, Prep: models.Threshold{Cm: &prag}}
	}
	izdano := time.Date(2026, 10, 12, 5, 0, 0, 0, time.UTC)
	letve := []PregledLetve{
		{Letva: "x-gornja", Sada: map[string]float64{"vodostaj": 1400}, BezMjerenja: BezMjerenjaKvar},
		{Letva: "x-donja", Sada: map[string]float64{"vodostaj": 300}},
	}
	jutro := Jutro{Cm: map[string]float64{"x-gornja": 120, "x-donja": 280}}
	nula := NulaProfila{Cm: map[string]float64{"x-gornja": 110, "x-donja": 270}}
	profili := uzduzniProfili(postaje, letve, map[string]nizPrikaza{}, izdano, nil, nil, nil, nula, jutro, nil)
	if len(profili) != 1 {
		t.Fatalf("%d profila", len(profili))
	}
	var gornja, donja *LetvaProfila
	for i := range profili[0].Letve {
		switch l := &profili[0].Letve[i]; l.Letva {
		case "x-gornja":
			gornja = l
		case "x-donja":
			donja = l
		}
	}
	if gornja == nil || donja == nil {
		t.Fatalf("letve profila: %+v", profili[0].Letve)
	}
	if gornja.Razina != "" || gornja.SadaBezMjerenja != BezMjerenjaKvar || donja.Razina != "prep" || donja.SadaBezMjerenja != "" {
		t.Errorf("razina %q/%q, bez %q/%q", gornja.Razina, donja.Razina, gornja.SadaBezMjerenja, donja.SadaBezMjerenja)
	}
	var n nizProfila
	if err := json.Unmarshal([]byte(profili[0].Niz), &n); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(n.Bez, "nije izmjereno: "+BezMjerenjaKvar) || !slices.Contains(n.Bez, "") {
		t.Errorf("oblačić: %q", n.Bez)
	}
	if l := letvaUzduznog(*gornja); l.BezMjerenja != BezMjerenjaKvar || l.Razina != "" {
		t.Errorf("za alat: %+v", l)
	}
	// bez ijedne takve letve niza nema
	letve[0].BezMjerenja = ""
	if p := uzduzniProfili(postaje, letve, map[string]nizPrikaza{}, izdano, nil, nil, nil, nula, jutro, nil); strings.Contains(string(p[0].Niz), `"bez"`) {
		t.Errorf("niz bez letve bez mjerenja: %s", p[0].Niz)
	}
}

// Letva profila čija prognoza polazi od očitanja iz kvara: oblačić to kaže
// („prognoza polazi od …”), pa razlog dobiva i alat; letva čiji je broj
// izračunat iz uzvodnih letvi razloga nema. Letve i brojevi su izmišljeni.
func TestProfilRacunIzKvaraZaAlat(t *testing.T) {
	kota := 80.0
	postaje := map[string]models.Station{}
	for kod, km := range map[string]string{"x-gornja": "rkm 200,0", "x-donja": "rkm 100,0"} {
		postaje[kod] = models.Station{ID: uuid.New(), Code: kod, Name: "Letva " + kod, Watercourse: "Primjerica",
			WatercourseCode: "primjerica", Stationing: km, ZeroDatum: &kota}
	}
	izdano := time.Date(2026, 10, 12, 5, 0, 0, 0, time.UTC)
	letve := []PregledLetve{
		{Letva: "x-gornja", Sada: map[string]float64{"vodostaj": 120}, SadaKad: izdano.Add(-3 * time.Hour),
			Izracunato: map[string]float64{"vodostaj": 1400}, PolaziOdKvara: BezMjerenjaKvar},
		{Letva: "x-donja", Sada: map[string]float64{"vodostaj": 300}, SadaKad: izdano.Add(-2 * time.Hour),
			Izracunato: map[string]float64{"vodostaj": 305}},
	}
	jutro := Jutro{Cm: map[string]float64{"x-gornja": 120, "x-donja": 280}}
	nula := NulaProfila{Cm: map[string]float64{"x-gornja": 110, "x-donja": 270}}
	profili := uzduzniProfili(postaje, letve, map[string]nizPrikaza{}, izdano, nil, nil, nil, nula, jutro, nil)
	if len(profili) != 1 {
		t.Fatalf("%d profila", len(profili))
	}
	za := map[string]pomocnik.LetvaUzduznog{}
	for _, l := range profili[0].Letve {
		za[l.Letva] = letvaUzduznog(l)
		if l.Letva == "x-gornja" && l.SadaIzracunato != "prognoza polazi od 1.400 cm, "+BezMjerenjaKvar {
			t.Errorf("oblačić gornje: %q", l.SadaIzracunato)
		}
	}
	if g := za["x-gornja"]; g.RacunIzKvara != BezMjerenjaKvar || g.SadaRacunCm == nil || *g.SadaRacunCm != 1400 {
		t.Errorf("gornja za alat: razlog %q, broj %v", g.RacunIzKvara, g.SadaRacunCm)
	}
	if d := za["x-donja"]; d.RacunIzKvara != "" || d.SadaRacunCm == nil || *d.SadaRacunCm != 305 {
		t.Errorf("donja za alat: razlog %q, broj %v", d.RacunIzKvara, d.SadaRacunCm)
	}
}
