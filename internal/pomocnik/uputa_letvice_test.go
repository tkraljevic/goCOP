package pomocnik

import (
	"strings"
	"testing"
)

// Uputa kaže da se postupci obrane provjeravaju u Pomoći, kome se javlja
// pojava na nasipu (Odluke 12. 12. 2026.), da su imena iz alata, da Letvica
// govori u ženskom rodu i samo hrvatskim riječima. Opis search_knowledge
// pokriva i postupke obrane, da ga model ne preskoči kad pitanje nije o
// programu.
func TestUputaPostupciObrane(t *testing.T) {
	uputa := strings.Join(strings.Fields(uputaLetviceTekst), " ")
	for _, mora := range []string{
		"o postupku ili pojmu obrane od poplava",
		"prvo pozovi `search_knowledge`. Postupak ne opisuj iz sjećanja.",
		"javlja voditelju COP-a i rukovoditelju dionice, a kad je nešto ozbiljno, i rukovoditelju branjenog područja",
		"zadužene na njoj iz `get_section`",
		"imenom iz alata, nikad iz sjećanja",
		"Letvica je ženskog roda",
		"nikad riječ ili znak iz drugog jezika i nikad izmišljenu riječ",
	} {
		if !strings.Contains(uputa, mora) {
			t.Errorf("uputa nema %q", mora)
		}
	}
	for _, a := range OsnovniAlati(Izvori{}) {
		if a.Ime == "search_knowledge" {
			if !strings.Contains(a.Opis, "o postupcima i pojmovima obrane od poplava") {
				t.Errorf("opis search_knowledge ne spominje postupke obrane: %s", a.Opis)
			}
			return
		}
	}
	t.Fatal("nema alata search_knowledge")
}
