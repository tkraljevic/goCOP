package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// dijeloviDionice: uz dionicu s više dijelova obrazac nudi kvačice dijelova
// s retkom kako će stajati na aktu, a unaprijed su označeni dijelovi letve.
// Akt nabraja samo označene; dionica bez označenog dijela vraća obrazac s
// porukom, a povratak s pitanjem „Vrijedi od” čuva izbor. Riječi
// „poddionica” na obrascu nema (Odluke (14. 12. 2026.)).
func dijeloviDionice(t *testing.T, stationRepo *repository.StationRepository, aktiRepo *repository.AktiRepository, baza *sql.DB,
	zovi func(string, string, url.Values) *httptest.ResponseRecorder, mora func(*httptest.ResponseRecorder, string, ...string)) {
	t.Helper()
	ctx := context.Background()
	letva := &models.Station{ID: uuid.New(), Code: "probno-selo", Name: "Probno Selo", Watercourse: "Primjerica"}
	if err := stationRepo.CreateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	km := func(v float64) *float64 { return &v }
	dijelovi, err := json.Marshal([]models.SectionPart{
		{Seq: 1, WatercourseCode: "PROBNIK", StationingKind: "kkm", KmFrom: km(0), KmTo: km(2.971), Extent: "Ušće u p. Primjericu - državna granica"},
		{Seq: 2, WatercourseCode: "PRIMJERICA", StationingKind: "pkm", KmFrom: km(0), KmTo: km(10.578), Extent: "ušće kod Probnog Sela - drž. granica", StationIDs: []string{letva.ID.String()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO watercourses (code, official_name, name, kind) VALUES ('PROBNIK', 'kanal Probnik', 'Probnik', 'kanal')`,
		`INSERT INTO watercourses (code, official_name, name, kind) VALUES ('PRIMJERICA', 'potok Primjerica (Probno)', 'Primjerica (Probno)', 'potok')`,
		`INSERT INTO sections (code, area_id, sector_id, description, parts, created_at, updated_at) VALUES ('B.34.95', 34, 'B', 'izmišljena dionica s dva dijela', '` + string(dijelovi) + `', '2026-01-01', '2026-01-01')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.34.96', 34, 'B', 'l.o. r. Dunav, izmišljena dionica bez dijelova', '2026-01-01', '2026-01-01')`,
		`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES ('dd-1', 'B.34.95', '` + letva.ID.String() + `', '2026-01-01')`,
		`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES ('dd-2', 'B.34.96', '` + letva.ID.String() + `', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	const (
		probnik    = "k. Probnik, km 0+000 – 2+971, (ušće u p. Primjericu – državna granica)"
		primjerica = "p. Primjerica, km 0+000 – 10+578, (ušće kod Probnog Sela – drž. granica)"
	)
	// predložak piše „+” kao &#43;
	html := func(s string) string { return strings.ReplaceAll(s, "+", "&#43;") }

	w := zovi(http.MethodGet, "/akti/novi?station="+letva.ID.String(), nil)
	mora(w, "obrazac s dijelovima", `<input type="hidden" name="dijelovi" value="1">`, `<div class="akt-dijelovi" data-podrucje="34" role="group" aria-label="Dijelovi dionice B.34.95 u tekstu akta">`,
		"Dijelovi dionice u tekstu akta", `name="dio" value="B.34.95/1"> <span>`+html(probnik)+`</span>`, `name="dio" value="B.34.95/2" checked> <span>`+html(primjerica)+`</span>`,
		`value="B.34.96" checked> <strong class="mono">B.34.96</strong> <span>l.o. r. Dunav, izmišljena dionica bez dijelova</span>`,
		"Kod dionice s više dijelova označeni su dijelovi za koje je letva mjerodavna; akt nabraja samo označene.")
	if strings.Contains(strings.ToLower(w.Body.String()), "poddionic") {
		t.Error("obrazac akta spominje poddionicu")
	}

	posalji := func(f url.Values) string {
		t.Helper()
		f.Set("station_id", letva.ID.String())
		f.Set("radnja", "USPOSTAVA")
		f.Set("stupanj", "PRIPREMNO")
		f.Set("prognoza", "najavljen porast")
		f.Set("podrucje", "34")
		if f.Has("bez_dijelova") {
			f.Del("bez_dijelova") // obrazac bez kvačica dijelova (stariji ili spremljen)
		} else {
			f.Set("dijelovi", "1")
		}
		f.Set("dionica", "B.34.95")
		f.Add("dionica", "B.34.96")
		return zovi(http.MethodPost, "/akti/novi", f).Header().Get("Location")
	}
	nacrt := func(f url.Values) string {
		t.Helper()
		l, err := url.QueryUnescape(posalji(f))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := nacrt(url.Values{"vrijedi": {"2026-09-15T12:00"}, "potvrda_vrijedi": {"1"}}); !strings.Contains(l, "za dionicu B.34.95 označi barem jedan dio") {
		t.Errorf("dionica bez označenog dijela: %s", l)
	}
	// „Vrijedi od” daleko unatrag traži potvrdu: obrazac se vraća s istim izborom dijelova
	l := posalji(url.Values{"vrijedi": {"2026-09-10T12:00"}, "dio": {"B.34.95/1"}})
	if !strings.Contains(l, "potvrdi=vrijedi") {
		t.Fatalf("povratak s pitanjem: %s", l)
	}
	mora(zovi(http.MethodGet, l, nil), "povratak s dijelovima", `name="dio" value="B.34.95/1" checked>`, `name="dio" value="B.34.95/2">`)

	l = nacrt(url.Values{"vrijedi": {"2026-09-15T12:00"}, "potvrda_vrijedi": {"1"}, "dio": {"B.34.95/1"}})
	id := strings.TrimPrefix(strings.SplitN(l, "?", 2)[0], "/akti/")
	a, err := aktiRepo.GetAkt(ctx, id)
	if err != nil || a == nil {
		t.Fatalf("nacrt s jednim dijelom: %s (%v)", l, err)
	}
	if len(a.Dionice) != 2 || a.Dionice[0].Opis != "– "+probnik || a.Dionice[1].Opis != "l.o. r. Dunav, izmišljena dionica bez dijelova" {
		t.Errorf("dionice nacrta: %+v", a.Dionice)
	}
	mora(zovi(http.MethodGet, "/akti/"+id, nil), "stranica akta s dijelom", `<dt class="mono">B.34.95</dt><dd><ul class="akt-dijelovi-retci"><li>`+html(probnik)+`</li></ul></dd>`,
		`<dt class="mono">B.34.96</dt><dd>l.o. r. Dunav, izmišljena dionica bez dijelova</dd>`)
	if w := zovi(http.MethodPost, "/akti/"+id+"/obrisi", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("brisanje nacrta: %d", w.Code)
	}

	// obrazac bez polja „dijelovi”: zadani dijelovi, ne greška
	l = nacrt(url.Values{"vrijedi": {"2026-09-15T12:00"}, "potvrda_vrijedi": {"1"}, "bez_dijelova": {"1"}})
	id = strings.TrimPrefix(strings.SplitN(l, "?", 2)[0], "/akti/")
	if a, err := aktiRepo.GetAkt(ctx, id); err != nil || a == nil || len(a.Dionice) != 2 || a.Dionice[0].Opis != "– "+primjerica {
		t.Fatalf("nacrt bez polja dijelova: %s %+v (%v)", l, a, err)
	}
	if w := zovi(http.MethodPost, "/akti/"+id+"/obrisi", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("brisanje drugog nacrta: %d", w.Code)
	}
}
