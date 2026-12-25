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

// Excel nulu ispred dana, mjeseca i sata zna izostaviti, a točku iza godine
// ostaviti. Ponoć je sat kao i svaki drugi, a ne samo datum.
func TestProcitajVrijemeOblici(t *testing.T) {
	kad := func(h, m, s int) time.Time { return time.Date(2013, 6, 4, h, m, s, 0, time.UTC) }
	for zapis, zeli := range map[string]time.Time{
		"4.6.2013 6:00": kad(6, 0, 0), "4.6.2013. 6:00": kad(6, 0, 0), "4. 6. 2013. 6:05": kad(6, 5, 0),
		"4.6.2013 6:00:30": kad(6, 0, 30), "4.6.2013. 6:00:30": kad(6, 0, 30),
		"04.06.2013 06:00": kad(6, 0, 0), "04.06.2013. 06:00": kad(6, 0, 0), "04.06.2013. 06:00:30": kad(6, 0, 30),
		"4.6.2013 0:00": kad(0, 0, 0), " 4. 6.2013  6": kad(6, 0, 0), "4. 6. 2013. 6": kad(6, 0, 0),
	} {
		if ima, poDanu, ok := procitajVrijeme(zapis); !ok || poDanu || !ima.Equal(zeli) {
			t.Errorf("%q: %v, samo datum %v, pročitano %v", zapis, ima, poDanu, ok)
		}
	}
	for _, zapis := range []string{"4.6.2013", "4.6.2013.", "04.06.2013.", "4. 6. 2013."} {
		if ima, poDanu, ok := procitajVrijeme(zapis); !ok || !poDanu || !ima.Equal(kad(0, 0, 0)) {
			t.Errorf("%q: %v, samo datum %v, pročitano %v", zapis, ima, poDanu, ok)
		}
	}
	for _, zapis := range []string{"4.6.2013. 25:00", "32.6.2013 6:00", "4.13.2013 6:00", "4.6.13 6:00"} {
		if ima, _, ok := procitajVrijeme(zapis); ok {
			t.Errorf("%q pročitano kao %v", zapis, ima)
		}
	}
}
