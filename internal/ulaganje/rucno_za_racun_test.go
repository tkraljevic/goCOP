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

	iz, nisu := razvrstaj([]models.Reading{procjena, krivulja, preracunato}, models.Umjerenje{})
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

	iz, nisu := razvrstaj([]models.Reading{rucno, uvezeno}, models.Umjerenje{})
	if nisu.nepouzdanoRucno != 1 || len(iz.preracunato) != 1 || iz.preracunato[0].Vrijednost != 153 {
		t.Errorf("ručnih izvan računa %d, preračun %+v; želim jedno i samo uvezeno", nisu.nepouzdanoRucno, iz.preracunato)
	}
	if len(iz.ulozeniID) != 1 || iz.ulozeniID[0] != uvezeno.ID.String() || !izvanArhive(rucno) {
		t.Errorf("označeno za ulaganje %v; preračunato ručno mora ostati u programu", iz.ulozeniID)
	}
}

// Nalaz pregleda #1120: kvaliteta ručnog vrijedi za cijelo očitanje.
// Preračunato ručno s izmjerenim protokom i temperaturom i ručno s
// kvalitetom iz novijeg programa ne ulaze ni pod jednim izvorom i ostaju u
// programu. Uz nepouzdan vodostaj temperatura ulazi, a protok iz krivulje
// ne. Brojevi su izmišljeni.
func TestRucnoNepouzdaneKvaliteteNeUlazi(t *testing.T) {
	temp, q, izKrivulje := 7.0, 410.0, 400.0
	preracunato := ocit(8, 152, models.QualityReconstructed, "", "")
	preracunato.Source, preracunato.TempC, preracunato.FlowM3s = models.ReadingSourceManual, &temp, &q
	preracunato.FlowMethod = models.FlowMethodADCP
	nova := ocit(9, 0, "NOVA_KVALITETA", "", "")
	nova.Source, nova.LevelCm, nova.TempC = models.ReadingSourceManual, nil, &temp
	krivulja := ocit(10, 151, models.QualityMeasured, "", models.BiljeskaNepouzdano)
	krivulja.Source, krivulja.TempC, krivulja.FlowM3s = models.ReadingSourceManual, &temp, &izKrivulje
	krivulja.FlowMethod, krivulja.FlowNote = models.FlowMethodKrivulja, models.BiljeskaNaseKrivulje

	iz, nisu := razvrstaj([]models.Reading{preracunato, nova, krivulja}, models.Umjerenje{})
	if nisu.nepouzdanoRucno != 3 {
		t.Errorf("ručnih izvan računa %d, želim 3", nisu.nepouzdanoRucno)
	}
	if len(iz.rucno)+len(iz.mjereno)+len(iz.preracunato) != 0 || iz.broj("protok") != 0 || iz.broj("temperatura") != 1 {
		t.Errorf("ušlo: vodostaj %d, protok %d, temperatura %d; želim samo temperaturu uz nepouzdan vodostaj",
			len(iz.rucno)+len(iz.mjereno)+len(iz.preracunato), iz.broj("protok"), iz.broj("temperatura"))
	}
	if len(iz.ulozeniID) != 1 || iz.ulozeniID[0] != krivulja.ID.String() {
		t.Errorf("označeno za ulaganje %v", iz.ulozeniID)
	}
	if !izvanArhive(preracunato) || !izvanArhive(nova) {
		t.Error("pospremanje bi obrisalo ručno koje nije u arhivi")
	}
}

// Nalaz pregleda #1120: ručno bez vodostaja, a s vrstom procjena, ne ulaže
// bilješku procjene uz prazan vodostaj; izmjerena temperatura ulazi, a
// obična napomena uz očitanje bez vodostaja i dalje ide. Brojevi su
// izmišljeni.
func TestProcjenaBezVodostajaNeUlazeKaoBiljeska(t *testing.T) {
	temp := 6.5
	procjena := ocit(6, 0, models.QualityMeasured, "voda pod ledom", models.BiljeskaProcjena)
	procjena.Source, procjena.LevelCm, procjena.TempC = models.ReadingSourceManual, nil, &temp
	napomena := ocit(7, 0, models.QualityMeasured, "letva oštećena", "")
	napomena.Source, napomena.LevelCm, napomena.TempC = models.ReadingSourceManual, nil, &temp

	iz, nisu := razvrstaj([]models.Reading{procjena, napomena}, models.Umjerenje{})
	if nisu.nepouzdanoRucno != 0 || iz.broj("temperatura") != 2 {
		t.Errorf("ručnih izvan računa %d, temperatura %d; želim 0 i 2", nisu.nepouzdanoRucno, iz.broj("temperatura"))
	}
	var uzVodostaj []sBiljeskom
	for _, b := range iz.biljeske {
		if b.Velicina == "" {
			uzVodostaj = append(uzVodostaj, b)
		}
	}
	if len(uzVodostaj) != 1 || uzVodostaj[0].Tekst != "letva oštećena" {
		t.Errorf("bilješke uz vodostaj %+v; želim samo običnu napomenu", uzVodostaj)
	}
}
