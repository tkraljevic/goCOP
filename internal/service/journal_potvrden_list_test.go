package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/weather"
)

// „Povuci vrijeme i vodostaje” mijenja samo prilike i vodostaje, na listu
// kakav je u bazi: potvrda nadzora upisana dok je list bio otvoren ostaje.
// Kad list potvrde i izvođač i nadzor, više se ne mijenja ni tako, kao ni
// spremanjem uvjeta. Prilike su izmišljene.
func TestPotvrdenListNePrimaVrijemeIVodostaje(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	var poziva atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := poziva.Add(1)
		fmt.Fprintf(w, `{"hourly":{"time":["%sT12:00"],"temperature_2m":[%d],"wind_speed_10m":[18],"surface_pressure":[1015],"precipitation":[0],"weather_code":[3]}}`,
			r.URL.Query().Get("start_date"), n)
	}))
	t.Cleanup(srv.Close)
	p.s.weather = &weather.Client{BaseURL: srv.URL, Archive: srv.URL}
	lat, lon := 45.5, 18.5
	j := *p.uslugaB
	j.Latitude, j.Longitude = &lat, &lon
	_, perms := sektorski("B")
	list, _ := p.nalog(t, &j, p.oUB) // kopija lista prije potvrda
	nadzor, ovlNadzor := ovlastenik(15, models.RoleContractOfficerA2)
	if err := p.s.ConfirmSheet(ctx, nadzor, ovlNadzor, p.oUB, &j, list.ID); err != nil {
		t.Fatal(err)
	}

	stari := *list
	if _, err := p.s.RefreshWeather(ctx, perms, p.oUB, &j, &stari); err != nil {
		t.Fatalf("vrijeme na listu koji je potvrdio samo nadzor: %v", err)
	}
	sh, err := p.s.GetSheet(ctx, list.ID)
	if err != nil || sh == nil || sh.SupervisorConfirmedAt == nil || sh.Temperature == nil || *sh.Temperature != 2 {
		t.Fatalf("nakon povlačenja vremena: %+v, %v", sh, err)
	}

	izvodjac, ovlIzv := osobaUSektoruB(models.RoleServiceLeaderForeman, models.ScopeArea, 15)
	if err := p.s.ConfirmSheet(ctx, izvodjac, ovlIzv, p.oUB, &j, list.ID); err != nil {
		t.Fatal(err)
	}
	stari = *list
	if _, err := p.s.RefreshWeather(ctx, perms, p.oUB, &j, &stari); err == nil || err.Error() != porukaPotvrdenList {
		t.Errorf("vrijeme na potvrđenom listu: %v", err)
	}
	upd := *sh
	upd.WaterLevels = "Primjerica – Letva: 1 cm"
	if err := p.s.UpdateSheet(ctx, perms, p.oUB, &j, &upd); err == nil || err.Error() != porukaPotvrdenList {
		t.Errorf("uvjeti na potvrđenom listu: %v", err)
	}
	if err := p.s.UpdateSheetObrasca(ctx, perms, p.oUB, &j, &upd, false); err == nil || err.Error() != porukaPotvrdenList {
		t.Errorf("uvjeti bez vodostaja na potvrđenom listu: %v", err)
	}
	if err := p.s.UpisiVodostaje(ctx, perms, p.oUB, &j, &upd, "Primjerica – Letva: 1 cm"); err == nil || err.Error() != porukaPotvrdenList {
		t.Errorf("vodostaji prije povlačenja na potvrđenom listu: %v", err)
	}
	poslije, err := p.s.GetSheet(ctx, list.ID)
	if err != nil || poslije == nil || poslije.Temperature == nil || *poslije.Temperature != 2 || poslije.WaterLevels != sh.WaterLevels {
		t.Errorf("potvrđen list se promijenio: %+v, %v", poslije, err)
	}
	nema := models.JournalSheet{ID: "nepostojeci", JournalID: j.ID, Date: list.Date}
	if _, err := p.s.RefreshWeather(ctx, perms, p.oUB, &j, &nema); err == nil || err.Error() != "list nije pronađen" {
		t.Errorf("vrijeme na listu kojeg nema: %v", err)
	}
	if poziva.Load() != 2 { // pri otvaranju lista i jednom gumbom
		t.Errorf("prilike povučene %d puta, želim dvaput", poziva.Load())
	}
}

// Kad vremenska usluga za traženi sat nema temperaturu, na list se ništa ne
// upisuje, a poruka kaže da podataka nema. Kad nema tlaka, tlak ostaje prazan.
func TestFillWeatherBezPodatkaNeUpisujeNulu(t *testing.T) {
	dan := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

	bezTemp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"hourly":{"time":["2026-12-24T12:00"],"temperature_2m":[null],"wind_speed_10m":[null],"surface_pressure":[null],"precipitation":[null],"weather_code":[null]}}`))
	}))
	t.Cleanup(bezTemp.Close)
	s := &JournalService{weather: &weather.Client{BaseURL: bezTemp.URL, Archive: bezTemp.URL}}
	sh := &models.JournalSheet{Date: dan}
	if err := s.fillWeather(context.Background(), sh, 45.55, 18.69); err == nil || !strings.Contains(err.Error(), "nema podataka") {
		t.Fatalf("bez temperature: greška %v", err)
	}
	if sh.Temperature != nil || sh.Pressure != nil || sh.WindFrom != nil || sh.Conditions != "" || sh.WeatherSource != "" {
		t.Errorf("list je ipak popunjen: %+v", sh)
	}

	bezTlaka := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"hourly":{"time":["2026-12-24T12:00"],"temperature_2m":[11],"wind_speed_10m":[14.4],"surface_pressure":[null],"precipitation":[0],"weather_code":[3]}}`))
	}))
	t.Cleanup(bezTlaka.Close)
	s.weather = &weather.Client{BaseURL: bezTlaka.URL, Archive: bezTlaka.URL}
	sh = &models.JournalSheet{Date: dan}
	if err := s.fillWeather(context.Background(), sh, 45.55, 18.69); err != nil {
		t.Fatalf("bez tlaka: %v", err)
	}
	if sh.Temperature == nil || *sh.Temperature != 11 {
		t.Errorf("temperatura: %v", sh.Temperature)
	}
	if sh.Pressure != nil {
		t.Errorf("prazan tlak je upisan kao %v", *sh.Pressure)
	}

	// samo temperatura: vjetar i oborina ne postaju nula, a ono što je na
	// listu već pisalo ostaje
	samoTemp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"hourly":{"time":["2026-12-24T12:00"],"temperature_2m":[11],"wind_speed_10m":[null],"surface_pressure":[null],"precipitation":[null],"weather_code":[null]}}`))
	}))
	t.Cleanup(samoTemp.Close)
	s.weather = &weather.Client{BaseURL: samoTemp.URL, Archive: samoTemp.URL}
	sh = &models.JournalSheet{Date: dan}
	if err := s.fillWeather(context.Background(), sh, 45.55, 18.69); err != nil {
		t.Fatalf("samo temperatura: %v", err)
	}
	if sh.WindFrom != nil || sh.WindTo != nil || sh.Precipitation != nil {
		t.Errorf("vjetar ili oborina bez podatka: %+v", sh)
	}
	vjetar, tlak, stara := 3.0, 1012.0, 5.0
	l := &models.JournalSheet{Temperature: &stara, WindFrom: &vjetar, WindTo: &vjetar, Pressure: &tlak}
	var rucni bool
	if err := upisiPovuceno(sh, "", &rucni)(l); err != nil {
		t.Fatal(err)
	}
	if *l.Temperature != 11 || l.WindFrom != &vjetar || l.WindTo != &vjetar || l.Pressure != &tlak || l.Precipitation != nil {
		t.Errorf("list nakon povlačenja: %+v", l)
	}
}
