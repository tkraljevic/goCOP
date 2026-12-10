package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"

	"github.com/google/uuid"
)

// Odluke (10. 12. 2026.): protok s vizugy.hu pročitan krivo zamjenjuje se ili
// briše verzijom u knjizi. Letva i protoci su izmišljeni.

// protokProbe upisuje očitanje s vodostajem i protokom kao verziju u knjizi.
func protokProbe(t *testing.T, c *cvorZaRazmjenu, st *models.Station, kad time.Time, q float64, izvor, podrijetlo string) models.Reading {
	t.Helper()
	v := 120
	rd := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad.UTC(), LevelCm: &v, FlowM3s: &q,
		FlowMethod: models.FlowMethodKrivulja, FlowNote: "s vizugy.hu", Source: izvor, Origin: podrijetlo,
		CreatedAt: kad.UTC(), UpdatedAt: kad.UTC()}
	if _, err := c.rec.Record(context.Background(), c.db, EntityReadings, rd.ID.String(), rd); err != nil {
		t.Fatal(err)
	}
	return rd
}

func TestIspravakProtokaVizugy(t *testing.T) {
	ctx := context.Background()
	izvor := noviCvorZaRazmjenu(t, "izvor")
	server := noviCvorZaRazmjenu(t, "server")
	ured := noviCvorZaRazmjenu(t, "ured")
	letva := letvaUPodrucju(t, izvor, "letva-probna")
	sat := func(d, h int) time.Time { return time.Date(2026, 10, d, h, 0, 0, 0, time.UTC) }
	uvoz, vizugy := models.ReadingSourceImport, "vizugy.hu"

	jedan := protokProbe(t, izvor, letva, sat(1, 6), 1, uvoz, vizugy)
	dvanaest := protokProbe(t, izvor, letva, sat(1, 7), 12, uvoz, vizugy)
	pravi := protokProbe(t, izvor, letva, sat(1, 8), 832.5, uvoz, vizugy)
	decimalni := protokProbe(t, izvor, letva, sat(1, 9), 3.5, uvoz, vizugy)
	drugoPodrijetlo := protokProbe(t, izvor, letva, sat(1, 10), 2, uvoz, "hdv.voda.hr")
	rucno := protokProbe(t, izvor, letva, sat(1, 11), 4, models.ReadingSourceManual, "")
	izvanRazdoblja := protokProbe(t, izvor, letva, sat(20, 6), 1, uvoz, vizugy)
	izvor.posalji(t, server, "")
	izvor.do = ""
	izvor.posalji(t, ured, "")

	// ispravak se radi na jednom računalu, ostala ga dobiju razmjenom
	repo := NewReadingRepository(server.db, server.rec)
	krivi, err := repo.KriviProtoci(ctx, "letva-probna", vizugy, sat(1, 0), sat(10, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(krivi) != 2 || krivi[0].ID != jedan.ID.String() || krivi[1].ID != dvanaest.ID.String() || !krivi[0].Kad.Equal(sat(1, 6)) {
		t.Fatalf("krivi protoci: %+v", krivi)
	}
	if _, err := repo.KriviProtoci(ctx, "nepoznata-probna", vizugy, sat(1, 0), sat(10, 0)); err == nil {
		t.Error("letva koje nema u registru mora biti greška")
	}

	q := 1001.2
	sada := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	if err := repo.ZamijeniProtoke(ctx, []ZamjenaProtoka{{ID: jedan.ID.String(), Q: &q, Biljeska: "s danubehis.org"}, {ID: dvanaest.ID.String()}}, sada); err != nil {
		t.Fatal(err)
	}
	// drugo računalo dobije ispravak razmjenom; vodostaj ostaje
	server.posalji(t, ured, "")
	for ime, c := range map[string]*cvorZaRazmjenu{"server": server, "ured": ured} {
		r := NewReadingRepository(c.db, c.rec)
		z, err := r.Get(ctx, jedan.ID)
		if err != nil || z == nil || z.FlowM3s == nil || *z.FlowM3s != q || z.FlowMethod != models.FlowMethodKrivulja ||
			z.FlowNote != "s danubehis.org" || z.LevelCm == nil || *z.LevelCm != 120 {
			t.Errorf("%s, zamijenjen: %+v, %v", ime, z, err)
		}
		b, err := r.Get(ctx, dvanaest.ID)
		if err != nil || b == nil || b.FlowM3s != nil || b.FlowMethod != "" || b.FlowNote != "" || b.LevelCm == nil {
			t.Errorf("%s, obrisan protok: %+v, %v", ime, b, err)
		}
		for _, rd := range []models.Reading{pravi, decimalni, drugoPodrijetlo, rucno, izvanRazdoblja} {
			x, err := r.Get(ctx, rd.ID)
			if err != nil || x == nil || x.FlowM3s == nil || *x.FlowM3s != *rd.FlowM3s {
				t.Errorf("%s: očitanje s protokom %v ne smije se mijenjati: %+v, %v", ime, *rd.FlowM3s, x, err)
			}
		}
	}
	if err := repo.ZamijeniProtoke(ctx, []ZamjenaProtoka{{ID: uuid.NewString()}}, sada); err == nil {
		t.Error("očitanje kojeg nema mora biti greška")
	}
	otkazan, otkazi := context.WithCancel(ctx)
	otkazi()
	if _, err := repo.KriviProtoci(otkazan, "letva-probna", vizugy, sat(1, 0), sat(10, 0)); err == nil {
		t.Error("prekinuto čitanje mora javiti grešku")
	}
	if err := repo.ZamijeniProtoke(otkazan, nil, sada); err == nil {
		t.Error("prekinut upis mora javiti grešku")
	}
	// drugo pokretanje ne nalazi ništa
	if krivi, err := repo.KriviProtoci(ctx, "letva-probna", vizugy, sat(1, 0), sat(10, 0)); err != nil || len(krivi) != 0 {
		t.Errorf("drugo pokretanje: %+v, %v", krivi, err)
	}
}
