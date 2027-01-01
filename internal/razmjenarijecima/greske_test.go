package razmjenarijecima

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Greške s datotekama i podacima imaju isti tekst kao prije, kad ih je
// pisala razmjena; ono što je oko njih ostaje
func TestRecenicaGreske(t *testing.T) {
	do := time.Date(2027, 3, 1, 12, 0, 0, 0, models.Zagreb)
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{errors.New("veza odbijena"), "veza odbijena"},
		{peers.ErrNijeZahtjev, "to nije zahtjev za primanje u goCOP mrežu (ili je iz drugog izdanja programa)"},
		{peers.ErrNijePotvrda, "to nije potvrda primanja u goCOP mrežu (ili je iz drugog izdanja programa)"},
		{fmt.Errorf("kopija: %w", peers.ErrNijeKopijaKljuca), "kopija: to nije kopija ključa goCOP mreže"},
		{peers.ErrObnovaNakonRoka, "Članstvo ovog računala više ne vrijedi, pa druga računala s njim ne razmjenjuju i obnova ne može stići. Ponovno ga upari s računalom koje prima u mrežu, na stranici Ovo računalo i mreža (pod Uparivanje) ili na stranici Uparivanje."},
		{peers.ErrUparivanjeUTijeku, "Jedno uparivanje već traje. Prvo potvrdi ili odbij kod na ekranu, ili prekini čekanje."},
		{peers.ErrPozivTraje, "Poziv na tu adresu već traje. Pričekaj da završi."},
		{peers.ErrUparivanjePrekinuto, "Poziv je prekinut jer je na ovom računalu u međuvremenu počelo drugo uparivanje ili je osnovana mreža. Nazovi ponovno."},
		{peers.ErrNemaUparivanja, "Nema uparivanja za potvrdu. Možda je već potvrđeno ili odbijeno. Pokreni ga ponovno."},
		{peers.ErrDrugiKod, "Uparivanje nije potvrđeno: kod na ekranu više ne vrijedi. Ponovno učitaj stranicu, usporedi kod na oba računala i tek onda potvrdi."},
		{&peers.NovijiPaketError{Inacica: 5, CitaDo: 4}, "paket je izdao noviji program (inačica 5, ovaj čita do 4) — nadogradi goCOP"},
		{&peers.NeProduzujeError{Racunalo: "ured-vukovar", Do: do, NovoDo: do.AddDate(0, 0, 1)},
			"obnova ne bi produljila članstvo: članstvo računala ured-vukovar vrijedi do 1. 3. 2027., a novo bi vrijedilo do 2. 3. 2027."},
	} {
		if got := Greska(c.err); got != c.want {
			t.Errorf("%v:\n%q\nočekivano\n%q", c.err, got, c.want)
		}
	}
}

// Greška o stanju uparivanja ima rečenicu koja se smije pokazati i izvana,
// i kad je omotana. Greška veze nosi adresu, pa je ovdje nema.
func TestGreskaUparivanjaSamoStanje(t *testing.T) {
	for _, g := range []error{peers.ErrUparivanjeUTijeku, peers.ErrPozivTraje, peers.ErrUparivanjePrekinuto, peers.ErrNemaUparivanja, peers.ErrDrugiKod} {
		if got, ok := GreskaUparivanja(fmt.Errorf("poziv 192.0.2.7: %w", g)); !ok || got == "" || got != Greska(g) {
			t.Errorf("%v: %q, %v", g, got, ok)
		}
	}
	for _, g := range []error{nil, errors.New("dial tcp 192.0.2.7:4711: connection refused"), peers.ErrNijeZahtjev} {
		if got, ok := GreskaUparivanja(g); ok || got != "" {
			t.Errorf("%v: %q, %v", g, got, ok)
		}
	}
}
