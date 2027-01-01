package peers

import (
	"testing"
	"time"
)

// opozivObnove: na računalo s stigne opoziv koji je računalo ured-vukovar samo
// napisalo za obnovu c-a izdanu tog dana, kad je to bilo (u danima od danas)
func (pc povijestClana) opozivObnove(s *Service, vrsta string, izdana, kad float64) {
	pc.t.Helper()
	primiOpoziv(pc.t, s, Opoziv{Vrsta: vrsta, NodeID: pc.c.node.ID, PublicKey: pc.c.node.PublicKey(), IssuedAt: odDanas(izdana).UTC().Truncate(time.Second),
		OpozvanoAt: odDanas(kad).UTC().Truncate(time.Second), Opozvao: pc.p.node.ID}.Potpisi(pc.a.network.Private()))
}

// Opoziv stigne na p preko posrednika, a da je a opozvano računalo u
// međuvremenu ponovno primio p ne zna i opozove svoju obnovu, izdanu poslije
// toga. Pristup se ne vraća sam, a na računalu koje ga je primilo piše da ga
// treba ponovno primiti, dok se to ne učini.
func TestPrimanjePokrivenoOpozivomObnoveSeJavlja(t *testing.T) {
	sc := sKljucem(t)
	a, p, c, d := sc.a, sc.p, sc.c, sc.d
	sc.opozovi(t, a)
	moraRazmijeniti(t, a, d)
	pet := time.Now().Add(-5 * time.Second)
	m2 := potpisanoClanstvo(t, a.network.Private(), c.node.ID, c.javni(), pet, pet.Add(MembershipValidity))
	if err := a.saveMembership(ctxRub, m2); err != nil {
		t.Fatal(err)
	}
	a.zapamtiPrimanje(ctxRub, m2.DeviceKey, m2.IssuedAt, OpozivClanstva)
	if _, err := p.ObnoviClana(ctxRub, c.node.ID); err != nil {
		t.Fatal(err)
	}
	p.satOpoziva = func() time.Time { return time.Now().Add(5 * time.Second) }
	moraRazmijeniti(t, d, p)
	if n := brojOpoziva(t, p, c); n != 4 {
		t.Fatalf("p zna opoziva: %d", n)
	}
	for range 2 {
		moraRazmijeniti(t, a, p)
		moraRazmijeniti(t, p, d)
	}
	for _, s := range []*Service{a, p, d} {
		if pusta(t, s, c) {
			t.Errorf("%s pušta računalo koje treba ponovno primiti", s.node.ID)
		}
	}
	saljeUpozorenje(t, a, UpozorenjePrimanjeOpozvano, c.node.ID)
	for _, s := range []*Service{p, d} {
		saljeUpozorenje(t, s, UpozorenjePrimanjeOpozvano)
	}
	primiPonovno(t, a, c)
	moraRazmijeniti(t, a, p)
	moraRazmijeniti(t, a, d)
	for _, s := range []*Service{a, p, d} {
		if !pusta(t, s, c) {
			t.Errorf("%s ne pušta ponovno primljeno računalo", s.node.ID)
		}
		saljeUpozorenje(t, s, UpozorenjePrimanjeOpozvano)
	}
}

// Upozorenje stoji samo dok je opoziv obnove jedini razlog i najviše 30 dana
func TestPrimanjePokrivenoOpozivomKadSeNeJavlja(t *testing.T) {
	for ime, sl := range map[string]struct {
		opozovi func(pc povijestClana)
		primio  bool
		javlja  bool
	}{
		"opoziv obnove":         {func(pc povijestClana) { pc.opozivObnove(pc.a, OpozivClanstva, -40, -3) }, true, true},
		"prije više od 30 dana": {func(pc povijestClana) { pc.opozivObnove(pc.a, OpozivClanstva, -40, -31) }, true, false},
		"ovdje nije primljeno":  {func(pc povijestClana) { pc.opozivObnove(pc.a, OpozivClanstva, -40, -3) }, false, false},
		"ni opoziv se ne zna": {func(pc povijestClana) {
			if _, err := pc.a.db.Exec(`DELETE FROM opozivi; DELETE FROM record_versions WHERE entity = 'opozivi'`); err != nil {
				pc.t.Fatal(err)
			}
			pc.opozivObnove(pc.a, OpozivClanstva, -40, -3)
		}, false, false},
		"opozvana samo obnova": {func(pc povijestClana) { // opozvano -45, a p ga je obnovio -40
			primiOpoziv(pc.t, pc.a, opozivKljuca(pc.a.network.Private(), pc.c.node.ID, pc.c.javni(), odDanas(-45)))
			primiVerzijuClanstva(pc.t, pc.a, pc.p.node.ID, pc.c.node.ID, pc.clanstvo(-40), false)
			pc.opozivObnove(pc.a, OpozivClanstva, -40, -3)
		}, true, false},
		"i svjesno opozvano": {func(pc povijestClana) {
			pc.opozivObnove(pc.a, OpozivClanstva, -40, -3)
			primiOpoziv(pc.t, pc.a, opozivKljuca(pc.a.network.Private(), pc.c.node.ID, pc.c.javni(), odDanas(-2)))
		}, true, false},
	} {
		t.Run(ime, func(t *testing.T) {
			pc := bezPovijesti(t)
			if _, err := pc.a.db.Exec(`DELETE FROM svjesna_primanja`); err != nil {
				t.Fatal(err)
			}
			primiOpoziv(t, pc.a, opozivKljuca(pc.a.network.Private(), pc.c.node.ID, pc.c.javni(), odDanas(-60)))
			m := pc.clanstvo(-50)
			if err := pc.a.saveMembership(ctxRub, m); err != nil {
				t.Fatal(err)
			}
			if sl.primio {
				pc.a.zapamtiPrimanje(ctxRub, m.DeviceKey, m.IssuedAt, OpozivClanstva)
			}
			saljeUpozorenje(t, pc.a, UpozorenjePrimanjeOpozvano)
			sl.opozovi(pc)
			if sl.javlja {
				saljeUpozorenje(t, pc.a, UpozorenjePrimanjeOpozvano, pc.c.node.ID)
			} else {
				saljeUpozorenje(t, pc.a, UpozorenjePrimanjeOpozvano)
			}
		})
	}
}

// Isto za ovlast za primanje danu na ovom računalu, dok se ne da ponovno
func TestDanaOvlastPokrivenaOpozivomSeJavlja(t *testing.T) {
	sc := sKljucem(t)
	pc := povijestClana{t: t, a: sc.a, p: sc.p, c: sc.c}
	o := potpisanaOvlast(t, pc.a.network.Private(), pc.c.node.ID, pc.c.javni(), odDanas(-50), odDanas(600))
	if err := pc.a.saveOvlast(ctxRub, o); err != nil {
		t.Fatal(err)
	}
	pc.a.zapamtiPrimanje(ctxRub, o.DeviceKey, o.IssuedAt, OpozivOvlasti)
	pc.opozivObnove(pc.a, OpozivOvlasti, -40, -3)
	saljeUpozorenje(t, pc.a, UpozorenjeDanaOvlastOpozvana, pc.c.node.ID)
	saljeUpozorenje(t, pc.a, UpozorenjePrimanjeOpozvano)
	if _, err := pc.a.IzdajOvlast(ctxRub, pc.c.node.ID); err != nil {
		t.Fatal(err)
	}
	saljeUpozorenje(t, pc.a, UpozorenjeDanaOvlastOpozvana)
}
