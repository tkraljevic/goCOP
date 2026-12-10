package models

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTragIspravka(t *testing.T) {
	cm := 812
	rd := Reading{ID: uuid.New(), StationID: "s1", MeasuredAt: time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC), LevelCm: &cm, Origin: "izmisljeni.izvor"}
	o := TragIspravka(rd, false, 812, "p-1")
	if o.Polje != PoljeIspravakVodostaja || o.Opis != "ispravak vodostaja, bilo 812 cm" || *o.Vrijednost != 812 ||
		o.Ispravak != "p-1" || o.Ocitanje != rd.ID.String() || o.Letva != "station:s1" || o.Izvor != "izmisljeni.izvor" {
		t.Errorf("vodostaj: %+v", o)
	}
	o = TragIspravka(rd, true, 1234.5, "p-2")
	if o.Polje != PoljeIspravakProtoka || o.Opis != "ispravak protoka, bilo 1234,5 m³/s" || *o.Vrijednost != 1234.5 {
		t.Errorf("protok: %+v", o)
	}
}
