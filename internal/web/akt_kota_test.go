package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Akt na akumulaciji s kotom nule: uz rukom upisan vodostaj bira se jedinica,
// kriva jedinica se odbije, a upisano i odabrano ostaju u obrascu. U aktu piše
// vodostaj na letvi, a u Očitanja ide upisana kota.
func TestAktRucniVodostajKaoKota(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	if _, err := o.baza.Exec(`UPDATE stations SET akumulacija_retencija = 1, zero_datum = 210, zero_datum_system = 'TRST' WHERE id = ?`, o.letva.ID.String()); err != nil {
		t.Fatal(err)
	}
	h := NewAktiHandler(func() *service.AktService { return o.akti }, o.users, o.stations,
		o.tmpl("akti.html"), o.tmpl("akt_form.html"), o.tmpl("akt.html"), o.tmpl("primatelji.html"))
	h.SetOcitanja(o.readings)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /akti/novi", h.ShowForm)
	mux.HandleFunc("POST /akti/novi", h.HandleCreate)
	mux.HandleFunc("GET /akti/{id}", h.ShowAkt)

	s := o.zovi(mux, "dežurni", http.MethodGet, "/akti/novi?station="+o.letva.ID.String(), nil).Body.String()
	if !strings.Contains(s, `name="vodostaj_jedinica" value="cm" checked`) || !strings.Contains(s, `name="vodostaj_rucno"`) || !strings.Contains(s, `data-nula="21000"`) {
		t.Error("obrazac akta mora nuditi izbor jedinice")
	}
	kad := time.Now().Add(-time.Hour).In(models.Zagreb)
	f := url.Values{"station_id": {o.letva.ID.String()}, "radnja": {models.AktUspostava}, "stupanj": {string(models.PhasePrep)}, "vrijedi": {kad.Format("2006-01-02T15:04")},
		"vodostaj_rucno": {"638"}, "vodostaj_jedinica": {"m"}, "vodostaj_kad": {kad.Format("2006-01-02T15:04")}}
	natrag := o.zovi(mux, "dežurni", http.MethodPost, "/akti/novi", f).Header().Get("Location")
	if !strings.Contains(mustUnescape(natrag), "kota 638 m n. J. m. je izvan raspona") {
		t.Errorf("kriva jedinica: %s", natrag)
	}
	if s := o.zovi(mux, "dežurni", http.MethodGet, natrag, nil).Body.String(); !strings.Contains(s, `value="638"`) || !strings.Contains(s, `name="vodostaj_jedinica" value="m" checked`) {
		t.Error("upisano i odabrana jedinica moraju ostati u obrascu")
	}
	f.Set("vodostaj_rucno", "216,38")
	odg := mustUnescape(o.zovi(mux, "dežurni", http.MethodPost, "/akti/novi", f).Header().Get("Location"))
	if !strings.Contains(odg, "Vodostaj 638 cm upisan je i u Očitanja letve.") {
		t.Fatalf("nacrt: %s", odg)
	}
	if s := o.zovi(mux, "dežurni", http.MethodGet, strings.SplitN(odg, "?", 2)[0], nil).Body.String(); !strings.Contains(s, "zabilježen vodostaj od 638 cm") {
		t.Error("u aktu mora pisati 638 cm")
	}
	rds, err := o.readings.List(context.Background(), repository.ReadingFilter{StationID: o.letva.ID.String(), Limit: 1})
	if err != nil || len(rds) != 1 || *rds[0].LevelCm != 638 || *rds[0].ZaKnjigu().LevelCm != 21638 || rds[0].Jedinica != models.JedinicaM {
		t.Errorf("očitanje: %+v, %v", rds, err)
	}
}
