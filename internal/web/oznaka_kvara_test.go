package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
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

// kvaroviSPamcenjem su kvaroviZadani koji bilježe koje je stanje zaboravljeno.
type kvaroviSPamcenjem struct {
	kvaroviZadani
	zaboravljeno []string
}

func (k *kvaroviSPamcenjem) Zaboravi(sifra string) { k.zaboravljeno = append(k.zaboravljeno, sifra) }

// postavaOznake je stranica letve s gumbima oznake kvara: uz Donji i
// Srednji Brod i letva koju prognoza čita. Oznaku smije stavljati samo
// globalni administrator.
func postavaOznake(t *testing.T, k *kvaroviSPamcenjem) (*postavaKvara, *models.Station, *repository.KvarUredjajaRepository) {
	t.Helper()
	p := novaPostavaKvara(t, k)
	uPrognozi := &models.Station{ID: uuid.New(), Code: prognoza.RezerveBudimpeste[0], Name: "Letva prognoze"}
	if err := p.stanice.CreateStation(context.Background(), uPrognozi); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewKvarUredjajaRepository(p.baza, p.rec)
	p.h.SetOznakeKvara(func() *repository.KvarUredjajaRepository { return repo },
		func(perms *models.UserPermissions, _ string) (bool, error) {
			return perms != nil && perms.IsGlobalAdmin, nil
		})
	p.mux.HandleFunc("POST /readings/station/{id}/kvar-uredjaja", p.h.OznaciKvarUredjaja)
	p.mux.HandleFunc("POST /readings/station/{id}/kvar-uredjaja/{kvar}/zatvori", p.h.ZatvoriKvarUredjaja)
	p.mux.HandleFunc("POST /readings/station/{id}/kvar-uredjaja/{kvar}/obrisi", p.h.ObrisiKvarUredjaja)
	return p, uPrognozi, repo
}

// kaoKorisnik šalje zahtjev kao globalni administrator ili kao djelatnik
// bez prava na oznaku.
func kaoKorisnik(mux *http.ServeMux, metoda, putanja string, forma url.Values, admin bool) *httptest.ResponseRecorder {
	u := &models.User{ID: uuid.New(), Username: "ana", FullName: "Ana Anić", IsGlobalAdmin: admin, IsActive: true}
	r := httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := context.WithValue(r.Context(), contextKeyUser, u)
	c = context.WithValue(c, contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: admin, User: *u})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r.WithContext(c))
	return w
}

// poruka je poruka uspjeha ili greške iz preusmjeravanja nakon obrasca.
func poruka(t *testing.T, w *httptest.ResponseRecorder) (vrsta, tekst string) {
	t.Helper()
	if w.Code != http.StatusSeeOther {
		t.Fatalf("odgovor %d", w.Code)
	}
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if e := u.Query().Get("error"); e != "" {
		return "error", e
	}
	return "success", u.Query().Get("success")
}

// Okvir oznake kaže od kada, tko je označio i da se uređaj opet mijenja;
// gumbe za zatvaranje i brisanje vidi samo tko ima pravo. Izuzeta letva
// okvir oznake ima, a okvir automatskog kvara ne.
func TestOkvirOznakeKvara(t *testing.T) {
	od := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	k := &kvaroviSPamcenjem{kvaroviZadani: kvaroviZadani{
		stanje: map[string]*plato.Kvar{"donji-brod": {Vrsta: plato.Zaglavljen, Od: od, Traje: true,
			Oznaka: &plato.Oznaka{ID: "o1", Od: od, Oznacio: "Ana Anić", Razlog: "ne javlja se", Mijenja: true}}},
		izuzete: map[string]bool{"donji-brod": true},
	}}
	p, _, _ := postavaOznake(t, k)
	stranica := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+p.donji.ID.String(), nil, true).Body.String()
	for _, dio := range []string{"data-oznaka-kvara", "Mjerni uređaj je u kvaru od 15. 12. u 15 h.", "Označio Ana Anić.",
		"Program ne uzima njegova očitanja.", "a program opet uzima", "Razlog: ne javlja se", "Uređaj se opet mijenja. Ako radi, makni oznaku.",
		"/kvar-uredjaja/o1/zatvori", "Uređaj opet radi", "/kvar-uredjaja/o1/obrisi", "Oznaka je pogrešna", "Uređaj nije bio u kvaru? Oznaka se briše"} {
		if !strings.Contains(stranica, dio) {
			t.Errorf("stranica nema %q", dio)
		}
	}
	if strings.Contains(stranica, "data-kvar-mjerila") || strings.Contains(strings.ToLower(stranica), "prognoza ne uzima") {
		t.Error("uz oznaku i okvir automatskog kvara, ili riječ o prognozi koja letvu ne čita")
	}
	bezPrava := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+p.donji.ID.String(), nil, false).Body.String()
	if !strings.Contains(bezPrava, "data-oznaka-kvara") || strings.Contains(bezPrava, "Uređaj opet radi") || strings.Contains(bezPrava, "data-oznaka-mijenja") {
		t.Error("bez prava: okvir, gumbi ili uputa krivo")
	}
}

// Popis oznaka na stranici letve pokazuje i zatvorene: od, do, tko je
// označio i tko zatvorio, uz gumb „Oznaka je pogrešna” samo s pravom. U
// popisu su sve oznake letve, i one starije od vremena koje prognoza čita.
func TestPopisOznakaKvara(t *testing.T) {
	p, uPrognozi, repo := postavaOznake(t, &kvaroviSPamcenjem{})
	ctx := context.Background()
	od := time.Now().Add(-48 * time.Hour).Truncate(time.Hour)
	k := models.KvarUredjaja{Letva: uPrognozi.Code, Od: od, Oznacio: "Ana Anić", Razlog: "ne javlja se"}
	if err := repo.Oznaci(ctx, &k, od.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Zatvori(ctx, k.ID, "Ivo Ivić", "iivic", od.Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	stara := models.KvarUredjaja{Letva: uPrognozi.Code, Od: od.Add(-plato.NajdaljeUnatrag - 72*time.Hour)}
	if err := repo.Oznaci(ctx, &stara, stara.Od.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Zatvori(ctx, stara.ID, "Ivo Ivić", "iivic", stara.Od.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	put := "/readings/station/" + uPrognozi.ID.String()
	stranica := kaoKorisnik(p.mux, http.MethodGet, put, nil, true).Body.String()
	for _, dio := range []string{"data-oznake-kvara", "Oznake kvara uređaja (2)", "Od " + satOznake(od) + " do " + satOznake(od.Add(5*time.Hour)) + ".",
		"Označio Ana Anić.", "Zatvorio Ivo Ivić.", "/kvar-uredjaja/" + k.ID + "/obrisi", `name="samo" value="1"`, "/kvar-uredjaja/" + stara.ID + "/obrisi"} {
		if !strings.Contains(stranica, dio) {
			t.Errorf("popis nema %q", dio)
		}
	}
	// stara zatvorena oznaka briše se gumbom u popisu
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/kvar-uredjaja/"+stara.ID+"/obrisi", url.Values{"samo": {"1"}}, true)); v != "success" ||
		tekst != "Oznaka kvara je obrisana kao pogrešna. Prognoza opet uzima očitanja uređaja iz vremena oznake." {
		t.Errorf("brisanje stare oznake: %s %s", v, tekst)
	}
	if bezPrava := kaoKorisnik(p.mux, http.MethodGet, put, nil, false).Body.String(); !strings.Contains(bezPrava, "data-oznake-kvara") ||
		strings.Contains(bezPrava, "Oznaka je pogrešna") {
		t.Error("bez prava: popis ili gumb krivo")
	}
	if _, err := p.baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(kaoKorisnik(p.mux, http.MethodGet, put, nil, true).Body.String(), "data-oznake-kvara") {
		t.Error("popis iz baze bez oznaka")
	}
	if (&ReadingsHandler{}).oznakeLetve(ctx, uPrognozi) != nil {
		t.Error("oznake bez repozitorija")
	}
}

// Dvije otvorene oznake iste letve (s dva računala): gumb u popisu briše
// samo svoju, a potvrda i poruka kažu da uređaj ostaje označen po drugoj;
// gumbi u okviru, uz potvrdu i poruku koje to kažu, zatvaraju ili brišu
// obje.
func TestBrisanjeDvijeOtvoreneOznake(t *testing.T) {
	k := &kvaroviSPamcenjem{}
	p, uPrognozi, repo := postavaOznake(t, k)
	ctx := context.Background()
	od := time.Now().Add(-5 * time.Hour).Truncate(time.Hour)
	druga := func() string {
		t.Helper()
		id := uuid.NewString()
		if _, err := p.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
			VALUES (?, ?, ?, '', 'Ivo Ivić', 'iivic', '', '', ?, ?)`, id, uPrognozi.Code, od.Add(2*time.Hour).UTC(), time.Now().UTC(), time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	prva := models.KvarUredjaja{Letva: uPrognozi.Code, Od: od, Oznacio: "Ana Anić"}
	if err := repo.Oznaci(ctx, &prva, time.Now()); err != nil {
		t.Fatal(err)
	}
	id2 := druga()
	k.stanje = map[string]*plato.Kvar{uPrognozi.Code: {Vrsta: plato.Zaglavljen, Od: od, Traje: true, Oznaka: &plato.Oznaka{ID: prva.ID, Od: od}}}
	put := "/readings/station/" + uPrognozi.ID.String()
	if s := kaoKorisnik(p.mux, http.MethodGet, put, nil, true).Body.String(); !strings.Contains(s,
		"Uređaj nije bio u kvaru? Brišu se sve otvorene oznake (2), a prognoza opet uzima sva njegova očitanja, i ona iz vremena oznaka.") ||
		strings.Count(s, "Briše se samo ova oznaka. Uređaj ostaje označen kao pokvaren po drugoj otvorenoj oznaci, pa prognoza njegova očitanja i dalje ne uzima.") != 2 {
		t.Error("potvrda u okviru ili u popisu ne kaže što se briše")
	}
	// briše se ranija, a poruka kaže početak preostale, kasnije
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/kvar-uredjaja/"+prva.ID+"/obrisi", url.Values{"samo": {"1"}}, true)); v != "success" ||
		tekst != "Oznaka kvara je obrisana. Druga otvorena oznaka ostaje: uređaj je u kvaru od "+satOznake(od.Add(2*time.Hour))+" i prognoza njegova očitanja ne uzima." {
		t.Errorf("brisanje jedne: %s %s", v, tekst)
	}
	if x, err := repo.Kvar(ctx, id2); err != nil || x == nil {
		t.Errorf("gumb u popisu obrisao i drugu oznaku: %+v %v", x, err)
	}
	if s := kaoKorisnik(p.mux, http.MethodGet, put, nil, true).Body.String(); strings.Contains(s, "Briše se samo ova oznaka.") {
		t.Error("potvrda „samo ova” uz jedinu otvorenu oznaku")
	}
	druga()
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/kvar-uredjaja/"+id2+"/obrisi", nil, true)); v != "success" || !strings.Contains(tekst, "Sve otvorene oznake kvara (2)") {
		t.Errorf("brisanje u okviru: %s %s", v, tekst)
	}
	if oznake, err := repo.ZaLetvu(ctx, uPrognozi.Code); err != nil || len(oznake) != 0 {
		t.Errorf("nakon brisanja u okviru ostalo %+v %v", oznake, err)
	}
	if err := repo.Oznaci(ctx, &models.KvarUredjaja{Letva: uPrognozi.Code, Od: od}, time.Now()); err != nil {
		t.Fatal(err)
	}
	id2 = druga()
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/kvar-uredjaja/"+id2+"/zatvori", nil, true)); v != "success" ||
		tekst != "Sve otvorene oznake kvara (2) su zatvorene. Prognoza opet uzima očitanja uređaja od sada." {
		t.Errorf("zatvaranje u okviru: %s %s", v, tekst)
	}
	if oznake, err := repo.ZaLetvu(ctx, uPrognozi.Code); err != nil || len(oznake) != 2 || otvorenih(oznake) != 0 {
		t.Errorf("nakon zatvaranja u okviru %+v %v", oznake, err)
	}
	if prvaOtvorena(nil) != nil {
		t.Error("prva otvorena bez oznaka")
	}
}

// Gumb „Označi kvar uređaja” je na letvi koju prognoza čita, uz pravo;
// nudi početak kvara koji traje, inače zadnje očitanje.
func TestObrazacOznakeKvara(t *testing.T) {
	od := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	k := &kvaroviSPamcenjem{kvaroviZadani: kvaroviZadani{stanje: map[string]*plato.Kvar{
		prognoza.RezerveBudimpeste[0]: {Vrsta: plato.Zaglavljen, Od: od.Add(30 * time.Minute), Traje: true, Cm: 412}}}}
	p, uPrognozi, _ := postavaOznake(t, k)
	stranica := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+uPrognozi.ID.String(), nil, true).Body.String()
	if !strings.Contains(stranica, "data-obrazac-kvara") || !strings.Contains(stranica, `value="2026-12-15T15:00"`) || !strings.Contains(stranica, ">Spremi oznaku</button>") ||
		!strings.Contains(stranica, "data-kvar-mjerila") || !strings.Contains(stranica, `name="do"`) || !strings.Contains(stranica, "Ostavi prazno ako kvar još traje.") {
		t.Error("obrazac uz automatski kvar")
	}
	if strings.Contains(kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+uPrognozi.ID.String(), nil, false).Body.String(), "data-obrazac-kvara") {
		t.Error("obrazac bez prava")
	}
	if strings.Contains(kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+p.srednji.ID.String(), nil, true).Body.String(), "data-obrazac-kvara") {
		t.Error("obrazac na letvi koju prognoza ne čita i kojoj se očitanja ne preuzimaju")
	}
	zadnje := &models.Reading{MeasuredAt: od.Add(45 * time.Minute)}
	if got := prijedlogPocetka(nil, zadnje, od, time.Time{}); got != "2026-12-15T15:00" {
		t.Errorf("prema zadnjem očitanju %s", got)
	}
	if got := prijedlogPocetka(&plato.Kvar{Od: od}, nil, od.Add(3*time.Hour), time.Time{}); got != "2026-12-15T18:00" {
		t.Errorf("bez kvara koji traje i očitanja %s", got)
	}
	// početak ne pada u zatvorenu oznaku: prvi puni sat iza nje, ali ne
	// poslije sada
	if got := prijedlogPocetka(nil, zadnje, od.Add(5*time.Hour), od.Add(90*time.Minute)); got != "2026-12-15T17:00" {
		t.Errorf("iza zatvorene oznake %s", got)
	}
	if got := prijedlogPocetka(nil, zadnje, od.Add(100*time.Minute), od.Add(90*time.Minute)); got != "2026-12-15T16:00" {
		t.Errorf("oznaka zatvorena maloprije %s", got)
	}
	// zadnje očitanje s računala čiji sat žuri: ne nudi se početak poslije sada
	if got := prijedlogPocetka(nil, &models.Reading{MeasuredAt: od.Add(3 * time.Hour)}, od.Add(90*time.Minute), time.Time{}); got != "2026-12-15T16:00" {
		t.Errorf("očitanje u budućnosti %s", got)
	}
	if krajZadnje(nil) != (time.Time{}) {
		t.Error("kraj bez oznaka")
	}
}

// Kvar se označava na svakoj letvi kojoj se očitanja preuzimaju, i na
// akumulaciji koju program sam ne provjerava. Prognoza je ne čita, pa poruke
// govore o programu, a stadij ostaje iz očitanja prije oznake.
func TestOznakaKvaraNaAkumulaciji(t *testing.T) {
	kv := &kvaroviZadani{izuzete: map[string]bool{"primjerska-luka": true}}
	p := novaPostavaStadija(t, kv)
	p.h.SetOznakeKvara(func() *repository.KvarUredjajaRepository { return p.oznake },
		func(perms *models.UserPermissions, _ string) (bool, error) {
			return perms != nil && perms.IsGlobalAdmin, nil
		})
	p.mux.HandleFunc("POST /readings/station/{id}/kvar-uredjaja", p.h.OznaciKvarUredjaja)
	p.mux.HandleFunc("POST /readings/station/{id}/kvar-uredjaja/{kvar}/zatvori", p.h.ZatvoriKvarUredjaja)
	p.mux.HandleFunc("POST /readings/station/{id}/kvar-uredjaja/{kvar}/obrisi", p.h.ObrisiKvarUredjaja)
	put := "/readings/station/" + p.luka.ID.String()
	od := url.Values{"od": {p.sat.Add(-3 * time.Hour).In(models.Zagreb).Format(oblikSata)}}
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/kvar-uredjaja", od, true)); v != "error" || !strings.Contains(tekst, "ne preuzimaju se") {
		t.Errorf("letva bez preuzimanja: %s %s", v, tekst)
	}
	p.luka.AkumulacijaRetencija, p.luka.JavniUvoz, p.luka.JavniURL = true, true, p.donji.JavniURL
	if err := p.stanice.UpdateStation(context.Background(), p.luka); err != nil {
		t.Fatal(err)
	}
	if s := kaoKorisnik(p.mux, http.MethodGet, put, nil, true).Body.String(); !strings.Contains(s, "Označi kvar uređaja") {
		t.Error("nema gumba na letvi koja se preuzima")
	}
	v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/kvar-uredjaja", od, true))
	if v != "success" || !strings.HasSuffix(tekst, "Program za stadij obrane, graf i arhivu ne uzima njegova očitanja.") {
		t.Errorf("oznaka: %s %s", v, tekst)
	}
	if pr := p.prikaz(t); pr.trenutak.Slucaj != service.KvarOznacen || !strings.Contains(pr.popis, models.PhaseRegular.Label()) {
		t.Errorf("stadij mora biti iz očitanja prije oznake: %+v %q", pr.trenutak, pr.popis)
	}
	oznake, err := p.oznake.ZaLetvu(context.Background(), p.luka.Code)
	if err != nil || len(oznake) != 1 {
		t.Fatalf("oznake %+v %v", oznake, err)
	}
	if v, tekst = poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/kvar-uredjaja/"+oznake[0].ID+"/zatvori", nil, true)); v != "success" ||
		tekst != "Oznaka kvara je zatvorena. Program opet uzima očitanja uređaja od sada." {
		t.Errorf("zatvaranje: %s %s", v, tekst)
	}
	if v, tekst = poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/kvar-uredjaja/"+oznake[0].ID+"/obrisi", url.Values{"samo": {"1"}}, true)); v != "success" ||
		tekst != porukaBrisanja(1, "Program") {
		t.Errorf("brisanje: %s %s", v, tekst)
	}
}

// Stavljanje, zatvaranje i brisanje oznake s pravom, uz poruke greške:
// druga oznaka, letva kojoj se očitanja ne preuzimaju, bez prava, bez početka, u
// budućnosti, tuđa ili nepostojeća oznaka. Nakon svake promjene stanje se
// zaboravlja.
func TestRadnjeOznakeKvara(t *testing.T) {
	k := &kvaroviSPamcenjem{}
	p, uPrognozi, repo := postavaOznake(t, k)
	put := "/readings/station/" + uPrognozi.ID.String() + "/kvar-uredjaja"
	od := time.Now().Add(-3 * time.Hour).In(models.Zagreb).Format("2006-01-02T15:04")
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put, url.Values{"od": {od}, "razlog": {" ne javlja se "}}, true)); v != "success" || !strings.Contains(tekst, "označen kao pokvaren") {
		t.Fatalf("oznaka: %s %s", v, tekst)
	}
	oznake, err := repo.ZaLetvu(context.Background(), uPrognozi.Code)
	if err != nil || len(oznake) != 1 || oznake[0].Oznacio != "Ana Anić" || oznake[0].Razlog != "ne javlja se" || oznake[0].Od.Minute() != 0 {
		t.Fatalf("upisano %+v %v", oznake, err)
	}
	id := oznake[0].ID
	for _, s := range []struct {
		ime, put string
		forma    url.Values
		admin    bool
		greska   string
	}{
		{"druga", put, url.Values{"od": {od}}, true, ", a oznaka još traje. Raniji kvar koji je već prošao označi s „Do kada”."},
		{"ne preuzima se", "/readings/station/" + p.srednji.ID.String() + "/kvar-uredjaja", url.Values{"od": {od}}, true, "očitanja letve Srednji Brod ne preuzimaju se s mjernog uređaja"},
		{"bez prava", put, url.Values{"od": {od}}, false, "Nemaš pravo"},
		{"zatvaranje bez prava", put + "/" + id + "/zatvori", nil, false, "Nemaš pravo"},
		{"nepostojeća", put + "/nema/zatvori", nil, true, "nije pronađena"},
		{"tuđa", "/readings/station/" + p.donji.ID.String() + "/kvar-uredjaja/" + id + "/obrisi", nil, true, "nije pronađena"},
	} {
		if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, s.put, s.forma, s.admin)); v != "error" || !strings.Contains(tekst, s.greska) {
			t.Errorf("%s: %s %s", s.ime, v, tekst)
		}
	}
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/"+id+"/zatvori", nil, true)); v != "success" ||
		tekst != "Oznaka kvara je zatvorena. Prognoza opet uzima očitanja uređaja od sada." {
		t.Errorf("zatvaranje: %s %s", v, tekst)
	}
	if x, err := repo.Kvar(context.Background(), id); err != nil || x == nil || x.Aktivan() || x.Zatvorio != "Ana Anić" {
		t.Errorf("zatvorena %+v %v", x, err)
	}
	for _, s := range []struct{ ime, od, greska string }{
		{"bez početka", "", models.ErrPocetakKvara.Error()},
		{"u budućnosti", time.Now().Add(3 * time.Hour).In(models.Zagreb).Format("2006-01-02T15:04"), models.ErrKvarUBuducnosti.Error()},
	} {
		if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put, url.Values{"od": {s.od}}, true)); v != "error" || !strings.Contains(tekst, s.greska) {
			t.Errorf("%s: %s %s", s.ime, v, tekst)
		}
	}
	// zatvorenu oznaku briše gumb u popisu oznaka
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/"+id+"/obrisi", url.Values{"samo": {"1"}}, true)); v != "success" || !strings.Contains(tekst, "obrisana kao pogrešna") {
		t.Errorf("brisanje: %s %s", v, tekst)
	}
	if x, err := repo.Kvar(context.Background(), id); err != nil || x != nil {
		t.Errorf("obrisana %+v %v", x, err)
	}
	// i nepostojeća ili tuđa oznaka zaboravlja stanje svoje letve
	if z := k.zaboravljeno; len(z) != 5 || z[0] != uPrognozi.Code || z[1] != uPrognozi.Code || z[2] != p.donji.Code {
		t.Errorf("zaboravljeno %v", z)
	}
	if w := kaoKorisnik(p.mux, http.MethodPost, "/readings/station/"+uuid.NewString()+"/kvar-uredjaja", nil, true); w.Code != http.StatusNotFound {
		t.Errorf("nepostojeća letva %d", w.Code)
	}
}

// Nova oznaka smije početi tek od prvog punog sata iza kraja zadnje
// zatvorene oznake letve, kao i zadani početak; sat zatvaranja pripada
// zatvorenoj oznaci, i kad je zatvorena točno na sat.
func TestPreklapanjeOznaka(t *testing.T) {
	p, uPrognozi, repo := postavaOznake(t, &kvaroviSPamcenjem{})
	ctx := context.Background()
	sada := time.Now()
	stara := models.KvarUredjaja{Letva: uPrognozi.Code, Od: sada.Add(-10 * time.Hour).Truncate(time.Hour)}
	if err := repo.Oznaci(ctx, &stara, sada); err != nil {
		t.Fatal(err)
	}
	kraj := sada.Add(-3 * time.Hour)
	if _, err := repo.Zatvori(ctx, stara.ID, "Ivo Ivić", "iivic", kraj); err != nil {
		t.Fatal(err)
	}
	put := "/readings/station/" + uPrognozi.ID.String() + "/kvar-uredjaja"
	polje := func(t time.Time) url.Values {
		return url.Values{"od": {t.In(models.Zagreb).Format("2006-01-02T15:04")}}
	}
	for _, od := range []time.Time{stara.Od.Add(2 * time.Hour), stara.Od.Add(-5 * time.Hour), kraj.Truncate(time.Hour)} {
		if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put, polje(od), true)); v != "error" ||
			tekst != "Kvar nije označen: uređaj je već bio označen kao pokvaren do "+satOznake(kraj)+". Upiši početak poslije toga." {
			t.Errorf("početak %s: %s %s", od, v, tekst)
		}
	}
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put, polje(kraj.Add(time.Hour)), true)); v != "success" {
		t.Errorf("početak u prvom satu iza zatvaranja: %s %s", v, tekst)
	}
	// zatvorena točno na sat: i taj sat pripada oznaci
	naSat := time.Date(2026, 12, 18, 15, 0, 0, 0, models.Zagreb)
	oznake := []models.KvarUredjaja{{Od: naSat.Add(-5 * time.Hour), Do: &naSat}}
	kasnije := naSat.Add(3 * time.Hour)
	if got := preklapanje(naSat, oznake, kasnije); got != "Kvar nije označen: uređaj je već bio označen kao pokvaren do 18. 12. u 15 h. Upiši početak poslije toga." {
		t.Errorf("početak u satu zatvaranja na sat: %q", got)
	}
	if preklapanje(naSat.Add(time.Hour), oznake, kasnije) != "" || preklapanje(sada, nil, sada) != "" {
		t.Error("preklapanje od prvog slobodnog sata ili bez oznaka")
	}
	if got := prijedlogPocetka(nil, &models.Reading{MeasuredAt: naSat}, kasnije, naSat); got != "2026-12-18T16:00" {
		t.Errorf("zadani početak iza oznake zatvorene na sat: %s", got)
	}
	// zatvorena u tekućem satu (prerano „Uređaj opet radi”): kvar se da
	// označiti odmah, od tog sata
	maloprije := naSat.Add(10 * time.Minute)
	oznake[0].Do = &maloprije
	if got := preklapanje(naSat, oznake, naSat.Add(20*time.Minute)); got != "" {
		t.Errorf("početak u tekućem satu iza zatvaranja: %q", got)
	}
	if preklapanje(naSat.Add(-time.Hour), oznake, naSat.Add(20*time.Minute)) == "" || preklapanje(naSat, oznake, naSat.Add(80*time.Minute)) == "" {
		t.Error("početak prije tekućeg sata ili sat poslije zatvaranja")
	}
	if got := prijedlogPocetka(nil, &models.Reading{MeasuredAt: naSat}, naSat.Add(20*time.Minute), maloprije); got != "2026-12-18T15:00" {
		t.Errorf("zadani početak iza oznake zatvorene u tekućem satu: %s", got)
	}
}

// Greška baze: oznaka nije spremljena ni zatvorena ni obrisana, a poruka
// kaže da se pokuša ponovno.
func TestOznakaKvaraGreskaBaze(t *testing.T) {
	p, uPrognozi, repo := postavaOznake(t, &kvaroviSPamcenjem{})
	k := models.KvarUredjaja{Letva: uPrognozi.Code, Od: time.Now().Add(-time.Hour)}
	if err := repo.Oznaci(context.Background(), &k, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.baza.Exec(`CREATE TRIGGER bez_verzije BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'knjiga'); END`); err != nil {
		t.Fatal(err)
	}
	put := "/readings/station/" + uPrognozi.ID.String() + "/kvar-uredjaja/" + k.ID
	for _, radnja := range []string{"/zatvori", "/obrisi", "/obrisi?samo=1"} {
		if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+radnja, nil, true)); v != "error" || !strings.Contains(tekst, "Pokušaj ponovno") {
			t.Errorf("%s: %s %s", radnja, v, tekst)
		}
	}
	if _, err := p.baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	od := time.Now().Add(-time.Hour).In(models.Zagreb).Format("2006-01-02T15:04")
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, "/readings/station/"+uPrognozi.ID.String()+"/kvar-uredjaja", url.Values{"od": {od}}, true)); v != "error" || !strings.Contains(tekst, "Pokušaj ponovno") {
		t.Errorf("oznaka: %s %s", v, tekst)
	}
	if porukaOznakeKvara(errors.New("x")) != "spremanje nije uspjelo. Pokušaj ponovno." {
		t.Error("poruka greške baze")
	}
}

// Pravo na oznaku: tko smije uređivati letvu ili ručno pokrenuti prognozu.
func TestPravoNaOznakuKvara(t *testing.T) {
	s := &Server{}
	if ok, err := s.smijeOznacitiKvar(nil, "x"); err != nil || ok {
		t.Errorf("nil perms: (%v, %v)", ok, err)
	}
	if ok, err := s.smijeOznacitiKvar(&models.UserPermissions{}, "x"); err != nil || ok {
		t.Errorf("bez prava: (%v, %v)", ok, err)
	}
	if ok, err := s.smijeOznacitiKvar(&models.UserPermissions{IsGlobalAdmin: true}, "x"); err != nil || !ok {
		t.Errorf("globalni administrator: (%v, %v)", ok, err)
	}
	var h ReadingsHandler
	if ok, err := h.pravoNaOznaku(&models.UserPermissions{IsGlobalAdmin: true}, &models.Station{Code: "x"}); err != nil || ok {
		t.Errorf("pravo bez repozitorija: (%v, %v)", ok, err)
	}
	h.SetOznakeKvara(s.oznakeKvara, s.smijeOznacitiKvar)
	if ok, err := h.pravoNaOznaku(&models.UserPermissions{IsGlobalAdmin: true}, &models.Station{Code: "x"}); err != nil || ok {
		t.Errorf("pravo bez baze: (%v, %v)", ok, err)
	}
	p := novaPostavaKvara(t, kvaroviZadani{})
	if (&Server{db: p.baza, recorder: p.rec}).oznakeKvara() == nil {
		t.Error("repozitorij uz bazu")
	}
}

// Stranica otvorena od prije pokazuje okvir oznake koju je u međuvremenu
// netko zatvorio i stavio novu: „Uređaj opet radi” i „Oznaka je pogrešna”
// iz okvira ne javljaju uspjeh i ne diraju ni staru ni novu oznaku, nego
// kažu da je uređaj i dalje označen po novoj.
func TestOkvirZastarjeleStranice(t *testing.T) {
	k := &kvaroviSPamcenjem{}
	p, uPrognozi, repo := postavaOznake(t, k)
	ctx := context.Background()
	od := time.Now().Add(-5 * time.Hour).Truncate(time.Hour)
	stara := models.KvarUredjaja{Letva: uPrognozi.Code, Od: od}
	if err := repo.Oznaci(ctx, &stara, time.Now()); err != nil {
		t.Fatal(err)
	}
	put := "/readings/station/" + uPrognozi.ID.String() + "/kvar-uredjaja/" + stara.ID
	if v, _ := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/zatvori", nil, true)); v != "success" {
		t.Fatalf("prvo zatvaranje: %s", v)
	}
	for _, x := range []struct{ radnja, sto string }{{"/zatvori", "zatvoreno"}, {"/obrisi", "obrisano"}} {
		if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+x.radnja, nil, true)); v != "error" ||
			tekst != "Ništa nije "+x.sto+": ta je oznaka kvara u međuvremenu zatvorena." {
			t.Errorf("%s bez otvorene: %s %s", x.radnja, v, tekst)
		}
	}
	zatvorena, err := repo.Kvar(ctx, stara.ID)
	if err != nil || zatvorena == nil || zatvorena.Do == nil {
		t.Fatalf("stara nije zatvorena: %+v %v", zatvorena, err)
	}
	nova := models.KvarUredjaja{Letva: uPrognozi.Code, Od: zatvorena.Do.Truncate(time.Hour)}
	if err := repo.Oznaci(ctx, &nova, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ radnja, sto, uputa string }{
		{"/zatvori", "zatvoreno", "Ako opet radi, klikni još jednom „Uređaj opet radi”."},
		{"/obrisi", "obrisano", "Ako nije bio u kvaru, klikni još jednom „Oznaka je pogrešna”."},
	} {
		if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+x.radnja, nil, true)); v != "error" ||
			tekst != "Ništa nije "+x.sto+": ta je oznaka kvara u međuvremenu zatvorena. Uređaj je i dalje označen kao pokvaren od "+
				satOznake(nova.Od)+". "+x.uputa {
			t.Errorf("%s uz novu otvorenu: %s %s", x.radnja, v, tekst)
		}
	}
	if oznake, err := repo.ZaLetvu(ctx, uPrognozi.Code); err != nil || len(oznake) != 2 || otvorenih(oznake) != 1 {
		t.Errorf("zastarjela stranica promijenila oznake: %+v %v", oznake, err)
	}
	if z := k.zaboravljeno; len(z) != 5 {
		t.Errorf("odbijeni klik ne zaboravlja stanje: %v", z)
	}
	// Zatvorenu oznaku i dalje briše gumb u popisu; nova počinje u satu u
	// kojem je stara zatvorena, pa poruka o prognozi ništa ne tvrdi.
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/obrisi", url.Values{"samo": {"1"}}, true)); v != "success" || tekst != "Oznaka kvara je obrisana kao pogrešna." {
		t.Errorf("brisanje zatvorene iz popisa: %s %s", v, tekst)
	}
}

// Kad druga oznaka letve pokriva dio vremena obrisane (dvije otvorene s
// dva računala zatvorene zajedno), poruka ne tvrdi da prognoza opet uzima
// očitanja iz vremena oznake.
func TestBrisanjeOznakeKojuPokrivaDruga(t *testing.T) {
	k := &kvaroviSPamcenjem{}
	p, uPrognozi, repo := postavaOznake(t, k)
	ctx := context.Background()
	od := time.Now().Add(-5 * time.Hour).Truncate(time.Hour)
	x := models.KvarUredjaja{Letva: uPrognozi.Code, Od: od}
	if err := repo.Oznaci(ctx, &x, time.Now()); err != nil {
		t.Fatal(err)
	}
	y := uuid.NewString()
	if _, err := p.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES (?, ?, ?, '', 'Ivo Ivić', 'iivic', '', '', ?, ?)`, y, uPrognozi.Code, od.Add(2*time.Hour).UTC(), time.Now().UTC(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.Zatvori(ctx, x.ID, "Ana Anić", "aanic", time.Now()); err != nil || n != 2 {
		t.Fatalf("zatvaranje obiju: %d %v", n, err)
	}
	put := "/readings/station/" + uPrognozi.ID.String() + "/kvar-uredjaja/"
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+x.ID+"/obrisi", url.Values{"samo": {"1"}}, true)); v != "success" || tekst != "Oznaka kvara je obrisana kao pogrešna." {
		t.Errorf("brisanje oznake koju druga pokriva: %s %s", v, tekst)
	}
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+y+"/obrisi", url.Values{"samo": {"1"}}, true)); v != "success" || tekst != porukaBrisanja(1, "Prognoza") {
		t.Errorf("brisanje zadnje: %s %s", v, tekst)
	}
	// Gumb u okviru: zatvorena oznaka i dalje pokriva sat u kojem počinje
	// obrisana otvorena, pa je poruka ista kao iz popisa.
	z := models.KvarUredjaja{Letva: uPrognozi.Code, Od: od.Add(-time.Hour)}
	if err := repo.Oznaci(ctx, &z, time.Now()); err != nil {
		t.Fatal(err)
	}
	zatvoreno := time.Now()
	if _, err := repo.Zatvori(ctx, z.ID, "Ana Anić", "aanic", zatvoreno); err != nil {
		t.Fatal(err)
	}
	o := models.KvarUredjaja{Letva: uPrognozi.Code, Od: zatvoreno.Truncate(time.Hour)}
	if err := repo.Oznaci(ctx, &o, time.Now()); err != nil {
		t.Fatal(err)
	}
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+o.ID+"/obrisi", nil, true)); v != "success" || tekst != "Oznaka kvara je obrisana kao pogrešna." {
		t.Errorf("brisanje u okviru uz zatvorenu koja pokriva sat: %s %s", v, tekst)
	}
	if x, err := repo.Kvar(ctx, z.ID); err != nil || x == nil {
		t.Errorf("okvir obrisao zatvorenu oznaku: %+v %v", x, err)
	}
	sada := time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return sada.Add(time.Duration(h) * time.Hour) }
	kraj := sat(-3)
	zatvorena := models.KvarUredjaja{Od: sat(-5), Do: &kraj}
	for _, s := range []struct {
		ime    string
		k      models.KvarUredjaja
		ostale []models.KvarUredjaja
		jos    bool
	}{
		{"otvorena počinje u zatvorenoj", zatvorena, []models.KvarUredjaja{{Od: sat(-3)}}, true},
		{"otvorena iza zatvorene", zatvorena, []models.KvarUredjaja{{Od: sat(-2)}}, false},
		{"zatvorena prije otvorene", models.KvarUredjaja{Od: sat(-2)}, []models.KvarUredjaja{zatvorena}, false},
		{"zatvorena do početka otvorene", models.KvarUredjaja{Od: sat(-3)}, []models.KvarUredjaja{zatvorena}, true},
	} {
		if pokrivaJos(s.k, s.ostale, sada) != s.jos {
			t.Errorf("%s: pokriva %v", s.ime, !s.jos)
		}
	}
	if porukaJedne(nil, nil, sada, "Prognoza") != porukaBrisanja(1, "Prognoza") {
		t.Error("poruka bez obrisane oznake")
	}
	dvije := []models.KvarUredjaja{zatvorena, {Od: sat(-3)}, {Od: sat(-2)}}
	if porukaOkvira(2, dvije, sada, "Prognoza") != "Sve otvorene oznake kvara (2) obrisane su kao pogrešne." || porukaOkvira(2, dvije[2:], sada, "Prognoza") != porukaBrisanja(2, "Prognoza") {
		t.Error("poruka okvira za dvije otvorene")
	}
}

// Potvrda brisanja zatvorene oznake u popisu kaže da prognoza ta očitanja
// i dalje ne uzima kad dio njezina vremena pokriva druga oznaka: dvije
// zatvorene koje se preklapaju, i zatvorena uz otvorenu koja počinje u
// njezinu satu zatvaranja. Sama zatvorena oznaka ima dosadašnju potvrdu
// (Odluke (18. 12. 2026.)).
func TestPotvrdaZatvoreneKojuPokrivaDruga(t *testing.T) {
	const pokriva = "Uređaj nije bio u kvaru? Oznaka se briše. Dio istog vremena pokriva druga oznaka kvara, pa prognoza ta očitanja i dalje ne uzima."
	const sama = "Uređaj nije bio u kvaru? Oznaka se briše, a prognoza opet uzima sva njegova očitanja, i ona iz vremena oznake."
	k := &kvaroviSPamcenjem{}
	p, uPrognozi, repo := postavaOznake(t, k)
	ctx := context.Background()
	stranica := func() string {
		return kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+uPrognozi.ID.String(), nil, true).Body.String()
	}
	od := time.Now().Add(-5 * time.Hour).Truncate(time.Hour)
	x := models.KvarUredjaja{Letva: uPrognozi.Code, Od: od}
	if err := repo.Oznaci(ctx, &x, time.Now()); err != nil {
		t.Fatal(err)
	}
	y := uuid.NewString()
	if _, err := p.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES (?, ?, ?, '', 'Ivo Ivić', 'iivic', '', '', ?, ?)`, y, uPrognozi.Code, od.Add(2*time.Hour).UTC(), time.Now().UTC(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.Zatvori(ctx, x.ID, "Ana Anić", "aanic", time.Now()); err != nil || n != 2 {
		t.Fatalf("zatvaranje obiju: %d %v", n, err)
	}
	if s := stranica(); strings.Count(s, pokriva) != 2 || strings.Contains(s, sama) {
		t.Error("dvije zatvorene koje se preklapaju: potvrda ne kaže da druga pokriva isto vrijeme")
	}
	if _, err := repo.ObrisiSamo(ctx, y); err != nil {
		t.Fatal(err)
	}
	if s := stranica(); strings.Contains(s, pokriva) || strings.Count(s, sama) != 1 {
		t.Error("sama zatvorena oznaka: potvrda nije dosadašnja")
	}
	zatvorena, err := repo.Kvar(ctx, x.ID)
	if err != nil || zatvorena == nil || zatvorena.Do == nil {
		t.Fatalf("x nije zatvorena: %+v %v", zatvorena, err)
	}
	if err := repo.Oznaci(ctx, &models.KvarUredjaja{Letva: uPrognozi.Code, Od: zatvorena.Do.Truncate(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if s := stranica(); strings.Count(s, pokriva) != 2 || strings.Contains(s, sama) {
		t.Error("zatvorena uz otvorenu iz njezina sata zatvaranja: obje potvrde moraju javiti da druga pokriva dio vremena")
	}
	// isto, bez baze i sata
	sada := time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)
	kraj := sada.Add(-2 * time.Hour)
	stara := models.KvarUredjaja{ID: "s", Od: sada.Add(-6 * time.Hour), Do: &kraj}
	for _, s := range []struct {
		ime     string
		oznake  []models.KvarUredjaja
		pokriva bool
	}{
		{"otvorena u satu zatvaranja", []models.KvarUredjaja{{ID: "o", Od: kraj.Truncate(time.Hour)}, stara}, true},
		{"otvorena sat poslije", []models.KvarUredjaja{{ID: "o", Od: kraj.Add(time.Hour)}, stara}, false},
	} {
		if r := popisOznaka(s.oznake, sada); r[1].PokrivaDruga != s.pokriva || r[0].PokrivaDruga != s.pokriva {
			t.Errorf("%s: %+v", s.ime, r)
		}
	}
}

// Dok uređaj ima otvorenu oznaku, stranica nudi obrazac samo za kvar koji
// je već prošao: „Do kada” je obavezan i mora biti prije sata u kojem
// otvorena oznaka počinje. Obrazac stoji ispod okvira otvorene oznake.
// Test ide kroz stranicu: iz obrasca uzme adresu, pa pošalje polja koja
// obrazac ima.
func TestObrazacProslogKvaraUzOtvorenuOznaku(t *testing.T) {
	k := &kvaroviSPamcenjem{kvaroviZadani: kvaroviZadani{stanje: map[string]*plato.Kvar{}}}
	p, uPrognozi, repo := postavaOznake(t, k)
	ctx := context.Background()
	sat := bezPrijelaza(time.Now().Truncate(time.Hour))
	otvorena := models.KvarUredjaja{Letva: uPrognozi.Code, Od: sat.Add(-2 * time.Hour), Oznacio: "Ana Anić"}
	if err := repo.Oznaci(ctx, &otvorena, time.Now()); err != nil {
		t.Fatal(err)
	}
	k.stanje[uPrognozi.Code] = &plato.Kvar{Vrsta: plato.Zaglavljen, Od: otvorena.Od, Traje: true,
		Oznaka: &plato.Oznaka{ID: otvorena.ID, Od: otvorena.Od, Oznacio: otvorena.Oznacio}}
	stranica := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+uPrognozi.ID.String(), nil, true).Body.String()
	okvir := strings.Index(stranica, "Mjerni uređaj je u kvaru od "+satOznake(otvorena.Od)+".")
	if okvir < 0 || okvir > strings.Index(stranica, "data-obrazac-kvara") {
		t.Error("nema okvira otvorene oznake iznad obrasca")
	}
	obrazac := regexp.MustCompile(`(?s)<details class="letva-oznaka-kvara" data-obrazac-kvara>.*?</details>`).FindString(stranica)
	zadnji := otvorena.Od.Add(-time.Hour).In(models.Zagreb).Format(oblikSata)
	for _, dio := range []string{">Označi i raniji kvar koji je već prošao</summary>", `name="od"`, `value="` + zadnji + `" step="3600" max="` + zadnji + `" required>`,
		`name="do" class="form-control max-w-18" step="3600" aria-describedby="kvar-do-uputa" max="` + zadnji + `" required>`,
		"Upiši kraj prije " + satOznake(otvorena.Od) + ", kad počinje oznaka koja još traje."} {
		if !strings.Contains(obrazac, dio) {
			t.Errorf("obrazac nema %q", dio)
		}
	}
	if strings.Contains(obrazac, "Ostavi prazno ako kvar još traje.") {
		t.Error("uz otvorenu oznaku obrazac nudi i otvorenu")
	}
	akcija := regexp.MustCompile(`<form method="POST" action="([^"]+)"`).FindStringSubmatch(obrazac)
	if akcija == nil {
		t.Fatal("obrazac nema adrese")
	}
	polje := func(t time.Time) string { return t.In(models.Zagreb).Format(oblikSata) }
	posalji := func(forma url.Values) (string, string) {
		t.Helper()
		return poruka(t, kaoKorisnik(p.mux, http.MethodPost, akcija[1], forma, true))
	}
	od, do := sat.Add(-10*time.Hour), sat.Add(-8*time.Hour)
	if v, tekst := posalji(url.Values{"od": {polje(od)}, "do": {polje(do)}}); v != "success" || !strings.Contains(tekst, "od "+satOznake(od)+" do "+satOznake(do)+".") {
		t.Errorf("raniji kvar: %s %s", v, tekst)
	}
	uzOtvorenu := "Kvar nije označen: uređaj je već označen kao pokvaren od " + satOznake(otvorena.Od) + ", a oznaka još traje."
	for _, s := range []struct {
		ime    string
		forma  url.Values
		greska string
	}{
		{"bez kraja", url.Values{"od": {polje(sat.Add(-20 * time.Hour))}}, uzOtvorenu + " Raniji kvar koji je već prošao označi s „Do kada”."},
		{"kraj u satu otvorene", url.Values{"od": {polje(sat.Add(-5 * time.Hour))}, "do": {polje(otvorena.Od)}}, uzOtvorenu + " Upiši vrijeme koje se s tim ne preklapa."},
	} {
		if v, tekst := posalji(s.forma); v != "error" || tekst != s.greska {
			t.Errorf("%s: %s %s", s.ime, v, tekst)
		}
	}
	if n, err := repo.ZaLetvu(ctx, uPrognozi.Code); err != nil || len(n) != 2 {
		t.Errorf("oznaka %d (%v), želim dvije", len(n), err)
	}
}

// Oznaka zatvorena u satu u kojem počinje u popisu je jedan sat („Samo
// 18. 12. u 21 h.”); zatvorena sat kasnije (i točno na punom satu), dulja
// od dana s krajem u istom satu dana, i otvorena ostaju „Od … do …” i
// „Od …, još traje.” (Odluke (18. 12. 2026.)).
func TestRedakOznakeUJednomSatu(t *testing.T) {
	k := &kvaroviSPamcenjem{}
	p, uPrognozi, repo := postavaOznake(t, k)
	ctx := context.Background()
	sat := time.Now().Truncate(time.Hour)
	oznaci := func(pocetak time.Time, zatvori time.Duration) models.KvarUredjaja {
		t.Helper()
		o := models.KvarUredjaja{Letva: uPrognozi.Code, Od: pocetak}
		if err := repo.Oznaci(ctx, &o, time.Now()); err != nil {
			t.Fatal(err)
		}
		if zatvori == 0 {
			return o
		}
		kraj := pocetak.Add(zatvori)
		if _, err := repo.Zatvori(ctx, o.ID, "Ana Anić", "aanic", kraj); err != nil {
			t.Fatal(err)
		}
		o.Do = &kraj
		return o
	}
	duljaOdDana := oznaci(sat.Add(-31*time.Hour), 24*time.Hour+30*time.Minute) // isti sat sutradan
	jedanSat := oznaci(sat.Add(-6*time.Hour), 40*time.Minute)
	naPunomSatu := oznaci(sat.Add(-5*time.Hour), time.Hour) // zatvorena točno u idućem punom satu
	dvaSata := oznaci(sat.Add(-3*time.Hour), 70*time.Minute)
	otvorena := oznaci(sat.Add(-time.Hour), 0)
	s := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+uPrognozi.ID.String(), nil, true).Body.String()
	for _, tekst := range []string{
		">Samo " + satOznake(jedanSat.Od) + ".",
		">Od " + satOznake(naPunomSatu.Od) + " do " + satOznake(*naPunomSatu.Do) + ".",
		">Od " + satOznake(duljaOdDana.Od) + " do " + satOznake(*duljaOdDana.Do) + ".",
		">Od " + satOznake(dvaSata.Od) + " do " + satOznake(*dvaSata.Do) + ".",
		">Od " + satOznake(otvorena.Od) + ", još traje.",
	} {
		if !strings.Contains(s, tekst) {
			t.Errorf("u popisu nema %q", tekst)
		}
	}
	if strings.Count(s, ">Samo ") != 1 || strings.Contains(s, "Od "+satOznake(jedanSat.Od)+" do") {
		t.Error("„Samo” nije točno uz oznaku zatvorenu u satu u kojem počinje")
	}
}

// bezPrijelaza je sat od kojeg testovi obrasca računaju prošla vremena:
// sat, ili dva po dva dana ranije, tako da od 49 sati prije njega do sata
// poslije nema prijelaza na ljetno ili zimsko vrijeme. Sat koji se na dan
// prijelaza ponavlja obrazac za početak čita kao prvi, a za kraj kao drugi,
// pa bi test pao tri sata godišnje.
func bezPrijelaza(sat time.Time) time.Time {
	for {
		_, prije := sat.Add(-49 * time.Hour).In(models.Zagreb).Zone()
		if _, poslije := sat.Add(time.Hour).In(models.Zagreb).Zone(); prije == poslije {
			return sat
		}
		sat = sat.Add(-48 * time.Hour)
	}
}

// Uz „Do kada” oznaka nastaje zatvorena, na puni sat, i smije stati između
// starih oznaka i prije otvorene, ali ne smije dirati nijednu. Kraj prije
// početka, u budućnosti ili nečitljiv odbija se porukom što upisati.
func TestOznakaSKrajem(t *testing.T) {
	p, uPrognozi, repo := postavaOznake(t, &kvaroviSPamcenjem{})
	put := "/readings/station/" + uPrognozi.ID.String() + "/kvar-uredjaja"
	sada := time.Now().Truncate(time.Hour)
	sat := bezPrijelaza(sada)
	polje := func(t time.Time) string { return t.In(models.Zagreb).Format(oblikSata) }
	posalji := func(od, do time.Time) (string, string) {
		t.Helper()
		return poruka(t, kaoKorisnik(p.mux, http.MethodPost, put, url.Values{"od": {polje(od)}, "do": {polje(do)}}, true))
	}
	od, do := sat.Add(-10*time.Hour), sat.Add(-8*time.Hour)
	if v, tekst := posalji(od, do.Add(20*time.Minute)); v != "success" || tekst != "Mjerni uređaj je označen kao pokvaren od "+
		satOznake(od)+" do "+satOznake(do)+". Prognoza od sljedećeg izdanja ne uzima njegova očitanja iz tog vremena." {
		t.Fatalf("zatvorena oznaka: %s %s", v, tekst)
	}
	oznake, err := repo.ZaLetvu(context.Background(), uPrognozi.Code)
	if err != nil || len(oznake) != 1 || oznake[0].Do == nil || !oznake[0].Do.Equal(do) || oznake[0].Oznacio != "Ana Anić" || oznake[0].Zatvorio != "" {
		t.Fatalf("upisano %+v %v", oznake, err)
	}
	jedan := sat.Add(-30 * time.Hour)
	if v, tekst := posalji(jedan, jedan); v != "success" || tekst != "Mjerni uređaj je označen kao pokvaren samo "+satOznake(jedan)+
		". Prognoza od sljedećeg izdanja ne uzima njegovo očitanje iz tog sata." {
		t.Errorf("oznaka jednog sata: %s %s", v, tekst)
	}
	// između dviju starih oznaka: pravilo otvorene oznake to bi odbilo
	if v, tekst := posalji(sat.Add(-20*time.Hour), sat.Add(-15*time.Hour)); v != "success" {
		t.Errorf("između starih oznaka: %s %s", v, tekst)
	}
	otvorena := models.KvarUredjaja{Letva: uPrognozi.Code, Od: sat.Add(-3 * time.Hour)}
	if err := repo.Oznaci(context.Background(), &otvorena, time.Now()); err != nil {
		t.Fatal(err)
	}
	if v, tekst := posalji(sat.Add(-6*time.Hour), sat.Add(-4*time.Hour)); v != "success" {
		t.Errorf("prije otvorene oznake: %s %s", v, tekst)
	}
	stranica := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+uPrognozi.ID.String(), nil, true).Body.String()
	if !strings.Contains(stranica, ">Od "+satOznake(od)+" do "+satOznake(do)+". Označio Ana Anić.") || !strings.Contains(stranica, ">Samo "+satOznake(jedan)+".") {
		t.Error("zatvorene oznake nisu u popisu")
	}
	preklapanje := ". Upiši vrijeme koje se s tim ne preklapa."
	for _, s := range []struct {
		ime    string
		od, do time.Time
		greska string
	}{
		{"u zatvorenu", sat.Add(-12 * time.Hour), od, "Kvar nije označen: uređaj je već označen kao pokvaren od " + satOznake(od) + " do " + satOznake(do) + preklapanje},
		{"od sata zatvaranja", do, do.Add(time.Hour), "već označen kao pokvaren od " + satOznake(od)},
		{"preko jednog sata", jedan.Add(-time.Hour), jedan.Add(time.Hour), "već označen kao pokvaren samo " + satOznake(jedan) + preklapanje},
		{"u otvorenu", sat.Add(-4 * time.Hour), sat.Add(-2 * time.Hour), "od " + satOznake(otvorena.Od) + ", a oznaka još traje" + preklapanje},
		{"kraj prije početka", sat.Add(-40 * time.Hour), sat.Add(-41 * time.Hour), "Kvar nije označen: „Do kada” (" + satOznake(sat.Add(-41*time.Hour)) +
			") je prije „Od kada” (" + satOznake(sat.Add(-40*time.Hour)) + "). Upiši kraj koji nije prije početka."},
		{"kraj u budućnosti", sat.Add(-40 * time.Hour), sada.Add(2 * time.Hour), "„Do kada” je u budućnosti. Upiši sat do sada"},
	} {
		if v, tekst := posalji(s.od, s.do); v != "error" || !strings.Contains(tekst, s.greska) {
			t.Errorf("%s: %s %s", s.ime, v, tekst)
		}
	}
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put, url.Values{"od": {polje(sat.Add(-40 * time.Hour))}, "do": {"sutra"}}, true)); v != "error" ||
		!strings.Contains(tekst, "„Do kada” se ne da pročitati") {
		t.Errorf("nečitljiv kraj: %s %s", v, tekst)
	}
	if n, err := repo.ZaLetvu(context.Background(), uPrognozi.Code); err != nil || len(n) != 5 {
		t.Errorf("oznaka %d (%v), želim pet", len(n), err)
	}
}

// Kvar mjernog uređaja označava i tko na dionici letve samo radi, npr.
// vodočuvar, iako letvu u registru ne mijenja (Odluke (18. 12. 2026.) i
// (25. 12. 2026.)). Arhivu letve mijenja samo tko mijenja i letvu.
func TestOznakaKvaraNijeIzmjenaRegistra(t *testing.T) {
	l := novaLetvaSPravima(t)
	s := &Server{stationService: l.stations}
	for _, x := range []struct {
		opis          string
		perms         *models.UserPermissions
		letva         string
		uredi, oznaci bool
	}{
		{"rukovoditelj dionice", sDioniceLetve(), " primjerovo ", true, true},
		{"vodočuvar dionice", pravaDuznosti(models.RoleWaterGuard, models.ScopeSection, "P", 1, "P.1.1"), "primjerovo", false, true},
		{"vodočuvar druge dionice", pravaDuznosti(models.RoleWaterGuard, models.ScopeSection, "P", 1, "P.1.2"), "primjerovo", false, false},
		{"dežurni operater", pravaDuznosti(models.RoleOperator, models.ScopeSector, "P", 0, ""), "primjerovo", false, true},
		{"rukovoditelj područja", pravaDuznosti(models.RoleAreaLeader, models.ScopeArea, "P", 1, ""), "primjerovo", true, true},
		{"rukovoditelj sektora", pravaDuznosti(models.RoleSectorLeader, models.ScopeSector, "P", 0, ""), "primjerovo", true, true},
		{"rukovoditelj drugog područja", pravaDuznosti(models.RoleAreaLeader, models.ScopeArea, "P", 2, ""), "primjerovo", false, false},
		{"skladištar", pravaDuznosti(models.RoleWarehouseKeeper, models.ScopeArea, "P", 1, ""), "primjerovo", false, false},
		{"letva koje nema", sDioniceLetve(), "nema-je", false, false},
		{"bez šifre", sDioniceLetve(), " ", false, false},
		{"bez prijave", nil, "primjerovo", false, false},
		{"globalni administrator", &models.UserPermissions{IsGlobalAdmin: true}, "nema-je", true, true},
	} {
		if got, err := s.smijeUrediLetvu(x.perms, x.letva); err != nil || got != x.uredi {
			t.Errorf("%s: izmjena letve = (%v, %v), očekivano (%v, nil)", x.opis, got, err, x.uredi)
		}
		if got, err := s.smijeOznacitiKvar(x.perms, x.letva); err != nil || got != x.oznaci {
			t.Errorf("%s: oznaka kvara = (%v, %v), očekivano (%v, nil)", x.opis, got, err, x.oznaci)
		}
	}
	if got := s.nazivLetvePoSifri(context.Background(), "primjerovo"); got == "" {
		t.Error("nazivLetvePoSifri za postojeću letvu je prazan")
	}
	if got := s.nazivLetvePoSifri(context.Background(), "nema-je"); got != "" {
		t.Errorf("nazivLetvePoSifri za nepostojeću letvu: %q", got)
	}
	if got := (&Server{}).nazivLetvePoSifri(context.Background(), "primjerovo"); got != "" {
		t.Errorf("nazivLetvePoSifri bez servisa: %q", got)
	}
}

// Kad se registar ne da pročitati, nitko osim globalnog administratora ne
// dobiva pravo na letvu, a provjera javlja grešku čitanja umjesto šutljive
// zabrane.
func TestPravoNaLetvuKadSeBazaNeCita(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	s := &Server{stationService: service.NewStationService(repository.NewStationRepository(baza, rec),
		service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker()), service.NewSSEBroker())}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.smijeUrediLetvu(sDioniceLetve(), "primjerovo"); ok || err == nil {
		t.Errorf("nečitljiv registar (uredi): ok=%v err=%v", ok, err)
	}
	if ok, err := s.smijeOznacitiKvar(sDioniceLetve(), "primjerovo"); ok || err == nil {
		t.Errorf("nečitljiv registar (kvar): ok=%v err=%v", ok, err)
	}
	if ok, err := s.smijeUrediLetvu(&models.UserPermissions{IsGlobalAdmin: true}, "primjerovo"); !ok || err != nil {
		t.Errorf("globalni administrator: ok=%v err=%v", ok, err)
	}
	if _, _, _, err := s.koteNuleLetve("primjerovo"); err == nil {
		t.Error("koteNuleLetve na zatvorenoj bazi treba vratiti grešku")
	}
	if got := s.nazivLetvePoSifri(context.Background(), "primjerovo"); got != "" {
		t.Errorf("nazivLetvePoSifri na zatvorenoj bazi: %q", got)
	}
	if k, n := s.karticaLetve(context.Background(), "primjerovo"); k != "" || n != "" {
		t.Errorf("karticaLetve na zatvorenoj bazi: %q %q", k, n)
	}
}

// Kad provjera prava za oznaku kvara padne pri čitanju baze, osoba ne dobiva
// poruku „Nemaš pravo” nego kratku poruku da pokuša ponovno, a stranica se
// i dalje prikaže.
func TestOznakaKvaraGreskaCitanjaPrava(t *testing.T) {
	p, st, repo := postavaOznake(t, &kvaroviSPamcenjem{})
	kvar := errors.New("sql: baza zauzeta")
	p.h.SetOznakeKvara(func() *repository.KvarUredjajaRepository { return repo },
		func(*models.UserPermissions, string) (bool, error) { return false, kvar })
	r := kaoKorisnik(p.mux, http.MethodPost, "/readings/station/"+st.ID.String()+"/kvar-uredjaja",
		url.Values{"od": {"2026-01-01T08:00"}}, false)
	if r.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, očekivano 303", r.Code)
	}
	loc, err := url.QueryUnescape(r.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(loc, "Nemaš pravo") || strings.Contains(loc, "sql:") {
		t.Errorf("kriva poruka pri grešci čitanja: %q", loc)
	}
	if !strings.Contains(loc, "Pokušaj ponovno") {
		t.Errorf("nedostaje uputa da pokuša ponovno: %q", loc)
	}
	data := &ReadingHistoryData{Permissions: &models.UserPermissions{}}
	if p.h.provjeriOznakuNaStranici(data, st) {
		t.Error("provjeriOznakuNaStranici treba vratiti false uz grešku")
	}
	if data.ErrorMessage == "" || strings.Contains(data.ErrorMessage, "sql:") {
		t.Errorf("ErrorMessage = %q", data.ErrorMessage)
	}
}
