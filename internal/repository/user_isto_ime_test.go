package repository

import (
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// RacuniPoPunomImenu uspoređuje ime bez obzira na velika slova i višestruke
// razmake, čuva razliku slova s kvačicama, broji isključene, a ne obrisane.
func TestRacuniPoPunomImenu(t *testing.T) {
	c := noviCvor(t, "ured")
	repo := NewUserRepository(c.db, c.rec)
	dodaj := func(username, ime string, aktivan bool) *models.User {
		t.Helper()
		u := &models.User{
			ID:           uuid.New(),
			Username:     username,
			FullName:     ime,
			PasswordHash: "sazetak",
			OrgType:      models.OrgHrvatskeVode,
			IsActive:     aktivan,
		}
		if err := repo.CreateUser(u, nil); err != nil {
			t.Fatalf("CreateUser %s: %v", username, err)
		}
		return u
	}

	akt := dodaj("dsimic", "Đuro Šimić", true)
	isklj := dodaj("dsimic_stari", "đuro  šimić", false)
	obrisan := dodaj("tcuric", "Tomislav Ćurić", true)
	if err := repo.DeleteUser(obrisan.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	dodaj("iceric", "Ivan Ćurić", true)

	// Velika slova i višestruki razmaci pogađaju i aktivan i isključen račun.
	isti, err := repo.RacuniPoPunomImenu("  ĐURO   ŠIMIĆ  ")
	if err != nil {
		t.Fatalf("RacuniPoPunomImenu: %v", err)
	}
	if len(isti) != 2 || isti[0].ID != akt.ID || !isti[0].IsActive || isti[1].ID != isklj.ID || isti[1].IsActive {
		t.Fatalf("očekivana 2 računa (aktivan i isključen), dobiveno: %+v", isti)
	}

	// Slova s kvačicama su različita slova.
	for _, drugo := range []string{"Duro Simic", "Ivan Curic", "Ivan Čurić", "Tomislav Ćurić", "   "} {
		got, err := repo.RacuniPoPunomImenu(drugo)
		if err != nil {
			t.Fatalf("%q: %v", drugo, err)
		}
		if len(got) != 0 {
			t.Errorf("%q ne smije pogoditi nijedan račun, dobiveno: %+v", drugo, got)
		}
	}

	// Greška čitanja retka (oštećen UUID) i zatvorene baze vraćaju grešku.
	if _, err := c.db.Exec(`UPDATE users SET id = 'nije-uuid' WHERE username = 'iceric'`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RacuniPoPunomImenu("Ivan Ćurić"); err == nil {
		t.Error("nevaljan UUID mora vratiti grešku")
	}
	_ = c.db.Close()
	if _, err := repo.RacuniPoPunomImenu("Đuro Šimić"); err == nil {
		t.Error("zatvorena baza mora vratiti grešku")
	}
}
