package javnivodostaji

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// U jesenskoj noći povratka na zimsko vrijeme (25. 10. 2026.) sat 02:00
// dolazi dvaput: ljetni je 00:00 UTC, a zimski 01:00 UTC. Svi čitači s
// mjesnim vremenom moraju zadržati oba retka s njihovim pravim vremenima.
func TestPonovljeniSatSviCitaciDvaRetka(t *testing.T) {
	ljetni := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	zimski := time.Date(2026, 10, 25, 1, 0, 0, 0, time.UTC)

	provjeriDva := func(t *testing.T, naziv string, r []Redak, ljetniCm, zimskiCm int) {
		t.Helper()
		var imaLjetni, imaZimski bool
		for _, x := range r {
			if x.Kad.Equal(ljetni) {
				imaLjetni = true
				if x.LevelCm == nil || *x.LevelCm != ljetniCm {
					t.Errorf("%s: ljetni 02:00 ima %v, želim %d", naziv, x.LevelCm, ljetniCm)
				}
			}
			if x.Kad.Equal(zimski) {
				imaZimski = true
				if x.LevelCm == nil || *x.LevelCm != zimskiCm {
					t.Errorf("%s: zimski 02:00 ima %v, želim %d", naziv, x.LevelCm, zimskiCm)
				}
			}
		}
		if !imaLjetni || !imaZimski {
			t.Errorf("%s: nedostaje ljetni (%v) ili zimski (%v) u %+v", naziv, imaLjetni, imaZimski, r)
		}
	}

	// 1. Hrvatske vode (najnovije na vrhu)
	hvHTML := `<table>
<tr><td>25.10.2026.</td><td>03:00 h</td><td>115 cm</td></tr>
<tr><td>25.10.2026.</td><td>02:00 h</td><td>112 cm</td></tr>
<tr><td>25.10.2026.</td><td>02:00 h</td><td>108 cm</td></tr>
<tr><td>25.10.2026.</td><td>01:00 h</td><td>104 cm</td></tr>
</table>`
	r, err := CitajTablicu(hvHTML)
	if err != nil {
		t.Fatalf("CitajTablicu: %v", err)
	}
	provjeriDva(t, "CitajTablicu", r, 108, 112)

	// 2. Protok HV i mobilni vodostaj (najnovije na vrhu)
	protokHTML := `<table>
<tr><td>25.10.26.</td><td>03:00</td><td>240,00</td><td>0,00</td></tr>
<tr><td>25.10.26.</td><td>02:00</td><td>230,50</td><td>0,00</td></tr>
<tr><td>25.10.26.</td><td>02:00</td><td>220,25</td><td>0,00</td></tr>
<tr><td>25.10.26.</td><td>01:00</td><td>210,00</td><td>0,00</td></tr>
</table>`
	rp, err := CitajProtokHV(protokHTML)
	if err != nil {
		t.Fatalf("CitajProtokHV: %v", err)
	}
	if len(rp) != 4 || !rp[1].Kad.Equal(zimski) || *rp[1].FlowM3s != 230.50 ||
		!rp[2].Kad.Equal(ljetni) || *rp[2].FlowM3s != 220.25 {
		t.Errorf("CitajProtokHV: %+v", rp)
	}
	mobHTML := tablica("Vodostaj",
		[3]string{"25.10.26.", "03:00", "115"},
		[3]string{"25.10.26.", "02:00", "112"},
		[3]string{"25.10.26.", "02:00", "108"},
		[3]string{"25.10.26.", "01:00", "104"},
	)
	rm, err := CitajVodostajMob(mobHTML)
	if err != nil {
		t.Fatalf("CitajVodostajMob: %v", err)
	}
	provjeriDva(t, "CitajVodostajMob", rm, 108, 112)

	// 3. ARSO tablica (najnovije na vrhu, 10-minutni korak)
	arsoHTML := `<table><thead><tr><th>Datum</th><th>Vodostaj [cm]</th></tr></thead><tbody>
<tr><td>25.10.2026 03:00</td><td>115</td></tr>
<tr><td>25.10.2026 02:10</td><td>113</td></tr>
<tr><td>25.10.2026 02:00</td><td>112</td></tr>
<tr><td>25.10.2026 02:50</td><td>110</td></tr>
<tr><td>25.10.2026 02:00</td><td>108</td></tr>
<tr><td>25.10.2026 01:50</td><td>104</td></tr>
</tbody></table>`
	ra, err := CitajARSOTablicu([]byte(arsoHTML))
	if err != nil {
		t.Fatalf("CitajARSOTablicu: %v", err)
	}
	provjeriDva(t, "CitajARSOTablicu", ra, 108, 112)
	// 02:50 je ljetno (00:50 UTC), pa mora doći prije zimskog 02:00 (01:00 UTC)
	ljetni50 := time.Date(2026, 10, 25, 0, 50, 0, 0, time.UTC)
	if len(ra) != 6 || !ra[2].Kad.Equal(ljetni50) || *ra[2].LevelCm != 110 {
		t.Errorf("CitajARSOTablicu 02:50 ljetno: %+v", ra)
	}

	// 4. DanubeHIS vodostaj i protok (najnovije na vrhu)
	dhHTML := `<tbody>
<tr><td class="views-field-time">2026-10-25 03:00</td><td class="views-field-value">115</td><td class="views-field-unit">cm</td><td class="views-field-description">Current water level</td></tr>
<tr><td class="views-field-time">2026-10-25 02:00</td><td class="views-field-value">112</td><td class="views-field-unit">cm</td><td class="views-field-description">Current water level</td></tr>
<tr><td class="views-field-time">2026-10-25 02:00</td><td class="views-field-value">108</td><td class="views-field-unit">cm</td><td class="views-field-description">Current water level</td></tr>
<tr><td class="views-field-time">2026-10-25 01:00</td><td class="views-field-value">104</td><td class="views-field-unit">cm</td><td class="views-field-description">Current water level</td></tr>
</tbody>`
	rdh, err := CitajDanubeHIS(dhHTML)
	if err != nil {
		t.Fatalf("CitajDanubeHIS: %v", err)
	}
	provjeriDva(t, "CitajDanubeHIS", rdh, 108, 112)

	dhQHTML := `<tbody>
<tr><td class="views-field-time">2026-10-25 02:00</td><td class="views-field-value">312.5</td><td class="views-field-unit">m³/s</td><td class="views-field-description">Current river discharge</td></tr>
<tr><td class="views-field-time">2026-10-25 02:00</td><td class="views-field-value">308.0</td><td class="views-field-unit">m³/s</td><td class="views-field-description">Current river discharge</td></tr>
</tbody>`
	q := CitajDanubeHISProtok(dhQHTML)
	if q[ljetni.Unix()] != 308.0 || q[zimski.Unix()] != 312.5 {
		t.Errorf("CitajDanubeHISProtok: dobiveno %v, želim ljetni=308 zimski=312.5", q)
	}

	// 5. GKD (najnovije na vrhu)
	gkdHTML := `<table><tbody>
<tr><td>25.10.2026 03:00 Uhr</td><td class="center">115</td></tr>
<tr><td>25.10.2026 02:00 Uhr</td><td class="center">112</td></tr>
<tr><td>25.10.2026 02:00 Uhr</td><td class="center">108</td></tr>
<tr><td>25.10.2026 01:00 Uhr</td><td class="center">104</td></tr>
</tbody></table>`
	rg, err := CitajGKD(gkdHTML)
	if err != nil {
		t.Fatalf("CitajGKD: %v", err)
	}
	provjeriDva(t, "CitajGKD", rg, 108, 112)

	// 6. SHMU (najnovije na vrhu)
	shmuHTML := `<table><tbody>
<tr><td headers="h_datum_cas">25.10.2026 03:00</td><td headers="h_vodny_stav">115</td></tr>
<tr><td headers="h_datum_cas">25.10.2026 02:00</td><td headers="h_vodny_stav">112</td></tr>
<tr><td headers="h_datum_cas">25.10.2026 02:00</td><td headers="h_vodny_stav">108</td></tr>
<tr><td headers="h_datum_cas">25.10.2026 01:00</td><td headers="h_vodny_stav">104</td></tr>
</tbody></table>`
	rs, err := CitajSHMU(shmuHTML)
	if err != nil {
		t.Fatalf("CitajSHMU: %v", err)
	}
	provjeriDva(t, "CitajSHMU", rs, 108, 112)

	// 7. Vizugy (najstarije prvo!)
	vizHTML := `<script>
Vizallas = new Array(104, 108, 112, 115);
Idopont = new Array('2026.10.25. 01:00', '2026.10.25. 02:00', '2026.10.25. 02:00', '2026.10.25. 03:00');
Vizhozam = new Array('210,00 m<sup>3</sup>/s', '220,25 m<sup>3</sup>/s', '230,50 m<sup>3</sup>/s', '240,00 m<sup>3</sup>/s');
</script>`
	rv, err := CitajVizugy(vizHTML)
	if err != nil {
		t.Fatalf("CitajVizugy: %v", err)
	}
	provjeriDva(t, "CitajVizugy", rv, 108, 112)
	if len(rv) != 4 || rv[1].FlowM3s == nil || *rv[1].FlowM3s != 220.25 ||
		rv[2].FlowM3s == nil || *rv[2].FlowM3s != 230.50 {
		t.Errorf("CitajVizugy protoci: %+v", rv)
	}
}

// Dok traje prvi (ljetni) sat od 2 do 3 h, stranica ima samo jedan redak za
// 02:00; taj redak mora dobiti ljetno vrijeme (00:00 UTC) i proći provjeru
// budućih očitanja (retciZaUpis). Nakon prelaska u zimski sat ostaje 01:00 UTC.
func TestPonovljeniSatJedanRedakPoVremenuCitanja(t *testing.T) {
	uLjetnom := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC) // 02:30 CEST
	uZimskom := time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC) // 02:30 CET
	ljetni := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	zimski := time.Date(2026, 10, 25, 1, 0, 0, 0, time.UTC)

	hvHTML := `<table>
<tr><td>25.10.2026.</td><td>02:00 h</td><td>108 cm</td></tr>
<tr><td>25.10.2026.</td><td>01:00 h</td><td>104 cm</td></tr>
</table>`
	r, err := CitajTablicu(hvHTML, uLjetnom)
	if err != nil || len(r) != 2 || !r[1].Kad.Equal(ljetni) {
		t.Fatalf("HV u ljetnom satu: %+v (%v)", r, err)
	}
	if zaUpis := retciZaUpis(r, Podrijetlo, nil, uLjetnom); len(zaUpis) != 2 {
		t.Errorf("ljetni 02:00 ne smije biti odbačen kao budući: %d od 2", len(zaUpis))
	}
	// Prije ljetnog 02:00 (01:50 CEST = 23:50 UTC) i dalje ostaje budući.
	prijeLjetnog := time.Date(2026, 10, 24, 23, 50, 0, 0, time.UTC)
	rPrije, err := CitajTablicu(hvHTML, prijeLjetnog)
	if err != nil || !rPrije[1].Kad.Equal(ljetni) || len(retciZaUpis(rPrije, Podrijetlo, nil, prijeLjetnog)) != 1 {
		t.Errorf("prije ljetnog 02:00 mora ostati budući: %+v (%v)", rPrije, err)
	}
	// U zimskom satu jedan 02:00 je zimski.
	rZim, err := CitajTablicu(hvHTML, uZimskom)
	if err != nil || !rZim[1].Kad.Equal(zimski) {
		t.Errorf("u zimskom satu očekujem 01:00 UTC, dobiveno %+v (%v)", rZim, err)
	}

	// ARSO XML ima samo jedno očitanje: u ljetnom satu postaje 00:00 UTC.
	arsoXML := []byte(`<arsopodatki><postaja sifra="2150"><datum>25.10.2026 02:00</datum><vodostaj>88</vodostaj></postaja></arsopodatki>`)
	ra, err := CitajARSO(arsoXML, "2150", uLjetnom)
	if err != nil || len(ra) != 1 || !ra[0].Kad.Equal(ljetni) {
		t.Errorf("ARSO XML u ljetnom satu: %+v (%v)", ra, err)
	}
	raZim, err := CitajARSO(arsoXML, "2150", uZimskom)
	if err != nil || len(raZim) != 1 || !raZim[0].Kad.Equal(zimski) {
		t.Errorf("ARSO XML u zimskom satu: %+v (%v)", raZim, err)
	}

	// SHMU i GKD u 02:05 CET (01:05 UTC), dok zimski 02:00 još nije objavljen:
	// 02:45 po zimskom još nije došlo, pa cijeli niz 02:00–02:45 pripada ljetnom satu.
	u0205CET := time.Date(2026, 10, 25, 1, 5, 0, 0, time.UTC)
	shmu0205 := `<table><tbody>
<tr><td headers="h_datum_cas">25.10.2026 02:45</td><td headers="h_vodny_stav">110</td></tr>
<tr><td headers="h_datum_cas">25.10.2026 02:00</td><td headers="h_vodny_stav">108</td></tr>
<tr><td headers="h_datum_cas">25.10.2026 01:00</td><td headers="h_vodny_stav">104</td></tr>
</tbody></table>`
	rs, err := CitajSHMU(shmu0205, u0205CET)
	if err != nil || len(rs) != 2 || !rs[1].Kad.Equal(ljetni) {
		t.Errorf("SHMU u 02:05 CET s ljetnim 02:45: %+v (%v)", rs, err)
	}
	gkd0205 := `<table><tbody>
<tr><td>25.10.2026 02:45 Uhr</td><td class="center">110</td></tr>
<tr><td>25.10.2026 02:00 Uhr</td><td class="center">108</td></tr>
<tr><td>25.10.2026 01:00 Uhr</td><td class="center">104</td></tr>
</tbody></table>`
	rg, err := CitajGKD(gkd0205, u0205CET)
	if err != nil || len(rg) != 2 || !rg[1].Kad.Equal(ljetni) {
		t.Errorf("GKD u 02:05 CET s ljetnim 02:45: %+v (%v)", rg, err)
	}

	// Vizugy u ljetnom satu (najstarije prvo, jedan redak 02:00).
	vizJedan := `Vizallas = new Array(104, 108); Idopont = new Array('2026.10.25. 01:00', '2026.10.25. 02:00');`
	rv, err := CitajVizugy(vizJedan, uLjetnom)
	if err != nil || len(rv) != 2 || !rv[1].Kad.Equal(ljetni) {
		t.Errorf("Vizugy u ljetnom satu: %+v (%v)", rv, err)
	}
}

// Rubni slučajevi: dva različita jesenska pomaka jedan do drugoga i proljetna
// noć koja ostaje nepromijenjena.
func TestRazdvojiPonovljeniSatRubovi(t *testing.T) {
	// Dva različita jesenska pomaka (2025. i 2026.) bez redaka između.
	g2025 := time.Date(2025, 10, 26, 1, 0, 0, 0, time.UTC)
	g2026 := time.Date(2026, 10, 25, 1, 0, 0, 0, time.UTC)
	redci := []Redak{
		{Kad: g2025, LevelCm: intPtr(10)},
		{Kad: g2025, LevelCm: intPtr(11)},
		{Kad: g2026, LevelCm: intPtr(20)},
		{Kad: g2026, LevelCm: intPtr(21)},
	}
	razdvojiPonovljeniSat(redci, time.Time{}, false)
	if !redci[0].Kad.Equal(g2025.Add(-time.Hour)) || !redci[1].Kad.Equal(g2025) ||
		!redci[2].Kad.Equal(g2026.Add(-time.Hour)) || !redci[3].Kad.Equal(g2026) {
		t.Errorf("dva pomaka zaredom: %+v", redci)
	}

	// Proljetna noć (29. 3. 2026.): 01:00 CET = 00:00 UTC, 03:00 CEST = 01:00 UTC.
	proljeceHTML := `<table>
<tr><td>29.03.2026.</td><td>04:00 h</td><td>112 cm</td></tr>
<tr><td>29.03.2026.</td><td>03:00 h</td><td>110 cm</td></tr>
<tr><td>29.03.2026.</td><td>01:00 h</td><td>108 cm</td></tr>
</table>`
	rp, err := CitajTablicu(proljeceHTML, time.Date(2026, 3, 29, 0, 30, 0, 0, time.UTC))
	if err != nil || len(rp) != 3 ||
		!rp[0].Kad.Equal(time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC)) ||
		!rp[1].Kad.Equal(time.Date(2026, 3, 29, 1, 0, 0, 0, time.UTC)) ||
		!rp[2].Kad.Equal(time.Date(2026, 3, 29, 2, 0, 0, 0, time.UTC)) {
		t.Errorf("proljetna noć promijenjena: %+v (%v)", rp, err)
	}

	// DanubeHIS preskače nevaljan datum i prevelik broj bez rušenja ostatka tablice.
	velik := strings.Repeat("9", 310)
	dhRub := `<tbody>
<tr><td class="views-field-time">2026-13-40 02:00</td><td class="views-field-value">100</td><td class="views-field-unit">cm</td><td class="views-field-description">Current water level</td></tr>
<tr><td class="views-field-time">2026-10-25 01:00</td><td class="views-field-value">` + velik + `</td><td class="views-field-unit">cm</td><td class="views-field-description">Current water level</td></tr>
<tr><td class="views-field-time">2026-10-25 01:00</td><td class="views-field-value">104</td><td class="views-field-unit">cm</td><td class="views-field-description">Current water level</td></tr>
</tbody>`
	if rdh, err := CitajDanubeHIS(dhRub); err != nil || len(rdh) != 1 || *rdh[0].LevelCm != 104 {
		t.Errorf("DanubeHIS nevaljani redci: %+v (%v)", rdh, err)
	}
	dhQRub := `<tbody>
<tr><td class="views-field-time">2026-13-40 02:00</td><td class="views-field-value">200</td><td class="views-field-unit">m³/s</td><td class="views-field-description">Current river discharge</td></tr>
<tr><td class="views-field-time">2026-10-25 01:00</td><td class="views-field-value">210</td><td class="views-field-unit">m³/s</td><td class="views-field-description">Current river discharge</td></tr>
</tbody>`
	if q := CitajDanubeHISProtok(dhQRub); len(q) != 1 {
		t.Errorf("DanubeHIS protok nevaljan datum: %v", q)
	}

	// GKD s Base adresom uredno čita tablicu ponovljenog sata.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<tr><td>25.10.2026 02:00 Uhr</td><td class="center">112</td></tr><tr><td>25.10.2026 02:00 Uhr</td><td class="center">108</td></tr>`))
	}))
	defer srv.Close()
	gkdAdresa := "https://www.gkd.bayern.de/de/fluesse/wasserstand/isar/muenchen-16005701/messwerte/tabelle"
	if rg, err := (GKD{Client: &Client{HTTP: srv.Client()}, Base: srv.URL}).Ocitanja(context.Background(), gkdAdresa); err != nil || len(rg) != 2 {
		t.Errorf("GKD Base: %+v (%v)", rg, err)
	}
}
