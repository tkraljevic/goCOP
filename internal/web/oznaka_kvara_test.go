package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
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
		func(perms *models.UserPermissions, _ string) bool { return perms != nil && perms.IsGlobalAdmin })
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
		"Prognoza ne uzima njegova očitanja.", "Razlog: ne javlja se", "Uređaj se opet mijenja. Ako radi, makni oznaku.",
		"/kvar-uredjaja/o1/zatvori", "Uređaj opet radi", "/kvar-uredjaja/o1/obrisi", "Oznaka je pogrešna", "Uređaj nije bio u kvaru? Oznaka se briše"} {
		if !strings.Contains(stranica, dio) {
			t.Errorf("stranica nema %q", dio)
		}
	}
	if strings.Contains(stranica, "data-kvar-mjerila") || strings.Contains(stranica, "data-obrazac-kvara") {
		t.Error("uz oznaku i okvir automatskog kvara ili obrazac")
	}
	bezPrava := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+p.donji.ID.String(), nil, false).Body.String()
	if !strings.Contains(bezPrava, "data-oznaka-kvara") || strings.Contains(bezPrava, "Uređaj opet radi") || strings.Contains(bezPrava, "data-oznaka-mijenja") {
		t.Error("bez prava: okvir, gumbi ili uputa krivo")
	}
}

// Popis oznaka na stranici letve pokazuje i zatvorene: od, do, tko je
// označio i tko zatvorio, uz gumb „Oznaka je pogrešna” samo s pravom.
func TestPopisOznakaKvara(t *testing.T) {
	p, uPrognozi, repo := postavaOznake(t, &kvaroviSPamcenjem{})
	ctx := context.Background()
	od := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	k := models.KvarUredjaja{Letva: uPrognozi.Code, Od: od, Oznacio: "Ana Anić", Razlog: "ne javlja se"}
	if err := repo.Oznaci(ctx, &k, od.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := repo.Zatvori(ctx, k.ID, "Ivo Ivić", "iivic", od.Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	put := "/readings/station/" + uPrognozi.ID.String()
	stranica := kaoKorisnik(p.mux, http.MethodGet, put, nil, true).Body.String()
	for _, dio := range []string{"data-oznake-kvara", "Oznake kvara uređaja (1)", "Od 15. 12. u 15 h do 15. 12. u 20 h.",
		"Označio Ana Anić.", "Zatvorio Ivo Ivić.", "/kvar-uredjaja/" + k.ID + "/obrisi"} {
		if !strings.Contains(stranica, dio) {
			t.Errorf("popis nema %q", dio)
		}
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
	if (&ReadingsHandler{}).popisOznaka(ctx, uPrognozi) != nil {
		t.Error("popis bez repozitorija")
	}
}

// Gumb „Označi kvar uređaja” je samo na letvi koju prognoza čita, uz pravo;
// nudi početak kvara koji traje, inače zadnje očitanje.
func TestObrazacOznakeKvara(t *testing.T) {
	od := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	k := &kvaroviSPamcenjem{kvaroviZadani: kvaroviZadani{stanje: map[string]*plato.Kvar{
		prognoza.RezerveBudimpeste[0]: {Vrsta: plato.Zaglavljen, Od: od.Add(30 * time.Minute), Traje: true, Cm: 412}}}}
	p, uPrognozi, _ := postavaOznake(t, k)
	stranica := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+uPrognozi.ID.String(), nil, true).Body.String()
	if !strings.Contains(stranica, "data-obrazac-kvara") || !strings.Contains(stranica, `value="2026-12-15T15:00"`) ||
		!strings.Contains(stranica, "data-kvar-mjerila") {
		t.Error("obrazac uz automatski kvar")
	}
	if strings.Contains(kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+uPrognozi.ID.String(), nil, false).Body.String(), "data-obrazac-kvara") {
		t.Error("obrazac bez prava")
	}
	if strings.Contains(kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+p.srednji.ID.String(), nil, true).Body.String(), "data-obrazac-kvara") {
		t.Error("obrazac na letvi koju prognoza ne čita")
	}
	zadnje := &models.Reading{MeasuredAt: od.Add(45 * time.Minute)}
	if got := prijedlogPocetka(nil, zadnje, od); got != "2026-12-15T15:00" {
		t.Errorf("prema zadnjem očitanju %s", got)
	}
	if got := prijedlogPocetka(&plato.Kvar{Od: od}, nil, od.Add(3*time.Hour)); got != "2026-12-15T18:00" {
		t.Errorf("bez kvara koji traje i očitanja %s", got)
	}
}

// Stavljanje, zatvaranje i brisanje oznake s pravom, uz poruke greške:
// druga oznaka, letva koju prognoza ne čita, bez prava, bez početka, u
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
		{"druga", put, url.Values{"od": {od}}, true, models.ErrKvarVecOznacen.Error()},
		{"ne čita je prognoza", "/readings/station/" + p.srednji.ID.String() + "/kvar-uredjaja", url.Values{"od": {od}}, true, "prognoza ne čita letvu Srednji Brod"},
		{"bez prava", put, url.Values{"od": {od}}, false, "Nemaš pravo"},
		{"ni ova", "/readings/station/" + p.donji.ID.String() + "/kvar-uredjaja", nil, true, "prognoza ne čita"},
		{"zatvaranje bez prava", put + "/" + id + "/zatvori", nil, false, "Nemaš pravo"},
		{"nepostojeća", put + "/nema/zatvori", nil, true, "nije pronađena"},
		{"tuđa", "/readings/station/" + p.donji.ID.String() + "/kvar-uredjaja/" + id + "/obrisi", nil, true, "nije pronađena"},
	} {
		if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, s.put, s.forma, s.admin)); v != "error" || !strings.Contains(tekst, s.greska) {
			t.Errorf("%s: %s %s", s.ime, v, tekst)
		}
	}
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/"+id+"/zatvori", nil, true)); v != "success" || !strings.Contains(tekst, "zatvorena") {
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
	if v, tekst := poruka(t, kaoKorisnik(p.mux, http.MethodPost, put+"/"+id+"/obrisi", nil, true)); v != "success" || !strings.Contains(tekst, "obrisana kao pogrešna") {
		t.Errorf("brisanje: %s %s", v, tekst)
	}
	if x, err := repo.Kvar(context.Background(), id); err != nil || x != nil {
		t.Errorf("obrisana %+v %v", x, err)
	}
	if len(k.zaboravljeno) != 3 || k.zaboravljeno[0] != uPrognozi.Code {
		t.Errorf("zaboravljeno %v", k.zaboravljeno)
	}
	if w := kaoKorisnik(p.mux, http.MethodPost, "/readings/station/"+uuid.NewString()+"/kvar-uredjaja", nil, true); w.Code != http.StatusNotFound {
		t.Errorf("nepostojeća letva %d", w.Code)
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
	for _, radnja := range []string{"/zatvori", "/obrisi"} {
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
	if s.smijeOznacitiKvar(nil, "x") || s.smijeOznacitiKvar(&models.UserPermissions{}, "x") {
		t.Error("bez prava smije")
	}
	if !s.smijeOznacitiKvar(&models.UserPermissions{IsGlobalAdmin: true}, "x") {
		t.Error("globalni administrator ne smije")
	}
	var h ReadingsHandler
	if h.pravoNaOznaku(&models.UserPermissions{IsGlobalAdmin: true}, &models.Station{Code: "x"}) {
		t.Error("pravo bez repozitorija")
	}
	h.SetOznakeKvara(s.oznakeKvara, s.smijeOznacitiKvar)
	if h.pravoNaOznaku(&models.UserPermissions{IsGlobalAdmin: true}, &models.Station{Code: "x"}) {
		t.Error("pravo bez baze")
	}
	p := novaPostavaKvara(t, kvaroviZadani{})
	if (&Server{db: p.baza, recorder: p.rec}).oznakeKvara() == nil {
		t.Error("repozitorij uz bazu")
	}
}
