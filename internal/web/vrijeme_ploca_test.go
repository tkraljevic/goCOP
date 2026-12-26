package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gocop/internal/dhmz"
)

// Ploča za Osijek: upozorenje županije naprijed, tuđe u "drugdje", najbliža
// postaja, regija i Drava prva u biltenu. Nedostupan izvor ne ruši ploču.
func TestPlocaVremena(t *testing.T) {
	// upozorenje vrijedi još godinu dana: isteklo se ne pokazuje
	istek := time.Now().AddDate(1, 0, 0).In(dhmz.Zagreb).Format("2006-01-02 15:04:05-07:00")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v":
			w.Write([]byte(`<Hrvatska><DatumTermin><Datum>26.09.2026</Datum><Termin>16</Termin></DatumTermin>
<Grad><GradIme>RC Osijek-Čepin</GradIme><Lat>45.503</Lat><Lon>18.561</Lon><Podatci><Temp>20.0</Temp><Vlaga>46</Vlaga><Tlak>1024.1</Tlak><VjetarSmjer>E</VjetarSmjer><VjetarBrzina>2</VjetarBrzina><Vrijeme>vedro</Vrijeme></Podatci></Grad>
<Grad><GradIme>Split-aerodrom</GradIme><Lat>43.5</Lat><Lon>16.3</Lon><Podatci><Temp>25</Temp></Podatci></Grad></Hrvatska>`))
		case "/cap":
			w.Write([]byte(`<alert><info><language>hr</language><event>Narančasto upozorenje za kišu</event><expires>` + istek + `</expires>
<parameter><valueName>awareness_level</valueName><value>3; orange; Severe</value></parameter><area><areaDesc>Osječko-baranjska</areaDesc></area><area><areaDesc>Zadarska</areaDesc></area></info></alert>`))
		case "/cap-sutra":
			w.Write([]byte(`<alert/>`))
		case "/r":
			w.Write([]byte(`<regije_danas><datum>26.09.2026.</datum><istocna>Sunčano.</istocna></regije_danas>`))
		case "/b":
			w.Write([]byte(`<hidro_bilten><datum_upisa>25.09.2026.</datum_upisa><sava>Sava stagnira.</sava><drava>Drava opada.</drava><dunav>Dunav opada.</dunav></hidro_bilten>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := &VrijemeHandler{dhmz: &dhmz.Klijent{Adrese: map[string]string{dhmz.AdresaVrijeme: srv.URL + "/v",
		dhmz.AdresaUpozorenjaDanas: srv.URL + "/cap", dhmz.AdresaUpozorenjaSutra: srv.URL + "/cap-sutra",
		dhmz.AdresaRegije: srv.URL + "/r", dhmz.AdresaBilten: srv.URL + "/b"}}}
	w := httptest.NewRecorder()
	h.ShowPloca(w, httptest.NewRequest("GET", "/vrijeme/podrucje", nil))
	s := w.Body.String()
	for _, trazi := range []string{"Vrijeme i vode · Osijek", "Osječko-baranjska županija", "istočna Hrvatska",
		"vrijeme-orange", "Drugdje u Hrvatskoj: 1", "20.0 °C", "RC Osijek-Čepin", "Sunčano.", "<strong>Drava</strong>", "Drava opada.", "<strong>Sava</strong>"} {
		if !strings.Contains(s, trazi) {
			t.Errorf("ploča nema %q", trazi)
		}
	}
	if strings.Index(s, "Drava opada") > strings.Index(s, "Sava stagnira") {
		t.Error("za istočnu Hrvatsku Drava mora biti prije Save")
	}

	// lokacija iz preglednika
	w = httptest.NewRecorder()
	h.ShowPloca(w, httptest.NewRequest("GET", "/vrijeme/podrucje?lat=43.51&lon=16.44", nil))
	if s := w.Body.String(); !strings.Contains(s, "tvoja lokacija") || !strings.Contains(s, "Splitsko-dalmatinska") {
		t.Errorf("lokacija: %s", s[:200])
	}
}

// Zeleno upozorenje DHMZ-a znači „nema upozorenja”: ne prikazuje se kao
// kartica (bilo ih je sedam s istom rečenicom), nego kao mirno stanje s
// razdobljem; ni „drugdje u Hrvatskoj” ga ne broji.
func TestPlocaVremenaZeleno(t *testing.T) {
	// razdoblje bez upozorenja počinje za godinu dana i traje dan: isteklo
	// se ne pokazuje
	do := time.Now().AddDate(1, 0, 0).In(dhmz.Zagreb)
	od := do.Add(-24 * time.Hour)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cap":
			w.Write([]byte(`<alert><info><language>hr</language><event>Zeleno upozorenje za vjetar</event><description>Nema upozorenja!</description>
<onset>` + od.Format("2006-01-02 15:04:05-07:00") + `</onset><expires>` + do.Format("2006-01-02 15:04:05-07:00") + `</expires>
<parameter><valueName>awareness_level</valueName><value>1; green; Minor</value></parameter><area><areaDesc>Osječko-baranjska</areaDesc></area><area><areaDesc>Zadarska</areaDesc></area></info></alert>`))
		case "/cap-sutra":
			w.Write([]byte(`<alert/>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := &VrijemeHandler{dhmz: &dhmz.Klijent{Adrese: map[string]string{dhmz.AdresaVrijeme: srv.URL + "/nema",
		dhmz.AdresaUpozorenjaDanas: srv.URL + "/cap", dhmz.AdresaUpozorenjaSutra: srv.URL + "/cap-sutra",
		dhmz.AdresaRegije: srv.URL + "/nema", dhmz.AdresaBilten: srv.URL + "/nema"}}}
	w := httptest.NewRecorder()
	h.ShowPloca(w, httptest.NewRequest("GET", "/vrijeme/podrucje", nil))
	s := w.Body.String()
	if strings.Contains(s, "Zeleno upozorenje") || strings.Contains(s, "Drugdje u Hrvatskoj") {
		t.Error("zeleno upozorenje prikazano kao upozorenje")
	}
	if !strings.Contains(s, "Osječko-baranjska županija: nema upozorenja.") {
		t.Errorf("nema mirnog stanja: %s", s)
	}
	if !strings.Contains(s, "bez opasnih pojava do "+do.Format("02.01. u 15:04")) {
		t.Error("nema razdoblja bez upozorenja")
	}
	if strings.Contains(s, `class="vrijeme-upozorenje-red"`) {
		t.Error("redak kartice nosi klasu crvenog upozorenja")
	}
}

func TestVrijemeNaslovneNeCitaBilten(t *testing.T) {
	istek := time.Now().AddDate(1, 0, 0).In(dhmz.Zagreb).Format("2006-01-02 15:04:05-07:00")
	pozivaBilten := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var tijelo string
		switch r.URL.Path {
		case "/v":
			tijelo = `<Hrvatska><DatumTermin><Datum>14.05.2026</Datum><Termin>12</Termin></DatumTermin>` +
				`<Grad><GradIme>Proba-Istok</GradIme><Lat>45.500</Lat><Lon>18.600</Lon><Podatci><Temp>17.5</Temp><Vrijeme>djelomice sunčano</Vrijeme></Podatci></Grad></Hrvatska>`
		case "/cap":
			tijelo = `<alert><info><language>hr</language><event>Žuto upozorenje za vjetar</event><expires>` + istek + `</expires>` +
				`<parameter><valueName>awareness_level</valueName><value>2; yellow; Moderate</value></parameter><area><areaDesc>Osječko-baranjska</areaDesc></area></info></alert>`
		case "/cap-sutra":
			tijelo = `<alert/>`
		case "/r":
			tijelo = `<regije_danas><datum>14.05.2026.</datum><istocna>Oblačno s povremenom kišom.</istocna></regije_danas>`
		case "/b":
			pozivaBilten++
			tijelo = `<hidro_bilten><datum_upisa>14.05.2026.</datum_upisa><drava>Probni bilten rijeke.</drava></hidro_bilten>`
		default:
			http.NotFound(w, r)
			return
		}
		if _, err := w.Write([]byte(tijelo)); err != nil {
			t.Errorf("pisanje probnog odgovora: %v", err)
		}
	}))
	defer srv.Close()

	h := &VrijemeHandler{dhmz: &dhmz.Klijent{Adrese: map[string]string{
		dhmz.AdresaVrijeme:         srv.URL + "/v",
		dhmz.AdresaUpozorenjaDanas: srv.URL + "/cap",
		dhmz.AdresaUpozorenjaSutra: srv.URL + "/cap-sutra",
		dhmz.AdresaRegije:          srv.URL + "/r",
		dhmz.AdresaBilten:          srv.URL + "/b",
	}}}
	s := &Server{vrijemeH: h}

	p := s.vrijemeNaslovne(httptest.NewRequest(http.MethodGet, "/", nil))
	if pozivaBilten != 0 {
		t.Fatalf("Naslovna je pozvala hidrološki bilten %d puta, očekivano 0", pozivaBilten)
	}
	if p.Postaja == nil || p.Postaja.Ime != "Proba-Istok" || p.Prognoza != "Oblačno s povremenom kišom." || len(p.Upozorenja) != 1 {
		t.Errorf("podaci za karticu Vrijeme nisu potpuni: %+v", p)
	}
	if len(p.Greske) != 0 {
		t.Errorf("neočekivane greške na kartici Vrijeme: %v", p.Greske)
	}

	// Ruta /vrijeme/podrucje i dalje čita i prikazuje bilten.
	w := httptest.NewRecorder()
	h.ShowPloca(w, httptest.NewRequest(http.MethodGet, "/vrijeme/podrucje", nil))
	if pozivaBilten != 1 || !strings.Contains(w.Body.String(), "Probni bilten rijeke.") {
		t.Errorf("/vrijeme/podrucje: pozivaBilten=%d, bilten nedostaje u odgovoru", pozivaBilten)
	}
}
