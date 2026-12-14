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
	if n := napomenaVode("stara", []letvaUzSazetak{l("p-6", "Stara Ravnica"), l("p-7", "Stara Ravnica"), l("p-8", "Stara Brdska")}); n !=
		"Nijedna od 3 letve nije na vodi koja se zove točno „stara”: sve su na drugim vodama (Stara Ravnica, Stara Brdska). Broj letava nije broj mjesta za protok." {
		t.Errorf("nijedna na samoj vodi: %q", n)
	}
	for kod, want := range map[string]string{
		"p-6":   "Jedina letva nije na samoj vodi „stara”, nego na vodi Stara Ravnica.",
		"gvb-6": "Jedina letva nije na samoj vodi „stara”, nego na akumulaciji.",
		"he-6":  "Jedina letva nije na samoj vodi „stara”, nego kod elektrane.",
	} {
		voda := "Stara"
		if kod == "p-6" {
			voda = "Stara Ravnica"
		}
		if n := napomenaVode("stara", []letvaUzSazetak{l(kod, voda)}); n != want+" Broj letava nije broj mjesta za protok." {
			t.Errorf("jedna letva %s: %q", kod, n)
		}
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
