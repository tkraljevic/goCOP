package razmjenarijecima

import (
	"fmt"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// upozorenjeRoka je rečenica upozorenja o roku članstva ili ovlasti, ili ""
// kad u nije takvo upozorenje
func upozorenjeRoka(u peers.Upozorenje, sada time.Time) string {
	switch u.Vrsta {
	case peers.UpozorenjeClanstvoIstjece:
		d := danaDo(u.Do, sada)
		return fmt.Sprintf("Članstvo ovog računala u mreži ističe %s (za %d %s). Obnova se traži sama uz razmjenu; ako ne stigne, klikni Obnovi članstvo na stranici Ovo računalo i mreža, pod Mreža.",
			datumHR(u.Do), d, models.UzBrojHR(d, "dan", "dana", "dana"))
	case peers.UpozorenjeClanstvoUPricuvi:
		return fmt.Sprintf("Članstvo ovog računala u mreži isteklo je %s Razmjena radi još do %s, a nakon toga računalo treba ponovno primiti u mrežu. Klikni Obnovi članstvo na stranici Ovo računalo i mreža, pod Mreža. Dok je članstvo isteklo, ovo računalo ne prima druga računala.",
			datumHR(u.Do), datumHR(u.Do.Add(peers.PricuvniRok)))
	case peers.UpozorenjeClanstvoIsteklo:
		return fmt.Sprintf("Članstvo ovog računala u mreži isteklo je %s i pričuva je prošla, pa razmjena ne ide. Računalo treba ponovno primiti u mrežu: upari ga s računalom koje prima ili mu pošalji zahtjev za primanje na daljinu.", datumHR(u.Do))
	case peers.UpozorenjeClanstvoKljucaUPricuvi:
		return fmt.Sprintf("Članstvo ovog računala u mreži isteklo je %s Razmjena s drugim računalima radi još do %s. Ovo računalo drži ključ mreže, pa članstvo obnavlja samo sebi: klikni Obnovi članstvo na stranici Ovo računalo i mreža, pod Mreža.",
			datumHR(u.Do), datumHR(u.Do.Add(peers.PricuvniRok)))
	case peers.UpozorenjeClanstvoKljucaIsteklo:
		return fmt.Sprintf("Članstvo ovog računala u mreži isteklo je %s i pričuva je prošla, pa druga računala s njim ne razmjenjuju. Ovo računalo drži ključ mreže, pa članstvo obnavlja samo sebi: klikni Obnovi članstvo na stranici Ovo računalo i mreža, pod Mreža. Druga računala i dalje može primati u mrežu.", datumHR(u.Do))
	case peers.UpozorenjeOvlastIstjece:
		d := danaDo(u.Do, sada)
		return fmt.Sprintf("Ovlast ovog računala za primanje ističe %s (za %d %s). Obnavlja je računalo s ključem mreže kad do njega stigne zahtjev, a zahtjev ide sam uz razmjenu.",
			datumHR(u.Do), d, models.UzBrojHR(d, "dan", "dana", "dana"))
	case peers.UpozorenjeOvlastIstekla:
		return fmt.Sprintf("Ovlast ovog računala za primanje istekla je %s, pa ovo računalo ne prima i ne obnavlja druga računala. Obnavlja je računalo s ključem mreže kad do njega stigne zahtjev; klikni Obnovi članstvo na stranici Ovo računalo i mreža, pod Mreža.", datumHR(u.Do))
	}
	return upozorenjeOClanovima(u)
}

// upozorenjeOClanovima je rečenica o rokovima drugih članova i obnovljenim
// ovlastima, ili ""
func upozorenjeOClanovima(u peers.Upozorenje) string {
	switch u.Vrsta {
	case peers.UpozorenjeClanoviIstjecu:
		return "Članstvo ističe za manje od 30 dana: " + racunalaSRokom(u.Racunala, "", 0) + ". Obnovit će se kad ta računala razmijene podatke, ili klikni Obnovi uz računalo na stranici Ovo računalo i mreža, pod Mreža."
	case peers.UpozorenjeClanoviUPricuvi:
		return "Članstvo je isteklo, a razmjena radi još do kraja pričuve: " + racunalaSRokom(u.Racunala, "do ", peers.PricuvniRok) + ". Klikni Obnovi uz računalo na stranici Ovo računalo i mreža, pod Mreža."
	case peers.UpozorenjeOvlastObnovljena:
		return fmt.Sprintf("Ovlast ovog računala za primanje obnovljena je %s i vrijedi do %s", datumHR(u.Kad), datumHR(u.Do))
	case peers.UpozorenjeOvlastRacunalaObnovljena:
		return fmt.Sprintf("Obnovljena je ovlast za primanje: %s (vrijedi do %s).", u.Racunalo, datumHR(u.Do))
	}
	return ""
}

// racunalaSRokom su imena računala s danom i mjesecom roka (pomaknutog za
// pomak), npr. „Laptop Ilok (3. 11.), Ured (do 5. 12.)”
func racunalaSRokom(racunala []peers.RokRacunala, prije string, pomak time.Duration) string {
	imena := make([]string, 0, len(racunala))
	for _, r := range racunala {
		imena = append(imena, fmt.Sprintf("%s (%s%s)", r.Ime, prije, kratkiDatum(r.Do.Add(pomak))))
	}
	return strings.Join(imena, ", ")
}

// kratkiDatum je dan i mjesec, npr. 3. 11.
func kratkiDatum(t time.Time) string { return t.In(models.Zagreb).Format("2. 1.") }
