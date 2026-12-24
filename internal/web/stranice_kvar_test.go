package web

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Stranica koja se ne da složiti javlja grešku, a ne praznu stranicu
func TestStranicaBezPredloskaJavljaGresku(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	l := o.nacrtLista(t, time.Now())
	o.vodH.tmplList = template.New("drugi")
	if w := o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar/"+l.ID, nil); w.Code != http.StatusInternalServerError {
		t.Errorf("dnevni list: %d", w.Code)
	}
	prijave := service.NewPrijavaService(o.prijaveOkoline(t), o.users, o.vod, "ured")
	h := NewPrijaveHandler(func() *service.PrijavaService { return prijave }, o.users, o.vodH, nil, template.New("drugi"), nil)
	o.mux.HandleFunc("GET /proba/nova", h.ShowForm)
	if w := o.zovi(t, o.vodocuvar, http.MethodGet, "/proba/nova", nil); w.Code != http.StatusInternalServerError {
		t.Errorf("obrazac prijave: %d", w.Code)
	}
	h.svc = func() *service.PrijavaService { return nil }
	if w := o.zovi(t, o.vodocuvar, http.MethodGet, "/proba/nova", nil); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "nisu spremne") {
		t.Errorf("prijave nisu spremne: %d %s", w.Code, w.Body.String())
	}
}

// Skladište kojem se roba na putu ne da pročitati ne prikazuje se kao da je nema
func TestSkladisteBezPodatakaONaPutu(t *testing.T) {
	o := novaOkolinaSredstava(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	data := &MtsPageData{Permissions: upravaSredstava()}
	if err := o.h.naPutuSkladista(r, data, o.sk.ID); err != nil {
		t.Fatal(err)
	}
	drugo := &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: "Skladište Darda", Aktivno: true}
	if err := o.svc.SpremiSkladiste(r.Context(), upravaSredstava(), drugo); err != nil {
		t.Fatal(err)
	}
	if _, err := o.svc.Provedi(r.Context(), o.osoba, upravaSredstava(), service.Zahvat{Vrsta: models.PrometPrijenos, SkladisteID: o.sk.ID, NaSkladisteID: drugo.ID, VrstaID: "lopata", Kolicina: 2}); err != nil {
		t.Fatal(err)
	}
	for _, kvar := range []string{
		`ALTER TABLE mts_skladista RENAME COLUMN adresa TO adresa_nema`, // ne zna se tko smije zaprimiti
		`ALTER TABLE mts_promet RENAME TO mts_promet_nema`,
	} {
		if _, err := o.baza.Exec(kvar); err != nil {
			t.Fatal(err)
		}
		for ime, id := range map[string]string{"šalje": o.sk.ID, "prima": drugo.ID} {
			if err := o.h.naPutuSkladista(r, data, id); err == nil {
				t.Errorf("%s: skladište koje %s ne javlja grešku", kvar, ime)
			}
		}
	}
}
