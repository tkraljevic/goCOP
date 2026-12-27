package peers

// Članstvo i opoziv vrijede pri uparivanju samo uz potpis ove mreže, za pravo
// ime i pravi ključ. Imena su izmišljena.

import (
	"slices"
	"testing"
	"time"

	"gocop/internal/razmjena"
)

// Računalo je već član samo kad pokaže valjano članstvo ove mreže za ime i
// ključ s kojima se javilo
func TestPokazanoClanstvoSeProvjerava(t *testing.T) {
	a, druga := rubnaMreza(t, "ured-a"), rubnaMreza(t, "ured-d")
	b, c := rubniCvor(t, "ured-b"), rubniCvor(t, "ured-c")
	valjano := primiIzravno(t, a, b)
	tudje, err := druga.izdajClanstvo(ctxRub, "ured-b", b.javni())
	if err != nil {
		t.Fatal(err)
	}
	mijenjano := valjano
	mijenjano.ExpiresAt = valjano.ExpiresAt.Add(time.Hour)
	for _, x := range []struct {
		ime, id string
		m       *razmjena.Membership
		kod     *Service
		treba   bool
	}{
		{"valjano", "ured-b", &valjano, b, true},
		{"bez članstva", "ured-b", nil, b, false},
		{"pod drugim imenom", "ured-c", &valjano, b, false},
		{"s drugim ključem", "ured-b", &valjano, c, false},
		{"druge mreže", "ured-b", &tudje, b, false},
		{"mijenjano", "ured-b", &mijenjano, b, false},
	} {
		if ima := a.pokazaoClanstvo(ctxRub, welcomePack{Mine: x.m}, x.id, x.kod.javni()); ima != x.treba {
			t.Errorf("članstvo %s: %v", x.ime, ima)
		}
	}
	if rubniCvor(t, "ured-e").pokazaoClanstvo(ctxRub, welcomePack{Mine: &valjano}, "ured-b", b.javni()) {
		t.Error("računalo bez mreže priznalo je članstvo")
	}
}

// Pri prijemu se broje samo opozivi koje je potpisao ključ mreže ili ovo
// računalo. Isti opoziv stiže iz tablice i iz knjige.
func TestOpoziviPrijemaSamoValjanogPotpisa(t *testing.T) {
	a := rubnaMreza(t, "ured-a")
	b, c := rubniCvor(t, "ured-b"), rubniCvor(t, "ured-c")
	broj := func(treba int) {
		t.Helper()
		if op, err := a.opoziviPrijema(ctxRub, b.javni()); err != nil || len(slices.Compact(op)) != treba {
			t.Errorf("opozivi: %v (%v), a treba %d", op, err, treba)
		}
	}
	zapisiOpozivKljucem(t, a, c.node.key, OpozivClanstva, "ured-b", b.node.PublicKey(), time.Now().Add(-time.Hour))
	broj(0)
	zapisiOpozivKljucem(t, a, a.node.key, OpozivClanstva, "ured-b", b.node.PublicKey(), time.Now())
	broj(1)
}

// Zapisano članstvo predaje se ponovno samo istom ključu; računalo s novim
// ključem dobiva novo
func TestClanstvoZaPrijemPoKljucu(t *testing.T) {
	a := rubnaMreza(t, "ured-a")
	b, noviKljuc := rubniCvor(t, "ured-b"), rubniCvor(t, "ured-b")
	staro := primiIzravno(t, a, b)
	if m, novo, err := a.clanstvoZaPrijem(ctxRub, "ured-b", b.javni()); err != nil || novo || m.Signature != staro.Signature {
		t.Errorf("isti ključ: novo %v (%v)", novo, err)
	}
	if m, novo, err := a.clanstvoZaPrijem(ctxRub, "ured-b", noviKljuc.javni()); err != nil || !novo || m.DeviceKey != noviKljuc.node.PublicKey() {
		t.Errorf("novi ključ: novo %v, članstvo za %s (%v)", novo, m.DeviceKey, err)
	}
}

// Članstvo dobiveno pri uparivanju zamjenjuje vlastito samo kad je novije
func TestVlastitoClanstvoSamoNovije(t *testing.T) {
	a, b := rubnaMreza(t, "ured-a"), rubniCvor(t, "ured-b")
	sada := time.Now()
	izdano := func(od time.Time) razmjena.Membership {
		t.Helper()
		m, err := a.network.AdmitOd("ured-b", b.javni(), "ured-a", od, MembershipValidity)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	primiIzravno(t, a, b)
	ranije, novije := izdano(sada.Add(-48*time.Hour)), izdano(sada.Add(2*time.Second))
	prije := clanstvoKod(t, b, "ured-b")
	b.spremiNovijeVlastito(ctxRub, a.network.Public, ranije)
	if ima := clanstvoKod(t, b, "ured-b"); ima.Signature != prije.Signature {
		t.Error("ranije članstvo zamijenilo je novije")
	}
	b.spremiNovijeVlastito(ctxRub, a.network.Public, novije)
	if ima := clanstvoKod(t, b, "ured-b"); ima.Signature != novije.Signature {
		t.Error("novije članstvo nije zapisano")
	}
}
