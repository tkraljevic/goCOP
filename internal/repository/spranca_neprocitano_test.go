package repository

import (
	"context"
	"testing"

	"gocop/internal/models"
)

// Kad špranča sektora ne postoji, GetSpranca vraća zadanu bez greške.
// Kad je zapis pokvaren ili se tablica ne da pročitati, vraća praznu
// strukturu i grešku kako nitko ne bi šutke dobio zadani tekst.
func TestGetSprancaGreskaNeVracaZadanu(t *testing.T) {
	baza, repo := bazaAkata(t)
	ctx := context.Background()

	// Sektor bez spremljene špranče: zadana radi kao dosad.
	sp, err := repo.GetSpranca(ctx, "P")
	if err != nil {
		t.Fatalf("bez zapisa ne smije biti greške: %v", err)
	}
	if sp.Osnova != models.ZadanaSpranca("P").Osnova {
		t.Errorf("bez zapisa nije zadana špranca: %+v", sp)
	}

	// Pokvaren JSON: greška i prazna špranca (ne zadana).
	if _, err := baza.Exec(`INSERT INTO akti_sprance (sektor, podaci, updated_at) VALUES ('P', 'nije json', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	sp, err = repo.GetSpranca(ctx, "P")
	if err == nil {
		t.Fatal("pokvaren zapis mora vratiti grešku")
	}
	if sp.Osnova != "" || sp.Zavrsno != "" {
		t.Errorf("pokvaren zapis ne smije vratiti zadanu šprancu: %+v", sp)
	}

	// Nedostupna tablica: greška i prazna špranca.
	if _, err := baza.Exec(`ALTER TABLE akti_sprance RENAME TO akti_sprance_nema`); err != nil {
		t.Fatal(err)
	}
	sp, err = repo.GetSpranca(ctx, "P")
	if err == nil {
		t.Fatal("nedostupna tablica mora vratiti grešku")
	}
	if sp.Osnova != "" || sp.Zavrsno != "" {
		t.Errorf("nedostupna tablica ne smije vratiti zadanu šprancu: %+v", sp)
	}
}
