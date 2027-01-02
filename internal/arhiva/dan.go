package arhiva

import "time"

// sekundiDana je broj sekundi u danu.
const sekundiDana = 86400

// PocetakDana je početak UTC dana kojem pripada trenutak t, u sekundama od
// 1970. Dijeli prema dolje, pa i trenutak prije 1970. ostaje u svom danu:
// t%86400 je za negativan t negativan, pa bi t - t%86400 sat od 1. do 23.
// prebacio u idući dan.
func PocetakDana(t int64) int64 { return t - ((t%sekundiDana)+sekundiDana)%sekundiDana }

// danUZoni je početak dana (u 00:00 UTC) kojem trenutak t pripada u zadanoj
// zoni izvora. Za UTC je jednak PocetakDana; za našu zonu vrijednost zapisana
// s lokalnom ponoći 00:00 ostaje u svom danu umjesto da pripadne prethodnom.
func danUZoni(t int64, zona *time.Location) int64 {
	if zona == nil || zona == time.UTC {
		return PocetakDana(t)
	}
	l := time.Unix(t, 0).In(zona)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC).Unix()
}
