package web

import (
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/prognoza"
)

// Čitač daje vodostaj u satu izdanja; bez čitača, izdanja ili baze ništa,
// pa kartica broji porast od dana 0.
func TestPolazistaZa(t *testing.T) {
	put := filepath.Join(t.TempDir(), "p.db")
	baza, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO izdane (letva, velicina, izdano, ciljni, vrijednost, dolje, gore, model)
		VALUES ('batina', 'vodostaj', 100, 100, -53, 0, 0, 'proba')`); err != nil {
		t.Fatal(err)
	}
	baza.Close()
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	izdano := time.Unix(100*3600, 0)
	if p, err := c.PolazistaZa(izdano); err != nil || p["batina"] != -53 {
		t.Errorf("polazišta %v, %v", p, err)
	}
	if p, err := c.PolazistaZa(time.Time{}); err != nil || p != nil {
		t.Errorf("bez izdanja %v, %v", p, err)
	}
	var nema *CitacPrognoza
	if p, err := nema.PolazistaZa(izdano); err != nil || p != nil {
		t.Errorf("bez čitača %v, %v", p, err)
	}
	c.Close()
	if p, err := c.PolazistaZa(izdano); err == nil || p != nil {
		t.Errorf("zatvorena baza %v, %v", p, err)
	}
}
