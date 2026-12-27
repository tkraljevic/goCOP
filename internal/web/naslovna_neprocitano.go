package web

import (
	"log"
	"slices"
	"strings"
)

// neprocitanoNaslovne skuplja nazive dijelova kartice „Čeka tebe” koji se nisu
// dali pročitati, svaki jednom, i bilježi grešku u zapisnik programa.
type neprocitanoNaslovne struct {
	stavke []string
}

func (n *neprocitanoNaslovne) dodaj(sto string, err error) {
	if err == nil {
		return
	}
	log.Printf("Naslovna, Čeka tebe (%s): %v", sto, err)
	if !slices.Contains(n.stavke, sto) {
		n.stavke = append(n.stavke, sto)
	}
}

func (n *neprocitanoNaslovne) spoji(drugo neprocitanoNaslovne) {
	for _, s := range drugo.stavke {
		if !slices.Contains(n.stavke, s) {
			n.stavke = append(n.stavke, s)
		}
	}
}

// poruka je rečenica što se nije dalo pročitati; prazno kad je sve pročitano.
func (n neprocitanoNaslovne) poruka() string {
	if len(n.stavke) == 0 {
		return ""
	}
	return "Trenutačno se ne daju pročitati: " + nabrojiNeprocitano(n.stavke) + ". Pokušaj ponovno."
}

// nabrojiNeprocitano slaže popis za rečenicu: „a”, „a i b”, „a, b i c”.
func nabrojiNeprocitano(stavke []string) string {
	if len(stavke) == 1 {
		return stavke[0]
	}
	return strings.Join(stavke[:len(stavke)-1], ", ") + " i " + stavke[len(stavke)-1]
}

// dovrsiZaRijesiti postavlja prazno stanje ili napomenu kartice „Čeka tebe”.
// „Ništa te ne čeka.” piše samo kad je sve pročitano i nema nijednog retka.
func dovrsiZaRijesiti(k *KarticaNaslovne, n neprocitanoNaslovne) {
	k.Broj = len(k.Redovi)
	poruka := n.poruka()
	if k.Broj > 0 {
		k.Napomena = spojiNapomenu(k.Napomena, poruka)
		return
	}
	if poruka != "" {
		k.Prazno = &PraznaKartica{Vrsta: PraznoNedostupno, Tekst: poruka}
		return
	}
	k.Prazno = &PraznaKartica{Vrsta: PraznoGotovo, Tekst: "Ništa te ne čeka."}
}

func spojiNapomenu(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" || strings.Contains(a, b) {
		return a
	}
	return a + " " + b
}

func prefiksSporedno(redovi []RedakKartice, oznaka string) {
	for i := range redovi {
		prefiksSporednoJedan(&redovi[i], oznaka)
	}
}

func prefiksSporednoJedan(r *RedakKartice, oznaka string) {
	if oznaka == "" {
		return
	}
	r.Sporedno = strings.TrimSuffix(oznaka+" · "+r.Sporedno, " · ")
}
