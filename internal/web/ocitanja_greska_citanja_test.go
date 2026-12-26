package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Kad čitanje letve iz baze ne uspije, gauge ne smije vratiti 404 („letva ne
// postoji”), nego 500 s porukom da se podaci ne daju pročitati. Pri slanju
// obrasca upisano mora ostati u povratnoj adresi obrasca.
func TestGaugeIHanldeCreateGreskaCitanja(t *testing.T) {
	o := novaOkolinaPrava(t)
	stID := o.st.ID.String()

	// Nepostojeća letva i neispravan UUID -> 404
	for _, put := range []string{"/readings/station/" + uuid.NewString(), "/readings/station/los-uuid", "/readings/structure/los-uuid"} {
		r := httptest.NewRequest(http.MethodGet, put, nil)
		r.SetPathValue("id", put[strings.LastIndex(put, "/")+1:])
		w := httptest.NewRecorder()
		o.h.ShowHistory(w, zahtjevSKorisnikom(r, o.pero, o.peroOvl))
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: %d, želim 404", put, w.Code)
		}
	}

	// Zatvorena baza -> greška čitanja (NE 404 i NE „letva ne postoji”)
	o.baza.Close()

	r500 := httptest.NewRequest(http.MethodGet, "/readings/station/"+stID, nil)
	r500.SetPathValue("id", stID)
	w500 := httptest.NewRecorder()
	o.h.ShowHistory(w500, zahtjevSKorisnikom(r500, o.pero, o.peroOvl))
	if w500.Code != http.StatusInternalServerError || !strings.Contains(w500.Body.String(), "ne daju pročitati") {
		t.Errorf("stranica letve uz grešku baze: %d %q", w500.Code, w500.Body.String())
	}

	rGraf := httptest.NewRequest(http.MethodGet, "/readings/station/"+stID+"/graf", nil)
	rGraf.SetPathValue("id", stID)
	wGraf := httptest.NewRecorder()
	o.h.ShowGraf(wGraf, zahtjevSKorisnikom(rGraf, o.pero, o.peroOvl))
	if wGraf.Code != http.StatusInternalServerError {
		t.Errorf("graf uz grešku baze: %d", wGraf.Code)
	}

	rForm := httptest.NewRequest(http.MethodGet, "/readings/new?station="+stID, nil)
	wForm := httptest.NewRecorder()
	o.h.ShowForm(wForm, zahtjevSKorisnikom(rForm, o.pero, o.peroOvl))
	if wForm.Code != http.StatusInternalServerError || !strings.Contains(wForm.Body.String(), "ne daju pročitati") {
		t.Errorf("obrazac letve uz grešku baze: %d %q", wForm.Code, wForm.Body.String())
	}

	if o.h.smijeUpisati(zahtjevSKorisnikom(rForm, o.pero, o.peroOvl), o.peroOvl, models.GaugeSummary{Key: "station:" + stID, StationID: stID}) {
		t.Error("smijeUpisati uz grešku baze mora vratiti false")
	}

	// Slanje obrasca uz grešku baze: poruka kaže da se podaci ne daju pročitati
	// i da upis nije spremljen, a upisani podaci ostaju u adresi
	form := url.Values{
		"station_id":  {stID},
		"measured_at": {"2026-12-26T07:30"},
		"level_cm":    {"345"},
		"note":        {"voda raste"},
		"source":      {"RUČNO"},
	}
	rPost := httptest.NewRequest(http.MethodPost, "/readings", strings.NewReader(form.Encode()))
	rPost.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wPost := httptest.NewRecorder()
	o.h.HandleCreate(wPost, zahtjevSKorisnikom(rPost, o.pero, o.peroOvl))
	if wPost.Code != http.StatusSeeOther {
		t.Fatalf("HandleCreate: %d", wPost.Code)
	}
	loc, err := url.Parse(wPost.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	q := loc.Query()
	if errMsg := q.Get("error"); strings.Contains(errMsg, "ne postoji") || !strings.Contains(errMsg, "ne daju pročitati") || !strings.Contains(errMsg, "nije spremljen") {
		t.Errorf("poruka greške pri upisu: %q", errMsg)
	}
	if q.Get("level_cm") != "345" || q.Get("note") != "voda raste" || q.Get("measured_at") != "2026-12-26T07:30" {
		t.Errorf("upisano u obrascu nije sačuvano: %v", q)
	}
}

// Kad se za dio letava ne zna jesu li danas očitane, obilazak i kartice
// Naslovne pokazuju poruku iznad popisa, uz letvu piše da se ne zna i letva
// se ne broji ni kao obavljena ni kao neobavljena. „Upiši” ostaje: dojavljeni
// vodostaj uvijek se može upisati.
func TestObilazakIKarticeSaNepoznatimDanas(t *testing.T) {
	sad := time.Date(2026, 6, 15, 10, 0, 0, 0, models.Zagreb)
	cm := 120
	letve := []models.GaugeSummary{
		{Name: "Očitana", URL: "/readings/station/1", NewURL: "/readings/new?station=1",
			Danas: &models.Reading{MeasuredAt: sad.Add(-time.Hour), LevelCm: &cm, Observer: "Ivo"}},
		{Name: "Nepoznata", URL: "/readings/station/2", NewURL: "/readings/new?station=2", DanasNepoznato: true},
		{Name: "Neočitana", URL: "/readings/station/3", NewURL: "/readings/new?station=3"},
	}
	ob := slozObilazak(letve, "/readings", sad, func(models.GaugeSummary) bool { return true })
	if ob.Ocitano != 1 || ob.Poznato != 2 || ob.Nepoznato != 1 || ob.Postotak != 50 {
		t.Errorf("brojevi obilaska: %+v", ob)
	}
	if ob.NastaviIme != "Neočitana" || ob.Letve[1].UpisURL != "/readings/new?station=2&back=%2Freadings" || !ob.Letve[1].Nepoznato || ob.Neprocitano == "" {
		t.Errorf("redak nepoznate letve u obilasku: %+v", ob)
	}

	// Sve nepoznate: nema dijeljenja s nulom ni „Nastavi”
	samoNepoznata := slozObilazak(letve[1:2], "/readings", sad, func(models.GaugeSummary) bool { return true })
	if samoNepoznata.Poznato != 0 || samoNepoznata.Postotak != 0 || samoNepoznata.NastaviURL != "" {
		t.Errorf("samo nepoznata: %+v", samoNepoznata)
	}

	// Kartice Naslovne: Moje letve i Moji objekti
	kLetve := karticaMojihLetava(letve, sad)
	if kLetve.Redovi[1].Sporedno != "ne zna se je li danas očitana" || kLetve.Redovi[1].Gumb == nil || kLetve.Redovi[1].Gumb.URL != "/readings/new?station=2&back=/" || kLetve.Redovi[0].Gumb != nil {
		t.Errorf("kartica mojih letava, nepoznata: %+v", kLetve.Redovi[1])
	}
	dodajNeprocitanoKartici(&kLetve, "Popis možda nije potpun.")
	if kLetve.Tekst != "Popis možda nije potpun." {
		t.Errorf("poruka iznad popisa letava: %q", kLetve.Tekst)
	}

	prazna := karticaMojihLetava(nil, sad)
	dodajNeprocitanoKartici(&prazna, "Popis možda nije potpun.")
	if prazna.Prazno == nil || prazna.Prazno.Vrsta != PraznoNedostupno || prazna.Prazno.Tekst != "Popis možda nije potpun." {
		t.Errorf("prazna kartica uz grešku čitanja: %+v", prazna.Prazno)
	}

	objekti := []models.GaugeSummary{
		{Name: "CS Probna", StructureID: "cs1", Kind: models.StructureKindPumpingStation, URL: "/readings/structure/cs1", NewURL: "/readings/new?structure=cs1", DanasNepoznato: true},
	}
	kObj := karticaMojihObjekata(objekti, sad)
	if len(kObj.Redovi) != 1 || kObj.Redovi[0].Sporedno != "ne zna se je li danas očitan" || kObj.Redovi[0].Gumb == nil || kObj.Redovi[0].Gumb.URL != "/readings/new?structure=cs1&back=/" {
		t.Errorf("kartica mojih objekata, nepoznat: %+v", kObj.Redovi)
	}

	// Kroz DashboardHandler.mojeLetve i mojiObjekti s FieldOverview.Neprocitano
	dh := &DashboardHandler{izvori: IzvoriNaslovne{
		Teren: func(context.Context, *models.UserPermissions, *models.User) (*service.FieldOverview, error) {
			return &service.FieldOverview{
				Mine:        letve,
				Others:      objekti,
				Neprocitano: []string{"popis dionica područja"},
			}, nil
		},
	}}
	perms := &models.UserPermissions{User: models.User{ID: uuid.New()}}
	if k := dh.mojeLetve(context.Background(), perms, sad); !strings.Contains(k.Tekst, "popis dionica područja") {
		t.Errorf("mojeLetve nema poruku iznad popisa: %+v", k)
	}
	if k := dh.mojiObjekti(context.Background(), perms, sad); !strings.Contains(k.Tekst, "popis dionica područja") {
		t.Errorf("mojiObjekti nema poruku iznad popisa: %+v", k)
	}
}

// ShowForm pri izmjeni očitanja i izravne rute oznake kvara (zatvaranje i
// brisanje) smiju vratiti „ne postoji / nije pronađena” samo kad zapisa
// stvarno nema; kod greške čitanja iz baze vraćaju kratku poruku da se
// podaci trenutačno ne daju pročitati (bez teksta greške baze).
func TestShowFormIOznakaKvaraGreskaCitanja(t *testing.T) {
	o := novaOkolinaPrava(t)
	stID := o.st.ID.String()
	rdID := o.perino.ID.String()
	kvarRepo := repository.NewKvarUredjajaRepository(o.baza, ledger.New(o.baza, "test"))
	o.h.SetOznakeKvara(func() *repository.KvarUredjajaRepository { return kvarRepo },
		func(*models.UserPermissions, string) (bool, error) { return true, nil })

	// 1. ShowForm: postojeće očitanje -> 200; neispravan ili nepostojeći UUID -> 404
	rOK := httptest.NewRequest(http.MethodGet, "/readings/edit/"+rdID, nil)
	rOK.SetPathValue("id", rdID)
	wOK := httptest.NewRecorder()
	o.h.ShowForm(wOK, zahtjevSKorisnikom(rOK, o.pero, o.peroOvl))
	if wOK.Code != http.StatusOK {
		t.Fatalf("postojeće očitanje: %d, želim 200", wOK.Code)
	}
	for _, bad := range []string{"los-uuid", uuid.NewString()} {
		r404 := httptest.NewRequest(http.MethodGet, "/readings/edit/"+bad, nil)
		r404.SetPathValue("id", bad)
		w404 := httptest.NewRecorder()
		o.h.ShowForm(w404, zahtjevSKorisnikom(r404, o.pero, o.peroOvl))
		if w404.Code != http.StatusNotFound {
			t.Fatalf("ShowForm(%s): %d, želim 404", bad, w404.Code)
		}
	}

	// 2. Oznaka kvara koja ne postoji -> preusmjerava s „nije pronađena”
	rNema := httptest.NewRequest(http.MethodPost, "/readings/station/"+stID+"/kvar-uredjaja/nema-je/zatvori", nil)
	rNema.SetPathValue("id", stID)
	rNema.SetPathValue("kvar", "nema-je")
	wNema := httptest.NewRecorder()
	o.h.ZatvoriKvarUredjaja(wNema, zahtjevSKorisnikom(rNema, o.pero, o.peroOvl))
	locNema, err := url.QueryUnescape(wNema.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if wNema.Code != http.StatusSeeOther || !strings.Contains(locNema, "nije pronađena") {
		t.Fatalf("nepostojeća oznaka kvara: %d %s", wNema.Code, locNema)
	}

	// 3. Pokvarimo tablicu kvarovi_uredjaja (letva se i dalje čita):
	// zatvaranje i brisanje oznake kvara ne smiju reći „nije pronađena”.
	if _, err := o.baza.Exec(`ALTER TABLE kvarovi_uredjaja RENAME TO kvarovi_uredjaja_priv`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		naziv string
		poziv http.HandlerFunc
	}{
		{"zatvori", o.h.ZatvoriKvarUredjaja},
		{"obrisi", o.h.ObrisiKvarUredjaja},
	} {
		r := httptest.NewRequest(http.MethodPost, "/readings/station/"+stID+"/kvar-uredjaja/k1/"+tc.naziv, nil)
		r.SetPathValue("id", stID)
		r.SetPathValue("kvar", "k1")
		w := httptest.NewRecorder()
		tc.poziv(w, zahtjevSKorisnikom(r, o.pero, o.peroOvl))
		loc, err := url.QueryUnescape(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusSeeOther || strings.Contains(loc, "nije pronađena") || !strings.Contains(loc, "ne da pročitati") || strings.Contains(loc, "no such table") {
			t.Errorf("%s uz grešku baze: %d %s", tc.naziv, w.Code, loc)
		}
	}
	// Prekinut kontekst za oznakaLetve (ne smije pasti ni reći „nije pronađena”)
	ctxOtk, otkazi := context.WithCancel(context.Background())
	otkazi()
	rOtkKvar := httptest.NewRequest(http.MethodPost, "/readings/station/"+stID+"/kvar-uredjaja/k1/zatvori", nil).WithContext(ctxOtk)
	rOtkKvar.SetPathValue("id", stID)
	rOtkKvar.SetPathValue("kvar", "k1")
	wOtkKvar := httptest.NewRecorder()
	o.h.ZatvoriKvarUredjaja(wOtkKvar, zahtjevSKorisnikom(rOtkKvar, o.pero, o.peroOvl))
	if wOtkKvar.Code != http.StatusInternalServerError && wOtkKvar.Code != http.StatusSeeOther {
		t.Errorf("otkazan kontekst za kvar: %d", wOtkKvar.Code)
	}

	// 4. Pokvarimo tablicu readings: ShowForm pri izmjeni vraća 500 s kratkom
	// porukom (NE 404 i NE tekst greške baze).
	if _, err := o.baza.Exec(`ALTER TABLE readings RENAME TO readings_priv`); err != nil {
		t.Fatal(err)
	}
	rErr := httptest.NewRequest(http.MethodGet, "/readings/edit/"+rdID, nil)
	rErr.SetPathValue("id", rdID)
	wErr := httptest.NewRecorder()
	o.h.ShowForm(wErr, zahtjevSKorisnikom(rErr, o.pero, o.peroOvl))
	if wErr.Code != http.StatusInternalServerError || !strings.Contains(wErr.Body.String(), "ne daju pročitati") || strings.Contains(wErr.Body.String(), "no such table") {
		t.Errorf("ShowForm uz grešku baze: %d %q", wErr.Code, wErr.Body.String())
	}

	// Otkazan kontekst pri ShowForm -> 500 bez upisa u dnevnik
	rOtk := httptest.NewRequest(http.MethodGet, "/readings/edit/"+rdID, nil).WithContext(ctxOtk)
	rOtk.SetPathValue("id", rdID)
	wOtk := httptest.NewRecorder()
	o.h.ShowForm(wOtk, zahtjevSKorisnikom(rOtk, o.pero, o.peroOvl))
	if wOtk.Code != http.StatusInternalServerError || !strings.Contains(wOtk.Body.String(), "ne daju pročitati") {
		t.Errorf("ShowForm uz otkazan kontekst: %d %q", wOtk.Code, wOtk.Body.String())
	}
}
