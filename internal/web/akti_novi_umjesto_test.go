package web

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
)

// okolinaObrasca je obrazac novog akta za letvu Primjerovo s tri dionice:
// P.1.1 i P.1.2 bez dijelova, a P.1.3 s tri dijela, od kojih je letva
// mjerodavna za prva dva
type okolinaObrasca struct {
	*okolinaSastavljaca
	t   *testing.T
	mux *http.ServeMux
}

func novaOkolinaObrasca(t *testing.T) *okolinaObrasca {
	t.Helper()
	o := &okolinaObrasca{okolinaSastavljaca: novaOkolinaSastavljaca(t), t: t, mux: http.NewServeMux()}
	for _, kod := range []string{"P.1.2", "P.1.3"} {
		o.izvrsi(`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES (?, 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')`, kod)
		o.izvrsi(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, ?, ?, '2026-01-01')`, uuid.NewString(), kod, o.letva.ID.String())
	}
	letva := []string{o.letva.ID.String()}
	o.dijelovi("P.1.3", models.SectionPart{Seq: 1, Extent: "ušće – most", StationIDs: letva},
		models.SectionPart{Seq: 2, Extent: "most – ustava", StationIDs: letva}, models.SectionPart{Seq: 3, Extent: "ustava – cesta"})
	h := NewAktiHandler(func() *service.AktService { return o.akti }, o.users, o.stations,
		o.tmpl("akti.html"), o.tmpl("akt_form.html"), o.tmpl("akt.html"), o.tmpl("primatelji.html"))
	o.mux.HandleFunc("GET /akti/novi", h.ShowForm)
	o.mux.HandleFunc("POST /akti/novi", h.HandleCreate)
	o.mux.HandleFunc("GET /akti/{id}", h.ShowAkt)
	return o
}

func (o *okolinaObrasca) izvrsi(q string, p ...any) {
	o.t.Helper()
	if _, err := o.baza.Exec(q, p...); err != nil {
		o.t.Fatal(err)
	}
}

// dijelovi upisuje u registar dijelove dionice
func (o *okolinaObrasca) dijelovi(kod string, d ...models.SectionPart) {
	o.t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		o.t.Fatal(err)
	}
	o.izvrsi(`UPDATE sections SET parts = ? WHERE code = ?`, string(b), kod)
}

func (o *okolinaObrasca) otvori(adresa string) string {
	o.t.Helper()
	w := o.zovi(o.mux, "rukovoditelj", http.MethodGet, adresa, nil)
	if w.Code != http.StatusOK {
		o.t.Fatalf("%s: %d %s", adresa, w.Code, w.Header().Get("Location"))
	}
	return w.Body.String()
}

// polja je obrazac kakav stranica šalje: akt pripremnog stanja prije sati
func (o *okolinaObrasca) polja(radnja string, prijeSati int, dionice ...string) url.Values {
	return url.Values{"station_id": {o.letva.ID.String()}, "radnja": {radnja}, "stupanj": {"PRIPREMNO"}, "podrucje": {"1"}, "dionica": dionice,
		"vrijedi": {time.Now().Add(-time.Duration(prijeSati) * time.Hour).In(models.Zagreb).Format("2006-01-02T15:04")}}
}

func (o *okolinaObrasca) posalji(f url.Values) *httptest.ResponseRecorder {
	return o.zovi(o.mux, "rukovoditelj", http.MethodPost, "/akti/novi", f)
}

// ovjeri sastavlja akt kroz obrazac i ovjerava ga
func (o *okolinaObrasca) ovjeri(f url.Values) *models.Akt {
	o.t.Helper()
	l := o.posalji(f).Header().Get("Location")
	id := strings.TrimPrefix(strings.SplitN(l, "?", 2)[0], "/akti/")
	u := o.osobe["rukovoditelj"]
	a, _, err := o.akti.Ovjeri(context.Background(), ovlastiOsobe(u), u, id, service.PotvrdaOvjere{Primatelji: true})
	if err != nil {
		o.t.Fatalf("ovjera %s: %v", mustUnescape(l), err)
	}
	return a
}

// ponisti poništava ovjeren akt i vraća adresu gumba „Novi akt” s njegove stranice
func (o *okolinaObrasca) ponisti(a *models.Akt) string {
	o.t.Helper()
	u := o.osobe["uprava"]
	if _, _, err := o.akti.Storniraj(context.Background(), ovlastiOsobe(u), u, a.ID, "akt je ovjeren prerano"); err != nil {
		o.t.Fatal(err)
	}
	m := regexp.MustCompile(`href="([^"]+)">Novi akt</a>`).FindStringSubmatch(o.otvori("/akti/" + a.ID))
	if m == nil {
		o.t.Fatal("poništen akt nema gumba „Novi akt”")
	}
	return html.UnescapeString(m[1])
}

var kvacicaObrasca = regexp.MustCompile(`name="(?:dionica|dio)" value="([^"]+)" checked`)

// oznaceno su kvačice dionica i dijelova označene na stranici, redom
func oznaceno(stranica string) string {
	var out []string
	for _, m := range kvacicaObrasca.FindAllStringSubmatch(stranica, -1) {
		out = append(out, m[1])
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// Novi akt umjesto poništenog označi iste dionice i iste dijelove koje je
// poništeni obuhvaćao, ni manje ni više
func TestNoviAktUmjestoPonistenogNosiIsteDionice(t *testing.T) {
	t.Run("prekid dvaju akata", func(t *testing.T) {
		o := novaOkolinaObrasca(t)
		o.ovjeri(o.polja("USPOSTAVA", 10, "P.1.1"))
		o.ovjeri(o.polja("USPOSTAVA", 9, "P.1.2"))
		novi := o.ponisti(o.ovjeri(o.polja("PREKID", 8, "P.1.1", "P.1.2")))
		if ima := oznaceno(o.otvori(novi)); ima != "P.1.1 P.1.2 P.1.3/1 P.1.3/2" {
			t.Errorf("označeno: %s", ima)
		}
	})
	t.Run("prekid dijela akta", func(t *testing.T) {
		o := novaOkolinaObrasca(t)
		o.ovjeri(o.polja("USPOSTAVA", 10, "P.1.1", "P.1.2"))
		novi := o.ponisti(o.ovjeri(o.polja("PREKID", 8, "P.1.1")))
		if ima := oznaceno(o.otvori(novi)); ima != "P.1.1 P.1.3/1 P.1.3/2" {
			t.Errorf("označeno: %s", ima)
		}
	})
	t.Run("uspostava s izborom dijelova", func(t *testing.T) {
		o := novaOkolinaObrasca(t)
		f := o.polja("USPOSTAVA", 10, "P.1.2", "P.1.3")
		f.Set("dijelovi", "1")
		f["dio"] = []string{"P.1.3/2", "P.1.3/3"}
		novi := o.ponisti(o.ovjeri(f))
		if ima := oznaceno(o.otvori(novi)); ima != "P.1.2 P.1.3 P.1.3/2 P.1.3/3" {
			t.Errorf("označeno: %s", ima)
		}

		// dio je u registru u međuvremenu promijenjen: ne zna se koji je na aktu
		o.dijelovi("P.1.3", models.SectionPart{Seq: 1, Extent: "ušće – most"}, models.SectionPart{Seq: 2, Extent: "most – ustava"}, models.SectionPart{Seq: 3, Extent: "ustava – brana"})
		s := o.otvori(novi)
		if ima := oznaceno(s); ima != "P.1.2 P.1.3" || !strings.Contains(s, "pa nisu označeni. Označi ih za: P.1.3.") {
			t.Errorf("promijenjeni dijelovi, označeno: %s", ima)
		}

		// akt koji se ne da pročitati i akt koji nije poništen ne označe sve
		u, err := url.Parse(novi)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		for _, id := range []string{"nema-ga", o.ovjeri(o.polja("USPOSTAVA", 7, "P.1.1")).ID} {
			q.Set("umjesto", id)
			s := o.otvori("/akti/novi?" + q.Encode())
			if ima := oznaceno(s); ima != "P.1.3/1 P.1.3/2 P.1.3/3" || !strings.Contains(s, "nijedna dionica nije označena") {
				t.Errorf("umjesto %s označeno: %s", id, ima)
			}
		}
	})
}
