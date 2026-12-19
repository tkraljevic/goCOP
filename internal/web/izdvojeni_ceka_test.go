package web

import (
	"slices"
	"testing"
	"time"

	"gocop/internal/arhiva"
)

// Sati poslije ispada koji čekaju potvrdu ručnim očitanjem dobiju u
// natpisu svoj razlog; ostali retci popisa nisu razlog čekanja.
func TestRazlogCekanjaUNatpisu(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC) }
	popis := []arhiva.KvarPrograma{
		{Letva: "jezero", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(14), Razlog: arhiva.RazlogCekaPotvrdu},
		{Letva: "jezero", Izvor: "hv-uzivo-ispravljeno", Velicina: "vodostaj", Od: sat(14), Razlog: arhiva.RazlogCekaPotvrdu},
		{Letva: "jezero", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(2), Razlog: arhiva.RazlogOznaka},
	}
	razlozi := razloziCekanja(popis, sat(20))
	if len(razlozi) != 2 || !razlozi[0].od.Equal(sat(14)) || !razlozi[0].do.Equal(sat(20)) || razlozi[0].tekst != razlogCekanja {
		t.Fatalf("razlozi čekanja %+v", razlozi)
	}
	want := []string{"Iz arhive su izdvojena 3 sata, od 15. 12. u 15 h do 15. 12. u 17 h: " +
		"ispravak od prije ispada čeka potvrdu ručnim očitanjem." + nisuObrisani}
	if g := natpisiIzdvojenih(razdoblja([]time.Time{sat(14), sat(15), sat(16)}, razlozi, nil)); !slices.Equal(g, want) {
		t.Errorf("natpis %q", g)
	}
}
