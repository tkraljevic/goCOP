package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vodočuvar koji čuva dva branjena područja dobiva na list akte oba, i kad mu
// je glavno zaduženje samo na jednom
func TestAktIdeVodocuvaruSvakogNjegovaPodrucja(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	users := repository.NewUserRepository(o.baza, ledger.New(o.baza, "test"))
	o.vs.users = NewUserService(users, nil, nil)
	pero := &models.User{Username: "pperic", FullName: "Pero Perić", IsActive: true}
	glavno, drugo := vdDuznost(models.RoleWaterGuard, 1, true), vdDuznost(models.RoleWaterGuard, 2, false)
	if err := users.CreateUser(pero, &glavno); err != nil {
		t.Fatal(err)
	}
	drugo.UserID = pero.ID
	if err := users.AddDuty(&drugo); err != nil {
		t.Fatal(err)
	}
	dan := vdDan(time.March, 10)
	o.naDan(dan)
	for i, podrucje := range []int{1, 2, 3} {
		akt := &models.Akt{Sektor: "P", AreaID: podrucje, Broj: i + 1, Godina: dan.Year(), Vrijedi: dan.Add(9 * time.Hour), Ovjerio: "Ana Anić"}
		if upozorenja := o.vs.UpisiIzAkta(ctx, akt, dan, "pripremno stanje"); len(upozorenja) != 0 {
			t.Errorf("područje %d: %v", podrucje, upozorenja)
		}
	}
	l := o.vdListIzBaze(t, pero, dan)
	if l == nil || len(l.Upisi) != 2 || !strings.HasPrefix(l.Upisi[0].Funkcija, "akt P-1/") || !strings.HasPrefix(l.Upisi[1].Funkcija, "akt P-2/") {
		t.Fatalf("na listu moraju biti akti područja 1 i 2: %+v", l)
	}
}

// Gledaju se samo zaduženja vodočuvara koja u tom trenutku vrijede
func TestCuvaPodrucje(t *testing.T) {
	sad := vdDan(time.March, 10)
	jucer := sad.AddDate(0, 0, -1)
	isteklo, ugaseno, bezPodrucja := vdDuznost(models.RoleWaterGuard, 2, false), vdDuznost(models.RoleWaterGuard, 2, false), vdDuznost(models.RoleWaterGuard, 2, false)
	isteklo.ExpiresAt, ugaseno.IsActive, bezPodrucja.AreaID = &jucer, false, nil
	for ime, z := range map[string]struct {
		d    models.Duty
		cuva bool
	}{
		"važeće":         {vdDuznost(models.RoleWaterGuard, 2, false), true},
		"isteklo":        {isteklo, false},
		"ugašeno":        {ugaseno, false},
		"bez područja":   {bezPodrucja, false},
		"drugo područje": {vdDuznost(models.RoleWaterGuard, 3, false), false},
		"druga dužnost":  {vdDuznost(models.RoleAreaLeader, 2, false), false},
	} {
		if got := cuvaPodrucje(vdPperic(vdDuznost(models.RoleWaterGuard, 1, true), z.d), 2, sad); got != z.cuva {
			t.Errorf("%s: %v", ime, got)
		}
	}
}

// Kad se jednom vodočuvaru akt ne može upisati, ovjera to javlja s njegovim
// imenom, a ostali akt dobiju
func TestAktUpozoravaKomeNijeUpisan(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	users := repository.NewUserRepository(o.baza, ledger.New(o.baza, "test"))
	o.vs.users = NewUserService(users, nil, nil)
	pero := &models.User{Username: "pperic", FullName: "Pero Perić", IsActive: true}
	iva := &models.User{Username: "iivic", FullName: "Iva Ivić", IsActive: true}
	for _, v := range []*models.User{pero, iva} {
		d := vdDuznost(models.RoleWaterGuard, 1, true)
		if err := users.CreateUser(v, &d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := o.baza.Exec(`CREATE TRIGGER probni_kvar BEFORE INSERT ON vodocuvarski_listovi WHEN NEW.ime = 'Iva Ivić'
		BEGIN SELECT RAISE(ABORT, 'probni kvar upisa'); END`); err != nil {
		t.Fatal(err)
	}
	dan := vdDan(time.March, 10)
	o.naDan(dan)
	akt := &models.Akt{Sektor: "P", AreaID: 1, Broj: 1, Godina: dan.Year(), Vrijedi: dan.Add(9 * time.Hour), Ovjerio: "Ana Anić"}
	upozorenja := o.vs.UpisiIzAkta(ctx, akt, dan, "pripremno stanje")
	if len(upozorenja) != 1 || !strings.HasPrefix(upozorenja[0], "Iva Ivić: ") || !strings.Contains(upozorenja[0], "probni kvar upisa") {
		t.Errorf("upozorenja: %v", upozorenja)
	}
	if l := o.vdListIzBaze(t, pero, dan); l == nil || len(l.Upisi) != 1 {
		t.Errorf("drugi vodočuvar nije dobio akt: %+v", l)
	}
}
