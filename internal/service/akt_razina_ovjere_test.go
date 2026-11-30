package service

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Akt branjenog područja potpisuje rukovoditelj područja ili zamjenik
// (zaglavlje ispostave), osim kad ga u zamjeni ovjeri rukovoditelj sektora
// ili netko drugi izvan područja (zaglavlje sektora), Odluke (30. 11. 2026.).
// Osobe i područja su izmišljeni.
func TestPotpisaoRukovoditeljPodrucja(t *testing.T) {
	kad := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	ranije, kasnije := kad.Add(-24*time.Hour), kad.Add(time.Hour)
	sektor, podrucje, drugo := "P", 16, 17
	osoba := func(d ...models.Duty) *models.User {
		return &models.User{ID: uuid.New(), FullName: "Ana Anić", Duties: d}
	}
	duznost := func(uloga models.Role, area *int, od time.Time, istek *time.Time) models.Duty {
		return models.Duty{Role: uloga, SectorID: &sektor, AreaID: area, CreatedAt: od, ExpiresAt: istek, IsActive: true}
	}
	akt := func(stupanj models.DefensePhase, potpisnik string) *models.Akt {
		return &models.Akt{Sektor: sektor, AreaID: podrucje, Stupanj: stupanj, Potpisnik: potpisnik, Status: models.AktNacrt}
	}
	ovjeren := func(o *models.User, uz bool) *models.Akt {
		a := akt(models.PhasePrep, models.PotpisnikPodrucja(podrucje))
		a.Status, a.OvjerioID, a.OvjerenoAt, a.UZamjeni = models.AktOvjeren, o.ID.String(), &kad, uz
		return a
	}

	rukovoditeljSektora := osoba(duznost(models.RoleSectorLeader, nil, ranije, nil))
	zamjenikSektoraZaBP := osoba(duznost(models.RoleSectorAreaDeputy, &podrucje, ranije, nil))
	zamjenikBP := osoba(duznost(models.RoleAreaDeputy, &podrucje, ranije, nil))
	rukovoditeljBP := osoba(duznost(models.RoleAreaLeader, &podrucje, ranije, nil))
	zamjenikDrugog := osoba(duznost(models.RoleAreaDeputy, &drugo, ranije, nil))
	postavljenPoslije := osoba(duznost(models.RoleAreaDeputy, &podrucje, kasnije, nil))
	istekaoPrije := osoba(duznost(models.RoleAreaDeputy, &podrucje, ranije.Add(-time.Hour), &ranije))
	ugasenPoslije := osoba(duznost(models.RoleAreaDeputy, &podrucje, ranije, &kasnije))
	ugasenPoslije.Duties[0].IsActive = false

	bezVremena := ovjeren(zamjenikBP, true)
	bezVremena.OvjerenoAt = nil

	for _, s := range []struct {
		ime        string
		a          *models.Akt
		ovjeritelj *models.User
		zeli       bool
	}{
		{"bez akta", nil, nil, false},
		{"nacrt akta sektora", akt(models.PhaseEmergency, "Rukovoditelj obrane od poplava Sektora P"), nil, false},
		{"nacrt akta područja", akt(models.PhasePrep, models.PotpisnikPodrucja(podrucje)), nil, true},
		{"ovjerio nositelj funkcije", ovjeren(rukovoditeljBP, false), nil, true},
		{"rukovoditelj sektora u.z.", ovjeren(rukovoditeljSektora, true), rukovoditeljSektora, false},
		{"zamjenik sektora za BP u.z.", ovjeren(zamjenikSektoraZaBP, true), zamjenikSektoraZaBP, false},
		{"zamjenik rukovoditelja BP-a", ovjeren(zamjenikBP, true), zamjenikBP, true},
		{"zamjenik drugog BP-a", ovjeren(zamjenikDrugog, true), zamjenikDrugog, false},
		{"dužnost dobio poslije ovjere", ovjeren(postavljenPoslije, true), postavljenPoslije, false},
		{"dužnost istekla prije ovjere", ovjeren(istekaoPrije, true), istekaoPrije, false},
		{"dužnost ugašena poslije ovjere", ovjeren(ugasenPoslije, true), ugasenPoslije, true},
		{"u.z. bez podataka o ovjeritelju", ovjeren(zamjenikBP, true), nil, false},
		{"tuđi račun", ovjeren(zamjenikSektoraZaBP, true), rukovoditeljBP, false},
		{"bez vremena ovjere", bezVremena, zamjenikBP, false},
	} {
		if dobio := PotpisaoRukovoditeljPodrucja(s.a, s.ovjeritelj); dobio != s.zeli {
			t.Errorf("%s: %v, želi %v", s.ime, dobio, s.zeli)
		}
	}
}
