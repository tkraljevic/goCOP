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

// Na stranicama koje već javljaju da se dio zapisa ne da pročitati pitanje
// prije brisanja dobiva rečenicu da taj dio neće ostati ni u povijesti
// izmjena; kad je zapis uredan, te rečenice nema.
func TestBrisanjeNecitljivogZapisaUpozorava(t *testing.T) {
	const recenica = "Dio koji se ne da pročitati neće ostati ni u povijesti izmjena."
	korisnik := &models.User{FullName: "Ana Anić"}
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	osteceno := models.Necitljivo{"dodatni dio"}

	provjeri := func(naziv, uredan, necitljiv, ocekivano string) {
		t.Helper()
		if strings.Contains(uredan, ocekivano) {
			t.Errorf("%s bez nečitljivog dijela ne smije sadržavati %q", naziv, ocekivano)
		}
		if !strings.Contains(necitljiv, ocekivano) {
			t.Errorf("%s s nečitljivim dijelom mora sadržavati %q", naziv, ocekivano)
		}
	}

	// 1. Letva (station_detail.html -> data-necitljivo="1" za skriptu u app.js)
	stOk := models.Station{ID: uuid.New(), Name: "Primjerovo", Code: "primjerovo"}
	stLos := stOk
	stLos.Necitljivo = osteceno
	provjeri("station_detail.html",
		iscrtaj(t, "station_detail.html", StationPageData{CurrentUser: korisnik, Permissions: admin, Station: stOk, PragoviKote: pragoviUKotama(stOk), CanEdit: true}),
		iscrtaj(t, "station_detail.html", StationPageData{CurrentUser: korisnik, Permissions: admin, Station: stLos, PragoviKote: pragoviUKotama(stLos), CanEdit: true}),
		`data-necitljivo="1"`,
	)

	// 2. Voda — kartica i obrazac
	vOk := models.Watercourse{Code: "voda-1", Name: "Bistra"}
	vLos := vOk
	vLos.Necitljivo = osteceno
	provjeri("watercourse_detail.html",
		iscrtaj(t, "watercourse_detail.html", WatercoursePageData{CurrentUser: korisnik, Permissions: admin, Water: vOk, CanEdit: true}),
		iscrtaj(t, "watercourse_detail.html", WatercoursePageData{CurrentUser: korisnik, Permissions: admin, Water: vLos, CanEdit: true}),
		recenica,
	)
	provjeri("watercourse_form.html",
		iscrtaj(t, "watercourse_form.html", WatercoursePageData{CurrentUser: korisnik, Permissions: admin, Water: vOk, IsEdit: true}),
		iscrtaj(t, "watercourse_form.html", WatercoursePageData{CurrentUser: korisnik, Permissions: admin, Water: vLos, IsEdit: true}),
		recenica,
	)

	// 3. Akt — brisanje nacrta i trajno brisanje ovjerenog akta
	aOk := models.Akt{ID: "akt-1", Broj: 1, Godina: 2026}
	aLos := aOk
	aLos.Necitljivo = osteceno
	provjeri("akt.html (nacrt)",
		iscrtaj(t, "akt.html", AktiPageData{CurrentUser: korisnik, Permissions: admin, Akt: &aOk, SmijeObrisati: true}),
		iscrtaj(t, "akt.html", AktiPageData{CurrentUser: korisnik, Permissions: admin, Akt: &aLos, SmijeObrisati: true}),
		"Obrisati nacrt? "+recenica,
	)
	provjeri("akt.html (trajno)",
		iscrtaj(t, "akt.html", AktiPageData{CurrentUser: korisnik, Permissions: admin, Akt: &aOk, SmijeObrisatiTrajno: true}),
		iscrtaj(t, "akt.html", AktiPageData{CurrentUser: korisnik, Permissions: admin, Akt: &aLos, SmijeObrisatiTrajno: true}),
		"(Administracija › Opcije). "+recenica,
	)

	// 4. Dnevni list vodočuvara
	lOk := models.VodocuvarskiList{ID: "list-1", Ime: "Pero Perić"}
	lLos := lOk
	lLos.Necitljivo = osteceno
	provjeri("vodocuvar_list.html",
		iscrtaj(t, "vodocuvar_list.html", VodocuvarPageData{CurrentUser: korisnik, Permissions: admin, List: &lOk, Moj: true}),
		iscrtaj(t, "vodocuvar_list.html", VodocuvarPageData{CurrentUser: korisnik, Permissions: admin, List: &lLos, Moj: true}),
		"Obrisati ovaj nepredani list? "+recenica,
	)

	// 5. Prijava s terena (nacrt)
	pOk := prijavaZaStranicu(models.PrijavaPrijava, models.PrijavaNacrt)
	pLos := *pOk
	pLos.Necitljivo = osteceno
	provjeri("prijava.html",
		stranicaPrijave(t, PrijavePageData{CurrentUser: korisnik, Permissions: admin, Prijava: pOk, Moja: true}),
		stranicaPrijave(t, PrijavePageData{CurrentUser: korisnik, Permissions: admin, Prijava: &pLos, Moja: true}),
		"Obrisati nacrt? "+recenica,
	)
}
