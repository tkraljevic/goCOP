package web

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

func TestDnevnikNoviListNudiZadnjiDanZavrsenog(t *testing.T) {
	poc := time.Date(2026, 1, 1, 0, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2026, 12, 31, 0, 0, 0, 0, models.Zagreb)
	osnova := func(j *models.Journal) JournalPageData {
		return JournalPageData{
			CurrentUser: &models.User{FullName: "Ivo Ivić"},
			Permissions: &models.UserPermissions{IsGlobalAdmin: true},
			Journal:     j,
			Area:        &models.Area{ID: 1, Name: "Mali sliv Primjerica"},
			CanWrite:    true,
			Today:       "2027-01-02",
		}
	}

	// Završen dnevnik nudi svoj zadnji dan (31. 12. 2026.) i ograničava raspon
	html := iscrtaj(t, "dnevnik.html", osnova(&models.Journal{
		ID: "j-zavrsen", Kind: models.JournalKindMaintenanceA02, Title: "A.02 2026.", Year: 2026,
		AreaID: 1, StartedAt: &poc, EndedAt: &kraj,
	}))
	for _, want := range []string{`value="2026-12-31"`, `min="2026-01-01"`, `max="2026-12-31"`} {
		if !strings.Contains(html, want) {
			t.Errorf("završen dnevnik nema %q", want)
		}
	}
	if strings.Contains(html, `value="2027-01-02"`) {
		t.Error("završen dnevnik ne smije nuditi današnji dan")
	}

	// Dnevnik bez početka i završetka nudi današnji dan kao dosad
	htmlOtv := iscrtaj(t, "dnevnik.html", osnova(&models.Journal{
		ID: "j-otvoren", Kind: models.JournalKindMaintenanceA02, Title: "A.02 2027.", Year: 2027, AreaID: 1,
	}))
	if !strings.Contains(htmlOtv, `value="2027-01-02"`) {
		t.Error("otvoren dnevnik bez završetka mora nuditi današnji dan")
	}
	if strings.Contains(htmlOtv, ` min="`) || strings.Contains(htmlOtv, ` max="`) {
		t.Error("dnevnik bez početka i završetka ne smije imati min/max")
	}

	// Prijepis radi kao dosad (nudi današnji dan, bez min/max)
	htmlPrijepis := iscrtaj(t, "dnevnik.html", osnova(&models.Journal{
		ID: "j-prijepis", Kind: models.JournalKindMaintenanceA02, Title: "A.02 prijepis", Year: 2026,
		AreaID: 1, StartedAt: &poc, EndedAt: &kraj, Reconstruction: true,
	}))
	if !strings.Contains(htmlPrijepis, `value="2027-01-02"`) || strings.Contains(htmlPrijepis, ` min="`) || strings.Contains(htmlPrijepis, ` max="`) {
		t.Error("prijepis mora raditi kao dosad bez ograničenja datuma u obrascu")
	}
}
