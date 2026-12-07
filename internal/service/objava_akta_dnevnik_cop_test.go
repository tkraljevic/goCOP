package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Upis akta u dnevnik COP-a bez otvorenog dnevnika i kad upis ne prođe
func TestUpisAktaUDnevnikCOPaRubovi(t *testing.T) {
	o := NewObjavaAkta(&JournalService{}, nil)
	ctx, dan := context.Background(), time.Date(2026, 12, 7, 0, 0, 0, 0, models.Zagreb)
	a := &models.Akt{ID: "akt-1", Sektor: "B", AreaID: 34, Vrijedi: dan}

	if u := o.upisiUDnevnikCOPa(ctx, nil, a, dan, "Ovjeren akt.", "goCOP"); len(u) != 0 {
		t.Errorf("ovjera bez dnevnika COP-a ne javlja ništa ovdje: %v", u)
	}
	ponisten := *a
	ponisten.Storno = &models.StornoAkta{Razlog: "krivi stupanj"}
	if u := o.upisiUDnevnikCOPa(ctx, nil, &ponisten, dan, "Poništen akt.", "goCOP"); len(u) != 1 || !strings.Contains(u[0], "nije upisano") {
		t.Errorf("poništenje bez dnevnika COP-a: %v", u)
	}
	if u := o.upisiUDnevnikCOPa(ctx, &models.Journal{ID: "nije-cop"}, &ponisten, dan, "Poništen akt.", "goCOP"); len(u) != 1 || !strings.HasPrefix(u[0], "dnevnik COP-a: ") {
		t.Errorf("upis u dnevnik koji nije dnevnik COP-a: %v", u)
	}
}
