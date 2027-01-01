package models

import "strings"

// KljucNazivaNasipa svodi naziv nasipa na oblik po kojem se nazivi
// uspoređuju: bez razlike u velikim slovima, crticama i razmacima. Po njemu
// kartica dionice, pomoćnik i preimenovanje nasipa u registru nalaze objekte
// i naselja koji stoje uz nasip.
func KljucNazivaNasipa(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.NewReplacer("-", " ", "–", " ").Replace(s))), " ")
}
