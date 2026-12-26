package models

import "math"

// Granice nagiba umjerenja: uređaj koji za centimetar letve pokaže manje od
// petine ili više od pet centimetara nije krivo umjeren nego pokvaren, i to
// se ne preračunava nego popravlja na terenu.
const (
	NajmanjiNagibUmjerenja = 0.2
	NajveciNagibUmjerenja  = 5
)

// ImaUmjerenje javlja preračunavaju li se preuzeta očitanja letve
// (UmjerenjeOdsjecak, UmjerenjeNagib).
func (s Station) ImaUmjerenje() bool {
	return s.UmjerenjeOdsjecak != nil && s.UmjerenjeNagib != nil &&
		*s.UmjerenjeNagib >= NajmanjiNagibUmjerenja && *s.UmjerenjeNagib <= NajveciNagibUmjerenja
}

// Umjerenje je umjerenje mjernog uređaja letve: uređaj = odsječak + nagib ·
// letva, u cm. Nula vrijednost je letva bez umjerenja.
type Umjerenje struct {
	odsjecak, nagib float64
}

// Umjerenje je umjerenje letve, za računanje bez cijelog zapisa letve; bez
// njega ili s nagibom izvan granica (ImaUmjerenje) je nula vrijednost.
func (s Station) Umjerenje() Umjerenje {
	if !s.ImaUmjerenje() {
		return Umjerenje{}
	}
	return Umjerenje{odsjecak: *s.UmjerenjeOdsjecak, nagib: *s.UmjerenjeNagib}
}

// Ima javlja preračunavaju li se vrijednosti uređaja na letvu.
func (u Umjerenje) Ima() bool { return u.nagib != 0 }

// Umjeri preračunava vrijednost mjernog uređaja na letvu:
// letva = (uređaj − odsječak) / nagib. Bez umjerenja vraća vrijednost kakva jest.
func (u Umjerenje) Umjeri(uredjaj int) int {
	if !u.Ima() {
		return uredjaj
	}
	return int(math.Round((float64(uredjaj) - u.odsjecak) / u.nagib))
}

// Umjeri preračunava vrijednost mjernog uređaja na letvu (Umjerenje.Umjeri).
func (s Station) Umjeri(uredjaj int) int { return s.Umjerenje().Umjeri(uredjaj) }
