package csvlevels

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Isti dan u istom stupcu s različitom vrijednošću ne smije proći bez
// spomena: pregled ga nabraja i broji očitanja kao upis, a upis zadrži prvu
// vrijednost. Isti dan s istom vrijednošću nije spor i ne prijavljuje se.
func TestUvozTabliceDupliDatumSPorukom(t *testing.T) {
	o := novaOkolinaTablice(t)
	ctx := context.Background()
	put := napisi(t, []string{
		"Datum;Primjerovo;Probno",
		"01.09.2026.;120;80",
		"02.09.2026.;121;81",
		"02.09.2026.;130;81",
		"03.09.2026.;122;82",
		"04.09.2026.;123;83",
		"04.09.2026.;140;83",
	})
	const sporovi = ", dan dvaput s različitom vrijednošću: Primjerovo 02.09.2026. (121 cm i 130 cm); Primjerovo 04.09.2026. (123 cm i 140 cm)"

	probni, err := Run(ctx, Options{Path: put, DryRun: true, Deps: o.deps})
	if err != nil {
		t.Fatal(err)
	}
	if probni.Inserted != 8 {
		t.Errorf("pregled kaže novih očitanja %d, upis će ih upisati 8", probni.Inserted)
	}
	if !strings.Contains(probni.Summary(), sporovi) {
		t.Errorf("pregled ne nabraja duple dane: %s", probni.Summary())
	}
	for _, bez := range []string{"Probno 02.09.2026.", "Probno 04.09.2026.", "(81 i 81)", "(83 i 83)"} {
		if strings.Contains(probni.Summary(), bez) {
			t.Errorf("isti dan s istom vrijednošću prijavljen kao spor: %s", probni.Summary())
		}
	}

	upis, err := Run(ctx, Options{Path: put, Deps: o.deps})
	if err != nil {
		t.Fatal(err)
	}
	if upis.Inserted != probni.Inserted {
		t.Errorf("upisano %d, pregled najavio %d", upis.Inserted, probni.Inserted)
	}
	if !strings.Contains(upis.Summary(), sporovi) {
		t.Errorf("sažetak upisa ne nabraja duple dane: %s", upis.Summary())
	}
	zapisano := o.ocitanja(t, o.primjerovo.ID.String())
	if len(zapisano) != 4 {
		t.Fatalf("Primjerovo ima %d očitanja, očekivana 4", len(zapisano))
	}
	poDanu := map[int]int{}
	for _, rd := range zapisano {
		poDanu[rd.LocalTime().Day()] = *rd.LevelCm
	}
	if poDanu[2] != 121 || poDanu[4] != 123 {
		t.Errorf("zadržane vrijednosti %v, očekivane prve 121 i 123", poDanu)
	}
}

// Popis duplih dana u poruci nije golem ni kad tablica ima puno ponovljenih
// dana: nabroji se najviše 10, a za ostale piše koliko ih je još.
func TestUvozTabliceDupliDaniNajviseDeset(t *testing.T) {
	o := novaOkolinaTablice(t)
	redci := []string{"Datum;Primjerovo"}
	for d := 1; d <= 12; d++ {
		datum := fmt.Sprintf("%02d.09.2026.", d)
		redci = append(redci, datum+";100", datum+";200")
	}
	put := napisi(t, redci)
	rep, err := Run(context.Background(), Options{Path: put, DryRun: true, Deps: o.deps})
	if err != nil {
		t.Fatal(err)
	}
	poruka := rep.Summary()
	if !strings.Contains(poruka, "Primjerovo 10.09.2026. (100 cm i 200 cm) i još 2") {
		t.Errorf("popis nije ograničen na 10 s nastavkom: %s", poruka)
	}
	if strings.Contains(poruka, "Primjerovo 11.09.2026.") || strings.Contains(poruka, "Primjerovo 12.09.2026.") {
		t.Errorf("popis nabraja i više od prvih 10: %s", poruka)
	}
	if strings.Count(poruka, "Primjerovo ") != 10 {
		t.Errorf("nabrojeno %d dana, očekivano 10: %s", strings.Count(poruka, "Primjerovo "), poruka)
	}
}
