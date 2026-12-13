package peers_test

import (
	"testing"

	"gocop/internal/razmjena"
)

// Računalo javlja drugome koju kartu bez interneta ima (samo za prikaz na
// Stanju razmjene, Odluke (18. 11. 2026.), Administracija 8): nakon
// razmjene drugo računalo zna otisak i je li karta složena, a pločica
// ovog računala pokazuje i vlastitu
func TestRazmjenaJavljaKartu(t *testing.T) {
	smanjiOgrade(t, 64<<10, 64<<10, 16<<10)
	k, _, izvor := kartaUDijelovima(t, 300_000, 16<<10, 31)
	o := &opisKarte{}
	o.postavi(&k)
	cv := clanovi(t, "cop-osijek", "laptop-baranja")
	a, l := cv[0], cv[1]
	if prijenos(l).Znanje() != nil {
		t.Fatal("bez prijenosa karata znanje o karti mora biti nil")
	}
	postaviKarte(t, a, izvor, o.citaj, nil)
	postaviKarte(t, l, t.TempDir(), o.citaj, nil)
	smiri(a)
	smiri(l)
	if z := prijenos(l).Znanje(); z == nil || z.Otisak != k.Otisak || z.Slozena || z.Svih != len(k.Dijelovi) {
		t.Fatalf("prije prijenosa: %+v", z)
	}
	if _, _, err := l.SyncWith(ctxRub, a.Node().ID); err != nil {
		t.Fatal(err)
	}
	stanja, err := l.SyncStates(ctxRub)
	if err != nil {
		t.Fatal(err)
	}
	if z := kartaUZnanju(t, razmjena.Znanje{Dodatno: stanja[a.Node().ID].Dodatno}); z == nil || z.Otisak != k.Otisak || !z.Slozena || z.Dijelova != len(k.Dijelovi) {
		t.Errorf("što L zna o karti A: %+v", z)
	}
	// pločicu ovog računala web slaže iz prijenosa karte (Znanje), ne iz
	// stanja razmjene
	if z := prijenos(l).Znanje(); z == nil || z.Otisak != k.Otisak {
		t.Errorf("pločica L o svojoj karti: %+v", z)
	}

	// bez opisa karte računalo javlja da je nema
	prazno := &opisKarte{}
	b := clanovi(t, "ured-vukovar")[0]
	postaviKarte(t, b, t.TempDir(), prazno.citaj, nil)
	smiri(b)
	if z := prijenos(b).Znanje(); z == nil || z.Otisak != "" {
		t.Errorf("bez karte: %+v", z)
	}
}
