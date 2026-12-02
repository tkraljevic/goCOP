package peers

// Spojnica pri ulasku u mrežu koja je postojala i prije: razmjena je zove u
// transakciji upisa mreže, a njezin nastavak tek kad je upis prošao. Bez
// spojnice razmjena uz upis mreže ne radi ništa drugo.

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gocop/internal/db"
)

// Bez spojnice upis mreže koja je postojala i prije upiše samo mrežu:
// oznake prvog punjenja ostaju, jer razmjena za njih ne zna
func TestUpisMrezeBezSpojnice(t *testing.T) {
	for _, k := range []struct {
		ime     string
		postavi func(*Service)
	}{
		{"nije zadana", func(*Service) {}},
		{"zadana kao nil", func(s *Service) { s.PostaviPriPrimanjuUMrezu(nil) }},
	} {
		t.Run(k.ime, func(t *testing.T) {
			s := rubniCvor(t, "cop-primjerovo")
			db.KoristiIzmisljenePodatke(t)
			if _, err := db.SeedInitialData(s.db); err != nil {
				t.Fatal(err)
			}
			prije := broj(t, s.db, `SELECT COUNT(*) FROM punjenje_za_knjigu`)
			if prije == 0 {
				t.Fatal("punjenje nije ostavilo oznake")
			}
			k.postavi(s)
			if err := s.upisiMrezu(ctxRub, "Hrvatske vode", "kljuc-prvi", time.Now().UTC(), true); err != nil {
				t.Fatal(err)
			}
			if n := broj(t, s.db, `SELECT COUNT(*) FROM network`); n != 1 {
				t.Errorf("upisano je %d mreža, očekivana 1", n)
			}
			if n := broj(t, s.db, `SELECT COUNT(*) FROM punjenje_za_knjigu`); n != prije {
				t.Errorf("oznaka je %d, a prije upisa mreže bilo ih je %d", n, prije)
			}
		})
	}
}

// Spojnica se zove samo za mrežu koja je postojala i prije, s nazivom
// mreže. Kad upis mreže ne prođe (Commit padne), mreža nije upisana, a
// nastavak se ne zove; kad prođe, nastavak se zove jednom.
func TestNastavakPrimanjaTekNakonUpisa(t *testing.T) {
	var mreze []string
	nastavaka := 0
	spojnica := func(upis func(context.Context, *sql.Tx) error) PriPrimanjuUMrezu {
		return func(ctx context.Context, tx *sql.Tx, mreza string) (func(), error) {
			mreze = append(mreze, mreza)
			if err := upis(ctx, tx); err != nil {
				return nil, err
			}
			return func() { nastavaka++ }, nil
		}
	}
	bezUpisa := func(context.Context, *sql.Tx) error { return nil }

	// nova mreža: spojnica se ne zove
	nova := rubniCvor(t, "cop-primjerovo")
	nova.PostaviPriPrimanjuUMrezu(spojnica(bezUpisa))
	if err := nova.upisiMrezu(ctxRub, "Nova mreža", "kljuc-novi", time.Now().UTC(), false); err != nil {
		t.Fatal(err)
	}
	if len(mreze) != 0 || nastavaka != 0 {
		t.Fatalf("za novu mrežu spojnica je zvana za %v, nastavak %d puta", mreze, nastavaka)
	}

	// Commit padne: spojnica ostavi redak bez roditelja, a provjera
	// odgođenog stranog ključa javi se tek pri Commitu
	pada := rubniCvor(t, "cop-rubno")
	for _, upit := range []string{
		`CREATE TABLE roditelj (id TEXT PRIMARY KEY)`,
		`CREATE TABLE dijete (roditelj TEXT REFERENCES roditelj(id) DEFERRABLE INITIALLY DEFERRED)`,
	} {
		if _, err := pada.db.Exec(upit); err != nil {
			t.Fatal(err)
		}
	}
	pada.PostaviPriPrimanjuUMrezu(spojnica(func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO dijete (roditelj) VALUES ('nema-ga')`)
		return err
	}))
	if err := pada.upisiMrezu(ctxRub, "Hrvatske vode", "kljuc-prvi", time.Now().UTC(), true); err == nil {
		t.Fatal("upis mreže prošao je iako Commit ne može proći")
	}
	if len(mreze) != 1 || mreze[0] != "Hrvatske vode" {
		t.Errorf("spojnica je zvana za %v, očekivano [Hrvatske vode]", mreze)
	}
	if nastavaka != 0 {
		t.Errorf("nastavak je zvan %d puta iako upis mreže nije prošao", nastavaka)
	}
	if n := broj(t, pada.db, `SELECT COUNT(*) FROM network`); n != 0 {
		t.Errorf("upisano je %d mreža iako Commit nije prošao", n)
	}

	// isti upis bez retka koji smeta prođe, a nastavak se zove jednom
	pada.PostaviPriPrimanjuUMrezu(spojnica(bezUpisa))
	if err := pada.upisiMrezu(ctxRub, "Hrvatske vode", "kljuc-prvi", time.Now().UTC(), true); err != nil {
		t.Fatal(err)
	}
	if nastavaka != 1 {
		t.Errorf("nastavak je zvan %d puta, očekivano jednom", nastavaka)
	}
	if n := broj(t, pada.db, `SELECT COUNT(*) FROM network`); n != 1 {
		t.Errorf("upisano je %d mreža, očekivana 1", n)
	}
}
