package plato

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
)

// Naučenost letve za popise: bez datoteke arhive kvar se ne prepoznaje,
// arhiva bez tablice i nenaučena letva daju „nije naučeno”, a letva se
// tada uči u pozadini. Letve i brojevi su izmišljeni (probnaBaza).
func TestNaucenostLetve(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)

	nema, err := sql.Open("sqlite", db.SamoZaCitanje(filepath.Join(t.TempDir(), "nema.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nema.Close() })
	if n := Novi(baza, nema, nil, nil).Naucenost(ctx, "donji-brod"); n != BezArhive {
		t.Errorf("bez datoteke arhive: %v", n)
	}
	if n := Novi(baza, nil, nil, nil).Naucenost(ctx, "donji-brod"); n != BezArhive {
		t.Errorf("bez arhive: %v", n)
	}

	pokvarena := probnaArhiva(t, map[string][]Tocka{"donji-brod": godisnji(2020, 400, 1, 0)})
	if _, err := pokvarena.Exec(`DROP TABLE spoj`); err != nil {
		t.Fatal(err)
	}
	if n := Novi(baza, pokvarena, nil, nil).Naucenost(ctx, "donji-brod"); n != Nenaucena {
		t.Errorf("arhiva bez tablice: %v", n)
	}

	arhiva := probnaArhiva(t, map[string][]Tocka{"donji-brod": godisnji(2020, 400, 1, 0)})
	p := Novi(baza, arhiva, nil, nil)
	if n := p.Naucenost(ctx, "donji-brod"); n != Nenaucena {
		t.Errorf("prije učenja: %v", n)
	}
	for rok := time.Now().Add(5 * time.Second); p.Naucenost(ctx, "donji-brod") != Naucena; {
		if time.Now().After(rok) {
			t.Fatal("letva se nije naučila u pozadini")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
