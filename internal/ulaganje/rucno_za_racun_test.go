package ulaganje

import (
	"testing"

	"gocop/internal/models"
)

// Bilješka uz vodostaj vrijedi samo za vodostaj (Odluke (19. 12. 2026.)):
// uz procjenu ne ulaze vodostaj ni bilješka uz njega, a izmjerena
// temperatura i protok ulaze. Protok izračunat iz takvog vodostaja ne
// ulazi, pa očitanje bez ičeg drugog ostaje izvan arhive cijelo. Brojevi su
// izmišljeni.
func TestNepouzdanoRucnoUlazeSamoMjerenja(t *testing.T) {
	temp, q, izKrivulje := 8.5, 420.0, 400.0
	procjena := ocit(6, 150, models.QualityMeasured, "procijenjeno s obale", models.BiljeskaProcjena)
	procjena.Source, procjena.TempC, procjena.FlowM3s = models.ReadingSourceManual, &temp, &q
	procjena.FlowMethod, procjena.TempNote = models.FlowMethodADCP, "led uz obalu"
	krivulja := ocit(7, 151, models.QualityMeasured, "", models.BiljeskaNepouzdano)
	krivulja.Source, krivulja.FlowM3s = models.ReadingSourceManual, &izKrivulje
	krivulja.FlowMethod, krivulja.FlowNote = models.FlowMethodKrivulja, models.BiljeskaNaseKrivulje
	preracunato := ocit(8, 152, models.QualityReconstructed, "", models.BiljeskaIznad)
	preracunato.Source = models.ReadingSourceManual

	iz, nisu := razvrstaj([]models.Reading{procjena, krivulja, preracunato})
	if nisu.nepouzdanoRucno != 3 {
		t.Errorf("ručnih bez pouzdanog vodostaja %d, želim 3", nisu.nepouzdanoRucno)
	}
	if len(iz.rucno)+len(iz.mjereno)+len(iz.preracunato) != 0 {
		t.Errorf("vodostaj je ušao: ručno %d, dojava %d, preračun %d", len(iz.rucno), len(iz.mjereno), len(iz.preracunato))
	}
	if iz.broj("temperatura") != 1 || iz.broj("protok") != 1 {
		t.Errorf("temperatura %d, protok %d; želim po jedan", iz.broj("temperatura"), iz.broj("protok"))
	}
	for _, d := range iz.dodatne {
		if !d.Rucno || d.Redci[0].Vrijednost == izKrivulje {
			t.Errorf("%s: ručno %v, %v", d.Velicina, d.Rucno, d.Redci)
		}
	}
	for _, b := range iz.biljeske {
		if b.Velicina == "" {
			t.Errorf("ušla je bilješka uz vodostaj koji nije uložen: %+v", b)
		}
	}
	if len(iz.biljeske) != 2 {
		t.Errorf("bilješke %+v; želim uz temperaturu i protok", iz.biljeske)
	}
	if len(iz.ulozeniID) != 1 || iz.ulozeniID[0] != procjena.ID.String() {
		t.Errorf("označeno za ulaganje %v; želim samo očitanje s mjerenjima", iz.ulozeniID)
	}
	// vodostaj koji nije uložen ostaje u programu
	if !izvanArhive(procjena) || !izvanArhive(krivulja) || !izvanArhive(preracunato) {
		t.Error("pospremanje bi obrisalo očitanje s vodostajem koji nije u arhivi")
	}
}

// Preračunat vodostaj ručnog očitanja ne ulaže se ni bez bilješke i ostaje
// u programu (Odluke (19. 12. 2026.)), a uvezena rekonstrukcija i dalje
// ide u niz preračuna. Brojevi su izmišljeni.
func TestPreracunatoRucnoNeUlazi(t *testing.T) {
	rucno := ocit(8, 152, models.QualityReconstructed, "", "")
	rucno.Source = models.ReadingSourceManual
	uvezeno := ocit(9, 153, models.QualityReconstructed, "", "")
	uvezeno.Source = models.ReadingSourceImport

	iz, nisu := razvrstaj([]models.Reading{rucno, uvezeno})
	if nisu.nepouzdanoRucno != 1 || len(iz.preracunato) != 1 || iz.preracunato[0].Vrijednost != 153 {
		t.Errorf("ručnih izvan računa %d, preračun %+v; želim jedno i samo uvezeno", nisu.nepouzdanoRucno, iz.preracunato)
	}
	if len(iz.ulozeniID) != 1 || iz.ulozeniID[0] != uvezeno.ID.String() || !izvanArhive(rucno) {
		t.Errorf("označeno za ulaganje %v; preračunato ručno mora ostati u programu", iz.ulozeniID)
	}
}
