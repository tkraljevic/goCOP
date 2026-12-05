package models

import "testing"

// Protok iz krivulje nije izmjeren i ne smije se tako zvati (očitanja,
// 18. 11. 2026.: „izmjereno, iz krivulje (izračunat …)”)
func TestOpisProtoka(t *testing.T) {
	for _, c := range []struct{ metoda, biljeska, zelim string }{
		{"", "", "izmjereno"},
		{FlowMethodADCP, "", "izmjereno, ADCP"},
		{FlowMethodKrilo, "mjerila ekipa", "izmjereno, hidrometrijsko krilo (mjerila ekipa)"},
		{FlowMethodProcjena, "", "procjena"},
		{FlowMethodKrivulja, "", "iz krivulje"},
		{FlowMethodKrivulja, "krivulja HV", "iz krivulje (krivulja HV)"},
		{FlowMethodKrivulja, BiljeskaNaseKrivulje, "iz krivulje goCOP-a, izvor nije dao protok"},
		{"", BiljeskaNaseKrivulje, "izmjereno (" + BiljeskaNaseKrivulje + ")"},
		{FlowMethodKrivulja, BiljeskaIspravljenogVodostaja + "12,5" + krajBiljeskeIspravljenog, "iz krivulje goCOP-a, iz ispravljenog vodostaja"},
		{FlowMethodKrivulja, "krivulja HV; " + BiljeskaNeispravljenogUredjaja, "kako ga je dao izvor, uz neispravljenu vrijednost uređaja"},
		{"", BiljeskaNeispravljenogUredjaja, "kako ga je dao izvor, uz neispravljenu vrijednost uređaja"},
	} {
		if got := OpisProtoka(c.metoda, c.biljeska); got != c.zelim {
			t.Errorf("OpisProtoka(%q, %q) = %q, želim %q", c.metoda, c.biljeska, got, c.zelim)
		}
	}
}
