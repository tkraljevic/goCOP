package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Vodostaj izvan računa (Odluke (19. 12. 2026.)): nepouzdano očitanje na
// letvi Primjerovo ostaje u povijesti uz sivu značku vrste, ali vrh
// stranice, stadij, graf i redak popisa Očitanja idu iz zadnjeg pouzdanog.
// Brojevi su izmišljeni; pragovi su 300/500/650/800.
func TestNepouzdanoNaStraniciLetveIPopisu(t *testing.T) {
	p := novaPostavaKvara(t, kvaroviZadani{stanje: map[string]*plato.Kvar{}, sifre: map[string]string{}})
	ctx := context.Background()
	prag := func(v int) models.Threshold { return models.Threshold{Cm: &v} }
	st := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo",
		Prep: prag(300), Regular: prag(500), Emergency: prag(650), State: prag(800)}
	if err := p.stanice.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	pocetak := time.Now().Add(-4 * time.Hour).Truncate(time.Minute)
	for i, o := range []struct {
		cm    int
		vrsta string
	}{{100, ""}, {120, ""}, {820, models.BiljeskaNepouzdano}} {
		v := o.cm
		if err := p.ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: pocetak.Add(time.Duration(i) * time.Hour),
			LevelCm: &v, Source: models.ReadingSourceManual, VrstaBiljeske: o.vrsta}); err != nil {
			t.Fatal(err)
		}
	}
	id := st.ID.String()
	samo := &models.Station{ID: uuid.New(), Code: "samo-nepouzdano", Name: "Samo nepouzdano"}
	if err := p.stanice.CreateStation(ctx, samo); err != nil {
		t.Fatal(err)
	}
	v := 777
	if err := p.ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: samo.ID.String(), MeasuredAt: pocetak,
		LevelCm: &v, Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaNepouzdano}); err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest(http.MethodGet, "/readings/station/"+id, nil)
	r.SetPathValue("id", id)
	admin := &models.User{ID: uuid.New(), FullName: "Uprava", IsGlobalAdmin: true, IsActive: true}
	data, _, ok := p.h.podaciOcitanja(httptest.NewRecorder(), zahtjevSKorisnikom(r, admin, &models.UserPermissions{IsGlobalAdmin: true, User: *admin}))
	if !ok || data.Latest == nil || *data.Latest.LevelCm != 120 || data.Latest.Phase != models.PhaseNormal {
		t.Fatalf("vrh stranice: %+v", data.Latest)
	}
	if len(data.Readings) != 3 || data.Readings[0].Phase != models.PhaseUnknown || *data.Readings[0].LevelCm != 820 {
		t.Errorf("povijest: %+v", data.Readings)
	}
	if data.Chart == nil {
		t.Fatal("stranica letve nema grafa")
	}
	for _, tocka := range data.Chart.Points {
		if tocka.Level == 820 {
			t.Error("nepouzdano očitanje je na crti grafa")
		}
	}
	if len(data.Chart.Points) != 2 {
		t.Errorf("točaka na grafu %d, želim 2", len(data.Chart.Points))
	}

	stranica := zoviKao(t, p.mux, "/readings/station/"+id)
	if !strings.Contains(stranica, `<div class="letva-vodostaj">
        120 cm`) || !strings.Contains(stranica, `data-izvan-racuna>nepouzdano očitanje</span>`) {
		t.Error("stranica letve: vrh nije zadnje pouzdano ili nema sive značke")
	}
	popis := zoviKao(t, p.mux, "/readings")
	if !strings.Contains(popis, `data-izvan-stadija>nepouzdano očitanje</span>`) || !strings.Contains(popis, `<span class="ocitanja-vrijednost">120 cm</span>`) ||
		strings.Contains(popis, "Izvanredno stanje") {
		t.Error("popis Očitanja: vrijednost, stadij ili siva značka nisu iz pravila")
	}
	// letva samo s nepouzdanim: opis kaže kad je i koliko, a ne da očitanja nema
	if !strings.Contains(popis, ` · 777 cm</span>`) || strings.Contains(popis, "Još nema očitanja") {
		t.Error("popis Očitanja: letva samo s nepouzdanim očitanjem")
	}
}

// Redak popisa i značka: vrsta bilješke kad je ona razlog, inače kvaliteta;
// bez očitanja izvan računa ništa.
func TestIzvanStadijaURetku(t *testing.T) {
	sad := time.Date(2026, 12, 19, 20, 0, 0, 0, models.Zagreb)
	kad := time.Date(2026, 12, 19, 7, 0, 0, 0, models.Zagreb)
	for _, s := range []struct {
		ime          string
		rd           *models.Reading
		znacka, opis string
	}{
		{"bez očitanja", nil, "", ""},
		{"bez vodostaja", &models.Reading{Source: models.ReadingSourceManual}, "", ""},
		{"procjena", &models.Reading{LevelCm: cm(700), Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaProcjena, MeasuredAt: kad},
			"procjena, nije očitano", "07:00 · 700 cm"},
		{"sumnjivo", &models.Reading{LevelCm: cm(700), Source: models.ReadingSourceManual, Quality: models.QualityUncertain, MeasuredAt: kad},
			models.QualityLabel(models.QualityUncertain), "07:00 · 700 cm"},
	} {
		if z, o := izvanStadijaURetku(s.rd, sad); z != s.znacka || o != s.opis {
			t.Errorf("%s: %q, %q", s.ime, z, o)
		}
	}
	g := models.GaugeSummary{Name: "Primjerovo", IzvanStadija: &models.Reading{LevelCm: cm(700), Source: models.ReadingSourceManual,
		VrstaBiljeske: models.BiljeskaNepouzdano, MeasuredAt: kad}}
	if r := redakOcitanja(g, ProtokLetve{}, ZnakLetve{}, sad); r.IzvanStadija != "nepouzdano očitanje" || r.IzvanStadijaZa != "07:00 · 700 cm" || r.Vrijed != "" {
		t.Errorf("redak letve bez pouzdanog: %+v", r)
	}
}

// Stadij povijesti i vrh stranice preskaču vodostaj izvan računa; bez
// ijednog pouzdanog vrha nema.
func TestPostaviFazeIZaglavlje(t *testing.T) {
	ocitanja := []models.Reading{
		{LevelCm: cm(820), Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaNepouzdano},
		{LevelCm: cm(120), Source: models.ReadingSourceManual},
	}
	postaviFaze(ocitanja, func(*int) models.DefensePhase { return models.PhaseState })
	if ocitanja[0].Phase != models.PhaseUnknown || ocitanja[1].Phase != models.PhaseState {
		t.Errorf("faze %s, %s", ocitanja[0].Phase, ocitanja[1].Phase)
	}
	if z := zadnjeZaZaglavlje(ocitanja); z == nil || *z.LevelCm != 120 {
		t.Errorf("zaglavlje %+v", z)
	}
	if z := zadnjeZaZaglavlje(ocitanja[:1]); z != nil {
		t.Errorf("samo nepouzdano: zaglavlje %+v", z)
	}
}

// Karta letava i sadašnji vodostaj za pomoćnika uzimaju zadnji vodostaj u
// računu: nepouzdano očitanje iza Anina i Perina preskače se, a letva samo s nepouzdanim nema vodostaja.
// Greška baze ostavlja kartu bez vodostaja.
func TestZadnjeNaKarti(t *testing.T) {
	o := novaOkolinaPrava(t)
	ctx := context.Background()
	sh := &StationsHandler{readingService: o.h.readingService}
	nepouzdano := func(letva string) {
		t.Helper()
		v := 777
		if err := o.ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: letva, MeasuredAt: time.Now().Add(-time.Minute),
			LevelCm: &v, Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaNepouzdano}); err != nil {
			t.Fatal(err)
		}
	}
	nepouzdano(o.st.ID.String())
	if item := sh.stationMapItem(ctx, *o.st); item.LatestLevel != "+101 cm" {
		t.Errorf("karta: zadnji vodostaj %q", item.LatestLevel)
	}
	if v, _, err := zadnjeOcitanje(ctx, sh, *o.st); err != nil || v == nil || v.Cm != 101 {
		t.Errorf("sadašnji vodostaj za pomoćnika %+v", v)
	}
	samo := &models.Station{ID: uuid.New(), Code: "samo-nepouzdano", Name: "Samo nepouzdano"}
	if err := o.stanice.CreateStation(ctx, samo); err != nil {
		t.Fatal(err)
	}
	nepouzdano(samo.ID.String())
	if rs, err := sh.zadnjeNaKarti(ctx, samo.ID.String()); err != nil || rs != nil {
		t.Errorf("samo nepouzdano: %+v, %v", rs, err)
	}
	o.baza.Close()
	if item := sh.stationMapItem(ctx, *o.st); item.LatestLevel != "" {
		t.Errorf("zatvorena baza: %q", item.LatestLevel)
	}
}

// Voda preko letve stoji na vrhu stranice letve i u popisu Očitanja kao
// zadnji vodostaj sa stadijem i značkom vrste, ali nije na crti grafa.
func TestVodaPrekoLetveNaStraniciIPopisu(t *testing.T) {
	p := novaPostavaKvara(t, kvaroviZadani{stanje: map[string]*plato.Kvar{}, sifre: map[string]string{}})
	ctx := context.Background()
	prag := func(v int) models.Threshold { return models.Threshold{Cm: &v} }
	st := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo",
		Prep: prag(300), Regular: prag(500), Emergency: prag(650), State: prag(800)}
	if err := p.stanice.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	pocetak := time.Now().Add(-4 * time.Hour).Truncate(time.Minute)
	for i, o := range []struct {
		cm    int
		vrsta string
	}{{100, ""}, {120, ""}, {820, models.BiljeskaIznad}} {
		v := o.cm
		if err := p.ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: pocetak.Add(time.Duration(i) * time.Hour),
			LevelCm: &v, Source: models.ReadingSourceManual, VrstaBiljeske: o.vrsta}); err != nil {
			t.Fatal(err)
		}
	}
	id := st.ID.String()
	r := httptest.NewRequest(http.MethodGet, "/readings/station/"+id, nil)
	r.SetPathValue("id", id)
	admin := &models.User{ID: uuid.New(), FullName: "Uprava", IsGlobalAdmin: true, IsActive: true}
	data, _, ok := p.h.podaciOcitanja(httptest.NewRecorder(), zahtjevSKorisnikom(r, admin, &models.UserPermissions{IsGlobalAdmin: true, User: *admin}))
	if !ok || data.Latest == nil || *data.Latest.LevelCm != 820 || data.Latest.Phase != models.PhaseState {
		t.Fatalf("vrh stranice: %+v", data.Latest)
	}
	if data.Chart == nil || len(data.Chart.Points) != 2 {
		t.Errorf("graf: %+v", data.Chart)
	}
	sh := &StationsHandler{readingService: p.h.readingService}
	if item := sh.stationMapItem(ctx, *st); item.LatestLevel != "+820 cm" {
		t.Errorf("karta: zadnji vodostaj %q", item.LatestLevel)
	}
	if v, _, err := zadnjeOcitanje(ctx, sh, *st); err != nil || v == nil || v.Cm != 820 {
		t.Errorf("sadašnji vodostaj za pomoćnika %+v", v)
	}
	znacka := `data-vrsta-zadnjeg>voda preko letve</span>`
	if stranica := zoviKao(t, p.mux, "/readings/station/"+id); !strings.Contains(stranica, znacka) {
		t.Error("vrh stranice letve nema značke „voda preko letve”")
	}
	popis := zoviKao(t, p.mux, "/readings")
	if !strings.Contains(popis, znacka) || !strings.Contains(popis, `<span class="ocitanja-vrijednost">820 cm</span>`) || !strings.Contains(popis, "Izvanredno stanje") {
		t.Error("popis Očitanja: voda preko letve bez stadija ili značke")
	}
}
