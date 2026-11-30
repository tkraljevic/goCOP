package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Sezonu leda sprema samo globalni administrator; neispravna se ne sprema,
// a spremljena odmah vrijedi i ide u knjigu verzija.
func TestSezonaLeda(t *testing.T) {
	t.Cleanup(func() { led.SetSezona(led.ZadanaSezona()) })
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	if s := o.akti.SezonaLeda(ctx); s != led.ZadanaSezona() {
		t.Fatalf("bez zapisa: %+v", s)
	}
	nova := led.Sezona{Ukljucen: true, Od: led.MjesecDan{Mjesec: time.November, Dan: 15}, Do: led.MjesecDan{Mjesec: time.March, Dan: 15}}
	for _, perms := range []*models.UserPermissions{nil, upravaSektoraP} {
		if err := o.akti.SpremiSezonuLeda(ctx, perms, nova); !errors.Is(err, service.ErrUnauthorized) {
			t.Errorf("bez ovlasti: %v", err)
		}
	}
	krivo := nova
	krivo.Od.Dan = 31
	if err := o.akti.SpremiSezonuLeda(ctx, upravaOrganizacije, krivo); err == nil || !strings.Contains(err.Error(), "nije spremljena") {
		t.Errorf("31. 11.: %v", err)
	}
	if s := o.akti.SezonaLeda(ctx); s != led.ZadanaSezona() {
		t.Fatalf("spremljeno bez ovlasti ili neispravno: %+v", s)
	}
	if err := o.akti.SpremiSezonuLeda(ctx, upravaOrganizacije, nova); err != nil {
		t.Fatal(err)
	}
	if s := o.akti.SezonaLeda(ctx); s != nova {
		t.Errorf("spremljeno: %+v", s)
	}
	if s := led.SezonaURadu(); s != nova {
		t.Errorf("u radu: %+v", s)
	}
	var verzija int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE entity = ? AND entity_id = ?`,
		repository.EntityPostavke, repository.PostavkaLed).Scan(&verzija); err != nil || verzija != 1 {
		t.Errorf("verzija u knjizi: %d %v", verzija, err)
	}
}
