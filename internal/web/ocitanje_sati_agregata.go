package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"gocop/internal/models"
)

// poljeSati je ime polja sa satima rada agregata u obrascu očitanja; agregati
// se broje od 1
func poljeSati(broj int) string { return "ag_hours_" + strconv.Itoa(broj) }

// poljaSati su imena polja sa satima rada svih agregata koje obrazac prima
func poljaSati() []string {
	out := make([]string, models.NajviseAgregata)
	for i := range out {
		out[i] = poljeSati(i + 1)
	}
	return out
}

// satiIzObrasca čita sate rada agregata; agregat bez broja nema upisanih sati
func satiIzObrasca(r *http.Request, rd *models.Reading) error {
	sati := make([]*int, models.NajviseAgregata)
	for i, polje := range poljaSati() {
		var err error
		if sati[i], err = parseOptionalInt(r.FormValue(polje)); err != nil {
			return fmt.Errorf("agregat %d: %w", i+1, err)
		}
	}
	rd.PostaviSateAgregata(sati)
	return nil
}

// dopuniSate zadržava stare sate rada agregata čije polje obrazac nije
// poslao; polje poslano prazno ostaje prazno
func dopuniSate(polja url.Values, rd, staro *models.Reading) {
	novi, stari := rd.SatiAgregata(), staro.SatiAgregata()
	sati := make([]*int, max(len(novi), len(stari)))
	copy(sati, novi)
	for i, v := range stari {
		if !polja.Has(poljeSati(i + 1)) {
			sati[i] = v
		}
	}
	rd.PostaviSateAgregata(sati)
}

// agregatiObrasca su polja za sate rada agregata u obrascu očitanja: na crpnoj
// stanici onoliko koliko stanica ima crpki (i sve već upisane), a na drugom
// objektu samo agregati koje očitanje već nosi, da se pri izmjeni ne izgube.
func agregatiObrasca(st *models.Structure, rd models.Reading) []PoljeAgregata {
	ponudeno := 0
	if st.IsPumpingStation() {
		ponudeno = st.AgregataZaOcitanje(rd)
	}
	sati := make([]*int, models.NajviseAgregata)
	copy(sati, rd.SatiAgregata())
	var out []PoljeAgregata
	for i, v := range sati {
		if i < ponudeno || v != nil {
			out = append(out, PoljeAgregata{Broj: i + 1, Sati: v})
		}
	}
	return out
}
