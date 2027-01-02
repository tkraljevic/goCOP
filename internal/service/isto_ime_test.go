package service_test

import (
	"errors"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Pri otvaranju novog računa s istim imenom i prezimenom (bez obzira na
// velika slova i višestruke razmake) program zaustavlja otvaranje i navodi
// postojeći račun; s potvrdom DrugaOsoba otvara ga. Slova s kvačicama ostaju
// različita, isključeni računi se broje, a obrisani ne.
func TestCreateUserUpozoravaNaIstoIme(t *testing.T) {
	o := novaOkolinaOvlasti(t)
	prvi, err := o.users.CreateUser(o.admin, service.CreateUserRequest{
		Username: "mhorvat", Password: "lozinka-prva-1", FullName: "Marko Ćurić",
		OrgType: models.OrgHrvatskeVode, Role: models.RoleWaterGuard, AreaID: podrucjeP(5),
	})
	if err != nil {
		t.Fatalf("prvi račun: %v", err)
	}

	// 1. Isto ime drugim slovima i višestrukim razmacima -> odbija s OsobaIstogImenaError.
	req := service.CreateUserRequest{
		Username: "mhorvat2", Password: "lozinka-druga-1", FullName: "  MARKO   ĆURIĆ ",
		OrgType: models.OrgHrvatskeVode, Role: models.RoleWaterGuard, AreaID: podrucjeP(5),
		ProvjeriIstoIme: true,
	}
	_, err = o.users.CreateUser(o.admin, req)
	var postoji service.OsobaIstogImenaError
	if !errors.Is(err, service.ErrOsobaIstogImena) || !errors.As(err, &postoji) {
		t.Fatalf("očekivan OsobaIstogImenaError, dobiveno: %v", err)
	}
	if len(postoji.Racuni) != 1 || postoji.Racuni[0].Username != "mhorvat" || postoji.Racuni[0].ID != prvi.ID || !postoji.Racuni[0].IsActive {
		t.Fatalf("postojeći računi: %+v", postoji.Racuni)
	}
	if !strings.Contains(err.Error(), "mhorvat") || !strings.Contains(err.Error(), "To je druga osoba") {
		t.Errorf("poruka greške: %q", err.Error())
	}
	if u := racunPoImenu(t, o, "mhorvat2"); u != nil {
		t.Fatal("račun ne smije biti otvoren bez potvrde")
	}

	// 2. Slova s kvačicama su različita: Curic i Čurić prolaze bez potvrde.
	for _, x := range []struct{ user, ime string }{
		{"mcuric_bez", "Marko Curic"},
		{"mcuric_tvrdo", "Marko Čurić"},
	} {
		if _, err := o.users.CreateUser(o.admin, service.CreateUserRequest{
			Username: x.user, Password: "lozinka-kvacica-1", FullName: x.ime,
			OrgType: models.OrgHrvatskeVode, Role: models.RoleWaterGuard, AreaID: podrucjeP(5),
			ProvjeriIstoIme: true,
		}); err != nil {
			t.Errorf("%q ne smije biti izjednačen s Ćurić: %v", x.ime, err)
		}
	}

	// 3. Bez provjere (potvrđeno „To je druga osoba”) otvaranje uspijeva.
	req.ProvjeriIstoIme = false
	if _, err := o.users.CreateUser(o.admin, req); err != nil {
		t.Fatalf("s ProvjeriIstoIme=false mora proći: %v", err)
	}

	// 4. Isključen račun i dalje se broji i označava u poruci.
	isklj, err := o.users.CreateUser(o.admin, service.CreateUserRequest{
		Username: "lkovac", Password: "lozinka-lkovac", FullName: "Luka Kovač",
		OrgType: models.OrgHrvatskeVode, Role: models.RoleWaterGuard, AreaID: podrucjeP(5),
	})
	if err != nil {
		t.Fatalf("lkovac: %v", err)
	}
	if _, err := o.users.UpdateUser(o.admin, service.UpdateUserRequest{
		ID: isklj.ID, Username: isklj.Username, FullName: isklj.FullName,
		OrgType: isklj.OrgType, IsActive: false,
	}); err != nil {
		t.Fatalf("isključenje: %v", err)
	}
	_, err = o.users.CreateUser(o.admin, service.CreateUserRequest{
		Username: "lkovac2", Password: "lozinka-lkovac-2", FullName: "luka kovač",
		OrgType: models.OrgHrvatskeVode, Role: models.RoleWaterGuard, AreaID: podrucjeP(5),
		ProvjeriIstoIme: true,
	})
	if !errors.Is(err, service.ErrOsobaIstogImena) || !strings.Contains(err.Error(), "lkovac (isključen)") {
		t.Errorf("isključen račun mora se brojiti: %v", err)
	}

	// 5. Obrisan račun se ne broji.
	if err := o.users.DeleteUser(o.admin, isklj.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if _, err := o.users.CreateUser(o.admin, service.CreateUserRequest{
		Username: "lkovac2", Password: "lozinka-lkovac-2", FullName: "luka kovač",
		OrgType: models.OrgHrvatskeVode, Role: models.RoleWaterGuard, AreaID: podrucjeP(5),
		ProvjeriIstoIme: true,
	}); err != nil {
		t.Errorf("obrisan račun ne smije zaustaviti otvaranje: %v", err)
	}
}

// Tko ne smije otvoriti račun (nema ovlasti ili je izvan svog dosega) dobiva
// ErrUnauthorized i ne saznaje postoji li osoba istog imena. Greška baze
// uredno se vraća.
func TestCreateUserIstoImeNeOtkrivaBezOvlasti(t *testing.T) {
	o := novaOkolinaOvlasti(t)
	if _, err := o.users.CreateUser(o.admin, service.CreateUserRequest{
		Username: "pnovak", Password: "lozinka-pnovak", FullName: "Petra Novak",
		OrgType: models.OrgHrvatskeVode, Role: models.RoleWaterGuard, AreaID: podrucjeP(5),
	}); err != nil {
		t.Fatalf("prvi račun: %v", err)
	}

	// Običan vodočuvar ne smije otvarati račune.
	vod := o.osoba(t, "vod5", service.AddDutyRequest{Role: models.RoleWaterGuard, AreaID: podrucjeP(5)})
	permVod := models.NewUserPermissions(*vod)
	_, err := o.users.CreateUser(permVod, service.CreateUserRequest{
		Username: "pnovak2", Password: "lozinka-pnovak-2", FullName: "Petra Novak",
		OrgType: models.OrgHrvatskeVode, Role: models.RoleWaterGuard, AreaID: podrucjeP(5),
		ProvjeriIstoIme: true,
	})
	if !errors.Is(err, service.ErrUnauthorized) || errors.Is(err, service.ErrOsobaIstogImena) {
		t.Errorf("bez ovlasti mora biti ErrUnauthorized, ne isto ime: %v", err)
	}

	// Uprava područja 16 ne smije otvoriti račun u području 5.
	ruk16 := o.osoba(t, "ruk16", service.AddDutyRequest{Role: models.RoleAreaLeader, AreaID: podrucjeP(16)})
	perm16 := models.NewUserPermissions(*ruk16)
	_, err = o.users.CreateUser(perm16, service.CreateUserRequest{
		Username: "pnovak3", Password: "lozinka-pnovak-3", FullName: "Petra Novak",
		OrgType: models.OrgHrvatskeVode, Role: models.RoleWaterGuard, AreaID: podrucjeP(5),
		ProvjeriIstoIme: true,
	})
	if !errors.Is(err, service.ErrUnauthorized) || errors.Is(err, service.ErrOsobaIstogImena) {
		t.Errorf("izvan dosega mora biti ErrUnauthorized, ne isto ime: %v", err)
	}

	// Zauzeto korisničko ime i dalje vraća ErrUsernameExists.
	if _, err := o.users.CreateUser(o.admin, service.CreateUserRequest{
		Username: "pnovak", Password: "lozinka-pnovak-4", FullName: "Petra Novak",
		OrgType: models.OrgHrvatskeVode, Role: models.RoleWaterGuard, AreaID: podrucjeP(5),
		ProvjeriIstoIme: true,
	}); !errors.Is(err, service.ErrUsernameExists) {
		t.Errorf("zauzeto korisničko ime: %v", err)
	}

	// Kvar baze pri provjeri punog imena (oštećen ID retka u tablici users)
	// i pri provjeri korisničkog imena (zatvorena baza).
	if _, err := o.db.Exec(`INSERT INTO users (id, username, password_hash, full_name, org_type, is_active, created_at, updated_at)
		VALUES ('nije-uuid', 'kvar_red', 'x', 'Kvar Red', 'HRVATSKE_VODE', 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if _, err := o.users.CreateUser(o.admin, service.CreateUserRequest{
		Username: "novi-kvar-ime", Password: "lozinka-kvar-1", FullName: "Petra Novak",
		OrgType: models.OrgHrvatskeVode, ProvjeriIstoIme: true,
	}); err == nil {
		t.Error("nečitljiv redak u users mora vratiti grešku")
	}
	_ = o.db.Close()
	if _, err := o.users.CreateUser(o.admin, service.CreateUserRequest{
		Username: "novi-kvar", Password: "lozinka-kvar-1", FullName: "Petra Novak",
		OrgType: models.OrgHrvatskeVode, ProvjeriIstoIme: true,
	}); err == nil {
		t.Error("zatvorena baza mora vratiti grešku")
	}
}
