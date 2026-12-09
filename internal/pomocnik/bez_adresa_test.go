package pomocnik

import "testing"

// Adrese računala (i Tailscale) ne izlaze iz alata; vrijeme i obični
// brojevi ostaju. Adrese su izmišljene ili iz dokumentacijskih raspona.
func TestBezAdresa(t *testing.T) {
	for ulaz, treba := range map[string]string{
		"dial tcp 100.101.102.103:7443: i/o timeout":       "dial tcp …: i/o timeout",
		"veza s 192.0.2.10 prekinuta":                      "veza s … prekinuta",
		"dial tcp [fd7a:115c:a1e0::1]:7443: refused":       "dial tcp …: refused",
		"adresa fd7a:115c:a1e0:ab12::5 ne odgovara":        "adresa … ne odgovara",
		"get https://racunalo-a.tail0000.ts.net:7443/sync": "get https://…/sync",
		"racunalo-a.tail0000.ts.net ne odgovara":           "… ne odgovara",
		"dial tcp localhost:1160: refused":                 "dial tcp …: refused",
		"razmjena u 10:14:05 nije uspjela, pokušaj 3 od 5": "razmjena u 10:14:05 nije uspjela, pokušaj 3 od 5",
		"2001:0:0:0:0:0:0:1 i 2001:0db8::1":                "… i …",
	} {
		if got := bezAdresa(ulaz); got != treba {
			t.Errorf("%q: %q, treba %q", ulaz, got, treba)
		}
	}
}
