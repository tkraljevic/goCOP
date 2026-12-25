package dhmz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Kad se upozorenja za jedan dan ne daju pročitati, Upozorenja pamti koji dan
// nedostaje i vraća upozorenja pročitanog dana.
func TestUpozorenjaJedanDanNedostupan(t *testing.T) {
	istek := time.Now().AddDate(0, 0, 2).In(Zagreb).Format("2006-01-02 15:04:05-07:00")
	xmlDan := func(dogadjaj string) string {
		return `<?xml version="1.0" encoding="UTF-8"?><alert><info><language>hr</language><event>` + dogadjaj + `</event><expires>` + istek +
			`</expires><parameter><valueName>awareness_level</valueName><value>2; yellow; Moderate</value></parameter><area><areaDesc>Primjerska</areaDesc></area></info></alert>`
	}
	stanje := map[string]string{"/danas": xmlDan("Žuto upozorenje za kišu"), "/sutra": xmlDan("Žuto upozorenje za vjetar")}
	radi := map[string]bool{"/danas": true, "/sutra": true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !radi[r.URL.Path] {
			http.Error(w, "nedostupno", http.StatusServiceUnavailable)
			return
		}
		if _, err := w.Write([]byte(stanje[r.URL.Path])); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()

	novi := func(sat func() time.Time) *Klijent {
		return &Klijent{Sada: sat, Adrese: map[string]string{
			AdresaUpozorenjaDanas: srv.URL + "/danas",
			AdresaUpozorenjaSutra: srv.URL + "/sutra",
		}}
	}
	ctx := context.Background()

	// 1. Sutra ne radi, danas ima upozorenje: vraća današnje upozorenje i BezSutra.
	radi["/danas"], radi["/sutra"] = true, false
	u, kad, err := novi(nil).Upozorenja(ctx)
	var g *GreskaUpozorenja
	if !errors.As(err, &g) || g.BezDanas || !g.BezSutra || g.Error() == "" || errors.Is(err, ErrStaraUpozorenja) {
		t.Fatalf("sutra nedostupno: err=%v (%+v)", err, g)
	}
	if len(u) != 1 || !strings.Contains(u[0].Dogadjaj, "kišu") || kad.IsZero() {
		t.Errorf("sutra nedostupno: današnje upozorenje = %+v, kad=%v", u, kad)
	}

	// 2. Danas ne radi, sutra ima upozorenje: vraća sutrašnje upozorenje i BezDanas.
	radi["/danas"], radi["/sutra"] = false, true
	u, kad, err = novi(nil).Upozorenja(ctx)
	g = nil
	if !errors.As(err, &g) || !g.BezDanas || g.BezSutra || errors.Is(err, ErrStaraUpozorenja) {
		t.Fatalf("danas nedostupno: err=%v (%+v)", err, g)
	}
	if len(u) != 1 || !strings.Contains(u[0].Dogadjaj, "vjetar") || kad.IsZero() {
		t.Errorf("danas nedostupno: sutrašnje upozorenje = %+v, kad=%v", u, kad)
	}

	// 3. Oba dana ne rade: BezDanas i BezSutra, kad je nula.
	radi["/danas"], radi["/sutra"] = false, false
	u, kad, err = novi(nil).Upozorenja(ctx)
	g = nil
	if !errors.As(err, &g) || !g.BezDanas || !g.BezSutra || len(u) != 0 || !kad.IsZero() {
		t.Fatalf("oba nedostupna: len=%d kad=%v err=%v (%+v)", len(u), kad, err, g)
	}

	// 4. Oba dana rade: oba upozorenja bez greške; zatim danas zastari dulje od 6 h.
	pocetak := time.Now().Truncate(time.Second)
	sada := pocetak
	k := novi(func() time.Time { return sada })
	radi["/danas"], radi["/sutra"] = true, true
	u, _, err = k.Upozorenja(ctx)
	if err != nil || len(u) != 2 {
		t.Fatalf("oba dana rade: len=%d err=%v", len(u), err)
	}
	radi["/danas"], radi["/sutra"] = false, true
	sada = pocetak.Add(TrajanjeUpozorenja + time.Minute)
	u, kad, err = k.Upozorenja(ctx)
	g = nil
	if !errors.As(err, &g) || !g.BezDanas || g.BezSutra || !errors.Is(err, ErrStaraUpozorenja) || len(u) != 1 || !kad.Equal(pocetak) {
		t.Fatalf("danas zastarjelo: len=%d kad=%v err=%v (%+v)", len(u), kad, err, g)
	}
}
