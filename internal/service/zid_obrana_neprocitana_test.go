package service

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Kad se akti ili epizode sektora ne daju pročitati, StanjeObrane ne smije
// izgledati mirno; kad je pročitan samo dio, pokazuje što jest i kaže što nedostaje.
func TestZidStanjeNeprocitanaObrana(t *testing.T) {
	ctx := context.Background()
	uprava := &models.UserPermissions{IsGlobalAdmin: true}
	sektori := []models.Sector{{ID: "P", CenterCop: "COP Primjerovo"}}

	t.Run("akti neuspješni bez epizoda", func(t *testing.T) {
		z := &ZidService{}
		z.SetStanjaSektora(func(context.Context, string, time.Time) (map[string]models.StanjeObrane, error) {
			return nil, errors.New("baza akata zaključana")
		})
		st := z.Stanje(ctx, uprava, sektori, nil, nil)
		if len(st) != 1 || !st[0].ObranaNeprocitana || !slices.Equal(st[0].ObranaNedostaje, []string{"akti obrane"}) {
			t.Fatalf("stanje: %+v", st)
		}
		if st[0].Mirno() {
			t.Error("nepročitana obrana ne smije biti Mirno()")
		}
	})

	t.Run("epizode neuspješne, akti pročitani", func(t *testing.T) {
		z := &ZidService{episodes: repository.NewEpisodeRepository(zatvorenaBaza(t))}
		z.SetStanjaSektora(func(context.Context, string, time.Time) (map[string]models.StanjeObrane, error) {
			return map[string]models.StanjeObrane{"P.1.1": stanjeSa(models.PhaseRegular)}, nil
		})
		st := z.Stanje(ctx, uprava, sektori, nil, nil)
		if len(st) != 1 || st[0].DionicaUObr != 1 || st[0].Stadij != models.PhaseRegular || !st[0].ObranaNeprocitana {
			t.Fatalf("djelomično čitanje: %+v", st)
		}
		if !slices.Equal(st[0].ObranaNedostaje, []string{"ranija proglašenja"}) {
			t.Errorf("nedostaje: %v", st[0].ObranaNedostaje)
		}
	})

	t.Run("oba izvora obrane neuspješna i dnevnik neuspješan", func(t *testing.T) {
		baza, rec := zatvorenaBaza(t)
		z := &ZidService{
			episodes: repository.NewEpisodeRepository(baza, rec),
			journals: repository.NewJournalRepository(baza, rec),
		}
		z.SetStanjaSektora(func(context.Context, string, time.Time) (map[string]models.StanjeObrane, error) {
			return nil, errors.New("akti nedostupni")
		})
		st := z.Stanje(ctx, uprava, sektori, nil, nil)
		if len(st) != 1 || !st[0].ObranaNeprocitana || !st[0].DnevnikNeprocitan || st[0].Mirno() {
			t.Fatalf("sve neuspješno: %+v", st)
		}
		if !slices.Equal(st[0].ObranaNedostaje, []string{"akti obrane", "ranija proglašenja"}) {
			t.Errorf("nedostaje: %v", st[0].ObranaNedostaje)
		}
	})

	t.Run("dnevnik i izvješća neuspješni, obrana pročitana", func(t *testing.T) {
		baza, rec := zatvorenaBaza(t)
		izv := &IzvjescaService{
			repo:      repository.NewIzvjescaRepository(baza, rec),
			sektorska: repository.NewSektorskaIzvjescaRepository(baza, rec),
		}
		mts := &MtsService{repo: repository.NewMtsRepository(baza, rec)}
		z := &ZidService{journals: repository.NewJournalRepository(baza, rec)}
		z.SetStanjaSektora(func(context.Context, string, time.Time) (map[string]models.StanjeObrane, error) {
			return nil, nil
		})
		st := z.Stanje(ctx, uprava, sektori, izv, mts)
		if len(st) != 1 || st[0].ObranaNeprocitana || !st[0].DnevnikNeprocitan || !st[0].SektorskoNeprocitano || st[0].Mirno() {
			t.Fatalf("djelomično: %+v", st)
		}
	})

	t.Run("pročitana dnevna i sektorska izvješća", func(t *testing.T) {
		baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izv.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { baza.Close() })
		for _, q := range []string{
			`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
			`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica', '')`,
			`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'a', '2026-01-01', '2026-01-01')`,
		} {
			if _, err := baza.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		rec := ledger.New(baza, "test")
		izvRepo := repository.NewIzvjescaRepository(baza, rec)
		sektRepo := repository.NewSektorskaIzvjescaRepository(baza, rec)
		danas := pocetakDana(time.Now().In(models.Zagreb))
		sad := time.Now()
		if err := izvRepo.Save(ctx, &models.DnevnoIzvjesce{
			ID: "izv-1", SectionCode: "P.1.1", Dan: danas, Stadij: models.PhasePrep, PredanoAt: &sad,
		}); err != nil {
			t.Fatal(err)
		}
		if err := sektRepo.Save(ctx, &models.SektorskoIzvjesce{ID: "sekt-1", Sektor: "P", Dan: danas}); err != nil {
			t.Fatal(err)
		}
		izv := &IzvjescaService{repo: izvRepo, sektorska: sektRepo}
		z := &ZidService{}
		st := z.Stanje(ctx, uprava, sektori, izv, nil)
		if len(st) != 1 || st[0].DanasIzvjesca != 1 || !st[0].Sektorsko || st[0].SektorskoNeprocitano {
			t.Fatalf("izvješća pročitana: %+v", st)
		}
	})
}
