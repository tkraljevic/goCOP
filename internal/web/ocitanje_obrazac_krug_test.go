package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Obrazac za izmjenu očitanja vraća brojeve kakvi su spremljeni: tko ispravi
// samo napomenu, ne smije promijeniti protok, kišu ni temperaturu. Prije je
// polje pisalo jednu decimalu, pa bi mali protok postao 0.
func TestIzmjenaNapomeneNeZaokruziBrojeve(t *testing.T) {
	o := novaOkolinaIzmjeneOcitanja(t)
	ctx := context.Background()
	kad := time.Now().In(models.Zagreb).AddDate(0, 0, -1).Truncate(time.Hour)
	rd := &models.Reading{StructureID: o.objekt.ID.String(), MeasuredAt: kad.UTC(), LevelCm: new(150), FlowM3s: new(0.034),
		FlowMethod: models.FlowMethodKrivulja, TempC: new(12.35), RainMm: new(12.46), Source: models.ReadingSourceManual}
	if err := o.ocit.Create(ctx, o.ovl, rd); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/readings/edit/"+rd.ID.String(), nil)
	r.SetPathValue("id", rd.ID.String())
	w := odgovor(o.h.ShowForm, r, o.admin, o.ovl)
	polje := func(ime string) string {
		t.Helper()
		m := regexp.MustCompile(`(?s)<input[^>]*name="` + ime + `"[^>]*value="([^"]*)"`).FindStringSubmatch(w.Body.String())
		if m == nil {
			t.Fatalf("obrazac nema polje %s", ime)
		}
		return m[1]
	}
	forma := url.Values{"id": {rd.ID.String()}, "measured_at": {kad.Format("2006-01-02T15:04")}, "level_cm": {"150"},
		"flow_m3s": {polje("flow_m3s")}, "flow_method": {models.FlowMethodKrivulja}, "temp_c": {polje("temp_c")},
		"oborina_mm": {polje("oborina_mm")}, "source": {models.ReadingSourceManual}, "note": {"ispravljena napomena"}}
	spremi := func() *models.Reading {
		t.Helper()
		if w := posaljiObrazac(o.h.HandleUpdate, o.admin, o.ovl, "/readings/update", forma); !strings.Contains(w.Header().Get("Location"), "success=") {
			t.Fatalf("izmjena odbijena: %q", w.Header().Get("Location"))
		}
		return o.procitaj(t, rd.ID)
	}
	got := spremi()
	if !istaDecimala(got.FlowM3s, new(0.034)) || !istaDecimala(got.TempC, new(12.35)) || !istaDecimala(got.RainMm, new(12.46)) {
		t.Errorf("brojevi su promijenjeni: polja %q %q %q", forma["flow_m3s"], forma["temp_c"], forma["oborina_mm"])
	}
	if got.Note != "ispravljena napomena" || got.FlowMethod != models.FlowMethodKrivulja {
		t.Errorf("napomena %q, način protoka %q", got.Note, got.FlowMethod)
	}

	// Rukom upisan protok više nije iz krivulje, pa ga kasniji ispravak
	// vodostaja ne smije preračunati.
	forma.Set("flow_m3s", "0,05")
	if got := spremi(); !istaDecimala(got.FlowM3s, new(0.05)) || got.FlowMethod != "" {
		t.Errorf("rukom promijenjen protok: %v %q", *got.FlowM3s, got.FlowMethod)
	}
}
