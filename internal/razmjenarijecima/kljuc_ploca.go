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
		return fmt.Sprintf("Sat računala %s ili ovog računala odstupa više od %d minuta, pa njegove nove podatke ovo računalo prima sa zakašnjenjem. Provjeri sat na oba računala. Gdje sat ispraviš, ponovno pokreni program.",
			u.Racunalo, int(ledger.NajviseUnaprijed/time.Minute))
	case peers.UpozorenjeStariSat:
		return stariSat(u.Racunalo)
	case peers.UpozorenjeSatRazlika:
		return razlikaSatova(u.Racunalo, u.Razlika)
	}
	return ""
}

// stariSat je rečenica o programu koji nakon vraćanja sata unatrag nije
// ponovno pokrenut; bez imena računala to je ovaj program. Je li sat sada
// točan, program ne zna.
func stariSat(racunalo string) string {
	if racunalo == "" {
		return "Sat ovog računala vraćen je unatrag, a program još piše po vremenu prije toga, pa drugi njegove nove podatke primaju sa zakašnjenjem. Provjeri je li sat točan, pa ponovno pokreni program."
	}
	return fmt.Sprintf("Satovi se slažu, ali dio novih podataka s računala %s još nosi vrijeme iz budućnosti, pa ih ovo računalo prima sa zakašnjenjem. Ako je sat ondje ispravljen, ponovno pokreni program na računalu %[1]s.", racunalo)
}

// razlikaSatova je rečenica o razlici sata ovog računala i zadanog. Ne kaže
// koji je sat točan, jer se to iz razlike ne vidi.
func razlikaSatova(racunalo string, ispred time.Duration) string {
	smjer, posljedica := "ispred", racunalo+" nove podatke odavde prima sa zakašnjenjem"
	if ispred < 0 {
		smjer, posljedica = "iza", "ovo računalo njegove nove podatke prima sa zakašnjenjem"
	}
	return fmt.Sprintf("Sat ovog računala ide oko %s %s sata računala %s, pa %s. Ne zna se koji je sat točan: provjeri datum, vrijeme i vremensku zonu na oba računala. Gdje sat ispraviš, ponovno pokreni program.",
		trajanjeRijecima(ispred.Abs()), smjer, racunalo, posljedica)
}

// trajanjeRijecima je trajanje u minutama do 90 minuta, zatim u satima, a od
// dva dana u danima
func trajanjeRijecima(d time.Duration) string {
	u := func(jedinica time.Duration) int { return int(d.Round(jedinica) / jedinica) }
	if n := u(time.Minute); n <= 90 {
		return fmt.Sprint(n, " ", models.UzBrojHR(n, "minutu", "minute", "minuta"))
	}
	if n := u(time.Hour); n < 48 {
		return fmt.Sprint(n, " ", models.UzBrojHR(n, "sat", "sata", "sati"))
	}
	n := u(24 * time.Hour)
	return fmt.Sprint(n, " ", models.UzBrojHR(n, "dan", "dana", "dana"))
}
