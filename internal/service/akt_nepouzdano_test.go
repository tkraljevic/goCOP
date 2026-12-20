package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Nepouzdano očitanje i procjena ne ulaze u akt (nalaz pregleda #1129,
// Odluke (19. 12. 2026.)): zadani vodostaj akta je zadnji pouzdani, a
// tendencija se računa prema pouzdanom, i uz rukom upisan vodostaj.
// Okolina ima 310 cm prije tri i 320 cm prije dva sata; brojevi su izmišljeni.
func TestAktPreskaceNepouzdano(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	ocitanja := repository.NewReadingRepository(o.baza, ledger.New(o.baza, "test"))
	sad := time.Now().Truncate(time.Minute)
	for _, r := range []models.Reading{
		{MeasuredAt: time.Now().Add(-150 * time.Minute), LevelCm: new(400), VrstaBiljeske: models.BiljeskaProcjena},
		{MeasuredAt: time.Now().Add(-time.Hour), LevelCm: new(900), VrstaBiljeske: models.BiljeskaNepouzdano},
	} {
		r.ID, r.StationID, r.Source = uuid.New(), o.letva.ID.String(), models.ReadingSourceManual
		if err := ocitanja.Create(ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	izbor, err := o.akti.OcitanjaZaAkt(ctx, o.letva.ID.String(), 0)
	if err != nil || len(izbor) != 2 || *izbor[0].LevelCm != 320 {
		t.Fatalf("očitanja za akt %v (%v); želim samo pouzdana", izbor, err)
	}
	z := service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: models.AktUspostava, Stupanj: models.PhasePrep, Vrijedi: sad.Add(-time.Hour)}
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z)
	if err != nil {
		t.Fatal(err)
	}
	if a.VodostajCm == nil || *a.VodostajCm != 320 || a.Tendencija != models.TendencijaPorast {
		t.Errorf("zadani vodostaj akta %v, tendencija %s; želim 320 cm i porast", a.VodostajCm, a.Tendencija)
	}
	v := 330
	z.RucniCm, z.RucnoKad = &v, sad.Add(-30*time.Minute)
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z); err != nil || a.Tendencija != models.TendencijaPorast {
		t.Errorf("tendencija uz rukom upisan vodostaj: %v %v", err, a)
	}
}
