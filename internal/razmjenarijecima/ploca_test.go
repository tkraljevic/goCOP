package razmjenarijecima

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Rečenice ploče prepisane su iz peers (TestUpozorenjaPloce prije
// seljenja, a kvarovi razmjene i rupe iz KvaroviRazmjene i NedostajeDulje)
// i moraju ostati iste slovo po slovo, istim redom
func TestRecenicePloce(t *testing.T) {
	davno := time.Date(2026, 10, 13, 10, 0, 0, 0, time.UTC)
	vrijeme := davno.In(models.Zagreb).Format("02.01. 15:04")
	st := &peers.Status{Upozorenja: []peers.Upozorenje{
		{Vrsta: peers.UpozorenjeBezMreze},
		{Vrsta: peers.UpozorenjeBezRacunala},
		{Vrsta: peers.UpozorenjeRucnaRazmjena},
		{Vrsta: peers.UpozorenjeNijednaRazmjena},
		{Vrsta: peers.UpozorenjeDugoBezRazmjene, Kad: davno},
		{Vrsta: peers.UpozorenjeDrugiProgram, Racunalo: "Ured Vukovar", Program: "0.0.36", Nas: "0.0.38"},
		{Vrsta: peers.UpozorenjeNijeClan, Racunalo: "laptop-baranja", Clanstvo: peers.Nevazenje{ZastoNevazi: peers.NevaziBezPotvrde}},
		{Vrsta: peers.UpozorenjeNeOdgovara, Racunalo: "laptop-baranja", Broj: 3},
		{Vrsta: peers.UpozorenjeBezAdrese, Racunalo: "laptop-baranja"},
		{Vrsta: peers.UpozorenjeNeOdgovara, Racunalo: "Laptop Ilok", Broj: 4, Kad: davno},
		{Vrsta: peers.UpozorenjeProgramBezIzdanja, Racunalo: "Laptop Ilok", Nas: "0.0.38"},
		{Vrsta: peers.UpozorenjeBezJavneAdrese},
		{Vrsta: peers.UpozorenjeClanstvaNecitljiva},
		{Vrsta: peers.UpozorenjeNeispravniZapisi, Broj: 1},
		{Vrsta: peers.UpozorenjeNeispravniZapisi, Broj: 7},
		{Vrsta: peers.UpozorenjeNedostaju, Racunalo: "Uredsko računalo"},
		{Vrsta: peers.UpozorenjeZoveNijeClan, Racunalo: "Laptop Baranja"},
		{Vrsta: peers.UpozorenjeKrivPotpis, Racunalo: "Laptop Baranja"},
		{Vrsta: peers.UpozorenjeKrivPotpis},
		{Vrsta: peers.UpozorenjeClanNakonOpoziva, Imena: []string{"Laptop Ilok"}, Broj: 1},
		{Vrsta: peers.UpozorenjeOvlastNakonOpoziva, Imena: []string{"Laptop Ilok"}, Broj: 1},
		{Vrsta: peers.UpozorenjePrimanjeOpozvano, Imena: []string{"Laptop Ilok"}, Broj: 1},
		{Vrsta: peers.UpozorenjeDanaOvlastOpozvana, Imena: []string{"Laptop Ilok"}, Broj: 1},
		{Vrsta: peers.UpozorenjeOpozvaniOstao, Imena: []string{"Laptop Ilok"}, Broj: 1},
		{Vrsta: peers.UpozorenjeUpisiNeStizu, Imena: []string{"Laptop Baranja", "Laptop Ilok"}, Broj: 3, Do: time.Date(2027, 1, 20, 13, 5, 0, 0, time.UTC)},
		{Vrsta: peers.UpozorenjePotvrdaNecitljiva, Imena: []string{"Laptop Baranja"}, Broj: 1},
		{Vrsta: peers.UpozorenjeRedakNecitljiv, Imena: []string{"Laptop Ilok"}, Broj: 1},
		{Vrsta: peers.UpozorenjeOpozivNeVrijedi, Imena: []string{"Laptop Baranja", "Laptop Ilok"}, Broj: 4},
		{Vrsta: peers.UpozorenjeOpozivZatvara, Imena: []string{"Laptop Ilok"}, Broj: 1},
	}}
	ocekivano := []string{
		"Ovaj čvor nije ni u jednoj mreži: nema razmjene ni s kim. Upari ga s uredom ili osnuj mrežu.",
		"Nema nijednog poznatog čvora. Upari bar jedan.",
		"Automatska sinkronizacija je isključena; podaci se razmjenjuju samo na ručni zahtjev.",
		"Još nijedna razmjena nije uspjela ni s jednim čvorom.",
		"Ni s kim nije bilo uspješne razmjene od " + vrijeme + "; provjeri mrežu i adrese čvorova.",
		"Čvor Ured Vukovar radi na 0.0.36, ovaj na 0.0.38 — nadogradi stariji čvor.",
		"laptop-baranja: nema potvrde članstva — razmjena s njim nije dopuštena.",
		"laptop-baranja: nikad nije odgovorio (3 pokušaja zaredom).",
		"laptop-baranja: nema nijednu poznatu adresu, pa ga ovaj čvor ne može nazvati.",
		"Laptop Ilok: ne odgovara od " + vrijeme + " (4 pokušaja zaredom).",
		"Čvor Laptop Ilok radi na verziji starijoj od 0.0.38 (ne javlja verziju) — nadogradi ga.",
		"Nijedan čvor nema javnu adresu: razmjena radi samo unutar lokalne mreže.",
		"Članstva se trenutačno ne daju pročitati, pa se ne zna koja su računala članovi mreže.",
		"Razmjena drugim računalima ne šalje 1 zapis koji u bazi ovog računala nije ispravan. Ostali podaci razmjenjuju se normalno. Javi administratoru: pojedinosti su u dnevniku programa.",
		"Razmjena drugim računalima ne šalje 7 zapisa koji u bazi ovog računala nisu ispravni. Ostali podaci razmjenjuju se normalno. Javi administratoru: pojedinosti su u dnevniku programa.",
		"Od računala Uredsko računalo možda nedostaju neki zapisi ili još čekaju provjeru potpisa. Program ih sam traži od ostalih računala.",
		"Laptop Baranja zove ovo računalo, ali ovdje nije član mreže (članstvo je isteklo ili je opozvano), pa razmjena s njim ne ide. Javi administratoru.",
		"Od računala Laptop Baranja stiglo je promjena s potpisom autora koji ne vrijedi, pa nisu upisane. Javi administratoru.",
		"U uvezenoj datoteci bilo je promjena s potpisom autora koji ne vrijedi, pa nisu upisane. Javi administratoru.",
		"Računalo je opozvano, a ima i novo članstvo izdano ključem mreže: Laptop Ilok. Ako ga nisi ponovno primio u mrežu, opozovi ga. Ako jesi, klikni Obnovi uz njega i upozorenje će nestati.",
		"Ovlast za primanje je oduzeta, a računalo ima i novu: Laptop Ilok. Ako mu je nisi ponovno dao, oduzmi je. Ako jesi, klikni Obnovi uz njega i upozorenje će nestati.",
		"Računalo je ovdje ponovno primljeno u mrežu, a zatim ga je opozvalo drugo računalo koje za to nije znalo: Laptop Ilok. Ako treba biti u mreži, primi ga još jednom. Ako ne treba, upozorenje će nestati za najviše 30 dana.",
		"Računalo je ovdje dobilo ovlast za primanje, a zatim ju je oduzelo drugo računalo koje za to nije znalo: Laptop Ilok. Ako je treba imati, daj mu je još jednom. Ako ne treba, upozorenje će nestati za najviše 30 dana.",
		"Na ovom računalu je opozvano, a i dalje je u mreži jer ima članstvo izdano ključem mreže: Laptop Ilok. Ako ne smije u mrežu, opozovi ga na računalu s ključem mreže. Ako smije, upozorenje će nestati za najviše 30 dana.",
		"Novi upisi s ovog računala ne stižu na: Laptop Baranja, Laptop Ilok i još 1. Ondje su već zapisi ovog računala s kasnijim vremenom, do 20. 1. 2027. u 14:05. Provjeri sat ovog računala, a kad ovo upozorenje nestane, ponovno spremi što je dotad ovdje upisano.",
		"Stigao je zapis o članstvu ili ovlasti za primanje koji se ne da pročitati, pa ne daje pristup, za: Laptop Baranja. Ako se to računalo zato ne može spojiti, ponovno ga primi u mrežu. Inače će upozorenje nestati za najviše 30 dana.",
		"U bazi ovog računala ne da se pročitati članstvo ili ovlast za primanje za: Laptop Ilok. Na računalu s ključem mreže obnovi mu članstvo. Ako se ne da obnoviti, ponovno ga primi ili opozovi.",
		"Stigao je opoziv članstva ili ovlasti koji se ne da pročitati, pa ne vrijedi, za: Laptop Baranja, Laptop Ilok i još 2. Ako to računalo ne smije u mrežu, opozovi ga ponovno. Ako smije, obnovi mu članstvo na računalu s ključem mreže.",
		"Opoziv se u bazi ovog računala ne da pročitati za: Laptop Ilok. Zato ga ovo računalo ne pušta. Ponovno pokreni goCOP, a ako se upozorenje vrati, javi administratoru.",
	}
	Popuni(st)
	if !slices.Equal(st.Alerts, ocekivano) {
		t.Errorf("ploča:\n%s\nočekivano:\n%s", strings.Join(st.Alerts, "\n"), strings.Join(ocekivano, "\n"))
	}
	// bez upozorenja polje ostaje nil, kao i prije (JSON "alerts": null)
	prazno := &peers.Status{}
	Popuni(prazno)
	Popuni(nil)
	if prazno.Alerts != nil {
		t.Errorf("bez upozorenja: %#v", prazno.Alerts)
	}
}

// Kad se zapis odbijenih razmjena ne da pročitati, pločica kaže to i
// grešku, kao prije u KvaroviRazmjene; vrsta koju paket ne zna nema rečenice
func TestRecenicaNecitljivogOdbijenog(t *testing.T) {
	if got := OdbijenoSeNeCita(errors.New("no such table: razmjena_odbijeno")); got != "Zapis odbijenih razmjena se ne da pročitati: no such table: razmjena_odbijeno" {
		t.Errorf("rečenica %q", got)
	}
	if got := Upozorenje(peers.Upozorenje{Vrsta: "nepoznato"}); got != "" {
		t.Errorf("nepoznata vrsta: %q", got)
	}
}
