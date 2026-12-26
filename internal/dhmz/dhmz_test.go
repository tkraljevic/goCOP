package dhmz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const vrijemeXML = `<?xml version="1.0" encoding="UTF-8"?><Hrvatska><DatumTermin><Datum>26.09.2026</Datum><Termin>16</Termin></DatumTermin>
<Grad autom="0"><GradIme>RC Osijek-Čepin</GradIme><Lat>45.503</Lat><Lon> 18.561 </Lon><Podatci><Temp> 20.0</Temp><Vlaga>46</Vlaga><Tlak>1024.1</Tlak><TlakTend>-0.7</TlakTend><VjetarSmjer>E</VjetarSmjer><VjetarBrzina> 2</VjetarBrzina><Vrijeme>vedro</Vrijeme><VrijemeZnak>1</VrijemeZnak></Podatci></Grad>
<Grad autom="1"><GradIme>Varaždin</GradIme><Lat>46.283</Lat><Lon>16.364</Lon><Podatci><Temp>-</Temp><Vlaga>40</Vlaga><Tlak>1023.9</Tlak><TlakTend></TlakTend><VjetarSmjer>SE</VjetarSmjer><VjetarBrzina> 1.3</VjetarBrzina><Vrijeme>lahor</Vrijeme><VrijemeZnak>-</VrijemeZnak></Podatci></Grad></Hrvatska>`

const capXML = `<?xml version="1.0" encoding="UTF-8"?><alert xmlns="urn:oasis:names:tc:emergency:cap:1.2">
<info><language>hr</language><event>Narančasto upozorenje za kišu</event><onset>2026-09-26 06:00:00+02:00</onset><expires>{istek}</expires>
<description>Obilna kiša.</description><instruction> BUDITE  SPREMNI </instruction>
<parameter><valueName>awareness_level</valueName><value>3; orange; Severe</value></parameter>
<area><areaDesc>Osječko-baranjska</areaDesc></area><area><areaDesc>Vukovarsko-srijemska</areaDesc></area></info>
<info><language>en-GB</language><event>Orange rain warning</event><expires>{istek}</expires><area><areaDesc>Osijek-Baranja</areaDesc></area></info>
<info><language>hr</language><event>Žuto upozorenje za vjetar</event><expires>2000-01-01 00:00:00+02:00</expires>
<parameter><valueName>awareness_level</valueName><value>2; yellow; Moderate</value></parameter><area><areaDesc>Zadarska</areaDesc></area></info>
</alert>`

const biltenXML = `<?xml version="1.0" encoding="UTF-8"?><hidro_bilten><period_prognoze>25.09.2026.-27.09.2026.</period_prognoze>
<datum_upisa>25.09.2026.</datum_upisa><vrijeme_upisa>08:50</vrijeme_upisa><dunav>Vodostaji Dunava su u opadanju.</dunav><drava>Drava   stagnira.</drava></hidro_bilten>`

func TestDHMZ(t *testing.T) {
	// Narančasto upozorenje vrijedi još godinu dana: isteklo se ne vraća, pa
	// bi ga zakucan istek s vremenom izbacio iz testa.
	upozorenja := strings.ReplaceAll(capXML, "{istek}", time.Now().AddDate(1, 0, 0).In(Zagreb).Format("2006-01-02 15:04:05-07:00"))
	poziva := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		poziva++
		switch r.URL.Path {
		case "/v":
			w.Write([]byte(vrijemeXML))
		case "/cap":
			w.Write([]byte(upozorenja))
		case "/cap-sutra":
			w.Write([]byte(`<alert/>`))
		case "/b":
			w.Write([]byte(biltenXML))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	k := &Klijent{Adrese: map[string]string{AdresaVrijeme: srv.URL + "/v", AdresaUpozorenjaDanas: srv.URL + "/cap",
		AdresaUpozorenjaSutra: srv.URL + "/cap-sutra", AdresaBilten: srv.URL + "/b"}}
	ctx := context.Background()

	v, err := k.Vrijeme(ctx)
	if err != nil || len(v.Postaje) != 2 || !v.Termin.Equal(time.Date(2026, 9, 26, 16, 0, 0, 0, Zagreb)) {
		t.Fatalf("Vrijeme = %+v, %v", v, err)
	}
	p, d := v.Najbliza(45.56, 18.68)
	if p.Ime != "RC Osijek-Čepin" || d > 15 || p.Temp == nil || *p.Temp != 20 {
		t.Errorf("najbliža: %+v, %.1f km", p, d)
	}
	if v.Postaje[1].Temp != nil {
		t.Error("crtica mora biti bez vrijednosti")
	}
	// drugi poziv ide iz spremnika
	prije := poziva
	if _, err := k.Vrijeme(ctx); err != nil || poziva != prije {
		t.Errorf("spremnik: pozivi %d → %d", prije, poziva)
	}

	u, _, err := k.Upozorenja(ctx)
	if err != nil || len(u) != 2 {
		t.Fatalf("Upozorenja = %+v, %v", u, err)
	}
	if u[0].Razina != 3 || u[0].Boja != "orange" || u[0].Uputa != "BUDITE SPREMNI" {
		t.Errorf("upozorenje: %+v", u[0])
	}
	ob := ZupanijaZa(45.555, 18.695) // Osijek
	if ob.Oznaka != "OB" || !ob.Vrijedi(u[0]) || ob.Vrijedi(u[1]) || ob.Regija != "istocna" {
		t.Errorf("županija %+v", ob)
	}
	if z := ZupanijaZa(46.308, 16.338); z.Oznaka != "VZ" {
		t.Errorf("Varaždin → %s", z.Oznaka)
	}

	b, err := k.Bilten(ctx)
	if err != nil || b.Tekst["drava"] != "Drava stagnira." || b.Razdoblje != "25.09.2026.-27.09.2026." ||
		!strings.Contains(b.Datum, "08:50") {
		t.Errorf("Bilten = %+v, %v", b, err)
	}
}

func TestDHMZOdrzavanjeNeIstiskujeZadnjeDobrePodatke(t *testing.T) {
	upozorenja := strings.ReplaceAll(capXML, "{istek}", time.Now().AddDate(1, 0, 0).In(Zagreb).Format("2006-01-02 15:04:05-07:00"))
	odgovorVrijeme := vrijemeXML
	odgovorCAP := upozorenja
	odgovorCAPSutra := `<alert/>`
	odgovorBilten := biltenXML

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v":
			_, _ = w.Write([]byte(odgovorVrijeme))
		case "/cap":
			_, _ = w.Write([]byte(odgovorCAP))
		case "/cap-sutra":
			_, _ = w.Write([]byte(odgovorCAPSutra))
		case "/b":
			_, _ = w.Write([]byte(odgovorBilten))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	k := &Klijent{Adrese: map[string]string{
		AdresaVrijeme:         srv.URL + "/v",
		AdresaUpozorenjaDanas: srv.URL + "/cap",
		AdresaUpozorenjaSutra: srv.URL + "/cap-sutra",
		AdresaBilten:          srv.URL + "/b",
	}}
	ctx := context.Background()

	// 1. Prvi uspješan dohvat.
	v1, err := k.Vrijeme(ctx)
	if err != nil || len(v1.Postaje) != 2 {
		t.Fatalf("prvo Vrijeme: %+v, %v", v1, err)
	}
	u1, uKad1, err := k.Upozorenja(ctx)
	if err != nil || len(u1) != 2 {
		t.Fatalf("prva Upozorenja: %+v, %v", u1, err)
	}
	b1, err := k.Bilten(ctx)
	if err != nil || b1.Tekst["drava"] != "Drava stagnira." {
		t.Fatalf("prvi Bilten: %+v, %v", b1, err)
	}

	// Premotamo vrijeme čitanja 20 minuta unatrag da spremnik istekne.
	staro := time.Now().Add(-20 * time.Minute).Truncate(time.Second)
	k.mu.Lock()
	for a, z := range k.zapisi {
		z.kad = staro
		k.zapisi[a] = z
	}
	k.mu.Unlock()

	// 2. DHMZ s urednim statusom 200 vrati stranicu o održavanju ili prekinut XML.
	for _, los := range []struct {
		ime, tijelo string
	}{
		{"HTML održavanje", "<!DOCTYPE html><html><body><br>Održavanje sustava</body></html>"},
		{"XHTML održavanje", "<html><body>Održavanje sustava</body></html>"},
		{"prekinut XML", "<?xml version=\"1.0\"?><Hrvatska><Grad><GradIme>Proba"},
	} {
		odgovorVrijeme, odgovorCAP, odgovorCAPSutra, odgovorBilten = los.tijelo, los.tijelo, los.tijelo, los.tijelo

		v2, err := k.Vrijeme(ctx)
		if err != nil || len(v2.Postaje) != 2 || !v2.Procitano.Equal(staro) {
			t.Errorf("%s Vrijeme: dobiveno %+v (err=%v), očekivane 2 postaje i vrijeme %v", los.ime, v2, err, staro)
		}
		u2, uKad2, err := k.Upozorenja(ctx)
		if err != nil || len(u2) != 2 || !uKad2.Equal(staro) {
			t.Errorf("%s Upozorenja: dobiveno %d upozorenja, kad=%v (err=%v), očekivano 2 i %v", los.ime, len(u2), uKad2, err, staro)
		}
		b2, err := k.Bilten(ctx)
		if err != nil || b2.Tekst["drava"] != "Drava stagnira." || !b2.Procitano.Equal(staro) {
			t.Errorf("%s Bilten: dobiveno %+v (err=%v), očekivani zadnji podaci i vrijeme %v", los.ime, b2, err, staro)
		}
	}

	// 3. Kad se DHMZ oporavi, novi dobri podaci odmah se preuzimaju (loši nisu zapamćeni na 15 min).
	odgovorVrijeme = strings.ReplaceAll(vrijemeXML, "<Temp> 20.0</Temp>", "<Temp> 23.5</Temp>")
	v3, err := k.Vrijeme(ctx)
	if err != nil || v3.Postaje[0].Temp == nil || *v3.Postaje[0].Temp != 23.5 || !v3.Procitano.After(staro) {
		t.Errorf("oporavak DHMZ-a: %+v, err=%v", v3, err)
	}
	_ = uKad1
}

func TestCitajVrijemePomicanjeSata(t *testing.T) {
	slucajevi := []struct {
		naziv     string
		datum     string
		termin    string
		ocekivano time.Time
	}{
		{
			naziv:     "proljetno pomicanje sata",
			datum:     "29.03.2026",
			termin:    "15",
			ocekivano: time.Date(2026, 3, 29, 15, 0, 0, 0, Zagreb),
		},
		{
			naziv:     "jesensko pomicanje sata",
			datum:     "25.10.2026",
			termin:    "15",
			ocekivano: time.Date(2026, 10, 25, 15, 0, 0, 0, Zagreb),
		},
	}

	for _, sc := range slucajevi {
		t.Run(sc.naziv, func(t *testing.T) {
			xmlPodaci := `<?xml version="1.0" encoding="UTF-8"?><Hrvatska><DatumTermin><Datum>` + sc.datum +
				`</Datum><Termin>` + sc.termin + `</Termin></DatumTermin>` +
				`<Grad><GradIme>Proba-Sjever</GradIme><Lat>45.100</Lat><Lon>16.200</Lon><Podatci><Temp>11.4</Temp></Podatci></Grad></Hrvatska>`
			v, err := CitajVrijeme([]byte(xmlPodaci))
			if err != nil {
				t.Fatalf("CitajVrijeme(%s): %v", sc.naziv, err)
			}
			if !v.Termin.Equal(sc.ocekivano) || v.Termin.In(Zagreb).Hour() != 15 {
				t.Errorf("%s: termin = %v (sat %d), očekivano %v (sat 15)",
					sc.naziv, v.Termin, v.Termin.In(Zagreb).Hour(), sc.ocekivano)
			}
		})
	}
}

// Kad bilten prvi put nije dostupan ili stigne stranica održavanja bez
// prethodnog dobrog zapisa, Bilten vraća grešku i ne sprema loš odgovor.
func TestDHMZBiltenGreskaBezSpremnika(t *testing.T) {
	odgovor := "<html><body>Održavanje</body></html>"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(odgovor)); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()

	k := &Klijent{Adrese: map[string]string{AdresaBilten: srv.URL}}
	ctx := context.Background()

	if b, err := k.Bilten(ctx); err == nil || b != nil {
		t.Fatalf("očekivana greška bez spremnika, dobiveno %+v, err=%v", b, err)
	}

	odgovor = `<?xml version="1.0" encoding="UTF-8"?><hidro_bilten><datum_upisa>10.04.2026.</datum_upisa><vrijeme_upisa>09:00</vrijeme_upisa><bistra>Vodostaj Bistre opada.</bistra></hidro_bilten>`
	b, err := k.Bilten(ctx)
	if err != nil {
		t.Fatalf("oporavak biltena nije uspio: %v", err)
	}
	if b.Tekst["bistra"] != "Vodostaj Bistre opada." || b.Procitano.IsZero() {
		t.Errorf("neočekivan bilten nakon oporavka: %+v", b)
	}
}
