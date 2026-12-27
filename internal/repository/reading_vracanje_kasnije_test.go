package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Vraćanje poništava i ono što je netko upisao poslije ispravka, pa plan to
// mora reći prije potvrde: koliko je takvih očitanja i što je na njima sada.
// Dopisana temperatura se ne broji, jer je vraćanje ne dira.
// Letva i svi brojevi su izmišljeni.
func TestPlanVracanjaBrojiKasnijeIzmjene(t *testing.T) {
	ctx := context.Background()
	broj := func(v float64) *float64 { return &v }
	for _, x := range []struct {
		ime       string
		protok    bool
		poslije   func(*testing.T, *ReadingRepository, *models.Reading)
		sadasnja  *float64
		mijenjano bool
	}{
		{"protok bez kasnije izmjene", true, nil, broj(1001), false},
		{"dopisana temperatura", true, func(t *testing.T, r *ReadingRepository, rd *models.Reading) {
			rd.TempC = broj(8.5)
			izmijeniProbe(t, r, rd)
		}, broj(1001), false},
		{"protok koji je upisala druga osoba", true, func(t *testing.T, r *ReadingRepository, rd *models.Reading) {
			rd.FlowM3s, rd.FlowMethod, rd.FlowNote = broj(777), models.FlowMethodADCP, "mjerenje čamcem"
			izmijeniProbe(t, r, rd)
		}, broj(777), true},
		{"protok koji je druga osoba maknula", true, func(t *testing.T, r *ReadingRepository, rd *models.Reading) {
			rd.FlowM3s, rd.FlowMethod, rd.FlowNote = nil, "", ""
			izmijeniProbe(t, r, rd)
		}, nil, true},
		{"očitanje koje je druga osoba obrisala", true, func(t *testing.T, r *ReadingRepository, rd *models.Reading) {
			if err := r.Delete(ctx, rd.ID); err != nil {
				t.Fatal(err)
			}
		}, nil, true},
		{"povijest bez stare vrijednosti", true, func(t *testing.T, r *ReadingRepository, rd *models.Reading) {
			if _, err := r.db.Exec(`DELETE FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityReadings, rd.ID.String()); err != nil {
				t.Fatal(err)
			}
		}, broj(1001), false},
		{"vodostaj bez kasnije izmjene", false, nil, broj(214), false},
		{"vodostaj koji je upisala druga osoba", false, func(t *testing.T, r *ReadingRepository, rd *models.Reading) {
			rd.LevelCm = cmProbe(333)
			izmijeniProbe(t, r, rd)
		}, broj(333), true},
		{"vodostaj koji je druga osoba maknula", false, func(t *testing.T, r *ReadingRepository, rd *models.Reading) {
			rd.LevelCm = nil
			izmijeniProbe(t, r, rd)
		}, nil, true},
	} {
		t.Run(x.ime, func(t *testing.T) {
			c := noviCvorZaRazmjenu(t, "laptop")
			letva := letvaUPodrucju(t, c, "letva-kasnije")
			repo := NewReadingRepository(c.db, c.rec)
			kad := time.Date(2026, 4, 3, 8, 0, 0, 0, models.Zagreb)
			rd := &models.Reading{StationID: letva.ID.String(), MeasuredAt: kad, LevelCm: cmProbe(812), FlowM3s: broj(1),
				FlowMethod: models.FlowMethodDrugo, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
			if err := repo.Create(ctx, rd); err != nil {
				t.Fatal(err)
			}
			isp := IspravakOcitanja{Letve: []LetvaIspravka{{ID: letva.ID.String(), Sifra: letva.Code}}, Od: kad, Do: kad,
				Protok: x.protok, Radnja: RadnjaZamijeni, Uvjet: UvjetSve, Izvor: map[int64]float64{kad.Unix(): 214}}
			if x.protok {
				isp.Izvor[kad.Unix()] = 1001
			}
			ispraviProbe(t, repo, isp, "p-prvi")
			if x.poslije != nil {
				x.poslije(t, repo, ocitanjeProbe(t, repo, rd.ID))
			}
			stavke, b, err := repo.PlanVracanja(ctx, isp.Letve, kad, kad, x.protok, "")
			if err != nil || len(stavke) != 1 || b[0].Vraca != 1 {
				t.Fatalf("plan: %+v %+v %v", stavke, b, err)
			}
			if s := stavke[0]; s.Mijenjano != x.mijenjano || (b[0].Mijenjano == 1) != x.mijenjano || !istiBroj(s.Sadasnja, x.sadasnja) {
				t.Errorf("mijenjano %v (broj %d), sadašnja %v; želim %v i %v", s.Mijenjano, b[0].Mijenjano, ispisQ(s.Sadasnja), x.mijenjano, ispisQ(x.sadasnja))
			}
		})
	}
}

// Broj koji je netko rukom upisao preko preuzetog vraćanje također poništava,
// pa se broji i bez drugog ispravka. Kad se povijest ne da pročitati, plana
// nema: ne smije izgledati kao da kasnijih izmjena nije bilo.
func TestPlanVracanjaRucneIzmjene(t *testing.T) {
	ctx := context.Background()
	kad := time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb)
	s := noviSatProbe(t, noviCvorZaRazmjenu(t, "a"), "letva-rucna")
	s.upisi(t, 331)
	letve := []LetvaIspravka{{ID: s.letva.ID.String(), Sifra: s.letva.Code}}
	stavke, b, err := s.repo.PlanVracanja(ctx, letve, kad, kad, false, "")
	if err != nil || len(stavke) != 1 || !stavke[0].Mijenjano || b[0].Mijenjano != 1 || *stavke[0].Sadasnja != 331 {
		t.Fatalf("ručna izmjena: %+v %+v %v", stavke, b, err)
	}
	s.naLetvi(t, `ALTER TABLE record_versions RENAME TO bez_povijesti`)
	if stavke, _, err := s.repo.PlanVracanja(ctx, letve, kad, kad, false, ""); err == nil {
		t.Errorf("povijest se ne da pročitati: plan %+v bez greške", stavke)
	}
}

// ispraviProbe planira i odmah upisuje ispravak jednog očitanja.
func ispraviProbe(t *testing.T, repo *ReadingRepository, isp IspravakOcitanja, oznaka string) {
	t.Helper()
	stavke, _, err := repo.PlanIspravka(context.Background(), isp, podrijetlaProbe)
	if err != nil || len(stavke) != 1 {
		t.Fatalf("plan ispravka: %+v %v", stavke, err)
	}
	if err := repo.IspraviPreuzeta(context.Background(), isp, stavke, oznaka, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// izmijeniProbe sprema očitanje kao druga osoba kroz obrazac.
func izmijeniProbe(t *testing.T, repo *ReadingRepository, rd *models.Reading) {
	t.Helper()
	if err := repo.Update(context.Background(), rd); err != nil {
		t.Fatal(err)
	}
}
