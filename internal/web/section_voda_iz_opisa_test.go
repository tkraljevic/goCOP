package web

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Kad osoba koja ne smije dodavati nove vode spremi dionicu s nepoznatom vodom
// u opisu poddionice, dionica se spremi bez te vode uz poruku zašto nije dodana;
// kad istu vodu spremi globalni administrator, voda uđe u registar, a nakon
// toga je opis veže i za druge.
func TestVodaIzOpisaPoddioniceWeb(t *testing.T) {
	if got := porukaPreskocenihVoda("Spremljeno.", nil); got != "Spremljeno." {
		t.Errorf("bez preskočenih: %q", got)
	}
	if got := porukaPreskocenihVoda("Spremljeno.", []string{"potok Probnica"}); got != "Spremljeno. Voda potok Probnica nije u registru i nije dodana, jer nove vode upisuje globalni administrator." {
		t.Errorf("jedna preskočena: %q", got)
	}
	if got := porukaPreskocenihVoda("Spremljeno.", []string{"potok Probnica", "kanal Sjeverni"}); got != "Spremljeno. Vode potok Probnica, kanal Sjeverni nisu u registru i nisu dodane, jer nove vode upisuje globalni administrator." {
		t.Errorf("dvije preskočene: %q", got)
	}

	o := novaOkolinaDionica(t)
	iva := models.User{ID: uuid.New(), FullName: "Iva Ivić"}
	ivaOvl := &models.UserPermissions{
		User:             iva,
		AllowedAreas:     map[int]bool{3: true},
		RegistarPodrucja: map[int]bool{3: true},
	}
	posalji := func(h http.HandlerFunc, p *models.UserPermissions, f url.Values) string {
		t.Helper()
		w := o.zovi(h, p, obicniObrazac("/sections/create", f.Encode()), nil)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("odgovor %d %s", w.Code, w.Body.String())
		}
		return mustUnescape(w.Header().Get("Location"))
	}

	nova := url.Values{
		"code":       {"E.3.10"},
		"area_id":    {"3"},
		"sector_id":  {"E"},
		"parts_json": {`[{"description":"potok Probnica, lijeva obala"}]`},
	}
	zelimJednu := "/sections/E.3.10?success=Dionica E.3.10 je upisana. Voda potok Probnica nije u registru i nije dodana, jer nove vode upisuje globalni administrator."
	if loc := posalji(o.h.HandleCreateSection, ivaOvl, nova); loc != zelimJednu {
		t.Fatalf("nova dionica bez prava na vodu: %q, želim %q", loc, zelimJednu)
	}
	sec, err := o.h.sectionService.GetSectionWithDetails("E.3.10")
	if err != nil || sec == nil || len(sec.Parts) != 1 || sec.Parts[0].WatercourseCode != "" {
		t.Fatalf("spremljena dionica: %+v %v", sec, err)
	}
	if w, err := o.h.watercourseService.GetWatercourse(context.Background(), "potok-probnica"); err != nil || w != nil {
		t.Fatalf("voda je upisana bez prava: %+v %v", w, err)
	}

	niz := url.Values{
		"code":       {"E.3.11"},
		"area_id":    {"3"},
		"sector_id":  {"E"},
		"dalje":      {"1"},
		"parts_json": {`[{"description":"potok Probnica, lijeva obala"},{"description":"kanal Sjeverni, desna obala"}]`},
	}
	zelimDvije := "/sections/new?area=3&success=Dionica E.3.11 je upisana. Na redu je sljedeća. Vode potok Probnica, kanal Sjeverni nisu u registru i nisu dodane, jer nove vode upisuje globalni administrator."
	if loc := posalji(o.h.HandleCreateSection, ivaOvl, niz); loc != zelimDvije {
		t.Fatalf("upis u nizu s dvije preskočene vode: %q, želim %q", loc, zelimDvije)
	}

	izmjena := url.Values{
		"code":       {"E.3.10"},
		"area_id":    {"3"},
		"sector_id":  {"E"},
		"parts_json": {`[{"description":"potok Probnica, desna obala"}]`},
	}
	zelimIzmjenu := "/sections/E.3.10?success=Izmjene su spremljene. Voda potok Probnica nije u registru i nije dodana, jer nove vode upisuje globalni administrator."
	if loc := posalji(o.h.HandleUpdateSection, ivaOvl, izmjena); loc != zelimIzmjenu {
		t.Fatalf("izmjena bez prava na vodu: %q, želim %q", loc, zelimIzmjenu)
	}

	// globalni administrator upisuje novu vodu iz opisa bez napomene o preskakanju
	adminNova := url.Values{
		"code":       {"E.3.12"},
		"area_id":    {"3"},
		"sector_id":  {"E"},
		"parts_json": {`[{"description":"potok Probnica, lijeva obala"}]`},
	}
	if loc := posalji(o.h.HandleCreateSection, o.peroOvl, adminNova); loc != "/sections/E.3.12?success=Dionica E.3.12 je upisana." {
		t.Fatalf("globalni administrator: %q", loc)
	}
	if w, err := o.h.watercourseService.GetWatercourse(context.Background(), "potok-probnica"); err != nil || w == nil {
		t.Fatalf("voda nije upisana za globalnog administratora: %+v %v", w, err)
	}

	// kad voda već postoji u registru, izmjena ne-administratora veže je bez napomene
	if loc := posalji(o.h.HandleUpdateSection, ivaOvl, izmjena); loc != "/sections/E.3.10?success=Izmjene su spremljene." {
		t.Fatalf("izmjena kad voda već postoji: %q", loc)
	}
	sec, err = o.h.sectionService.GetSectionWithDetails("E.3.10")
	if err != nil || sec == nil || sec.Parts[0].WatercourseCode != "potok-probnica" {
		t.Fatalf("postojeća voda nije vezana: %+v %v", sec, err)
	}
}
