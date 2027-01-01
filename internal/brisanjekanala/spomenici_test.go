package brisanjekanala

import (
	"testing"

	"gocop/internal/ledger"
)

// Svaka tablica iz koraka brisanja ima pravilo vlastitog spomenika, i
// nijedno pravilo nije za tablicu koju brisanje kanala ne dira. Tablica bez
// pravila dobila bi spomenik samo uz isti sadržaj, pa bi se zapis koji je
// drugo računalo obrisalo nakon brisanja kanala mogao vratiti.
func TestSvakiEntitetImaPraviloSpomenika(t *testing.T) {
	brise := map[string]bool{}
	for _, vrsta := range []string{ledger.ChannelReadings, ledger.ChannelJournals, ledger.ChannelPrijave, ledger.ChannelVodocuvar} {
		koraci := koraciBrisanja(vrsta)
		if len(koraci) == 0 {
			t.Errorf("vrsta %s nema koraka brisanja", vrsta)
		}
		for _, k := range koraci {
			brise[k.Tablica] = true
			if Spomenici[k.Tablica] == nil {
				t.Errorf("%s: tablica %s nema pravilo spomenika", vrsta, k.Tablica)
			}
		}
	}
	for entitet := range Spomenici {
		if !brise[entitet] {
			t.Errorf("pravilo spomenika za %s, a brisanje kanala tu tablicu ne dira", entitet)
		}
	}
	if len(Prijava().Spomenici) != len(Spomenici) {
		t.Error("prijava ne nosi pravila spomenika")
	}
}
