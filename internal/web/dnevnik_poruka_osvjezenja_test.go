package web

import (
	"strings"
	"testing"

	"gocop/internal/service"
)

// Poruka nakon povlačenja prilika kaže da su vodostaji osvježeni samo kad
// je očitanje nađeno, a kad se očitanja ne daju pročitati, ne kaže da ih
// nema.
func TestPorukaOsvjezenja(t *testing.T) {
	if p := porukaOsvjezenja(service.VodostajiOsvjezeni); p != "Vremenske prilike i vodostaji su osvježeni." {
		t.Errorf("s očitanjem: %q", p)
	}
	if p := porukaOsvjezenja(service.VodostajiBezOcitanja); p != "Vremenske prilike su osvježene. Vodostaji nisu mijenjani jer za njih nema očitanja." {
		t.Errorf("bez očitanja: %q", p)
	}
	if p := porukaOsvjezenja(service.VodostajiNeCitaju); !strings.Contains(p, "sad ne daju pročitati") || strings.Contains(p, "nema očitanja") {
		t.Errorf("bez čitanja: %q", p)
	}
}
