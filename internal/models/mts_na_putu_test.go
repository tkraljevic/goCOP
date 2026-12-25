package models

import "testing"

// Redak slanja ide na put samo kad skida i ima odredište; stari potezi bez
// odredišta i redci s plusom nisu na putu.
func TestPrometNaPutu(t *testing.T) {
	for _, k := range []struct {
		p      Promet
		naPutu bool
	}{
		{Promet{Kolicina: -5, PremaSkladisteID: "sava"}, true},
		{Promet{Kolicina: -5, PremaAreaID: 34}, true},
		{Promet{Kolicina: -5}, false},
		{Promet{Kolicina: 5, PremaSkladisteID: "sava"}, false},
	} {
		if k.p.IdeNaPut() != k.naPutu {
			t.Errorf("%+v: na put %v", k.p, !k.naPutu)
		}
	}
	sl := Promet{Kolicina: -400, PremaAreaID: 34, PremaSectionCode: "B.34.1", PremaStructureID: "nasip", PremaMjesto: "kod ustave"}
	if m := sl.PremaTerenu(); m.Kljuc() != "34|B.34.1|nasip|kod ustave" {
		t.Errorf("odredište na terenu: %+v", m)
	}
	if v := (Posiljka{Slanje: sl, Zaprimljeno: 430}).Visak(); v != 30 {
		t.Errorf("višak %v, a zaprimljeno je 30 više od poslanog", v)
	}
	if n := (Posiljka{Slanje: sl, Zaprimljeno: 380}).NaPutu(); n != 20 {
		t.Errorf("na putu: %v", n)
	}
}

// Odredište slanja za prikaz: ime skladišta ili mjesto na terenu
func TestPremaNaziv(t *testing.T) {
	for _, k := range []struct {
		p    Promet
		want string
	}{
		{Promet{PremaSkladisteID: "sava", PremaSkladisteNaziv: "Skladište Sava"}, "Skladište Sava"},
		{Promet{PremaSkladisteID: "sava"}, "skladište"},
		{Promet{PremaAreaID: 34, PremaAreaName: "Drava i Dunav", PremaSectionCode: "B.34.1", PremaMjesto: "kod ustave"}, "teren · BP 34 Drava i Dunav · B.34.1 · kod ustave"},
	} {
		if got := k.p.PremaNaziv(); got != k.want {
			t.Errorf("%+v: %q, očekivano %q", k.p, got, k.want)
		}
	}
}

// Oznaka usklađenja mora ostati ista: po njoj računala prepoznaju isti redak
func TestIDUskladjenja(t *testing.T) {
	if id := IDUskladjenja("popis-1", "lopata", OblikOsnovni); id != "855fec3c-eff4-53ac-bce6-d562d9a69e95" {
		t.Errorf("oznaka usklađenja: %s", id)
	}
	if IDUskladjenja("p", "vreca", OblikPrazno) == IDUskladjenja("p", "vreca", OblikPunjeno) {
		t.Error("dva oblika imaju istu oznaku")
	}
	if IDUskladjenja("p", "vreca", OblikPrazno) != IDUskladjenja("p", "vreca", OblikOsnovni) {
		t.Error("prazno i bez oblika moraju biti isti redak")
	}
}
