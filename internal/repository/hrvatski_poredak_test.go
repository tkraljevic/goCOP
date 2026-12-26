package repository

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Mjerenje brzine popisa naselja (7000) i letvi (1000) s pretragom i bez nje.
// Pokreće se s -v za očitanje vremena u milisekundama.
func TestMjerenjePopisaNaseljaILetvi(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "mjerenje.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	tx, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO counties (id, code, name, seat, website) VALUES (1, '01', 'Čakovečka županija', 'Čakovec', '')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO municipalities (id, county_id, name, type, email, phone, website) VALUES (1, 1, 'Čakovec', 'GRAD', '', '', '')`); err != nil {
		t.Fatal(err)
	}
	prefiksi := []string{"Čvorovo", "Ćuprija", "Đakovo", "Šibenik", "Županja", "Bjelovar", "Crikvenica", "Daruvar", "Slatina", "Zadar"}
	stmtS, err := tx.Prepare(`INSERT INTO settlements (id, municipality_id, county_id, name, postal_code, population) VALUES (?, 1, 1, ?, ?, 100)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 7000; i++ {
		ime := fmt.Sprintf("%s %04d", prefiksi[i%len(prefiksi)], i)
		if _, err := stmtS.Exec(i, ime, fmt.Sprintf("%05d", 10000+i)); err != nil {
			t.Fatal(err)
		}
	}
	stmtS.Close()

	const kad = "2026-01-01 00:00:00"
	stmtL, err := tx.Prepare(`INSERT INTO stations (id, code, name, watercourse, created_at, updated_at) VALUES (?, ?, ?, 'Primjerica', ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 1000; i++ {
		ime := fmt.Sprintf("%s %04d", prefiksi[i%len(prefiksi)], i)
		id := db.StableID("station", fmt.Sprintf("mjerenje-%04d", i))
		if _, err := stmtL.Exec(id.String(), fmt.Sprintf("mjerenje-%04d", i), ime, kad, kad); err != nil {
			t.Fatal(err)
		}
	}
	stmtL.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	rec := ledger.New(baza, "mjerenje")
	terrRepo := NewTerritoryRepository(baza, rec)
	stRepo := NewStationRepository(baza, rec)
	ctx := context.Background()

	// Zagrijavanje
	if _, err := terrRepo.ListSettlements(ctx, 0, 0, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := stRepo.ListStations(ctx, "", "", "", false); err != nil {
		t.Fatal(err)
	}

	mjeri := func(naziv string, fn func() (int, error)) {
		t.Helper()
		const pon = 5
		var najbolje time.Duration
		var broj int
		for i := range pon {
			poc := time.Now()
			n, err := fn()
			tr := time.Since(poc)
			if err != nil {
				t.Fatalf("%s: %v", naziv, err)
			}
			broj = n
			if i == 0 || tr < najbolje {
				najbolje = tr
			}
		}
		t.Logf("%s: %d stavki, najbolje=%v", naziv, broj, najbolje)
	}

	mjeri("naselja bez pretrage", func() (int, error) {
		l, err := terrRepo.ListSettlements(ctx, 0, 0, "")
		return len(l), err
	})
	mjeri("naselja s pretragom (bjelovar)", func() (int, error) {
		l, err := terrRepo.ListSettlements(ctx, 0, 0, "bjelovar")
		return len(l), err
	})
	mjeri("naselja s pretragom (čvor)", func() (int, error) {
		l, err := terrRepo.ListSettlements(ctx, 0, 0, "čvor")
		return len(l), err
	})
	mjeri("letve bez pretrage", func() (int, error) {
		l, err := stRepo.ListStations(ctx, "", "", "", false)
		return len(l), err
	})
	mjeri("letve s pretragom (bjelovar)", func() (int, error) {
		l, err := stRepo.ListStations(ctx, "bjelovar", "", "", false)
		return len(l), err
	})
	mjeri("letve s pretragom (čvor)", func() (int, error) {
		l, err := stRepo.ListStations(ctx, "čvor", "", "", false)
		return len(l), err
	})
}

// Pretraga i poredak letvi s hrvatskim dijakriticima: mala slova nalaze velika
// (čvor -> Čvorovo, đak -> Đakovo, šib -> Šibenik, žup -> Županja, ćup -> Ćuprija),
// a poredak prati hrvatsku abecedu (C, Č, Ć, D, Đ, S, Š, Z, Ž).
func TestHrvatskaPretragaIPoredakLetvi(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "hr_letve.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	repo := NewStationRepository(baza, rec)
	ctx := context.Background()

	imena := []string{"Zadar", "Županja", "Crikvenica", "Čvorovo", "Ćuprija", "Daruvar", "Đakovo", "Slatina", "Šibenik"}
	for i, ime := range imena {
		st := &models.Station{Code: fmt.Sprintf("l-%d", i), Name: ime, Watercourse: "Primjerica"}
		if err := repo.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
	}

	sve, err := repo.ListStations(ctx, "", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	ocekivaniPoredak := []string{"Crikvenica", "Čvorovo", "Ćuprija", "Daruvar", "Đakovo", "Slatina", "Šibenik", "Zadar", "Županja"}
	if got := nazivi(sve); !reflect.DeepEqual(got, ocekivaniPoredak) {
		t.Errorf("poredak letvi:\n  dobiveno:  %v\n  očekivano: %v", got, ocekivaniPoredak)
	}

	for upit, ocekivano := range map[string]string{
		"čvor": "Čvorovo",
		"ČVOR": "Čvorovo",
		"ćup":  "Ćuprija",
		"đak":  "Đakovo",
		"šib":  "Šibenik",
		"žup":  "Županja",
		"l-3":  "Čvorovo",
		"č_or": "Čvorovo",
		"č%vo": "Čvorovo",
	} {
		nadjene, err := repo.ListStations(ctx, upit, "", "", false)
		if err != nil {
			t.Fatalf("upit %q: %v", upit, err)
		}
		if got := nazivi(nadjene); !reflect.DeepEqual(got, []string{ocekivano}) {
			t.Errorf("upit %q: dobiveno %v, očekivano [%s]", upit, got, ocekivano)
		}
	}
	// Slovo „c” ne mora naći „č”.
	if cNadjene, err := repo.ListStations(ctx, "cvor", "", "", false); err != nil || len(cNadjene) != 0 {
		t.Errorf("upit cvor: dobiveno %v (%v), očekivano prazno", nazivi(cNadjene), err)
	}
}

// Hrvatska pretraga i poredak u ostalim repozitorijima: vode, objekti,
// dionice, teritorij, akti, prijave, korisnici, izvođači i skladišta.
func TestHrvatskaPretragaIPoredakSvihRepozitorija(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "hr_svi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	const kad = "'2026-01-01 00:00:00'"
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('A', 'Sektor A', 'VGO A', 'COP A')`,
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO B', 'COP B')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'A', 'Sliv A1', 'VGI A1', '')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (2, 'B', 'Sliv B2', 'VGI B2', '')`,
		`INSERT INTO counties (id, code, name, seat, website) VALUES (1, '01', 'Zagrebačka', 'Zagreb', '')`,
		`INSERT INTO counties (id, code, name, seat, website) VALUES (2, '02', 'Čakovečka', 'Čakovec', '')`,
		`INSERT INTO municipalities (id, county_id, name, type, postal_code, head_name, email, phone, website) VALUES (1, 1, 'Zelina', 'GRAD', '10380', 'Željko Željkić', '', '', '')`,
		`INSERT INTO municipalities (id, county_id, name, type, postal_code, head_name, email, phone, website) VALUES (2, 2, 'Čakovec', 'GRAD', '40000', 'Đuro Đurić', '', '', '')`,
		`INSERT INTO municipalities (id, county_id, name, type, postal_code, head_name, email, phone, website) VALUES (3, 2, 'Cestica', 'OPCINA', '42208', 'Šime Šimić', '', '', '')`,
		`INSERT INTO settlements (id, municipality_id, county_id, name, postal_code, population) VALUES (1, 2, 2, 'Žiškovec', '40000', 100)`,
		`INSERT INTO settlements (id, municipality_id, county_id, name, postal_code, population) VALUES (2, 2, 2, 'Čakovec', '40000', 100)`,
		`INSERT INTO settlements (id, municipality_id, county_id, name, postal_code, population) VALUES (3, 2, 2, 'Cirkovljan', '40323', 100)`,
		`INSERT INTO settlements (id, municipality_id, county_id, name, postal_code, population) VALUES (4, 2, 2, 'Zebanec', '40316', 100)`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatalf("oslonac: %v\n%s", err, q)
		}
	}
	rec := ledger.New(baza, "test")
	ctx := context.Background()

	// 1. Vodotoci
	wRepo := NewWatercourseRepository(baza, rec)
	for _, w := range []models.Watercourse{
		{Code: "zrmanja", Name: "Zrmanja", OfficialName: "Zrmanja"},
		{Code: "cazma", Name: "Čazma", OfficialName: "Čazma"},
		{Code: "cetina", Name: "Cetina", OfficialName: "Cetina"},
	} {
		wCopy := w
		if err := wRepo.CreateWatercourse(ctx, &wCopy); err != nil {
			t.Fatal(err)
		}
	}
	vode, err := wRepo.ListWatercourses(ctx, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	var imenaVoda []string
	for _, w := range vode {
		imenaVoda = append(imenaVoda, w.Name)
	}
	if !reflect.DeepEqual(imenaVoda, []string{"Cetina", "Čazma", "Zrmanja"}) {
		t.Errorf("poredak voda: %v", imenaVoda)
	}
	if nadjene, err := wRepo.ListWatercourses(ctx, "čaz", "", false); err != nil || len(nadjene) != 1 || nadjene[0].Code != "cazma" {
		t.Errorf("pretraga voda čaz: %+v %v", nadjene, err)
	}

	// 2. Objekti (poredak: area_id, kind, hrvatski name + pretraga)
	sRepo := NewStructureRepository(baza, rec)
	for _, s := range []models.Structure{
		{Code: "o1", Name: "Zidana ustava", Kind: models.StructureKindSluice, SectorID: "A", AreaID: 1},
		{Code: "o2", Name: "Čelična ustava", Kind: models.StructureKindSluice, SectorID: "A", AreaID: 1},
		{Code: "o3", Name: "Ciglana ustava", Kind: models.StructureKindSluice, SectorID: "A", AreaID: 1},
		{Code: "o4", Name: "Šljunčani nasip", Kind: models.StructureKindEmbankment, SectorID: "A", AreaID: 1},
		{Code: "o5", Name: "Đurđevačka stanica", Kind: models.StructureKindPumpingStation, SectorID: "B", AreaID: 2},
	} {
		sc := s
		if err := sRepo.CreateStructure(ctx, &sc); err != nil {
			t.Fatal(err)
		}
	}
	objekti, err := sRepo.ListStructures(ctx, "", 0, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var imenaObj []string
	for _, o := range objekti {
		imenaObj = append(imenaObj, o.Name)
	}
	if !reflect.DeepEqual(imenaObj, []string{"Šljunčani nasip", "Ciglana ustava", "Čelična ustava", "Zidana ustava", "Đurđevačka stanica"}) {
		t.Errorf("poredak objekata: %v", imenaObj)
	}
	if nadjeni, err := sRepo.ListStructures(ctx, "", 0, "", "čelič"); err != nil || len(nadjeni) != 1 || nadjeni[0].Code != "o2" {
		t.Errorf("pretraga objekata čelič: %+v %v", nadjeni, err)
	}

	// 3. Dionice (pretraga + GetOfficersForSection hrvatski poredak)
	secRepo := NewSectionRepository(baza, rec)
	if _, err := baza.Exec(`INSERT INTO sections (code, area_id, sector_id, description, protected_area, notes, created_at, updated_at)
		VALUES ('A.1.1', 1, 'A', 'Čazmanski nasip', 'Šumsko područje', 'Đakovačka napomena', ` + kad + `, ` + kad + `)`); err != nil {
		t.Fatal(err)
	}
	if nadjene, err := secRepo.ListSections("", 0, "čazman"); err != nil || len(nadjene) != 1 || nadjene[0].Code != "A.1.1" {
		t.Errorf("pretraga dionica čazman: %+v %v", nadjene, err)
	}
	if nadjene, err := secRepo.ListSections("", 0, "šumsko"); err != nil || len(nadjene) != 1 {
		t.Errorf("pretraga dionica šumsko: %+v %v", nadjene, err)
	}
	if nadjene, err := secRepo.ListSections("", 0, "đakovač"); err != nil || len(nadjene) != 1 {
		t.Errorf("pretraga dionica đakovač: %+v %v", nadjene, err)
	}

	// 4. Teritorij (općine, naselja, teritoriji dionice)
	tRepo := NewTerritoryRepository(baza, rec)
	opcine, err := tRepo.ListMunicipalities(ctx, 0, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var imenaOpc []string
	for _, m := range opcine {
		imenaOpc = append(imenaOpc, m.Name)
	}
	if !reflect.DeepEqual(imenaOpc, []string{"Cestica", "Čakovec", "Zelina"}) {
		t.Errorf("poredak općina: %v", imenaOpc)
	}
	if nadjene, err := tRepo.ListMunicipalities(ctx, 0, "", "čakovec"); err != nil || len(nadjene) != 1 || nadjene[0].Name != "Čakovec" {
		t.Errorf("pretraga općina čakovec: %+v %v", nadjene, err)
	}
	if nadjene, err := tRepo.ListMunicipalities(ctx, 0, "", "čakovečk"); err != nil || len(nadjene) != 2 {
		t.Errorf("pretraga županije čakovečk: %+v %v", nadjene, err)
	}
	if nadjene, err := tRepo.ListMunicipalities(ctx, 0, "", "đuro"); err != nil || len(nadjene) != 1 || nadjene[0].Name != "Čakovec" {
		t.Errorf("pretraga načelnika đuro: %+v %v", nadjene, err)
	}
	naselja, err := tRepo.ListSettlements(ctx, 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var imenaNas []string
	for _, s := range naselja {
		imenaNas = append(imenaNas, s.Name)
	}
	if !reflect.DeepEqual(imenaNas, []string{"Cirkovljan", "Čakovec", "Zebanec", "Žiškovec"}) {
		t.Errorf("poredak naselja: %v", imenaNas)
	}
	if nadjena, err := tRepo.ListSettlements(ctx, 0, 0, "žiš"); err != nil || len(nadjena) != 1 || nadjena[0].Name != "Žiškovec" {
		t.Errorf("pretraga naselja žiš: %+v %v", nadjena, err)
	}
	for i, st := range []struct {
		cid, mid int
		sid      any
	}{
		{1, 1, nil}, {2, 2, 1}, {2, 2, 2}, {2, 3, nil},
	} {
		if _, err := baza.Exec(`INSERT INTO section_territories (id, section_code, county_id, municipality_id, settlement_id, created_at) VALUES (?, 'A.1.1', ?, ?, ?, `+kad+`)`,
			fmt.Sprintf("st-%d", i), st.cid, st.mid, st.sid); err != nil {
			t.Fatal(err)
		}
	}
	terrDion, err := tRepo.GetSectionTerritories(ctx, "A.1.1")
	if err != nil {
		t.Fatal(err)
	}
	var kljuceviTerr []string
	for _, x := range terrDion {
		kljuceviTerr = append(kljuceviTerr, x.CountyName+"/"+x.MunicipalityName+"/"+x.SettlementName)
	}
	if !reflect.DeepEqual(kljuceviTerr, []string{"Čakovečka/Cestica/", "Čakovečka/Čakovec/Čakovec", "Čakovečka/Čakovec/Žiškovec", "Zagrebačka/Zelina/"}) {
		t.Errorf("poredak teritorija dionice: %v", kljuceviTerr)
	}

	// 5. Akti (samo pretraga)
	aRepo := NewAktiRepository(baza, rec)
	if err := aRepo.SaveNacrt(ctx, &models.Akt{
		ID: "akt-hr-1", Sektor: "A", AreaID: 1, Godina: 2026,
		Radnja: models.AktUspostava, Stupanj: models.PhasePrep, Status: models.AktNacrt,
		StationName: "Čvorovo", Napomena: "Široko izlijevanje", Izradio: "Željko Željkić",
		Vrijedi: time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	for _, upit := range []string{"čvor", "široko", "željko"} {
		if nadjeni, err := aRepo.ListAkti(ctx, FiltarAkata{Trazi: upit}); err != nil || len(nadjeni) != 1 {
			t.Errorf("pretraga akata %q: %d %v", upit, len(nadjeni), err)
		}
	}

	// 6. Prijave (samo pretraga)
	pRepo := NewPrijavaRepository(baza, rec)
	if err := pRepo.Save(ctx, &models.PrijavaSTerena{
		ID: "prij-hr-1", Vrsta: models.PrijavaPrijava, Status: models.PrijavaNacrt,
		Datum: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Sektor: "A", AreaID: 1,
		Naslov: "Šteta na nasipu", Opis: "Čep u propustu", Vodotok: "Đakovački potok",
	}); err != nil {
		t.Fatal(err)
	}
	for _, upit := range []string{"šteta", "čep", "đakovač"} {
		if nadjene, err := pRepo.List(ctx, FiltarPrijava{Trazi: upit}); err != nil || len(nadjene) != 1 {
			t.Errorf("pretraga prijava %q: %d %v", upit, len(nadjene), err)
		}
	}

	// 7. Korisnici (samo pretraga + postojeći poredak)
	uRepo := NewUserRepository(baza, rec)
	for _, u := range []struct{ user, name, org string }{
		{"zzivkovic", "Željko Živković", "Čakovečka ispostava"},
		{"ccacic", "Čedo Čačić", "Šibenska služba"},
	} {
		usr := &models.User{Username: u.user, PasswordHash: "x", FullName: u.name, OrgName: u.org, IsActive: true}
		if err := uRepo.CreateUser(usr, nil); err != nil {
			t.Fatal(err)
		}
	}
	if nadjeni, err := uRepo.ListUsers("", 0, "", "želj", ""); err != nil || len(nadjeni) != 1 || nadjeni[0].Username != "zzivkovic" {
		t.Errorf("pretraga korisnika želj: %+v %v", nadjeni, err)
	}
	if nadjeni, err := uRepo.ListUsers("", 0, "", "čakov", ""); err != nil || len(nadjeni) != 1 || nadjeni[0].Username != "zzivkovic" {
		t.Errorf("pretraga korisnika po org čakov: %+v %v", nadjeni, err)
	}
	if nadjeni, err := uRepo.ListUsers("", 0, "", "čedo", ""); err != nil || len(nadjeni) != 1 || nadjeni[0].Username != "ccacic" {
		t.Errorf("pretraga korisnika čedo: %+v %v", nadjeni, err)
	}

	// 8. Izvođači (poredak)
	oRepo := NewOrgRepository(baza, rec)
	for _, ime := range []string{"Zelena voda d.o.o.", "Čista rijeka d.o.o.", "Cestograd d.o.o."} {
		if err := oRepo.SaveContractor(ctx, &models.Contractor{Name: ime, Active: true}, nil); err != nil {
			t.Fatal(err)
		}
	}
	firme, err := oRepo.ListContractors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var imenaFirmi []string
	for _, f := range firme {
		imenaFirmi = append(imenaFirmi, f.Name)
	}
	if !reflect.DeepEqual(imenaFirmi, []string{"Cestograd d.o.o.", "Čista rijeka d.o.o.", "Zelena voda d.o.o."}) {
		t.Errorf("poredak izvođača: %v", imenaFirmi)
	}

	// 9. Skladišta MTS (poredak: sektor, area_id, centralno DESC, hrvatski naziv)
	mRepo := NewMtsRepository(baza, rec)
	for _, s := range []models.Skladiste{
		{Sektor: "A", AreaID: 1, Naziv: "Zagrebačko", Aktivno: true},
		{Sektor: "A", AreaID: 1, Naziv: "Čakovečko", Aktivno: true},
		{Sektor: "A", AreaID: 1, Naziv: "Cestičko", Aktivno: true},
		{Sektor: "A", AreaID: 1, Naziv: "Županijsko središnje", Centralno: true, Aktivno: true},
		{Sektor: "B", AreaID: 2, Naziv: "Đakovačko", Aktivno: true},
	} {
		sc := s
		if err := mRepo.SaveSkladiste(ctx, &sc); err != nil {
			t.Fatal(err)
		}
	}
	skladista, err := mRepo.ListSkladista(ctx, "", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	var imenaSkl []string
	for _, s := range skladista {
		imenaSkl = append(imenaSkl, s.Naziv)
	}
	if !reflect.DeepEqual(imenaSkl, []string{"Županijsko središnje", "Cestičko", "Čakovečko", "Zagrebačko", "Đakovačko"}) {
		t.Errorf("poredak skladišta: %v", imenaSkl)
	}

	// Prazan i jednočlani niz za sloziHrvatski
	sloziHrvatski([]string{}, func(s string) string { return s })
	sloziHrvatski([]string{"Čvor"}, func(s string) string { return s })
}
