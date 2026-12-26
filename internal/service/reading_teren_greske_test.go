package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// postajaZaUpis i pravoNaObjekt smiju javiti „letva ne postoji” / „objekt
// ne postoji” samo kad zapisa stvarno nema; kod greške čitanja baze javljaju
// da se podaci trenutačno ne daju pročitati i da upis nije spremljen.
func TestPostajaZaUpisRazlikujeGreskuOdNepostojanja(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx := context.Background()

	if _, err := o.rs.postajaZaUpis(ctx, uuid.NewString()); err == nil || err.Error() != "letva ne postoji" {
		t.Errorf("nepostojeća letva: %v", err)
	}
	if err := o.rs.pravoNaObjekt(ctx, o.adminOvl, uuid.NewString()); err == nil || err.Error() != "objekt ne postoji" {
		t.Errorf("nepostojeći objekt: %v", err)
	}

	o.baza.Close()
	errSt := func() error { _, err := o.rs.postajaZaUpis(ctx, o.primjerovo.ID.String()); return err }()
	if errSt == nil || strings.Contains(errSt.Error(), "ne postoji") || !strings.Contains(errSt.Error(), "ne daju pročitati") || !strings.Contains(errSt.Error(), "nije spremljen") {
		t.Errorf("greška čitanja letve: %v", errSt)
	}
	errOb := o.rs.pravoNaObjekt(ctx, o.adminOvl, o.csProbni.ID.String())
	if errOb == nil || strings.Contains(errOb.Error(), "ne postoji") || !strings.Contains(errOb.Error(), "ne daju pročitati") || !strings.Contains(errOb.Error(), "nije spremljen") {
		t.Errorf("greška čitanja objekta: %v", errOb)
	}
}

// Kad se današnje očitanje letve ne da pročitati, letva ostaje na popisu uz
// DanasNepoznato, ne broji se ni kao obavljena ni kao neobavljena, a
// PorukaNeprocitanog kaže što nije pročitano.
func TestFieldOverviewNeBrojiNepoznatoDanas(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx := context.Background()
	pp := &models.User{ID: uuid.New(), FullName: "Pero Perić", IsActive: true}
	ovl := o.adminOvl
	// Dva očitanja u zadnjih 90 dana da letve budu „moje”: Primjerovo i Uzvodna
	jucer := time.Now().AddDate(0, 0, -2)
	for _, stID := range []string{o.primjerovo.ID.String(), o.uzvodna.ID.String()} {
		o.upisi(t, models.Reading{StationID: stID, MeasuredAt: jucer, LevelCm: cmP(120),
			Source: models.ReadingSourceManual, UserID: pp.ID.String(), Observer: pp.FullName})
	}
	// Dva novija ispravna automatska očitanja (Overview uzima njih) i jedno
	// pokvareno ručno očitanje današnjeg dana koje pada u ZadnjeRucnoOd.
	danas := pocetakDanas(time.Now()).UTC()
	for i := 1; i <= 2; i++ {
		if _, err := o.baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
			VALUES (?, ?, ?, 130, 'AUTOMATSKI', '2026-12-26', '2026-12-26')`,
			"auto-"+string(rune('0'+i)), o.primjerovo.ID.String(), danas.Add(time.Duration(i+2)*time.Hour).Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	pokvarenoVrijeme := danas.Add(time.Hour).Format("2006-01-02") + " pokvareno"
	if _, err := o.baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
		VALUES ('pokvareno-rucno', ?, ?, 135, 'RUČNO', '2026-12-26', '2026-12-26')`,
		o.primjerovo.ID.String(), pokvarenoVrijeme); err != nil {
		t.Fatal(err)
	}

	fo, err := o.rs.FieldOverview(ctx, ovl, pp, 1)
	if err != nil {
		t.Fatalf("FieldOverview: %v", err)
	}
	if fo.Total != 1 || fo.Done != 0 || fo.NepoznatoDanas != 1 {
		t.Errorf("brojanje: Done=%d Total=%d Nepoznato=%d, želim 0, 1, 1", fo.Done, fo.Total, fo.NepoznatoDanas)
	}
	if !strings.Contains(fo.PorukaNeprocitanog(), "jesu li neke letve danas očitane") {
		t.Errorf("poruka nepročitanog: %q", fo.PorukaNeprocitanog())
	}
	var nasaoNepoznatu bool
	for _, g := range fo.Mine {
		if g.StationID == o.primjerovo.ID.String() && g.DanasNepoznato && !g.DoneToday {
			nasaoNepoznatu = true
		}
	}
	if !nasaoNepoznatu {
		t.Errorf("Primjerovo nema DanasNepoznato=true: %+v", fo.Mine)
	}
}

// Greške u popisu dionica, letava dionice i navika osobe ne prešućuju se:
// popis se i dalje pokaže, a PorukaNeprocitanog navodi što nije pročitano.
func TestFieldOverviewNeprocitaneDioniceLetveNavike(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx := context.Background()
	pp := &models.User{ID: uuid.New(), FullName: "Pero Perić", IsActive: true}

	// Zatvorena zasebna baza za simulaciju greške pojedinog izvora
	zatvorena, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	rec := ledger.New(zatvorena, "test")

	// 1. Greška u ListSections
	rsSec := NewReadingService(o.rs.repo, o.rs.stationRepo, o.rs.structureRepo,
		NewSectionService(repository.NewSectionRepository(zatvorena, rec), NewSSEBroker()), o.rs.userService)
	fo, err := rsSec.FieldOverview(ctx, o.adminOvl, pp, 1)
	if err != nil {
		t.Fatalf("FieldOverview uz grešku dionica: %v", err)
	}
	if !strings.Contains(fo.PorukaNeprocitanog(), "popis dionica područja") {
		t.Errorf("greška dionica: %q", fo.PorukaNeprocitanog())
	}

	// 2. Greška u GetStationsForSection i HabitsFor
	rsZatvorena := NewReadingService(repository.NewReadingRepository(zatvorena, rec),
		repository.NewStationRepository(zatvorena, rec), o.rs.structureRepo, o.rs.sectionService, o.rs.userService)
	fo2 := &FieldOverview{}
	rsZatvorena.letvePodrucja(ctx, 1, fo2)
	rsZatvorena.navikeOsobe(ctx, pp, fo2)
	// ponovno dodavanje iste stavke ne udvostručuje poruku
	fo2.dodajNeprocitano("letve dijela dionica")
	poruka := fo2.PorukaNeprocitanog()
	if !strings.Contains(poruka, "letve dijela dionica") || !strings.Contains(poruka, "tvoje uobičajene letve") {
		t.Errorf("greška letava dionica / navika: %q", poruka)
	}
	if strings.Count(poruka, "letve dijela dionica") != 1 {
		t.Errorf("udvostručena stavka u poruci: %q", poruka)
	}

	// Prazan Neprocitano daje praznu poruku
	if (FieldOverview{}).PorukaNeprocitanog() != "" {
		t.Error("prazan FieldOverview ne smije imati poruku")
	}
}
