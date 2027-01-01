package web

import (
	"log"
	"net/http"
	"strings"
	"time"

	"gocop/internal/ledger"
)

// stranicaProvjereSata je Održavanje baze s podacima za provjeru sata, nakon
// što brisanje neispravnih zapisa nije obrisalo ništa
const stranicaProvjereSata = "/administracija/baza?provjera=sat#baz-provjera-sata"

// ProvjeraSata je ono po čemu administrator prosudi je li sat ovog računala
// točan prije nego što obriše zapise s vremenom iz budućnosti
type ProvjeraSata struct {
	Broj     int
	Racunala string
	Od, Do   string
}

// trebaPonovnoPokrenuti kaže da je sat vraćen unatrag, a program još piše po
// vremenu prije toga. I novi zapisi ovog računala tada nose vrijeme iz
// budućnosti, pa brisanje čeka ponovno pokretanje.
func (h *DBMaintHandler) trebaPonovnoPokrenuti(sada time.Time) bool {
	knjiga := ledger.Sada
	if h.knjiga != nil {
		knjiga = h.knjiga
	}
	return knjiga().Sub(sada) > ledger.NajviseUnaprijed
}

// dodajProvjeruSata stavi na stranicu podatke za provjeru sata; vidi ih samo
// globalni administrator, i to tek kad ga brisanje na njih uputi i kad ne
// treba prije toga ponovno pokrenuti program
func (h *DBMaintHandler) dodajProvjeruSata(r *http.Request, sada time.Time, data *DBMaintPageData) {
	if data.PonovnoPokreni || data.Permissions == nil || !data.Permissions.IsGlobalAdmin || r.URL.Query().Get("provjera") != "sat" {
		return
	}
	b, err := h.rec.VerzijeIzBuducnosti(r.Context(), sada)
	if err != nil {
		log.Printf("Provjera sata: %v", err)
		data.ErrorMessage = spojiPorukuGreske(data.ErrorMessage, "Zapisi s vremenom iz budućnosti sada se ne mogu prikazati: "+popisSeNeCita)
		return
	}
	if b.Broj > 0 {
		data.ProvjeraSata = &ProvjeraSata{Broj: b.Broj, Racunala: strings.Join(b.Autori, ", "), Od: satRacunala(b.Od), Do: satRacunala(b.Do)}
	}
}
