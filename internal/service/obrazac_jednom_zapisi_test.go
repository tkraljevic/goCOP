package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Pokriva sve grane jednokratnog upisa zapisa COP-a i novog dnevnika:
// bez oznake, greška pripreme, poništen zapis (sa i bez razloga), uklonjen
// zapis, obrisan dnevnik, drukčiji podaci i greške čitanja baze.
func TestObrazacJednomDnevnikIZapisCOP(t *testing.T) {
	ctx := t.Context()
	baza, err := db.BazaIzPredloska(t.TempDir() + "/dnevnik.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	jRepo := repository.NewJournalRepository(baza, rec)
	js := NewJournalService(jRepo, repository.NewStationRepository(baza, rec), repository.NewReadingRepository(baza, rec))

	sektor, podrucje := "P", 1
	ivo := &models.User{ID: uuid.New(), Username: "iivic", FullName: "Ivo Ivić", IsActive: true,
		Duties: []models.Duty{{Role: models.RoleCopDeputy, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}}}
	ana := &models.User{ID: uuid.New(), Username: "aanic", FullName: "Ana Anić", IsActive: true,
		Duties: []models.Duty{{Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &podrucje, IsActive: true}}}
	ivoPerms, anaPerms := models.NewUserPermissions(*ivo), models.NewUserPermissions(*ana)
	area := models.Area{ID: 1, SectorID: "P", Name: "Mali sliv Primjerica"}

	pocetak := time.Now().In(models.Zagreb).AddDate(0, 0, -2)
	cop := &models.Journal{CentarSektor: "P", Title: "COP Primjerica", StartedAt: &pocetak}
	if err := js.SpremiCOPDnevnik(ctx, ivo, ivoPerms, cop); err != nil {
		t.Fatal(err)
	}
	opseg := models.OpsegDnevnika(*cop, nil, []models.Area{area})
	dan := time.Now().In(models.Zagreb)
	sat := time.Date(dan.Year(), dan.Month(), dan.Day(), 9, 15, 0, 0, models.Zagreb)

	// Zapis COP-a: bez oznake, greška pripreme, s oznakom dvaput, drugi tekst, poništen sa i bez razloga, uklonjen
	if vec, err := js.DodajZapisCOPJednom(ctx, ivo, ivoPerms, opseg, cop, &models.JournalEntry{Kind: models.EntryKindReport, Text: "bez oznake", Date: dan}, ""); err != nil || vec {
		t.Fatalf("bez oznake: vec=%v err=%v", vec, err)
	}
	if vec, err := js.DodajZapisCOPJednom(ctx, ivo, ivoPerms, opseg, cop, &models.JournalEntry{Kind: models.EntryKindReport, Text: "", Date: dan}, uuid.NewString()); err == nil || vec {
		t.Fatalf("prazan tekst: vec=%v err=%v", vec, err)
	}
	ozn1 := uuid.NewString()
	e1 := &models.JournalEntry{Kind: models.EntryKindReport, Text: "dojava", Date: dan, HappenedAt: &sat}
	if vec, err := js.DodajZapisCOPJednom(ctx, ivo, ivoPerms, opseg, cop, e1, ozn1); err != nil || vec || e1.Number != 2 {
		t.Fatalf("prvi s oznakom: num=%d vec=%v err=%v", e1.Number, vec, err)
	}
	e1Opet := &models.JournalEntry{Kind: models.EntryKindReport, Text: "dojava", Date: dan, HappenedAt: &sat}
	if vec, err := js.DodajZapisCOPJednom(ctx, ivo, ivoPerms, opseg, cop, e1Opet, ozn1); err != nil || !vec || e1Opet.Number != 2 {
		t.Fatalf("drugi s oznakom: num=%d vec=%v err=%v", e1Opet.Number, vec, err)
	}
	if vec, err := js.DodajZapisCOPJednom(ctx, ivo, ivoPerms, opseg, cop, &models.JournalEntry{Kind: models.EntryKindReport, Text: "druga", Date: dan}, ozn1); vec || !errors.Is(err, ErrObrazacVecUpisan) {
		t.Fatalf("drugi tekst: vec=%v err=%v", vec, err)
	}
	// Poništen zapis s razlogom i bez razloga
	if err := js.VoidEntry(ctx, ivo, ivoPerms, opseg, cop, e1.ID, "krivo"); err != nil {
		t.Fatal(err)
	}
	if vec, err := js.DodajZapisCOPJednom(ctx, ivo, ivoPerms, opseg, cop, &models.JournalEntry{Kind: models.EntryKindReport, Text: "dojava", Date: dan, HappenedAt: &sat}, ozn1); vec || !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), "(krivo)") {
		t.Fatalf("poništen s razlogom: vec=%v err=%v", vec, err)
	}
	if msg := porukaPonistenogZapisaCOP(models.JournalEntry{Number: 5}); !strings.Contains(msg, "br. 5") || strings.Contains(msg, "(") {
		t.Errorf("poništen bez razloga: %q", msg)
	}
	// Uklonjen (arhiviran) zapis
	if _, err := baza.Exec(`DELETE FROM journal_entries WHERE id = ?`, e1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Archive(ctx, baza, repository.EntityJournalEntries, e1.ID, e1); err != nil {
		t.Fatal(err)
	}
	if vec, err := js.DodajZapisCOPJednom(ctx, ivo, ivoPerms, opseg, cop, &models.JournalEntry{Kind: models.EntryKindReport, Text: "dojava", Date: dan, HappenedAt: &sat}, ozn1); vec || !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), "uklonjen") {
		t.Fatalf("uklonjen zapis: vec=%v err=%v", vec, err)
	}

	// Novi dnevnik: bez oznake, greška pripreme, s oznakom dvaput, drugi naziv, obrisan dnevnik
	lat, lon := 45.55, 18.69
	kraj := dan.AddDate(0, 0, 10)
	if vec, err := js.SaveJournalJednom(ctx, ana, anaPerms, area, &models.Journal{Kind: models.JournalKindMaintenanceA02, Title: "bez oznake", Year: 2026}, ""); err != nil || vec {
		t.Fatalf("dnevnik bez oznake: vec=%v err=%v", vec, err)
	}
	if vec, err := js.SaveJournalJednom(ctx, ana, anaPerms, area, &models.Journal{Kind: "NEPOZNATA", Year: 2026}, uuid.NewString()); err == nil || vec {
		t.Fatalf("nepoznata vrsta: vec=%v err=%v", vec, err)
	}
	oznD := uuid.NewString()
	noviD := func(title string) *models.Journal {
		return &models.Journal{Kind: models.JournalKindMaintenanceA02, Title: title, Year: 2026, StartedAt: &pocetak, EndedAt: &kraj, Latitude: &lat, Longitude: &lon}
	}
	d1 := noviD("Kanali")
	if vec, err := js.SaveJournalJednom(ctx, ana, anaPerms, area, d1, oznD); err != nil || vec {
		t.Fatalf("prvi dnevnik: vec=%v err=%v", vec, err)
	}
	d2 := noviD("Kanali")
	if vec, err := js.SaveJournalJednom(ctx, ana, anaPerms, area, d2, oznD); err != nil || !vec || d2.ID != d1.ID {
		t.Fatalf("drugi dnevnik: id=%s vec=%v err=%v", d2.ID, vec, err)
	}
	if vec, err := js.SaveJournalJednom(ctx, ana, anaPerms, area, noviD("Nasip"), oznD); vec || !errors.Is(err, ErrObrazacVecUpisan) {
		t.Fatalf("drugi naziv dnevnika: vec=%v err=%v", vec, err)
	}
	if _, err := js.ObrisiDnevnik(ctx, ivo, ivoPerms, models.OpsegPodrucja(area), d1); err != nil {
		t.Fatal(err)
	}
	if vec, err := js.SaveJournalJednom(ctx, ana, anaPerms, area, noviD("Kanali"), oznD); vec || !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), "obrisan") {
		t.Fatalf("obrisan dnevnik: vec=%v err=%v", vec, err)
	}
	if kljucDanaP(nil) != "" {
		t.Error("kljucDanaP(nil) mora biti prazan")
	}

	// Greške čitanja baze u vecUpisanZapisCOP i vecOtvorenDnevnik vraćaju se izravno
	if _, err := baza.Exec(`ALTER TABLE journal_entries RENAME TO je_nema; ALTER TABLE journals RENAME TO j_nema`); err != nil {
		t.Fatal(err)
	}
	if vec, err := js.vecUpisanZapisCOP(ctx, &models.JournalEntry{ID: uuid.NewString()}); vec || err == nil || errors.Is(err, ErrObrazacVecUpisan) {
		t.Errorf("vecUpisanZapisCOP bez tablice: vec=%v err=%v", vec, err)
	}
	if vec, err := js.vecOtvorenDnevnik(ctx, &models.Journal{ID: uuid.NewString()}); vec || err == nil || errors.Is(err, ErrObrazacVecUpisan) {
		t.Errorf("vecOtvorenDnevnik bez tablice: vec=%v err=%v", vec, err)
	}
}

// Pokriva sve grane SastaviNacrtJednom i provjera postojećeg akta (nacrt,
// obrisan nacrt, ovjeren akt, prekid nakon ovjere, poništen akt, kvar baze).
func TestObrazacJednomAkt(t *testing.T) {
	ctx := t.Context()
	baza, err := db.BazaIzPredloska(t.TempDir() + "/akt.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	users := NewUserService(userRepo, nil, nil)
	stationRepo := repository.NewStationRepository(baza, rec)
	sectionRepo := repository.NewSectionRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	aktRepo := repository.NewAktiRepository(baza, rec)
	as := NewAktService(aktRepo, stationRepo, sectionRepo, repository.NewTerritoryRepository(baza, rec), readingRepo, users,
		NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo), "test")

	letva := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo", Watercourse: "Primjerica"}
	if err := stationRepo.CreateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'P.1.1', ?, ?)`, uuid.NewString(), letva.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	sektor, podrucje := "P", 1
	ana := &models.User{ID: uuid.New(), Username: "aanic", FullName: "Ana Anić", IsActive: true}
	d := models.Duty{Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &podrucje, IsActive: true, IsPrimary: true}
	if err := userRepo.CreateUser(ana, &d); err != nil {
		t.Fatal(err)
	}
	ana.Duties = []models.Duty{d}
	anaPerms := models.NewUserPermissions(*ana)
	sada := time.Now().Truncate(time.Minute)
	zahtjev := func() ZahtjevAkta {
		return ZahtjevAkta{
			StationID: letva.ID.String(), Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
			Podrucje: 1, Dionice: []string{"P.1.1"}, Vrijedi: sada, Prognoza: "porast", Napomena: "n1",
		}
	}

	// Bez oznake (ispravno i neispravno)
	if a, vec, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zahtjev(), ""); err != nil || vec || a == nil {
		t.Fatalf("bez oznake: a=%v vec=%v err=%v", a, vec, err)
	}
	if _, vec, err := as.SastaviNacrtJednom(ctx, nil, nil, zahtjev(), ""); err == nil || vec {
		t.Fatalf("bez prijave: vec=%v err=%v", vec, err)
	}
	// Neispravno s oznakom i nil perms
	if _, vec, err := as.SastaviNacrtJednom(ctx, nil, ana, zahtjev(), uuid.NewString()); err == nil || vec {
		t.Fatalf("nil perms s oznakom: vec=%v err=%v", vec, err)
	}
	// provjeriNoviNacrt odbija vrijeme predaleko unaprijed
	zBuduce := zahtjev()
	zBuduce.Vrijedi = sada.AddDate(0, 0, 10)
	if _, vec, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zBuduce, uuid.NewString()); err == nil || vec {
		t.Fatalf("predaleko unaprijed: vec=%v err=%v", vec, err)
	}

	// S oznakom: jednom, dvaput, drugi sadržaj, ovjera, storno
	ozn := uuid.NewString()
	a1, vec, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zahtjev(), ozn)
	if err != nil || vec {
		t.Fatalf("prvi s oznakom: vec=%v err=%v", vec, err)
	}
	a2, vec, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zahtjev(), ozn)
	if err != nil || !vec || a2.ID != a1.ID {
		t.Fatalf("drugi s oznakom: vec=%v err=%v", vec, err)
	}
	zDrugi := zahtjev()
	zDrugi.Napomena = "n2"
	if _, vec, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zDrugi, ozn); vec || !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), "nacrt akta za Primjerovo") {
		t.Fatalf("drugi sadržaj nacrta: vec=%v err=%v", vec, err)
	}

	// Ovjera akta + provjera kad provjeriNoviNacrt odbije (npr. istekla granica) + prekid bez prekida_akt_id
	pregled := as.PregledPrimatelja(ctx, a1)
	if _, _, err := as.Ovjeri(ctx, anaPerms, ana, a1.ID, PotvrdaOvjere{Otisak: pregled.Otisak, Primatelji: true, Vrijedi: true}); err != nil {
		t.Fatal(err)
	}
	zPrek := zahtjev()
	zPrek.Radnja, zPrek.Vrijedi = models.AktPrekid, sada.Add(5*time.Minute)
	oznP := uuid.NewString()
	p1, _, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zPrek, oznP)
	if err != nil {
		t.Fatal(err)
	}
	prP := as.PregledPrimatelja(ctx, p1)
	if _, _, err := as.Ovjeri(ctx, anaPerms, ana, p1.ID, PotvrdaOvjere{Otisak: prP.Otisak, Primatelji: true, Vrijedi: true}); err != nil {
		t.Fatal(err)
	}
	// Prekid bez odabranog prekida_akt_id nakon ovjere: Pripremi prolazi, ali PrekidaAktID bi bio prazan -> istiAktZahtjev ga prepozna!
	if pOpet, vec, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zPrek, oznP); err != nil || !vec || pOpet.ID != p1.ID {
		t.Fatalf("ovjereni prekid bez prekida_akt_id: vec=%v err=%v", vec, err)
	}
	// Prekid s odabranim prekida_akt_id nakon ovjere: Pripremi odbije, a vecOvjerenKodGreske nađe ovjereni akt!
	zPrekS := zPrek
	zPrekS.PrekidaAktID = a1.ID
	if pOpet, vec, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zPrekS, oznP); err != nil || !vec || pOpet.ID != p1.ID {
		t.Fatalf("ovjereni prekid uz grešku pripreme: vec=%v err=%v", vec, err)
	}
	// Drugi sadržaj nakon ovjere (opisPostojecegAkta za ovjeren akt)
	zOvjDrugi := zahtjev()
	zOvjDrugi.Napomena = "poslije ovjere"
	if _, vec, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zOvjDrugi, ozn); vec || !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), "ovjeren") {
		t.Fatalf("drugi sadržaj ovjerenog: vec=%v err=%v", vec, err)
	}
	// Poništen (storniran) akt
	if _, _, err := as.Storniraj(ctx, anaPerms, ana, p1.ID, "krivi datum"); err != nil {
		t.Fatal(err)
	}
	if _, vec, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zPrek, oznP); vec || !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), "poništen") {
		t.Fatalf("poništen akt: vec=%v err=%v", vec, err)
	}
	// Obrisan nacrt (upisan == nil u vecSastavljenAkt)
	oznObr := uuid.NewString()
	aObr, _, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zahtjev(), oznObr)
	if err != nil {
		t.Fatal(err)
	}
	if err := as.Obrisi(ctx, anaPerms, ana, aObr.ID); err != nil {
		t.Fatal(err)
	}
	if _, vec, err := as.SastaviNacrtJednom(ctx, anaPerms, ana, zahtjev(), oznObr); vec || !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), "obrisan") {
		t.Fatalf("obrisan nacrt: vec=%v err=%v", vec, err)
	}

	// Jedinične provjere za istiZahtjevAkta (svaki uvjet za nejednakost i prazne dionice)
	if !isteDioniceZahtjeva(models.Akt{}, nil) {
		t.Fatal("prazne dionice moraju proći")
	}
	cm := 300
	bazni := models.Akt{
		StationID: "s1", Radnja: models.AktUspostava, Stupanj: models.PhasePrep, AreaID: 1,
		Vrijedi: sada, Prognoza: "p", Napomena: "n", PrekidaAktID: "u1", Led: false,
		Dionice: []models.AktDionica{{Code: "P.1.1"}}, VodostajCm: &cm, VodostajKad: sada, Tendencija: models.TendencijaPorast,
	}
	bazniZ := ZahtjevAkta{
		StationID: "s1", Radnja: models.AktUspostava, Stupanj: models.PhasePrep, Podrucje: 1,
		Vrijedi: sada, Prognoza: "p", Napomena: "n", PrekidaAktID: "u1", Led: false,
		Dionice: []string{"P.1.1"}, RucniCm: &cm, RucnoKad: sada, Tendencija: models.TendencijaPorast,
	}
	if !istiZahtjevAkta(bazni, bazniZ) {
		t.Fatal("isti zahtjev mora biti jednak")
	}
	cm2 := 310
	for ime, izm := range map[string]func(*ZahtjevAkta){
		"station":    func(z *ZahtjevAkta) { z.StationID = "s2" },
		"podrucje":   func(z *ZahtjevAkta) { z.Podrucje = 2 },
		"vrijedi":    func(z *ZahtjevAkta) { z.Vrijedi = sada.Add(time.Hour) },
		"prognoza":   func(z *ZahtjevAkta) { z.Prognoza = "drugo" },
		"prekida":    func(z *ZahtjevAkta) { z.PrekidaAktID = "u2" },
		"led":        func(z *ZahtjevAkta) { z.Led = true },
		"dionice":    func(z *ZahtjevAkta) { z.Dionice = []string{"P.1.2"} },
		"rucni_cm":   func(z *ZahtjevAkta) { z.RucniCm = &cm2 },
		"tendencija": func(z *ZahtjevAkta) { z.Tendencija = models.TendencijaOpadanje },
	} {
		z := bazniZ
		izm(&z)
		if istiZahtjevAkta(bazni, z) {
			t.Errorf("promjena %s mora dati false", ime)
		}
	}

	// Greška čitanja baze u vecSastavljenAkt
	if _, err := baza.Exec(`ALTER TABLE akti RENAME TO akti_nema`); err != nil {
		t.Fatal(err)
	}
	if _, vec, err := as.vecSastavljenAkt(ctx, uuid.NewString(), a1, zahtjev()); vec || err == nil || errors.Is(err, ErrObrazacVecUpisan) {
		t.Errorf("vecSastavljenAkt bez tablice: vec=%v err=%v", vec, err)
	}
}
