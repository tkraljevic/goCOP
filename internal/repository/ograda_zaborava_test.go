package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// verzijaOcitanja je primljena verzija očitanja letve Lipovac.
func verzijaOcitanja(t *testing.T, source, origin string, kad time.Time) ledger.Version {
	t.Helper()
	cm := 150
	payload, err := json.Marshal(models.Reading{StationID: letvaJavna, MeasuredAt: kad, LevelCm: &cm,
		Source: source, Origin: origin})
	if err != nil {
		t.Fatal(err)
	}
	return ledger.Version{Entity: EntityReadings, Payload: payload}
}

// Primljeno javno očitanje iz obrisanog razdoblja ne prima se; ručno, drugo
// podrijetlo i vrijeme izvan razdoblja prolaze. Ograda vrijedi i za letvu
// koju čvor prati u cijelosti.
func TestOgradaZaboravaUPrimanju(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if v := verzijaOcitanja(t, models.ReadingSourceImport, podrijetloJ, satJavni(2, 6)); !KeepVersion(v) {
		t.Fatal("bez razdoblja zaborava javno očitanje je odbijeno")
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(3, 0)}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetReadingHistoryPolicy(ReadingHistoryPolicy{}) })
	SetReadingHistoryPolicy(ReadingHistoryPolicy{Followed: map[string]bool{letvaJavna: true}})
	slucajevi := []struct {
		ime            string
		source, origin string
		kad            time.Time
		prima          bool
	}{
		{"javno u razdoblju", models.ReadingSourceImport, podrijetloJ, satJavni(2, 6), false},
		{"javno na početku razdoblja", models.ReadingSourceImport, podrijetloJ, satJavni(1, 0), false},
		{"javno na kraju razdoblja", models.ReadingSourceImport, podrijetloJ, satJavni(3, 0), true},
		{"ručno u razdoblju", models.ReadingSourceManual, models.ReadingOriginGoCOP, satJavni(2, 7), true},
		{"drugo podrijetlo", models.ReadingSourceImport, "zalijepljeno", satJavni(2, 6), true},
	}
	for _, s := range slucajevi {
		if got := KeepVersion(verzijaOcitanja(t, s.source, s.origin, s.kad)); got != s.prima {
			t.Errorf("%s: prima %v, očekivano %v", s.ime, got, s.prima)
		}
	}
	// ograda razdoblja i dalje radi uz ogradu zaborava
	SetReadingHistoryPolicy(ReadingHistoryPolicy{Months: 1})
	if KeepVersion(verzijaOcitanja(t, models.ReadingSourceManual, models.ReadingOriginGoCOP, satJavni(2, 7))) {
		t.Error("ručno očitanje starije od razdoblja ograde je primljeno")
	}
	if !KeepVersion(verzijaOcitanja(t, models.ReadingSourceManual, models.ReadingOriginGoCOP, time.Now())) {
		t.Error("svježe ručno očitanje je odbijeno")
	}
}

// Ponovno preuzimanje ili uvoz ne vraća obrisano javno očitanje; ono izvan
// razdoblja upisuje se kao i prije.
func TestOgradaZaboravaUUvozu(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(3, 0)}); err != nil {
		t.Fatal(err)
	}
	javno := func(kad time.Time) models.Reading {
		cm := 125
		return models.Reading{ID: db.StableID("reading", letvaJavna+"|"+podrijetloJ+":"+kad.Format(time.RFC3339)),
			StationID: letvaJavna, MeasuredAt: kad, LevelCm: &cm, Source: models.ReadingSourceImport, Origin: podrijetloJ}
	}
	n, err := repo.ImportBatch(ctx, []models.Reading{javno(satJavni(2, 6)), javno(satJavni(4, 6))})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("upisano %d očitanja, očekivano samo ono izvan obrisanog razdoblja", n)
	}
	var u int
	if err := repo.db.QueryRow(`SELECT count(*) FROM readings WHERE station_id = ? AND measured_at < ?`,
		letvaJavna, satJavni(3, 0)).Scan(&u); err != nil {
		t.Fatal(err)
	}
	if u != 1 { // samo ručno očitanje 2. 3.
		t.Errorf("u obrisanom razdoblju je %d očitanja, očekivano samo ručno", u)
	}
}

// Bez tablice čitanje razdoblja javlja grešku i ne mijenja ogradu; prazna
// tablica isključuje ogradu.
func TestUcitajZaboravljeno(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if err := UcitajZaboravljeno(ctx, repo.db); err != nil || zaboravljenaJavna.Load() != nil {
		t.Fatalf("prazna tablica: %v, ograda %v", err, zaboravljenaJavna.Load())
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(3, 0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.db.Exec(`INSERT INTO zaboravljena_javna VALUES ('x', 'y', 'nije vrijeme', 'ni ovo')`); err != nil {
		t.Fatal(err)
	}
	if err := UcitajZaboravljeno(ctx, repo.db); err == nil {
		t.Error("nečitljivo razdoblje prošlo je bez greške")
	}
	if _, err := repo.db.Exec(`DROP TABLE zaboravljena_javna`); err != nil {
		t.Fatal(err)
	}
	if err := UcitajZaboravljeno(ctx, repo.db); err == nil {
		t.Error("bez tablice čitanje je prošlo bez greške")
	}
	if !uZaboravu(letvaJavna, podrijetloJ, models.ReadingSourceImport, satJavni(2, 0)) {
		t.Error("neuspjelo čitanje maknulo je ogradu")
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(5, 0), Do: satJavni(6, 0)}); err == nil {
		t.Error("upis bez tablice prošao je bez greške")
	}
}
