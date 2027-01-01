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
