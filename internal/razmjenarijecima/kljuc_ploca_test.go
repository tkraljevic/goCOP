package razmjenarijecima

import (
	"testing"
	"time"

	"gocop/internal/peers"
)

// Rečenice o ključu mreže, opozvanim primateljima i satu prepisane su iz
// peers i moraju ostati iste slovo po slovo
func TestRecenicePloceOKljucuISatu(t *testing.T) {
	for _, c := range []struct {
		u    peers.Upozorenje
		want string
	}{
		{peers.Upozorenje{Vrsta: peers.UpozorenjeBezKopijeKljuca},
			"Kopija ključa mreže još nije spremljena. Ako ovo računalo propadne, nitko ne može obnoviti ovlasti za primanje i mreža se raspadne. Spremi šifriranu kopiju na hladni disk na stranici Ovo računalo i mreža, pod Mreža."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeMaloPrimatelja},
			"Ovlast za primanje ima 0 računala. Daj je još jednom računalu na drugom mjestu, da mreža radi i kad ovo računalo nije dostupno."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeMaloPrimatelja, Broj: 1},
			"Ovlast za primanje ima 1 računalo. Daj je još jednom računalu na drugom mjestu, da mreža radi i kad ovo računalo nije dostupno."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeOpozvaniPrimateljem, Imena: []string{"laptop-baranja", "ured-vukovar"}},
			"Članstvo ovih računala opozvalo je računalo s ovlašću za primanje, a njihova ovlast za primanje i dalje vrijedi: laptop-baranja, ured-vukovar. Ovlast oduzima samo računalo s ključem mreže: na stranici Ovo računalo i mreža, pod Mreža, klikni Oduzmi ovlast za primanje uz svako od njih."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeSatOdstupa, Racunalo: "COP Osijek"},
			"Sat računala COP Osijek ili ovog računala odstupa više od 5 minuta, pa njegove nove podatke ovo računalo prima sa zakašnjenjem. Provjeri sat na oba računala. Gdje sat ispraviš, ponovno pokreni program."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeStariSat, Racunalo: "Ured Primjer"},
			"Satovi se slažu, ali dio novih podataka s računala Ured Primjer još nosi vrijeme iz budućnosti, pa ih ovo računalo prima sa zakašnjenjem. Ako je sat ondje ispravljen, ponovno pokreni program na računalu Ured Primjer."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeStariSat},
			"Sat ovog računala vraćen je unatrag, a program još piše po vremenu prije toga, pa drugi njegove nove podatke primaju sa zakašnjenjem. Provjeri je li sat točan, pa ponovno pokreni program."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeSatRazlika, Racunalo: "COP Osijek", Razlika: 12*time.Minute + 10*time.Second},
			"Sat ovog računala ide oko 12 minuta ispred sata računala COP Osijek, pa COP Osijek nove podatke odavde prima sa zakašnjenjem. Ne zna se koji je sat točan: provjeri datum, vrijeme i vremensku zonu na oba računala. Gdje sat ispraviš, ponovno pokreni program."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeSatRazlika, Racunalo: "COP Osijek", Razlika: -72 * time.Hour},
			"Sat ovog računala ide oko 3 dana iza sata računala COP Osijek, pa ovo računalo njegove nove podatke prima sa zakašnjenjem. Ne zna se koji je sat točan: provjeri datum, vrijeme i vremensku zonu na oba računala. Gdje sat ispraviš, ponovno pokreni program."},
		{peers.Upozorenje{Vrsta: peers.UpozorenjeNedostaju, Racunalo: "x"}, ""},
	} {
		if got := upozorenjeKljucaISata(c.u); got != c.want {
			t.Errorf("%s:\n%q\nočekivano\n%q", c.u.Vrsta, got, c.want)
		}
		if c.want != "" && Upozorenje(c.u) != c.want {
			t.Errorf("ploča za %s: %q", c.u.Vrsta, Upozorenje(c.u))
		}
	}
}

// Razlika satova piše se u jedinici koju čovjek razumije, u pravom obliku
func TestTrajanjeRijecima(t *testing.T) {
	for d, want := range map[time.Duration]string{
		time.Minute: "1 minutu", 2 * time.Minute: "2 minute", 5*time.Minute + time.Second: "5 minuta",
		11 * time.Minute: "11 minuta", 21 * time.Minute: "21 minutu", 12*time.Minute + 40*time.Second: "13 minuta",
		90 * time.Minute: "90 minuta", 91 * time.Minute: "2 sata", 5 * time.Hour: "5 sati",
		21 * time.Hour: "21 sat", 47 * time.Hour: "47 sati", 47*time.Hour + 40*time.Minute: "2 dana",
		48 * time.Hour: "2 dana", 72 * time.Hour: "3 dana", 21 * 24 * time.Hour: "21 dan", 365 * 24 * time.Hour: "365 dana",
	} {
		if got := trajanjeRijecima(d); got != want {
			t.Errorf("%v: %q, očekivano %q", d, got, want)
		}
	}
}
