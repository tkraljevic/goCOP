package pomocnik

import (
	"regexp"
	"strings"
)

// Adrese računala ne izlaze iz alata (nalaz PROVJERE uz #923): greška
// razmjene i redak dnevnika znaju nositi IP adresu s portom, i Tailscale
// adresu (100.x, fd7a:…, ime na ts.net). Ime računala ostaje, adresa ne.
// Isto pravilo stranica Razmjena primjenjuje na polja (web.bezAdresa).
const skrivenaAdresa = "…"

var (
	ipv6UZagradama = regexp.MustCompile(`\[[0-9A-Fa-f:.%a-z]+\](:\d{1,5})?`)
	ipv4SPortom    = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}(:\d{1,5})?\b`)
	imeNaTsNet     = regexp.MustCompile(`(?i)\b[a-z0-9-]+(\.[a-z0-9-]+)*\.ts\.net(:\d{1,5})?\b`)
	mozdaIPv6      = regexp.MustCompile(`\b([0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f]{0,4}\b`)
	imeSPortom     = regexp.MustCompile(`\b[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*:\d{2,5}\b`)
	slovoImena     = regexp.MustCompile(`[A-Za-z]`)
	heksSlovo      = regexp.MustCompile(`[A-Fa-f]`)
)

// bezAdresa zamjenjuje u tekstu IPv4 i IPv6 adrese, ime:port i imena na
// ts.net s „…”. Vrijeme poput 10:14:05 nije adresa i ostaje.
func bezAdresa(s string) string {
	s = ipv6UZagradama.ReplaceAllString(s, skrivenaAdresa)
	s = ipv4SPortom.ReplaceAllString(s, skrivenaAdresa)
	s = imeNaTsNet.ReplaceAllString(s, skrivenaAdresa)
	s = mozdaIPv6.ReplaceAllStringFunc(s, func(m string) string {
		if strings.Contains(m, "::") || heksSlovo.MatchString(m) || strings.Count(m, ":") >= 4 {
			return skrivenaAdresa
		}
		return m
	})
	return imeSPortom.ReplaceAllStringFunc(s, func(m string) string {
		if slovoImena.MatchString(m) {
			return skrivenaAdresa
		}
		return m
	})
}
