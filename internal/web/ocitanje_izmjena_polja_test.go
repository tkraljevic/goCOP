package web

import (
	"context"
	"database/sql"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Obrazac za izmjenu pokazuje polja koja objekt više nema ako ih očitanje već
// nosi: drugi vodostaj, zapornicu, stanje crpne stanice, sate agregata i
// način protoka iz krivulje.
func TestObrazacIzmjenePokazujeZatecenaPolja(t *testing.T) {
	cm1, cm2, pct, ag2 := 140, 95, 45, 7
	q := 18.5
	rd := &models.Reading{
		ID:             uuid.New(),
		StructureID:    uuid.NewString(),
		MeasuredAt:     time.Date(2026, 11, 22, 7, 0, 0, 0, models.Zagreb),
		LevelCm:        &cm1,
		Level2Cm:       &cm2,
		Gate:           models.GateOpen,
		GatePct:        &pct,
		StructureState: models.StructureStateSiphoning,
		AgHours2:       &ag2,
		FlowM3s:        &q,
		FlowMethod:     models.FlowMethodKrivulja,
		Source:         models.ReadingSourceImport,
	}
	// Objekt više nije ni crpna stanica ni ustava s zapornicom ni s dvije letve.
	st := &models.Structure{
		ID:   uuid.New(),
		Name: "Objekt Primjer",
		Kind: models.StructureKindOther,
	}
	d := ReadingFormData{
		CurrentUser: &models.User{FullName: "Pero Perić"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Reading:     rd,
		Structure:   st,
		IsEdit:      true,
		Gates:       models.Gates,
		Sources:     models.ReadingSources,
		GaugeName:   st.Name,
		BackURL:     "/readings",
		LocalValue:  "2026-11-22T07:00",
	}
	d.postaviVrstuObjekta()
	html := iscrtaj(t, "reading_form.html", d)
	for _, want := range []string{
		`name="level2_cm"`, `value="95"`,
		`name="gate"`, `value="OTVORENA" selected`,
		`name="gate_pct"`, `value="45"`,
		`name="structure_state"`, `value="SIFONIRANJE" selected`,
		`name="ag_hours_2"`, `value="7"`,
		`value="KRIVULJA" selected`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("obrazac bez svojstava objekta nema zatečeno polje %q", want)
		}
	}
	if strings.Contains(html, `name="ag_hours_1"`) || strings.Contains(html, `name="ag_hours_3"`) {
		t.Error("objekt koji nije crpna stanica nudi prazne agregate kojih u očitanju nema")
	}

	// Kad očitanje ta polja nema, i dalje se ne nude.
	prazno := d
	prazno.Reading = &models.Reading{ID: uuid.New(), StructureID: st.ID.String(), LevelCm: &cm1}
	prazno.Agregati = nil
	prazno.postaviVrstuObjekta()
	htmlPrazno := iscrtaj(t, "reading_form.html", prazno)
	for _, ne := range []string{`name="level2_cm"`, `name="gate"`, `name="structure_state"`, `name="ag_hours_1"`, `value="KRIVULJA"`} {
		if strings.Contains(htmlPrazno, ne) {
			t.Errorf("obrazac bez zatečenog podatka nudi %q", ne)
		}
	}
}

type okolinaIzmjeneOcitanja struct {
	baza    *sql.DB
	h       *ReadingsHandler
	ocit    *service.ReadingService
	objekt  *models.Structure
	postaja *models.Station
	admin   *models.User
	ovl     *models.UserPermissions
}

func novaOkolinaIzmjeneOcitanja(t *testing.T) *okolinaIzmjeneOcitanja {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izmjena.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test-cvor")
	stationRepo := repository.NewStationRepository(baza, rec)
	structureRepo := repository.NewStructureRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	sectionRepo := repository.NewSectionRepository(baza, rec)
	userRepo := repository.NewUserRepository(baza, rec)
	admin := &models.User{ID: uuid.New(), Username: "admin", FullName: "Marko Marić", IsActive: true, IsGlobalAdmin: true}
	ovl := &models.UserPermissions{User: *admin, IsGlobalAdmin: true}

	postaja := &models.Station{ID: uuid.New(), Code: "letva-test", Name: "Letva Primjer"}
	if err := stationRepo.CreateStation(context.Background(), postaja); err != nil {
		t.Fatal(err)
	}
	objekt := &models.Structure{ID: uuid.New(), Name: "Objekt Primjer", Kind: models.StructureKindOther, SectorID: "P", AreaID: 1}
	if err := structureRepo.CreateStructure(context.Background(), objekt); err != nil {
		t.Fatal(err)
	}
	sse := service.NewSSEBroker()
	sections := service.NewSectionService(sectionRepo, sse)
	users := service.NewUserService(userRepo, nil, sse)
	rs := service.NewReadingService(readingRepo, stationRepo, structureRepo, sections, users)
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewReadingsHandler(rs, service.NewStationService(stationRepo, sections, sse), service.NewStructureService(structureRepo), users,
		tmpl("readings.html"), tmpl("reading_history.html"), tmpl("reading_form.html"))
	return &okolinaIzmjeneOcitanja{baza: baza, h: h, ocit: rs, objekt: objekt, postaja: postaja, admin: admin, ovl: ovl}
}

func (o *okolinaIzmjeneOcitanja) procitaj(t *testing.T, id uuid.UUID) *models.Reading {
	t.Helper()
	rd, err := o.ocit.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return rd
}

// Polje koje zahtjev izmjene nije poslao zadržava staru vrijednost; polje
// poslano prazno namjerno se prazni.
func TestHandleUpdateZadrzavaNeposlanaIPrazniPoslanaPrazna(t *testing.T) {
	o := novaOkolinaIzmjeneOcitanja(t)
	ctx := context.Background()
	cm1, cm2, pct, ag1, ag2, ag3 := 150, 95, 40, 11, 22, 33
	temp, protok, kisa := 12.5, 44.2, 6.8
	kad := time.Date(2026, 11, 22, 7, 0, 0, 0, models.Zagreb)
	rd := &models.Reading{
		StructureID:    o.objekt.ID.String(),
		MeasuredAt:     kad.UTC(),
		LevelCm:        &cm1,
		Level2Cm:       &cm2,
		TempC:          &temp,
		TempNote:       "uz obalu",
		FlowM3s:        &protok,
		FlowMethod:     models.FlowMethodKrivulja,
		FlowNote:       "krivulja",
		RainMm:         &kisa,
		Source:         models.ReadingSourceImport,
		Observer:       "Ivan",
		StructureState: models.StructureStateIdle,
		Gate:           models.GateOpen,
		GatePct:        &pct,
		AgHours1:       &ag1,
		AgHours2:       &ag2,
		AgHours3:       &ag3,
		Note:           "stara napomena",
		VrstaBiljeske:  models.BiljeskaVrh,
	}
	if err := o.ocit.Create(ctx, o.ovl, rd); err != nil {
		t.Fatal(err)
	}

	// 1. Slanje samo vremena i novog vodostaja ne smije isprazniti nijedno neposlano polje.
	w := posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", url.Values{
		"id":          {rd.ID.String()},
		"measured_at": {"2026-11-22T07:00"},
		"level_cm":    {"155"},
	})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("očekivan uspjeh, dobiveno %d %q", w.Code, w.Header().Get("Location"))
	}
	got, err := o.ocit.Get(ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LevelCm == nil || *got.LevelCm != 155 {
		t.Errorf("level_cm = %v, želi 155", got.LevelCm)
	}
	if got.Level2Cm == nil || *got.Level2Cm != 95 {
		t.Errorf("neposlani level2_cm izgubljen: %v", got.Level2Cm)
	}
	if got.TempC == nil || *got.TempC != 12.5 || got.TempNote != "uz obalu" {
		t.Errorf("neposlana temperatura izgubljena: %v %q", got.TempC, got.TempNote)
	}
	if got.FlowM3s == nil || *got.FlowM3s != 44.2 || got.FlowMethod != models.FlowMethodKrivulja || got.FlowNote != "krivulja" {
		t.Errorf("neposlani protok izgubljen: %v %q %q", got.FlowM3s, got.FlowMethod, got.FlowNote)
	}
	if got.RainMm == nil || *got.RainMm != 6.8 {
		t.Errorf("neposlana kiša izgubljena: %v", got.RainMm)
	}
	if got.Source != models.ReadingSourceImport || got.Observer != "Ivan" || got.Note != "stara napomena" || got.VrstaBiljeske != models.BiljeskaVrh {
		t.Errorf("neposlani tekstovi izgubljeni: %q %q %q %q", got.Source, got.Observer, got.Note, got.VrstaBiljeske)
	}
	if got.StructureState != models.StructureStateIdle || got.Gate != models.GateOpen || got.GatePct == nil || *got.GatePct != 40 {
		t.Errorf("neposlano stanje/zapornica izgubljeno: %q %q %v", got.StructureState, got.Gate, got.GatePct)
	}
	if got.AgHours1 == nil || *got.AgHours1 != 11 || got.AgHours2 == nil || *got.AgHours2 != 22 || got.AgHours3 == nil || *got.AgHours3 != 33 {
		t.Errorf("neposlani agregati izgubljeni: %v %v %v", got.AgHours1, got.AgHours2, got.AgHours3)
	}

	// 2. Slanje flow_method=KRIVULJA i gate=OTVORENA (bez gate_pct) čuva KRIVULJA i gate_pct.
	w = posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", url.Values{
		"id":          {rd.ID.String()},
		"measured_at": {"2026-11-22T07:00"},
		"flow_method": {"KRIVULJA"},
		"gate":        {models.GateOpen},
	})
	if !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("čuvanje KRIVULJA/gate_pct: %q", w.Header().Get("Location"))
	}
	got = o.procitaj(t, rd.ID)
	if got.FlowMethod != models.FlowMethodKrivulja || got.GatePct == nil || *got.GatePct != 40 {
		t.Errorf("poslano KRIVULJA/gate=OTVORENA: %q %v", got.FlowMethod, got.GatePct)
	}

	// 3. Polja poslana prazno osoba je namjerno ispraznila.
	w = posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", url.Values{
		"id":              {rd.ID.String()},
		"measured_at":     {"2026-11-22T07:00"},
		"level2_cm":       {""},
		"gate":            {""},
		"gate_pct":        {""},
		"structure_state": {""},
		"ag_hours_1":      {""},
		"ag_hours_2":      {""},
		"ag_hours_3":      {""},
		"oborina_mm":      {""},
		"temp_c":          {""},
		"temp_note":       {""},
		"flow_m3s":        {""},
		"flow_method":     {""},
		"flow_note":       {""},
		"observer":        {""},
		"source":          {models.ReadingSourceManual},
		"vrsta_biljeske":  {""},
		"note":            {""},
	})
	if !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("prazna polja: %q", w.Header().Get("Location"))
	}
	got = o.procitaj(t, rd.ID)
	if got.Level2Cm != nil || got.Gate != "" || got.GatePct != nil || got.StructureState != "" ||
		got.AgHours1 != nil || got.AgHours2 != nil || got.AgHours3 != nil ||
		got.RainMm != nil || got.TempC != nil || got.TempNote != "" ||
		got.FlowM3s != nil || got.FlowMethod != "" || got.FlowNote != "" ||
		got.Observer != "" || got.Source != models.ReadingSourceManual || got.VrstaBiljeske != "" || got.Note != "" {
		t.Errorf("poslana prazna polja nisu ispražnjena: %+v", got)
	}
	// Neposlani level_cm ostao je nedirnut.
	if got.LevelCm == nil || *got.LevelCm != 155 {
		t.Errorf("neposlani level_cm nakon pražnjenja ostalih: %v", got.LevelCm)
	}

	// 4. Kad staro očitanje više nema KRIVULJA, slanje flow_method=KRIVULJA ga ne upisuje.
	w = posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", url.Values{
		"id":          {rd.ID.String()},
		"measured_at": {"2026-11-22T07:00"},
		"flow_method": {"KRIVULJA"},
	})
	if !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("odbijanje KRIVULJA: %q", w.Header().Get("Location"))
	}
	if got = o.procitaj(t, rd.ID); got.FlowMethod != "" {
		t.Errorf("flow_method bez prethodne krivulje = %q, želi prazno", got.FlowMethod)
	}

	// 5. Nepostojeće očitanje uredno vrati poruku servisa.
	nepostoji := uuid.New()
	w = posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", url.Values{
		"id":          {nepostoji.String()},
		"measured_at": {"2026-11-22T07:00"},
		"level_cm":    {"120"},
	})
	putanja, upit := preusmjerenje(t, w)
	if putanja != "/readings/edit/"+nepostoji.String() || !strings.Contains(upit.Get("error"), "očitanje ne postoji") {
		t.Errorf("nepostojeće očitanje: %s %v", putanja, upit)
	}
}

// Na letvi s ledom neposlani led i postotak ostaju, promjena leda na ne-ledohod
// briše postotak, a neposlani level_cm ostaje kad se mijenja samo napomena.
func TestHandleUpdateLedINeposlaniVodostaj(t *testing.T) {
	o := novaOkolinaIzmjeneOcitanja(t)
	ctx := context.Background()
	cm, posto := 180, 30
	rd := &models.Reading{
		StationID:  o.postaja.ID.String(),
		MeasuredAt: time.Date(2026, 11, 22, 7, 0, 0, 0, models.Zagreb).UTC(),
		LevelCm:    &cm,
		Led:        models.LedLedohod,
		LedPosto:   &posto,
		Source:     models.ReadingSourceManual,
	}
	if err := o.ocit.Create(ctx, o.ovl, rd); err != nil {
		t.Fatal(err)
	}

	// Izmjena samo napomene bez slanja led/led_posto/level_cm čuva sve troje.
	w := posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", url.Values{
		"id":          {rd.ID.String()},
		"measured_at": {"2026-11-22T07:00"},
		"note":        {"nova napomena"},
	})
	if !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("izmjena napomene: %q", w.Header().Get("Location"))
	}
	got := o.procitaj(t, rd.ID)
	if got.LevelCm == nil || *got.LevelCm != 180 || got.Led != models.LedLedohod || got.LedPosto == nil || *got.LedPosto != 30 {
		t.Errorf("neposlani vodostaj/led izgubljeni: %v %q %v", got.LevelCm, got.Led, got.LedPosto)
	}

	// Slanje led=ledohod bez led_posto čuva postotak; slanje led=ledohod&led_posto= prazni ga.
	w = posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", url.Values{
		"id":          {rd.ID.String()},
		"measured_at": {"2026-11-22T07:00"},
		"led":         {models.LedLedohod},
	})
	if !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("led bez postotka: %q", w.Header().Get("Location"))
	}
	if got = o.procitaj(t, rd.ID); got.LedPosto == nil || *got.LedPosto != 30 {
		t.Errorf("neposlani led_posto izgubljen: %v", got.LedPosto)
	}

	// Slanje led=ledostaj (nije ledohod) briše led_posto.
	w = posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", url.Values{
		"id":          {rd.ID.String()},
		"measured_at": {"2026-11-22T07:00"},
		"led":         {models.LedLedostaj},
	})
	if !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("promjena leda na ledostaj: %q", w.Header().Get("Location"))
	}
	if got = o.procitaj(t, rd.ID); got.Led != models.LedLedostaj || got.LedPosto != nil {
		t.Errorf("ledostaj nije očistio led_posto: %q %v", got.Led, got.LedPosto)
	}
}

// Greška čitanja očitanja pri izmjeni ne prešućuje se i ne vraća tekst greške baze.
func TestHandleUpdateGreskaCitanja(t *testing.T) {
	o := novaOkolinaIzmjeneOcitanja(t)
	id := uuid.New()
	o.baza.Close()
	w := posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", url.Values{
		"id":          {id.String()},
		"measured_at": {"2026-11-22T07:00"},
		"level_cm":    {"120"},
	})
	putanja, upit := preusmjerenje(t, w)
	if putanja != "/readings/edit/"+id.String() || upit.Get("error") != "očitanje se ne da pročitati" {
		t.Errorf("greška čitanja: %s %v", putanja, upit)
	}
}

// Terenski korisnik (mobitel) pri izmjeni šalje skriveni source i vidi zatečena
// polja objekta; nakon odbijene izmjene obrazac opet sadrži ista polja da se
// upisano može vratiti.
func TestIzmjenaOcitanjaMobitelIPovratakGreske(t *testing.T) {
	o := novaOkolinaIzmjeneOcitanja(t)
	ctx := context.Background()
	cm1, cm2, ag1 := 140, 88, 5
	rd := &models.Reading{
		StructureID:    o.objekt.ID.String(),
		MeasuredAt:     time.Date(2026, 11, 22, 7, 0, 0, 0, models.Zagreb).UTC(),
		LevelCm:        &cm1,
		Level2Cm:       &cm2,
		Gate:           models.GateClosed,
		StructureState: models.StructureStateIdle,
		AgHours1:       &ag1,
		Source:         models.ReadingSourceManual,
	}
	if err := o.ocit.Create(ctx, o.ovl, rd); err != nil {
		t.Fatal(err)
	}
	terenac := &models.User{
		ID: o.admin.ID, Username: "teren", FullName: "Terenac", IsActive: true,
		Duties: []models.Duty{{IsActive: true, Role: models.RoleWaterGuard}},
	}
	req := httptest.NewRequest(http.MethodGet, "/readings/edit/"+rd.ID.String()+"?error=greška", nil)
	req.SetPathValue("id", rd.ID.String())
	c := context.WithValue(req.Context(), contextKeyUser, terenac)
	c = context.WithValue(c, contextKeyPerms, o.ovl)
	w := httptest.NewRecorder()
	o.h.ShowForm(w, req.WithContext(c))
	if w.Code != http.StatusOK {
		t.Fatalf("ShowForm status = %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{
		`type="hidden" name="source" value="RUČNO"`,
		`name="level2_cm"`, `value="88"`,
		`name="gate"`, `name="structure_state"`, `name="ag_hours_1"`,
		`data-zadrzi-upisano`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("obrazac za mobitel nema %q", want)
		}
	}
}
