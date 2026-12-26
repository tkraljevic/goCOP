package service

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

func TestNeobjavljeniAktiCOP(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cop-neobjavljeni.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (71, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	repo := repository.NewJournalRepository(baza, ledger.New(baza, "test"))
	js := NewJournalService(repo, nil, nil)

	zg := func(g int, m time.Month, d, h, min int) time.Time {
		return time.Date(g, m, d, h, min, 0, 0, models.Zagreb)
	}
	ptr := func(v time.Time) *time.Time { return &v }

	// Proljetna obrana (odvojena od prosinačke)
	stariProljece := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Proljeće", Year: 2026,
		StartedAt: ptr(zg(2026, time.May, 1, 0, 0)), EndedAt: ptr(zg(2026, time.May, 10, 0, 0))}
	// Lanac: zaključeni D1 (10.–14. 12.) -> otvoreni D2 (od 15. 12.)
	d1 := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik 1", Year: 2026,
		StartedAt: ptr(zg(2026, time.December, 10, 0, 0)), EndedAt: ptr(zg(2026, time.December, 14, 0, 0))}
	d2 := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik 2", Year: 2026,
		StartedAt: ptr(zg(2026, time.December, 15, 0, 0))}
	prijepis := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Prijepis", Year: 2026,
		StartedAt: ptr(zg(2026, time.December, 1, 0, 0)), EndedAt: ptr(zg(2026, time.December, 14, 0, 0)), Reconstruction: true}
	for _, j := range []*models.Journal{stariProljece, d1, d2, prijepis} {
		if err := repo.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
	}

	bp := 71
	upisi := func(j *models.Journal, dan time.Time, javio string, storniran bool) {
		e := &models.JournalEntry{JournalID: j.ID, Date: dan, HappenedAt: &dan, Kind: models.EntryKindNotice,
			Podrucje: &bp, ReportedBy: javio, UserName: "Marko Markić", Text: "Obavijest " + javio, Voided: storniran}
		if err := repo.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	// U starom dnevniku D1:
	// - akt P-2/2026 (12. 12.) uredno je objavljen -> ne smije upozoriti u D2
	// - akt P-3/2026 (13. 12.) ima samo PONIŠTEN zapis -> MORA upozoriti u D2
	// - akt P-5/2026 (15. 12.) upisan je bez mreže u D1, ali ga nema u D2 -> MORA upozoriti u D2!
	upisi(d1, zg(2026, time.December, 12, 9, 0), izvorAkta+"P-2/2026", false)
	upisi(d1, zg(2026, time.December, 13, 9, 0), izvorAkta+"P-3/2026", true)
	upisi(d1, zg(2026, time.December, 15, 8, 0), izvorAkta+"P-5/2026", false)

	// U novom dnevniku D2:
	// - akt P-4/2026 (14. 12.) bio je prije otvaranja D2, ali je upisan u D2 -> ne smije upozoriti
	// - akt P-6/2026 (15. 12.) uredno je objavljen u D2 -> ne smije upozoriti
	// - akt P-7/2026 (15. 12.) ima poništen zapis u D2 -> MORA upozoriti
	upisi(d2, zg(2026, time.December, 15, 7, 0), izvorAkta+"P-4/2026", false)
	upisi(d2, zg(2026, time.December, 15, 10, 0), izvorAkta+"P-6/2026", false)
	upisi(d2, zg(2026, time.December, 15, 11, 0), izvorAkta+"P-7/2026", true)

	akt := func(id string, broj int, vrijedi time.Time, status string, storno bool) models.Akt {
		a := models.Akt{
			ID: id, Sektor: "P", AreaID: 71, Broj: broj, Godina: 2026,
			Radnja: models.AktUspostava, Stupanj: models.PhaseRegular,
			StationName: "Primjerovo", Vrijedi: vrijedi, Status: status,
			Ovjerio: "Ana Anić",
			Dionice: []models.AktDionica{{Code: "P.1.1"}},
		}
		if storno {
			a.Storno = &models.StornoAkta{Razlog: "pogreška", Ponistio: "Ana Anić", PonistenoAt: vrijedi}
		}
		return a
	}

	sviAkti := []models.Akt{
		akt("a1", 1, zg(2026, time.May, 5, 10, 0), models.AktOvjeren, false),         // stara obrana (svibanj) -> NE
		akt("a2", 2, zg(2026, time.December, 12, 9, 0), models.AktOvjeren, false),    // u D1 -> NE
		akt("a3", 3, zg(2026, time.December, 13, 9, 30), models.AktOvjeren, false),   // poništen u D1 -> DA (dan pomaknut na 15.12.)
		akt("a4", 4, zg(2026, time.December, 14, 23, 0), models.AktOvjeren, false),   // upisan u D2 -> NE
		akt("a5", 5, zg(2026, time.December, 15, 8, 15), models.AktOvjeren, false),   // offline u D1, nema u D2 -> DA
		akt("a5b", 11, zg(2026, time.December, 15, 8, 15), models.AktOvjeren, false), // isto vrijeme kao a5 -> sortirano po oznaci
		akt("a6", 6, zg(2026, time.December, 15, 10, 0), models.AktOvjeren, false),   // u D2 -> NE
		akt("a7", 7, zg(2026, time.December, 15, 11, 45), models.AktOvjeren, false),  // poništen u D2 -> DA
		akt("a8", 8, zg(2026, time.December, 16, 6, 0), models.AktOvjeren, false),    // najavljen unaprijed -> DA (dan=danas 15.12.)
		akt("a9", 9, zg(2026, time.December, 15, 12, 0), models.AktOvjeren, true),    // poništen akt -> NE
		akt("a10", 10, zg(2026, time.December, 15, 12, 30), models.AktNacrt, false),  // nacrt -> NE
	}

	zapisiD2, err := js.EntriesForJournal(ctx, d2.ID)
	if err != nil {
		t.Fatal(err)
	}
	sad := zg(2026, time.December, 15, 14, 20)
	citaj := func(context.Context, string) ([]models.Akt, error) { return sviAkti, nil }

	nedostaju, err := js.NeobjavljeniAktiCOP(ctx, d2, zapisiD2, citaj, sad)
	if err != nil {
		t.Fatalf("NeobjavljeniAktiCOP: %v", err)
	}
	var oznake []string
	for _, n := range nedostaju {
		oznake = append(oznake, n.Oznaka)
	}
	zelim := []string{"P-3/2026", "P-11/2026", "P-5/2026", "P-7/2026", "P-8/2026"}
	if !slices.Equal(oznake, zelim) {
		t.Fatalf("nedostaju = %v, želim %v", oznake, zelim)
	}

	// Provjera polja za predpopunu obrasca
	if nedostaju[0].Dan != "2026-12-15" || nedostaju[0].Sat != "14:20" {
		t.Errorf("akt prije otvaranja dnevnika: dan=%s sat=%s, želim 2026-12-15 14:20", nedostaju[0].Dan, nedostaju[0].Sat)
	}
	if nedostaju[2].Dan != "2026-12-15" || nedostaju[2].Sat != "08:15" || nedostaju[2].Javio != izvorAkta+"P-5/2026" {
		t.Errorf("offline akt: %+v", nedostaju[2])
	}
	if nedostaju[2].Tekst != TekstObjave(&sviAkti[4]) || nedostaju[2].AreaID != 71 || nedostaju[2].AktID != "a5" {
		t.Errorf("offline akt tekst/podrucje/id: %+v", nedostaju[2])
	}
	if nedostaju[4].Dan != "2026-12-15" || nedostaju[4].Sat != "14:20" {
		t.Errorf("najavljen unaprijed: dan=%s sat=%s, želim 2026-12-15 14:20", nedostaju[4].Dan, nedostaju[4].Sat)
	}

	// Otvoreni dnevnik bez StartedAt (rubni slučaj bez donje granice)
	bezPocetka := &models.Journal{ID: "bez-pocetka", Kind: models.JournalKindDefense, CentarSektor: "P"}
	if got, err := js.NeobjavljeniAktiCOP(ctx, bezPocetka, nil, func(context.Context, string) ([]models.Akt, error) {
		return []models.Akt{sviAkti[4]}, nil
	}, sad); err != nil || len(got) != 1 || got[0].Oznaka != "P-5/2026" {
		t.Errorf("dnevnik bez StartedAt: got=%+v err=%v", got, err)
	}

	// Zaključen dnevnik, prijepis, nil dnevnik ili nil čitač -> ništa
	for _, j := range []*models.Journal{nil, d1, prijepis, {CentarSektor: ""}} {
		if got, err := js.NeobjavljeniAktiCOP(ctx, j, nil, citaj, sad); err != nil || len(got) != 0 {
			t.Errorf("neotvoren dnevnik %+v: got=%v err=%v", j, got, err)
		}
	}
	if got, err := js.NeobjavljeniAktiCOP(ctx, d2, zapisiD2, nil, sad); err != nil || len(got) != 0 {
		t.Errorf("bez čitača akata: got=%v err=%v", got, err)
	}

	// Greška čitanja akata ne smije se prešutjeti
	if _, err := js.NeobjavljeniAktiCOP(ctx, d2, zapisiD2, func(context.Context, string) ([]models.Akt, error) {
		return nil, errors.New("baza zaključana")
	}, sad); err == nil {
		t.Error("greška čitanja akata mora se vratiti")
	}

	// Greška čitanja zapisa prijašnjeg dnevnika ne smije se prešutjeti
	if _, err := baza.Exec(`DROP TABLE journal_entries`); err != nil {
		t.Fatal(err)
	}
	if _, err := js.NeobjavljeniAktiCOP(ctx, d2, zapisiD2, citaj, sad); err == nil {
		t.Error("greška čitanja zapisa prijašnjeg dnevnika mora se vratiti")
	}

	// Greška čitanja dnevnika iz zatvorene baze ne smije se prešutjeti
	baza.Close()
	if _, err := js.NeobjavljeniAktiCOP(ctx, d2, zapisiD2, citaj, sad); err == nil {
		t.Error("greška čitanja dnevnika mora se vratiti")
	}
}
