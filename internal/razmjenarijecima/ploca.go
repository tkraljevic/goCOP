package razmjenarijecima

import (
	"fmt"
	"strings"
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
	peers.UpozorenjeClanNakonOpoziva: func(u peers.Upozorenje) string {
		return "Računalo je opozvano, a ima i novo članstvo izdano ključem mreže: " + popisImena(u) +
			". Ako ga nisi ponovno primio u mrežu, opozovi ga. Ako jesi, klikni Obnovi uz njega i upozorenje će nestati."
	},
	peers.UpozorenjeOvlastNakonOpoziva: func(u peers.Upozorenje) string {
		return "Ovlast za primanje je oduzeta, a računalo ima i novu: " + popisImena(u) +
			". Ako mu je nisi ponovno dao, oduzmi je. Ako jesi, klikni Obnovi uz njega i upozorenje će nestati."
	},
	peers.UpozorenjePrimanjeOpozvano: func(u peers.Upozorenje) string {
		return "Računalo je ovdje ponovno primljeno u mrežu, a zatim ga je opozvalo drugo računalo koje za to nije znalo: " + popisImena(u) +
			". Ako treba biti u mreži, primi ga još jednom. Ako ne treba, upozorenje će nestati za najviše 30 dana."
	},
	peers.UpozorenjeDanaOvlastOpozvana: func(u peers.Upozorenje) string {
		return "Računalo je ovdje dobilo ovlast za primanje, a zatim ju je oduzelo drugo računalo koje za to nije znalo: " + popisImena(u) +
			". Ako je treba imati, daj mu je još jednom. Ako ne treba, upozorenje će nestati za najviše 30 dana."
	},
	peers.UpozorenjeOpozvaniOstao: func(u peers.Upozorenje) string {
		return "Na ovom računalu je opozvano, a i dalje je u mreži jer ima članstvo izdano ključem mreže: " + popisImena(u) +
			". Ako ne smije u mrežu, opozovi ga na računalu s ključem mreže. Ako smije, upozorenje će nestati za najviše 30 dana."
	},
	peers.UpozorenjeUpisiNeStizu: func(u peers.Upozorenje) string {
		return "Novi upisi s ovog računala ne stižu na: " + popisImena(u) + ". Ondje su već zapisi ovog računala s kasnijim vremenom, do " +
			u.Do.In(models.Zagreb).Format("2. 1. 2006. u 15:04") + ". Provjeri sat ovog računala, a kad ovo upozorenje nestane, ponovno spremi što je dotad ovdje upisano."
	},
	peers.UpozorenjePotvrdaNecitljiva: func(u peers.Upozorenje) string {
		return "Stigao je zapis o članstvu ili ovlasti za primanje koji se ne da pročitati, pa ne daje pristup, za: " + popisImena(u) +
			". Ako se to računalo zato ne može spojiti, ponovno ga primi u mrežu. Inače će upozorenje nestati za najviše 30 dana."
	},
	peers.UpozorenjeRedakNecitljiv: func(u peers.Upozorenje) string {
		return "U bazi ovog računala ne da se pročitati članstvo ili ovlast za primanje za: " + popisImena(u) +
			". Na računalu s ključem mreže obnovi mu članstvo. Ako se ne da obnoviti, ponovno ga primi ili opozovi."
	},
	peers.UpozorenjeOpozivNeVrijedi: func(u peers.Upozorenje) string {
		return "Stigao je opoziv članstva ili ovlasti koji se ne da pročitati, pa ne vrijedi, za: " + popisImena(u) +
			". Ako to računalo ne smije u mrežu, opozovi ga ponovno. Ako smije, obnovi mu članstvo na računalu s ključem mreže."
	},
	peers.UpozorenjeOpozivZatvara: func(u peers.Upozorenje) string {
		return "Opoziv se u bazi ovog računala ne da pročitati za: " + popisImena(u) +
			". Zato ga ovo računalo ne pušta. Ponovno pokreni goCOP, a ako se upozorenje vrati, javi administratoru."
	},
}

// popisImena su imena računala iz upozorenja; kad ih je više nego što ih
// upozorenje nosi, kaže koliko ih još ima
func popisImena(u peers.Upozorenje) string {
	popis := strings.Join(u.Imena, ", ")
	if jos := u.Broj - len(u.Imena); jos > 0 {
		popis += fmt.Sprintf(" i još %d", jos)
	}
	return popis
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
// da pročitati (greška iz KvaroviRazmjene). Sama greška ide u dnevnik programa.
func OdbijenoSeNeCita() string {
	return "Zapis odbijenih razmjena se ne da pročitati. Osvježi stranicu. Ako se ponovi, razlog je u dnevniku programa."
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
