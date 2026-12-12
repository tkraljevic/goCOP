package razmjenarijecima

import (
	"fmt"

	"gocop/internal/peers"
)

// Uparivanje je rečenica o ishodu uparivanja, isti tekst u čarobnjaku i u
// postavkama. Otisak je otisak ključa mreže nakon uparivanja
// (PairOutcome.OtisakMreze); bez ishoda rečenice nema.
func Uparivanje(o peers.PairOutcome) string {
	switch o.Ishod {
	case peers.IshodUsaoUMrezu:
		return fmt.Sprintf("Računalo je primljeno u mrežu %q (otisak %s). Provjeri da drugo računalo pokazuje isti otisak. "+
			"Ako se razlikuje, ne upisuj ništa na ovo računalo i javi administratoru.", o.Mreza, o.OtisakMreze)
	case peers.IshodVecClan:
		return "Čvor je već član naše mreže."
	case peers.IshodPrimio:
		return fmt.Sprintf("Računalo %s je primljeno u mrežu %q (otisak %s).", o.Racunalo, o.Mreza, o.OtisakMreze)
	case peers.IshodNijeClan:
		return fmt.Sprintf("Čvor %s je uparen, ali NIJE član mreže — primiti ga može samo nositelj mrežnog ključa ili ovlašteni primatelj.", o.Racunalo)
	case peers.IshodOdbijeno:
		return "Uparivanje odbijeno ili nepotvrđeno s druge strane."
	case peers.IshodGreska:
		if o.Greska != nil {
			return o.Greska.Error()
		}
	}
	return ""
}
