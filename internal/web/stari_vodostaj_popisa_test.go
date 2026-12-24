package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// samoPopisHV: stranice postaja ne rade, a popis nosi jedan stari vodostaj
type samoPopisHV struct{ kad time.Time }

func (p samoPopisHV) RoundTrip(r *http.Request) (*http.Response, error) {
	o := &http.Response{StatusCode: http.StatusInternalServerError, Status: "500 Internal Server Error", Header: http.Header{}, Body: http.NoBody}
	if strings.HasPrefix(r.URL.Path, "/Mapa/") {
		o.StatusCode = http.StatusOK
		o.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`[{"PostajaID":901,"Naziv":"Primjerovo","ZadnjeOcitanjeVrijednost":100,"ZadnjeOcitanje":"%s h"}]`,
			p.kad.Format("02.01.2006. 15:04"))))
	}
	return o, nil
}

// Ručno preuzimanje koje s popisa Hrvatskih voda upiše stari vodostaj kaže
// da ga je upisalo i od kada je, i u poruci i uz letvu. Kad ga letva već
// ima, ništa nije upisano, pa preuzimanje nije uspjelo.
func TestRucnoPreuzimanjeStarogVodostajaSPopisa(t *testing.T) {
	o := novaOkolinaPrava(t)
	o.mux.HandleFunc("POST /readings/station/{id}/javni", o.h.HandlePreuzmiJavno)
	uvoznik := javnivodostaji.NoviUvoznik(repository.NewJavniSpremiste(o.baza, o.ocitanja), nil)
	kad := time.Now().Add(-5 * time.Hour).In(models.Zagreb).Truncate(time.Hour)
	uvoznik.Client.HTTP = &http.Client{Transport: samoPopisHV{kad}}
	o.h.SetJavniUvoz(func() *javnivodostaji.Uvoznik { return uvoznik })
	o.st.JavniURL, o.st.JavniUvoz = javnivodostaji.AdresaPostaje(javnivodostaji.Postaja{ID: 901, Sektor: 2}), true
	if err := o.stanice.UpdateStation(context.Background(), o.st); err != nil {
		t.Fatal(err)
	}
	put := "/readings/station/" + o.st.ID.String()
	razlog := "stranica postaje ne radi, a zadnji vodostaj na popisu Hrvatskih voda je od " + kad.Format("2. 1. 2006. u 15:04")
	for _, s := range []struct{ poruka, uzLetvu string }{
		{"success=Upisan je star vodostaj: " + razlog + ".", " upisalo je star vodostaj: " + razlog},
		{"error=Preuzimanje s javne stranice nije uspjelo: " + razlog, " nije uspjelo: " + razlog},
	} {
		w := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodPost, put+"/javni", nil))
		if kamo, err := url.QueryUnescape(w.Header().Get("Location")); err != nil || kamo != put+"?"+s.poruka {
			t.Errorf("poruka %q, želim %q (%v)", kamo, put+"?"+s.poruka, err)
		}
		if tijelo := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, put, nil)).Body.String(); !strings.Contains(tijelo, s.uzLetvu) {
			t.Errorf("stranica letve ne kaže %q", s.uzLetvu)
		}
	}
}
