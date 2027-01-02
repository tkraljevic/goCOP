package web

// Tekst koji je napisala sama baza, na engleskom, ne ide na Održavanje baze ni na Stanje
// razmjene. Ondje piše što nije uspjelo, a razlog je u dnevniku programa.

import (
	"errors"
	"log"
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

// greskaIzBaze: u lancu err je greška baze
func greskaIzBaze(err error) bool {
	var s *sqlite.Error
	return errors.As(err, &s) || tekstBaze.MatchString(err.Error())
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
