package pomocnik

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Brojevi u ovim provjerama su izmišljeni.

// ocitanjaSCekanjem su lažna očitanja čije stanje ispravka čeka drugo
// ručno očitanje.
type ocitanjaSCekanjem struct{ laznaOcitanja }

func (ocitanjaSCekanjem) StanjeIspravka(context.Context, string, time.Time) models.StanjeIspravka {
	return models.StanjeIspravka{ImaRucno: true, RucnoKad: sadOcitanja.Add(-5 * time.Hour), RucnoCm: 220, SirovoCm: 200}
}

// Letva čije vrijednosti uređaja čekaju ručno očitanje nije u poretku
// prema pragu dok je zadnje očitanje s uređaja; zadnje ručno očitanje
// ostaje u poretku.
func TestRazlogCekanjaIzvanPoretka(t *testing.T) {
	iz := IzvoriOcitanja{Ocitanja: ocitanjaSCekanjem{}, Kvarovi: lazniKvarovi{}, Sat: func() time.Time { return sadOcitanja }}
	st := models.Station{Code: "p-jezero"}
	if r := iz.razlogIzvanPoretka(context.Background(), st, ZadnjeJa{Source: IzvorUredjaj}); r != razlogCekaRucno {
		t.Errorf("uređaj: %q", r)
	}
	if r := iz.razlogIzvanPoretka(context.Background(), st, ZadnjeJa{Source: IzvorRucno}); r != "" {
		t.Errorf("ručno: %q", r)
	}
	iz.Ocitanja = laznaOcitanja{}
	if r := iz.razlogIzvanPoretka(context.Background(), st, ZadnjeJa{Source: IzvorUredjaj}); r != "" {
		t.Errorf("ne čeka: %q", r)
	}
}

// Sažeto stanje uređaja kaže od kada vrijednosti čekaju ručno očitanje i
// zašto ih prognoza ne uzima.
func TestStanjeUredjajaCekaRucno(t *testing.T) {
	out := UredjajJa{PeriodDays: 30, Fault: KvarJa{Checked: true}}
	ceka := models.CekanjeRucnog{Od: sadOcitanja.Add(-5 * time.Hour), Stanje: models.RazlikaVecaOd150}
	out.stanjeUredjaja(nil, []models.Reading{{MeasuredAt: sadOcitanja.Add(-30 * time.Minute), LevelCm: new(200)}}, nil, ceka, sadOcitanja)
	want := "Vrijednosti mjernog uređaja od 10. 3. u 04:00 čekaju ručno očitanje. Ručno očitanje i mjerni uređaj razlikuju se " +
		"za više od 150 cm. Dok se opet ne slože, prognoza ne uzima vrijednosti uređaja. Čekanje završava i kad se označi da je uređaj tada bio u kvaru."
	if !strings.Contains(strings.Join(out.DeviceState, "|"), want) {
		t.Errorf("stanje %q", out.DeviceState)
	}
}
