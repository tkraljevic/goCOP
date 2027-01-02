package repository

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// IstiBrojevi vraća listove istog vodočuvara u istoj godini koji dijele isti
// redni broj (broj > 0), a ListoviSBrojem vraća sve listove tog broja u
// knjizi. Druga godina, druga osoba i nacrti bez broja ne ulaze.
func TestIstiBrojeviIListoviSBrojem(t *testing.T) {
	p := noviDnevniciProbe(t)
	repo := NewVodocuvarRepository(p.baza, p.repo.rec)
	ctx := context.Background()

	pero, ivo := uuid.NewString(), uuid.NewString()
	spremi := func(userID, ime string, god int, mj time.Month, dan, broj int) *models.VodocuvarskiList {
		t.Helper()
		l := &models.VodocuvarskiList{
			ID: uuid.Must(uuid.NewV7()).String(), UserID: userID, Ime: ime, Sektor: "P", AreaID: 1,
			Datum: time.Date(god, mj, dan, 0, 0, 0, 0, models.Zagreb), Broj: broj, Od: "07:00", Do: "15:00", Opis: "obilazak",
		}
		if err := repo.Save(ctx, l); err != nil {
			t.Fatal(err)
		}
		return l
	}

	l1 := spremi(pero, "Pero Perić", 2026, time.May, 4, 14)
	l2 := spremi(pero, "Pero Perić", 2026, time.May, 5, 14)
	spremi(pero, "Pero Perić", 2026, time.May, 6, 15)
	spremi(pero, "Pero Perić", 2025, time.May, 4, 14)
	spremi(ivo, "Ivo Ivić", 2026, time.May, 4, 14)
	spremi(pero, "Pero Perić", 2026, time.May, 7, 0)
	spremi(pero, "Pero Perić", 2026, time.May, 8, 0)

	isti, err := repo.IstiBrojevi(ctx)
	if err != nil {
		t.Fatalf("IstiBrojevi: %v", err)
	}
	if len(isti) != 2 || isti[0].ID != l1.ID || isti[1].ID != l2.ID {
		t.Fatalf("IstiBrojevi: %+v, želi [%s, %s]", isti, l1.ID, l2.ID)
	}

	sBrojem, err := repo.ListoviSBrojem(ctx, pero, 2026, 14)
	if err != nil || len(sBrojem) != 2 || sBrojem[0].ID != l1.ID || sBrojem[1].ID != l2.ID {
		t.Fatalf("ListoviSBrojem: %+v %v", sBrojem, err)
	}
	if bez, err := repo.ListoviSBrojem(ctx, pero, 2026, 0); err != nil || len(bez) != 0 {
		t.Errorf("ListoviSBrojem za broj 0: %+v %v", bez, err)
	}

	if err := p.baza.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.IstiBrojevi(ctx); err == nil {
		t.Error("IstiBrojevi na zatvorenoj bazi bez greške")
	}
	if _, err := repo.ListoviSBrojem(ctx, pero, 2026, 14); err == nil {
		t.Error("ListoviSBrojem na zatvorenoj bazi bez greške")
	}
}

// Na bazi s više tisuća listova IstiBrojevi prvo grupiranjem nalazi ponovljene
// brojeve, a zatim indeksom čita samo listove tih skupina — bez koreliranog
// podupita po svakom retku.
func TestIstiBrojeviPlanNaPunoListova(t *testing.T) {
	p := noviDnevniciProbe(t)
	repo := NewVodocuvarRepository(p.baza, p.repo.rec)
	ctx := context.Background()

	tx, err := p.baza.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO vodocuvarski_listovi
		(id, user_id, ime, sektor, area_id, datum, broj, od, do_, created_at, updated_at)
		VALUES (?, ?, ?, 'P', 1, ?, ?, '07:00', '15:00', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	pocetak := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	for osoba := 0; osoba < 20; osoba++ {
		uid := fmt.Sprintf("vodocuvar-%02d", osoba)
		ime := fmt.Sprintf("Osoba %02d", osoba)
		for god := 0; god < 2; god++ {
			bazaDana := pocetak.AddDate(god, 0, 0)
			for dan := 0; dan < 100; dan++ {
				broj := dan + 1
				if osoba == 7 && god == 1 && dan == 50 {
					broj = 12 // jedan ponovljeni par među 4000 listova
				}
				id := fmt.Sprintf("l-%02d-%d-%03d", osoba, god, dan)
				datum := bazaDana.AddDate(0, 0, dan).Format("2006-01-02")
				if _, err := stmt.ExecContext(ctx, id, uid, ime, datum, broj); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.baza.ExecContext(ctx, `ANALYZE`); err != nil {
		t.Fatal(err)
	}

	rows, err := p.baza.QueryContext(ctx, `EXPLAIN QUERY PLAN `+upitIstihBrojeva)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var koraci []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		koraci = append(koraci, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(koraci, "\n")
	if strings.Contains(plan, "CORRELATED") {
		t.Fatalf("plan koristi korelirani podupit:\n%s", plan)
	}
	for _, mora := range []string{"skupine", "GROUP BY", "SEARCH vodocuvarski_listovi USING INDEX idx_vodocuvarski_user"} {
		if !strings.Contains(plan, mora) {
			t.Errorf("plan nema %q:\n%s", mora, plan)
		}
	}

	isti, err := repo.IstiBrojevi(ctx)
	if err != nil {
		t.Fatalf("IstiBrojevi: %v", err)
	}
	if len(isti) != 2 || isti[0].ID != "l-07-1-011" || isti[1].ID != "l-07-1-050" || isti[0].Broj != 12 || isti[1].Broj != 12 {
		t.Fatalf("očekivana točno dva lista broja 12, dobiveno: %+v", isti)
	}
}
