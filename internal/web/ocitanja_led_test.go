package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/led"
	"gocop/internal/models"
)

// Ledena pojava upisuje se obrascem očitanja, i bez vodostaja; postotak
// površine čita se samo uz ledohod, a neispravan vraća na obrazac.
func TestLedKrozObrazacOcitanja(t *testing.T) {
	o := novaOkolinaPrava(t)
	kad := time.Now().In(models.Zagreb).Add(-time.Hour).Format("2006-01-02T15:04")
	upisi := func(polja url.Values) url.Values {
		t.Helper()
		polja.Set("station_id", o.st.ID.String())
		polja.Set("measured_at", kad)
		_, upit := preusmjerenje(t, posaljiObrazac(o.h.HandleCreate, o.pero, o.peroOvl, "/readings/create", polja))
		return upit
	}
	if upit := upisi(url.Values{"led": {"ledostaj"}}); upit.Get("error") != "" {
		t.Fatalf("samo led: %v", upit)
	}
	if upit := upisi(url.Values{"led": {"ledohod"}, "led_posto": {"x"}}); !strings.Contains(upit.Get("error"), "ploveći led") ||
		upit.Get("led") != "ledohod" || upit.Get("led_posto") != "x" {
		t.Errorf("nečitljiv postotak: %v", upit)
	}
	if upit := upisi(url.Values{"led": {"ledohod"}, "led_posto": {"150"}}); !strings.Contains(upit.Get("error"), "od 0 do 100") {
		t.Errorf("postotak 150: %v", upit)
	}
	if upit := upisi(url.Values{"led": {"santa"}}); !strings.Contains(upit.Get("error"), "nepoznata ledena pojava") {
		t.Errorf("nepoznata pojava: %v", upit)
	}
	if upit := upisi(url.Values{"led": {"obalni"}, "led_posto": {"40"}, "level_cm": {"120"}}); upit.Get("error") != "" {
		t.Fatalf("obalni led uz vodostaj: %v", upit)
	}
	sva, err := o.ocitanja.ListForGauges(context.Background(), []string{o.st.ID.String()}, nil, time.Now().Add(-3*time.Hour), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	nadjeno := map[string]*int{}
	for _, rd := range sva {
		if rd.Led != "" {
			nadjeno[rd.Led] = rd.LedPosto
		}
	}
	if _, ima := nadjeno["ledostaj"]; !ima || len(nadjeno) != 2 || nadjeno["obalni"] != nil {
		t.Errorf("upisano: %v", nadjeno)
	}

	// obrazac izmjene pokazuje upisani led, a stranica letve led u povijesti
	var idLedostaja uuid.UUID
	for _, rd := range sva {
		if rd.Led == models.LedLedostaj {
			idLedostaja = rd.ID
		}
	}
	w := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/edit/"+idLedostaja.String(), nil))
	if html := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(html, `<option value="ledostaj" selected>ledostaj</option>`) {
		t.Errorf("obrazac izmjene: %d", w.Code)
	}
	w = o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+o.st.ID.String(), nil))
	if html := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(html, "led: ledostaj") || !strings.Contains(html, "led <strong>obalni led</strong>") {
		t.Errorf("stranica letve: %d", w.Code)
	}
}

// Popis očitanja: led bez vodostaja je vrijednost retka, a uz vodostaj ide
// u opis.
func TestLedNaPopisuOcitanja(t *testing.T) {
	sad := time.Now()
	posto := 30
	samoLed := models.Reading{MeasuredAt: sad.Add(-time.Hour), Led: models.LedLedostaj, Source: models.ReadingSourceManual}
	r := redakOcitanja(models.GaugeSummary{Latest: &samoLed}, ProtokLetve{}, ZnakLetve{}, sad)
	if r.Vrijed != "ledostaj" {
		t.Errorf("samo led: %q", r.Vrijed)
	}
	cm := 120
	uzVodostaj := models.Reading{MeasuredAt: sad.Add(-time.Hour), LevelCm: &cm, Led: models.LedLedohod, LedPosto: &posto, Source: models.ReadingSourceManual}
	r = redakOcitanja(models.GaugeSummary{Latest: &uzVodostaj}, ProtokLetve{}, ZnakLetve{}, sad)
	if r.Vrijed != "120 cm" || !strings.Contains(r.Opis, "led: ledohod, 30 % površine") {
		t.Errorf("uz vodostaj: %q %q", r.Vrijed, r.Opis)
	}
}

// Stranica Prognoze › Led uz izvješće pokazuje zadnje opažanje leda na
// letvi, a bez opažanja kaže da led nije upisan.
func TestOpazanjeNaStraniciLeda(t *testing.T) {
	h := &LedPrognozaHandler{}
	s := led.Stanje{Postaja: led.Postaja{Kod: "batina"}, Put: []led.TockaPuta{{Datum: time.Date(2026, 11, 1, 0, 0, 0, 0, models.Zagreb)}}}
	if got := h.opazanjeLeda(context.Background(), s); got != "" {
		t.Errorf("bez izvora opažanja: %q", got)
	}
	posto := 25
	var od time.Time
	opazanja := map[string]models.Reading{"batina": {ID: uuid.New(), Led: models.LedLedohod, LedPosto: &posto, Observer: "Ivo Ivić",
		MeasuredAt: time.Date(2026, 11, 30, 6, 15, 0, 0, time.UTC)}}
	h.opazanja = func(_ context.Context, kodovi []string, t0 time.Time) (map[string]models.Reading, error) {
		od = t0
		out := map[string]models.Reading{}
		for _, k := range kodovi {
			if rd, ima := opazanja[k]; ima {
				out[k] = rd
			}
		}
		return out, nil
	}
	if got := h.opazanjeLeda(context.Background(), s); got != "Zadnje opažanje na letvi: ledohod, 25 % površine, 30. 11. u 07:15 (Ivo Ivić)." {
		t.Errorf("opažanje: %q", got)
	}
	if !od.Equal(s.Put[0].Datum) {
		t.Errorf("čita od %s", od)
	}
	s.Postaja.Kod = "osijek"
	if got := h.opazanjeLeda(context.Background(), s); got != "U ovoj sezoni led na letvi nije upisan." {
		t.Errorf("bez opažanja: %q", got)
	}
	s.Postaja.Uzvodna = true
	if got := h.opazanjeLeda(context.Background(), s); got != "" {
		t.Errorf("uzvodna: %q", got)
	}
	s.Postaja.Uzvodna = false
	h.opazanja = func(context.Context, []string, time.Time) (map[string]models.Reading, error) {
		return nil, context.Canceled
	}
	if got := h.opazanjeLeda(context.Background(), s); got != "" {
		t.Errorf("greška čitanja: %q", got)
	}
}

// Današnja vrijednost u obilasku i na kartici Moje letve: vodostaj, bez
// njega led, a bez ičega prazno.
func TestVrijednostDanas(t *testing.T) {
	cm := 85
	for _, c := range []struct {
		rd   models.Reading
		want string
	}{
		{models.Reading{LevelCm: &cm, Led: models.LedObalni}, "85 cm"},
		{models.Reading{Led: models.LedLedostaj}, "ledostaj"},
		{models.Reading{}, ""},
	} {
		if got := vrijednostDanas(&c.rd); got != c.want {
			t.Errorf("%+v: %q, želim %q", c.rd, got, c.want)
		}
	}
}
