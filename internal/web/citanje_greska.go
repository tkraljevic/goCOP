package web

import "strings"

// spojiPorukuGreske dodaje novu poruku postojećoj bez gubitka prethodne.
func spojiPorukuGreske(postojeca, nova string) string {
	if nova == "" {
		return postojeca
	}
	if postojeca == "" {
		return nova
	}
	return postojeca + " " + nova
}

// porukaNeprocitanih slaže kratku poruku za korisnika kad dio ili svi podaci
// stranice trenutačno nisu pročitani; tehnička greška ide samo u dnevnik.
func porukaNeprocitanih(nedostaje []string, sve bool) string {
	if len(nedostaje) == 0 {
		return ""
	}
	if sve {
		return "Podaci se trenutačno ne daju pročitati (" + strings.Join(nedostaje, ", ") + ")."
	}
	return "Dio podataka trenutačno se ne da pročitati; nedostaje: " + strings.Join(nedostaje, ", ") + "."
}
