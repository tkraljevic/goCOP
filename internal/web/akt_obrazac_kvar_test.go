package web

import (
	"bytes"
	"html/template"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Obrazac akta kad zadnje očitanje nije potvrđeno (mjerni uređaj je
// vjerojatno u kvaru): na vrhu je odabran prazan izbor, obrazac šalje
// bez_ocitanja, a uz očitanje piše da nije potvrđeno. Bez kvara je zadano
// zadnje, kao i prije. Letva i brojevi su izmišljeni.
func TestObrazacAktaKadZadnjeNijePotvrdeno(t *testing.T) {
	templatesFS, _ := fs.Sub(webassets.Files, "templates")
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("akt_form.html")...)
	if err != nil {
		t.Fatal(err)
	}
	cm1, cm2 := 390, 320
	kvarno := service.OcitanjeZaAkt{Reading: models.Reading{ID: uuid.New(), LevelCm: &cm1, MeasuredAt: time.Now().Add(-30 * time.Minute)},
		Stanje: service.StanjeOcitanja{Slucaj: service.KvarNepotvrden, Razlog: service.RazlogVjerojatnogKvara}}
	dobro := service.OcitanjeZaAkt{Reading: models.Reading{ID: uuid.New(), LevelCm: &cm2, MeasuredAt: time.Now().Add(-2 * time.Hour)}}
	obrazac := func(o ...service.OcitanjeZaAkt) string {
		t.Helper()
		d := AktiPageData{Station: &models.Station{ID: uuid.New(), Name: "Primjerovo"}, Stupnjevi: models.StupnjeviAkta,
			Radnja: models.AktUspostava, Ocitanja: o}
		var b bytes.Buffer
		if err := tp.ExecuteTemplate(&b, "akt_form.html", d); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}

	s := obrazac(kvarno, dobro)
	for _, d := range []string{`<option value="" selected>— bez očitanja —</option>`, `name="bez_ocitanja" value="1"`,
		`390 cm · nije potvrđeno</option>`, "Zadnje očitanje nije potvrđeno: mjerni uređaj je vjerojatno u kvaru."} {
		if !strings.Contains(s, d) {
			t.Errorf("obrazac u kvaru nema %q", d)
		}
	}
	if strings.Contains(s, `value="`+kvarno.ID.String()+`" selected`) || strings.Contains(s, `value="`+dobro.ID.String()+`" selected`) {
		t.Error("u kvaru je unaprijed odabrano očitanje")
	}

	s = obrazac(dobro)
	if strings.Contains(s, "bez očitanja") || strings.Contains(s, "bez_ocitanja") || !strings.Contains(s, `value="`+dobro.ID.String()+`" selected`) {
		t.Error("bez kvara zadano nije zadnje očitanje")
	}
}
