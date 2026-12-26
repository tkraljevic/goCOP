package service

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Opažanje leda bez ispravne letve ne nudi akt i ne javlja grešku.
func TestPonudaLetveBezIspravneLetve(t *testing.T) {
	_, ima, err := (&AktService{}).ponudaLetve(context.Background(),
		models.Reading{StationID: "nije-letva", Led: models.LedLedostaj}, &models.UserPermissions{})
	if ima || err != nil {
		t.Errorf("opažanje bez letve: ima %v, greška %v", ima, err)
	}
}

// Akt o obrani od leda koji je prekinut ovjerenim prekidom više ne pokriva
// opažanje; nacrt prekida ga još pokriva.
func TestImaAktLedaPrekid(t *testing.T) {
	dionice := []models.AktDionica{{Code: "P.1.1"}}
	uspostava := models.Akt{ID: "u1", Led: true, Radnja: models.AktUspostava, Stupanj: models.PhaseRegular, Status: models.AktOvjeren, Dionice: dionice}
	nacrtPrekida := models.Akt{ID: "p1", Radnja: models.AktPrekid, Stupanj: models.PhaseRegular, PrekidaAktID: "u1", Dionice: dionice}
	ima := func(akti ...models.Akt) bool { return imaAktLeda(akti, models.TrajePoAktu(akti), models.PhaseRegular) }
	if !ima(uspostava, nacrtPrekida) {
		t.Error("nacrt prekida već je prekinuo obranu od leda")
	}
	prekid := nacrtPrekida
	prekid.Status, prekid.Vrijedi = models.AktOvjeren, uspostava.Vrijedi.Add(time.Hour)
	if ima(uspostava, prekid) {
		t.Error("prekinuta obrana od leda i dalje pokriva opažanje")
	}
}
