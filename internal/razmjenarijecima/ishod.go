package razmjenarijecima

import (
	"fmt"
	"log"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// IshodRazmjene je ishod razmjene s računalom cvor rečenicom, npr.
// „primljeno 3, poslano 0 u 2 razgovora” ili „greška: …”. Pod ključem
// svih (popis računala se nije dao pročitati) to je sama greška.
func IshodRazmjene(cvor string, i peers.IshodRazmjene) string {
	if i.Greska != nil {
		if cvor == peers.KljucSvih {
			return i.Greska.Error()
		}
		return "greška: " + i.Greska.Error()
	}
	s := fmt.Sprintf("primljeno %d, poslano %d", i.Primljeno, i.Poslano)
	if i.Krugova > 1 {
		s += fmt.Sprintf(" u %d %s", i.Krugova, models.UzBrojHR(i.Krugova, "razgovoru", "razgovora", "razgovora"))
	}
	return s
}

// IshodiRazmjene su ishodi razmjene po računalu rečenicama
func IshodiRazmjene(ishodi map[string]peers.IshodRazmjene) map[string]string {
	out := make(map[string]string, len(ishodi))
	for cvor, i := range ishodi {
		out[cvor] = IshodRazmjene(cvor, i)
	}
	return out
}

// ZapisiIshod je redak dnevnika o razmjeni koja je krenula sama; goCOP ga
// postavlja s peers.PostaviZapisIshoda
func ZapisiIshod(povod peers.PovodRazmjene, cvor string, i peers.IshodRazmjene) {
	log.Print(redakIshoda(povod, cvor, i))
}

// redakIshoda je tekst retka dnevnika o razmjeni koja je krenula sama
func redakIshoda(povod peers.PovodRazmjene, cvor string, i peers.IshodRazmjene) string {
	if povod == peers.PovodUparivanje {
		return fmt.Sprintf("sinkronizacija s %s nakon uparivanja: %s", cvor, IshodRazmjene(cvor, i))
	}
	return fmt.Sprintf("sinkronizacija s %s: %s", cvor, IshodRazmjene(cvor, i))
}
