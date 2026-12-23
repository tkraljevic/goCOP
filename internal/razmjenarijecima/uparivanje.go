package razmjenarijecima

import (
	"fmt"
	"strings"

	"gocop/internal/peers"
)

// Uparivanje je rečenica o ishodu uparivanja, isti tekst u čarobnjaku i u
// postavkama. Otisak je otisak ključa mreže nakon uparivanja
// (PairOutcome.OtisakMreze); bez ishoda rečenice nema.
func Uparivanje(o peers.PairOutcome) string {
	recenica := ishodUparivanja(o)
	if o.NovijiProgram && recenica != "" && o.Ishod != peers.IshodGreska && o.Ishod != peers.IshodOdbijeno {
		recenica += " Podatke o drugom računalu zapisalo je novije izdanje goCOP-a, pa ih ovo računalo ne smije mijenjati. " +
			"Novu adresu zato zna samo ovo računalo, a ostala je neće dobiti. Nadogradi goCOP na ovom računalu, pa računala ponovno upari."
	}
	return recenica
}

// UvozNovijeg je upozorenje uz uvezenu potvrdu kad je podatke o nekom od
// računala zapisalo novije izdanje (UvozPotvrde.NovijiProgram); prazno kad
// takvih nema
func UvozNovijeg(u peers.UvozPotvrde) string {
	if len(u.NovijiProgram) == 0 {
		return ""
	}
	return fmt.Sprintf("Podatke o nekim računalima zapisalo je novije izdanje goCOP-a, pa ih ovo računalo ne smije mijenjati: %s. "+
		"Ako se s njima ne spoji, nadogradi goCOP na ovom računalu, pa ih ponovno upari.", strings.Join(u.NovijiProgram, ", "))
}

func ishodUparivanja(o peers.PairOutcome) string {
	switch o.Ishod {
	case peers.IshodUsaoUMrezu:
		return fmt.Sprintf("Računalo je primljeno u mrežu %q (otisak %s). Provjeri da drugo računalo pokazuje isti otisak. "+
			"Ako se razlikuje, ne upisuj ništa na ovo računalo i javi administratoru.", o.Mreza, o.OtisakMreze)
	case peers.IshodVecClan:
		return "Čvor je već član naše mreže."
	case peers.IshodPrimio:
		return fmt.Sprintf("Računalo %s je primljeno u mrežu %q (otisak %s).", o.Racunalo, o.Mreza, o.OtisakMreze)
	case peers.IshodPrimljenPrekid:
		return fmt.Sprintf("Računalo %s je upisano u mrežu %q, ali se veza prekinula, pa možda nije dobilo članstvo. Upari ga ponovno. "+
			"Ako ga ne želiš u mreži, opozovi mu članstvo.", o.Racunalo, o.Mreza)
	case peers.IshodNijeClan:
		if o.Greska != nil {
			return fmt.Sprintf("Čvor %s je uparen, ali NIJE član mreže: %s.", o.Racunalo, o.Greska)
		}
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
