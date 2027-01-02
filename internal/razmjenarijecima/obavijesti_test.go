package razmjenarijecima

import (
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Rečenice e-pošte o rokovima prepisane su iz peers prije seljenja i moraju
// ostati iste slovo po slovo
func TestRedakRoka(t *testing.T) {
	sada := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	uskoro := peers.Rok{Do: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC), Stanje: peers.RokIstjece}
	proslo := peers.Rok{Do: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC), Stanje: peers.RokPricuva}
	for _, z := range []struct {
		o    peers.ObavijestRoka
		want string
	}{
		{peers.ObavijestRoka{Racunalo: "server-ured", Vrsta: peers.VrstaObavijestiOvlast, Rok: uskoro},
			"server-ured: ovlast za primanje ističe 22. 12. 2026. (za 10 dana)."},
		{peers.ObavijestRoka{Racunalo: "server-split", Vrsta: peers.VrstaObavijestiOvlast, Rok: peers.Rok{Do: proslo.Do, Stanje: peers.RokIsteklo}},
			"server-split: ovlast za primanje istekla je 7. 12. 2026.; ako to računalo nema ključ mreže, više ne prima i ne obnavlja druga računala."},
		{peers.ObavijestRoka{Racunalo: "laptop-baranja", Vrsta: peers.VrstaObavijestiClanstvo, Rok: uskoro},
			"laptop-baranja: članstvo u mreži ističe 22. 12. 2026. (za 10 dana)."},
		{peers.ObavijestRoka{Racunalo: "cop-osijek", Vrsta: peers.VrstaObavijestiClanstvo, Rok: proslo, SKljucem: true},
			"cop-osijek: članstvo u mreži isteklo je 7. 12. 2026. Razmjena radi još do 6. 1. 2027.. To računalo drži ključ mreže i članstvo obnavlja samo sebi, gumbom Obnovi članstvo."},
		{peers.ObavijestRoka{Racunalo: "laptop-vinkovci", Vrsta: peers.VrstaObavijestiClanstvo, Rok: proslo},
			"laptop-vinkovci: članstvo u mreži isteklo je 7. 12. 2026. Razmjena radi još do 6. 1. 2027., a onda računalo treba ponovno primiti u mrežu."},
	} {
		if got := redakRoka(z.o, sada); got != z.want {
			t.Errorf("redak:\n%q\nočekivano:\n%q", got, z.want)
		}
	}
	if d := danaDo(sada, sada.Add(time.Hour)); d != 1 {
		t.Errorf("prošli rok daje %d dana, a najmanje je 1", d)
	}
}

func TestObavijestORoku(t *testing.T) {
	rokovi := []peers.ObavijestRoka{{Racunalo: "laptop-vinkovci", Vrsta: peers.VrstaObavijestiClanstvo,
		Rok: peers.Rok{Do: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC), Stanje: peers.RokPricuva}}}
	predmet, tekst := Obavijest(rokovi, "Kućni server")
	want := "Članstvo ili ovlast nekih računala u goCOP mreži traži pažnju:\n\n" +
		"- laptop-vinkovci: članstvo u mreži isteklo je 7. 12. 2026. Razmjena radi još do 6. 1. 2027., a onda računalo treba ponovno primiti u mrežu.\n" +
		"\nObnova se traži sama kad računalo razmjenjuje podatke. Računalo koje prima u mrežu može članstvo obnoviti odmah: u Administraciji, na stranici Ovo računalo i mreža, pod Mreža, gumb Obnovi uz računalo. Ovlast za primanje obnavlja računalo s ključem mreže.\n\n" +
		"Poruku je poslalo računalo Kućni server.\n"
	if predmet != "goCOP: rok članstva u mreži" || tekst != want {
		t.Errorf("predmet %q, tekst:\n%s", predmet, tekst)
	}
}

func TestObavijestOKljucu(t *testing.T) {
	kad := time.Date(2026, 12, 12, 8, 30, 0, 0, time.UTC)
	d := &peers.DogadjajKljuca{ID: "d1", Racunalo: "cop-osijek", Tko: "Ana Ivić (aivic)", Odakle: "192.168.1.20", Sto: "spremio je kopiju ključa mreže", Kad: kad}
	o := peers.ObavijestRoka{Vrsta: peers.VrstaObavijestiKljuc, Racunalo: "Ured Osijek", Izvor: "cop-osijek", Dogadjaj: d}
	predmet, tekst := Obavijest([]peers.ObavijestRoka{o}, "Kućni server")
	// vrijeme ide po našem satu (models.Zagreb)
	want := "S kopijom ključa mreže u goCOP mreži dogodilo se:\n\n" +
		"- Na računalu Ured Osijek Ana Ivić (aivic) spremio je kopiju ključa mreže " + kad.In(models.Zagreb).Format("02.01.2006. u 15:04") + ", s adrese 192.168.1.20.\n" +
		"\nAko ne znaš tko je to napravio, odmah javi administratoru: tko ima kopiju ključa mreže i njezinu lozinku, ima ključ mreže, a on se ne da opozvati.\n\n" +
		"Poruku je poslalo računalo Kućni server.\n"
	if predmet != "goCOP: kopija ključa mreže" || tekst != want {
		t.Errorf("predmet %q, tekst:\n%s", predmet, tekst)
	}
	if r := redakKljuca(peers.ObavijestRoka{Vrsta: peers.VrstaObavijestiKljuc}); r != "" {
		t.Errorf("obavijest bez događaja: %q", r)
	}
}
