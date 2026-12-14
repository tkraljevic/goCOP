package web

import (
	"context"
	"testing"
)

// Srednji protok za get_station dolazi iz arhive letve; deset dana
// siječnja nije puna godina ni pun mjesec, pa broja nema. Bez arhive i bez
// stranica letve je prazan.
func TestSrednjiProtokPomocnika(t *testing.T) {
	ctx := context.Background()
	s, st := posluziteljPovijesti(t, arhivaKrajnosti(t))
	sp, err := s.KrajnostiPomocnika().SrednjiProtok(ctx, st)
	if err != nil || sp.Dana != 9 || sp.Godisnji.Godina != 0 || sp.Mjesecni[0].Godina != 0 {
		t.Errorf("iz arhive %+v %v", sp, err) // 8. 1. je samo preračunat, pa ga nema
	}
	bez, st2 := posluziteljPovijesti(t, nil)
	if sp, err := bez.KrajnostiPomocnika().SrednjiProtok(ctx, st2); err != nil || sp.Dana != 0 {
		t.Errorf("bez arhive %+v %v", sp, err)
	}
	if sp, err := (&Server{}).KrajnostiPomocnika().SrednjiProtok(ctx, st); err != nil || sp.Dana != 0 {
		t.Errorf("bez stranica letve %+v %v", sp, err)
	}
}
