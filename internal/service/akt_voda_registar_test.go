package service_test

import (
	"context"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Uvod akta piše vodu letve iz registra voda kad je letva na nju vezana:
// potok je „p. …”, ne „r. …”. Letva bez veze piše vodu kako je upisana.
func TestAktPiseVoduIzRegistra(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	rec := ledger.New(o.baza, "test")
	vode := repository.NewWatercourseRepository(o.baza, rec)
	stanice := repository.NewStationRepository(o.baza, rec)
	pripremi := func() string {
		t.Helper()
		a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, zahtjevUspostave(o.letva))
		if err != nil {
			t.Fatal(err)
		}
		return a.Watercourse
	}

	// bez registra i bez veze: kako je upisano uz letvu
	if v := pripremi(); v != "r. Primjerica" {
		t.Errorf("letva bez veze: %q", v)
	}

	if err := vode.CreateWatercourse(ctx, &models.Watercourse{Code: "PRIMJERICA", OfficialName: "potok Primjerica (Baranja)",
		Name: "Primjerica (Baranja)", Kind: "potok", Origin: models.WatercourseOriginDecree}); err != nil {
		t.Fatal(err)
	}
	o.letva.WatercourseCode = "PRIMJERICA"
	if err := stanice.UpdateStation(ctx, o.letva); err != nil {
		t.Fatal(err)
	}
	// veza postoji, ali servis registar još nema
	if v := pripremi(); v != "r. Primjerica" {
		t.Errorf("servis bez registra: %q", v)
	}
	o.akti.SetVode(vode)
	if v := pripremi(); v != "p. Primjerica" {
		t.Errorf("letva vezana na potok: %q, očekivano „p. Primjerica”", v)
	}

	// veza na vodu koje u registru nema: kako je upisano uz letvu
	o.letva.WatercourseCode = "NEMA-JE"
	if err := stanice.UpdateStation(ctx, o.letva); err != nil {
		t.Fatal(err)
	}
	if v := pripremi(); v != "r. Primjerica" {
		t.Errorf("veza na nepoznatu vodu: %q", v)
	}
}

func zahtjevUspostave(st *models.Station) service.ZahtjevAkta {
	return service.ZahtjevAkta{StationID: st.ID.String(), Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: time.Now().Truncate(time.Minute)}
}
