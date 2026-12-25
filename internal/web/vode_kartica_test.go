package web

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Kartica vodotoka po crtežu 17e, 6b: povratak na Vodotoke, službeni naziv kao
// naslov, Podaci, Napomena s „Uredi” samo za administratora, a dionice i letve
// kao retci s poveznicom ravno na karticu (ne na pretragu).
func TestKarticaVodotokaPoCrtezu(t *testing.T) {
	popovac := models.Station{ID: uuid.MustParse("9f1c0b2e-0000-7000-8000-000000000051"), Name: "Popovac", Stationing: "pkm 17,62", NeedsReview: true}
	prag := 120
	gornja := models.Station{ID: uuid.MustParse("9f1c0b2e-0000-7000-8000-000000000053"), Name: "Proba Gornja", NeedsReview: true, ReviewNote: "kota nule nije potvrđena", Prep: models.Threshold{Cm: &prag}}
	batina := models.Station{ID: uuid.MustParse("9f1c0b2e-0000-7000-8000-000000000052"), Name: "Batina", Watercourse: "Dunav"}
	d := WatercoursePageData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true}, CanEdit: true,
		Water: models.Watercourse{Code: "potok-proba", Name: "Proba", OfficialName: "potok Proba", Kind: "potok",
			FlowsInto: "Dunav", Notes: "Tok iz OpenStreetMapa."},
		Sections: []models.Section{{Code: "B.16.2", SectorName: "Sektor B", WatercourseCode: "potok-proba", Parts: []models.SectionPart{
			{Seq: 1, WatercourseCode: "potok-proba", StationingKind: "kkm", KmFrom: km(0), KmTo: km(18.142)},
			{Seq: 2, WatercourseCode: "potok-proba", StationingKind: "kkm", KmFrom: km(18.142), KmTo: km(40.976)}}}},
		Stations:     []models.Station{popovac, gornja},
		DodatneLetve: []models.Station{batina},
	}
	html := iscrtaj(t, "watercourse_detail.html", d)
	for _, want := range []string{
		`class="povratna-poveznica">← Vodotoci`, `data-naziv-stranice>potok Proba</h1>`, "potok · ", "· → Dunav</p>", "Sektor B · kkm 0&#43;000 – 40&#43;976</span>",
		`Popovac <span class="oznaka-stanja" title="">bez pragova</span>`, `Proba Gornja <span class="oznaka-stanja" title="kota nule nije potvrđena">za provjeru</span>`,
		"<h2>Podaci</h2>", "<h2>Napomena</h2>", `href="/watercourses/potok-proba/edit"`,
		`href="/sections/B.16.2"`, `href="/stations/` + popovac.ID.String() + `"`, `href="/stations/` + batina.ID.String() + `"`,
		"na drugoj vodi: Dunav", "dodatna letva vodotoka", "/karta#uredi=vodotok:potok-proba",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("kartica vodotoka nema %q", want)
		}
	}
	if strings.Contains(html, "/sections?q=") || strings.Contains(html, "/stations?q=") {
		t.Error("dionica ili letva vodi na pretragu umjesto na karticu")
	}
	d.Permissions, d.CanEdit, d.Water.Notes = &models.UserPermissions{}, false, ""
	if html = iscrtaj(t, "watercourse_detail.html", d); strings.Contains(html, "/edit") || strings.Contains(html, "<h2>Napomena</h2>") {
		t.Error("bez prava kartica nudi uređivanje ili praznu napomenu")
	}
}

// Strana letva bez stacionaže ne počinje razdjelnikom: „Mađarska”, a ne „ · Mađarska”.
func TestLetvaVodotokaBezStacionaze(t *testing.T) {
	strana := models.Station{ID: uuid.New(), Name: "Villány (HU)"}
	html := iscrtaj(t, "watercourse_detail.html", WatercoursePageData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{},
		Water: models.Watercourse{Code: "potok-proba", Name: "Proba"}, Stations: []models.Station{strana},
	})
	if !strana.JeInozemna() || !strings.Contains(html, `<span class="redak-sporedno">Mađarska</span>`) {
		t.Errorf("redak strane letve ne glasi samo „Mađarska”")
	}
}

func TestKarticaVodeBezOpisaIVeza(t *testing.T) {
	osnova := func() WatercoursePageData {
		return WatercoursePageData{
			CurrentUser: &models.User{FullName: "P"},
			Permissions: &models.UserPermissions{},
			Water:       models.Watercourse{Code: "potok-novi", Name: "Novi potok", OfficialName: "potok Novi potok"},
		}
	}

	// Ručno upisana voda bez opisa, bez dionica i bez letava
	prazna := iscrtaj(t, "watercourse_detail.html", osnova())
	if !strings.Contains(prazna, "Za ovu vodu nema opisnih podataka.") {
		t.Errorf("voda bez opisa i veza nema očekivanu rečenicu")
	}
	if strings.Contains(prazna, "veže dionica ili letva") {
		t.Errorf("voda bez dionica i letava ne smije tvrditi da je na nju vezana dionica ili letva")
	}

	// Voda bez opisa s vezanom dionicom
	sDionicom := osnova()
	sDionicom.Sections = []models.Section{{Code: "P.1.1"}}
	htmlDionica := iscrtaj(t, "watercourse_detail.html", sDionicom)
	if !strings.Contains(htmlDionica, "Za ovu vodu nema opisnih podataka; zapis postoji zato što se na nju veže dionica ili letva.") {
		t.Errorf("voda s dionicom mora zadržati punu rečenicu")
	}

	// Voda bez opisa s vezanom letvom
	sLetvom := osnova()
	sLetvom.Stations = []models.Station{{ID: uuid.New(), Name: "Probna letva"}}
	htmlLetva := iscrtaj(t, "watercourse_detail.html", sLetvom)
	if !strings.Contains(htmlLetva, "Za ovu vodu nema opisnih podataka; zapis postoji zato što se na nju veže dionica ili letva.") {
		t.Errorf("voda s letvom mora zadržati punu rečenicu")
	}
}
