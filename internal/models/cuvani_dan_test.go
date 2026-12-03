package models

import (
	"errors"
	"strings"
	"testing"
)

// Oznaka dana traži datum i razlog do 500 znakova; razmaci oko razloga
// odlaze
func TestProvjeraCuvanogDana(t *testing.T) {
	for _, c := range []struct {
		d   CuvaniDan
		err error
	}{
		{CuvaniDan{Dan: "2026-10-28", Razlog: " val "}, nil},
		{CuvaniDan{Dan: "2026-10-28", Razlog: strings.Repeat("č", 500)}, nil},
		{CuvaniDan{Dan: "2026-02-30", Razlog: "val"}, ErrDanCuvanja},
		{CuvaniDan{Dan: "2026-10-28"}, ErrRazlogCuvanja},
		{CuvaniDan{Dan: "2026-10-28", Razlog: strings.Repeat("č", 501)}, ErrDugRazlog},
	} {
		if err := c.d.Provjeri(); !errors.Is(err, c.err) {
			t.Errorf("%q: %v, treba %v", c.d.Dan, err, c.err)
		}
	}
	d := CuvaniDan{Dan: "2026-10-28", Razlog: " val "}
	if d.Provjeri() != nil || d.Razlog != "val" {
		t.Errorf("razlog nakon provjere %q", d.Razlog)
	}
}
