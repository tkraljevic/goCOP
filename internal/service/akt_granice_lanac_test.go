package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

func TestPocetakAktivneObraneLanacDnevnika(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "lanac-cop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo'), ('Q', 'Sektor Q', 'VGO Drugovo', 'COP Drugovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	repo := repository.NewJournalRepository(baza, ledger.New(baza, "test"))
	js := NewJournalService(repo, nil, nil)

	zg := func(g int, m time.Month, d, h, min int) *time.Time {
		v := time.Date(g, m, d, h, min, 0, 0, models.Zagreb)
		return &v
	}

	// 1. Prijelaz godine: zaključeni (i ovjereni) dnevnik 2026. (30.–31.12.) + otvoreni 2027. (od 1.1.)
	//    + raniji dnevnik iz istog dana (28.–30.12., ovjeren) -> lanac ide do 28.12.
	//    + stariji dnevnik s razmakom od 2 dana (20.–26.12.) -> NE ulazi u lanac
	//    + prijepis koji se nadovezuje (10.–28.12.) -> NE ulazi u lanac
	//    + dnevnik drugog sektora Q -> NE ulazi u lanac
	//    + zaključeni s kasnijim početkom istog dana -> NE pomiče početak unaprijed
	ovjera := *zg(2027, 1, 1, 0, 1)
	dnevnici := map[string]*models.Journal{
		"razmak2dana":  {CentarSektor: "P", Title: "Stari s razmakom", Year: 2026, StartedAt: zg(2026, 12, 20, 8, 0), EndedAt: zg(2026, 12, 26, 0, 0)},
		"prijepis":     {CentarSektor: "P", Title: "Prijepis", Year: 2026, StartedAt: zg(2026, 12, 10, 8, 0), EndedAt: zg(2026, 12, 28, 0, 0), Reconstruction: true},
		"drugiSektor":  {CentarSektor: "Q", Title: "Drugi sektor", Year: 2026, StartedAt: zg(2026, 12, 15, 8, 0), EndedAt: zg(2026, 12, 31, 0, 0)},
		"bezPocetka":   {CentarSektor: "P", Title: "Bez početka", Year: 2026, EndedAt: zg(2026, 12, 31, 0, 0)},
		"lanacPrvi":    {CentarSektor: "P", Title: "Lanac 1", Year: 2026, StartedAt: zg(2026, 12, 28, 8, 0), EndedAt: zg(2026, 12, 30, 0, 0), ZakljucenoAt: &ovjera},
		"lanacDrugi":   {CentarSektor: "P", Title: "Lanac 2", Year: 2026, StartedAt: zg(2026, 12, 30, 12, 0), EndedAt: zg(2026, 12, 31, 0, 0), ZakljucenoAt: &ovjera},
		"kasnijiIsti":  {CentarSektor: "P", Title: "Kasniji istog dana", Year: 2027, StartedAt: zg(2027, 1, 1, 8, 0), EndedAt: zg(2027, 1, 1, 12, 0)},
		"otvoreni2027": {CentarSektor: "P", Title: "Dnevnik COP-a, 2027.", Year: 2027, StartedAt: zg(2027, 1, 1, 0, 0)},
	}
	for ime, j := range dnevnici {
		if err := repo.SaveJournal(ctx, j); err != nil {
			t.Fatalf("%s: %v", ime, err)
		}
	}

	pocetak, err := js.PocetakAktivneObrane(ctx, "P")
	if err != nil || pocetak == nil || pocetak.ID != dnevnici["lanacPrvi"].ID {
		t.Fatalf("PocetakAktivneObrane = %+v (%v), očekivano lanacPrvi (%s)", pocetak, err, dnevnici["lanacPrvi"].ID)
	}

	// Akt od 31.12.2026. u 23:30 prolazi provjeru novog nacrta i ovjere; akt prije 28.12. u 08:00 odbija se
	s := &AktService{}
	s.SetObrana(js.AktivnaObrana, NewObjavaAkta(js, nil).Objavi)
	s.SetPocetakObrane(js.PocetakAktivneObrane)
	sad := *zg(2027, 1, 1, 0, 10)
	akt31 := &models.Akt{ID: "a-31", Sektor: "P", AreaID: 1, Broj: 1, Godina: 2026, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: *zg(2026, 12, 31, 23, 30), OvjerioID: "ov-1", Ovjerio: "Ana Anić"}
	if err := s.provjeriNoviNacrt(ctx, akt31, sad); err != nil {
		t.Errorf("nacrt 31.12. 23:30 mora proći: %v", err)
	}
	aktivni, err := js.AktivnaObrana(ctx, "P")
	if err != nil || aktivni == nil || aktivni.ID != dnevnici["otvoreni2027"].ID {
		t.Fatalf("AktivnaObrana mora ostati otvoreni2027: %+v %v", aktivni, err)
	}
	if err := vrijediZaOvjeru(akt31, s.dnevnikGranice(ctx, akt31, aktivni), sad); err != nil {
		t.Errorf("ovjera akta 31.12. 23:30 mora proći: %v", err)
	}
	// Obavijest o aktu i dalje ide u otvoreni dnevnik 2027.
	if up := NewObjavaAkta(js, nil).Objavi(ctx, nil, akt31, aktivni); len(up) != 0 {
		t.Errorf("objava akta u otvoreni2027: %v", up)
	}
	zapisi2027, err := repo.EntriesForJournal(ctx, dnevnici["otvoreni2027"].ID)
	if err != nil || len(zapisi2027) != 1 || !strings.Contains(zapisi2027[0].ReportedBy, akt31.Oznaka()) {
		t.Errorf("obavijest o aktu mora u otvoreni2027: %+v %v", zapisi2027, err)
	}
	// Akt prije početka lanca (27.12.) odbija se uz datum početka lanca (28.12.)
	aktPrije := &models.Akt{Sektor: "P", Vrijedi: *zg(2026, 12, 27, 23, 0)}
	aktPrije.Potvrde = potvrdeVrijedi(aktPrije, &models.User{FullName: "Ana Anić"}, true, sad)
	if err := s.provjeriNoviNacrt(ctx, aktPrije, sad); err == nil || !strings.Contains(err.Error(), "28. 12. 2026.") {
		t.Errorf("akt prije lanca: %v", err)
	}

	// 2. Usporedba po danima u našem vremenu (UTC 23:00 je 00:00 sljedećeg dana u Zagrebu)
	//    + kad dva zaključena dnevnika završavaju istog dana, bira se onaj s ranijim početkom
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('R', 'Sektor R', 'VGO', 'COP'), ('S', 'Sektor S', 'VGO', 'COP')`); err != nil {
		t.Fatal(err)
	}
	utcPoc := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)     // 2027-01-01 00:00 CET
	utcKraj := time.Date(2026, 12, 30, 23, 0, 0, 0, time.UTC)    // 2026-12-31 00:00 CET
	utcPrviPoc := time.Date(2026, 12, 29, 23, 0, 0, 0, time.UTC) // 2026-12-30 00:00 CET
	utcRaniji := time.Date(2026, 12, 27, 23, 0, 0, 0, time.UTC)  // 2026-12-28 00:00 CET
	utcZakljKasniji := &models.Journal{CentarSektor: "R", Title: "UTC kasniji", Year: 2026, StartedAt: &utcPrviPoc, EndedAt: &utcKraj}
	utcZakljRaniji := &models.Journal{CentarSektor: "R", Title: "UTC raniji", Year: 2026, StartedAt: &utcRaniji, EndedAt: &utcKraj}
	utcOtv := &models.Journal{CentarSektor: "R", Title: "UTC otvoren", Year: 2027, StartedAt: &utcPoc}
	for _, j := range []*models.Journal{utcZakljKasniji, utcZakljRaniji, utcOtv} {
		if err := repo.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := js.PocetakAktivneObrane(ctx, "R"); err != nil || got == nil || got.ID != utcZakljRaniji.ID {
		t.Errorf("spajanje po našem vremenu (CET/UTC): %+v %v", got, err)
	}

	// Stari dnevnik zaključen tek 2. 1. preklapa se s novim od 1. 1.: obrana
	// nije prekinuta, pa početak ostaje u starom
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('T', 'Sektor T', 'VGO', 'COP')`); err != nil {
		t.Fatal(err)
	}
	preklapa := &models.Journal{CentarSektor: "T", Title: "Zaključen 2. 1.", Year: 2026, StartedAt: zg(2026, 12, 28, 8, 0), EndedAt: zg(2027, 1, 2, 0, 0)}
	for _, j := range []*models.Journal{preklapa, {CentarSektor: "T", Title: "Novi", Year: 2027, StartedAt: zg(2027, 1, 1, 0, 0)}} {
		if err := repo.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := js.PocetakAktivneObrane(ctx, "T"); err != nil || got == nil || got.ID != preklapa.ID {
		t.Errorf("dnevnici koji se preklapaju: %+v %v", got, err)
	}

	// 3. Kad nema nijednog otvorenog dnevnika, aktivne obrane nema (nil)
	samoZaklj := &models.Journal{CentarSektor: "S", Title: "Samo zaključen", Year: 2026, StartedAt: &utcPrviPoc, EndedAt: &utcKraj}
	if err := repo.SaveJournal(ctx, samoZaklj); err != nil {
		t.Fatal(err)
	}
	if got, err := js.PocetakAktivneObrane(ctx, "S"); err != nil || got != nil {
		t.Errorf("bez otvorenog dnevnika mora vratiti nil, dobiveno %+v %v", got, err)
	}
}
