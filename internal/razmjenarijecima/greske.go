package razmjenarijecima

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Greska je tekst greške razmjene za korisnika: greška s datotekom ili
// podacima koju razmjena daje kao podatak dobije goCOP-ovu rečenicu, a ono
// što je oko nje (npr. „ime čvora u zahtjevu: ”) ostaje
func Greska(err error) string {
	if err == nil {
		return ""
	}
	tekst := err.Error()
	for _, z := range zamjeneGreske(err) {
		tekst = strings.Replace(tekst, z[0], z[1], 1)
	}
	return tekst
}

// recenicaGreske su goCOP-ove rečenice za greške razmjene bez podataka
var recenicaGreske = map[error]string{
	peers.ErrNijeZahtjev:         "to nije zahtjev za primanje u goCOP mrežu (ili je iz drugog izdanja programa)",
	peers.ErrNijePotvrda:         "to nije potvrda primanja u goCOP mrežu (ili je iz drugog izdanja programa)",
	peers.ErrNijeKopijaKljuca:    "to nije kopija ključa goCOP mreže",
	peers.ErrObnovaNakonRoka:     "Članstvo ovog računala više ne vrijedi, pa druga računala s njim ne razmjenjuju i obnova ne može stići. Ponovno ga upari s računalom koje prima u mrežu, na stranici Ovo računalo i mreža (pod Uparivanje) ili na stranici Uparivanje.",
	peers.ErrNeprikazanOpoziv:    "računalo je u međuvremenu opozvano. Ponovno otvori stranicu i pogledaj tko ga je opozvao, pa tek onda klikni Obnovi.",
	peers.ErrUparivanjeUTijeku:   "Jedno uparivanje već traje. Prvo potvrdi ili odbij kod na ekranu, ili prekini čekanje.",
	peers.ErrPozivTraje:          "Poziv na tu adresu već traje. Pričekaj da završi.",
	peers.ErrUparivanjePrekinuto: "Poziv je prekinut jer je na ovom računalu u međuvremenu počelo drugo uparivanje ili je osnovana mreža. Nazovi ponovno.",
	peers.ErrNemaUparivanja:      "Nema uparivanja za potvrdu. Možda je već potvrđeno ili odbijeno. Pokreni ga ponovno.",
	peers.ErrDrugiKod:            "Uparivanje nije potvrđeno: kod na ekranu više ne vrijedi. Ponovno učitaj stranicu, usporedi kod na oba računala i tek onda potvrdi.",
}

// GreskaUparivanja je rečenica za grešku koja govori samo o stanju
// uparivanja na ovom računalu. U njoj nema adresa ni drugih pojedinosti
// veze, pa se smije pokazati i izvana. Za ostale greške ok je false.
func GreskaUparivanja(err error) (recenica string, ok bool) {
	for _, g := range []error{peers.ErrUparivanjeUTijeku, peers.ErrPozivTraje, peers.ErrUparivanjePrekinuto, peers.ErrNemaUparivanja, peers.ErrDrugiKod} {
		if errors.Is(err, g) {
			return recenicaGreske[g], true
		}
	}
	return "", false
}

// zamjeneGreske su parovi (tekst razmjene, rečenica goCOP-a) za greške u
// lancu err
func zamjeneGreske(err error) [][2]string {
	var out [][2]string
	for g, r := range recenicaGreske {
		if errors.Is(err, g) {
			out = append(out, [2]string{g.Error(), r})
		}
	}
	if n, ok := errors.AsType[*peers.NovijiPaketError](err); ok {
		out = append(out, [2]string{n.Error(), fmt.Sprintf("paket je izdao noviji program (inačica %d, ovaj čita do %d) — nadogradi goCOP", n.Inacica, n.CitaDo)})
	}
	if n, ok := errors.AsType[*peers.NeProduzujeError](err); ok {
		out = append(out, [2]string{n.Error(), fmt.Sprintf("obnova ne bi produljila članstvo: članstvo računala %s vrijedi do %s, a novo bi vrijedilo do %s", n.Racunalo, datumGreske(n.Do), datumGreske(n.NovoDo))})
	}
	return out
}

// datumGreske je datum kao u rečenicama razmjene, npr. 2. 1. 2006.
func datumGreske(t time.Time) string { return t.In(models.Zagreb).Format("2. 1. 2006.") }
