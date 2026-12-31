package web

import (
	"bytes"
	"html/template"
	"io/fs"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	webassets "gocop/web"
)

// Zaglavlje akta na zaslonu je isto kao u PDF-u (Odluke (30. 11. 2026.)):
// akt rukovoditelja branjenog područja s ispostavom nosi ispostavu i
// podcentar, a akt rukovoditelja sektora odjel i centar sektora. Prije je
// zaslon uvijek pisao sektor, pa se za BP 16 razlikovao od PDF-a (proba
// pripremnog stanja, 20. 12. 2026.).
func TestZaslonAktaImaZaglavljePDFa(t *testing.T) {
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("akt.html")...)
	if err != nil {
		t.Fatal(err)
	}
	papir := func(a *models.Akt) string {
		t.Helper()
		var b bytes.Buffer
		data := AktiPageData{Akt: a, Sektor: sektorZaglavlja, Podrucje: ispostavaZaglavlja}
		if err := tp.ExecuteTemplate(&b, "akt_papir", data.Papir()); err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(b.String(), "&#34;", `"`)
	}

	podrucja := papir(aktZaZaglavlje(models.PhaseRegular, 16))
	for _, zeli := range []string{"VODNOGOSPODARSKA ISPOSTAVA", "ZA MALI SLIV „PRIMJERICA”", "31999 Probnovo, Ulica izmišljena 9",
		"Telefon: 031/111-111", "Podcentar obrane od poplava Probnovo", "31999 Probnovo, Nasipska 7", "Telefon: 031/111-222", "e-mail: podcentar@primjer.test"} {
		if !strings.Contains(podrucja, zeli) {
			t.Errorf("akt područja na zaslonu nema %q:\n%s", zeli, podrucja)
		}
	}
	for _, ne := range []string{"VGO za Primjericu", "Centar obrane od poplava Sektora P"} {
		if strings.Contains(podrucja, ne) {
			t.Errorf("akt područja na zaslonu ima zaglavlje sektora %q", ne)
		}
	}

	sektora := papir(aktZaZaglavlje(models.PhaseEmergency, 16))
	for _, zeli := range []string{"VODNOGOSPODARSKI ODJEL", "ZA PRIMJERICU I PROBNU", "Telefon: 031/000-000",
		"Centar obrane od poplava Sektora P", "Telefon: 031/000-001", "e-mail: cop@primjer.test"} {
		if !strings.Contains(sektora, zeli) {
			t.Errorf("akt sektora na zaslonu nema %q:\n%s", zeli, sektora)
		}
	}
	if strings.Contains(sektora, "Podcentar") {
		t.Error("akt sektora na zaslonu ima podcentar")
	}
}

// Ovjeritelj za zaglavlje traži se samo za akt područja ovjeren u zamjeni,
// i samo s ispravnom oznakom osobe
func TestOvjeriteljAkta(t *testing.T) {
	h := &AktiHandler{}
	a := aktZaZaglavlje(models.PhaseRegular, 16)
	if h.ovjeriteljAkta(a) != nil {
		t.Error("nacrt ima ovjeritelja")
	}
	a.Status, a.UZamjeni, a.OvjerioID = models.AktOvjeren, true, "nije-oznaka"
	if h.ovjeriteljAkta(a) != nil {
		t.Error("ovjeritelj s neispravnom oznakom")
	}
}

// Poništen akt odvaja razlog točkom samo kad već nema završni znak i ne
// pretpostavlja rod („Poništenje upisano: Ime, …”), a nacrt piše „Nacrt: Ime”.
func TestAktPonistenINacrtNatpisi(t *testing.T) {
	kad := time.Date(2026, 12, 26, 12, 44, 0, 0, models.Zagreb)
	u := &models.User{FullName: "Ana Anić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true}

	for _, c := range []struct{ razlog, ocek string }{
		{"Krivi datum", "Krivi datum. Poništenje upisano: Ana Anić,"},
		{"Krivi datum.", "Krivi datum. Poništenje upisano: Ana Anić,"},
		{"Krivi datum?", "Krivi datum? Poništenje upisano: Ana Anić,"},
		{"Krivi datum!", "Krivi datum! Poništenje upisano: Ana Anić,"},
		{"Krivi datum…", "Krivi datum… Poništenje upisano: Ana Anić,"},
	} {
		a := aktZaZaglavlje(models.PhaseRegular, 16)
		a.Status = models.AktOvjeren
		a.Storno = &models.StornoAkta{Ponistio: "Ana Anić", PonistenoAt: kad, Razlog: c.razlog}
		html := iscrtaj(t, "akt.html", AktiPageData{
			CurrentUser: u, Permissions: perms, Akt: a,
			Sektor: sektorZaglavlja, Podrucje: ispostavaZaglavlja,
		})
		if !strings.Contains(html, c.ocek) {
			t.Errorf("akt.html za razlog %q nema %q", c.razlog, c.ocek)
		}
		if strings.Contains(html, "Poništio ") {
			t.Errorf("akt.html za razlog %q još ima „Poništio ”", c.razlog)
		}
	}

	nacrt := aktZaZaglavlje(models.PhaseRegular, 16)
	nacrt.Status = models.AktNacrt
	nacrt.Izradio = "Ana Anić"
	nacrt.IzradenoAt = kad
	htmlNacrt := iscrtaj(t, "akt.html", AktiPageData{
		CurrentUser: u, Permissions: perms, Akt: nacrt,
		Sektor: sektorZaglavlja, Podrucje: ispostavaZaglavlja,
	})
	if !strings.Contains(htmlNacrt, "Nacrt: Ana Anić,") || strings.Contains(htmlNacrt, "Sastavio ") {
		t.Errorf("akt.html nacrt nema „Nacrt: Ana Anić,” ili još ima „Sastavio ”")
	}
}
