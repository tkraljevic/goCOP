package razmjenarijecima

import (
	"fmt"
	"time"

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
	if r := upozorenjeRoka(u, time.Now()); r != "" {
		return r
	}
	if r := upozorenjeKljucaISata(u); r != "" {
		return r
	}
	if pisi, ok := upozorenjaSPodacima[u.Vrsta]; ok {
		return pisi(u)
	}
	return ""
}

// upozorenjaSPodacima pišu rečenice upozorenja u koje idu podaci
// upozorenja (računalo, vrijeme, broj, izdanje)
var upozorenjaSPodacima = map[peers.VrstaUpozorenja]func(peers.Upozorenje) string{
	peers.UpozorenjeDugoBezRazmjene: func(u peers.Upozorenje) string {
		return fmt.Sprintf("Ni s kim nije bilo uspješne razmjene od %s; provjeri mrežu i adrese čvorova.", u.Kad.In(models.Zagreb).Format("02.01. 15:04"))
	},
	peers.UpozorenjeNijeClan: func(u peers.Upozorenje) string {
		return fmt.Sprintf("%s: %s — razmjena s njim nije dopuštena.", u.Racunalo, Nevazenje(u.Clanstvo))
	},
	peers.UpozorenjeNeOdgovara: upozorenjeNeOdgovara,
	peers.UpozorenjeBezAdrese: func(u peers.Upozorenje) string {
		return fmt.Sprintf("%s: nema nijednu poznatu adresu, pa ga ovaj čvor ne može nazvati.", u.Racunalo)
	},
	peers.UpozorenjeDrugiProgram: func(u peers.Upozorenje) string {
		return fmt.Sprintf("Čvor %s radi na %s, ovaj na %s — nadogradi stariji čvor.", u.Racunalo, u.Program, u.Nas)
	},
	peers.UpozorenjeProgramBezIzdanja: func(u peers.Upozorenje) string {
		return fmt.Sprintf("Čvor %s radi na verziji starijoj od %s (ne javlja verziju) — nadogradi ga.", u.Racunalo, u.Nas)
	},
	peers.UpozorenjeNeispravniZapisi: func(u peers.Upozorenje) string {
		return fmt.Sprintf("Razmjena drugim računalima ne šalje %d %s. Ostali podaci razmjenjuju se normalno. Javi administratoru: pojedinosti su u dnevniku programa.",
			u.Broj, models.UzBrojHR(u.Broj, "zapis koji u bazi ovog računala nije ispravan", "zapisa koji u bazi ovog računala nisu ispravni", "zapisa koji u bazi ovog računala nisu ispravni"))
	},
	peers.UpozorenjeNedostaju: func(u peers.Upozorenje) string {
		return fmt.Sprintf("Od računala %s možda nedostaju neki zapisi ili još čekaju provjeru potpisa. Program ih sam traži od ostalih računala.", u.Racunalo)
	},
	peers.UpozorenjeZoveNijeClan: func(u peers.Upozorenje) string {
		return u.Racunalo + " zove ovo računalo, ali ovdje nije član mreže (članstvo je isteklo ili je opozvano), pa razmjena s njim ne ide. Javi administratoru."
	},
	peers.UpozorenjeKrivPotpis: upozorenjeKrivPotpis,
}

// upozorenjeKrivPotpis je rečenica o promjenama s krivim potpisom autora,
// od računala ili, bez računala, iz uvezene datoteke
func upozorenjeKrivPotpis(u peers.Upozorenje) string {
	od := "U uvezenoj datoteci bilo je"
	if u.Racunalo != "" {
		od = "Od računala " + u.Racunalo + " stiglo je"
	}
	return od + " promjena s potpisom autora koji ne vrijedi, pa nisu upisane. Javi administratoru."
}

// OdbijenoSeNeCita je rečenica pločice kad se zapis odbijenih razmjena ne
// da pročitati (greška iz KvaroviRazmjene)
func OdbijenoSeNeCita(err error) string {
	return "Zapis odbijenih razmjena se ne da pročitati: " + err.Error()
}

// upozorenjeNeOdgovara je rečenica o računalu koje ne odgovara
func upozorenjeNeOdgovara(u peers.Upozorenje) string {
	since := "nikad nije odgovorio"
	if !u.Kad.IsZero() {
		since = "ne odgovara od " + u.Kad.In(models.Zagreb).Format("02.01. 15:04")
	}
	return fmt.Sprintf("%s: %s (%d %s zaredom).", u.Racunalo, since, u.Broj, models.UzBrojHR(u.Broj, "pokušaj", "pokušaja", "pokušaja"))
}

// upozorenjaMreze su upozorenja bez podataka, sama rečenica
var upozorenjaMreze = map[peers.VrstaUpozorenja]string{
	peers.UpozorenjeBezMreze:           "Ovaj čvor nije ni u jednoj mreži: nema razmjene ni s kim. Upari ga s uredom ili osnuj mrežu.",
	peers.UpozorenjeBezRacunala:        "Nema nijednog poznatog čvora. Upari bar jedan.",
	peers.UpozorenjeRucnaRazmjena:      "Automatska sinkronizacija je isključena; podaci se razmjenjuju samo na ručni zahtjev.",
	peers.UpozorenjeNijednaRazmjena:    "Još nijedna razmjena nije uspjela ni s jednim čvorom.",
	peers.UpozorenjeBezJavneAdrese:     "Nijedan čvor nema javnu adresu: razmjena radi samo unutar lokalne mreže.",
	peers.UpozorenjeClanstvaNecitljiva: "Članstva se trenutačno ne daju pročitati, pa se ne zna koja su računala članovi mreže.",
}
