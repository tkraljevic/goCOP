package pomocnik

import (
	"strings"
	"testing"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Na vodi Ravnica su dvije letve, jedna na Staroj Ravnici, jedna
// akumulacija i jedna kod elektrane: napomena kaže dvije od pet i koje su
// ostale, s imenom vode kako je u registru. Spominje se samo ono čega ima.
// Kad su sve na samoj vodi ili filtra vode nema, napomene nema.
func TestNapomenaVode(t *testing.T) {
	l := func(kod, voda string) letvaUzSazetak {
		return letvaUzSazetak{st: models.Station{Code: kod, Watercourse: voda}}
	}
	letve := []letvaUzSazetak{l("p-1", "Ravnica"), l("p-2", "Ravnica "), l("p-3", "Stara Ravnica"),
		l("gvb-4", "Ravnica"), l("he-5", "Ravnica")}
	if n := napomenaVode("ravnica", letve); n != "Na samoj vodi Ravnica je 2 od 5 letava; ostale su na drugim vodama (Stara Ravnica), "+
		"akumulacije ili letve kod elektrana. Broj letava nije broj mjesta za protok." {
		t.Errorf("napomena %q", n)
	}
	k := " Broj letava nije broj mjesta za protok."
	for _, c := range []struct {
		upit  string
		letve []letvaUzSazetak
		want  string
	}{
		{"Stara Drava", []letvaUzSazetak{l("p-6", "Stara Drava (Bilje)"), l("p-7", "Stara Drava (Bilje)"), l("p-8", "Stara Drava – Repnjak")},
			"Na vodi koja se zove točno „Stara Drava” nema letve. Pronađene su 3 letve, na vodama Stara Drava (Bilje) i Stara Drava – Repnjak."},
		{"Stara", []letvaUzSazetak{l("p-6", "Stara Ravnica")},
			"Na vodi koja se zove točno „Stara” nema letve. Pronađena je jedna letva, na vodi Stara Ravnica."},
		{"Stara", []letvaUzSazetak{{st: models.Station{Code: "gvb-6", Name: "Jezero Stara", Watercourse: "Stara"}}},
			"Na vodi koja se zove točno „Stara” nema letve. Pronađena je jedna letva, na akumulaciji Jezero Stara."},
		{"Stara", []letvaUzSazetak{{st: models.Station{Code: "he-6", Name: "HE Stara", Watercourse: "Stara"}}},
			"Na vodi koja se zove točno „Stara” nema letve. Pronađena je jedna letva, kod elektrane HE Stara."},
		{"Stara", []letvaUzSazetak{{st: models.Station{Code: "he-6", Name: "HE Stara", Watercourse: "Stara"}},
			{st: models.Station{Code: "gvb-6", Name: "Jezero Stara", Watercourse: "Stara"}}},
			"Na vodi koja se zove točno „Stara” nema letve. Pronađene su 2 letve, na akumulaciji Jezero Stara, kod elektrane HE Stara."},
		{"Brdo", []letvaUzSazetak{l("p-1", "Ravnica"), l("p-2", "Ravnica"), l("p-3", "Ravnica"), l("p-4", "Ravnica"), l("p-5", "Gaj"),
			{st: models.Station{Code: "he-6", Name: "HE Brdo"}}, {st: models.Station{Code: "he-7", Name: "HE Gaj"}}},
			"Na vodi koja se zove točno „Brdo” nema letve. Pronađeno je 7 letava, na vodama Ravnica i Gaj, kod elektrana HE Brdo i HE Gaj."},
	} {
		if n := napomenaVode(c.upit, c.letve); n != c.want+k {
			t.Errorf("%s: %q", c.upit, n)
		}
	}
	if s := nabrojiI([]string{"Ravnica", "Gaj", "Lipa"}); s != "Ravnica, Gaj i Lipa" {
		t.Errorf("tri vode: %q", s)
	}
	if s := pronadjeneLetve(21); s != "Pronađena je 21 letva" {
		t.Errorf("21: %q", s)
	}
	if n := napomenaVode("Ravnica", letve[:2]); n != "" {
		t.Errorf("sve na vodi, a napomena %q", n)
	}
	if n := napomenaVode(" ", letve); n != "" {
		t.Errorf("bez vode, a napomena %q", n)
	}
	if n := napomenaVode("Ravnica", letve[:3]); !strings.Contains(n, "ostale su na drugim vodama (Stara Ravnica).") {
		t.Errorf("samo druga voda: %q", n)
	}
	if n := napomenaVode("Ravnica", []letvaUzSazetak{l("p-1", "Ravnica"), l("gvb-4", "Ravnica")}); !strings.Contains(n, "; ostale su akumulacije.") {
		t.Errorf("samo akumulacija: %q", n)
	}
	if n := napomenaVode("Ravnica", []letvaUzSazetak{l("p-1", "Ravnica"), l("he-5", "Ravnica")}); !strings.Contains(n, "; ostale su letve kod elektrana.") ||
		strings.Contains(n, "akumulacij") {
		t.Errorf("samo elektrana: %q", n)
	}
}

// water_note stiže u odgovor list_stations: uz akumulaciju na vodi Ravna
// i upit malim slovima napomena nosi ime iz registra
func TestListStationsNapomenaVode(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	o.letva(t, repository.NewStationRepository(o.baza, ledger.New(o.baza, "cvor-p")),
		models.Station{Code: "gvb-ravna", Name: "Jezero Ravna", Watercourse: "Ravna"}, "")
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())
	l := pozovi[OdgovorLetava](t, s, k, "list_stations", `{"water":"ravna"}`)
	if l.WaterNote != "Na samoj vodi Ravna je 2 od 3 letve; ostale su akumulacije. Broj letava nije broj mjesta za protok." {
		t.Errorf("water_note %q (%d letava)", l.WaterNote, l.Total)
	}
	if l := pozovi[OdgovorLetava](t, s, k, "list_stations", `{"water":"Tiha"}`); l.WaterNote != "" {
		t.Errorf("sve na vodi, a water_note %q", l.WaterNote)
	}
}
