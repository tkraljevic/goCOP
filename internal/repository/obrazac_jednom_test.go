package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Upis iz obrasca koji baza ne može provjeriti ili odbije vraća grešku i ne
// upiše ništa; ne smije se javiti kao već upisan
func TestUpisIzObrascaKadBazaOdbije(t *testing.T) {
	zatvorena, prekini := context.WithCancel(context.Background())
	prekini()
	for _, s := range []struct {
		naziv, kvar string
		ctx         context.Context
	}{
		{"zahtjev je prekinut", "", zatvorena},
		{"nema tablice", `ALTER TABLE mts_promet RENAME TO a; ALTER TABLE readings RENAME TO b`, t.Context()},
		{"nema knjige", `ALTER TABLE record_versions RENAME TO c`, t.Context()},
		{"upis odbijen", `CREATE TRIGGER ne1 BEFORE INSERT ON mts_promet BEGIN SELECT RAISE(ABORT, 'ne'); END;
			CREATE TRIGGER ne2 BEFORE INSERT ON readings BEGIN SELECT RAISE(ABORT, 'ne'); END`, t.Context()},
	} {
		t.Run(s.naziv, func(t *testing.T) {
			o := novaOkolinaOcitanja(t)
			if _, err := o.baza.Exec(s.kvar); err != nil {
				t.Fatal(err)
			}
			veza := uuid.NewString()
			redci := []models.Promet{{VrstaID: "lopata", Vrsta: models.PrometPrimka, Sektor: "P", SkladisteID: "primjerovo", Kolicina: 3, VezaID: veza}}
			if err := NewMtsRepository(o.baza, o.rec).SavePrometJednom(s.ctx, veza, redci); err == nil || errors.Is(err, ErrObrazacUpisan) {
				t.Errorf("promet: %v", err)
			}
			rd := &models.Reading{ID: uuid.New(), StationID: letvaPrimjerovo, MeasuredAt: u2026(3, 1, 7, 0), LevelCm: cmVodostaja(12), Source: models.ReadingSourceManual}
			if err := o.repo.CreateJednom(s.ctx, rd); err == nil || errors.Is(err, ErrObrazacUpisan) {
				t.Errorf("očitanje: %v", err)
			}
		})
	}
}

// Isto slanje iz obrasca upiše se jednom, i kad je prvo u međuvremenu
// obrisano: obrisani zapis se ne vraća, nego nastane nov, i on samo jednom
func TestOcitanjeIzObrascaPoslijeBrisanja(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaOcitanja(t)
	izObrasca := models.ZapisIzObrasca("ocitanje", "osoba", "obrazac")
	posalji := func(zeli error) uuid.UUID {
		t.Helper()
		rd := &models.Reading{ID: izObrasca, StationID: letvaPrimjerovo, MeasuredAt: u2026(3, 1, 7, 0), LevelCm: cmVodostaja(12), Source: models.ReadingSourceManual}
		if err := o.repo.CreateJednom(ctx, rd); !errors.Is(err, zeli) {
			t.Fatalf("upis: %v, želim %v", err, zeli)
		}
		if upisano, err := o.repo.Get(ctx, rd.ID); err != nil || upisano == nil {
			t.Fatalf("pod vraćenom oznakom %s nema očitanja: %v", rd.ID, err)
		}
		return rd.ID
	}
	bila := map[uuid.UUID]bool{}
	for i := range 3 {
		id := posalji(nil)
		if bila[id] || i == 0 && id != izObrasca {
			t.Errorf("upis %d ima oznaku %s", i+1, id)
		}
		bila[id] = true
		if opet := posalji(ErrObrazacUpisan); opet != id {
			t.Errorf("ponovno slanje vodi na %s, a upisano je %s", opet, id)
		}
		if err := o.repo.Delete(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
}

// Potez iz istog obrasca u knjigu prometa ide jednom, sa svim svojim retcima
func TestPrometIzObrascaSamoJednom(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaOcitanja(t)
	repo, veza := NewMtsRepository(o.baza, o.rec), uuid.NewString()
	redak := func(kolicina float64) models.Promet {
		return models.Promet{ID: uuid.NewString(), VrstaID: "lopata", Vrsta: models.PrometPrimka, Sektor: "P", SkladisteID: "primjerovo", Kolicina: kolicina, VezaID: veza, Datum: u2026(3, 1, 7, 0)}
	}
	if err := repo.SavePrometJednom(ctx, veza, []models.Promet{redak(3), redak(4)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SavePrometJednom(ctx, veza, []models.Promet{redak(3), redak(4)}); !errors.Is(err, ErrObrazacUpisan) {
		t.Errorf("drugi upis istog poteza: %v", err)
	}
	if redci, err := repo.ListPromet(ctx, FiltarPrometa{VezaID: veza}); err != nil || len(redci) != 2 {
		t.Errorf("redaka u knjizi: %d %v", len(redci), err)
	}
}

// Nacrt prijave zadrži oznaku iz obrasca dok ga se ne obriše, a poslije svakog
// brisanja dobije sljedeću, uvijek istu
func TestOznakaPrijaveIzObrasca(t *testing.T) {
	baza, repo := bazaPrenesenih(t)
	ctx, dan := t.Context(), time.Date(2026, 4, 2, 10, 0, 0, 0, models.Zagreb)
	oznaka := func() string {
		t.Helper()
		id, err := repo.OznakaIzObrasca(ctx, "nacrt-iz-obrasca")
		nuzno(t, err)
		if opet, err := repo.OznakaIzObrasca(ctx, "nacrt-iz-obrasca"); err != nil || opet != id {
			t.Errorf("druga oznaka za isti obrazac: %s i %s, %v", id, opet, err)
		}
		return id
	}
	bila := map[string]bool{}
	for i := range 3 {
		id := oznaka()
		if bila[id] || i == 0 && id != "nacrt-iz-obrasca" {
			t.Errorf("poslije %d. brisanja oznaka je %s", i, id)
		}
		bila[id] = true
		p := objavljenaPrijava(id, 0, dan)
		p.Status, p.ObjavljenoAt = models.PrijavaNacrt, nil
		nuzno(t, repo.Save(ctx, p))
		if sad := oznaka(); sad != id {
			t.Errorf("spremljen nacrt promijenio je oznaku: %s, bila je %s", sad, id)
		}
		nuzno(t, repo.Delete(ctx, id))
	}
	if _, err := baza.Exec(`ALTER TABLE record_versions RENAME TO c`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.OznakaIzObrasca(ctx, "nacrt-iz-obrasca"); err == nil {
		t.Error("bez knjige se ne zna je li nacrt obrisan, a greške nema")
	}
}

// Zadatak iz obrasca upiše se jednom; kad je u međuvremenu obrisan (arhiviran
// u knjizi), ponovno slanje ne vraća staru oznaku nego dobije sljedeću stalnu.
func TestZadatakIzObrascaPoslijeBrisanja(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaOcitanja(t)
	repo := NewVodocuvarRepository(o.baza, o.rec)
	izObrasca := models.ZapisIzObrasca("zadatak", "osoba", "obrazac").String()
	posalji := func(zeli error) string {
		t.Helper()
		z := &models.Zadatak{ID: izObrasca, UserID: "vodocuvar-1", Sektor: "P", AreaID: 1, Tekst: "obići nasip", Status: models.ZadatakOtvoren}
		if err := repo.SaveZadatakJednom(ctx, z); !errors.Is(err, zeli) {
			t.Fatalf("upis: %v, želim %v", err, zeli)
		}
		if upisan, err := repo.GetZadatak(ctx, z.ID); err != nil || upisan == nil {
			t.Fatalf("pod oznakom %s nema zadatka: %v", z.ID, err)
		}
		return z.ID
	}
	bila := map[string]bool{}
	for i := range 3 {
		id := posalji(nil)
		if bila[id] || i == 0 && id != izObrasca {
			t.Errorf("upis %d ima oznaku %s", i+1, id)
		}
		bila[id] = true
		if opet := posalji(ErrObrazacUpisan); opet != id {
			t.Errorf("ponovno slanje vodi na %s, a upisano je %s", opet, id)
		}
		if _, err := o.baza.Exec(`DELETE FROM vodocuvarski_zadaci WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := o.rec.Archive(ctx, o.baza, EntityZadaci, id, &models.Zadatak{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	// Prekinut kontekst i oštećena tablica vraćaju grešku, a ne ErrObrazacUpisan
	zatvoren, prekini := context.WithCancel(context.Background())
	prekini()
	if err := repo.SaveZadatakJednom(zatvoren, &models.Zadatak{ID: izObrasca}); err == nil || errors.Is(err, ErrObrazacUpisan) {
		t.Errorf("prekinut kontekst: %v", err)
	}
	if _, err := o.baza.Exec(`CREATE TRIGGER odbij_z BEFORE INSERT ON vodocuvarski_zadaci BEGIN SELECT RAISE(ABORT, 'ne'); END`); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveZadatakJednom(ctx, &models.Zadatak{ID: uuid.NewString(), UserID: "vodocuvar-1", Sektor: "P", AreaID: 1, Tekst: "obići"}); err == nil || errors.Is(err, ErrObrazacUpisan) {
		t.Errorf("odbijen upis: %v", err)
	}
	if _, err := o.baza.Exec(`ALTER TABLE record_versions RENAME TO rv_x`); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveZadatakJednom(ctx, &models.Zadatak{ID: izObrasca}); err == nil || errors.Is(err, ErrObrazacUpisan) {
		t.Errorf("nema knjige: %v", err)
	}
}

// Bilješka iz obrasca na dnevni list upiše se jednom; spajanje verzija s dva
// čvora prepoznaje istu oznaku i s različitim vremenom upisa.
func TestUpisNaListIzObrascaJednom(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaOcitanja(t)
	repo := NewVodocuvarRepository(o.baza, o.rec)
	dan := time.Date(2026, 10, 9, 0, 0, 0, 0, models.Zagreb)
	noviList := func() *models.VodocuvarskiList {
		return &models.VodocuvarskiList{UserID: "vodocuvar-1", Ime: "Pero Perić", Sektor: "P", AreaID: 1, Datum: dan, Broj: 1}
	}
	oznaka := models.ZapisIzObrasca("upis", "ruk-1", "obrazac-1").String()
	upis1 := models.UpisRukovoditelja{UserID: "ruk-1", Ime: "Ana Anić", Kad: u2026(10, 9, 8, 0), Tekst: "obići nasip", Oznaka: oznaka}
	l1 := noviList()
	if err := repo.SaveUpisJednom(ctx, l1, upis1); err != nil {
		t.Fatalf("prvi upis: %v", err)
	}
	l2 := noviList()
	if err := repo.SaveUpisJednom(ctx, l2, upis1); !errors.Is(err, ErrObrazacUpisan) {
		t.Errorf("drugi upis iste oznake: %v", err)
	}
	// Spajanje verzija s dva čvora: različito vrijeme, ista oznaka -> jedan upis
	upis2 := upis1
	upis2.Kad = u2026(10, 9, 8, 5)
	if spojeni := spojiUpise([]models.UpisRukovoditelja{upis1}, []models.UpisRukovoditelja{upis2}); len(spojeni) != 1 {
		t.Errorf("spajanje s istom oznakom: %+v", spojeni)
	}
	// Starija verzija programa list spremi bez oznake: i to je isti upis, a
	// drugi upis u istom trenutku nije
	bezOznake, drugo := upis1, upis1
	bezOznake.Oznaka, drugo.Oznaka, drugo.Tekst = "", "", "obići ustavu"
	jedan := []models.UpisRukovoditelja{upis1}
	for ime, spojeni := range map[string][]models.UpisRukovoditelja{
		"bez oznake poslije":    spojiUpise(jedan, []models.UpisRukovoditelja{bezOznake}),
		"bez oznake prije":      spojiUpise([]models.UpisRukovoditelja{bezOznake}, jedan),
		"bez oznake pa kasnije": spojiUpise([]models.UpisRukovoditelja{bezOznake}, []models.UpisRukovoditelja{upis1, upis2}),
	} {
		if len(spojeni) != 1 {
			t.Errorf("%s: %+v", ime, spojeni)
		}
	}
	if spojeni := spojiUpise(jedan, []models.UpisRukovoditelja{bezOznake, drugo}); len(spojeni) != 2 {
		t.Errorf("drugi upis se izgubio: %+v", spojeni)
	}
	// Predani list također prima upis jednom
	sad := u2026(10, 9, 15, 0)
	l1.PredanoAt = &sad
	if err := repo.Save(ctx, l1); err != nil {
		t.Fatal(err)
	}
	druga := models.UpisRukovoditelja{UserID: "ruk-1", Ime: "Ana Anić", Kad: u2026(10, 9, 16, 0), Tekst: "na predani", Oznaka: models.ZapisIzObrasca("upis", "ruk-1", "obrazac-2").String()}
	if err := repo.SaveUpisJednom(ctx, l1, druga); err != nil {
		t.Fatalf("upis na predani list: %v", err)
	}
	if err := repo.SaveUpisJednom(ctx, l1, druga); !errors.Is(err, ErrObrazacUpisan) {
		t.Errorf("drugi upis na predani list: %v", err)
	}
	// Prekinut kontekst i greška baze
	zatvoren, prekini := context.WithCancel(context.Background())
	prekini()
	if err := repo.SaveUpisJednom(zatvoren, noviList(), upis1); err == nil || errors.Is(err, ErrObrazacUpisan) {
		t.Errorf("prekinut kontekst: %v", err)
	}
	if _, err := o.baza.Exec(`ALTER TABLE vodocuvarski_listovi RENAME TO vl_x`); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveUpisJednom(ctx, noviList(), upis1); err == nil || errors.Is(err, ErrObrazacUpisan) {
		t.Errorf("nema tablice: %v", err)
	}
}
