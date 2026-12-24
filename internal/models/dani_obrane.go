package models

import "time"

// BrojDanaObrane je trajanje obrane u danima kalendara po hrvatskom vremenu, s
// danom početka i danom završetka (Odluke (23. 12. 2026.)): obrana od 23 h do
// 1 h idućeg dana trajala je dva dana. Kad je dan kraja prije dana početka,
// vraća nulu. Izvješće, stranice letve i dionice, Excel i dnevnik COP-a broje
// ovom funkcijom, da za istu obranu pišu isti broj.
func BrojDanaObrane(od, do time.Time) int {
	a, b := podneDana(od), podneDana(do)
	if b.Before(a) {
		return 0
	}
	return int(b.Sub(a).Hours()/24) + 1
}

// podneDana je podne tog hrvatskog dana u UTC-u. Tako je između dva dana
// uvijek cijeli broj puta 24 sata, i preko promjene sata u ožujku i listopadu.
func podneDana(t time.Time) time.Time {
	d := t.In(Zagreb)
	return time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, time.UTC)
}
