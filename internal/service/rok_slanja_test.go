package service

import "time"

// PostaviRokSlanja skrati rok slanja akta za probu i vrati ono što ga vraća
func PostaviRokSlanja(rok time.Duration) func() {
	prije := rokSlanjaAkta
	rokSlanjaAkta = rok
	return func() { rokSlanjaAkta = prije }
}
