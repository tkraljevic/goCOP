package razmjenarijecima

import (
	"fmt"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Obavijest je predmet i tekst e-pošte administratorima o obavijestima
// iste skupine (peers.Skupine); racunalo je ime računala koje šalje
func Obavijest(obavijesti []peers.ObavijestRoka, racunalo string) (predmet, tekst string) {
	if len(obavijesti) > 0 && obavijesti[0].Vrsta == peers.VrstaObavijestiKljuc {
		return obavijestKljuca(obavijesti, racunalo)
	}
	var b strings.Builder
	b.WriteString("Članstvo ili ovlast nekih računala u goCOP mreži traži pažnju:\n\n")
	for _, o := range obavijesti {
		b.WriteString("- " + redakRoka(o, time.Now()) + "\n")
	}
	b.WriteString("\nObnova se traži sama kad računalo razmjenjuje podatke. Računalo koje prima u mrežu može članstvo obnoviti odmah: u Administraciji, na stranici Ovo računalo i mreža, pod Mreža, gumb Obnovi uz računalo. Ovlast za primanje obnavlja računalo s ključem mreže.\n\n")
	b.WriteString("Poruku je poslalo računalo " + racunalo + ".\n")
	return "goCOP: rok članstva u mreži", b.String()
}

// redakRoka je jedan rok članstva ili ovlasti riječima
func redakRoka(o peers.ObavijestRoka, sada time.Time) string {
	d := danaDo(o.Rok.Do, sada)
	za := fmt.Sprintf("(za %d %s)", d, models.UzBrojHR(d, "dan", "dana", "dana"))
	ovlast := o.Vrsta == peers.VrstaObavijestiOvlast
	switch {
	case ovlast && o.Rok.Stanje == peers.RokIstjece:
		return fmt.Sprintf("%s: ovlast za primanje ističe %s %s.", o.Racunalo, datumHR(o.Rok.Do), za)
	case ovlast:
		return fmt.Sprintf("%s: ovlast za primanje istekla je %s; ako to računalo nema ključ mreže, više ne prima i ne obnavlja druga računala.", o.Racunalo, datumHR(o.Rok.Do))
	case o.Rok.Stanje == peers.RokIstjece:
		return fmt.Sprintf("%s: članstvo u mreži ističe %s %s.", o.Racunalo, datumHR(o.Rok.Do), za)
	case o.SKljucem:
		return fmt.Sprintf("%s: članstvo u mreži isteklo je %s Razmjena radi još do %s. To računalo drži ključ mreže i članstvo obnavlja samo sebi, gumbom Obnovi članstvo.", o.Racunalo, datumHR(o.Rok.Do), datumHR(o.Rok.Do.Add(peers.PricuvniRok)))
	}
	return fmt.Sprintf("%s: članstvo u mreži isteklo je %s Razmjena radi još do %s, a onda računalo treba ponovno primiti u mrežu.", o.Racunalo, datumHR(o.Rok.Do), datumHR(o.Rok.Do.Add(peers.PricuvniRok)))
}

// obavijestKljuca je predmet i tekst e-pošte o događajima s kopijom ključa
// mreže
func obavijestKljuca(obavijesti []peers.ObavijestRoka, racunalo string) (predmet, tekst string) {
	t := "S kopijom ključa mreže u goCOP mreži dogodilo se:\n\n"
	for _, o := range obavijesti {
		t += "- " + redakKljuca(o) + "\n"
	}
	t += "\nAko ne znaš tko je to napravio, odmah javi administratoru: tko ima kopiju ključa mreže i njezinu lozinku, ima ključ mreže, a on se ne da opozvati.\n\n"
	t += "Poruku je poslalo računalo " + racunalo + ".\n"
	return "goCOP: kopija ključa mreže", t
}

// redakKljuca je jedan događaj s kopijom ključa riječima. Vrijeme ide u
// lokalnoj zoni računala, kao i prije seljenja iz razmjene.
func redakKljuca(o peers.ObavijestRoka) string {
	d := o.Dogadjaj
	if d == nil {
		return ""
	}
	return fmt.Sprintf("Na računalu %s %s %s %s, s adrese %s.", o.Racunalo, d.Tko, d.Sto, d.Kad.Local().Format("02.01.2006. u 15:04"), d.Odakle)
}

// datumHR je datum kako ga pišemo: 2. 1. 2026.
func datumHR(t time.Time) string { return t.In(models.Zagreb).Format("2. 1. 2006.") }

// danaDo je broj punih dana od sada do t, barem 1
func danaDo(t, sada time.Time) int { return max(1, int(t.Sub(sada).Hours()/24)) }
