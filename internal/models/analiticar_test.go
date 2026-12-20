package models

import (
	"reflect"
	"testing"
)

// Analitičar može sve što i gost, ništa više (Odluke (20. 12. 2026.)): ne
// upisuje, ne upravlja, dodjeljuje se s iste razine i vidi iste module.
// Paket za analizu i opis modela pušta web, ne prava upisa.
func TestAnaliticarGledaKaoGost(t *testing.T) {
	a := RoleAnalyst
	if !a.Poznata() || a.Writes() {
		t.Errorf("Poznata = %v, Writes = %v", a.Poznata(), a.Writes())
	}
	if a.Rank() != RoleGuest.Rank() || a.RazinaUprave() != 0 || a.NaturalScope() != ScopeAll {
		t.Errorf("Rank %d, RazinaUprave %d, doseg %s", a.Rank(), a.RazinaUprave(), a.NaturalScope())
	}
	if a.GroupLabel() != RoleGroupGuest || a.DefaultLabel() != "Analitičar" {
		t.Errorf("skupina %q, naziv %q", a.GroupLabel(), a.DefaultLabel())
	}
	if !reflect.DeepEqual(DefaultModules(a), DefaultModules(RoleGuest)) {
		t.Errorf("moduli %v, gost %v", DefaultModules(a), DefaultModules(RoleGuest))
	}
	sektor, podrucje := "B", 16
	p := NewUserPermissions(User{Duties: []Duty{{Role: a, IsActive: true, SectorID: &sektor, AreaID: &podrucje}}})
	if p.UpisujeIgdje() || p.Upravlja() || p.HasWriteAccess(sektor, podrucje, "") {
		t.Errorf("analitičar piše ili upravlja: %+v", p)
	}
}

// Uloga koju program ne zna (stigla razmjenom s novijeg računala) vidi zadano
// što i gost. Prije je dobivala sve osim administracije, pa bi analitičar na
// starijem računalu vidio dokumente i imenik. Pravilo za tu ulogu, kad
// stigne razmjenom, i dalje vrijedi prije zadanog.
func TestNepoznataUlogaVidiKaoGost(t *testing.T) {
	for _, r := range []Role{"NOVA_ULOGA", ""} {
		if !reflect.DeepEqual(DefaultModules(r), DefaultModules(RoleGuest)) {
			t.Errorf("%q: moduli %v", r, DefaultModules(r))
		}
	}
	u := &User{Duties: []Duty{{Role: "NOVA_ULOGA", IsActive: true}}}
	if v := ResolveModules(u, NewUserPermissions(*u), nil, nil); v.Sees(ModuleJournals) || v.Sees(ModuleUsers) || !v.Sees(ModuleReadings) {
		t.Errorf("nepoznata uloga bez pravila: %v", v.List())
	}
	pravila := map[string][]string{"NOVA_ULOGA": {ModuleReadings}}
	if v := ResolveModules(u, NewUserPermissions(*u), pravila, nil); !reflect.DeepEqual(v.List(), []string{ModuleReadings}) {
		t.Errorf("nepoznata uloga s pravilom: %v", v.List())
	}
}
