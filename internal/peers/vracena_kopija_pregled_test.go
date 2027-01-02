package peers

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Računalo s ključem mreže vraćeno iz kopije najprije razgovara s laptopom, a tek onda s
// uredom, od kojeg dobije svoje odluke. Zastarjela izmjena s laptopa ne vrati staru lozinku
// ni kad je oznaka odluke na njemu zauzeta, pa je upiše kao svoju verziju
// (upisiSamostalne).
func TestVraceniKljucPregledaPonovno(t *testing.T) {
	nuzno := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, zauzeta := range []bool{false, true} {
		cv := mrezaSKljucem(t, nil, "cop-osijek", "laptop-baranja", "windows-ured")
		k, laptop, ured := cv[0], cv[1], cv[2]
		for _, s := range cv {
			uProgramu(s)
		}
		u, drugi := adminRacun("aanic"), adminRacun("bboric") // bez drugog se uprava ne da opozvati
		u.IsGlobalAdmin = false
		d := models.Duty{ID: uuid.New(), UserID: u.ID, Role: models.RoleGlobalAdmin, ScopeType: models.ScopeAll, IsActive: true, CreatedAt: time.Now()}
		nuzno(errors.Join(racuniNa(k).CreateUser(&drugi, nil), racuniNa(k).CreateUser(&u, nil), racuniNa(k).AddDuty(&d)))
		razgovaraj(t, laptop, k)
		razgovaraj(t, ured, k)
		vraceno := istoRacunalo(t, k)
		nuzno(vraceno.PrijaviSamostalne(repository.EntityPotvrdePrava, repository.ProvjeraPotvrde(vraceno.db)))

		nuzno(errors.Join(racuniNa(k).ChangePassword(u.ID, "nova"), racuniNa(k).RevokeDuty(d.ID)))
		razgovaraj(t, ured, k)
		time.Sleep(3 * time.Millisecond)
		naLaptopu, err := racuniNa(laptop).GetUserByID(u.ID)
		nuzno(err)
		naLaptopu.Phone = "031 2"
		nuzno(racuniNa(laptop).UpdateUser(naLaptopu))

		razgovaraj(t, laptop, vraceno)
		if zauzeta {
			_, err := ured.db.Exec(`ATTACH ? AS drugo`, putBaze(vraceno))
			nuzno(err)
			r, err := ured.db.Exec(`INSERT OR IGNORE INTO drugo.record_versions (version_id, entity, entity_id, node_id, payload, created_at, schema_version, channel)
				SELECT version_id, 'probni', 'zauzeto', 'laptop-dalj', '{"id":"zauzeto"}', created_at, 1, '' FROM record_versions WHERE entity = ?`, repository.EntityPotvrdePrava)
			nuzno(err)
			if n, err := r.RowsAffected(); n == 0 || err != nil {
				t.Fatalf("zauzeto oznaka: %d, %v", n, err)
			}
			_, err = ured.db.Exec(`DETACH drugo`)
			nuzno(err)
		}
		razgovaraj(t, ured, vraceno)
		razgovaraj(t, laptop, vraceno)
		razgovaraj(t, ured, vraceno)
		for _, s := range []*Service{vraceno, laptop, ured} {
			// zauzeta oznaka uredu se vrati kao zapis kojeg kod njega nema, pa mu se površina
			// osvježi tek pri pokretanju
			_, err := repository.ReplaySurface(ctxRub, s.db, s.rec)
			nuzno(err)
			if x, err := racuniNa(s).GetUserByID(u.ID); err != nil || x.PasswordHash != "nova" || x.Phone != "031 2" {
				t.Errorf("zauzeta %v, %s: lozinka %q, telefon %q, %v", zauzeta, s.node.ID, x.PasswordHash, x.Phone, err)
			}
		}
	}
}
