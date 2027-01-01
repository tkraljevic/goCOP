package service

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// IstiBrojeviListova i DrugiSIstimBrojem javljaju listove iste knjige s istim
// rednim brojem samo osobi koja knjigu vodi ili smije ovjeriti; ostali ne
// dobivaju upozorenje. Brojevi se ne mijenjaju.
func TestIstiBrojeviListova(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	pero := vdVodocuvar()
	ivo := vdVodocuvar()
	ivo.FullName = "Ivo Ivić"

	dan1 := vdDan(time.May, 4)
	dan2 := vdDan(time.May, 5)
	l1 := o.dvojnik(t, pero, dan1, 14, "prvi list", true)
	l2 := o.dvojnik(t, pero, dan2, 14, "drugi list", true)
	o.dvojnik(t, pero, vdDan(time.May, 6), 15, "sljedeći list", true)
	o.dvojnik(t, ivo, dan1, 14, "tuđa knjiga", true)

	ana := vdPperic(vdDuznost(models.RoleAreaLeader, 1, true))
	ana.FullName = "Ana Anić"
	markic := vdPperic(vdDuznost(models.RoleAreaLeader, 2, true))
	markic.FullName = "Marko Markić"
	sektor := "P"
	operater := vdPperic(models.Duty{Title: "Dežurni u COP-u", Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true})

	// vodočuvar vidi svoju knjigu, a ne tuđu; rukovoditeljica BP 1 vidi Perinu knjigu
	for _, x := range []struct {
		opis  string
		perms *models.UserPermissions
		zeli  int
	}{
		{"vodočuvar za svoju knjigu", models.NewUserPermissions(*pero), 1},
		{"drugi vodočuvar", models.NewUserPermissions(*ivo), 0},
		{"rukovoditeljica BP 1", models.NewUserPermissions(*ana), 1},
		{"rukovoditelj drugog BP", models.NewUserPermissions(*markic), 0},
		{"dežurni operater", models.NewUserPermissions(*operater), 0},
		{"bez ovlasti", nil, 0},
	} {
		got, err := o.vs.IstiBrojeviListova(ctx, x.perms)
		if err != nil {
			t.Fatalf("%s: %v", x.opis, err)
		}
		if len(got) != x.zeli {
			t.Errorf("%s: %d skupina, želi %d", x.opis, len(got), x.zeli)
		}
		if x.zeli == 1 && (got[0].Broj != 14 || len(got[0].Listovi) != 2 || got[0].Listovi[0].ID != l1.ID || got[0].Listovi[1].ID != l2.ID) {
			t.Errorf("%s: skupina %+v", x.opis, got[0])
		}
	}

	// DrugiSIstimBrojem za pojedinačni list
	if drugi, err := o.vs.DrugiSIstimBrojem(ctx, models.NewUserPermissions(*pero), l1); err != nil || len(drugi) != 1 || drugi[0].ID != l2.ID {
		t.Errorf("vodočuvar na svom listu: %+v %v", drugi, err)
	}
	if drugi, err := o.vs.DrugiSIstimBrojem(ctx, models.NewUserPermissions(*ana), l1); err != nil || len(drugi) != 1 || drugi[0].ID != l2.ID {
		t.Errorf("rukovoditeljica na listu: %+v %v", drugi, err)
	}
	if drugi, err := o.vs.DrugiSIstimBrojem(ctx, models.NewUserPermissions(*operater), l1); err != nil || len(drugi) != 0 {
		t.Errorf("operater na listu: %+v %v", drugi, err)
	}
	if drugi, err := o.vs.DrugiSIstimBrojem(ctx, models.NewUserPermissions(*ana), nil); err != nil || len(drugi) != 0 {
		t.Errorf("nil list: %+v %v", drugi, err)
	}
	bezBroja := *l1
	bezBroja.Broj = 0
	if drugi, err := o.vs.DrugiSIstimBrojem(ctx, models.NewUserPermissions(*ana), &bezBroja); err != nil || len(drugi) != 0 {
		t.Errorf("list bez broja: %+v %v", drugi, err)
	}

	// greška baze se vraća
	prekinut, prekini := context.WithCancel(ctx)
	prekini()
	if _, err := o.vs.IstiBrojeviListova(prekinut, models.NewUserPermissions(*ana)); err == nil {
		t.Error("IstiBrojeviListova uz prekinut kontekst bez greške")
	}
	if _, err := o.vs.DrugiSIstimBrojem(prekinut, models.NewUserPermissions(*ana), l1); err == nil {
		t.Error("DrugiSIstimBrojem uz prekinut kontekst bez greške")
	}
}
