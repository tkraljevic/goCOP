package web

import (
	"context"
	"database/sql"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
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
	webassets "gocop/web"
)

// kvaroviZadani daju zadano stanje po šifri letve. Dokumenti dobiju kvar
// koji traje i kvarove koji su prestali (prestali).
type kvaroviZadani struct {
	stanje   map[string]*plato.Kvar
	prestali map[string][]plato.Kvar
	greska   error
	sifre    map[string]string
	izuzete  map[string]bool
	padovi   map[string][]plato.Pad
}

func (k kvaroviZadani) PadoviStadija(_ context.Context, sifra string, _, _ time.Time) ([]plato.Pad, error) {
	return k.padovi[sifra], k.greska
}

func (k kvaroviZadani) Izuzeta(_ context.Context, sifra string) bool { return k.izuzete[sifra] }

func (k kvaroviZadani) Stanje(_ context.Context, sifra string) (*plato.Kvar, error) {
	return k.stanje[sifra], k.greska
}

func (k kvaroviZadani) Stanja(ctx context.Context, sifre []string, javi func(string, *plato.Kvar)) error {
	return stanjaPoRedu(ctx, k.Stanje, sifre, javi)
}

// stanjaPoRedu javlja stanje šifru po šifru, a greške skupi za kraj.
func stanjaPoRedu(ctx context.Context, stanje func(context.Context, string) (*plato.Kvar, error), sifre []string, javi func(string, *plato.Kvar)) error {
	var greske []error
	for _, s := range sifre {
		k, err := stanje(ctx, s)
		if err != nil {
			greske = append(greske, err)
			continue
		}
		javi(s, k)
	}
	return errors.Join(greske...)
}

func (k kvaroviZadani) KvaroviRazdoblja(_ context.Context, sifra string, _, _ time.Time) ([]plato.Kvar, error) {
	out := append([]plato.Kvar(nil), k.prestali[sifra]...)
	if kv := k.stanje[sifra]; kv != nil {
		out = append(out, *kv)
	}
	return out, k.greska
}

func (k kvaroviZadani) Ime(_ context.Context, sifra string) string {
	return map[string]string{"gornji-brod": "Gornji Brod"}[sifra]
}

func (k kvaroviZadani) Sifra(_ context.Context, id string) string { return k.sifre[id] }

// stranicaKvara je rukovatelj očitanja nad probnom bazom s dvije izmišljene
// letve: Donji Brod (zaglavljen, s tri skoka u tjednu) i Srednji Brod.
func stranicaKvara(t *testing.T, kvarovi KvaroviMjerila) (*http.ServeMux, *models.Station, *models.Station, *repository.ReadingRepository) {
	t.Helper()
	p := novaPostavaKvara(t, kvarovi)
	return p.mux, p.donji, p.srednji, p.ocitanja
}

// postavaKvara je stranica letve nad probnom bazom (stranicaKvara), s
// rukovateljem, bazom i knjigom za testove koji ih trebaju.
type postavaKvara struct {
	h              *ReadingsHandler
	mux            *http.ServeMux
	donji, srednji *models.Station
	ocitanja       *repository.ReadingRepository
	stanice        *repository.StationRepository
	baza           *sql.DB
	rec            *ledger.Recorder
}

func novaPostavaKvara(t *testing.T, kvarovi KvaroviMjerila) *postavaKvara {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	sections := service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	structureRepo := repository.NewStructureRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	readings := service.NewReadingService(readingRepo, stationRepo, structureRepo, sections, users)
	stations := service.NewStationService(stationRepo, sections, service.NewSSEBroker())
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
	h := NewReadingsHandler(readings, stations, service.NewStructureService(structureRepo), users, tmpl("readings.html"), tmpl("reading_history.html"), tmpl("reading_form.html"))
	h.SetKvaroviMjerila(func() KvaroviMjerila { return kvarovi })
	mux := http.NewServeMux()
	mux.HandleFunc("GET /readings/station/{id}", h.ShowHistory)
	mux.HandleFunc("GET /readings", h.ShowOverview)
	ctx := context.Background()
	donji := &models.Station{ID: uuid.New(), Code: "donji-brod", Name: "Donji Brod",
		JavniURL: "https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID=1", JavniUvoz: true}
	srednji := &models.Station{ID: uuid.New(), Code: "srednji-brod", Name: "Srednji Brod"}
	for _, s := range []*models.Station{donji, srednji} {
		if err := stationRepo.CreateStation(ctx, s); err != nil {
			t.Fatal(err)
		}
		cm := 412
		if _, err := readingRepo.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: s.ID.String(), MeasuredAt: time.Now().Add(-time.Hour).Truncate(time.Hour),
			LevelCm: &cm, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}}); err != nil {
			t.Fatal(err)
		}
	}
	return &postavaKvara{h: h, mux: mux, donji: donji, srednji: srednji, ocitanja: readingRepo, stanice: stationRepo, baza: baza, rec: rec}
}

// upravaProbe je osoba kojom zoviKao otvara stranice: uvijek ista, jer
// stranica u sebi nosi njezin id, a testovi uspoređuju dva ispisa.
var upravaProbe = uuid.New()

func zoviKao(t *testing.T, mux *http.ServeMux, putanja string) string {
	t.Helper()
	admin := &models.User{ID: upravaProbe, Username: "uprava", FullName: "Uprava", IsGlobalAdmin: true, IsActive: true}
	r := httptest.NewRequest(http.MethodGet, putanja, nil)
	c := context.WithValue(r.Context(), contextKeyUser, admin)
	c = context.WithValue(c, contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true, User: *admin})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r.WithContext(c))
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d", putanja, w.Code)
	}
	return w.Body.String()
}

// skokoviLetve bilježi n odbačenih skokova letve u zadnjim satima.
func skokoviLetve(t *testing.T, repo *repository.ReadingRepository, st *models.Station, n int) {
	t.Helper()
	var odb []models.OdbacenaVrijednost
	sada := time.Now() // jednom: skokovi moraju biti u različitim satima
	for i := range n {
		cm := 830 + i
		odb = append(odb, models.OdbacenSkok(models.Reading{StationID: st.ID.String(), MeasuredAt: sada.Add(-time.Duration(i+2) * time.Hour).Truncate(time.Hour),
			LevelCm: &cm, Origin: "hdv.voda.hr"}))
	}
	if err := repo.ZabiljeziOdbacene(context.Background(), odb); err != nil {
		t.Fatal(err)
	}
}

// Odluke (25. 10. 2026.): dok kvar traje, na vrhu stranice letve stoji
// okvir s vrijednošću, od kada, koliko i što je radio susjed; kod čestih
// skokova okvir s popisom; u popisu Operativni vodostaji znak uz letvu.
func TestOkvirIZnakKvaraMjerila(t *testing.T) {
	zaglavljen := &plato.Kvar{Vrsta: plato.Zaglavljen, Od: time.Date(2026, 10, 25, 7, 0, 0, 0, models.Zagreb), Do: time.Date(2026, 10, 26, 13, 0, 0, 0, models.Zagreb),
		Cm: 412, Traje: true, Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 38}}
	kv := kvaroviZadani{stanje: map[string]*plato.Kvar{"donji-brod": zaglavljen}, sifre: map[string]string{}}
	mux, donji, srednji, repo := stranicaKvara(t, kv)
	kv.sifre[donji.ID.String()], kv.sifre[srednji.ID.String()] = "donji-brod", "srednji-brod"
	skokoviLetve(t, repo, donji, 3)
	skokoviLetve(t, repo, srednji, 2)

	tijelo := zoviKao(t, mux, "/readings/station/"+donji.ID.String())
	for _, want := range []string{"data-kvar-mjerila", "Mjerni uređaj je vjerojatno u kvaru.",
		"Mjerenje stoji na 412 cm od 25. 10. u 7 h, već 30 h, a susjedna letva Gornji Brod se u tom vremenu pomaknula za 38 cm.",
		"Očitanja se ne brišu, a okvir nestane sam kad mjerni uređaj opet radi.", "data-cesti-skokovi", "Broj lažnih skokova u zadnjih 7 dana: 3.", "skok na 832 cm"} {
		if !strings.Contains(tijelo, want) {
			t.Errorf("stranica letve nema %q", want)
		}
	}
	if strings.Contains(strings.ToLower(okvirKvaraHTML(t, tijelo)), "prognoz") {
		t.Error("letva izvan prognoze u okviru kvara spominje prognozu")
	}
	tijelo = zoviKao(t, mux, "/readings/station/"+srednji.ID.String())
	if strings.Contains(tijelo, "data-kvar-mjerila") || strings.Contains(tijelo, "data-cesti-skokovi") {
		t.Error("letva bez kvara i s dva skoka ima okvir")
	}
	popis := zoviKao(t, mux, "/readings")
	if strings.Count(popis, "data-znak-kvara") != 1 || strings.Count(popis, "data-znak-skokova") != 1 ||
		!strings.Contains(popis, `title="Mjerenje stoji na 412 cm`) {
		t.Errorf("znakovi u popisu: kvar %d, skokovi %d", strings.Count(popis, "data-znak-kvara"), strings.Count(popis, "data-znak-skokova"))
	}
	// čip Moje letve: osoba koja nije očitavala nema svojih letava
	if moje := zoviKao(t, mux, "/readings?moje=1&area=999"); !strings.Contains(moje, "Još nemaš svojih letava.") || strings.Contains(moje, "data-znak-kvara") {
		t.Error("Moje letve bez navike")
	}
	// popis uz otvorenu letvu: samo popis, bez okvira stranice, s letvom istaknutom
	okno := zoviKao(t, mux, "/readings?okno=1&odabrana=station:"+srednji.ID.String())
	if !strings.Contains(okno, "ocitanja-popis u-oknu") || strings.Contains(okno, "<html") || strings.Count(okno, `aria-current="page"`) != 1 {
		t.Error("popis uz letvu")
	}
}

// Kvar bez potvrde susjeda: na letvi u prognozi okvir kaže da ga prognoza
// ipak uzima. Kad se kvar ne da provjeriti ili prepoznavača nema, okvira nema.
func TestOkvirKvaraBezSusjedaIGreska(t *testing.T) {
	sifraProg := prognoza.RezerveBudimpeste[0]
	stranicaUPrognozi := func(kv kvaroviZadani) (*http.ServeMux, *models.Station) {
		p := novaPostavaKvara(t, kv)
		uProg := &models.Station{ID: uuid.New(), Code: sifraProg, Name: "Letva prognoze"}
		if err := p.stanice.CreateStation(context.Background(), uProg); err != nil {
			t.Fatal(err)
		}
		cm := 19
		if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{{
			ID: uuid.New(), StationID: uProg.ID.String(), MeasuredAt: time.Now().Add(-time.Hour).Truncate(time.Hour),
			LevelCm: &cm, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr",
		}}); err != nil {
			t.Fatal(err)
		}
		if kv.sifre != nil {
			kv.sifre[uProg.ID.String()] = sifraProg
		}
		return p.mux, uProg
	}
	odskok := &plato.Kvar{Vrsta: plato.Odskocio, Od: time.Date(2026, 10, 25, 7, 0, 0, 0, models.Zagreb), Do: time.Date(2026, 10, 25, 22, 0, 0, 0, models.Zagreb),
		Cm: 1385, Prije: -77, ImaPrije: true, Traje: true, Izvan: true}
	mux, uProg := stranicaUPrognozi(kvaroviZadani{stanje: map[string]*plato.Kvar{sifraProg: odskok}})
	tijelo := zoviKao(t, mux, "/readings/station/"+uProg.ID.String())
	if !strings.Contains(tijelo, "Mjerenje je 25. 10. u 7 h skočilo s −77 na oko 1385 cm i ondje se drži već 15 h, a to je daleko izvan uobičajenog raspona letve.") ||
		!strings.Contains(tijelo, "Prognoza ih ipak uzima, jer to ne potvrđuje susjedna letva.") {
		t.Error("okvir odskoka bez potvrde susjeda")
	}
	// kvar je počeo prije zatvorene oznake: okvir kaže od kada ga prognoza uzima
	iza := *odskok
	iza.Od, iza.Izvorni = odskok.Od.Add(9*time.Hour), odskok.Od
	mux, uProg = stranicaUPrognozi(kvaroviZadani{stanje: map[string]*plato.Kvar{sifraProg: &iza}})
	if tijelo := zoviKao(t, mux, "/readings/station/"+uProg.ID.String()); !strings.Contains(tijelo, "25. 10. u 7 h skočilo") ||
		!strings.Contains(tijelo, "Prognoza ih od 25. 10. u 16 h ipak uzima, jer to ne potvrđuje susjedna letva.") {
		t.Error("okvir kvara iza zatvorene oznake")
	}
	naDnu := &plato.Kvar{Vrsta: plato.Zaglavljen, Od: odskok.Od, Do: odskok.Do, Cm: 19, Traje: true, NaDnu: true, DnoSusjed: true,
		Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 42}}
	kv := kvaroviZadani{stanje: map[string]*plato.Kvar{sifraProg: naDnu}, sifre: map[string]string{}}
	mux, uProg = stranicaUPrognozi(kv)
	tijelo = zoviKao(t, mux, "/readings/station/"+uProg.ID.String())
	for _, want := range []string{"Voda je vjerojatno ispod dosega mjernog uređaja.", "Prognoza ova očitanja uzima, jer prava razina nije viša od njih.",
		"nijedna susjedna letva se u tom vremenu nije digla iznad razine s početka"} {
		if !strings.Contains(tijelo, want) {
			t.Errorf("okvir na dnu mjerila nema %q", want)
		}
	}
	if strings.Contains(tijelo, "Mjerni uređaj je vjerojatno u kvaru.") {
		t.Error("dno mjerila javljeno kao kvar")
	}
	if popis := zoviKao(t, mux, "/readings"); !strings.Contains(popis, "Voda je vjerojatno ispod dosega mjernog uređaja.</span>") {
		t.Error("znak dna mjerila u popisu")
	}
	mux, donji, _, _ := stranicaKvara(t, kvaroviZadani{greska: errors.New("baza zaključana")})
	if strings.Contains(zoviKao(t, mux, "/readings/station/"+donji.ID.String()), "data-kvar-mjerila") {
		t.Error("okvir uz grešku")
	}
	mux, donji, _, _ = stranicaKvara(t, nil)
	if strings.Contains(zoviKao(t, mux, "/readings/station/"+donji.ID.String()), "data-kvar-mjerila") || strings.Contains(zoviKao(t, mux, "/readings"), "data-znak-kvara") {
		t.Error("okvir bez prepoznavača")
	}
	var h ReadingsHandler
	if h.mjerila() != nil || stanjeMjerila(context.Background(), kvaroviZadani{}, "") != nil {
		t.Error("prazan rukovatelj")
	}
}

// Objekt (bez postaje) nema okvira kvara; skokovi koji se ne daju pročitati
// ne ruše stranicu ni popis; poslužitelj predaje prepoznavač rukovatelju.
func TestKvarMjerilaRubovi(t *testing.T) {
	var data ReadingHistoryData
	h := &ReadingsHandler{}
	h.upozorenjaMjerila(context.Background(), &data, nil)
	if data.KvarMjerila != nil || data.CestiSkokovi != nil {
		t.Error("objekt ima okvir")
	}
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	h.readingService = service.NewReadingService(repository.NewReadingRepository(baza, rec), nil, nil, nil, nil)
	baza.Close()
	if h.cestiSkokovi(context.Background(), "station:x", time.Now()) != nil {
		t.Error("česti skokovi iz zatvorene baze")
	}
	if z := h.znakoviMjerila(context.Background(), []models.GaugeSummary{{Key: "station:x"}}, time.Now()); len(z) != 0 {
		t.Errorf("znakovi iz zatvorene baze %v", z)
	}
	if z := znakLetve(context.Background(), kvaroviZadani{}, models.GaugeSummary{Kind: models.StructureKindSluice}, "", nil, nil, 9); z != (ZnakLetve{}) {
		t.Errorf("vodomjer ustave ima znak %+v", z)
	}
	s := &Server{}
	kv := kvaroviZadani{}
	s.SetKvaroviMjerila(kv)
	if s.kvarovi == nil {
		t.Error("poslužitelj nije zapamtio prepoznavač")
	}
}

// Letva kojoj razinu vodi čovjek (ustava, akumulacija) nema ni okvira ni
// znaka, ni za kvar ni za česte skokove.
func TestIzuzetaLetvaBezUpozorenja(t *testing.T) {
	zaglavljen := &plato.Kvar{Vrsta: plato.Zaglavljen, Od: time.Date(2026, 10, 25, 7, 0, 0, 0, models.Zagreb), Do: time.Date(2026, 10, 26, 13, 0, 0, 0, models.Zagreb),
		Cm: 412, Traje: true, Skokom: true}
	kv := kvaroviZadani{stanje: map[string]*plato.Kvar{"donji-brod": zaglavljen}, sifre: map[string]string{}, izuzete: map[string]bool{"donji-brod": true}}
	mux, donji, _, repo := stranicaKvara(t, kv)
	kv.sifre[donji.ID.String()] = "donji-brod"
	skokoviLetve(t, repo, donji, 4)
	tijelo := zoviKao(t, mux, "/readings/station/"+donji.ID.String())
	if strings.Contains(tijelo, "data-kvar-mjerila") || strings.Contains(tijelo, "data-cesti-skokovi") {
		t.Error("izuzeta letva ima okvir")
	}
	if popis := zoviKao(t, mux, "/readings"); strings.Contains(popis, "data-znak-kvara") || strings.Contains(popis, "data-znak-skokova") {
		t.Error("izuzeta letva ima znak")
	}
}

// Na izuzetoj letvi popis pokazuje kvar koji je označio operater, bez
// „vjerojatno” i bez čestih skokova.
func TestIzuzetaLetvaSRucnomOznakom(t *testing.T) {
	od := time.Date(2026, 10, 25, 7, 0, 0, 0, models.Zagreb)
	oznacen := &plato.Kvar{Vrsta: plato.Zaglavljen, Od: od, Do: od.Add(30 * time.Hour), Traje: true, Oznaka: &plato.Oznaka{ID: "o1", Od: od}}
	kv := kvaroviZadani{stanje: map[string]*plato.Kvar{"donji-brod": oznacen}, sifre: map[string]string{}, izuzete: map[string]bool{"donji-brod": true}}
	mux, donji, _, repo := stranicaKvara(t, kv)
	kv.sifre[donji.ID.String()] = "donji-brod"
	skokoviLetve(t, repo, donji, 4)
	popis := zoviKao(t, mux, "/readings")
	if !strings.Contains(popis, "data-znak-kvara") || !strings.Contains(popis, "Mjerni uređaj je u kvaru.") || strings.Contains(popis, "data-znak-skokova") {
		t.Error("izuzeta letva s oznakom: znak krivo")
	}
}

// Kad skokova ima više nego stane u popis, okvir piše sve, a nabraja zadnje.
func TestCestiSkokoviSkraceniPopis(t *testing.T) {
	kv := kvaroviZadani{sifre: map[string]string{}}
	mux, donji, _, repo := stranicaKvara(t, kv)
	skokoviLetve(t, repo, donji, NajviseUPopisu+5)
	tijelo := zoviKao(t, mux, "/readings/station/"+donji.ID.String())
	i := strings.Index(tijelo, "data-cesti-skokovi")
	if i < 0 {
		t.Fatal("nema okvira čestih skokova")
	}
	okvir := tijelo[i : i+strings.Index(tijelo[i:], "</div>")]
	if !strings.Contains(okvir, "Broj lažnih skokova u zadnjih 7 dana: 25.") || !strings.Contains(okvir, "Popis pokazuje zadnjih 20.") ||
		strings.Count(okvir, "<li>") != NajviseUPopisu || !strings.Contains(okvir, "skok na 830 cm") || strings.Contains(okvir, "skok na 850 cm") {
		t.Errorf("skraćeni popis: %d stavki", strings.Count(okvir, "<li>"))
	}
}

// okvirKvaraHTML izdvaja sadržaj okvira automatskog kvara (data-kvar-mjerila)
// iz HTML-a stranice letve.
func okvirKvaraHTML(t *testing.T, tijelo string) string {
	t.Helper()
	i := strings.Index(tijelo, "data-kvar-mjerila")
	if i < 0 {
		t.Fatal("stranica letve nema okvir data-kvar-mjerila")
	}
	kraj := strings.Index(tijelo[i:], "</div>")
	if kraj < 0 {
		t.Fatal("okvir data-kvar-mjerila nije zatvoren")
	}
	return tijelo[i : i+kraj]
}

// Okvir prepoznatog kvara spominje prognozu samo na letvi koju prognoza čita
// (prognoza.LetvaUlaziUPrognozu); na ostalim letvama prognozu ne spominje ni
// kod potvrđenog kvara, ni bez potvrde susjeda, ni kod vode ispod dosega.
func TestOkvirKvaraSpominjePrognozuSamoGdjeUlazi(t *testing.T) {
	od := time.Date(2026, 10, 25, 7, 0, 0, 0, models.Zagreb)
	sifraUPrognozi := prognoza.RezerveBudimpeste[0]
	if !prognoza.LetvaUlaziUPrognozu(sifraUPrognozi) {
		t.Fatalf("očekivana letva prognoze %q ne ulazi u prognozu", sifraUPrognozi)
	}
	if prognoza.LetvaUlaziUPrognozu("donji-brod") {
		t.Fatal("izmišljena letva donji-brod ne smije ulaziti u prognozu")
	}
	slucajevi := []struct {
		naziv     string
		kvar      *plato.Kvar
		uPrognozi string
		bezZavr   string
	}{
		{
			naziv: "potvrdjen_kvar",
			kvar: &plato.Kvar{Vrsta: plato.Zaglavljen, Od: od, Do: od.Add(30 * time.Hour),
				Cm: 412, Traje: true, Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 38}},
			uPrognozi: "Prognoza ova očitanja ne uzima dok kvar traje.",
			bezZavr:   "Očitanja se ne brišu, a okvir nestane sam kad mjerni uređaj opet radi.",
		},
		{
			naziv: "bez_susjeda",
			kvar: &plato.Kvar{Vrsta: plato.Odskocio, Od: od, Do: od.Add(15 * time.Hour),
				Cm: 1385, Prije: -77, ImaPrije: true, Traje: true, Izvan: true},
			uPrognozi: "Prognoza ih ipak uzima, jer to ne potvrđuje susjedna letva.",
			bezZavr:   "Očitanja se ne brišu, a okvir nestane sam kad mjerni uređaj opet radi.",
		},
		{
			naziv: "bez_susjeda_iza_oznake",
			kvar: &plato.Kvar{Vrsta: plato.Odskocio, Od: od.Add(9 * time.Hour), Do: od.Add(15 * time.Hour),
				Izvorni: od, Cm: 1385, Prije: -77, ImaPrije: true, Traje: true, Izvan: true},
			uPrognozi: "Prognoza ih od 25. 10. u 16 h ipak uzima, jer to ne potvrđuje susjedna letva.",
			bezZavr:   "Očitanja se ne brišu, a okvir nestane sam kad mjerni uređaj opet radi.",
		},
		{
			naziv: "na_dnu",
			kvar: &plato.Kvar{Vrsta: plato.Zaglavljen, Od: od, Do: od.Add(15 * time.Hour),
				Cm: 19, Traje: true, NaDnu: true, DnoSusjed: true, Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 42}},
			uPrognozi: "Prognoza ova očitanja uzima, jer prava razina nije viša od njih.",
			bezZavr:   "Okvir nestane sam kad se mjerenje opet pomakne.",
		},
	}
	for _, sl := range slucajevi {
		t.Run(sl.naziv, func(t *testing.T) {
			kv := kvaroviZadani{stanje: map[string]*plato.Kvar{
				"donji-brod":   sl.kvar,
				sifraUPrognozi: sl.kvar,
			}}
			p := novaPostavaKvara(t, kv)
			uProg := &models.Station{ID: uuid.New(), Code: sifraUPrognozi, Name: "Letva prognoze"}
			if err := p.stanice.CreateStation(context.Background(), uProg); err != nil {
				t.Fatal(err)
			}

			okvirProg := okvirKvaraHTML(t, zoviKao(t, p.mux, "/readings/station/"+uProg.ID.String()))
			if !strings.Contains(okvirProg, sl.uPrognozi) || !strings.Contains(okvirProg, sl.bezZavr) {
				t.Errorf("letva u prognozi: očekivano %q i %q, dobiveno:\n%s", sl.uPrognozi, sl.bezZavr, okvirProg)
			}

			okvirBez := okvirKvaraHTML(t, zoviKao(t, p.mux, "/readings/station/"+p.donji.ID.String()))
			if strings.Contains(strings.ToLower(okvirBez), "prognoz") {
				t.Errorf("letva izvan prognoze ne smije spominjati prognozu, dobiveno:\n%s", okvirBez)
			}
			if !strings.Contains(okvirBez, sl.bezZavr) {
				t.Errorf("letva izvan prognoze nema završnu rečenicu %q:\n%s", sl.bezZavr, okvirBez)
			}
		})
	}
}
