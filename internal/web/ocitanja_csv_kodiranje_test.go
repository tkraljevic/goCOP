package web

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/text/encoding/charmap"

	"gocop/internal/models"
)

// Datoteka očitanja spremljena u windows-1250 (običan CSV na Windowsima)
// čita se ispravno: č, ć, š, đ i ž u „očitao” i „napomena” ostaju kakvi jesu.
func TestCitajOcitanjaWindows1250(t *testing.T) {
	kad := time.Date(2026, 9, 7, 8, 0, 0, 0, models.Zagreb)
	rd := ocitanjeZaTest(kad, -118)
	ocitao, err := charmap.Windows1250.NewEncoder().String("Marić Šimić")
	if err != nil {
		t.Fatal(err)
	}
	napomena, err := charmap.Windows1250.NewEncoder().String("čađa na letvi")
	if err != nil {
		t.Fatal(err)
	}
	csv := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		rd.ID.String() + ";2026-09-07 08:00;-118;;" + ocitao + ";" + napomena + ";\n"
	redci, err := citajOcitanja([]byte(csv), map[uuid.UUID]models.Reading{rd.ID: rd})
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 1 {
		t.Fatalf("redaka %d", len(redci))
	}
	if redci[0].Novo.Observer != "Marić Šimić" || redci[0].Novo.Note != "čađa na letvi" {
		t.Errorf("windows-1250 nije pročitan: %q / %q", redci[0].Novo.Observer, redci[0].Novo.Note)
	}
}
