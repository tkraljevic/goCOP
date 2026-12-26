package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Novo izvješće dionice za prijašnji dan uzima stadij obrane koji je vrijedio
// tog dana u 07:00 po našem vremenu (iz ovjerenih akata preko AktService), za
// današnji dan ostaje stanje sada, a već spremljeno izvješće se ne mijenja.
// Podaci su izmišljeni.
func TestPredlozakStadijZaPrijasnjiDan(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "stadij.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Primjerica', 'VGI Primjerica', '')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES
			('P.1.1', 1, 'P', 'Dionica s aktima', '2026-01-01', '2026-01-01'),
			('P.1.2', 1, 'P', 'Dionica bez akata', '2026-01-01', '2026-01-01'),
			('P.1.3', 1, 'P', 'Dionica s epizodom', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	aktiRepo := repository.NewAktiRepository(baza, rec)
	aktiSvc := &AktService{repo: aktiRepo}
	epRepo := repository.NewEpisodeRepository(baza, rec)
	izvSvc := NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), nil, nil, nil, epRepo, nil, nil)
	izvSvc.SetStanjeObrane(aktiSvc.StanjeObrane)

	ctx := context.Background()
	sada := time.Now().In(models.Zagreb)
	danas := pocetakDana(sada)
	dan := func(prijeDana int) time.Time { return danas.AddDate(0, 0, -prijeDana) }
	sat := func(prijeDana, h int) time.Time {
		d := dan(prijeDana)
		return time.Date(d.Year(), d.Month(), d.Day(), h, 0, 0, 0, models.Zagreb)
	}

	br := 0
	spremiAkt := func(dionica, radnja string, stupanj models.DefensePhase, vrijedi time.Time, storniran bool) {
		t.Helper()
		br++
		ovj := vrijedi
		a := &models.Akt{
			ID: uuid.NewString(), Sektor: "P", AreaID: 1, Broj: br, Godina: vrijedi.Year(),
			Radnja: radnja, Stupanj: stupanj, Status: models.AktOvjeren,
			OvjeraKod: "KOD-" + uuid.NewString()[:6], OvjerenoAt: &ovj,
			Vrijedi: vrijedi, Dionice: []models.AktDionica{{Code: dionica}},
		}
		if storniran {
			a.Storno = &models.StornoAkta{Ponistio: "Ana Anić", Razlog: "pogreška", PonistenoAt: vrijedi}
		}
		if err := aktiRepo.SaveAkt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}

	// Slijed na P.1.1 (od najstarijeg dana prema danas):
	// -6 dana: bez akata još (dan prije proglašenja)
	// -5 dana u 06:00 (prije 7 h): uspostava pripremnog
	// -4 dana u 08:00 (poslije 7 h): uspostava redovne
	// -3 dana u 05:00: uspostava izvanredne — PONIŠTENA (storno)
	// -2 dana u 10:00 (poslije 7 h): prekid redovne
	// -1 dan u 06:00 (prije 7 h): prekid pripremnog
	// danas (sada - 10 min): ponovna uspostava redovne (za provjeru današnjeg dana)
	spremiAkt("P.1.1", models.AktUspostava, models.PhasePrep, sat(5, 6), false)
	spremiAkt("P.1.1", models.AktUspostava, models.PhaseRegular, sat(4, 8), false)
	spremiAkt("P.1.1", models.AktUspostava, models.PhaseEmergency, sat(3, 5), true)
	spremiAkt("P.1.1", models.AktPrekid, models.PhaseRegular, sat(2, 10), false)
	spremiAkt("P.1.1", models.AktPrekid, models.PhasePrep, sat(1, 6), false)
	spremiAkt("P.1.1", models.AktUspostava, models.PhaseRegular, sada.Add(-10*time.Minute), false)

	sec1 := &models.Section{Code: "P.1.1", AreaID: 1, SectorID: "P"}
	for _, s := range []struct {
		opis     string
		dan      time.Time
		ocekujem models.DefensePhase
	}{
		{"dan prije proglašenja", dan(6), models.PhaseNormal},
		{"dan proglašenja prije 7 h", dan(5), models.PhasePrep},
		{"dan proglašenja poslije 7 h", dan(4), models.PhasePrep},
		{"dan nakon proglašenja, s poništenom izvanrednom", dan(3), models.PhaseRegular},
		{"dan prekida poslije 7 h", dan(2), models.PhaseRegular},
		{"dan prekida prije 7 h", dan(1), models.PhaseNormal},
		{"današnji dan ostaje kao sada", danas, models.PhaseRegular},
	} {
		iz, err := izvSvc.Predlozak(ctx, sec1, s.dan)
		if err != nil {
			t.Fatalf("%s: %v", s.opis, err)
		}
		if iz.Stadij != s.ocekujem {
			t.Errorf("%s (%s): dobiveno %s, očekivano %s", s.opis, s.dan.Format("2006-01-02"), iz.Stadij, s.ocekujem)
		}
	}

	// Dionica bez akata i bez epizode: PhaseNormal
	sec2 := &models.Section{Code: "P.1.2", AreaID: 1, SectorID: "P"}
	if iz, err := izvSvc.Predlozak(ctx, sec2, dan(2)); err != nil || iz.Stadij != models.PhaseNormal {
		t.Errorf("dionica bez akata: %v %s", err, iz.Stadij)
	}

	// Dionica bez akata sa zatečenom otvorenom epizodom otvorenom od prije 2 dana u 06:00:
	// jučer i prekjučer (u 07:00) vrijedi epizoda, a prije 3 dana još nije postojala.
	if err := epRepo.SaveEpisode(ctx, &models.DefenseEpisode{
		ID: uuid.New(), SectionCode: "P.1.3", StartedAt: sat(2, 6).UTC(),
		Phase: models.PhasePrep, Origin: models.EpisodeFromOperator,
	}); err != nil {
		t.Fatal(err)
	}
	sec3 := &models.Section{Code: "P.1.3", AreaID: 1, SectorID: "P"}
	if iz, err := izvSvc.Predlozak(ctx, sec3, dan(3)); err != nil || iz.Stadij != models.PhaseNormal {
		t.Errorf("prije početka epizode: %v %s", err, iz.Stadij)
	}
	if iz, err := izvSvc.Predlozak(ctx, sec3, dan(2)); err != nil || iz.Stadij != models.PhasePrep {
		t.Errorf("nakon početka epizode: %v %s", err, iz.Stadij)
	}
	if iz, err := izvSvc.Predlozak(ctx, sec3, danas); err != nil || iz.Stadij != models.PhasePrep {
		t.Errorf("danas sa zatečenom epizodom: %v %s", err, iz.Stadij)
	}

	// Izvješće koje je već spremljeno ne mijenja se
	rukovoditelj := &models.User{ID: uuid.New(), FullName: "Ivo Ivić"}
	ovl := ovlastiOsobe(duznost(models.RoleSectionLeader, models.ScopeSection, "P", 1, "P.1.1"))
	spremljeno := &models.DnevnoIzvjesce{SectionCode: "P.1.1", Dan: dan(3), Stadij: models.PhaseEmergency}
	if err := izvSvc.Spremi(ctx, rukovoditelj, ovl, sec1, spremljeno); err != nil {
		t.Fatal(err)
	}
	if opet, err := izvSvc.Predlozak(ctx, sec1, dan(3)); err != nil || opet.ID != spremljeno.ID || opet.Stadij != models.PhaseEmergency {
		t.Errorf("spremljeno izvješće je promijenjeno: %+v %v", opet, err)
	}
}
