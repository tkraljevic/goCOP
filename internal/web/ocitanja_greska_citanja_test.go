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

	"gocop/internal/models"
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
