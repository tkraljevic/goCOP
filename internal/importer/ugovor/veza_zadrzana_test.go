package ugovor

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

func pripremiSBazom(t *testing.T) (Deps, *sql.DB) {
	t.Helper()
	db.KoristiIzmisljenePodatke(t)
	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ugovor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := db.SeedInitialData(database); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(database, "test-node")
	users := repository.NewUserRepository(database, rec)
	areas, err := users.ListAreas("")
	if err != nil {
		t.Fatal(err)
	}
	return Deps{
		Waters:      repository.NewWatercourseRepository(database, rec),
		Structures:  repository.NewStructureRepository(database, rec),
		Maintenance: repository.NewMaintenanceRepository(database, rec),
		Areas:       areas,
	}, database
}

func brojVerzija(t *testing.T, baza *sql.DB) int {
	t.Helper()
	var n int
	if err := baza.QueryRow(`SELECT COUNT(*) FROM record_versions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func pronadjiIshod(t *testing.T, rep Report, ime string) Match {
	t.Helper()
	for _, m := range rep.Locations {
		if m.Location.Name == ime {
			return m
		}
	}
	t.Fatalf("nema lokacije %q u izvješću", ime)
	return Match{}
}

// Ponovni uvoz iste datoteke ne stvara nove verzije, ne pregazi ručno
// ispravljenu vezu na postojeću vodu ili nasip, u pregledu pokaže što bi uvoz
// sam izabrao, a smije popuniti praznu vezu i zamijeniti vezu na obrisani zapis.
func TestPonovniUvozCuvaRucnuVezu(t *testing.T) {
	deps, baza := pripremiSBazom(t)
	ctx := context.Background()
	path := uzorakUgovora(t)

	rep1, err := Run(ctx, Options{Path: path, Deps: deps, Aliases: map[string]string{"Kanal Probni - GDK za CS Probni": "kanal-probni"}})
	if err != nil {
		t.Fatal(err)
	}
	if rep1.LocationsWritten != 5 {
		t.Errorf("prvi uvoz upisao %d lokacija, očekivano 5", rep1.LocationsWritten)
	}

	// Drugi uvoz iste datoteke bez izmjena ne smije stvoriti nijednu novu verziju
	prije := brojVerzija(t, baza)
	rep2, err := Run(ctx, Options{Path: path, Deps: deps})
	if err != nil {
		t.Fatal(err)
	}
	if rep2.LocationsWritten != 0 {
		t.Errorf("drugi uvoz upisao %d lokacija, očekivano 0", rep2.LocationsWritten)
	}
	if poslije := brojVerzija(t, baza); poslije != prije {
		t.Errorf("drugi uvoz iste datoteke stvorio %d novih verzija (prije %d, poslije %d)", poslije-prije, prije, poslije)
	}

	// Ručni ispravak veze na drugu postojeću vodu i zamjena nasipa vodom
	idGran := repository.MaintainedWaterID(1, "Potok Graničnik")
	mw, err := deps.Maintenance.GetWater(ctx, idGran)
	if err != nil || mw == nil {
		t.Fatalf("Potok Graničnik: %+v %v", mw, err)
	}
	mw.WatercourseCode = "kanal-probni"
	if err := deps.Maintenance.UpsertWater(ctx, mw); err != nil {
		t.Fatal(err)
	}

	idNasip := repository.MaintainedWaterID(1, "Nasip Probni")
	mwNasip, err := deps.Maintenance.GetWater(ctx, idNasip)
	if err != nil || mwNasip == nil {
		t.Fatalf("Nasip Probni: %+v %v", mwNasip, err)
	}
	stariNasipID := mwNasip.StructureID
	mwNasip.StructureID = ""
	mwNasip.WatercourseCode = "kanal-probni"
	if err := deps.Maintenance.UpsertWater(ctx, mwNasip); err != nil {
		t.Fatal(err)
	}

	// Pregled prije upisa pokazuje sadašnju vezu i onu koju bi uvoz izabrao
	pregled, err := Run(ctx, Options{Path: path, DryRun: true, Deps: deps})
	if err != nil {
		t.Fatal(err)
	}
	if pregled.DifferentLinks != 2 || pregled.Kept != 3 || !strings.Contains(pregled.Summary(), "sa zadržanom vezom") {
		t.Errorf("pregled zadržanih veza: %+v (%s)", pregled, pregled.Summary())
	}
	mg := pronadjiIshod(t, pregled, "Potok Graničnik")
	if mg.Status != StatusKept || mg.Code != "kanal-probni" || mg.Display != "kanal Probni" || !strings.Contains(mg.ImportChoice, "potok-granicnik-primjerica") {
		t.Errorf("pregled Graničnik: %+v", mg)
	}
	mn := pronadjiIshod(t, pregled, "Nasip Probni")
	if mn.Status != StatusKept || mn.Code != "kanal-probni" || mn.ImportChoice != "Nasip Probni (nasip)" {
		t.Errorf("pregled Nasip Probni: %+v", mn)
	}

	// Pravi ponovni uvoz ne mijenja postojeće ručne veze
	if _, err := Run(ctx, Options{Path: path, Deps: deps}); err != nil {
		t.Fatal(err)
	}
	mwPoslije, err := deps.Maintenance.GetWater(ctx, idGran)
	if err != nil || mwPoslije.WatercourseCode != "kanal-probni" {
		t.Errorf("ponovni uvoz vratio vezu na %q (%v) umjesto ručnog %q", mwPoslije.WatercourseCode, err, "kanal-probni")
	}

	// Lokacija bez veze i dalje dobije vezu iz uvoza
	mwPoslije.WatercourseCode = ""
	if err := deps.Maintenance.UpsertWater(ctx, mwPoslije); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, Options{Path: path, Deps: deps}); err != nil {
		t.Fatal(err)
	}
	mwPopunjen, err := deps.Maintenance.GetWater(ctx, idGran)
	if err != nil || mwPopunjen.WatercourseCode != "potok-granicnik-primjerica" {
		t.Errorf("prazna veza nije popunjena: %q (%v)", mwPopunjen.WatercourseCode, err)
	}

	// Veza na vodu obrisanu iz registra nije ispravak: uvoz je smije zamijeniti
	obrisana := models.Watercourse{Code: "voda-za-brisanje", OfficialName: "Voda za brisanje", Name: "za brisanje", Kind: "potok"}
	if err := deps.Waters.CreateWatercourse(ctx, &obrisana); err != nil {
		t.Fatal(err)
	}
	mwPopunjen.WatercourseCode = obrisana.Code
	if err := deps.Maintenance.UpsertWater(ctx, mwPopunjen); err != nil {
		t.Fatal(err)
	}
	if err := deps.Waters.DeleteWatercourse(ctx, obrisana.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, Options{Path: path, Deps: deps}); err != nil {
		t.Fatal(err)
	}
	mwZamijenjen, err := deps.Maintenance.GetWater(ctx, idGran)
	if err != nil || mwZamijenjen.WatercourseCode != "potok-granicnik-primjerica" {
		t.Errorf("veza na obrisanu vodu nije zamijenjena: %q (%v)", mwZamijenjen.WatercourseCode, err)
	}

	// Veza na nasip obrisan iz registra također se smije zamijeniti
	mwNasip.WatercourseCode = ""
	mwNasip.StructureID = stariNasipID
	if err := deps.Maintenance.UpsertWater(ctx, mwNasip); err != nil {
		t.Fatal(err)
	}
	if err := deps.Structures.DeleteStructure(ctx, uuid.MustParse(stariNasipID)); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, Options{Path: path, Deps: deps}); err != nil {
		t.Fatal(err)
	}
	mwNasipNovi, err := deps.Maintenance.GetWater(ctx, idNasip)
	if err != nil || mwNasipNovi.StructureID == "" {
		t.Fatalf("lokacija je ostala bez nasipa: %+v (%v)", mwNasipNovi, err)
	}
	// Ponovno uvezen nasip iste šifre ima istu oznaku, pa se gleda postoji li
	if st, err := deps.Structures.GetStructure(ctx, uuid.MustParse(mwNasipNovi.StructureID)); err != nil || st == nil || st.Name != "Nasip Probni" {
		t.Errorf("veza vodi na nasip kojeg nema u registru: %+v (%v)", st, err)
	}
}

// Kad uvoz za već vezanu lokaciju ne bi našao vodu ili nasip u registru
// (stvorio bi novi zapis), postojeća veza ostaje, novi zapis se ne stvara,
// a pregled pokazuje „nova voda” ili „novi objekt (nasip)”.
func TestZadrzanaVezaNeStvaraNovuVoduNiNasip(t *testing.T) {
	deps, baza := pripremiSBazom(t)
	ctx := context.Background()
	for _, ime := range []string{"Bujica Nepoznata", "Nasip Nepoznati"} {
		mw := models.MaintainedWater{
			AreaID: 1, Program: models.ProgramA02, Name: ime, WatercourseCode: "kanal-probni",
		}
		if err := deps.Maintenance.UpsertWater(ctx, &mw); err != nil {
			t.Fatal(err)
		}
	}
	put := ugovorSLokacijama(t, "Bujica Nepoznata", "Nasip Nepoznati")
	rep, err := Run(ctx, Options{Path: put, Deps: deps})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Created != 0 || rep.DifferentLinks != 2 {
		t.Errorf("izvješće: %+v", rep)
	}
	if m := pronadjiIshod(t, rep, "Bujica Nepoznata"); m.ImportChoice != "nova voda" || m.Code != "kanal-probni" {
		t.Errorf("Bujica Nepoznata: %+v", m)
	}
	if m := pronadjiIshod(t, rep, "Nasip Nepoznati"); m.ImportChoice != "novi objekt (nasip)" || m.Code != "kanal-probni" {
		t.Errorf("Nasip Nepoznati: %+v", m)
	}
	vode, err := deps.Waters.ListWatercourses(ctx, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if brojVoda(vode, "Bujica Nepoznata") != 0 {
		t.Error("stvorena je nova voda iako lokacija već ima vezu")
	}

	// Greška čitanja postojećih lokacija prekida uvoz
	if _, err := baza.Exec(`DROP TABLE maintained_waters`); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, Options{Path: put, DryRun: true, Deps: deps}); err == nil {
		t.Error("očekivana greška kad se postojeće lokacije ne mogu pročitati")
	}
}
