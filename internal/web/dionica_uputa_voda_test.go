package web

import (
	"strings"
	"testing"

	"gocop/internal/models"
)

// Uputa uz vodu u obrascu dionice ne smije upućivati na osvježavanje obrasca,
// jer bi se izgubili nespremljeni dijelovi. Poveznica na registar voda stoji
// samo onome tko vidi registri.
func TestDionicaUputaZaVoduBezOsvjezavanja(t *testing.T) {
	const uputa = `Nema je u popisu? Najprije je dodaj u registar voda, pa onda uređuj dionicu. Ako ponovno učitaš ovu stranicu, nestaje sve što nije spremljeno.`
	osnovno := SectionPageData{
		CurrentUser: &models.User{FullName: "Provjera"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
	}
	sa := osnovno
	sa.ViewAsBanner = ViewAsBanner{Modules: models.Visibility{models.ModuleRegisters: true}}
	html := iscrtaj(t, "section_form.html", sa)
	if !strings.Contains(html, `Nema je u popisu? Najprije je dodaj `) || !strings.Contains(html, `, pa onda uređuj dionicu. Ako ponovno učitaš ovu stranicu, nestaje sve što nije spremljeno.`) {
		t.Errorf("uputa nema novi tekst: %q", uputa)
	}
	if !strings.Contains(html, `<a href="/watercourses/new" target="_blank">u registar voda</a>`) {
		t.Error("nema poveznice na registar voda kad ga korisnik vidi")
	}
	if strings.Contains(html, "osvježi obrazac") {
		t.Error("uputa još upućuje na osvježavanje obrasca")
	}
	bez := osnovno
	bez.ViewAsBanner = ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true}}
	html = iscrtaj(t, "section_form.html", bez)
	if strings.Contains(html, "/watercourses/new") {
		t.Error("poveznica na registar voda vidljiva je i onome tko registre ne vidi")
	}
	if !strings.Contains(html, uputa) {
		t.Error("bez poveznice uputa mora ostati ista")
	}
}
