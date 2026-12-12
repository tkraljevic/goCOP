package razmjenarijecima

import (
	"fmt"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
)

// upozorenjeKljucaISata je rečenica o ključu mreže, opozvanim primateljima
// ili satu, ili "" kad u nije takvo upozorenje
func upozorenjeKljucaISata(u peers.Upozorenje) string {
	switch u.Vrsta {
	case peers.UpozorenjeBezKopijeKljuca:
		return "Kopija ključa mreže još nije spremljena. Ako ovo računalo propadne, nitko ne može obnoviti ovlasti za primanje i mreža se raspadne. Spremi šifriranu kopiju na hladni disk na stranici Ovo računalo i mreža, pod Mreža."
	case peers.UpozorenjeMaloPrimatelja:
		return fmt.Sprintf("Ovlast za primanje ima %d %s. Daj je još jednom računalu na drugom mjestu, da mreža radi i kad ovo računalo nije dostupno.", u.Broj, models.UzBrojHR(u.Broj, "računalo", "računala", "računala"))
	case peers.UpozorenjeOpozvaniPrimateljem:
		return fmt.Sprintf("Članstvo ovih računala opozvalo je računalo s ovlašću za primanje, a njihova ovlast za primanje i dalje vrijedi: %s. Ovlast oduzima samo računalo s ključem mreže: na stranici Ovo računalo i mreža, pod Mreža, klikni Oduzmi ovlast za primanje uz svako od njih.",
			strings.Join(u.Imena, ", "))
	case peers.UpozorenjeSatOdstupa:
		return fmt.Sprintf("Sat računala %s ili ovog računala odstupa više od %d minuta, pa njegove nove podatke ovo računalo prima sa zakašnjenjem. Provjeri sat na oba računala.",
			u.Racunalo, int(ledger.NajviseUnaprijed/time.Minute))
	}
	return ""
}
