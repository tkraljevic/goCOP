package web

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Kad na Održavanju baze radnja zapne zbog same baze, osoba pročita što nije uspjelo i
// gdje je razlog. Tekst iz baze, koji je na engleskom, piše samo u dnevniku programa.
func TestOdrzavanjeBazeBezTekstaBaze(t *testing.T) {
	ctx := context.Background()
	ps, rec, baza := cvorZaUvoz(t, "cop-proba")
	if err := ps.CreateNetwork(ctx, "Proba"); err != nil {
		t.Fatal(err)
	}
	ps.SetWantsAll(true)
	const kanal = "probni/16/2026"
	if _, err := rec.RecordIn(ctx, baza, kanal, "probni", "p-1", map[string]string{"id": "p-1"}); err != nil {
		t.Fatal(err)
	}
	stara := filepath.Join(t.TempDir(), "stara.db")
	if _, err := ps.ExportFile(ctx, stara, []string{kanal}); err != nil {
		t.Fatal(err)
	}
	arhiva, err := os.ReadFile(stara)
	if err != nil {
		t.Fatal(err)
	}
	var paket bytes.Buffer
	if _, err := ps.IzveziCop(ctx, peers.CopObuhvat{Vrsta: "probni", AreaID: 16}, []string{kanal}, false, &paket); err != nil {
		t.Fatal(err)
	}
	_, zatvoreniRec, zatvorena := cvorZaUvoz(t, "cop-zatvorena")
	if err := zatvorena.Close(); err != nil {
		t.Fatal(err)
	}
	opcije := func(context.Context) (models.Opcije, error) {
		return models.Opcije{BrisanjePovijestiVerzija: true}, nil
	}
	kvar := &DBMaintHandler{db: func() *sql.DB { return zatvorena }, rec: zatvoreniRec, peers: ps, dbPath: func() string { return "" }, opcije: opcije,
		izmijeniOpcije: func(context.Context, *models.UserPermissions, func(*models.Opcije)) error { return zatvorena.Ping() }}
	uMrezi := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec, peers: ps}
	radnja := func(f http.HandlerFunc, metoda, upit string, polja url.Values) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			f(w, zahtjevPostavki(metoda, "/administracija/baza"+upit, polja, kaoAdmin))
			return w
		}
	}
	izvoz := "?kind=probni&area=16&year=2026"
	const necitljiva = `UPDATE record_versions SET schema_version = 'x' WHERE entity = 'probni'`
	const neDaUpisati = `DELETE FROM record_versions WHERE entity = 'probni';
		CREATE TRIGGER IF NOT EXISTS kvar BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'constraint proba'); END`
	for _, x := range []struct {
		opis, pokvari string
		radi          func() *httptest.ResponseRecorder
		poruka        string
	}{
		{"sažimanje", "", radnja(kvar.HandleCompact, http.MethodPost, "", url.Values{"days": {"90"}}), "Povijest izmjena nije sažeta. "},
		{"spomenici", "", radnja(kvar.HandlePurgeTombstones, http.MethodPost, "", nil), "Spomenici obrisanih zapisa nisu obrisani. "},
		{"baza na disku", "", radnja(kvar.HandleVacuum, http.MethodPost, "", nil), "Baza nije sažeta na disku. "},
		{"pregledano", "", radnja(kvar.HandlePopravljenoPregledano, http.MethodPost, "", nil), "Potvrda nije spremljena. "},
		{"pohrana", "", radnja(kvar.HandlePohrana, http.MethodPost, "", url.Values{"cuvanje_slika_dana": {"30"}}), "Rok čuvanja fotografija nije spremljen. "},
		{"izvoz paketa", necitljiva, radnja(uMrezi.HandleExport, http.MethodGet, izvoz, nil), "Paket nije izdan. "},
		{"izvoz stare arhive", "", radnja(uMrezi.HandleExport, http.MethodGet, izvoz+"&oblik=db", nil), "Arhiva nije izvezena. "},
		{"uvoz paketa", neDaUpisati, func() *httptest.ResponseRecorder { return posaljiArhivu(uMrezi, paket.Bytes(), "paket.cop", kaoAdmin) }, "Paket nije ugrađen. "},
		{"uvoz stare arhive", "", func() *httptest.ResponseRecorder { return posaljiArhivu(uMrezi, arhiva, "stara.db", kaoAdmin) }, "Arhiva nije uvezena. "},
	} {
		t.Run(x.opis, func(t *testing.T) {
			if _, err := baza.Exec(x.pokvari); err != nil {
				t.Fatal(err)
			}
			dnevnik := dnevnikPrograma(t)
			_, upit := preusmjerenje(t, x.radi())
			p := upit.Get("error")
			if !strings.HasPrefix(p, x.poruka+"Razlog je u dnevniku programa.") || strings.Contains(p, "sql") || strings.Contains(p, "constraint") {
				t.Errorf("poruka: %q (%v)", p, upit)
			}
			if d := dnevnik.String(); !strings.Contains(d, "Održavanje baze: "+strings.TrimSuffix(x.poruka, ". ")+": ") ||
				!strings.Contains(d, "sql") && !strings.Contains(d, "constraint") {
				t.Errorf("dnevnik: %q", d)
			}
		})
	}
}

// Ni na Stanju razmjene nema teksta iz baze: uz računalo piše da razmjena nije uspjela
// zbog baze, a greška veze ostaje kakva je bila
func TestStanjeRazmjeneBezTekstaBaze(t *testing.T) {
	ps, _, baza := cvorZaUvoz(t, "cop-proba")
	h := &SyncHandler{peers: ps}
	const veza = "veza s računalom nije uspostavljena"
	st := &peers.Status{Peers: make([]peers.PeerStatus, 3)}
	st.Peers[0].State.LastError = "upis primljenog: database is locked (5) (SQLITE_BUSY)"
	st.Peers[1].State.LastError = veza
	r := zahtjevPostavki(http.MethodPost, "/api/sync/status", nil, kaoAdmin)
	prikaz := h.zaPrikaz(r, st)
	for i, treba := range []string{razmjenaZbogBaze, veza, ""} {
		if ima := prikaz.Peers[i].State.LastError; ima != treba {
			t.Errorf("računalo %d: %q, a treba %q", i, ima, treba)
		}
	}

	w := httptest.NewRecorder()
	if h.HandleStatus(w, r); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"node_id":"cop-proba"`) {
		t.Errorf("stanje: %d %q", w.Code, w.Body.String())
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	h.HandleStatus(w, r)
	if p := w.Body.String(); w.Code != http.StatusInternalServerError || !strings.HasPrefix(p, "Stanje razmjene se ne da pročitati. ") || strings.Contains(p, "sql") {
		t.Errorf("stanje bez baze: %d %q", w.Code, p)
	}
	dnevnik := dnevnikPrograma(t)
	w = httptest.NewRecorder()
	r.SetPathValue("node", "cop-vukovar")
	(&SettingsHandler{peers: ps}).HandleSyncNow(w, r)
	if w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != razmjenaZbogBaze {
		t.Errorf("razmjena s jednim računalom: %d %q", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.HandleSyncAll(w, r)
	if p := w.Body.String(); !strings.Contains(p, razmjenaZbogBaze) || strings.Contains(p, "sql: ") {
		t.Errorf("razmjena sa svima: %q", p)
	}
	if d := dnevnik.String(); strings.Count(d, "sql: database is closed") != 2 {
		t.Errorf("dnevnik: %q", d)
	}
}

// Sažimanje na disku, brisanje spomenika i izvoz kanala: tko smije, što treba odabrati i
// što se dobije
func TestOdrzavanjeBazeRadnje(t *testing.T) {
	ctx := context.Background()
	ps, rec, baza := cvorZaUvoz(t, "cop-proba")
	if err := ps.CreateNetwork(ctx, "Proba"); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.RecordIn(ctx, baza, "probni/16/2026", "probni", "p-1", map[string]string{"id": "p-1"}); err != nil {
		t.Fatal(err)
	}
	datoteka := filepath.Join(t.TempDir(), "velika.db")
	if err := os.WriteFile(datoteka, make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	radi, iskljuceno := true, false
	novi := func(brisanje bool, otvorena *sql.DB) *DBMaintHandler {
		return &DBMaintHandler{db: func() *sql.DB { return otvorena }, rec: rec, peers: ps, dbPath: func() string { return datoteka },
			opcije: func(context.Context) (models.Opcije, error) {
				return models.Opcije{BrisanjePovijestiVerzija: brisanje}, nil
			}}
	}
	h := novi(radi, baza)
	obican := kaoAdmin
	obican.perms = &models.UserPermissions{}
	for _, f := range []http.HandlerFunc{h.HandlePurgeTombstones, h.HandleVacuum, h.HandleExport, (&SyncHandler{peers: ps}).HandleSyncAll} {
		w := httptest.NewRecorder()
		f(w, zahtjevPostavki(http.MethodPost, "/administracija/baza", nil, obican))
		if w.Code != http.StatusForbidden {
			t.Errorf("bez prava: %d", w.Code)
		}
	}
	for _, x := range []struct {
		f             http.HandlerFunc
		upit          string
		vrsta, poruka string
	}{
		{novi(iskljuceno, baza).HandlePurgeTombstones, "", "error", "Brisanje povijesti verzija je isključeno"},
		{h.HandlePurgeTombstones, "", "success", "Obrisano: 0 spomenika obrisanih zapisa."},
		{novi(radi, nil).HandleVacuum, "", "error", "Baza nije dostupna"},
		{h.HandleVacuum, "", "success", "Baza je sažeta na disku: "},
		{h.HandleExport, "?kind=probni", "error", "Za izvoz odaberi bar područje ili godinu"},
		{h.HandleExport, "?kind=probni&area=99", "error", "Nema nijednog kanala"},
	} {
		w := httptest.NewRecorder()
		x.f(w, zahtjevPostavki(http.MethodPost, "/administracija/baza"+x.upit, nil, kaoAdmin))
		if _, upit := preusmjerenje(t, w); !strings.HasPrefix(upit.Get(x.vrsta), x.poruka) {
			t.Errorf("%v, a treba %q", upit, x.poruka)
		}
	}
	for oblik, pocetak := range map[string]string{"": "PK", "&oblik=db": "SQLite format 3"} {
		w := httptest.NewRecorder()
		h.HandleExport(w, zahtjevPostavki(http.MethodGet, "/administracija/baza/izvoz?kind=probni&area=16&year=2026"+oblik, nil, kaoAdmin))
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), pocetak) || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
			t.Errorf("izvoz %q: %d, zaglavlje %v, početak %q", oblik, w.Code, w.Header(), w.Body.String()[:min(20, w.Body.Len())])
		}
	}
}
