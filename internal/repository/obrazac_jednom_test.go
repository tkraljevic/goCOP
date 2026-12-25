package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Upis iz obrasca koji baza ne može provjeriti ili odbije vraća grešku i ne
// upiše ništa; ne smije se javiti kao već upisan
func TestUpisIzObrascaKadBazaOdbije(t *testing.T) {
	zatvorena, prekini := context.WithCancel(context.Background())
	prekini()
	for _, s := range []struct {
		naziv, kvar string
		ctx         context.Context
	}{
		{"zahtjev je prekinut", "", zatvorena},
		{"nema tablice", `ALTER TABLE mts_promet RENAME TO a; ALTER TABLE readings RENAME TO b`, t.Context()},
		{"nema knjige", `ALTER TABLE record_versions RENAME TO c`, t.Context()},
		{"upis odbijen", `CREATE TRIGGER ne1 BEFORE INSERT ON mts_promet BEGIN SELECT RAISE(ABORT, 'ne'); END;
			CREATE TRIGGER ne2 BEFORE INSERT ON readings BEGIN SELECT RAISE(ABORT, 'ne'); END`, t.Context()},
	} {
		t.Run(s.naziv, func(t *testing.T) {
			o := novaOkolinaOcitanja(t)
			if _, err := o.baza.Exec(s.kvar); err != nil {
				t.Fatal(err)
			}
			veza := uuid.NewString()
			redci := []models.Promet{{VrstaID: "lopata", Vrsta: models.PrometPrimka, Sektor: "P", SkladisteID: "primjerovo", Kolicina: 3, VezaID: veza}}
			if err := NewMtsRepository(o.baza, o.rec).SavePrometJednom(s.ctx, veza, redci); err == nil || errors.Is(err, ErrObrazacUpisan) {
				t.Errorf("promet: %v", err)
			}
			rd := &models.Reading{ID: uuid.New(), StationID: letvaPrimjerovo, MeasuredAt: u2026(3, 1, 7, 0), LevelCm: cmVodostaja(12), Source: models.ReadingSourceManual}
			if err := o.repo.CreateJednom(s.ctx, rd); err == nil || errors.Is(err, ErrObrazacUpisan) {
				t.Errorf("očitanje: %v", err)
			}
		})
	}
}
