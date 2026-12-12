package razmjenarijecima

import (
	"fmt"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Popuni upisuje u stanje razmjene rečenice ploče (Alerts) iz upozorenja
// koja je razmjena dala kao podatak, i uz svako računalo zašto njegovo
// članstvo ne vrijedi (member_problem). Zove se nakon svakog Status, prije
// prikaza ili brojanja upozorenja.
func Popuni(st *peers.Status) {
	if st == nil {
		return
	}
	st.Alerts = Ploca(st.Upozorenja)
	for i := range st.Peers {
		st.Peers[i].MemberProblem = Nevazenje(st.Peers[i].Clanstvo)
	}
}

// Ploca su upozorenja ploče razmjene rečenicama, istim redom; nil kad
// upozorenja nema
func Ploca(upozorenja []peers.Upozorenje) []string {
	var out []string
	for _, u := range upozorenja {
		out = append(out, Upozorenje(u))
	}
	return out
}

// Upozorenje je jedno upozorenje ploče razmjene rečenicom
func Upozorenje(u peers.Upozorenje) string {
	if r, ok := upozorenjaMreze[u.Vrsta]; ok {
		return r
	}
	switch u.Vrsta {
	case peers.UpozorenjeDugoBezRazmjene:
		return fmt.Sprintf("Ni s kim nije bilo uspješne razmjene od %s; provjeri mrežu i adrese čvorova.", u.Kad.Local().Format("02.01. 15:04"))
	case peers.UpozorenjeNijeClan:
		return fmt.Sprintf("%s: %s — razmjena s njim nije dopuštena.", u.Racunalo, Nevazenje(u.Clanstvo))
	case peers.UpozorenjeNeOdgovara:
		since := "nikad nije odgovorio"
		if !u.Kad.IsZero() {
			since = "ne odgovara od " + u.Kad.Local().Format("02.01. 15:04")
		}
		return fmt.Sprintf("%s: %s (%d %s zaredom).", u.Racunalo, since, u.Broj, models.UzBrojHR(u.Broj, "pokušaj", "pokušaja", "pokušaja"))
	case peers.UpozorenjeBezAdrese:
		return fmt.Sprintf("%s: nema nijednu poznatu adresu, pa ga ovaj čvor ne može nazvati.", u.Racunalo)
	case peers.UpozorenjeDrugiProgram:
		return fmt.Sprintf("Čvor %s radi na %s, ovaj na %s — nadogradi stariji čvor.", u.Racunalo, u.Program, u.Nas)
	case peers.UpozorenjeProgramBezIzdanja:
		return fmt.Sprintf("Čvor %s radi na verziji starijoj od %s (ne javlja verziju) — nadogradi ga.", u.Racunalo, u.Nas)
	case peers.UpozorenjeNeispravniZapisi:
		return fmt.Sprintf("Razmjena drugim računalima ne šalje %d %s. Ostali podaci razmjenjuju se normalno. Javi administratoru: pojedinosti su u dnevniku programa.",
			u.Broj, models.UzBrojHR(u.Broj, "zapis koji u bazi ovog računala nije ispravan", "zapisa koji u bazi ovog računala nisu ispravni", "zapisa koji u bazi ovog računala nisu ispravni"))
	}
	return u.Tekst
}

// upozorenjaMreze su upozorenja bez podataka, sama rečenica
var upozorenjaMreze = map[peers.VrstaUpozorenja]string{
	peers.UpozorenjeBezMreze:        "Ovaj čvor nije ni u jednoj mreži: nema razmjene ni s kim. Upari ga s uredom ili osnuj mrežu.",
	peers.UpozorenjeBezRacunala:     "Nema nijednog poznatog čvora. Upari bar jedan.",
	peers.UpozorenjeRucnaRazmjena:   "Automatska sinkronizacija je isključena; podaci se razmjenjuju samo na ručni zahtjev.",
	peers.UpozorenjeNijednaRazmjena: "Još nijedna razmjena nije uspjela ni s jednim čvorom.",
	peers.UpozorenjeBezJavneAdrese:  "Nijedan čvor nema javnu adresu: razmjena radi samo unutar lokalne mreže.",
}
