package models

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// Oznaka kvara traži letvu i početak do sada; kraj ne smije biti prije
// početka, a razlog nije obavezan, ali je kratak.
func TestProvjeraOznakeKvara(t *testing.T) {
	sada := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	prije := sada.Add(-time.Hour)
	for _, s := range []struct {
		k   KvarUredjaja
		err error
	}{
		{KvarUredjaja{Letva: "  ", Od: prije}, ErrLetvaKvara},
		{KvarUredjaja{Letva: "x"}, ErrPocetakKvara},
		{KvarUredjaja{Letva: "x", Od: sada.Add(time.Minute)}, ErrKvarUBuducnosti},
		{KvarUredjaja{Letva: "x", Od: prije, Do: &prije}, nil},
		{KvarUredjaja{Letva: "x", Od: sada, Do: &prije}, ErrKrajKvara},
		{KvarUredjaja{Letva: "x", Od: prije, Razlog: strings.Repeat("ž", NajduziRazlogKvara+1)}, ErrDugRazlogKvara},
	} {
		if err := s.k.Provjeri(sada); !errors.Is(err, s.err) {
			t.Errorf("%+v: %v, treba %v", s.k, err, s.err)
		}
	}
	k := KvarUredjaja{Letva: " izmisljena ", Od: prije, Razlog: " ne javlja se "}
	if err := k.Provjeri(sada); err != nil || k.Letva != "izmisljena" || k.Razlog != "ne javlja se" || !k.Aktivan() {
		t.Errorf("ispravna %+v %v", k, err)
	}
	k.Do = &sada
	if k.Aktivan() {
		t.Error("zatvorena je aktivna")
	}
}
