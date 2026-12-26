package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Kad se izvješća dionica ili zapisi dnevnika COP-a ne daju pročitati,
// obrazac sektorskog izvješća skriva formu i javlja što nije pročitano, a
// popis dnevnih izvješća javlja poruku umjesto praznog popisa. Podaci su
// izmišljeni.
func TestIzvjescaNeprocitano(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izv-neprocitano.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P — Primjerica', 'VGO Primjerica', 'COP Primjerica')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (71, 'P', 'Gornja Primjerica', 'VGI Primjerica', 'Primjerovo')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.71.1', 71, 'P', 'Primjerica, lijeva obala', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	secRepo := repository.NewSectionRepository(baza, rec)
	journalRepo := repository.NewJournalRepository(baza, rec)
	svc := service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), secRepo,
		repository.NewStationRepository(baza, rec), repository.NewReadingRepository(baza, rec),
		repository.NewEpisodeRepository(baza, rec), journalRepo, nil)
	svc.SetSektorska(repository.NewSektorskaIzvjescaRepository(baza, rec))

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewIzvjescaHandler(func() *service.IzvjescaService { return svc }, tmpl("izvjesca.html"), tmpl("izvjesce_form.html"), tmpl("izvjesce.html"))
	h.SetSektorsko(tmpl("sektorsko_form.html"), tmpl("sektorsko.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /izvjesca", h.ShowPopis)
	mux.HandleFunc("GET /sektorsko-izvjesce/{id}/uredi", h.ShowSektorskoUredi)

	voditelj := &models.User{ID: uuid.New(), FullName: "Marko Markić"}
	prava := &models.UserPermissions{AdminSectors: map[string]bool{"P": true}, AllowedSectors: map[string]bool{"P": true}}
	zovi := func(putanja string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, putanja, nil)
		ctx := context.WithValue(context.WithValue(r.Context(), contextKeyUser, voditelj), contextKeyPerms, prava)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		return w
	}
	stranica := func(sto, putanja string) string {
		t.Helper()
		w := zovi(putanja)
		if w.Code != http.StatusOK {
			t.Fatalf("%s (%s): status %d, želim 200\n%s", sto, putanja, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	exec := func(q string) {
		t.Helper()
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	const (
		pDionice  = "Izvješća dionica trenutačno se ne daju pročitati. Pokušaj ponovno."
		pSektor   = "Izvješća sektora trenutačno se ne daju pročitati. Pokušaj ponovno."
		nemaIzv   = "Nema izvješća"
		nemaDan   = "Nema izvješća dionica za taj dan."
		nijeSast  = "nije sastavljeno"
		sastaviBg = "Sastavi za dan"
	)

	// 1. Prazan popis kad sve tablice rade: ostaje kao dosad.
	ocekuj(t, "popis prazan (svi)", stranica("popis svi", "/izvjesca"),
		[]string{nemaIzv, nijeSast, sastaviBg, "Sva (0)", "Dionice (0)", "Sektor (0)"},
		[]string{pDionice, pSektor})
	ocekuj(t, "popis prazan (dan)", stranica("popis dan", "/izvjesca?prikaz=dan"),
		[]string{nemaDan, nijeSast, sastaviBg},
		[]string{pDionice, pSektor})

	// 2. Popis: izvješća dionica nečitljiva.
	exec(`ALTER TABLE dnevna_izvjesca RENAME TO dnevna_izvjesca_nema`)
	ocekuj(t, "popis bez dionica (svi)", stranica("bez dionica svi", "/izvjesca"),
		[]string{pDionice, "Trenutačno se ne daju pročitati: izvješća dionica."},
		[]string{nemaIzv, "no such table", "Dionice (0)", "Sva (0)"})
	ocekuj(t, "popis bez dionica (dan)", stranica("bez dionica dan", "/izvjesca?prikaz=dan"),
		[]string{pDionice},
		[]string{nemaDan, "no such table"})
	ocekuj(t, "popis bez dionica (vrsta=sektor)", stranica("bez dionica sektor", "/izvjesca?vrsta=sektor"),
		[]string{pDionice, "Nema izvješća za taj izbor"},
		[]string{"no such table"})
	exec(`ALTER TABLE dnevna_izvjesca_nema RENAME TO dnevna_izvjesca`)

	// 3. Popis: sektorska izvješća nečitljiva.
	exec(`ALTER TABLE sektorska_izvjesca RENAME TO sektorska_izvjesca_nema`)
	ocekuj(t, "popis bez sektorskih (svi)", stranica("bez sektorskih svi", "/izvjesca"),
		[]string{pSektor, "Trenutačno se ne daju pročitati: izvješća sektora."},
		[]string{nemaIzv, nijeSast, sastaviBg, "no such table", "Sektor (0)", "Sva (0)"})
	ocekuj(t, "popis bez sektorskih (vrsta=sektor)", stranica("bez sektorskih vrsta=sektor", "/izvjesca?vrsta=sektor"),
		[]string{pSektor, "Trenutačno se ne daju pročitati: izvješća sektora."},
		[]string{nemaIzv, nijeSast, "no such table"})
	ocekuj(t, "popis bez sektorskih (vrsta=dionice)", stranica("bez sektorskih vrsta=dionice", "/izvjesca?vrsta=dionice"),
		[]string{pSektor, "Nema izvješća za taj izbor"},
		[]string{nijeSast, "no such table"})
	exec(`ALTER TABLE sektorska_izvjesca_nema RENAME TO sektorska_izvjesca`)

	// 4. Popis: oba popisa nečitljiva.
	exec(`ALTER TABLE dnevna_izvjesca RENAME TO dnevna_izvjesca_nema`)
	exec(`ALTER TABLE sektorska_izvjesca RENAME TO sektorska_izvjesca_nema`)
	ocekuj(t, "popis bez ijednog", stranica("bez ijednog", "/izvjesca"),
		[]string{pDionice, pSektor, "izvješća dionica i izvješća sektora"},
		[]string{nemaIzv, nijeSast, sastaviBg, "no such table"})
	exec(`ALTER TABLE dnevna_izvjesca_nema RENAME TO dnevna_izvjesca`)
	exec(`ALTER TABLE sektorska_izvjesca_nema RENAME TO sektorska_izvjesca`)

	// 5. Obrazac sektorskog izvješća: otvori dnevnik, spremi izvješće pa pokvari čitanje popisa.
	danas := time.Now().In(models.Zagreb)
	pocetak := danas.AddDate(0, 0, -1)
	if err := journalRepo.SaveJournal(context.Background(), &models.Journal{
		Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a Primjerica", Year: danas.Year(), StartedAt: &pocetak,
	}); err != nil {
		t.Fatal(err)
	}
	sektorIzv := &models.SektorskoIzvjesce{
		Sektor:  "P",
		Dan:     danas,
		Sadrzaj: models.SektorskiSadrzaj{Hidrometeo: "Oblačno iznad Primjerice."},
	}
	if err := svc.SpremiSektorsko(context.Background(), voditelj, prava, sektorIzv, nil, nil); err != nil {
		t.Fatal(err)
	}
	putUredi := "/sektorsko-izvjesce/" + sektorIzv.ID + "/uredi"

	// Normalno (bez izvješća dionica i bez zapisa): obrazac radi kao dosad.
	ocekuj(t, "obrazac normalno", stranica("obrazac normalno", putUredi),
		[]string{`class="izvjesce-obrazac`, "Spremi nacrt", "Spremi i predaj", "Za taj dan nijedna dionica još nije napisala izvješće", "Dnevnik COP-a nema zapisa za taj dan."},
		[]string{"Trenutačno se ne daju pročitati"})

	// Kad se izvješća dionica ne daju pročitati: nema obrasca ni gumba za spremanje.
	exec(`ALTER TABLE dnevna_izvjesca RENAME TO dnevna_izvjesca_nema`)
	ocekuj(t, "obrazac bez izvješća dionica", stranica("obrazac bez dionica", putUredi),
		[]string{"Uredi izvješće sektora", "izvješća dionica", "ponovno malo kasnije"},
		[]string{`class="izvjesce-obrazac`, "Spremi nacrt", "Spremi i predaj", "Za taj dan nijedna dionica", "no such table"})
	// Na popisu se sektorsko izvješće i dalje vidi dok su izvješća dionica nečitljiva.
	ocekuj(t, "popis vidi sektorsko dok dionice ne rade", stranica("popis sa sektorskim", "/izvjesca"),
		[]string{pDionice, "/sektorsko-izvjesce/" + sektorIzv.ID},
		[]string{nemaIzv, "no such table"})
	exec(`ALTER TABLE dnevna_izvjesca_nema RENAME TO dnevna_izvjesca`)

	// Kad se zapisi dnevnika COP-a ne daju pročitati: nema obrasca ni gumba za spremanje.
	exec(`ALTER TABLE journal_entries RENAME TO journal_entries_nema`)
	ocekuj(t, "obrazac bez zapisa dnevnika", stranica("obrazac bez zapisa", putUredi),
		[]string{"Uredi izvješće sektora", "zapisi dnevnika COP-a", "ponovno malo kasnije"},
		[]string{`class="izvjesce-obrazac`, "Spremi nacrt", "Spremi i predaj", "Dnevnik COP-a nema zapisa", "no such table"})
	exec(`ALTER TABLE journal_entries_nema RENAME TO journal_entries`)

	// Kad se oba popisa ne daju pročitati: poruka navodi oba, bez obrasca.
	exec(`ALTER TABLE dnevna_izvjesca RENAME TO dnevna_izvjesca_nema`)
	exec(`ALTER TABLE journal_entries RENAME TO journal_entries_nema`)
	ocekuj(t, "obrazac bez oba popisa", stranica("obrazac bez oba", putUredi),
		[]string{"Uredi izvješće sektora", "izvješća dionica i zapisi dnevnika COP-a", "ponovno malo kasnije"},
		[]string{`class="izvjesce-obrazac`, "Spremi nacrt", "Spremi i predaj", "no such table"})
	exec(`ALTER TABLE dnevna_izvjesca_nema RENAME TO dnevna_izvjesca`)
	exec(`ALTER TABLE journal_entries_nema RENAME TO journal_entries`)

	// Pomoćne funkcije za poruku i vidljivost sektorskih izvješća.
	if p := porukaNeprocitanogPopisa(&IzvjescaPageData{SektorskaNisuProcitana: true, Sifra: "P.71.1"}); p != "" {
		t.Errorf("filtrirano po dionici ne smije javiti prazno za sektorska: %q", p)
	}
	vid := vidljivaSektorska(svc, prava, []models.SektorskoIzvjesce{{ID: "1", Sektor: "P"}, {ID: "2", Sektor: "R"}})
	if len(vid) != 1 || vid[0].ID != "1" {
		t.Errorf("vidljivaSektorska: %+v", vid)
	}
}
