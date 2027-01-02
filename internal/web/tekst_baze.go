package web

// Tekst koji je napisala sama baza, na engleskom, ne ide na Održavanje baze ni na Stanje
// razmjene. Ondje piše što nije uspjelo, a razlog je u dnevniku programa.

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"regexp"

	"modernc.org/sqlite"

	"gocop/internal/peers"
	"gocop/internal/razmjenarijecima"
)

// razmjenaZbogBaze stoji umjesto teksta baze uz razmjenu s računalom
const razmjenaZbogBaze = "Razmjena nije uspjela zbog greške u bazi. Razlog je u dnevniku programa."

// tekstBaze prepozna tekst baze i kad je greška spremljena samo kao tekst, npr. uz
// zadnju razmjenu s računalom, ili ju je javilo drugo računalo
var tekstBaze = regexp.MustCompile(`sql: |SQLITE_|SQL logic error|constraint failed|database is locked|database table is locked|` +
	`database disk image|database or disk is full|disk I/O error|readonly database|unable to open database`)

// greskaBazeSentinel su standardne greške baze i otkazanog upita koje se
// prepoznaju preko errors.Is umjesto po tekstu poruke.
var greskaBazeSentinel = []error{sql.ErrConnDone, sql.ErrTxDone, context.DeadlineExceeded, context.Canceled}

// greskaIzBaze: u lancu err je greška baze ili otkazanog upita
func greskaIzBaze(err error) bool {
	if err == nil {
		return false
	}
	var s *sqlite.Error
	if errors.As(err, &s) {
		return true
	}
	for _, cilj := range greskaBazeSentinel {
		if errors.Is(err, cilj) {
			return true
		}
	}
	return tekstBaze.MatchString(err.Error())
}

// greskaUDnevnik zapisuje puni razlog greške u dnevnik programa i slaže kratku
// poruku korisniku: što nije uspjelo, što može učiniti i gdje je razlog.
func greskaUDnevnik(mjesto, sto, uputa string, err error) string {
	log.Printf("%s: %s: %v", mjesto, sto, err)
	return sto + ". " + uputa + " Ako se ponovi, razlog je u dnevniku programa."
}

// porukaBaze upisuje punu grešku baze u dnevnik programa i vraća kratku poruku
// korisniku; za poslovnu grešku koja nije iz baze vraća njezin tekst.
func porukaBaze(mjesto, sto, uputa string, err error) string {
	if !greskaIzBaze(err) {
		return err.Error()
	}
	return greskaUDnevnik(mjesto, sto, uputa, err)
}

// posaljiGreskuIzvoza zapisuje grešku izvoza u dnevnik programa i šalje
// korisniku kratku poruku bez teksta iz baze.
func posaljiGreskuIzvoza(w http.ResponseWriter, mjesto, sto string, err error) {
	http.Error(w, greskaUDnevnik(mjesto, sto, "Pokušaj ponovno.", err), http.StatusInternalServerError)
}

// ishodiBezTekstaBaze su ishodi razmjene po računalu, a grešku baze upiše u dnevnik
func ishodiBezTekstaBaze(ishodi map[string]peers.IshodRazmjene) map[string]string {
	out := razmjenarijecima.IshodiRazmjene(ishodi)
	for cvor, ishod := range out {
		if tekstBaze.MatchString(ishod) {
			log.Printf("sinkronizacija s %s: %s", cvor, ishod)
			out[cvor] = razmjenaZbogBaze
		}
	}
	return out
}

// bezTekstaBaze mijenja zadnju grešku razmjene uz računala kad je iz baze. U dnevnik je
// upisana kad je razmjena stala.
func bezTekstaBaze(st *peers.Status) {
	for i := range st.Peers {
		if s := &st.Peers[i].State; tekstBaze.MatchString(s.LastError) {
			s.LastError = razmjenaZbogBaze
		}
	}
}
