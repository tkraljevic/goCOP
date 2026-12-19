package repository

import "gocop/internal/models"

// rucnoPouzdano je uvjet upita za ručno očitanje koje smije postaviti
// ispravak mjernom uređaju: bilješka mu je pouzdana (nije procjena, granica
// ni nepouzdano očitanje, kao models.ArhivaBiljeska.Pouzdana), a vrijednost
// nije sumnjiva ni rekonstruirana.
const rucnoPouzdano = `vrsta_biljeske NOT IN ('` + models.BiljeskaIznad + `', '` + models.BiljeskaIspod + `', '` +
	models.BiljeskaProcjena + `', '` + models.BiljeskaNepouzdano + `')
	AND quality NOT IN ('` + models.QualityUncertain + `', '` + models.QualityReconstructed + `')`
