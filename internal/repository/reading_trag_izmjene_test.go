package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Isti sat preuzetog očitanja mijenjaju dva računala prije razmjene. Letva i
// brojevi su izmišljeni.

// razmijeniProbe šalje drugom računalu verzije koje mu nedostaju, kao
// razmjena, i vraća koliko ih je bilo.
func (a *cvorZaRazmjenu) razmijeniProbe(t *testing.T, b *cvorZaRazmjenu) int {
	t.Helper()
	ctx := context.Background()
	granica, err := b.rec.Frontier(ctx)
	if err != nil {
		t.Fatal(err)
	}
	verzije, err := a.rec.Delta(ctx, granica, func(string) bool { return true }, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.rec.Apply(ctx, verzije); err != nil {
		t.Fatal(err)
	}
	if err := ApplyVersions(ctx, b.db, b.rec, verzije); err != nil {
		t.Fatal(err)
	}
	return len(verzije)
}

// satProbe je jedan preuzeti sat na jednom računalu.
type satProbe struct {
	c     *cvorZaRazmjenu
	repo  *ReadingRepository
	letva *models.Station
	id    uuid.UUID
}

func (s satProbe) upisi(t *testing.T, cm int) {
	t.Helper()
	rd := ocitanjeProbe(t, s.repo, s.id)
	rd.LevelCm, rd.SirovoCm = &cm, nil // obrazac vrijednost uređaja ne šalje
	if err := s.repo.Update(context.Background(), rd); err != nil {
		t.Fatal(err)
	}
}

func (s satProbe) vrati(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	kad := time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb)
	stavke, _, err := s.repo.PlanVracanja(ctx, []LetvaIspravka{{ID: s.letva.ID.String(), Sifra: s.letva.Code}}, kad, kad, false, "")
	if err != nil || len(stavke) != 1 {
		t.Fatalf("plan vraćanja: %+v %v", stavke, err)
	}
	if err := s.repo.Vrati(ctx, stavke, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func (s satProbe) obrisi(t *testing.T) {
	t.Helper()
	if err := s.repo.Delete(context.Background(), s.id); err != nil {
		t.Fatal(err)
	}
}

// stanjeSata je ono što o satu mora biti isto na svim računalima.
type stanjeSata struct {
	cm, sirovo int // −1 kad vrijednosti nema
	covjekovo  bool
	trag       tragProbe
}

func (s satProbe) stanje(t *testing.T) stanjeSata {
	t.Helper()
	out := stanjeSata{cm: -1, sirovo: -1}
	if err := s.c.db.QueryRow(`SELECT COALESCE(level_cm, -1), COALESCE(sirovo_cm, -1), `+models.UvjetZamijenjenog("readings")+`
		FROM readings WHERE id = ?`, s.id.String()).Scan(&out.cm, &out.sirovo, &out.covjekovo); err != nil {
		t.Fatal(err)
	}
	tragovi := tragoviProbe(t, s.c, s.id.String())
	if len(tragovi) != 1 {
		t.Fatalf("tragova %d, želim jedan: %+v", len(tragovi), tragovi)
	}
	out.trag = tragovi[0]
	return out
}

// Vrijedi zadnja radnja, i uz očitanje i uz trag, na oba računala i u oba
// redoslijeda razmjene. Bez nove verzije traga uz svaku izmjenu očitanje
// ostane čovjekovo, a trag vraćen, pa ga program računa kao vrijednost
// uređaja.
func TestIstiSatPromijenjenNaDvaRacunala(t *testing.T) {
	const sada, uredjaj = 312, 355
	covjekovo := func(cm int) stanjeSata {
		return stanjeSata{cm, -1, true, tragProbe{vrijednost: sada, sirovo: uredjaj, ispravak: models.RucnaIzmjena}}
	}
	vraceno := stanjeSata{sada, uredjaj, false, tragProbe{vrijednost: sada, sirovo: uredjaj, ispravak: models.RucnaIzmjena, vraceno: true}}
	for _, s := range []struct {
		ime      string
		zajedno  bool // prvu izmjenu, na 331, imaju oba računala
		izmijeni func(t *testing.T, a, b satProbe)
		zelim    stanjeSata
	}{
		{"svako upiše svoj broj", false, func(t *testing.T, a, b satProbe) { a.upisi(t, 331); b.upisi(t, 328) }, covjekovo(328)},
		{"drugo upiše dvaput", false, func(t *testing.T, a, b satProbe) { b.upisi(t, 328); a.upisi(t, 331); a.upisi(t, 330) }, covjekovo(330)},
		{"jedno vrati, pa drugo upiše", true, func(t *testing.T, a, b satProbe) { a.vrati(t); b.upisi(t, 328) }, covjekovo(328)},
		{"jedno upiše, pa drugo vrati", true, func(t *testing.T, a, b satProbe) { b.upisi(t, 328); a.vrati(t) }, vraceno},
		{"jedno obriše, pa drugo upiše", true, func(t *testing.T, a, b satProbe) { a.obrisi(t); b.upisi(t, 328) }, covjekovo(328)},
		{"jedno vrati i opet upiše, drugo upiše između", true, func(t *testing.T, a, b satProbe) {
			a.vrati(t)
			b.upisi(t, 328)
			a.upisi(t, 333)
		}, covjekovo(333)},
	} {
		for _, prviSalje := range []bool{true, false} {
			t.Run(s.ime, func(t *testing.T) {
				ca, cb := noviCvorZaRazmjenu(t, "a"), noviCvorZaRazmjenu(t, "b")
				letva := letvaUPodrucju(t, ca, "letva-dva-racunala")
				a := satProbe{ca, NewReadingRepository(ca.db, ca.rec), letva, uuid.New()}
				b := satProbe{cb, NewReadingRepository(cb.db, cb.rec), letva, a.id}
				if err := a.repo.Create(context.Background(), &models.Reading{ID: a.id, StationID: letva.ID.String(), MeasuredAt: time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb),
					LevelCm: cmProbe(sada), SirovoCm: cmProbe(uredjaj), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}); err != nil {
					t.Fatal(err)
				}
				if s.zajedno {
					a.upisi(t, 331)
				}
				ca.razmijeniProbe(t, cb)
				s.izmijeni(t, a, b)
				prvi, drugi := ca, cb
				if !prviSalje {
					prvi, drugi = cb, ca
				}
				prvi.razmijeniProbe(t, drugi)
				drugi.razmijeniProbe(t, prvi)
				for ime, r := range map[string]satProbe{"a": a, "b": b} {
					if got := r.stanje(t); got != s.zelim {
						t.Errorf("računalo %s: %+v, želim %+v", ime, got, s.zelim)
					}
				}
				if n := ca.razmijeniProbe(t, cb) + cb.razmijeniProbe(t, ca); n != 0 {
					t.Errorf("poslije razmjene ostalo je %d verzija", n)
				}
			})
		}
	}
}

// Kad je preuzetom očitanju poslije izmjene promijenjeno i vrijeme, druga
// izmjena vodostaja piše u isti trag, pa se i dalje može vratiti ono od prije
// prve.
func TestTragPratiOcitanjeSNovimVremenom(t *testing.T) {
	c := noviCvorZaRazmjenu(t, "a")
	letva := letvaUPodrucju(t, c, "letva-vrijeme")
	s := satProbe{c, NewReadingRepository(c.db, c.rec), letva, uuid.New()}
	ctx := context.Background()
	if err := s.repo.Create(ctx, &models.Reading{ID: s.id, StationID: letva.ID.String(), MeasuredAt: time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb),
		LevelCm: cmProbe(312), SirovoCm: cmProbe(355), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}); err != nil {
		t.Fatal(err)
	}
	s.upisi(t, 331)
	rd := ocitanjeProbe(t, s.repo, s.id)
	rd.MeasuredAt = rd.MeasuredAt.Add(10 * time.Minute)
	if err := s.repo.Update(ctx, rd); err != nil {
		t.Fatal(err)
	}
	s.upisi(t, 328)
	if got := s.stanje(t); got.cm != 328 || !got.covjekovo || got.trag.vrijednost != 312 || got.trag.sirovo != 355 {
		t.Errorf("poslije druge izmjene: %+v", got)
	}
	s.vrati(t)
	if got := s.stanje(t); got.cm != 312 || got.sirovo != 355 || got.covjekovo {
		t.Errorf("vraćeno: %+v", got)
	}
}

// Kad nešto pukne usred izmjene ili vraćanja, ni očitanje ni trag se ne
// mijenjaju, a greška se javi.
func TestTragIzmjeneSGreskom(t *testing.T) {
	const okidac = `CREATE TRIGGER pukni BEFORE %s BEGIN SELECT RAISE(ABORT, 'pukni'); END`
	pokvarenTrag := `UPDATE record_versions SET payload = '[]' WHERE entity = '` + EntityOdbacena + `'`
	upisi := func(s satProbe, rd *models.Reading) error {
		rd.LevelCm, rd.SirovoCm = cmProbe(328), nil
		return s.repo.Update(context.Background(), rd)
	}
	vrati := func(s satProbe, _ *models.Reading) error {
		_, err := s.repo.VratiUpisano(context.Background(), s.letva.ID.String())
		return err
	}
	for ime, p := range map[string]struct {
		kvar string
		radi func(satProbe, *models.Reading) error
	}{
		"izmjena: trag se ne da upisati":           {fmt.Sprintf(okidac, "INSERT ON odbacena_ocitanja"), upisi},
		"izmjena: trag se ne da čitati":            {pokvarenTrag, upisi},
		"izmjena: nema tablice tragova":            {`ALTER TABLE odbacena_ocitanja RENAME TO bez_tragova`, upisi},
		"izmjena: knjiga se ne da čitati":          {`ALTER TABLE record_versions RENAME TO bez_knjige`, upisi},
		"vraćanje: trag se ne da čitati":           {pokvarenTrag, vrati},
		"vraćanje: nema tablice tragova":           {`ALTER TABLE odbacena_ocitanja RENAME TO bez_tragova`, vrati},
		"vraćanje: očitanje se ne da upisati":      {fmt.Sprintf(okidac, "UPDATE ON readings"), vrati},
		"vraćanje: verzija se ne da upisati":       {fmt.Sprintf(okidac, "INSERT ON record_versions"), vrati},
		"vraćanje: redak se pri čitanju ne slaže":  {`UPDATE readings SET sirovo_cm = 'nije broj'`, vrati},
		"vraćanje: očitanje se ne da ni pročitati": {`UPDATE readings SET flow_m3s = 'nije broj'`, vrati},
	} {
		t.Run(ime, func(t *testing.T) {
			c := noviCvorZaRazmjenu(t, "a")
			letva := letvaUPodrucju(t, c, "letva-greska")
			s := satProbe{c, NewReadingRepository(c.db, c.rec), letva, uuid.New()}
			if err := s.repo.Create(context.Background(), &models.Reading{ID: s.id, StationID: letva.ID.String(), MeasuredAt: time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb),
				LevelCm: cmProbe(300), SirovoCm: cmProbe(355), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}); err != nil {
				t.Fatal(err)
			}
			s.upisi(t, 331)
			// drugo računalo, koje izmjenu nije primilo, sat je ispravilo
			if _, err := c.db.Exec(`UPDATE readings SET level_cm = 312, sirovo_cm = 355`); err != nil {
				t.Fatal(err)
			}
			rd := ocitanjeProbe(t, s.repo, s.id)
			if _, err := c.db.Exec(p.kvar); err != nil {
				t.Fatal(err)
			}
			if err := p.radi(s, rd); err == nil {
				t.Error("greška nije javljena")
			}
			var cm int
			if err := c.db.QueryRow(`SELECT level_cm FROM readings`).Scan(&cm); err != nil || cm != 312 {
				t.Errorf("vodostaj %d (%v), želim nepromijenjen", cm, err)
			}
		})
	}
}

// Ponovno preuzet sat kojem se trag ne da pročitati ili označiti ne upiše se
// ni sam: preuzimanje ga pokuša opet.
func TestPonovnoPreuzetoSGreskom(t *testing.T) {
	ctx := context.Background()
	for ime, kvar := range map[string]string{
		"trag se ne da naći":    `ALTER TABLE odbacena_ocitanja RENAME COLUMN ocitanje TO bez_ocitanja`,
		"trag se ne da čitati":  `UPDATE record_versions SET payload = '[]' WHERE entity = '` + EntityOdbacena + `'`,
		"trag se ne da upisati": `CREATE TRIGGER pukni BEFORE UPDATE ON odbacena_ocitanja BEGIN SELECT RAISE(ABORT, 'pukni'); END`,
	} {
		c := noviCvorZaRazmjenu(t, "a")
		letva := letvaUPodrucju(t, c, "letva-opet")
		s := satProbe{c, NewReadingRepository(c.db, c.rec), letva, uuid.New()}
		rd := models.Reading{ID: s.id, StationID: letva.ID.String(), MeasuredAt: time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb),
			LevelCm: cmProbe(312), SirovoCm: cmProbe(355), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
		if _, err := s.repo.ImportBatch(ctx, []models.Reading{rd}); err != nil {
			t.Fatal(err)
		}
		s.upisi(t, 331)
		s.obrisi(t)
		if _, err := c.db.Exec(kvar); err != nil {
			t.Fatal(err)
		}
		if _, err := s.repo.ImportBatch(ctx, []models.Reading{rd}); err == nil {
			t.Errorf("%s: greška nije javljena", ime)
		}
		if n := brojRedaka(t, c.db, `SELECT COUNT(*) FROM readings`); n != 0 {
			t.Errorf("%s: upisano %d očitanja", ime, n)
		}
	}
}

// Kad je kanal obrisan pa praćen iznova, trag može ostati bez verzije u
// knjizi. Izmjena, vraćanje i ponovno preuzimanje sata tada i dalje rade.
func TestTragBezVerzijeUKnjizi(t *testing.T) {
	ctx := context.Background()
	c := noviCvorZaRazmjenu(t, "a")
	letva := letvaUPodrucju(t, c, "letva-bez-knjige")
	s := satProbe{c, NewReadingRepository(c.db, c.rec), letva, uuid.New()}
	rd := models.Reading{ID: s.id, StationID: letva.ID.String(), MeasuredAt: time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb),
		LevelCm: cmProbe(312), SirovoCm: cmProbe(355), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	preuzmi := func() {
		t.Helper()
		if n, err := s.repo.ImportBatch(ctx, []models.Reading{rd}); err != nil || n != 1 {
			t.Fatalf("preuzeto %d %v", n, err)
		}
	}
	bezKnjige := func() {
		t.Helper()
		if _, err := c.db.Exec(`DELETE FROM record_versions WHERE entity = ?`, EntityOdbacena); err != nil {
			t.Fatal(err)
		}
	}
	trag := tragProbe{vrijednost: 312, sirovo: 355, ispravak: models.RucnaIzmjena}
	provjeri := func(korak string, zelim stanjeSata) {
		t.Helper()
		if got := s.stanje(t); got != zelim {
			t.Errorf("%s: %+v, želim %+v", korak, got, zelim)
		}
	}
	preuzmi()
	s.upisi(t, 331)
	bezKnjige()
	s.upisi(t, 328)
	provjeri("izmjena", stanjeSata{328, -1, true, trag})
	bezKnjige()
	s.vrati(t)
	trag.vraceno = true
	provjeri("vraćanje", stanjeSata{312, 355, false, trag})
	s.upisi(t, 331)
	bezKnjige()
	s.obrisi(t)
	preuzmi()
	trag.vraceno = false
	provjeri("ponovno preuzimanje", stanjeSata{312, 355, true, trag})
}
