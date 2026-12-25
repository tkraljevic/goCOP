package web

import (
	stdhtml "html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gocop/internal/dhmz"
	"gocop/internal/models"
)

// Kad DHMZ vrati upozorenja za jedan dan, a drugi se ne da pročitati, ploča,
// Prognoze › Vrijeme i kartica Vrijeme na Naslovnoj kažu koji dan nije
// dostupan, zadrže upozorenja pročitanog dana i ne pišu da upozorenja nema.
// Kad nijedan dan nije pročitan, kartica Vrijeme na Naslovnoj ima redak da
// upozorenja trenutačno nisu dostupna. Podaci su izmišljeni.
func TestUpozorenjaJedanDanNedostupanNaStranicama(t *testing.T) {
	od := time.Now().Add(time.Hour).Truncate(time.Hour).In(dhmz.Zagreb)
	do := od.Add(6 * time.Hour)
	capZuto := func(dogadjaj string) string {
		return `<alert><info><language>hr</language><event>` + dogadjaj + `</event><description>Probni opis.</description>` +
			`<onset>` + od.Format("2006-01-02 15:04:05-07:00") + `</onset><expires>` + do.Format("2006-01-02 15:04:05-07:00") + `</expires>` +
			`<parameter><valueName>awareness_level</valueName><value>2; yellow; Moderate</value></parameter>` +
			`<area><areaDesc>Osječko-baranjska</areaDesc></area></info></alert>`
	}
	capZeleno := `<alert><info><language>hr</language><event>Zeleno upozorenje</event>` +
		`<onset>` + od.Format("2006-01-02 15:04:05-07:00") + `</onset><expires>` + do.Format("2006-01-02 15:04:05-07:00") + `</expires>` +
		`<parameter><valueName>awareness_level</valueName><value>1; green; Minor</value></parameter>` +
		`<area><areaDesc>Osječko-baranjska</areaDesc></area></info></alert>`
	vrijeme := `<Hrvatska><DatumTermin><Datum>` + od.Format("02.01.2006") + `</Datum><Termin>9</Termin></DatumTermin>` +
		`<Grad><GradIme>Proba-Sjever</GradIme><Lat>45.55</Lat><Lon>18.69</Lon><Podatci><Temp>14.0</Temp><Vrijeme>vedro</Vrijeme></Podatci></Grad></Hrvatska>`
	regije := `<regije_danas><datum>12.05.2026.</datum><istocna>Sunčano uz slab vjetar.</istocna></regije_danas>`

	napravi := func(danasOK bool, danasXML string, sutraOK bool, sutraXML string) *VrijemeHandler {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body string
			switch r.URL.Path {
			case "/v":
				body = vrijeme
			case "/r":
				body = regije
			case "/danas":
				if !danasOK {
					http.Error(w, "nedostupno", http.StatusServiceUnavailable)
					return
				}
				body = danasXML
			case "/sutra":
				if !sutraOK {
					http.Error(w, "nedostupno", http.StatusServiceUnavailable)
					return
				}
				body = sutraXML
			default:
				http.NotFound(w, r)
				return
			}
			if _, err := w.Write([]byte(body)); err != nil {
				t.Error(err)
			}
		}))
		t.Cleanup(srv.Close)
		return &VrijemeHandler{dhmz: &dhmz.Klijent{Adrese: map[string]string{
			dhmz.AdresaVrijeme:         srv.URL + "/v",
			dhmz.AdresaUpozorenjaDanas: srv.URL + "/danas",
			dhmz.AdresaUpozorenjaSutra: srv.URL + "/sutra",
			dhmz.AdresaRegije:          srv.URL + "/r",
			dhmz.AdresaBilten:          srv.URL + "/nema",
		}}}
	}

	provjeriStranice := func(ime string, vh *VrijemeHandler, mora, neSmije []string, naslovnaPrvi string) {
		t.Helper()
		ploca := httptest.NewRecorder()
		vh.ShowPloca(ploca, httptest.NewRequest(http.MethodGet, "/vrijeme/podrucje", nil))
		dio := httptest.NewRecorder()
		(&VrijemePrognozaHandler{tmpl: predlozakVremena(t), vrijeme: func() *VrijemeHandler { return vh }}).
			ShowDio(dio, zahtjevAdmina("/prognoze/vrijeme/dio"))
		for opis, w := range map[string]*httptest.ResponseRecorder{"ploča": ploca, "Prognoze › Vrijeme": dio} {
			s := stdhtml.UnescapeString(w.Body.String())
			ocekuj(t, ime+" ("+opis+")", s, mora, neSmije)
		}
		k := karticaVremena(vh.PlocaNaslovne(httptest.NewRequest(http.MethodGet, "/", nil)))
		if naslovnaPrvi != "" {
			if len(k.Redovi) == 0 || k.Redovi[0].Glavno != naslovnaPrvi {
				t.Errorf("%s (Naslovna): prvi redak = %+v, želim %q", ime, k.Redovi, naslovnaPrvi)
			}
		}
	}

	const (
		bezDanas = "Upozorenja DHMZ-a za danas trenutačno nisu dostupna."
		bezSutra = "Upozorenja DHMZ-a za sutra trenutačno nisu dostupna."
		bezOba   = "Upozorenja DHMZ-a trenutačno nisu dostupna."
	)

	// 1. Danas ne radi, sutra ima upozorenje: sutrašnje ostaje, piše da današnja nisu dostupna.
	provjeriStranice("danas nedostupno uz sutrašnje upozorenje",
		napravi(false, "", true, capZuto("Žuto upozorenje za vjetar")),
		[]string{bezDanas, "Žuto upozorenje za vjetar"},
		[]string{"nema upozorenja", "nema opasnih"},
		bezDanas)

	// 2. Danas ne radi, sutra je zeleno (bez upozorenja): NE smije pisati da upozorenja nema.
	provjeriStranice("danas nedostupno uz zeleno sutra",
		napravi(false, "", true, capZeleno),
		[]string{bezDanas},
		[]string{"nema upozorenja", "nema opasnih"},
		bezDanas)

	// 3. Sutra ne radi, danas ima upozorenje: današnje ostaje, piše da sutrašnja nisu dostupna.
	provjeriStranice("sutra nedostupno uz današnje upozorenje",
		napravi(true, capZuto("Žuto upozorenje za kišu"), false, ""),
		[]string{bezSutra, "Žuto upozorenje za kišu"},
		[]string{"nema upozorenja", "nema opasnih"},
		bezSutra)

	// 4. Sutra ne radi, danas je zeleno: NE smije pisati da upozorenja nema.
	provjeriStranice("sutra nedostupno uz zeleno danas",
		napravi(true, capZeleno, false, ""),
		[]string{bezSutra},
		[]string{"nema upozorenja", "nema opasnih"},
		bezSutra)

	// 5. Nijedan dan ne radi, ali trenutno vrijeme radi: Naslovna ima redak bez upozorenja.
	provjeriStranice("nijedan dan nije pročitan",
		napravi(false, "", false, ""),
		[]string{bezOba},
		[]string{"nema upozorenja", "nema opasnih"},
		bezOba)

	// 6. Oba dana pročitana i zelena: smije pisati da upozorenja nema.
	provjeriStranice("oba dana pročitana bez upozorenja",
		napravi(true, capZeleno, true, `<alert/>`),
		[]string{"nema upozorenja"},
		[]string{bezDanas, bezSutra, bezOba},
		"")
}

// Zastarjelo čitanje jednog dana ne poništava upozorenja drugoga: piše samo koji
// dan nedostaje, a ne da ni pročitana upozorenja više ne vrijede.
func TestZastarioSamoJedanDanUpozorenja(t *testing.T) {
	sada := time.Date(2026, 5, 12, 18, 0, 0, 0, models.Zagreb)
	jedan := PlocaVremena{BezUpozorenja: true, BezUpozorenjaSutra: true, UpozorenjaZastarjela: true, UpozorenjaProcitano: sada.Add(-9 * time.Hour)}
	if got := jedan.tekstBezUpozorenja(sada); got != "Upozorenja DHMZ-a za sutra trenutačno nisu dostupna." {
		t.Errorf("zastarjelo samo za sutra: %q", got)
	}
	oba := jedan
	oba.BezUpozorenjaDanas = true
	if got := oba.tekstBezUpozorenja(sada); !strings.Contains(got, "i više ne vrijede") {
		t.Errorf("zastarjela oba dana: %q", got)
	}
}
