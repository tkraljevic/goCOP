package models

import (
	"reflect"
	"testing"
)

// Što račun vidi u izborniku: bez računa nema skupa (pa se ništa ne skriva),
// globalni administrator vidi sve i ne može se zaključati, a ostalima se
// zbrajaju moduli svih aktivnih dužnosti. Pravilo za ulogu zamjenjuje zadano,
// a iznimka računa na kraju dodaje i skriva; skrivanje ima zadnju riječ.
func TestResolveModules(t *testing.T) {
	duznost := func(r Role, aktivna bool) Duty { return Duty{Role: r, IsActive: aktivna} }
	sve := Visibility{ModuleField: true, ModuleReadings: true, ModuleJournals: true, ModuleRegisters: true, ModuleUsers: true, ModuleAdmin: true}
	for _, c := range []struct {
		ime     string
		u       *User
		perms   *UserPermissions
		pravila map[string][]string
		iznimka *UserModules
		zeli    Visibility
	}{
		{"administrator po računu vidi sve, pravila i iznimke ga ne diraju",
			&User{IsGlobalAdmin: true, Duties: []Duty{duznost(RoleWaterGuard, true)}}, nil,
			map[string][]string{string(RoleWaterGuard): {ModuleField}}, &UserModules{Hidden: []string{ModuleAdmin, ModuleField}}, sve},
		{"administrator po ovlastima vidi sve",
			&User{}, &UserPermissions{IsGlobalAdmin: true}, nil, nil, sve},
		{"bez dužnosti vidi što i preglednik",
			&User{}, &UserPermissions{}, nil, nil, Visibility{ModuleField: true, ModuleReadings: true, ModuleRegisters: true}},
		{"neaktivna dužnost se ne broji",
			&User{Duties: []Duty{duznost(RoleCopLeader, false)}}, nil, nil, nil,
			Visibility{ModuleField: true, ModuleReadings: true, ModuleRegisters: true}},
		{"bez dužnosti vrijedi pravilo za preglednika",
			&User{}, nil, map[string][]string{string(RoleViewer): {ModuleReadings}}, nil, Visibility{ModuleReadings: true}},
		{"vodočuvar zadano",
			&User{Duties: []Duty{duznost(RoleWaterGuard, true)}}, nil, nil, nil, Visibility{ModuleField: true, ModuleReadings: true}},
		{"dvije dužnosti se zbrajaju",
			&User{Duties: []Duty{duznost(RoleWaterGuard, true), duznost(RoleWarehouseKeeper, true), duznost(RoleCopLeader, false)}}, nil, nil, nil,
			Visibility{ModuleField: true, ModuleReadings: true, ModuleRegisters: true}},
		{"pravilo za ulogu zamjenjuje zadano, tuđe pravilo ne vrijedi",
			&User{Duties: []Duty{duznost(RoleWaterGuard, true)}}, nil,
			map[string][]string{string(RoleWaterGuard): {ModuleJournals}, string(RoleCopLeader): {ModuleAdmin}}, nil, Visibility{ModuleJournals: true}},
		{"prazno pravilo skriva sve",
			&User{Duties: []Duty{duznost(RoleWaterGuard, true)}}, nil, map[string][]string{string(RoleWaterGuard): {}}, nil, Visibility{}},
		{"pravilo jedne i zadano druge uloge",
			&User{Duties: []Duty{duznost(RoleWaterGuard, true), duznost(RoleWarehouseKeeper, true)}}, nil,
			map[string][]string{string(RoleWaterGuard): {ModuleUsers}}, nil,
			Visibility{ModuleUsers: true, ModuleField: true, ModuleReadings: true, ModuleRegisters: true}},
		{"iznimka dodaje i skriva",
			&User{Duties: []Duty{duznost(RoleWaterGuard, true)}}, nil, nil,
			&UserModules{Shown: []string{ModuleJournals}, Hidden: []string{ModuleField}}, Visibility{ModuleReadings: true, ModuleJournals: true}},
		{"isti modul dodan i skriven ostaje skriven",
			&User{Duties: []Duty{duznost(RoleWaterGuard, true)}}, nil, nil,
			&UserModules{Shown: []string{ModuleAdmin}, Hidden: []string{ModuleAdmin, ModuleUsers}}, Visibility{ModuleField: true, ModuleReadings: true}},
		{"prazna iznimka ne mijenja ništa",
			&User{Duties: []Duty{duznost(RoleWaterGuard, true)}}, nil, nil, &UserModules{}, Visibility{ModuleField: true, ModuleReadings: true}},
	} {
		if dobio := ResolveModules(c.u, c.perms, c.pravila, c.iznimka); !reflect.DeepEqual(dobio, c.zeli) {
			t.Errorf("%s: %v, želi %v", c.ime, dobio.List(), c.zeli.List())
		}
	}

	bezRacuna := ResolveModules(nil, &UserPermissions{IsGlobalAdmin: true}, nil, &UserModules{Hidden: []string{ModuleField}})
	if bezRacuna != nil || !bezRacuna.Sees(ModuleAdmin) || !bezRacuna.Sees(ModuleField) {
		t.Errorf("bez računa: %v, želi prazan skup koji ništa ne skriva", bezRacuna)
	}
	if v := ResolveModules(&User{}, nil, nil, nil); v.Sees(ModuleAdmin) || !v.Sees(ModuleReadings) {
		t.Errorf("račun bez dužnosti: Administracija %v, Očitanja %v", v.Sees(ModuleAdmin), v.Sees(ModuleReadings))
	}
}
