package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Karta letava pokazuje znak i razlog kvara uz zadnji vodostaj uređaja u kvaru,
// čekanju ručnog očitanja ili kad se kvar ne da provjeriti; ručno očitanje
// ostaje bez znaka i kad je uređaj u kvaru.
func TestKartaLetavaZnakKvaraUredjaja(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "karta-kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	auth := service.NewAuthService(userRepo, repository.NewSessionRepository(baza))
	users := service.NewUserService(userRepo, auth, service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	sekcije := service.NewSectionService(sectionRepo, service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	readings := service.NewReadingService(readingRepo, stationRepo, repository.NewStructureRepository(baza, rec), sekcije, users)
	moduli := service.NewModuleService(repository.NewModuleRepository(baza, rec))
	s, err := NewServer("", auth, users, sekcije, nil, service.NewStationService(stationRepo, sekcije, service.NewSSEBroker()), nil, nil,
		readings, nil, moduli, nil, nil, nil, SupportContact{}, nil, nil, nil, rec, nil)
	if err != nil {
		t.Fatal(err)
	}

	sad := time.Date(2026, 10, 25, 12, 0, 0, 0, models.Zagreb)
	sat := sad.Truncate(time.Hour)
	lat, lon := 45.5, 18.5
	stvori := func(sifra, naziv string) *models.Station {
		st := &models.Station{ID: uuid.New(), Code: sifra, Name: naziv, Watercourse: "Izmišljena rijeka", Latitude: &lat, Longitude: &lon}
		if err := stationRepo.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	luka := stvori("primjerska-luka", "Primjerska Luka")
	brod := stvori("primjerski-brod", "Primjerski Brod")
	plicak := stvori("primjerski-plicak", "Primjerski Plićak")
	cekac := stvori("primjerski-cekac", "Primjerski Čekač")
	neprovjeren := stvori("primjerski-neprovjeren", "Primjerski Neprovjeren")
	rucni := stvori("primjerski-rucni", "Primjerski Ručni")
	dobar := stvori("primjerski-dobar", "Primjerski Dobar")
	bez := &models.Station{ID: uuid.New(), Code: "primjerski-bez", Name: "Primjerski Bez", Latitude: &lat, Longitude: &lon}
	if err := stationRepo.CreateStation(ctx, bez); err != nil {
		t.Fatal(err)
	}

	upisi := func(st *models.Station, izvor string, kad time.Time, cm int) {
		v := cm
		rd := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad, LevelCm: &v, Source: izvor, Origin: "izvor.primjer"}
		if izvor == models.ReadingSourceManual {
			rd.Origin = ""
			if err := readingRepo.Create(ctx, &rd); err != nil {
				t.Fatal(err)
			}
			return
		}
		if _, err := readingRepo.ImportBatch(ctx, []models.Reading{rd}); err != nil {
			t.Fatal(err)
		}
	}
	for _, st := range []*models.Station{luka, brod, plicak, cekac, neprovjeren, dobar} {
		upisi(st, models.ReadingSourceImport, sat.Add(-time.Hour), 310)
	}
	upisi(rucni, models.ReadingSourceManual, sat.Add(-time.Hour), 320)

	kvarRepo := repository.NewKvarUredjajaRepository(baza, rec)
	for _, sifra := range []string{luka.Code, rucni.Code} {
		if err := kvarRepo.Oznaci(ctx, &models.KvarUredjaja{Letva: sifra, Od: sat.Add(-3 * time.Hour), Oznacio: "Ana Anić", Razlog: "uređaj stoji"}, sad); err != nil {
			t.Fatal(err)
		}
	}
	kv := mjerilaPoLetvi{
		stanje: map[string]*plato.Kvar{
			brod.Code:   {Vrsta: plato.Zaglavljen, Od: sat.Add(-2 * time.Hour), Cm: 310, Traje: true},
			plicak.Code: {Vrsta: plato.Zaglavljen, Od: sat.Add(-2 * time.Hour), Cm: 310, Traje: true, NaDnu: true},
		},
		err: map[string]error{
			neprovjeren.Code: errors.New("arhiva se ne da pročitati"),
		},
	}
	cekanje := cekanjePoLetvi{po: map[string]models.CekanjeRucnog{
		cekac.Code: {Od: sat.Add(-2 * time.Hour), Stanje: models.CekaDrugoRucno},
	}}
	prov := service.NovaProvjeraKvara(kv, kvarRepo.ZaLetvu, cekanje).UzPopise(kvarRepo.PoLetvama, readingRepo)
	s.SetProvjeraKvara(prov)
	s.SetKarta("https://tile.openstreetmap.org/{z}/{x}/{y}.png", "© OpenStreetMap", 18)

	hash, err := auth.HashPassword("probna-lozinka-uprave")
	if err != nil {
		t.Fatal(err)
	}
	if err := userRepo.CreateUser(&models.User{Username: "uprava", FullName: "Uprava", PasswordHash: hash, IsActive: true, IsGlobalAdmin: true,
		OrgType: models.OrgHrvatskeVode}, nil); err != nil {
		t.Fatal(err)
	}
	sesija, _, err := auth.Login("uprava", "probna-lozinka-uprave", "192.168.1.50", "test")
	if err != nil {
		t.Fatal(err)
	}

	zovi := func(put string) string {
		req := izravno(httptest.NewRequest(http.MethodGet, put, nil))
		req.AddCookie(&http.Cookie{Name: imeKolacicaSesije, Value: sesija.ID.String()})
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d", put, w.Code)
		}
		return w.Body.String()
	}

	// 1. Karta svih letava (/stations?view=map)
	body := zovi("/stations?view=map")
	marker := `class="karta-postaje-podaci">`
	i := strings.Index(body, marker)
	if i < 0 {
		t.Fatal("nedostaju podaci karte letava")
	}
	raw := body[i+len(marker):]
	raw = raw[:strings.Index(raw, "</script>")]
	var stavke []map[string]any
	if err := json.Unmarshal([]byte(raw), &stavke); err != nil {
		t.Fatalf("JSON karte: %v", err)
	}
	poSifri := map[string]map[string]any{}
	for _, st := range stavke {
		poSifri[fmt.Sprint(st["code"])] = st
	}
	ocekivano := map[string]string{
		luka.Code:        "Mjerni uređaj je u kvaru.",
		brod.Code:        "Mjerni uređaj je vjerojatno u kvaru.",
		plicak.Code:      "Voda je vjerojatno ispod dosega mjernog uređaja.",
		cekac.Code:       "Mjerni uređaj čeka ručno očitanje.",
		neprovjeren.Code: "Kvar mjernog uređaja nije provjeren.",
		rucni.Code:       "",
		dobar.Code:       "",
		bez.Code:         "",
	}
	for sifra, want := range ocekivano {
		st, ima := poSifri[sifra]
		if !ima {
			t.Fatalf("nedostaje letva %s na karti", sifra)
		}
		got, _ := st["latest_fault"].(string)
		if got != want {
			t.Errorf("%s: latest_fault = %q, očekivano %q", sifra, got, want)
		}
	}

	// 2. Pojedinačna kartica letve (/stations/{id}) također nosi isti znak
	detalj := zovi("/stations/" + luka.ID.String())
	dMarker := `class="karta-letva-podaci">`
	j := strings.Index(detalj, dMarker)
	if j < 0 {
		t.Fatal("nedostaju podaci karte na kartici letve")
	}
	dRaw := detalj[j+len(dMarker):]
	dRaw = dRaw[:strings.Index(dRaw, "</script>")]
	var jedan map[string]any
	if err := json.Unmarshal([]byte(dRaw), &jedan); err != nil {
		t.Fatalf("JSON kartice letve: %v", err)
	}
	if got, _ := jedan["latest_fault"].(string); got != "Mjerni uređaj je u kvaru." {
		t.Errorf("kartica letve: latest_fault = %q, očekivano %q", got, "Mjerni uređaj je u kvaru.")
	}
}

// Protok iz HQ krivulje arhive na karti pokriva unutar raspona, izvan raspona
// i letvu bez krivulje.
func TestProtokIzArhiveNaKarti(t *testing.T) {
	ctx := context.Background()
	h := NewStationsHandler(nil, nil)
	sat := time.Date(2026, 10, 25, 11, 0, 0, 0, models.Zagreb)
	uRasponu, izvan := 150, 320
	if got := h.protokIzArhiveNaKarti(ctx, "primjerovo", models.Reading{MeasuredAt: sat, LevelCm: &uRasponu}); got != "" {
		t.Fatalf("bez arhive: %q", got)
	}
	arh := arhivaPrimjerova(t)
	h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	if got := h.protokIzArhiveNaKarti(ctx, "nepostojeca", models.Reading{MeasuredAt: sat, LevelCm: &uRasponu}); got != "" {
		t.Fatalf("bez krivulje: %q", got)
	}
	if got := h.protokIzArhiveNaKarti(ctx, "primjerovo", models.Reading{MeasuredAt: sat, LevelCm: &uRasponu}); !strings.Contains(got, "m³/s (izračunato)") || strings.Contains(got, UpozorenjeIzvanKrivulje) {
		t.Fatalf("u rasponu: %q", got)
	}
	if got := h.protokIzArhiveNaKarti(ctx, "primjerovo", models.Reading{MeasuredAt: sat, LevelCm: &izvan}); !strings.Contains(got, UpozorenjeIzvanKrivulje) {
		t.Fatalf("izvan raspona: %q", got)
	}
	arh.Close()
	if got := h.protokIzArhiveNaKarti(ctx, "primjerovo", models.Reading{MeasuredAt: sat, LevelCm: &uRasponu}); got != "" {
		t.Fatalf("zatvorena arhiva: %q", got)
	}
}

type mjerilaPoLetvi struct {
	stanje map[string]*plato.Kvar
	err    map[string]error
}

func (m mjerilaPoLetvi) Stanje(_ context.Context, sifra string) (*plato.Kvar, error) {
	return m.stanje[sifra], m.err[sifra]
}

func (m mjerilaPoLetvi) KvaroviRazdoblja(_ context.Context, sifra string, _, _ time.Time) ([]plato.Kvar, error) {
	if err := m.err[sifra]; err != nil {
		return nil, err
	}
	if k := m.stanje[sifra]; k != nil {
		return []plato.Kvar{*k}, nil
	}
	return nil, nil
}

func (m mjerilaPoLetvi) Izuzeta(context.Context, string) bool { return false }

type cekanjePoLetvi struct {
	po  map[string]models.CekanjeRucnog
	err map[string]error
}

func (c cekanjePoLetvi) CekanjeRucnog(_ context.Context, sifra string, _ time.Time) (models.CekanjeRucnog, error) {
	if err := c.err[sifra]; err != nil {
		return models.CekanjeRucnog{}, err
	}
	return c.po[sifra], nil
}

// Provjera funkcije stationMapPopup u web/static/js/app.js kroz node: znak i
// razlog kvara stoje uz vodostaj kad je latest_fault zadan, bez HTML injekcije,
// a bez kvara oblačić ostaje čist.
func TestStationMapPopupKvarJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan")
	}
	b, err := fs.ReadFile(webassets.Files, "static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	od := strings.Index(js, "function escapeHtml(")
	do := strings.Index(js, "\n// Ikona letve na kartama letvi:")
	if od < 0 || do <= od {
		t.Fatal("nije nađen odsječak stationMapPopup u app.js")
	}
	proba := js[od:do] + `
const greske = [];
const ima = (opis, s, dio) => { if (!s.includes(dio)) greske.push(opis + ": nedostaje " + JSON.stringify(dio) + " u " + s); };
const nema = (opis, s, dio) => { if (s.includes(dio)) greske.push(opis + ": ne smije imati " + JSON.stringify(dio)); };

const osnovna = { name: "Primjerska Luka", detail_url: "/stations/1", latest_level: "+310 cm", latest_time: "25.10. 11:00" };
const bez = stationMapPopup(osnovna, false);
ima("bez kvara ima vodostaj", bez, "+310 cm");
nema("bez kvara nema znaka", bez, "data-znak-kvara");
nema("bez kvara nema klase kvara", bez, "karta-popup-kvar");

const sKvarom = stationMapPopup({ ...osnovna, latest_fault: "Mjerni uređaj je u kvaru." }, false);
ima("s kvarom ima znak", sKvarom, "data-znak-kvara");
ima("s kvarom ima ikonu", sKvarom, "triangle-alert");
ima("s kvarom ima razlog", sKvarom, "Mjerni uređaj je u kvaru.");

const detalj = stationMapPopup({ ...osnovna, latest_fault: "Voda je vjerojatno ispod dosega mjernog uređaja." }, true);
ima("hideDetails čuva znak", detalj, "Voda je vjerojatno ispod dosega mjernog uređaja.");
nema("hideDetails skriva gumb", detalj, "Prikaži detalje postaje");

const xss = stationMapPopup({ ...osnovna, latest_fault: '<img src=x onerror=1>' }, false);
nema("XSS je izbjegnut", xss, "<img");
ima("XSS je kodiran", xss, "&lt;img src=x onerror=1&gt;");

console.log(greske.length ? greske.join("\n") : "sve u redu");
`
	put := filepath.Join(t.TempDir(), "popup_proba.js")
	if err := os.WriteFile(put, []byte(proba), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, put).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	if s := strings.TrimSpace(string(izlaz)); s != "sve u redu" {
		t.Error(s)
	}
}

// BenchmarkOtvaranjePopisaLetava mjeri otvaranje popisa i karte na bazi s 280
// letava (100 s automatskim očitanjem, 60 s ručnim, 120 bez očitanja).
func BenchmarkOtvaranjePopisaLetava(b *testing.B) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(b.TempDir(), "bench-letve.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer baza.Close()

	rec := ledger.New(baza, "bench")
	secRepo := repository.NewSectionRepository(baza, rec)
	sections := service.NewSectionService(secRepo, service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	stations := service.NewStationService(stationRepo, sections, service.NewSSEBroker())
	readingRepo := repository.NewReadingRepository(baza, rec)
	readings := service.NewReadingService(readingRepo, stationRepo, nil, sections, nil)
	kvarRepo := repository.NewKvarUredjajaRepository(baza, rec)

	sad := time.Date(2026, 10, 25, 12, 0, 0, 0, models.Zagreb)
	sat := sad.Truncate(time.Hour)
	kvarovi := map[string]*plato.Kvar{}
	var auto []models.Reading
	for i := 0; i < 280; i++ {
		lat, lon := 45.0+float64(i)*0.001, 16.0+float64(i)*0.002
		sifra := fmt.Sprintf("letva-%03d", i)
		st := &models.Station{ID: uuid.New(), Code: sifra, Name: fmt.Sprintf("Postaja %03d", i), Watercourse: "Rijeka", Latitude: &lat, Longitude: &lon}
		if err := stationRepo.CreateStation(ctx, st); err != nil {
			b.Fatal(err)
		}
		cm := 200 + i%100
		if i < 100 {
			auto = append(auto, models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat.Add(-time.Hour), LevelCm: &cm, Source: models.ReadingSourceImport, Origin: "izvor.primjer"})
			if i < 5 {
				if err := kvarRepo.Oznaci(ctx, &models.KvarUredjaja{Letva: sifra, Od: sat.Add(-3 * time.Hour), Oznacio: "Ana Anić", Razlog: "kvar"}, sad); err != nil {
					b.Fatal(err)
				}
			} else if i < 10 {
				kvarovi[sifra] = &plato.Kvar{Vrsta: plato.Zaglavljen, Od: sat.Add(-2 * time.Hour), Cm: float64(cm), Traje: true}
			}
		} else if i < 160 {
			if err := readingRepo.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat.Add(-time.Hour), LevelCm: &cm, Source: models.ReadingSourceManual}); err != nil {
				b.Fatal(err)
			}
		}
	}
	if _, err := readingRepo.ImportBatch(ctx, auto); err != nil {
		b.Fatal(err)
	}

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		b.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("stations.html")...)
	if err != nil {
		b.Fatal(err)
	}
	h := NewStationsHandler(stations, tp)
	h.SetReadingService(readings)
	prov := service.NovaProvjeraKvara(&kvaroviZadani{stanje: kvarovi}, kvarRepo.ZaLetvu, readingRepo).UzPopise(kvarRepo.PoLetvama, readingRepo)
	h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })

	b.Run("popis", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, "/stations", nil)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			w := httptest.NewRecorder()
			h.ShowStations(w, req)
			if w.Code != http.StatusOK {
				b.Fatalf("status %d", w.Code)
			}
		}
	})
	b.Run("karta", func(b *testing.B) {
		req := httptest.NewRequest(http.MethodGet, "/stations?view=map", nil)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			w := httptest.NewRecorder()
			h.ShowStations(w, req)
			if w.Code != http.StatusOK {
				b.Fatalf("status %d", w.Code)
			}
		}
	})
}
