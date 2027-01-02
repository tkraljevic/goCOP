package repository

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// bazaNovihVeza je baza s izmišljenim sektorom F, područjima 41 i 42, tri
// dionice, dva objekta i dvije letve. Letva Probno već je mjerodavna za
// F.41.1, F.41.2 i F.42.1.
func bazaNovihVeza(t *testing.T) *sql.DB {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('F', 'Sektor F', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (41, 'F', 'Mali sliv Primjerica', 'VGI Primjerica'), (42, 'F', 'Mali sliv Probni', 'VGI Probni')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES
			('F.41.1', 41, 'F', 'rijeka Primjerica', '2026-01-01', '2026-01-01'),
			('F.41.2', 41, 'F', 'rijeka Primjerica', '2026-01-01', '2026-01-01'),
			('F.42.1', 42, 'F', 'kanal Probni', '2026-01-01', '2026-01-01')`,
		`INSERT INTO structures (id, code, name, kind, sector_id, area_id, origin, created_at, updated_at) VALUES
			('ustava-1', 'ustava-1', 'Ustava Primjerica', 'USTAVA', 'F', 41, 'RUCNO', '2026-01-01', '2026-01-01'),
			('crpka-1', 'crpka-1', 'Crpna stanica Probna', 'CRPNA_STANICA', 'F', 42, 'RUCNO', '2026-01-01', '2026-01-01')`,
		`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES
			('letva-1', 'primjerovo', 'Primjerovo', '2026-01-01', '2026-01-01'), ('letva-2', 'probno', 'Probno', '2026-01-01', '2026-01-01')`,
		`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES
			('v1', 'F.42.1', 'letva-2', '2026-01-01'), ('v2', 'F.41.2', 'letva-2', '2026-01-01'), ('v3', 'F.41.1', 'letva-2', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return baza
}

// Nove veze dionice su objekti i letve kojih u dosadašnjem zapisu nije bilo.
// Objekt upisan u registar ovim istim spremanjem nije nova veza. Objekt kojeg
// u registru nema javlja se bez podataka, a letva uz dionice za koje je već
// mjerodavna, bez dionice koja se sprema. Isti objekt ili letva na dvije
// poddionice broji se jednom.
func TestNoveVezeDionice(t *testing.T) {
	baza := bazaNovihVeza(t)
	ctx := context.Background()
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	dosad := models.Section{Code: "F.41.1", Parts: []models.SectionPart{{
		Objects: []models.PartObject{{StructureID: "ustava-1"}}, StationIDs: []string{"letva-1"}}}}
	nova := &models.Section{Code: "F.41.1", AreaID: 41, SectorID: "F", Parts: []models.SectionPart{
		{Objects: []models.PartObject{{StructureID: "ustava-1"}, {StructureID: "crpka-1"}, {Name: "cestovni most"}, {StructureID: "upisan-sad"}},
			Embankments: []models.PartEmbankment{{StructureID: "nema-u-registru", Name: "nasip Primjerica"}, {StructureID: "crpka-1"}},
			StationIDs:  []string{"letva-1", "letva-2", "letva-nema"}},
		{StationIDs: []string{"letva-2", ""}},
	}}
	veze, err := noveVezeDionice(ctx, tx, dosad, nova, []string{"upisan-sad"})
	if err != nil {
		t.Fatal(err)
	}
	if len(veze.Objekti) != 2 || veze.Objekti[0].ID != "crpka-1" || veze.Objekti[0].Objekt == nil ||
		veze.Objekti[0].Objekt.Name != "Crpna stanica Probna" || veze.Objekti[0].Objekt.AreaID != 42 ||
		veze.Objekti[1].ID != "nema-u-registru" || veze.Objekti[1].Objekt != nil {
		t.Errorf("objekti: %+v", veze.Objekti)
	}
	zeliLetve := []VodomjerUzDionice{
		{ID: "letva-2", Naziv: "Probno", Dionice: []models.Section{{Code: "F.41.2", AreaID: 41, SectorID: "F"}, {Code: "F.42.1", AreaID: 42, SectorID: "F"}}},
		{ID: "letva-nema"},
	}
	if !reflect.DeepEqual(veze.Vodomjeri, zeliLetve) {
		t.Errorf("letve: %+v, želi %+v", veze.Vodomjeri, zeliLetve)
	}

	// isti zapis kao dosad: nema novih veza
	veze, err = noveVezeDionice(ctx, tx, dosad, &dosad, nil)
	if err != nil || veze.Objekti != nil || veze.Vodomjeri != nil {
		t.Errorf("bez izmjene: %+v, %v", veze, err)
	}
	// veza koja je s dionice maknuta nije nova
	veze, err = noveVezeDionice(ctx, tx, dosad, &models.Section{Code: "F.41.1", Parts: []models.SectionPart{{}}}, nil)
	if err != nil || veze.Objekti != nil || veze.Vodomjeri != nil {
		t.Errorf("maknute veze: %+v, %v", veze, err)
	}
	// nova dionica: sve su veze nove, a letva koja nije ni uz jednu dionicu nema popis
	veze, err = noveVezeDionice(ctx, tx, models.Section{}, &models.Section{Code: "F.41.3", Parts: dosad.Parts}, nil)
	if err != nil || len(veze.Objekti) != 1 || veze.Objekti[0].ID != "ustava-1" || veze.Objekti[0].Objekt == nil ||
		!reflect.DeepEqual(veze.Vodomjeri, []VodomjerUzDionice{{ID: "letva-1", Naziv: "Primjerovo"}}) {
		t.Errorf("nova dionica: %+v, %v", veze, err)
	}
}

// Kad se registar objekata ili veze letava ne daju pročitati, greška se vraća;
// veze se tada ne smiju proglasiti provjerenima.
func TestNoveVezeDioniceGreskaBaze(t *testing.T) {
	baza := bazaNovihVeza(t)
	ctx := context.Background()
	nova := &models.Section{Code: "F.41.1", Parts: []models.SectionPart{{
		Objects: []models.PartObject{{StructureID: "crpka-1"}}, StationIDs: []string{"letva-2"}}}}
	for _, tablica := range []string{"structures", "section_stations"} {
		tx, err := baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `ALTER TABLE `+tablica+` RENAME TO `+tablica+`_kvar`); err != nil {
			t.Fatal(err)
		}
		_, err = noveVezeDionice(ctx, tx, models.Section{}, nova, nil)
		if err == nil || errors.Is(err, sql.ErrNoRows) {
			t.Errorf("bez tablice %s: greška %v", tablica, err)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
	}
}

// Kroz spremanje dionice: nasip koji registar nema upisuje se pri spremanju pa
// nije nova veza, a objekt i letva iz registra jesu. Kad provjera novih veza
// odbije spremanje, ne ostaje ni dionica ni upisani nasip.
func TestSpremanjeDioniceJavljaNoveVeze(t *testing.T) {
	baza := bazaNovihVeza(t)
	ctx := context.Background()
	repo := NewSectionRepository(baza, ledger.New(baza, "test"))
	dionica := func() *models.Section {
		return &models.Section{Code: "F.41.3", AreaID: 41, Parts: []models.SectionPart{{Seq: 1, Description: "rijeka Primjerica, l.o.",
			Objects:     []models.PartObject{{StructureID: "crpka-1", Name: "CS Probna"}},
			Embankments: []models.PartEmbankment{{Name: "nasip Novi Primjer"}},
			StationIDs:  []string{"letva-2"}}}}
	}
	nasipa := func() (n int) {
		t.Helper()
		if err := baza.QueryRow(`SELECT COUNT(*) FROM structures WHERE kind = 'NASIP'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	var veze NoveVezeDionice
	odbijeno := errors.New("tuđi objekt")
	_, err := repo.SaveSectionUzProvjeru(ctx, dionica(), true, func(n NoveVezeDionice) error { veze = n; return odbijeno })
	if !errors.Is(err, odbijeno) {
		t.Fatalf("odbijeno spremanje: %v", err)
	}
	if len(veze.Objekti) != 1 || veze.Objekti[0].ID != "crpka-1" || veze.Objekti[0].Objekt == nil ||
		len(veze.Vodomjeri) != 1 || veze.Vodomjeri[0].ID != "letva-2" || len(veze.Vodomjeri[0].Dionice) != 3 {
		t.Errorf("nove veze: %+v", veze)
	}
	if got, err := repo.GetSectionByCode("F.41.3"); err == nil && got != nil {
		t.Errorf("odbijena dionica je upisana: %+v", got)
	}
	if n := nasipa(); n != 0 {
		t.Errorf("nakon odbijanja u registru je %d nasipa, želi 0", n)
	}

	if _, err := repo.SaveSectionUzProvjeru(ctx, dionica(), true, func(NoveVezeDionice) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetSectionByCode("F.41.3"); err != nil || got == nil || nasipa() != 1 {
		t.Fatalf("prihvaćena dionica: %+v, %v, nasipa %d", got, err, nasipa())
	}
	// drugo spremanje istog zapisa: nasip je sad u dosadašnjem zapisu, pa nema ničeg novog
	spremljena, err := repo.GetSectionByCode("F.41.3")
	if err != nil {
		t.Fatal(err)
	}
	veze = NoveVezeDionice{Objekti: []ObjektUzDionice{{ID: "nije pozvano"}}}
	if _, err := repo.SaveSectionUzProvjeru(ctx, spremljena, true, func(n NoveVezeDionice) error { veze = n; return nil }); err != nil {
		t.Fatal(err)
	}
	if veze.Objekti != nil || veze.Vodomjeri != nil {
		t.Errorf("ponovno spremanje: %+v", veze)
	}
}

// Objekt i voda nastali uz dionicu upisuju se u knjigu; kad zapisa nema ili
// ga knjiga ne primi, greška se vraća
func TestZabiljeziNastaloUzDionicu(t *testing.T) {
	baza := bazaNovihVeza(t)
	ctx := context.Background()
	nuzno(t, NewWatercourseRepository(baza, ledger.New(baza, "cvor")).CreateWatercourse(ctx, &models.Watercourse{Code: "potok-proba", OfficialName: "potok Proba", Name: "Proba"}))
	repo := NewSectionRepository(baza, ledger.New(baza, "cvor"))
	zabiljezi := func(kvar string, objekti, vode []string) error {
		tx, err := baza.BeginTx(ctx, nil)
		nuzno(t, err)
		defer tx.Rollback()
		if kvar != "" {
			_, err := tx.Exec(kvar)
			nuzno(t, err)
		}
		return repo.zabiljeziNastalo(ctx, tx, objekti, vode)
	}
	const neprima = `CREATE TRIGGER kvar BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'knjiga ne prima'); END`
	objekt, voda := []string{"ustava-1"}, []string{"potok-proba"}
	nuzno(t, zabiljezi("", objekt, voda))
	for ime, err := range map[string]error{
		"objekta nema":            zabiljezi("", []string{"nema"}, nil),
		"vode nema":               zabiljezi("", nil, []string{"nema"}),
		"knjiga ne prima objekt":  zabiljezi(neprima, objekt, nil),
		"knjiga ne prima ni vodu": zabiljezi(neprima, nil, voda),
	} {
		if err == nil {
			t.Errorf("%s: bez greške", ime)
		}
	}
}
