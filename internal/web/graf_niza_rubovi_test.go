package web

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Izdanje je starije od početka grafa: prognoza se crta od prvog očitanja, a ne
// lijevo od osi. Kad je cijela starija, nema je.
func TestStaraPrognozaNeIzlaziIzGrafa(t *testing.T) {
	zadnje := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	sVremenomGrafa(t, zadnje)
	for oblik, crtaj := range oblikeGrafa {
		c := crtaj(nizOcitanja(zadnje, 7*24), "vodostaj", nil, nil, nizPrognoze(zadnje.AddDate(0, 0, -9), 12*24))
		if !c.ImaPrognozu || c.PrognozaOd != c.Lijevo || c.PrognozaOd+c.PrognozaSir > c.DesnoX()+0.01 {
			t.Errorf("%s: sjena prognoze od %.1f, široka %.1f, a ploha je od %.1f do %.1f", oblik, c.PrognozaOd, c.PrognozaSir, c.Lijevo, c.DesnoX())
		}
		var tocke [][]any
		if err := json.Unmarshal([]byte(c.PrognozaTocke), &tocke); err != nil {
			t.Fatal(err)
		}
		if len(tocke) != 10*24+1 || tocke[0][0].(float64) != c.Lijevo {
			t.Errorf("%s: točaka prognoze %d, prva na %v", oblik, len(tocke), tocke[0])
		}
		if !strings.Contains(c.PrognozaNatpis, "Prognoza izdana 16.12.2026. u 15:00.") {
			t.Errorf("%s: ispod grafa ne piše pravo vrijeme izdanja: %s", oblik, c.PrognozaNatpis)
		}
		if c = crtaj(nizOcitanja(zadnje, 7*24), "vodostaj", nil, nil, nizPrognoze(zadnje.AddDate(0, 0, -20), 144)); c.ImaPrognozu {
			t.Errorf("%s: crta se prognoza koja je cijela starija od grafa", oblik)
		}
	}
}

// Jedno očitanje u razdoblju pokaže se točkom, i na stranici letve i u izvatku na
// Prognozama, a uz njega ide i prognoza.
func TestJednoOcitanjeJeNaGrafu(t *testing.T) {
	o := novaOkolinaPrava(t)
	o.mux.HandleFunc("GET /readings/station/{id}/graf", o.h.ShowGraf)
	if _, err := o.baza.Exec(`DELETE FROM readings`); err != nil {
		t.Fatal(err)
	}
	cm, sad := 412, time.Now().UTC().Truncate(time.Hour)
	if err := o.ocitanja.Create(context.Background(), &models.Reading{ID: uuid.New(), StationID: o.st.ID.String(), MeasuredAt: sad,
		LevelCm: &cm, Source: models.ReadingSourceManual, UserID: o.pero.ID.String()}); err != nil {
		t.Fatal(err)
	}
	for _, sPrognozom := range []bool{false, true} {
		if sPrognozom {
			o.h.SetPrikazPrognoze(func(context.Context, string, string) *PrognozaNiza { return nizPrognoze(sad.Add(-5*time.Hour), 144) })
		}
		for _, put := range []string{"?pogled=7", "/graf"} {
			w := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+o.st.ID.String()+put, nil))
			html := w.Body.String()
			if strings.Count(html, `<circle class="osamljena"`) != 2 || !strings.Contains(html, `data-pogled="30"`) {
				t.Errorf("%s (prognoza: %v): očitanje nije na grafu ili nema izbora razdoblja", put, sPrognozom)
			}
			if strings.Contains(html, `class="prognoza-crta"`) != sPrognozom {
				t.Errorf("%s (prognoza: %v): prognoza uz jedno očitanje", put, sPrognozom)
			}
			if n := natpisiZadnjeg(html); sPrognozom && (len(n) != 4 || n[1] != "412") {
				t.Errorf("%s: uz zadnje mjerenje piše %q", put, n)
			}
		}
	}
}

// Očitanje koje nije na puni sat piše se s minutama.
func TestNatpisZadnjegSMinutama(t *testing.T) {
	kad := time.Date(2026, 12, 24, 6, 50, 0, 0, models.Zagreb)
	for _, k := range []struct {
		kad  time.Time
		zeli string
	}{{kad, "24. 12. u 6:50"}, {kad.Add(10 * time.Minute), "24. 12. u 7 h"}, {kad.Add(15 * time.Minute), "24. 12. u 7:05"}} {
		if n := natpisZadnjeg(k.kad.UTC(), kad.AddDate(0, 0, 1)); n != k.zeli {
			t.Errorf("%s: %q, treba %q", k.kad.Format("15:04"), n, k.zeli)
		}
	}
}

// Nula nema predznak: −0,4 cm zaokruženo je 0.
func TestNulaBezPredznaka(t *testing.T) {
	for _, k := range []struct {
		v    float64
		dec  int
		zeli string
	}{{-0.4, 0, "0"}, {-0.04, 1, "0,0"}, {0, 0, "0"}, {-0.6, 0, "-1"}, {-0.4, 1, "-0,4"}, {-1000, 0, "-1.000"}} {
		if s := brojHRf(k.v, k.dec); s != k.zeli {
			t.Errorf("brojHRf(%g, %d) = %q, treba %q", k.v, k.dec, s, k.zeli)
		}
	}
}

// Izvadak grafa stoji na stranici Prognoze: „7 dana”, „30 dana” i „Približi”
// otvoreni u novoj kartici vode na stranicu letve s tim razdobljem.
func TestAdreseIzvatkaOtvarajuLetvu(t *testing.T) {
	o, id := okolinaGrafaPrognoze(t)
	graf := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+id+"/graf", nil)).Body.String()
	adrese := regexp.MustCompile(`href="([^"]*)" data-(pogled="30"|pogled="7"|priblizi)`).FindAllStringSubmatch(graf, -1)
	if len(adrese) < 2 {
		t.Fatalf("izvadak nema izbora razdoblja: %v", adrese)
	}
	for _, a := range adrese {
		if !strings.HasPrefix(a[1], "/readings/station/"+id+"?") {
			t.Errorf("%s: adresa %q nije stranica letve", a[2], a[1])
			continue
		}
		w := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, html.UnescapeString(a[1]), nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `<section class="letva-ploca">`) {
			t.Errorf("%s: adresa %q ne otvara letvu (%d)", a[2], a[1], w.Code)
		}
	}
}
