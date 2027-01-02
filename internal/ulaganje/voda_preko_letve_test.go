package ulaganje

import (
	"testing"

	"gocop/internal/models"
)

// Voda preko letve diže stadij, ali u arhivu ne ulazi kao mjerenje
// (Odluke (19. 12. 2026.)): vrijednost je donja granica, pa vodostaj ne
// ulazi ni uz pouzdanu kvalitetu i ostaje u programu. Brojevi su izmišljeni.
func TestVodaPrekoLetveNeUlazi(t *testing.T) {
	iznad := ocit(6, 150, models.QualityMeasured, "voda preko letve", models.BiljeskaIznad)
	iznad.Source = models.ReadingSourceManual
	iz, nisu := razvrstaj([]models.Reading{iznad}, models.Umjerenje{})
	if nisu.nepouzdanoRucno != 1 || len(iz.rucno)+len(iz.mjereno)+len(iz.preracunato) != 0 || len(iz.ulozeniID) != 0 || !izvanArhive(iznad) {
		t.Errorf("voda preko letve: izvan računa %d, ručno %d, uloženo %v", nisu.nepouzdanoRucno, len(iz.rucno), iz.ulozeniID)
	}
	if !iznad.VodostajZaStadij() || iznad.VodostajURacunu() {
		t.Error("voda preko letve mora dizati stadij, a ne ići u račun")
	}
}
