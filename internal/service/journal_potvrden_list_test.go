package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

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
