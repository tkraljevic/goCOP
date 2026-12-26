package service_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Dionica može imati dvije mjerodavne letve: prekid po jednoj navodi i akt
// koji je obranu na istoj dionici proglasio po drugoj, a za dionice koje ne
// obuhvaća taj akt vrijedi dalje
func TestPrekidPoDrugojLetviNavodiAkt(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	druga := &models.Station{ID: uuid.New(), Code: "drugovo", Name: "Drugovo", Watercourse: "Primjerica"}
	if err := repository.NewStationRepository(o.baza, ledger.New(o.baza, "test")).CreateStation(ctx, druga); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'P.1.1', ?, ?)`,
		uuid.NewString(), druga.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	sat := time.Now().Add(-9 * time.Hour).Truncate(time.Minute)
	u := o.aktZaDionice(t, models.AktUspostava, sat, "", "P.1.1", "P.1.2")
	poDrugoj := func(prekida string) *models.Akt {
		t.Helper()
		a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{StationID: druga.ID.String(), Radnja: models.AktPrekid,
			Stupanj: models.PhasePrep, Vrijedi: sat.Add(time.Hour), Dionice: []string{"P.1.1"}, PrekidaAktID: prekida})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	p := poDrugoj("")
	if p.PrekidaAktID != u.ID || !strings.Contains(p.IzvanSnage, " oznake "+u.Oznaka()+" ") || !strings.HasSuffix(p.IzvanSnage, " sati za dionicu P.1.1.") {
		t.Errorf("prekid po drugoj letvi: veza %q, rečenica %q", p.PrekidaAktID, p.IzvanSnage)
	}
	if err := o.akti.Spremi(ctx, o.dezOvl, p); err != nil {
		t.Fatal(err)
	}
	if _, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, p.ID, potvrdaPrimatelja); err != nil {
		t.Fatal(err)
	}
	if d, err := o.akti.DioniceZaPrekid(ctx, u.ID); err != nil || !reflect.DeepEqual(d, []string{"P.1.2"}) {
		t.Errorf("akt još traje na %v (%v), želim P.1.2", d, err)
	}
}
