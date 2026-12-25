package web

import (
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

var reZadrziUpisano = regexp.MustCompile(`<form [^>]*data-zadrzi-upisano[^>]*>`)

// obrazacNaStranici je oznaka <form> prvog obrasca koji pamti upisano
func obrazacNaStranici(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	f := reZadrziUpisano.FindString(w.Body.String())
	if f == "" {
		t.Fatalf("na stranici nema obrasca: %d %s", w.Code, w.Header().Get("Location"))
	}
	return f
}

// ocitanje upiše očitanje na probnu letvu i vrati njegovu oznaku
func (o *okolinaTerena) ocitanje(t *testing.T, sesija string) (id string) {
	t.Helper()
	uspjeh(t, o.posalji(sesija, "/readings/create", url.Values{"station_id": {o.letva.ID.String()}, "level_cm": {"120"}, "measured_at": {time.Now().In(models.Zagreb).Format("2006-01-02T15:04")}}))
	if err := o.baza.QueryRow(`SELECT id FROM readings`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Polja novog zapisa popunio je program, a ne netko drugi. Kad se u takav
// obrazac vrati upisano, ne smije pisati da je ovdje u međuvremenu spremljeno
// nešto drugo (promijenjenoDrugdje u app.js). Uz spremljen zapis to vrijedi.
func TestObrazacNovogZapisaNemaTudjeg(t *testing.T) {
	o := novaOkolinaTerena(t)
	ana, vodocuvar := o.sesija(t, "rukovoditelj"), o.sesija(t, "vodočuvar")
	nacrt, _ := preusmjerenje(t, o.prijavaSFotografijama(t, vodocuvar, url.Values{"vrsta": {models.PrijavaObavijest}, "naslov": {"Oštećena rampa"},
		"opis": {"odrezana brava"}, "datum": {time.Now().In(models.Zagreb).Format("2006-01-02")}}))
	for ime, s := range map[string]struct {
		obrazac string
		nov     bool
	}{
		"novo očitanje":   {obrazacNaStranici(t, o.posalji(vodocuvar, "/readings/new?station="+o.letva.ID.String(), nil)), true},
		"izmjena":         {obrazacNaStranici(t, o.posalji(vodocuvar, "/readings/edit/"+o.ocitanje(t, vodocuvar), nil)), false},
		"nova prijava":    {obrazacNaStranici(t, o.posalji(vodocuvar, "/prijave/nova", nil)), true},
		"spremljen nacrt": {obrazacNaStranici(t, o.posalji(vodocuvar, nacrt+"/uredi", nil)), false},
		"zahvat":          {obrazacNaStranici(t, o.posalji(ana, "/sredstva/skladista/"+o.skladiste.ID+"/promet/novo?vrsta="+models.PrometOtpis, nil)), true},
	} {
		if strings.Contains(s.obrazac, " data-novi-zapis") != s.nov {
			t.Errorf("%s: %s", ime, s.obrazac)
		}
	}
}
