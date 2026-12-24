package web

import (
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Obrazac zahvata nudi obrane koje traju, a završenu dok na terenu uz nju
// još stoji roba: inače se ta roba ne bi mogla ni isprazniti ni vratiti.
func TestObraneObrascaZahvata(t *testing.T) {
	o := novaOkolinaSredstava(t)
	naslovi := func() string {
		out := ""
		for _, j := range o.h.obraneObrasca(t.Context(), "B") {
			out += j.Title + "; "
		}
		return out
	}
	if n := naslovi(); n != "Dnevnik COP-a, travanj 2025.; " {
		t.Errorf("bez robe na terenu: %s", n)
	}
	var zavrsena string
	if err := o.baza.QueryRow(`SELECT id FROM journals WHERE title = 'Dnevnik COP-a, ožujak 2025.'`).Scan(&zavrsena); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewMtsRepository(o.baza, ledger.New(o.baza, "test"))
	red := models.Promet{Datum: time.Now(), VrstaID: "lopata", Kolicina: 2, Vrsta: models.PrometIzdano, Sektor: "B", AreaID: 34, JournalID: zavrsena}
	if err := repo.SavePromet(t.Context(), []models.Promet{red}); err != nil {
		t.Fatal(err)
	}
	if n := len(o.h.obraneObrasca(t.Context(), "B")); n != 2 {
		t.Errorf("s robom završene obrane nudi se obrana: %d, a treba 2", n)
	}
	if err := o.baza.Close(); err != nil {
		t.Fatal(err)
	}
	if sve := o.h.obraneObrasca(t.Context(), "B"); sve != nil {
		t.Errorf("bez baze: %v", sve)
	}
	if sve := (&MtsHandler{}).obraneObrasca(t.Context(), "B"); sve != nil {
		t.Errorf("bez dnevnika: %v", sve)
	}
}
