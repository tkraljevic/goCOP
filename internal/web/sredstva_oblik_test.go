package web

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

func TestObrazacZahvataNeNudiOsnovnoOblik(t *testing.T) {
	html := iscrtaj(t, "promet_form.html", MtsPageData{
		CurrentUser:  &models.User{FullName: "Ana Anić"},
		Permissions:  &models.UserPermissions{IsGlobalAdmin: true},
		Skladiste:    &models.Skladiste{ID: "sk-1", Naziv: "Skladište Primjerovo", Sektor: "P"},
		VrstePrometa: models.VrstePrometa,
		Zahvat:       service.Zahvat{Vrsta: models.PrometPrimka, Datum: time.Date(2026, 12, 20, 0, 0, 0, 0, models.Zagreb), Oblik: models.OblikPrazno},
	})
	izbornik := izmedju(html, `<select id="oblik"`, "</select>")
	if strings.Contains(izbornik, `value=""`) || strings.Contains(izbornik, "osnovno") {
		t.Errorf("izbornik oblika ne smije nuditi osnovno:\n%s", izbornik)
	}
	for _, want := range []string{`value="PRAZNO"`, `value="PUNJENO"`, `value="NEISPRAVNO"`} {
		if !strings.Contains(izbornik, want) {
			t.Errorf("izbornik oblika nema %s:\n%s", want, izbornik)
		}
	}
}
