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
		{&peers.NovijiPaketError{Inacica: 5, CitaDo: 4}, "paket je izdao noviji program (inačica 5, ovaj čita do 4) — nadogradi goCOP"},
		{&peers.NeProduzujeError{Racunalo: "ured-vukovar", Do: do, NovoDo: do.AddDate(0, 0, 1)},
			"obnova ne bi produljila članstvo: članstvo računala ured-vukovar vrijedi do 1. 3. 2027., a novo bi vrijedilo do 2. 3. 2027."},
	} {
		if got := Greska(c.err); got != c.want {
			t.Errorf("%v:\n%q\nočekivano\n%q", c.err, got, c.want)
		}
	}
}
