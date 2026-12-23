package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Trag koji ostavlja izmjena preuzetog očitanja u obrascu ili tablicom CSV
// (Odluke (23. 12. 2026.)). Letva i brojevi su izmišljeni.

// tragProbe je trag ispravka vodostaja uz očitanje, kako stoji u bazi čvora.
type tragProbe struct {
	vrijednost, sirovo int
	ispravak           string
	vraceno            bool
}

func tragoviProbe(t *testing.T, c *cvorZaRazmjenu, ocitanje string) []tragProbe {
	t.Helper()
	rows, err := c.db.Query(`SELECT COALESCE(vrijednost, -1), COALESCE(sirovo_cm, -1), ispravak, vraceno FROM odbacena_ocitanja
		WHERE ocitanje = ? AND polje = ?`, ocitanje, models.PoljeIspravakVodostaja)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []tragProbe
	for rows.Next() {
		var x tragProbe
		if err := rows.Scan(&x.vrijednost, &x.sirovo, &x.ispravak, &x.vraceno); err != nil {
			t.Fatal(err)
		}
		out = append(out, x)
	}
	return out
}

// Izmjena vodostaja ostavi trag i makne vrijednost uređaja i protok iz
// krivulje. Druga izmjena ne mijenja trag, jer vrijedi prva vrijednost.
// Poslije vraćanja je sljedeća izmjena nova. Trag i vraćanje stižu razmjenom.
func TestIzmjenaPreuzetogOstavljaTrag(t *testing.T) {
	ctx := context.Background()
	laptop, ured := noviCvorZaRazmjenu(t, "laptop"), noviCvorZaRazmjenu(t, "ured")
	letva := letvaUPodrucju(t, laptop, "letva-obrazac")
	kad := time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb)
	repo := NewReadingRepository(laptop.db, laptop.rec)
	q := 41.5
	rd := &models.Reading{StationID: letva.ID.String(), MeasuredAt: kad, LevelCm: cmProbe(312), SirovoCm: cmProbe(355), FlowM3s: &q,
		FlowMethod: models.FlowMethodKrivulja, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	if err := repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	promijeni := func(cm *int, temp float64) *models.Reading {
		t.Helper()
		x := ocitanjeProbe(t, repo, rd.ID)
		x.LevelCm, x.TempC, x.SirovoCm = cm, &temp, nil // obrazac vrijednost uređaja ne šalje
		if err := repo.Update(ctx, x); err != nil {
			t.Fatal(err)
		}
		return ocitanjeProbe(t, repo, rd.ID)
	}
	vrati := func() *models.Reading {
		t.Helper()
		s, _, err := repo.PlanVracanja(ctx, []LetvaIspravka{{ID: letva.ID.String(), Sifra: letva.Code}}, kad, kad, false, "")
		if err != nil || len(s) != 1 {
			t.Fatalf("plan vraćanja: %+v %v", s, err)
		}
		if err := repo.Vrati(ctx, s, time.Now()); err != nil {
			t.Fatal(err)
		}
		return ocitanjeProbe(t, repo, rd.ID)
	}
	tragovi := func(korak string, c *cvorZaRazmjenu, zelim ...tragProbe) {
		t.Helper()
		got := tragoviProbe(t, c, rd.ID.String())
		if len(got) != len(zelim) || len(got) == 1 && got[0] != zelim[0] {
			t.Errorf("%s: trag %+v, želim %+v", korak, got, zelim)
		}
	}

	if x := promijeni(cmProbe(312), 11); x.SirovoCm == nil || *x.SirovoCm != 355 || x.FlowM3s == nil {
		t.Errorf("izmjena temperature: %+v", x)
	}
	tragovi("izmjena temperature", laptop)

	prvi := tragProbe{vrijednost: 312, sirovo: 355, ispravak: models.RucnaIzmjena}
	if x := promijeni(cmProbe(320), 11); x.SirovoCm != nil || x.FlowM3s != nil || *x.LevelCm != 320 {
		t.Errorf("izmjena vodostaja: %+v", x)
	}
	promijeni(cmProbe(321), 11)
	tragovi("dvije izmjene", laptop, prvi)

	// kad čovjek sam upiše stari broj, izmjenu je vratio, kao i vraćanjem
	stariBroj := func() *models.Reading { return promijeni(cmProbe(312), 11) }
	for ime, natrag := range map[string]func() *models.Reading{"upisan stari broj": stariBroj, "vraćeno": vrati} {
		promijeni(cmProbe(320), 11)
		prvi.vraceno = false
		tragovi("prije: "+ime, laptop, prvi)
		if x := natrag(); *x.LevelCm != 312 || x.SirovoCm == nil || *x.SirovoCm != 355 {
			t.Errorf("%s: %+v", ime, x)
		}
		prvi.vraceno = true
		tragovi(ime, laptop, prvi)
	}
	laptop.posalji(t, ured, "")
	tragovi("vraćeno na drugom računalu", ured, prvi)

	promijeni(nil, 12)
	prvi.vraceno = false
	tragovi("izmjena poslije vraćanja", laptop, prvi)
	laptop.posalji(t, ured, "")
	tragovi("izmjena poslije vraćanja na drugom računalu", ured, prvi)
}

// Trag ostavlja samo izmjena vodostaja preuzetog očitanja koje takvo i
// ostaje; vodostaj upisan tamo gdje ga nije bilo nema što vratiti.
func TestKojaIzmjenaOstavljaTrag(t *testing.T) {
	ctx := context.Background()
	c := noviCvorZaRazmjenu(t, "laptop")
	letva := letvaUPodrucju(t, c, "letva-izmjene")
	repo := NewReadingRepository(c.db, c.rec)
	for i, s := range []struct {
		ime, izvor, podrijetlo string
		cm                     *int
		izmjena                func(*models.Reading)
		zelim                  int
	}{
		{"preuzeto", models.ReadingSourceImport, "hdv.voda.hr", cmProbe(355), func(r *models.Reading) { r.LevelCm = cmProbe(320) }, 1},
		{"preuzeto bez vodostaja", models.ReadingSourceImport, "hdv.voda.hr", nil, func(r *models.Reading) { r.LevelCm = cmProbe(320) }, 1},
		{"samo napomena", models.ReadingSourceImport, "hdv.voda.hr", cmProbe(355), func(r *models.Reading) { r.Note = "proba" }, 0},
		{"postaje ručno", models.ReadingSourceImport, "hdv.voda.hr", cmProbe(355), func(r *models.Reading) {
			r.LevelCm, r.Source = cmProbe(320), models.ReadingSourceManual
		}, 0},
		{"ručno", models.ReadingSourceManual, models.ReadingOriginGoCOP, cmProbe(355), func(r *models.Reading) { r.LevelCm = cmProbe(320) }, 0},
		{"iz stare evidencije", models.ReadingSourceImport, models.ReadingOriginBP16, cmProbe(355), func(r *models.Reading) { r.LevelCm = cmProbe(320) }, 0},
	} {
		temp := 9.5
		rd := &models.Reading{StationID: letva.ID.String(), MeasuredAt: time.Date(2026, 3, 2, i, 0, 0, 0, time.UTC), LevelCm: s.cm, TempC: &temp,
			Source: s.izvor, Origin: s.podrijetlo}
		if err := repo.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
		x := ocitanjeProbe(t, repo, rd.ID)
		s.izmjena(x)
		if err := repo.Update(ctx, x); err != nil {
			t.Fatal(err)
		}
		if got := tragoviProbe(t, c, rd.ID.String()); len(got) != s.zelim {
			t.Errorf("%s: tragova %+v, želim %d", s.ime, got, s.zelim)
		}
	}
	s, b, err := repo.PlanVracanja(ctx, []LetvaIspravka{{ID: letva.ID.String()}}, time.Date(2026, 3, 2, 1, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 2, 1, 0, 0, 0, time.UTC), false, "")
	if err != nil || len(s) != 0 || b[0].BezVrijednosti != 1 {
		t.Errorf("vraćanje bez stare vrijednosti: %+v %+v %v", s, b, err)
	}
}

// Čovjek je vodostaj promijenio dok je preuzimanje već računalo novi
// ispravak: upis ispravka to očitanje preskoči. Isto kad trag stariji od
// zapisa o očitanju stoji samo uz letvu i trenutak, i kad je očitanju
// poslije promijenjeno vrijeme.
func TestIspravakNePrepisujeCovjekovo(t *testing.T) {
	ctx := context.Background()
	c := noviCvorZaRazmjenu(t, "laptop")
	letva := letvaUPodrucju(t, c, "letva-istodobno")
	repo := NewReadingRepository(c.db, c.rec)
	for i, poslije := range []func(*models.Reading){
		func(*models.Reading) {},
		func(rd *models.Reading) {
			if _, err := c.db.Exec(`UPDATE odbacena_ocitanja SET ocitanje = '' WHERE ocitanje = ?`, rd.ID.String()); err != nil {
				t.Fatal(err)
			}
		},
		func(rd *models.Reading) {
			rd.MeasuredAt = rd.MeasuredAt.Add(10 * time.Minute)
			if err := repo.Update(ctx, rd); err != nil {
				t.Fatal(err)
			}
		},
	} {
		rd := &models.Reading{StationID: letva.ID.String(), MeasuredAt: time.Date(2026, 3, 2, i, 0, 0, 0, time.UTC), LevelCm: cmProbe(355),
			Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
		if err := repo.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
		rd.LevelCm = cmProbe(320)
		if err := repo.Update(ctx, rd); err != nil {
			t.Fatal(err)
		}
		poslije(rd)
		if err := repo.IspraviTelemetriju(ctx, []models.IspravljenoOcitanje{{ID: rd.ID, LevelCm: 312, SirovoCm: cmProbe(355), PomakCm: -43}}, nil); err != nil {
			t.Fatal(err)
		}
		if x := ocitanjeProbe(t, repo, rd.ID); *x.LevelCm != 320 || x.SirovoCm != nil {
			t.Errorf("slučaj %d: čovjekov vodostaj je sada %d", i, *x.LevelCm)
		}
	}
}
