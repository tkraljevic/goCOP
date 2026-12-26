package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
	webassets "gocop/web"
)

func xlsxTekstRedaka(t *testing.T, sadrzaj []byte) string {
	t.Helper()
	redci, err := procitajXLSX(sadrzaj)
	if err != nil {
		t.Fatal(err)
	}
	var sve []string
	for _, r := range redci {
		sve = append(sve, strings.Join(r, "|"))
	}
	return strings.Join(sve, "\n")
}

func stvarniPredlozakSredstava(t *testing.T) func(string) *template.Template {
	t.Helper()
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	predlosci := map[string]*template.Template{}
	return func(stranica string) *template.Template {
		if tp, ok := predlosci[stranica]; ok {
			return tp
		}
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		predlosci[stranica] = tp
		return tp
	}
}

func pripremiMedusektorskiPrijenos(t *testing.T) (*okolinaSredstava, *models.Skladiste, *models.UserPermissions) {
	t.Helper()
	o := novaOkolinaSredstava(t)
	o.mux.HandleFunc("GET /sredstva/mts.xlsx", o.h.IzvoziTablicu)
	ctx := context.Background()
	svi := &models.UserPermissions{IsGlobalAdmin: true}
	for _, q := range []string{
		`INSERT OR IGNORE INTO sectors (id, name, vgo_name, center_cop) VALUES ('F', 'Sektor F', 'VGO Split', 'COP Split')`,
		`INSERT OR IGNORE INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (40, 'F', 'Neretva', 'VGI', 'Metković')`,
	} {
		if _, err := o.baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	draz := &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: "Skladište Draž", Aktivno: true}
	metkovic := &models.Skladiste{Sektor: "F", AreaID: 40, Naziv: "Skladište Metković", Aktivno: true}
	for _, sk := range []*models.Skladiste{draz, metkovic} {
		if err := o.svc.SpremiSkladiste(ctx, svi, sk); err != nil {
			t.Fatal(err)
		}
	}
	d29 := time.Date(2025, 12, 29, 10, 0, 0, 0, models.Zagreb)
	d30 := time.Date(2025, 12, 30, 10, 0, 0, 0, models.Zagreb)
	d02 := time.Date(2026, 1, 2, 10, 0, 0, 0, models.Zagreb)
	for _, z := range []service.Zahvat{
		{Vrsta: models.PrometPrimka, Datum: d29, SkladisteID: o.sk.ID, VrstaID: "lopata", Kolicina: 40},
		{Vrsta: models.PrometPrimka, Datum: d29, SkladisteID: o.sk.ID, VrstaID: "vrece-50x80", Oblik: models.OblikPrazno, Kolicina: 200},
	} {
		if _, err := o.svc.Provedi(ctx, o.osoba, upravaSredstava(), z); err != nil {
			t.Fatal(err)
		}
	}
	redci, err := o.svc.Provedi(ctx, o.osoba, upravaSredstava(), service.Zahvat{
		Vrsta: models.PrometPrijenos, Datum: d30, SkladisteID: o.sk.ID, NaSkladisteID: metkovic.ID, VrstaID: "lopata", Kolicina: 12,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.svc.Provedi(ctx, o.osoba, upravaSredstava(), service.Zahvat{
		Vrsta: models.PrometPrijenos, Datum: d30, SkladisteID: o.sk.ID, NaSkladisteID: draz.ID, VrstaID: "vrece-50x80", Oblik: models.OblikPrazno, Kolicina: 50,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.svc.Zaprimi(ctx, o.osoba, svi, service.Zaprimanje{VezaID: redci[0].VezaID, Kolicina: 12, Datum: d02}); err != nil {
		t.Fatal(err)
	}
	return o, metkovic, svi
}

// Tablica sredstava na dan u Excelu pokazuje zaseban popis robe na putu bez
// promjene količina u skladištima; kad ničega nema, popisa nema; kad se
// pošiljke ne daju pročitati, to piše dok tablica ostaje.
func TestTablicaNaPutuExcel(t *testing.T) {
	o, metkovic, svi := pripremiMedusektorskiPrijenos(t)
	wPrazno := o.zovi(t, svi, http.MethodGet, "/sredstva/mts.xlsx?sektor=B&dan=2025-12-29", nil)
	if wPrazno.Code != http.StatusOK || strings.Contains(xlsxTekstRedaka(t, wPrazno.Body.Bytes()), "ROBA NA PUTU") {
		t.Fatalf("29.12. neočekivan ispis: %d", wPrazno.Code)
	}
	for _, sektor := range []string{"B", "F"} {
		w := o.zovi(t, svi, http.MethodGet, "/sredstva/mts.xlsx?sektor="+sektor+"&dan=2025-12-31", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("excel %s 31.12.: %d", sektor, w.Code)
		}
		provjeriSadrzi(t, "excel sektor "+sektor, xlsxTekstRedaka(t, w.Body.Bytes()),
			"ROBA NA PUTU NA DAN 31.12.2025.", "Lopata", "12", o.sk.Naziv, metkovic.Naziv, "30.12.2025.")
	}
	if _, err := o.baza.Exec(`ALTER TABLE mts_promet RENAME COLUMN prema_mjesto TO prema_mjesto_staro`); err != nil {
		t.Fatal(err)
	}
	wErr := o.zovi(t, svi, http.MethodGet, "/sredstva/mts.xlsx?sektor=B&dan=2025-12-31", nil)
	if wErr.Code != http.StatusOK {
		t.Fatalf("excel bez pošiljaka: %d", wErr.Code)
	}
	tekst := xlsxTekstRedaka(t, wErr.Body.Bytes())
	if !strings.Contains(tekst, "ne da pročitati") || strings.Contains(tekst, "no such column") {
		t.Errorf("excel poruka kvara: %s", tekst)
	}
}

// Stranica /sredstva na dan pokazuje popis robe na putu ispod tablice kad ima
// pošiljaka, ne pokazuje ga kad ih nema, i ispisuje poruku kad se ne daju pročitati.
func TestTablicaNaPutuStranica(t *testing.T) {
	o, metkovic, svi := pripremiMedusektorskiPrijenos(t)
	o.h.tmpl = stvarniPredlozakSredstava(t)

	wPrazno := o.zovi(t, svi, http.MethodGet, "/sredstva?sektor=B&dan=2025-12-29", nil)
	if wPrazno.Code != http.StatusOK || strings.Contains(wPrazno.Body.String(), "Roba na putu") {
		t.Fatalf("stranica 29.12.: %d", wPrazno.Code)
	}
	w := o.zovi(t, svi, http.MethodGet, "/sredstva?sektor=B&dan=2025-12-31", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("stranica 31.12.: %d", w.Code)
	}
	provjeriSadrzi(t, "stranica 31.12.", w.Body.String(),
		"Roba na putu na dan 31. 12. 2025.", "Lopata", "12", o.sk.Naziv, metkovic.Naziv, "30.12.2025.")

	if _, err := o.baza.Exec(`ALTER TABLE mts_promet RENAME COLUMN prema_mjesto TO prema_mjesto_staro`); err != nil {
		t.Fatal(err)
	}
	wErr := o.zovi(t, svi, http.MethodGet, "/sredstva?sektor=B&dan=2025-12-31", nil)
	body := wErr.Body.String()
	if wErr.Code != http.StatusOK || !strings.Contains(body, "ne da pročitati") || strings.Contains(body, "no such column") {
		t.Errorf("stranica bez pošiljaka: %d", wErr.Code)
	}
}

func provjeriSadrzi(t *testing.T, opis, tekst string, dijelovi ...string) {
	t.Helper()
	for _, dio := range dijelovi {
		if !strings.Contains(tekst, dio) {
			t.Errorf("%s nema %q", opis, dio)
		}
	}
}
