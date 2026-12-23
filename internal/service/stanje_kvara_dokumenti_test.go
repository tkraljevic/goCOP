package service

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
)

// Izvješće u 07:00 i list dnevnika COP-a s provjerom kvara spojenom kao u
// programu: vrijednost uređaja u kvaru koji nije potvrđen ne predlaže se, a
// ručno očitanje usred kvara da. Letva i brojevi su izmišljeni.
func TestDokumentiUzKvarUredjaja(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	ctx := context.Background()
	rec := ledger.New(baza, "test")
	stanice := repository.NewStationRepository(baza, rec)
	ocitanja := repository.NewReadingRepository(baza, rec)
	letva := &models.Station{ID: uuid.New(), Code: "ravnica", Name: "Ravnica", Watercourse: "Ravna"}
	if err := stanice.CreateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	upisi := func(r models.Reading) {
		t.Helper()
		r.ID, r.StationID = uuid.New(), letva.ID.String()
		if err := ocitanja.Create(ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	upisi(uredjaja(412, uSat(7, 0)))
	provjera := NovaProvjeraKvara(&probnaMjerila{kvar: &plato.Kvar{Od: uSat(5, 0)}}, nil, ocitanja)

	izvjesca := NewIzvjescaService(nil, nil, stanice, ocitanja, nil, nil, nil)
	izvjesca.SetProvjeraKvara(provjera)
	sec := &models.Section{Code: "P.1.1", Parts: []models.SectionPart{{StationIDs: []string{letva.ID.String()}}}}
	v := izvjesca.vodostajiU7(ctx, sec, danKvara)
	if len(v) != 1 || v[0].Vrijednost != "" || v[0].Napomena != "nije potvrđeno: "+RazlogVjerojatnogKvara {
		t.Fatalf("izvješće u B: %+v", v)
	}
	dnevnik := NewJournalService(nil, stanice, ocitanja)
	dnevnik.SetProvjeraKvara(provjera)
	j := &models.Journal{ID: "dnevnik-1", Gauges: "ravnica"}
	if got := dnevnik.waterLevels(ctx, j, danKvara); got != "Ravna - Ravnica: — (nije potvrđeno: mjerni uređaj je vjerojatno u kvaru)" {
		t.Fatalf("list u B: %q", got)
	}

	upisi(rucno(405, uSat(7, 30)))
	if v := izvjesca.vodostajiU7(ctx, sec, danKvara); v[0].Vrijednost != "+405" || v[0].Sat != "07:30" || v[0].Napomena != "" {
		t.Errorf("izvješće uz ručno očitanje usred kvara: %+v", v)
	}
	if got := dnevnik.waterLevels(ctx, j, danKvara); got != "Ravna - Ravnica: 405 cm" {
		t.Errorf("list uz ručno očitanje usred kvara: %q", got)
	}

	// bez provjere sve je kao prije: najbliže 07:00
	izvjesca.SetProvjeraKvara(nil)
	if v := izvjesca.vodostajiU7(ctx, sec, danKvara); v[0].Vrijednost != "+412" || v[0].Napomena != "" {
		t.Errorf("izvješće bez provjere: %+v", v)
	}
}
