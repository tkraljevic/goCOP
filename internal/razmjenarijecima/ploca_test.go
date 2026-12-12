package razmjenarijecima

import (
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/peers"
)

// Rečenice ploče prepisane su iz peers (TestUpozorenjaPloce prije
// seljenja) i moraju ostati iste slovo po slovo, istim redom
func TestRecenicePloce(t *testing.T) {
	davno := time.Date(2026, 10, 13, 10, 0, 0, 0, time.UTC)
	vrijeme := davno.Local().Format("02.01. 15:04")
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
		{Vrsta: peers.UpozorenjeNeispravniZapisi, Broj: 1},
		{Vrsta: peers.UpozorenjeNeispravniZapisi, Broj: 7},
		{Vrsta: peers.UpozorenjeTekst, Tekst: "Kopija ključa mreže još nije spremljena."},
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
		"Razmjena drugim računalima ne šalje 1 zapis koji u bazi ovog računala nije ispravan. Ostali podaci razmjenjuju se normalno. Javi administratoru: pojedinosti su u dnevniku programa.",
		"Razmjena drugim računalima ne šalje 7 zapisa koji u bazi ovog računala nisu ispravni. Ostali podaci razmjenjuju se normalno. Javi administratoru: pojedinosti su u dnevniku programa.",
		"Kopija ključa mreže još nije spremljena.",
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
