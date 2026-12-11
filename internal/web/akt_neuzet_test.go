package web

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Akt koji stanje obrane nije uzelo u obzir vidi se: na stranici dionice kao
// upozorenje uz stanje obrane, a na stranici akta kao traka s razlogom po
// dionici. Akti i osobe su izmišljeni.
func TestUpozorenjeZaAktKojiNijeUzet(t *testing.T) {
	vrijedi := time.Date(2026, 11, 3, 12, 59, 0, 0, models.Zagreb)
	a := models.Akt{ID: "ps-1", Sektor: "B", AreaID: 16, Radnja: models.AktUspostava, Stupanj: models.PhaseRegular, Status: models.AktOvjeren,
		Broj: 14, Godina: 2026, Vrijedi: vrijedi, Dionice: []models.AktDionica{{Code: "B.16.1"}}}
	razlog := "traje izvanredna obrana; niži stadij proglašava se kad viši završi"

	d := SectionPageData{
		CurrentUser:  &models.User{FullName: "Ana Anić"},
		Permissions:  &models.UserPermissions{IsGlobalAdmin: true},
		Section:      models.Section{Code: "B.16.1", SectorID: "B"},
		StanjeObrane: models.StanjeObrane{IzAkata: true, Neuzeti: []models.NeuzetiAkt{{Akt: a, Razlog: razlog}}},
	}
	html := iscrtaj(t, "section_detail.html", d)
	if !strings.Contains(html, "Akt <a href=\"/akti/ps-1\">"+a.Oznaka()+"</a> (redovna obrana) nije uzet u obzir: "+razlog+".") || !strings.Contains(html, `href="/akti/ps-1"`) {
		t.Errorf("stranica dionice ne upozorava na akt koji nije uzet:\n%s", html)
	}

	str := iscrtaj(t, "akt.html", AktiPageData{CurrentUser: &models.User{FullName: "Ana Anić"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Akt: &a, NijeUzet: []models.GreskaSlijeda{{AktID: a.ID, Dionica: "B.16.1", Razlog: razlog}}})
	if !strings.Contains(str, `id="nije-uzet"`) || !strings.Contains(str, "Akt "+a.Oznaka()+" (redovna obrana) nije uzet u obzir</strong> na dionici B.16.1: "+razlog+".") {
		t.Errorf("stranica akta nema traku o aktu koji nije uzet")
	}
	if str := iscrtaj(t, "akt.html", AktiPageData{CurrentUser: &models.User{FullName: "Ana Anić"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true}, Akt: &a}); strings.Contains(str, `id="nije-uzet"`) {
		t.Error("traka stoji i uz akt koji je uzet")
	}
}
