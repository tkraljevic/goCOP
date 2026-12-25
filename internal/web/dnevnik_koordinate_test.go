package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Naslovnica dnevnika s krivom koordinatom se ne sprema: poruka kaže koje
// polje ne valja, a stara koordinata ostaje. Prazno polje znači da koordinate
// nema, a zarez je decimalni znak. Obrazac pamti upisano i provjerava broj i
// u pregledniku. Podaci su izmišljeni.
func TestNaslovnicaDnevnikaSKrivomKoordinatomSeNeSprema(t *testing.T) {
	p := novaUslugeProba(t)
	p.mux.HandleFunc("POST /dnevnici/{id}", p.h.HandleSaveJournal)
	prvo := 1
	ovlastenik := p.osoba(t, "oovlastenik", "Olga Ovlaštenica", "", models.Duty{Title: "Ovlaštenik A2", Role: models.RoleContractOfficerA2, ScopeType: models.ScopeArea, AreaID: &prvo})
	lat, lon := 45.55, 18.69
	j := &models.Journal{AreaID: prvo, Kind: models.JournalKindMaintenanceA02, Title: "A.02", Year: 2026,
		Contractor: "Primjer d.o.o.", Latitude: &lat, Longitude: &lon}
	if err := p.journalRepo.SaveJournal(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	posalji := func(lat, lon string) string {
		t.Helper()
		forma := url.Values{"kind": {j.Kind}, "title": {j.Title}, "contractor": {j.Contractor}, "year": {"2026"},
			"latitude": {lat}, "longitude": {lon}}
		cijeli, err := p.users.GetUserByID(ovlastenik.ID)
		if err != nil || cijeli == nil {
			t.Fatalf("%s: %v", ovlastenik.FullName, err)
		}
		r := httptest.NewRequest(http.MethodPost, "/dnevnici/"+j.ID, strings.NewReader(forma.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetPathValue("id", j.ID)
		w := httptest.NewRecorder()
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, cijeli), contextKeyPerms, models.NewUserPermissions(*cijeli))
		p.h.HandleSaveJournal(w, r.WithContext(c))
		if w.Code != http.StatusSeeOther {
			t.Fatalf("odgovor %d: %s", w.Code, w.Body.String())
		}
		return mustUnescape(w.Header().Get("Location"))
	}
	uredi := "/dnevnici/" + j.ID + "/edit?error="
	for _, s := range []struct{ lat, lon, zeli string }{
		{"45,55 N", "18,69", uredi + "Naslovnica dnevnika nije spremljena: u polju „Zemljopisna širina” piše „45,55 N”, a to nije broj. Ispravi to polje i spremi ponovno."},
		{"45,55", "18,69 E", uredi + "Naslovnica dnevnika nije spremljena: u polju „Zemljopisna dužina” piše „18,69 E”, a to nije broj. Ispravi to polje i spremi ponovno."},
	} {
		if got := posalji(s.lat, s.lon); got != s.zeli {
			t.Errorf("%s / %s:\n%s\nželim:\n%s", s.lat, s.lon, got, s.zeli)
		}
		cur, err := p.journalRepo.GetJournal(context.Background(), j.ID)
		if err != nil || cur == nil || cur.Latitude == nil || *cur.Latitude != lat || cur.Longitude == nil || *cur.Longitude != lon {
			t.Fatalf("%s / %s: stara koordinata je promijenjena: %+v", s.lat, s.lon, cur)
		}
	}
	if got := posalji("45,555", "18,695"); !strings.Contains(got, "?success=") {
		t.Fatalf("koordinate sa zarezom: %s", got)
	}
	if cur, err := p.journalRepo.GetJournal(context.Background(), j.ID); err != nil || cur.Latitude == nil || *cur.Latitude != 45.555 || cur.Longitude == nil || *cur.Longitude != 18.695 {
		t.Fatalf("koordinate sa zarezom nisu spremljene: %+v", cur)
	}
	if got := posalji("", ""); !strings.Contains(got, "?success=") {
		t.Fatalf("prazne koordinate: %s", got)
	}
	if cur, err := p.journalRepo.GetJournal(context.Background(), j.ID); err != nil || cur.Latitude != nil || cur.Longitude != nil {
		t.Fatalf("prazno polje nije izbrisalo koordinate: %+v", cur)
	}
	novi := url.Values{"area": {"1"}, "kind": {models.JournalKindMaintenanceA02}, "title": {"Novi"}, "year": {"2026"}, "latitude": {"45,55 N"}}
	cijeli, err := p.users.GetUserByID(ovlastenik.ID)
	if err != nil || cijeli == nil {
		t.Fatalf("%s: %v", ovlastenik.FullName, err)
	}
	r := httptest.NewRequest(http.MethodPost, "/dnevnici", strings.NewReader(novi.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, cijeli), contextKeyPerms, models.NewUserPermissions(*cijeli))
	p.h.HandleSaveJournal(w, r.WithContext(c))
	if loc := mustUnescape(w.Header().Get("Location")); !strings.HasPrefix(loc, "/dnevnici/new?area=1&error=Naslovnica dnevnika nije spremljena: u polju „Zemljopisna širina”") {
		t.Errorf("novi dnevnik s krivom koordinatom: %d %s", w.Code, loc)
	}
	obrazac := dioDatoteke(t, "../../web/templates/dnevnik_form.html", "<form", "<input type=\"hidden\" name=\"area\"")
	if !strings.Contains(obrazac, "data-zadrzi-upisano") || strings.Count(dioDatoteke(t, "../../web/templates/dnevnik_form.html", "<form", "</form>"), `data-broj="koordinata"`) != 2 {
		t.Errorf("obrazac ne pamti upisano ili koordinate nemaju provjeru broja u pregledniku")
	}
}
