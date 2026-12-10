package web

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"gocop/internal/arhiva"
	"gocop/internal/poslovi"
)

// IzgradiIznova gradi jednu letvu iz stabla arhive bez ikakvog uvoza. Treba
// kad se u stablu promijenilo nešto što nije niz, npr. novi redak u
// kvarovi.csv: letva tada nema što uvesti, a inače bi čekala noćnu gradnju.
// Gradnja je ista kao nakon „Upiši i izgradi”, a na kraju se pokaže bi li se
// izdanje promijenilo. Ništa se ne izdaje samo.
func (h *UvozHandler) IzgradiIznova(w http.ResponseWriter, r *http.Request) {
	d := h.pageData(r)
	if !h.samoGlobalni(d) {
		http.Error(w, "Letvu iznova gradi globalni administrator", http.StatusForbidden)
		return
	}
	if h.podaciDir() == "" {
		d.ErrorMessage = "Ovo računalo nema stablo s izvornim datotekama, pa letvu ne može izgraditi."
		h.pisi(w, d)
		return
	}
	letva := strings.TrimSpace(r.FormValue("letva"))
	if letva == "" {
		// Prazna letva bi u gradnji značila cijelu arhivu.
		d.ErrorMessage = "Upiši šifru letve koju treba izgraditi."
		h.pisi(w, d)
		return
	}
	if err := arhiva.ProvjeriLetvu(letva); err != nil {
		d.ErrorMessage = "Šifra letve nije ispravna: " + err.Error()
		h.pisi(w, d)
		return
	}
	korisnik := ""
	if d.CurrentUser != nil {
		korisnik = d.CurrentUser.ID.String()
	}
	p := h.poslovi.Pokreni("Izgradnja letve "+letva, korisnik,
		"/administracija/uvoz-niza?posao={id}", func(p *poslovi.Posao) error {
			izvj, err := h.izgradi(letva, p)
			if err != nil {
				return fmt.Errorf("gradnja letve nije uspjela: %w", err)
			}
			ishod := &ishodUvoza{Letva: letva, Sirotani: izvj.Sirotani}
			if h.izdavanjeRadi() {
				p.Korak("gledam bi li se izdanje promijenilo", 0, 0)
				if iz, err := h.izdaj(letva, true, io.Discard); err == nil {
					ishod.Izdanja = &iz
				} else {
					fmt.Fprintf(p, "\nizdanje se nije dalo provjeriti: %v\n", err)
				}
			}
			if izvj.Nizova == 0 {
				p.Zavrsi(fmt.Sprintf("Letva %s nema nijedan niz u stablu arhive; provjeri šifru.", letva), ishod)
				return nil
			}
			p.Zavrsi(fmt.Sprintf("%s je ponovno izgrađena.", letva), ishod)
			return nil
		})
	d.PosaoID, d.PosaoNaziv = p.ID, p.Naziv
	h.pisi(w, d)
}
