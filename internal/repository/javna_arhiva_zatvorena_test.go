package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
)

// Kad postoje zaboravljena razdoblja za tražene letve i razdoblje, a arhiva
// nije otvorena, List i ListForGauges vraćaju očitanja iz baze i
// ErrArhivaZaboravljenih. Kad razdoblje ne dira zaborav ili kad ništa nije
// brisano, greške nema.
func TestDopuniIzArhiveZatvorenaJavljaGresku(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()

	// Bez ikakvih zaboravljenih razdoblja i bez arhive: ništa se ne mijenja.
	repo.PostaviJavnaIzArhive(func() *ArhivaRepository { return nil }, map[string]string{podrijetloJ: "hv-uzivo"})
	sva, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna})
	if err != nil || len(sva) != 2 {
		t.Fatalf("bez zaborava i bez arhive: %d očitanja, %v", len(sva), err)
	}
	sva, err = repo.ListForGauges(ctx, []string{letvaJavna}, nil, satJavni(1, 0), satJavni(5, 0))
	if err != nil || len(sva) != 2 {
		t.Fatalf("ListForGauges bez zaborava: %d očitanja, %v", len(sva), err)
	}

	// Upisano zaboravljeno razdoblje [01:00, 03:00), arhiva nije otvorena.
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{
		StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(3, 0),
	}); err != nil {
		t.Fatal(err)
	}
	sva, err = repo.List(ctx, ReadingFilter{StationID: letvaJavna})
	if !errors.Is(err, ErrArhivaZaboravljenih) || len(sva) != 2 {
		t.Fatalf("List uz zatvorenu arhivu: očekivano 2 očitanja i ErrArhivaZaboravljenih, dobiveno %d i %v", len(sva), err)
	}
	sva, err = repo.ListForGauges(ctx, []string{letvaJavna}, nil, satJavni(1, 0), satJavni(5, 0))
	if !errors.Is(err, ErrArhivaZaboravljenih) || len(sva) != 2 {
		t.Fatalf("ListForGauges uz zatvorenu arhivu: očekivano 2 očitanja i ErrArhivaZaboravljenih, dobiveno %d i %v", len(sva), err)
	}

	// Upit samo za novije razdoblje izvan zaborava [03:00, 06:00] prolazi bez greške.
	sva, err = repo.List(ctx, ReadingFilter{StationID: letvaJavna, From: satJavni(3, 0), To: satJavni(6, 0)})
	if err != nil || len(sva) != 1 {
		t.Fatalf("izvan zaborava: %d očitanja, %v", len(sva), err)
	}

	// Limit: 1 kad baza već ima novije očitanje (3.3. 06:00 > 3.3. 00:00) ne traži arhivu.
	sva, err = repo.List(ctx, ReadingFilter{StationID: letvaJavna, Limit: 1})
	if err != nil || len(sva) != 1 || !sva[0].MeasuredAt.Equal(satJavni(3, 6)) {
		t.Fatalf("Limit 1 s novijim očitanjem u bazi: %d očitanja, %v", len(sva), err)
	}

	// Limit: 1 kad baza nema ništa (obrisana sva očitanja) javlja ErrArhivaZaboravljenih.
	if _, err := repo.db.Exec(`DELETE FROM readings WHERE station_id = ?`, letvaJavna); err != nil {
		t.Fatal(err)
	}
	sva, err = repo.List(ctx, ReadingFilter{StationID: letvaJavna, Limit: 1})
	if !errors.Is(err, ErrArhivaZaboravljenih) || len(sva) != 0 {
		t.Fatalf("Limit 1 bez očitanja u bazi uz zaborav: %d očitanja, %v", len(sva), err)
	}

	// I kad PostaviJavnaIzArhive uopće nije pozvan (r.javna == nil), zaborav u bazi javlja grešku.
	repo.javna = nil
	sva, err = repo.List(ctx, ReadingFilter{StationID: letvaJavna, From: satJavni(1, 0), To: satJavni(5, 0)})
	if !errors.Is(err, ErrArhivaZaboravljenih) || len(sva) != 0 {
		t.Fatalf("r.javna == nil uz zaborav: %d očitanja, %v", len(sva), err)
	}
	// Donja granica kad je f.From noviji od zadnjeg u out.
	novije := satJavni(5, 0)
	if got := donjaGranicaPopisa(ReadingFilter{From: novije, Limit: 1}, []models.Reading{{MeasuredAt: satJavni(3, 6)}}); !got.Equal(novije) {
		t.Errorf("donjaGranicaPopisa = %v, očekivano %v", got, novije)
	}

	// Otvorena arhiva s Limit: 2 reže dopunjeni popis (pokriva out[:f.Limit]),
	// a zatvorena baza arhive vraća grešku iz javnaRazdoblja.
	repo2, arh2 := bazaSJavnim(t)
	if err := repo2.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{
		StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(3, 0),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo2.db.Exec(`DELETE FROM readings WHERE measured_at = ?`, satJavni(2, 7).UTC()); err != nil {
		t.Fatal(err)
	}
	if sva, err := repo2.List(ctx, ReadingFilter{StationID: letvaJavna, Limit: 2}); err != nil || len(sva) != 2 {
		t.Fatalf("otvorena arhiva uz Limit 2: %d, %v", len(sva), err)
	}
	if _, err := repo2.List(ctx, ReadingFilter{Limit: 1}); err != nil {
		t.Fatalf("opći popis bez StationID: %v", err)
	}
	arh2.Close()
	if _, err := repo2.List(ctx, ReadingFilter{StationID: letvaJavna}); err == nil {
		t.Error("zatvorena SQLite veza arhive trebala je vratiti grešku")
	}
	_ = time.UTC
}
