package web

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
	webassets "gocop/web"
)

// Svaka stranica i obrazac zapisa kojem se dio ne da pročitati to kaže,
// umjesto da izgleda prazno
func TestStraniceKazuNecitljivDio(t *testing.T) {
	for _, stranica := range []string{"station_detail", "station_form", "station_history", "station_history_form", "section_detail", "section_form",
		"watercourse_detail", "watercourse_form", "akt", "vodocuvar_list", "prijava", "prijava_form"} {
		b, err := fs.ReadFile(webassets.Files, "templates/"+stranica+".html")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `.Necitljivo}}<div class="alert alert-danger">{{.Objasnjenje "ov`) {
			t.Errorf("%s ne kaže da se dio zapisa ne da pročitati", stranica)
		}
	}
	html := iscrtaj(t, "station_history.html", StationPageData{CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Station: models.Station{ID: uuid.New(), Name: "Primjerovo", Necitljivo: models.Necitljivo{"povijest kote nule"}}, HistorijatPrazan: true})
	if !strings.Contains(html, "Dio ove letve ne da se pročitati, pa ga ovdje ne vidiš: povijest kote nule.") || strings.Contains(html, "još nema zabilježene povijesti") {
		t.Error("historijat s nečitljivim dijelom izgleda prazno")
	}
}
