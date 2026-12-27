package models

import (
	"testing"
	"time"
)

func TestZadnjiSpremioIIstogSadrzaja(t *testing.T) {
	dan := time.Date(2026, 4, 10, 0, 0, 0, 0, Zagreb)
	kad := time.Date(2026, 4, 10, 8, 0, 0, 0, Zagreb)

	var tr TragPredaje
	if got := tr.ZadnjiSpremio(nil, "Ana Anić"); got != "Ana Anić" {
		t.Errorf("nacrt: %q", got)
	}
	tr.ZabiljeziPredaju(kad, &User{FullName: "Pero Perić"})
	if got := tr.ZadnjiSpremio(&kad, "Ana Anić"); got != "Pero Perić" {
		t.Errorf("predano: %q", got)
	}
	tr.Izmijenili = append(tr.Izmijenili, Izmjenitelj{ID: "1", Ime: "Marko Markić"})
	if got := tr.ZadnjiSpremio(&kad, "Ana Anić"); got != "Marko Markić" {
		t.Errorf("izmijenjeno: %q", got)
	}

	d1 := DnevnoIzvjesce{Dan: dan, Stadij: PhaseNormal, Sadrzaj: IzvjesceSadrzaj{Pregled: "A"}}
	d2 := d1
	if !d1.IstogSadrzaja(&d2) {
		t.Error("ista dnevna izvješća")
	}
	d2.Sadrzaj.Pregled = "B"
	if d1.IstogSadrzaja(&d2) {
		t.Error("različita dnevna izvješća")
	}

	s1 := SektorskoIzvjesce{Dan: dan, Sadrzaj: SektorskiSadrzaj{Napomena: "X"}}
	s2 := s1
	if !s1.IstogSadrzaja(&s2, nil) {
		t.Error("ista sektorska izvješća")
	}
	s2.Sadrzaj.Napomena = "Y"
	if s1.IstogSadrzaja(&s2, nil) {
		t.Error("različita sektorska izvješća")
	}
}
