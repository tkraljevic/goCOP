package razmjenarijecima

import (
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Rečenice o rokovima na ploči prepisane su iz peers (obnova_prikaz.go) i
// moraju ostati iste slovo po slovo
func TestRecenicePloceORokovima(t *testing.T) {
	sada := time.Date(2026, 12, 12, 10, 0, 0, 0, models.Zagreb)
	za5 := sada.Add(5*24*time.Hour + time.Hour)
	prije5 := time.Date(2026, 12, 7, 10, 0, 0, 0, models.Zagreb)
	for _, c := range []struct {
		u    peers.Upozorenje
		want string
	}{
		{peers.Upozorenje{Vrsta: peers.UpozorenjeClanstvoIstjece, Do: za5},
			"Članstvo ovog računala u mreži ističe 17. 12. 2026. (za 5 dana). Obnova se traži sama uz razmjenu; ako ne stigne, klikni Obnovi članstvo na stranici Ovo računalo i mreža, pod Mreža."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeClanstvoUPricuvi, Do: prije5},
			"Članstvo ovog računala u mreži isteklo je 7. 12. 2026. Razmjena radi još do 6. 1. 2027., a nakon toga računalo treba ponovno primiti u mrežu. Klikni Obnovi članstvo na stranici Ovo računalo i mreža, pod Mreža. Dok je članstvo isteklo, ovo računalo ne prima druga računala."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeClanstvoIsteklo, Do: prije5},
			"Članstvo ovog računala u mreži isteklo je 7. 12. 2026. i pričuva je prošla, pa razmjena ne ide. Računalo treba ponovno primiti u mrežu: upari ga s računalom koje prima ili mu pošalji zahtjev za primanje na daljinu."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeClanstvoKljucaUPricuvi, Do: prije5},
			"Članstvo ovog računala u mreži isteklo je 7. 12. 2026. Razmjena s drugim računalima radi još do 6. 1. 2027.. Ovo računalo drži ključ mreže, pa članstvo obnavlja samo sebi: klikni Obnovi članstvo na stranici Ovo računalo i mreža, pod Mreža."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeClanstvoKljucaIsteklo, Do: prije5},
			"Članstvo ovog računala u mreži isteklo je 7. 12. 2026. i pričuva je prošla, pa druga računala s njim ne razmjenjuju. Ovo računalo drži ključ mreže, pa članstvo obnavlja samo sebi: klikni Obnovi članstvo na stranici Ovo računalo i mreža, pod Mreža. Druga računala i dalje može primati u mrežu."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeOvlastIstjece, Do: sada.Add(25*time.Hour + time.Minute)},
			"Ovlast ovog računala za primanje ističe 13. 12. 2026. (za 1 dan). Obnavlja je računalo s ključem mreže kad do njega stigne zahtjev, a zahtjev ide sam uz razmjenu."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeOvlastIstekla, Do: prije5},
			"Ovlast ovog računala za primanje istekla je 7. 12. 2026., pa ovo računalo ne prima i ne obnavlja druga računala. Obnavlja je računalo s ključem mreže kad do njega stigne zahtjev; klikni Obnovi članstvo na stranici Ovo računalo i mreža, pod Mreža."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeClanoviIstjecu, Racunala: []peers.RokRacunala{{Ime: "Laptop Ilok", Do: za5}, {Ime: "Ured Vukovar", Do: sada}}},
			"Članstvo ističe za manje od 30 dana: Laptop Ilok (17. 12.), Ured Vukovar (12. 12.). Obnovit će se kad ta računala razmijene podatke, ili klikni Obnovi uz računalo na stranici Ovo računalo i mreža, pod Mreža."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeClanoviUPricuvi, Racunala: []peers.RokRacunala{{Ime: "Laptop Baranja", Do: prije5}}},
			"Članstvo je isteklo, a razmjena radi još do kraja pričuve: Laptop Baranja (do 6. 1.). Klikni Obnovi uz računalo na stranici Ovo računalo i mreža, pod Mreža."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeOvlastObnovljena, Kad: prije5, Do: za5.AddDate(2, 0, 0)},
			"Ovlast ovog računala za primanje obnovljena je 7. 12. 2026. i vrijedi do 17. 12. 2028."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeOvlastRacunalaObnovljena, Racunalo: "Ured Vukovar", Do: za5.AddDate(2, 0, 0)},
			"Obnovljena je ovlast za primanje: Ured Vukovar (vrijedi do 17. 12. 2028.)."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeNedostaju, Racunalo: "x"}, ""},
	} {
		if got := upozorenjeRoka(c.u, sada); got != c.want {
			t.Errorf("%s:\n%q\nočekivano\n%q", c.u.Vrsta, got, c.want)
		}
	}
	// ploča uzima rečenicu o roku ispred gotovog teksta
	if got := Upozorenje(peers.Upozorenje{Vrsta: peers.UpozorenjeClanstvoIsteklo, Do: prije5}); got == "" {
		t.Error("ploča ne zna upozorenje o roku")
	}
}
