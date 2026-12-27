package main

import (
	"testing"

	"gocop/internal/importer/ugovor"
)

// Ispis uvoza ugovora za svaku lokaciju kaže što je odlučeno.
func TestRedakLokacijeUgovora(t *testing.T) {
	l := ugovor.Location{Seq: "1.2", Name: "Bistrac"}
	pocetak := `    1.2    "Bistrac"                                     → `
	for _, c := range []struct {
		status string
		m      ugovor.Match
		zelim  string
	}{
		{"postoji   ", ugovor.Match{Status: ugovor.StatusExisting, Display: "potok Bistrac", Code: "potok-bistrac"}, "potok Bistrac (potok-bistrac)"},
		{"zadržano  ", ugovor.Match{Status: ugovor.StatusKept, Display: "potok Bistrac", Code: "potok-bistrac", ImportChoice: "nova voda"},
			"potok Bistrac (potok-bistrac) [zadržana postojeća veza; uvoz bi izabrao: nova voda]"},
		{"NOVO      ", ugovor.Match{Status: ugovor.StatusNew}, "voda se dodaje u registar"},
		{"NOVO      ", ugovor.Match{Status: ugovor.StatusNew, Structure: true}, "nasip se dodaje u registar"},
		{"DVOZNAČNO ", ugovor.Match{Status: ugovor.StatusAmbiguous, Options: []string{"kanal A", "kanal B"}}, "kanal A; kanal B"},
	} {
		c.m.Location = l
		if got, want := redakLokacije(c.m), "  "+c.status+pocetak[3:]+c.zelim; got != want {
			t.Errorf("%s:\n dobiveno %q\n želim    %q", c.m.Status, got, want)
		}
	}
}
