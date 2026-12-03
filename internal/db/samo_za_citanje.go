package db

import "gocop/internal/adresabaze"

// SamoZaCitanje je adresabaze.SamoZaCitanje. Program tako otvara svaku vezu
// koja smije samo čitati: arhivu, bazu očitanja i bazu prognoza. Do
// 13. 10. 2026. neke su se otvarale s „?mode=ro” iza običnog puta i mogle su
// pisati; zašto, piše uz adresabaze.SamoZaCitanje.
func SamoZaCitanje(put string) string {
	return adresabaze.SamoZaCitanje(put)
}
