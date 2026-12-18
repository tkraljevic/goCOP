package web

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"gocop/internal/arhiva"
	"gocop/internal/models"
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
	letva := strings.TrimSpace(r.FormValue("letva"))
	if poruka := h.zaprekaGradnji(letva); poruka != "" {
		d.ErrorMessage = poruka
		h.pisi(w, d)
		return
	}
	korisnik := ""
	if d.CurrentUser != nil {
		korisnik = d.CurrentUser.ID.String()
	}
	p := h.poslovi.Pokreni("Izgradnja letve "+letva, korisnik,
		"/administracija/uvoz-niza?posao={id}", h.posaoGradnje(letva))
	d.PosaoID, d.PosaoNaziv = p.ID, p.Naziv
	h.pisi(w, d)
}

// zaprekaGradnji javlja zašto se letva ne može graditi, ili prazno kad može.
func (h *UvozHandler) zaprekaGradnji(letva string) string {
	if h.podaciDir() == "" {
		return "Ovo računalo nema stablo s izvornim datotekama, pa letvu ne može izgraditi."
	}
	// Prazna letva bi u gradnji značila cijelu arhivu.
	if letva == "" {
		return "Upiši šifru letve koju treba izgraditi."
	}
	if err := arhiva.ProvjeriLetvu(letva); err != nil {
		return "Šifra letve nije ispravna: " + err.Error()
	}
	return ""
}

// posaoGradnje gradi letvu i probno gleda bi li se izdanje promijenilo.
func (h *UvozHandler) posaoGradnje(letva string) func(p *poslovi.Posao) error {
	return func(p *poslovi.Posao) error {
		izvj, err := h.izgradi(letva, p)
		if err != nil {
			return greskaGradnje(fmt.Errorf("gradnja letve nije uspjela: %w", err), izvj.CijeliUKvar)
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
		sazetak := fmt.Sprintf("%s je ponovno izgrađena.", letva) + CijeliUKvarRijecima(izvj.CijeliUKvar)
		if izvj.Nizova == 0 {
			sazetak = fmt.Sprintf("Letva %s nema nijedan niz u stablu arhive; provjeri šifru.", letva)
		}
		p.Zavrsi(sazetak, ishod)
		return nil
	}
}

// greskaGradnje je greška gradnje s rečenicom za svaki niz koji je gradnja
// premjestila u kvarove prije nego što je pala: niz je već maknut, a iduća
// gradnja ga više ne bi javila.
func greskaGradnje(err error, uKvaru []arhiva.NizUKvaru) error {
	if len(uKvaru) == 0 {
		return err
	}
	return fmt.Errorf("%w.%s", err, CijeliUKvarRijecima(uKvaru))
}

// CijeliUKvarRijecima je rečenica za svaki niz koji je gradnja cijeli
// premjestila u kvarove, jer mu popis kvarova odvaja sve retke. Svaka
// počinje razmakom, pa se dopisuje iza poruke o gradnji.
func CijeliUKvarRijecima(nizovi []arhiva.NizUKvaru) string {
	var b strings.Builder
	for _, n := range nizovi {
		fmt.Fprintf(&b, " Na letvi %s popis kvarova odvaja sve retke niza %s · %s · %s, pa je cijeli niz (%d %s) premješten među kvarove.",
			n.Letva, n.Izvor, n.Velicina, n.Vrsta, n.Zapisa, models.UzBrojHR(n.Zapisa, "zapis", "zapisa", "zapisa"))
	}
	return b.String()
}
