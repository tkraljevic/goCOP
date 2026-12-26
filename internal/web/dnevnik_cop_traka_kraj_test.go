package web

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

func TestDnevnikCOPTrakaDezurstvaUzUpisanKraj(t *testing.T) {
	poc := time.Date(2026, 12, 30, 0, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2026, 12, 31, 0, 0, 0, 0, models.Zagreb)
	dezOd := time.Date(2026, 12, 31, 20, 0, 0, 0, models.Zagreb)
	ovjerenAt := time.Date(2027, 1, 1, 9, 0, 0, 0, models.Zagreb)
	dezurniID := uuid.New()
	drugiID := uuid.New()

	napravi := func(j *models.Journal, u *models.User, uprava bool) string {
		t.Helper()
		return iscrtaj(t, "dnevnik_cop.html", JournalPageData{
			CurrentUser:  u,
			Permissions:  &models.UserPermissions{IsGlobalAdmin: uprava, User: *u},
			Journal:      j,
			KarticaCOP:   "zapisi",
			UpravaCentra: uprava,
			MozeSebe:     true,
			Today:        "2027-01-01",
		})
	}

	// Zaključen dnevnik (EndedAt upisan), netko još dežura: traka i „Predajem dežurstvo” stoje, „Preuzimam dežurstvo” se ne nudi
	jZaklj := &models.Journal{
		ID: "cop-1", Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a, 2026.", Year: 2026,
		StartedAt: &poc, EndedAt: &kraj,
		DezurniID: dezurniID.String(), DezurniIme: "Ana Anić", DezurniOd: &dezOd,
	}
	htmlDrugi := napravi(jZaklj, &models.User{ID: drugiID, FullName: "Ivo Ivić"}, true)
	for _, want := range []string{`class="cop-traka-dnevnika"`, "Ana Anić", "Predajem dežurstvo"} {
		if !strings.Contains(htmlDrugi, want) {
			t.Errorf("zaključen s aktivnim dežurstvom nema %q", want)
		}
	}
	if strings.Contains(htmlDrugi, "Preuzimam dežurstvo") {
		t.Error("zaključen dnevnik ne smije nuditi „Preuzimam dežurstvo”")
	}

	// Zaključen dnevnik, nitko ne dežura: traka dežurstva ne stoji
	jPrazan := &models.Journal{
		ID: "cop-2", Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a, 2026.", Year: 2026,
		StartedAt: &poc, EndedAt: &kraj,
	}
	htmlPrazan := napravi(jPrazan, &models.User{ID: drugiID, FullName: "Ivo Ivić"}, true)
	if strings.Contains(htmlPrazan, `class="cop-traka-dnevnika"`) || strings.Contains(htmlPrazan, "Preuzimam dežurstvo") {
		t.Error("zaključen dnevnik bez dežurnog ne smije imati traku dežurstva")
	}

	// Ovjeren dnevnik ostaje zatvoren (nema trake ni kad bi polje dežurnog bilo popunjeno)
	jOvjeren := &models.Journal{
		ID: "cop-3", Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a, 2026.", Year: 2026,
		StartedAt: &poc, EndedAt: &kraj, ZakljucenoAt: &ovjerenAt, Zakljucio: "Ana Anić",
		DezurniID: dezurniID.String(), DezurniIme: "Ana Anić", DezurniOd: &dezOd,
	}
	htmlOvj := napravi(jOvjeren, &models.User{ID: dezurniID, FullName: "Ana Anić"}, true)
	if strings.Contains(htmlOvj, `class="cop-traka-dnevnika"`) || strings.Contains(htmlOvj, "Predajem dežurstvo") {
		t.Error("ovjeren dnevnik mora ostati zatvoren bez trake dežurstva")
	}
}
