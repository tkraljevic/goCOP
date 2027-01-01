package web

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"

	"github.com/google/uuid"
)

// Kad se očitanja letve ne daju prebrojiti, kartica ne nudi obrazac za
// brisanje nego onesposobljen gumb i uputu za ponovni pokušaj.
func TestBrisanjeLetveNepoznatBrojOcitanja(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Srednja Kula", Code: "srednja-kula"}
	html := iscrtaj(t, "station_detail.html", StationPageData{
		CurrentUser:          &models.User{FullName: "Pero Perić"},
		Permissions:          &models.UserPermissions{IsGlobalAdmin: true},
		Station:              st,
		PragoviKote:          pragoviUKotama(st),
		CanEdit:              true,
		BrojOcitanjaNepoznat: true,
	})
	if strings.Contains(html, "data-brisanje-letve") || strings.Contains(html, `action="/api/stations/delete"`) {
		t.Error("brisanje se nudi iako broj očitanja nije poznat")
	}
	if !strings.Contains(html, "disabled") {
		t.Error("gumb Obriši nije onesposobljen kad broj očitanja nije poznat")
	}
	if !strings.Contains(html, "Očitanja letve trenutačno se ne daju prebrojiti") {
		t.Error("nedostaje poruka da se očitanja letve trenutačno ne daju prebrojiti")
	}
}

// Na poslužitelju se letva ne briše kad se očitanja ne daju prebrojiti, a
// ucitajBrojOcitanja točno postavlja broj ili BrojOcitanjaNepoznat.
func TestHandleDeleteStationNepoznatBrojOcitanja(t *testing.T) {
	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "letva_bris.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	rec := ledger.New(database, "test")
	repo := repository.NewStationRepository(database, rec)
	secSvc := service.NewSectionService(repository.NewSectionRepository(database, rec), service.NewSSEBroker())
	stSvc := service.NewStationService(repo, secSvc, service.NewSSEBroker())
	h := &StationsHandler{stationService: stSvc}

	ctx := context.Background()
	admin := &models.User{ID: uuid.New(), Username: "admin", FullName: "Pero Perić", IsGlobalAdmin: true}
	perms := &models.UserPermissions{User: *admin, IsGlobalAdmin: true}
	st := &models.Station{Name: "Srednja Kula"}
	if err := stSvc.CreateStation(ctx, perms, st, ""); err != nil {
		t.Fatal(err)
	}

	// Dok baza radi, ucitajBrojOcitanja vraća 0 i BrojOcitanjaNepoznat=false.
	var okData StationPageData
	h.ucitajBrojOcitanja(ctx, &okData, st.ID)
	if okData.BrojOcitanjaNepoznat || okData.BrojOcitanja != 0 {
		t.Fatalf("čitanje broja očitanja: %+v", okData)
	}

	// Kad tablica očitanja nije dostupna, kartica označava nepoznat broj,
	// a ni HTML ni JSON brisanje ne brišu letvu.
	if _, err := database.Exec(`ALTER TABLE readings RENAME TO readings_negdje`); err != nil {
		t.Fatal(err)
	}
	var kvarData StationPageData
	h.ucitajBrojOcitanja(ctx, &kvarData, st.ID)
	if !kvarData.BrojOcitanjaNepoznat {
		t.Error("očekivano BrojOcitanjaNepoznat=true kad se readings ne da čitati")
	}

	// HTML obrazac -> preusmjeravanje natrag na karticu s porukom
	form := url.Values{"station_id": {st.ID.String()}}
	rHTML := httptest.NewRequest(http.MethodPost, "/api/stations/delete", strings.NewReader(form.Encode()))
	rHTML.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rHTML.Header.Set("Accept", "text/html")
	rHTML = rHTML.WithContext(context.WithValue(context.WithValue(rHTML.Context(), contextKeyUser, admin), contextKeyPerms, perms))
	wHTML := httptest.NewRecorder()
	h.HandleDeleteStationAPI(wHTML, rHTML)
	if wHTML.Code != http.StatusSeeOther {
		t.Fatalf("HTML brisanje: status=%d, očekivano 303", wHTML.Code)
	}
	loc, err := url.QueryUnescape(wHTML.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loc, "/stations/"+st.ID.String()) || !strings.Contains(loc, "Pokušaj ponovno") {
		t.Errorf("neočekivano preusmjeravanje: %q", loc)
	}

	// JSON API -> 500 bez brisanja letve
	rJSON := httptest.NewRequest(http.MethodPost, "/api/stations/delete", strings.NewReader(`{"station_id":"`+st.ID.String()+`"}`))
	rJSON.Header.Set("Content-Type", "application/json")
	rJSON = rJSON.WithContext(context.WithValue(context.WithValue(rJSON.Context(), contextKeyUser, admin), contextKeyPerms, perms))
	wJSON := httptest.NewRecorder()
	h.HandleDeleteStationAPI(wJSON, rJSON)
	if wJSON.Code != http.StatusInternalServerError {
		t.Fatalf("JSON brisanje: status=%d, očekivano 500", wJSON.Code)
	}
	if strings.Contains(wJSON.Body.String(), "readings") || !strings.Contains(wJSON.Body.String(), "Pokušaj ponovno") {
		t.Errorf("JSON poruka: %q", wJSON.Body.String())
	}

	if ostala, err := repo.GetStationByID(ctx, st.ID); err != nil || ostala == nil {
		t.Errorf("letva je nestala iz registra: %+v %v", ostala, err)
	}
}

// Skripta data-brisanje-letve u app.js odbija slanje kad broj očitanja
// nedostaje ili nije nenegativan cijeli broj, a dopušta za 0, 1 i 40.
func TestSkriptaBrisanjeLetveProvjeravaBrojOcitanja(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta se ne izvodi")
	}
	uzbroj, err := fs.ReadFile(webassets.Files, "static/js/uzbroj.js")
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.ReadFile(webassets.Files, "static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	brStart := strings.Index(js, "// Brisanje letve.")
	if brStart < 0 {
		t.Fatal("nije pronađen blok data-brisanje-letve u app.js")
	}
	brRelEnd := strings.Index(js[brStart:], "\n})();\n")
	if brRelEnd < 0 {
		t.Fatal("nije pronađen kraj bloka data-brisanje-letve u app.js")
	}
	brEnd := brStart + brRelEnd + 6
	proba := `
const greske = [];
const jednako = (sto, je, zeli) => {
  if (JSON.stringify(je) !== JSON.stringify(zeli)) greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli));
};
let slusac = null;
const document = { addEventListener: (v, fn) => { if (v === 'submit') slusac = fn; } };
let potvrda = "", upozorenje = "";
const window = {
  confirm: (t) => { potvrda = t; return true; },
  prompt: () => "Srednja Kula",
  alert: (t) => { upozorenje = t; },
};
` + string(uzbroj) + "\n" + js[brStart:brEnd] + `
function posalji(ocitanja, necitljivo) {
  potvrda = ""; upozorenje = "";
  let spreceno = false;
  const attr = { 'data-brisanje-letve': '', 'data-naziv': 'Srednja Kula', 'data-dionice': '2' };
  if (ocitanja !== null) attr['data-ocitanja'] = ocitanja;
  if (necitljivo) attr['data-necitljivo'] = '1';
  const f = {
    hasAttribute: (k) => k in attr,
    getAttribute: (k) => (k in attr ? attr[k] : null),
  };
  slusac({ target: f, preventDefault: () => { spreceno = true; } });
  return { spreceno, potvrda, upozorenje };
}
for (const lose of [null, "", "  ", "-1", "abc", "40abc"]) {
  const r = posalji(lose);
  jednako("loš broj " + JSON.stringify(lose), [r.spreceno, r.potvrda, /prebrojiti/.test(r.upozorenje)], [true, "", true]);
}
const r0 = posalji("0");
jednako("0 očitanja", [r0.spreceno, /NEĆE se obrisati/.test(r0.potvrda), /neće ostati ni u povijesti izmjena/.test(r0.potvrda), r0.upozorenje], [false, false, false, ""]);
const r1 = posalji("1");
jednako("1 očitanje", [r1.spreceno, /1 očitanje upisano/.test(r1.potvrda), r1.upozorenje], [false, true, ""]);
const r40 = posalji("40");
jednako("40 očitanja", [r40.spreceno, /40 očitanja upisanih/.test(r40.potvrda), r40.upozorenje], [false, true, ""]);
const rOst = posalji("0", true);
jednako("nečitljiva letva", [rOst.spreceno, /Dio koji se ne da pročitati neće ostati ni u povijesti izmjena\./.test(rOst.potvrda), rOst.upozorenje], [false, true, ""]);
console.log(greske.length ? greske.join("\n") : "sve u redu");
`
	put := filepath.Join(t.TempDir(), "brisanje_proba.js")
	if err := os.WriteFile(put, []byte(proba), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, put).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	if s := strings.TrimSpace(string(izlaz)); s != "sve u redu" {
		t.Error(s)
	}
}
