package models

import (
	"testing"
	"time"
)

// Pravo pisanja ide po dosegu dužnosti, ne po sektoru koji dužnost nosi:
// dužnost područja piše u području, dužnost dionica na dionicama, terenska
// dužnost bez dionica u cijelom području. Sektor i područje svake dužnosti
// ostaju za prikaz (SektoriDuznosti, PodrucjaDuznosti).
func TestPravoPisanjaPoDosegu(t *testing.T) {
	b := "B"
	p16 := 16
	tests := []struct {
		naziv    string
		d        Duty
		sektor   bool // AllowedSectors[B]
		podrucje bool // AllowedAreas[16]
		dionica  bool // AllowedSections[B.16.1]
	}{
		{"rukovoditelj sektora", Duty{Role: RoleSectorLeader, ScopeType: ScopeSector, SectorID: &b}, true, false, false},
		{"operater sa sektorom i područjem", Duty{Role: RoleOperator, ScopeType: ScopeSector, SectorID: &b, AreaID: &p16}, true, true, false},
		{"rukovoditelj područja", Duty{Role: RoleAreaLeader, ScopeType: ScopeArea, SectorID: &b, AreaID: &p16}, false, true, false},
		{"rukovoditelj dionice", Duty{Role: RoleSectionLeader, ScopeType: ScopeSection, SectorID: &b, AreaID: &p16, SectionCodes: "B.16.1"}, false, false, true},
		{"vodočuvar bez dionica", Duty{Role: RoleWaterGuard, ScopeType: ScopeArea, SectorID: &b, AreaID: &p16}, false, true, false},
		{"stari zapis dionice bez dionica", Duty{Role: RoleWaterGuard, ScopeType: ScopeSection, SectorID: &b, AreaID: &p16}, false, true, false},
		{"doseg iz uloge kad ga zapis nema", Duty{Role: RoleAreaLeader, SectorID: &b, AreaID: &p16}, false, true, false},
		{"preglednik ne piše", Duty{Role: RoleViewer, ScopeType: ScopeAll, SectorID: &b, AreaID: &p16}, false, false, false},
	}
	for _, tc := range tests {
		tc.d.IsActive = true
		p := NewUserPermissions(User{Duties: []Duty{tc.d}})
		if p.AllowedSectors["B"] != tc.sektor || p.AllowedAreas[16] != tc.podrucje || p.AllowedSections["B.16.1"] != tc.dionica {
			t.Errorf("%s: sektor %v područje %v dionica %v, želi %v %v %v", tc.naziv,
				p.AllowedSectors["B"], p.AllowedAreas[16], p.AllowedSections["B.16.1"], tc.sektor, tc.podrucje, tc.dionica)
		}
		if got := p.HasWriteAccess("B", 17, ""); got != tc.sektor {
			t.Errorf("%s: HasWriteAccess(B, 17) = %v, želi %v", tc.naziv, got, tc.sektor)
		}
		pise := tc.d.Role.Writes()
		if p.RadiUSektoru("B") != pise || p.RadiUPodrucju(16) != (pise && tc.d.AreaID != nil) {
			t.Errorf("%s: za prikaz sektor %v područje %v (piše %v)", tc.naziv, p.RadiUSektoru("B"), p.RadiUPodrucju(16), pise)
		}
	}

	// istekla dužnost ne daje ništa
	jucer := time.Now().Add(-time.Hour)
	p := NewUserPermissions(User{Duties: []Duty{{Role: RoleSectorLeader, ScopeType: ScopeSector, SectorID: &b, IsActive: true, ExpiresAt: &jucer}}})
	if p.AllowedSectors["B"] || p.RadiUSektoru("B") || len(p.SektoriRada()) != 0 {
		t.Error("istekla dužnost daje pravo pisanja ili sektor rada")
	}
}

// Dnevnik otvara pojedina dužnost, ne osoba: aktivna, neistekla, s ulogom
// koja čita dnevnik. Istekla ili neaktivna dužnost i uloga koja ne čita
// (gost, preglednik, skladištar) ne otvaraju ga ni kad osoba ima drugu
// valjanu dužnost.
func TestDuznostCitaVodocuvarskiDnevnik(t *testing.T) {
	sad := time.Now()
	jucer := sad.Add(-time.Hour)
	sutra := sad.Add(time.Hour)
	slucajevi := []struct {
		ime  string
		d    Duty
		cita bool
	}{
		{"rukovoditelj područja", Duty{IsActive: true, Role: RoleAreaLeader}, true},
		{"vodočuvar s budućim istekom", Duty{IsActive: true, Role: RoleWaterGuard, ExpiresAt: &sutra}, true},
		{"istekli rukovoditelj područja", Duty{IsActive: true, Role: RoleAreaLeader, ExpiresAt: &jucer}, false},
		{"neaktivni rukovoditelj područja", Duty{Role: RoleAreaLeader}, false},
		{"gost", Duty{IsActive: true, Role: RoleGuest}, false},
		{"preglednik", Duty{IsActive: true, Role: RoleViewer}, false},
		{"skladištar", Duty{IsActive: true, Role: RoleWarehouseKeeper}, false},
	}
	for _, s := range slucajevi {
		if got := s.d.CitaVodocuvarskiDnevnik(sad); got != s.cita {
			t.Errorf("%s: CitaVodocuvarskiDnevnik = %v, očekivano %v", s.ime, got, s.cita)
		}
	}
}

// Registre mijenjaju uprava i rukovoditelji u svom dosegu. Dežurni operater,
// skladištar, vodočuvar i izvođač u istom dosegu pišu, a registar samo
// gledaju (Odluke (25. 12. 2026.)).
func TestRegistreMijenjajuUpravaIRukovoditelji(t *testing.T) {
	b, c := "B", "C"
	p16, p34 := 16, 34
	uSektoru := func(r Role) Duty { return Duty{Role: r, ScopeType: ScopeSector, SectorID: &b, IsActive: true} }
	uPodrucju := func(r Role) Duty {
		return Duty{Role: r, ScopeType: ScopeArea, SectorID: &b, AreaID: &p16, IsActive: true}
	}
	naDionici := func(r Role) Duty {
		return Duty{Role: r, ScopeType: ScopeSection, SectorID: &b, AreaID: &p16, SectionCodes: "B.16.1", IsActive: true}
	}
	drugdje := Duty{Role: RoleSectorLeader, ScopeType: ScopeSector, SectorID: &c, IsActive: true}
	dionicaBezPopisa := Duty{Role: RoleSectionDeputy, ScopeType: ScopeSection, SectorID: &b, AreaID: &p34, IsActive: true}
	for _, s := range []struct {
		ime       string
		duznosti  []Duty
		podrucje  bool // MijenjaRegistar("B", 16)
		dionica   bool // MijenjaRegistarDionice("B.16.1")
		bilogdje  bool // MijenjaRegistarIgdje
		pisePodr  bool // HasWriteAccess("B", 16, "")
		piseDion  bool // HasWriteAccess("", 0, "B.16.1")
		podrucj34 bool // MijenjaRegistar("", 34)
	}{
		{"rukovoditelj sektora", []Duty{uSektoru(RoleSectorLeader)}, true, false, true, true, false, false},
		{"voditelj COP-a", []Duty{uSektoru(RoleCopLeader)}, true, false, true, true, false, false},
		{"rukovoditelj područja", []Duty{uPodrucju(RoleAreaLeader)}, true, false, true, true, false, false},
		{"rukovoditelj dionice", []Duty{naDionici(RoleSectionLeader)}, false, true, false, false, true, false},
		{"zamjenik rukovoditelja dionice", []Duty{naDionici(RoleSectionDeputy)}, false, true, false, false, true, false},
		{"zamjenik bez popisa dionica", []Duty{dionicaBezPopisa}, false, false, true, false, false, true},
		{"dežurni operater", []Duty{uSektoru(RoleOperator)}, false, false, false, true, false, false},
		{"skladištar", []Duty{uPodrucju(RoleWarehouseKeeper)}, false, false, false, true, false, false},
		{"vodočuvar dionice", []Duty{naDionici(RoleWaterGuard)}, false, false, false, false, true, false},
		{"rukovoditelj obrane izvođača", []Duty{uPodrucju(RoleContractorAreaLeader)}, false, false, false, true, false, false},
		{"gost", []Duty{uSektoru(RoleGuest)}, false, false, false, false, false, false},
		{"skladištar koji vodi dionicu", []Duty{uPodrucju(RoleWarehouseKeeper), naDionici(RoleSectionLeader)}, false, true, false, true, true, false},
		{"dežurni operater, a drugi sektor vodi", []Duty{uSektoru(RoleOperator), drugdje}, false, false, true, true, false, false},
	} {
		p := NewUserPermissions(User{Duties: s.duznosti})
		if got := p.MijenjaRegistar("B", 16); got != s.podrucje {
			t.Errorf("%s: registar područja 16 = %v", s.ime, got)
		}
		if got := p.MijenjaRegistarDionice("B.16.1"); got != s.dionica {
			t.Errorf("%s: registar dionice = %v", s.ime, got)
		}
		if got := p.MijenjaRegistarIgdje(); got != s.bilogdje {
			t.Errorf("%s: registar igdje = %v", s.ime, got)
		}
		if got := p.MijenjaRegistar("", 34); got != s.podrucj34 {
			t.Errorf("%s: registar područja 34 = %v", s.ime, got)
		}
		if p.HasWriteAccess("B", 16, "") != s.pisePodr || p.HasWriteAccess("", 0, "B.16.1") != s.piseDion {
			t.Errorf("%s: pravo upisa se promijenilo", s.ime)
		}
	}
	admin := NewUserPermissions(User{IsGlobalAdmin: true})
	if !admin.MijenjaRegistar("B", 16) || !admin.MijenjaRegistarIgdje() {
		t.Error("globalni administrator ne mijenja registar")
	}
	var nitko *UserPermissions
	if nitko.MijenjaRegistar("B", 16) || nitko.MijenjaRegistarDionice("B.16.1") || nitko.MijenjaRegistarIgdje() {
		t.Error("bez prijave se registar ne mijenja")
	}
}
