package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Promjena kote nule letve u registru ne preračunava očitanja u bazi: ručno
// očitanje ostaje kako je očitano na letvi. Da ga na današnju kotu svodi
// gradnja arhive, i to jednom, provjerava TestRucnoNaKotuJednom (svjeza).
// Brojevi su izmišljeni.
func TestPromjenaKoteNeDiraOcitanja(t *testing.T) {
	o := novaOkolinaPostaja(t)
	ctx := context.Background()
	izvrsiSve(t, o, `INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
		VALUES ('r1', '`+o.probno.ID.String()+`', '2026-11-02 06:00:00', 150, '`+models.ReadingSourceManual+`',
		datetime('now'), datetime('now'))`)
	kota := 81.23
	st := *o.probno
	st.ZeroDatumHistory = []models.ZeroDatumChange{{ValidFrom: "2026-11-03", Datum: &kota, Note: "letva premještena"}}
	st.UpdatedAt = time.Now()
	if err := o.repo.UpdateStation(ctx, &st); err != nil {
		t.Fatal(err)
	}
	var cm int
	if err := o.baza.QueryRow(`SELECT level_cm FROM readings WHERE id = 'r1'`).Scan(&cm); err != nil || cm != 150 {
		t.Errorf("očitanje nakon promjene kote: %d (%v), želim 150", cm, err)
	}
	natrag, err := o.repo.GetStationByID(ctx, o.probno.ID)
	if err != nil || natrag == nil || len(natrag.ZeroDatumHistory) != 1 {
		t.Errorf("povijest kote nije spremljena: %+v (%v)", natrag, err)
	}
}
