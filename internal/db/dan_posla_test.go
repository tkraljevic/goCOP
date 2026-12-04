package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// Dan posla se pamti po poslu i zamjenjuje novim; posao koji još nije
// završio nema dan, a bez tablice se javi greška.
func TestDanPosla(t *testing.T) {
	baza, err := OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if err := InitSchema(baza); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	kad := time.Date(2026, 12, 4, 3, 10, 0, 0, time.UTC)
	if dan, err := DanPosla(ctx, baza, "brisanje_javnih"); err != nil || dan != "" {
		t.Fatalf("prije prvog posla: %q, %v", dan, err)
	}
	for _, dan := range []string{"2026-12-03", "2026-12-04"} {
		if err := UpisiDanPosla(ctx, baza, "brisanje_javnih", dan, kad); err != nil {
			t.Fatal(err)
		}
	}
	if err := UpisiDanPosla(ctx, baza, "svjeza_arhiva", "2026-12-02", kad); err != nil {
		t.Fatal(err)
	}
	if dan, err := DanPosla(ctx, baza, "brisanje_javnih"); err != nil || dan != "2026-12-04" {
		t.Errorf("brisanje: %q, %v", dan, err)
	}
	if dan, err := DanPosla(ctx, baza, "svjeza_arhiva"); err != nil || dan != "2026-12-02" {
		t.Errorf("svježa arhiva: %q, %v", dan, err)
	}
	if _, err := baza.Exec(`DROP TABLE dan_posla`); err != nil {
		t.Fatal(err)
	}
	if _, err := DanPosla(ctx, baza, "brisanje_javnih"); err == nil {
		t.Error("bez tablice čitanje je prošlo bez greške")
	}
}
