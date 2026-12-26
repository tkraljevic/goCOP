package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Kote nule koje se ne daju pročitati zaustave i pregled i upis snimki korita
// s porukom, bez teksta greške baze. Prije bi snimka ostala bez prepoznatog
// visinskog sustava.
func TestSnimkeKoritaKadSeKoteNeDajuProcitati(t *testing.T) {
	o, izgradjene := okolinaSnimki(t)
	o.h.SetKoteLetve(func(string) (float64, float64, bool, error) { return 0, 0, false, errors.New("sql: nema tablice") })
	pregled := viseDijelni(t, "/administracija/uvoz-profila/pregled", map[string]string{"letva": "primjerovo"},
		datotekaObrasca{"datoteke", "profil-a.csv", snimkaKorita("3/1/2020", "100,00", 120, 5)})
	for opis, w := range map[string]*httptest.ResponseRecorder{
		"pregled": odgovor(o.h.PregledUvozaProfila, pregled, o.pero, o.peroOvl),
		"upis":    odgovor(o.h.UpisiProfile, obicniObrazac("/administracija/uvoz-profila/upisi", "letva=primjerovo"), o.pero, o.peroOvl),
	} {
		if g := porukaGreske(htmlUTekst(w.Body.String())); g != porukaCitanjaLetve {
			t.Errorf("%s: poruka %q, očekivana %q", opis, g, porukaCitanjaLetve)
		}
	}
	if len(*izgradjene) != 0 || len(o.datoteke(t)) != 0 {
		t.Errorf("bez kota je nešto zapisano: %v %v", *izgradjene, o.datoteke(t))
	}
}

// Prevelika datoteka odbije se s granicom u poruci, i kod niza i kod
// posebnog izvora.
func TestUvozOdbijaPrevelikuDatoteku(t *testing.T) {
	o := novaOkolinaVrata(t)
	for _, s := range []struct {
		opis, polje, poruka string
		velicina            int64
		h                   http.HandlerFunc
	}{
		{"niz", "datoteka", "Datoteka je 65 MB, a granica je 64 MB.", 65 << 20, o.h.PregledUvoza},
		{"posebni izvor", "datoteke", "Datoteke zajedno prelaze 256 MB.", 257 << 20, o.h.PregledIzvora},
	} {
		r := viseDijelni(t, "/", map[string]string{"format": "pegelonline", "letva": "primjerovo"},
			datotekaObrasca{s.polje, "primjerovo.json", pegelPrimjerova})
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		r.MultipartForm.File[s.polje][0].Size = s.velicina
		w := odgovor(s.h, r, o.pero, o.peroOvl)
		if g := porukaGreske(htmlUTekst(w.Body.String())); g != s.poruka {
			t.Errorf("%s: %q, očekivano %q", s.opis, g, s.poruka)
		}
	}
}

// okolinaBrisanja je registar s jednom izmišljenom letvom i bazom koju test
// može pokvariti.
func okolinaBrisanja(t *testing.T) (*service.StationService, *models.Station, *models.User, *models.UserPermissions, func(string)) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "letve.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "test")
	dionice := service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker())
	letve := service.NewStationService(repository.NewStationRepository(baza, rec), dionice, service.NewSSEBroker())
	pero := &models.User{ID: uuid.New(), FullName: "Pero Perić", IsGlobalAdmin: true}
	ovl := &models.UserPermissions{User: *pero, IsGlobalAdmin: true}
	st := &models.Station{Name: "Srednja Kula", Code: "srednja-kula"}
	if err := letve.CreateStation(context.Background(), ovl, st, ""); err != nil {
		t.Fatal(err)
	}
	return letve, st, pero, ovl, func(q string) {
		t.Helper()
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

// Letva kojoj su očitanja prebrojena briše se kao i prije: obrazac vodi na
// popis, program dobije potvrdu, a drugo brisanje kaže da letve više nema.
func TestBrisanjeLetveIDrugiPokusaj(t *testing.T) {
	letve, st, pero, ovl, _ := okolinaBrisanja(t)
	h := &StationsHandler{stationService: letve}
	stranica := func(tijelo string) *httptest.ResponseRecorder {
		r := obicniObrazac("/api/stations/delete", tijelo)
		r.Header.Set("Accept", "text/html")
		return odgovor(h.HandleDeleteStationAPI, r, pero, ovl)
	}
	izPrograma := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/stations/delete", strings.NewReader(`{"station_id":"`+st.ID.String()+`"}`))
		r.Header.Set("Content-Type", "application/json")
		return odgovor(h.HandleDeleteStationAPI, r, pero, ovl)
	}
	if w := odgovor(h.HandleDeleteStationAPI, obicniObrazac("/", ""), nil, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("bez prijave: %d", w.Code)
	}
	if w := stranica("station_id=nije-oznaka"); w.Code != http.StatusBadRequest {
		t.Errorf("neispravna oznaka: %d", w.Code)
	}
	kamo := func(w *httptest.ResponseRecorder) (string, url.Values) {
		t.Helper()
		u, err := url.Parse(w.Header().Get("Location"))
		if err != nil || w.Code != http.StatusSeeOther {
			t.Fatalf("status %d, odredište %q: %v", w.Code, w.Header().Get("Location"), err)
		}
		return u.Path, u.Query()
	}
	if put, q := kamo(stranica("station_id=" + st.ID.String())); put != "/stations" || !strings.Contains(q.Get("success"), "obrisana") {
		t.Errorf("brisanje: %s %v", put, q)
	}
	if put, q := kamo(stranica("station_id=" + st.ID.String())); put != "/stations" || q.Get("error") == "" {
		t.Errorf("drugo brisanje iz obrasca: %s %v", put, q)
	}
	if w := izPrograma(); w.Code != http.StatusNotFound {
		t.Errorf("drugo brisanje iz programa: %d", w.Code)
	}
	if err := letve.CreateStation(context.Background(), ovl, st, ""); err != nil {
		t.Fatal(err)
	}
	if w := izPrograma(); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"success":true`) {
		t.Errorf("brisanje iz programa: %d %s", w.Code, w.Body.String())
	}
}

// Naziv susjedne letve ostaje prazan kad je registar nema i kad se ne da
// pročitati, a stranica se prikaže.
func TestImeSusjedneLetve(t *testing.T) {
	letve, st, _, _, pokvari := okolinaBrisanja(t)
	h := &ReadingsHandler{stationService: letve}
	ctx := context.Background()
	if ime := h.imeLetve(ctx, st.Code); ime != "Srednja Kula" {
		t.Errorf("poznata letva: %q", ime)
	}
	if ime := h.imeLetve(ctx, "nepoznata"); ime != "" {
		t.Errorf("nepoznata letva: %q", ime)
	}
	pokvari(`ALTER TABLE section_stations RENAME TO section_stations_negdje`)
	if ime := h.imeLetve(ctx, st.Code); ime != "" {
		t.Errorf("letva koja se ne da pročitati: %q", ime)
	}
}

// Potvrđena datoteka koja se više ne čita kao tablica vraća grešku, a ne
// prazan niz.
func TestRedciPotvrdjenog(t *testing.T) {
	u := UvozNiza{StupacVrijeme: 0, StupacVrijednost: 1, Zona: "UTC"}
	if redci, err := redciPotvrdjenog("niz.csv", []byte("samo zaglavlje\n"), u); err == nil || len(redci) != 0 {
		t.Errorf("datoteka bez redaka: %v %v", redci, err)
	}
	redci, err := redciPotvrdjenog("niz.csv", []byte("vrijeme;vodostaj\n2026-08-21 02:00;253\n2026-08-21 03:00;255\n"), u)
	if err != nil || len(redci) != 2 {
		t.Errorf("ispravna datoteka: %v %v", redci, err)
	}
}
