package web

import (
	"bytes"
	"html/template"
	"log"
	"net/http"
)

// porukaStraniceNeIde ide pregledniku kad se predložak stranice ne da
// iscrtati; pojedinosti su u dnevniku
const porukaStraniceNeIde = "Stranica se sada ne može prikazati. Pokušaj ponovno za koji trenutak."

// posaljiStranicu iscrta predložak u međuspremnik i tek ga onda pošalje.
// Predložak koji padne daje grešku 500 i redak u dnevniku pod opisom, a ne
// pola stranice. Kad preglednik ode prije kraja, slanje ne uspije; tada se
// zaglavlje ne piše drugi put i ništa ne ide u dnevnik, jer prekinut
// zahtjev nije greška.
func posaljiStranicu(w http.ResponseWriter, t *template.Template, ime string, data any, opis string) {
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, ime, data); err != nil {
		log.Printf("%s: %v", opis, err)
		http.Error(w, porukaStraniceNeIde, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = b.WriteTo(w) // greška znači samo da je preglednik otišao
}
