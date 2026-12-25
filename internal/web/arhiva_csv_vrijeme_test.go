package web

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Excel pri spremanju promijeni zapis vremena. Vraćena datoteka s hrvatskim
// zapisom datuma (točke) i dalje se čita, a zapis samo s datumom se odbija.
func TestCitajIspravkeExcelObliciVremena(t *testing.T) {
	kad := func(d int) time.Time { return time.Date(2013, 6, d, 6, 0, 0, 0, models.Zagreb).UTC() }
	postojece := map[int64]models.SpojenaVrijednost{kad(14).Unix(): {Kad: kad(14), Vrijednost: 676, Izvor: "his2000"}}
	csv := "vrijeme;vodostaj_cm;izvor;tocnost;ispravak;razlog\n" +
		"14.06.2013 06:00:00;676;his2000;0;681;promjena\n"
	redci, err := citajIspravke([]byte(csv), postojece, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 1 || redci[0].Greska != "" || !redci[0].Promjena() || redci[0].Novo != 681 {
		t.Fatalf("Excelov zapis vremena nije pročitan: %+v", redci)
	}

	// samo datum nema sat: ispravak ne zna koji trenutak mijenja
	csv = "vrijeme;vodostaj_cm;izvor;tocnost;ispravak;razlog\n" +
		"14.06.2013.;676;his2000;0;681;promjena\n"
	redci, err = citajIspravke([]byte(csv), postojece, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 1 || !strings.Contains(redci[0].Greska, "samo datum") {
		t.Fatalf("datum bez sata nije odbijen: %+v", redci)
	}
}
