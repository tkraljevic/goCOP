package web

import (
	"strings"
	"testing"
)

// Poruka nakon povlačenja prilika kaže da su vodostaji osvježeni samo kad
// je očitanje nađeno.
func TestPorukaOsvjezenja(t *testing.T) {
	if p := porukaOsvjezenja(true); !strings.Contains(p, "vodostaji su osvježeni") {
		t.Errorf("s očitanjem: %q", p)
	}
	if p := porukaOsvjezenja(false); strings.Contains(p, "vodostaji su osvježeni") || !strings.Contains(p, "nisu mijenjani") {
		t.Errorf("bez očitanja: %q", p)
	}
}
