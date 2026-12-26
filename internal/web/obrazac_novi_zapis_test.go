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
		"nova inventura":  {obrazacNaStranici(t, o.posalji(ana, "/sredstva/skladista/"+o.skladiste.ID+"/popis?uredi=1", nil)), true},
		"zahvat":          {obrazacNaStranici(t, o.posalji(ana, "/sredstva/skladista/"+o.skladiste.ID+"/promet/novo?vrsta="+models.PrometOtpis, nil)), true},
	} {
		if strings.Contains(s.obrazac, " data-novi-zapis") != s.nov {
			t.Errorf("%s: %s", ime, s.obrazac)
		}
	}
}

// Isto novo očitanje otvoreno s karte i s letve, i isto očitanje poslije
// promijenjenog vremena, jedan su zapis: vraćeno upisano mora ga prepoznati.
func TestObrazacOcitanjaKaziKojeJe(t *testing.T) {
	o := novaOkolinaTerena(t)
	vodocuvar, letva := o.sesija(t, "vodočuvar"), o.letva.ID.String()
	id := o.ocitanje(t, vodocuvar)
	for put, zeli := range map[string]string{
		"/readings/new?station=" + letva:                  `data-zapis="novo ocitanje ` + letva + ` "`,
		"/readings/new?station=" + letva + "&back=/karta": `data-zapis="novo ocitanje ` + letva + ` "`,
		"/readings/edit/" + id:                            `data-zapis="ocitanje ` + id + `"`,
	} {
		w := o.posalji(vodocuvar, put, nil)
		if f := obrazacNaStranici(t, w); !strings.Contains(f, zeli) {
			t.Errorf("%s: %s, želim %s", put, f, zeli)
		}
		if uredi := strings.Contains(put, "/edit/"); strings.Contains(w.Body.String(), " data-usporedi ") != uredi {
			t.Errorf("%s: vrijeme se uspoređuje samo uz spremljeno očitanje", put)
		}
	}
}
