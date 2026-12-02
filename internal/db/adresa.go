package db

import "gocop/internal/adresabaze"

// Adresu baze slaže paket adresabaze. Ovdje su omotnice istih imena (Adresa,
// ZaPisanje, SamoZaCitanje, TrajniUpis i UpisOdPocetka), da pozivi u ostatku
// programa ostanu kakvi jesu. Kako se adresa slaže, piše uz adresabaze.

// Adresa je adresabaze.Adresa.
func Adresa(put string, postavke ...string) string {
	return adresabaze.Adresa(put, postavke...)
}

// ZaPisanje je adresabaze.ZaPisanje: adresa svake baze u koju program piše.
func ZaPisanje(put string, postavke ...string) string {
	return adresabaze.ZaPisanje(put, postavke...)
}
