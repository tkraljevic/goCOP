package service

import (
	"context"
	"testing"

	"gocop/internal/models"
)

// Opažanje leda bez ispravne letve ne nudi akt i ne javlja grešku.
func TestPonudaLetveBezIspravneLetve(t *testing.T) {
	_, ima, err := (&AktService{}).ponudaLetve(context.Background(),
		models.Reading{StationID: "nije-letva", Led: models.LedLedostaj}, map[string]bool{"P": true})
	if ima || err != nil {
		t.Errorf("opažanje bez letve: ima %v, greška %v", ima, err)
	}
}

// Akt o obrani od leda koji je prekinut ovjerenim prekidom više ne pokriva
// opažanje; nacrt prekida ga još pokriva.
func TestImaAktLedaPrekid(t *testing.T) {
	uspostava := models.Akt{ID: "u1", Led: true, Radnja: models.AktUspostava, Stupanj: models.PhaseRegular, Status: models.AktOvjeren}
	nacrtPrekida := models.Akt{ID: "p1", Radnja: models.AktPrekid, PrekidaAktID: "u1"}
	if !imaAktLeda([]models.Akt{uspostava, nacrtPrekida}, models.PhaseRegular) {
		t.Error("nacrt prekida već je prekinuo obranu od leda")
	}
	prekid := nacrtPrekida
	prekid.Status = models.AktOvjeren
	if imaAktLeda([]models.Akt{uspostava, prekid}, models.PhaseRegular) {
		t.Error("prekinuta obrana od leda i dalje pokriva opažanje")
	}
}
