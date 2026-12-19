package arhiva

import "gocop/internal/models"

// UlaziURucni javlja ide li ručno očitanje vodostaja u arhivu: samo stvarno
// očitanje s letve. Ne ide sumnjivo ni preračunato, ni očitanje uz koje je
// bilješka „procjena”, „nepouzdano”, „voda preko letve” ili „letva na
// suhom” (ArhivaBiljeska.Pouzdana), ni vrijednost koja ne može biti
// vodostaj. Isto pravilo vrijedi za svježu arhivu, za „Uloži” i za
// pospremanje, da ih sve tri vide jednako (nalaz pregleda #1113).
func UlaziURucni(kvaliteta, vrsta string, cm float64) bool {
	return kvaliteta != models.QualityUncertain && kvaliteta != models.QualityReconstructed &&
		models.ArhivaBiljeska{Vrsta: vrsta}.Pouzdana() && MogucaVrijednost("vodostaj", cm)
}
