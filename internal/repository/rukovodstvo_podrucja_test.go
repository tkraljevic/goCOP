package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Rukovodstvo područja: aktivni i neistekli rukovoditelj obrane i zamjenik,
// rukovoditelj prvi; istekla, ugašena i druge dužnosti ne idu uz područje
func TestRukovodstvoPodrucja(t *testing.T) {
	n := noviCvor(t, "ured")
	if _, err := n.db.Exec(`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (17, 'B', 'Područje 17', 'VGI')`); err != nil {
		t.Fatal(err)
	}
	ljudi := NewUserRepository(n.db, n.rec)
	sektor, podrucje := "B", 17
	jucer := time.Now().Add(-24 * time.Hour)
	for _, sl := range []struct {
		ime     string
		uloga   models.Role
		aktivna bool
		istek   *time.Time
	}{
		{"Zora Zamjenić", models.RoleAreaDeputy, true, nil},
		{"Rade Rukić", models.RoleAreaLeader, true, nil},
		{"Ivo Istekli", models.RoleAreaLeader, true, &jucer},
		{"Uga Ugašena", models.RoleAreaDeputy, false, nil},
		{"Vedran Vodić", models.RoleWaterGuard, true, nil},
	} {
		d := &models.Duty{ID: uuid.New(), Title: "Dužnost " + sl.ime, Role: sl.uloga, SectorID: &sektor, AreaID: &podrucje,
			IsActive: sl.aktivna, ExpiresAt: sl.istek}
		if err := ljudi.CreateUser(&models.User{ID: uuid.New(), Username: uuid.NewString()[:8], FullName: sl.ime, IsActive: true}, d); err != nil {
			t.Fatal(err)
		}
	}
	// novi korisnik dobiva prvu dužnost aktivnu, pa se gasi naknadno
	if _, err := n.db.Exec(`UPDATE duties SET is_active = 0 WHERE title = 'Dužnost Uga Ugašena'`); err != nil {
		t.Fatal(err)
	}
	r, err := NewOrgRepository(n.db, n.rec).RukovodstvoPodrucja(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := r[17]
	if len(p) != 2 || p[0].FullName != "Rade Rukić" || p[0].DutyTitle != "Dužnost Rade Rukić" || p[0].RoleLabel == "" ||
		p[1].FullName != "Zora Zamjenić" || p[1].Role != string(models.RoleAreaDeputy) {
		t.Errorf("rukovodstvo područja 17: %+v", p)
	}
}
