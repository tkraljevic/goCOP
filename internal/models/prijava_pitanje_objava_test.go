package models

import (
	"testing"
	"time"
)

func TestTemaIZadnjiOdgovor(t *testing.T) {
	if !JeTemaPitanja("prognoza") || !JeTemaPitanja("ostalo") || JeTemaPitanja("") || JeTemaPitanja("vrijeme") {
		t.Error("tema pitanja")
	}
	p := &PrijavaGreske{}
	if p.ZadnjiOdgovor() != "" || p.ObjavljenoKad() != "" {
		t.Errorf("bez odgovora i uvrštavanja: %q %q", p.ZadnjiOdgovor(), p.ObjavljenoKad())
	}
	p.Odgovori = []OdgovorNaPrijavu{{Tekst: "Prvi."}, {Tekst: "Drugi."}}
	p.ObjavljenoAt = time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC) // u Zagrebu već 1. 1.
	if p.ZadnjiOdgovor() != "Drugi." || p.ObjavljenoKad() != "1. 1. 2027." {
		t.Errorf("%q %q", p.ZadnjiOdgovor(), p.ObjavljenoKad())
	}
}
