package db

import "gocop/internal/adresabaze"

// Adresa, ZaPisanje i SamoZaCitanje slaže paket adresabaze; ovdje su
// omotnice istih imena, da pozivi u ostatku programa ostanu kakvi jesu.

// Adresa je adresa baze s postavkama, npr.
// Adresa(put, "_pragma=busy_timeout(5000)"). Put se šifrira kao „file:”
// adresa. Uz običan put i „?” iza njega mapa s „?” ili „#” u imenu kvari
// adresu: SQLite otvori drugu datoteku, a postavke se izgube ili ne prođu.
// Baza u memoriji (":memory:") i adresa koja već počinje s „file:” ostaju
// kakve jesu, a postavke se samo dopišu.
func Adresa(put string, postavke ...string) string {
	return adresabaze.Adresa(put, postavke...)
}

// ZaPisanje je adresa baze u koju program piše: Adresa s trajnim upisom
// (TrajniUpis), s pravom pisanja od početka transakcije (UpisOdPocetka)
// i s čekanjem do pet sekundi kad bazu drži drugi pisac. Bez čekanja bi
// transakcija koja traži pravo pisanja na početku odmah pala.
func ZaPisanje(put string, postavke ...string) string {
	return adresabaze.ZaPisanje(put, postavke...)
}
