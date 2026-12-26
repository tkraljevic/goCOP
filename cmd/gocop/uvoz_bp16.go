// Uvoz iz BP16 (ranije evidencije VGI Baranja u Directusu) je privremen. Još
// treba, ali se ne pojednostavljuje: drži se na jednom mjestu i briše kad BP16
// prestane (Odluke (13. 10. 2026.)).
//
// Kad BP16 prestane, briše se:
//   - ova datoteka, njezini testovi i paket internal/importer/bp16;
//   - u main.go polje zastaviceBP16 u zastavice, poziv dodajZastaviceBP16 u
//     procitajZastavice te uvjet s uveziBP16 u run, koji umjesto
//     provjeriPokretanjeIliUvoz opet zove provjeriPokretanje;
//   - web.PDFPrijaveRekonstrukcija (internal/web/prijava_pdf.go), jer ga zove
//     samo uvoz prijava;
//   - internal/repository/reading_uvoz_preko_objekta.go i njegov test;
//   - iznimke za BP16 u quality/config.json.
//
// Premještaji iz main.go za BP16 u quality/config.json ne čekaju kraj BP16:
// uklanjaju se pri prvom ponovnom snimanju baselinea (make quality-baseline),
// jer u novom baselineu tih funkcija u main.go više nema i provjera bi pala.
//
// Ostaje, jer zapisi preneseni iz BP16 ostaju u bazi i u razmjeni:
//   - internal/models/reading.go: podrijetlo ReadingOriginBP16
//     ("DIRECTUS_BP16") i natpis „evidencija VGI Baranja” u OriginLabel;
//   - internal/models/structure.go: isti natpis za objekte s podrijetlom
//     DIRECTUS_BP16, a šifre bp16-… ostaju šifre objekata u registru;
//   - internal/models/vodocuvar.go: NapomenaPrenesenogLista, koja stoji na
//     PDF-u svakog prenesenog dnevnog lista;
//   - internal/web/prijava_pdf.go i internal/web/vodocuvar_pdf.go: sivi blok
//     „PRENESENO IZ RANIJE EVIDENCIJE” na PDF-u prenesene prijave i lista;
//   - internal/db/structures_seed.go: prvo punjenje registra objekata iz
//     objekti_bp16.json. To je registar, ne uvoz, i provjera registara ga traži.
//
// Ostala mjesta koja spominju BP16 (prikaz, ovlasti i razmjena prenesenih
// listova i prijava) rade sa starim zapisima i također ostaju.

package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gocop/internal/config"
	"gocop/internal/importer/bp16"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/weather"
	"gocop/internal/web"
)

// zastaviceBP16 su zastavice uvoza iz BP16; zastavice ih nosi ugrađene, pa se
// čitaju kao i ostale (z.importBP16)
type zastaviceBP16 struct {
	bp16Objekti        bool
	importBP16         bool
	importBP16Journals bool
	importBP16Obilasci bool
	importBP16Prijave  bool
	bp16Dir            string
	directusEnv        string
	bezFotografija     bool
	bezVremena         bool
	bezLetve           bool
}

// dodajZastaviceBP16 upiše zastavice uvoza iz BP16 u fs; -upisi je zajednička
// sa svim uvozima i ostaje u procitajZastavice
func (z *zastaviceBP16) dodajZastaviceBP16(fs *flag.FlagSet) {
	fs.BoolVar(&z.bp16Objekti, "bp16-objekti", false, "Uvoz BP16: stvori crpne stanice i ustave koje registar nema i veži ih na letve istog imena")
	fs.BoolVar(&z.importBP16, "import-bp16", false, "Uvezi očitanja vodostaja iz Directus evidencije VGI Baranja i završi")
	fs.BoolVar(&z.importBP16Journals, "import-bp16-dnevnici", false, "Uvezi evidencije radova A.02 i A.03 iz Directusa kao rekonstruirane dnevnike (bez -upisi samo izvješće)")
	fs.BoolVar(&z.importBP16Obilasci, "import-bp16-obilasci", false, "Uvezi obilaske terena iz Directusa kao zadatke vodočuvara i rekonstruirane dnevne listove (bez -upisi samo izvješće)")
	fs.BoolVar(&z.importBP16Prijave, "import-bp16-prijave", false, "Uvezi obavijesti s terena (izvješća, prijave, obavijesti, zahtjevi vodočuvara) iz Directusa kao rekonstruirane prijave s terena (bez -upisi samo izvješće)")
	fs.StringVar(&z.bp16Dir, "bp16-dir", "", "Uvoz iz mape s ranije skinutim zbirkama (<zbirka>.json) i fotografijama (assets/<oznaka>) umjesto iz Directusa")
	fs.BoolVar(&z.bezFotografija, "bp16-bez-fotografija", false, "Uvoz BP16 iz mape: upiši obilaske i prijave i kad neke fotografije nedostaju")
	fs.BoolVar(&z.bezVremena, "bp16-bez-vremena", false, "Uvoz BP16: uvezi obilaske i dnevnike i kad zbirke vrijeme_za_list nema")
	fs.BoolVar(&z.bezLetve, "bp16-bez-letve", false, "Uvoz BP16: upiši očitanja i kad neki objekt nema letvu; njegovi se vodostaji ne prenose")
	fs.StringVar(&z.directusEnv, "directus-env", "", "Datoteka s DIRECTUS_URL i DIRECTUS_TOKEN (zadano ~/.config/gocop/directus.env)")
}

// trazenUvozBP16 kaže je li zadan neki od uvoza iz BP16
func (z zastaviceBP16) trazenUvozBP16() bool {
	return z.importBP16 || z.importBP16Journals || z.importBP16Prijave || z.importBP16Obilasci
}

// zaprekaUvozuBP16 kaže zašto uvoz, i pregled bez -upisi, ne smije krenuti:
// baze nema, pa bi nastala nova i prazna, ili program radi, pa bi oba pisala u
// istu bazu i knjigu. Provjera ide prije nego što se baza otvori.
func zaprekaUvozuBP16(z zastavice, baza, addr string, razmjena int) error {
	if !z.trazenUvozBP16() {
		return nil
	}
	if s, err := os.Stat(baza); err != nil || s.IsDir() || s.Size() == 0 {
		return fmt.Errorf("baze %s nema, a uvoz ne stvara novu. Zadaj put do baze (-db) ili postavke instaliranog goCOP-a (-config)", baza)
	}
	if programRadi(addr, razmjena) {
		return fmt.Errorf("program na ovom računalu radi (%s). Zaustavi ga, pa pokreni naredbu ponovno", addr)
	}
	return nil
}

// provjeriPokretanjeIliUvoz je provjera prije otvaranja baze: uvozu iz BP16
// prvo zaprekaUvozuBP16, a svakom pokretanju provjeriPokretanje
func provjeriPokretanjeIliUvoz(z zastavice, cfg config.Config, cfgFrom string) error {
	if err := zaprekaUvozuBP16(z, cfg.DB, cfg.Addr, cfg.Sync.ExchangePort); err != nil {
		return fmt.Errorf("uvoz iz BP16 nije pokrenut: %w", err)
	}
	return provjeriPokretanje(cfg, cfgFrom, z.noviKljucCvora)
}

// ovisnostiUvozaBP16 su baza, knjiga, čvor i repozitoriji koje uvoz iz BP16
// (Directus evidencija VGI Baranja) čita i piše
type ovisnostiUvozaBP16 struct {
	baza         *sql.DB
	knjiga       *ledger.Recorder
	cvor         *peers.Node
	dnevnici     *repository.JournalRepository
	odrzavanje   *repository.MaintenanceRepository
	organizacija *repository.OrgRepository
	ocitanja     *repository.ReadingRepository
	postaje      *repository.StationRepository
	objekti      *repository.StructureRepository
	korisnici    *repository.UserRepository
	djelatnici   *service.UserService
	vode         *repository.WatercourseRepository
	karta        web.KartaPostavke // za PDF rekonstruiranih prijava
	arhiva       weather.Client    // vrijeme dana kojih u BP16 nema
	ispis        io.Writer         // izvješće uvoza
}

// uveziBP16 je zaseban način rada: uveze iz Directusa (ili ranije skinutih
// datoteka), ispiše izvješće i završi. Bez -upisi samo ispiše što bi uvezao.
// Ctrl+C ga prekine: ono što je dotad upisano ostaje, a ista naredba nastavi.
func uveziBP16(ctx context.Context, z zastavice, o ovisnostiUvozaBP16) int {
	src, err := izvorBP16(z)
	if err != nil {
		log.Printf("Uvoz iz BP16 nije pokrenut: %v", err)
		return 1
	}
	uvezi := uveziLetveBP16
	switch {
	case z.importBP16Prijave:
		uvezi = uveziPrijaveBP16
	case z.importBP16Obilasci:
		uvezi = uveziObilaskeBP16
	case z.importBP16Journals:
		uvezi = uveziDnevnikeBP16
	}
	izvjesce, err := uvezi(ctx, z, o, src)
	if ctx.Err() != nil {
		// i kad greške nema: čitanje koje je prekid presjekao moglo je
		// preskočiti zapis, pa brojevi ne vrijede
		log.Print(porukaPrekida(z.csvWrite))
		return 1
	}
	if err != nil {
		log.Printf("Uvoz iz BP16 nije dovršen: %v", err)
		if z.csvWrite && izvjesce != nil {
			log.Printf("Do greške: %s. Upisano ostaje. Kad ukloniš uzrok, ponovi istu naredbu.", izvjesce.Summary())
		}
		return 1
	}
	_, _ = io.WriteString(o.ispis, izvjesce.Ispis()) // ispis u terminal; greška ispisa nema kamo
	return 0
}

// porukaPrekida kaže što ostaje poslije Ctrl+C
func porukaPrekida(upis bool) string {
	if upis {
		return "Uvoz iz BP16 je prekinut. Upisano ostaje. Ista naredba uveze ostatak."
	}
	return "Pregled uvoza iz BP16 je prekinut. Ništa nije upisano."
}

// izvorBP16 je Directus (adresa i ključ iz directus.env) ili mapa s ranije
// skinutim datotekama (-bp16-dir)
func izvorBP16(z zastavice) (bp16.Source, error) {
	if z.bp16Dir != "" {
		return bp16.DirSource{Dir: z.bp16Dir}, nil
	}
	envPath := z.directusEnv
	if envPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		envPath = filepath.Join(home, ".config", "gocop", "directus.env")
	}
	return bp16.LoadEnv(envPath)
}

// datotekeBP16 je dohvat fotografija i skenova iz izvora. Za mapu daje i
// provjeru ima li fotografije, a Directus se ne provjerava unaprijed.
func datotekeBP16(src bp16.Source) (datoteka func(ctx context.Context, id, upit string) ([]byte, error), provjera func(id string) error) {
	if mapa, ok := src.(bp16.DirSource); ok {
		return mapa.Asset, mapa.ProvjeriFotografiju
	}
	directus, _ := src.(bp16.HTTPSource)
	return directus.Asset, nil
}

// uveziPrijaveBP16 rekonstruira prijave s terena iz stare evidencije
func uveziPrijaveBP16(ctx context.Context, z zastavice, o ovisnostiUvozaBP16, src bp16.Source) (bp16.Izvjesce, error) {
	database, recorder, node, orgRepo, userRepo, userService := o.baza, o.knjiga, o.cvor, o.organizacija, o.korisnici, o.djelatnici
	korisnici, err := racuniBP16(ctx, userRepo)
	if err != nil {
		return nil, err
	}
	datoteka, provjera := datotekeBP16(src)
	rep, err := bp16.RunPrijave(ctx, src, bp16.PrijaveDeps{
		Prijave: repository.NewPrijavaRepository(database, recorder), Knjiga: recorder, Korisnici: korisnici,
		Podrucja: map[string]int{"KARAŠICA SEKTOR": 16, "DRAVSKI SEKTOR": 34, "DUNAVSKI SEKTOR - SJEVER": 34, "DUNAVSKI SEKTOR - JUG": 34},
		Sektor:   "B", Cvor: node.ID, Datoteka: datoteka, ProvjeriFotografiju: provjera, BezFotografija: z.bezFotografija,
		DryRun: !z.csvWrite, Log: log.Printf,
		// uvezene prijave: PDF iz podataka nosi slike, pa se izvorne ne čuvaju;
		// skenovi potpisanih ispisa ostaju u staroj evidenciji
		SlikeOdmah: true,
		IzradiPDF: func(p *models.PrijavaSTerena, slike map[string][]byte) []byte {
			var sek *models.Sector
			if sektori, err := userService.ListSectors(); err == nil {
				for i := range sektori {
					if sektori[i].ID == p.Sektor {
						sek = &sektori[i]
					}
				}
			}
			area, err := orgRepo.GetArea(ctx, p.AreaID)
			if err != nil {
				log.Printf("prijava „%s”: PDF je bez naziva branjenog područja %d: %v", p.Naslov, p.AreaID, err)
			}
			return web.PDFPrijaveRekonstrukcija(ctx, p, slike, sek, area, o.karta)
		},
	})
	return rep, err
}

// uveziObilaskeBP16 uveze zadatke i rekonstruirane listove obilazaka
func uveziObilaskeBP16(ctx context.Context, z zastavice, o ovisnostiUvozaBP16, src bp16.Source) (bp16.Izvjesce, error) {
	database, recorder, node, orgRepo, userRepo := o.baza, o.knjiga, o.cvor, o.organizacija, o.korisnici
	korisnici, err := racuniBP16(ctx, userRepo)
	if err != nil {
		return nil, err
	}
	datoteka, provjera := datotekeBP16(src)
	podrucje, err := orgRepo.GetArea(ctx, 16)
	if err != nil {
		return nil, fmt.Errorf("čitanje branjenog područja 16: %w", err)
	}
	rep, err := bp16.RunObilasci(ctx, src, bp16.ObilasciDeps{
		Vodocuvar: repository.NewVodocuvarRepository(database, recorder), Knjiga: recorder,
		Korisnici: korisnici, Sektor: "B", Cvor: node.ID, Datoteka: datoteka, ProvjeriFotografiju: provjera,
		BezFotografija: z.bezFotografija, BezVremena: z.bezVremena,
		SamoArhivirane: true, Meteo: meteoObilazaka(podrucje, o.arhiva), DryRun: !z.csvWrite, Log: log.Printf,
	})
	return rep, err
}

// racuniBP16 su računi u goCOP-u po punom imenu, s područjem iz zaduženja.
// Ime koje nosi više računa označi se, pa uvoz te zapise preskoči.
func racuniBP16(ctx context.Context, userRepo *repository.UserRepository) (map[string]bp16.KorisnikUvoza, error) {
	svi, err := userRepo.ListUsers("", 0, "", "", "")
	if err != nil {
		return nil, fmt.Errorf("čitanje računa: %w", err)
	}
	racuni := map[string]bp16.KorisnikUvoza{}
	for _, u := range svi {
		_, dvojnik := racuni[u.FullName]
		racuni[u.FullName] = bp16.KorisnikUvoza{ID: u.ID.String(), Ime: u.FullName, Sektor: "B", AreaID: podrucjeBP16(ctx, userRepo, u), Dvojnik: dvojnik}
	}
	return racuni, nil
}

// podrucjeBP16 je područje osobe: iz glavne dužnosti, pa iz bilo koje. I
// neaktivna vrijedi, jer umirovljeni vodočuvar ima povijest na području koje
// mu je zaduženje nosilo. 0 kad ga nema.
func podrucjeBP16(ctx context.Context, userRepo *repository.UserRepository, u models.User) int {
	podrucje := 0
	for _, d := range u.Duties {
		if d.AreaID == nil || *d.AreaID <= 0 {
			continue
		}
		if d.IsPrimary {
			return *d.AreaID
		}
		if podrucje == 0 {
			podrucje = *d.AreaID
		}
	}
	if podrucje == 0 {
		podrucje = userRepo.PodrucjeDuznosti(ctx, u.ID.String())
	}
	return podrucje
}

// meteoObilazaka je vrijeme za dane kojih stara evidencija nema: arhiva
// Open-Meteo, po koordinatama branjenog područja. Kad vremena nema, razlog
// ide u zapisnik, a list nabroji izvješće. Bez koordinata arhiva se ne pita.
func meteoObilazaka(a *models.Area, arhiva weather.Client) func(ctx context.Context, dan time.Time) string {
	if a == nil || !a.ImaKoordinate() {
		return nil
	}
	return func(ctx context.Context, dan time.Time) string {
		dnevno, err := arhiva.Fetch(ctx, a.Latitude, a.Longitude, dan, 12)
		if err != nil {
			log.Printf("vrijeme za %s nije dohvaćeno: %v", dan.Format("2. 1. 2006."), err)
			return ""
		}
		return tekstPrilika(dnevno)
	}
}

// tekstPrilika je redak prilika za preneseni obilazak; ono čega usluga nema
// se izostavi
func tekstPrilika(d *weather.Day) string {
	t := fmt.Sprintf("%.0f°C", d.Temperature)
	if !math.IsNaN(d.WindFrom) {
		t += fmt.Sprintf(", vjetar %.0f–%.0f m/s", d.WindFrom, d.WindTo)
	}
	if !math.IsNaN(d.Pressure) {
		t += fmt.Sprintf(", tlak %.0f hPa", d.Pressure)
	}
	if !math.IsNaN(d.Precipitation) {
		t += fmt.Sprintf(", oborine %.1f mm", d.Precipitation)
	}
	return strings.ReplaceAll(t, ".", ",") + " · Open-Meteo, naknadno"
}

// uveziDnevnikeBP16 rekonstruira dnevnike iz stare evidencije
func uveziDnevnikeBP16(ctx context.Context, z zastavice, o ovisnostiUvozaBP16, src bp16.Source) (bp16.Izvjesce, error) {
	journalRepo, maintenanceRepo, structureRepo, userService, watercourseRepo := o.dnevnici, o.odrzavanje, o.objekti, o.djelatnici, o.vode
	areas, err := userService.ListAreas("")
	if err != nil {
		return nil, fmt.Errorf("čitanje područja: %w", err)
	}
	rep, err := bp16.RunJournals(ctx, src, bp16.JournalDeps{
		Journals: journalRepo, Maintenance: maintenanceRepo, Waters: watercourseRepo, Structures: structureRepo, Knjiga: o.knjiga,
		Areas: areas, AreaID: 16, BezVremena: z.bezVremena, DryRun: !z.csvWrite,
	})
	return rep, err
}

// uveziLetveBP16 uveze očitanja letvi (i po želji objekte) iz stare evidencije
func uveziLetveBP16(ctx context.Context, z zastavice, o ovisnostiUvozaBP16, src bp16.Source) (bp16.Izvjesce, error) {
	readingRepo, stationRepo, structureRepo := o.ocitanja, o.postaje, o.objekti
	rep, err := bp16.Run(ctx, src, bp16.Deps{
		Readings: readingRepo, Stations: stationRepo, Structures: structureRepo, Knjiga: o.knjiga, Log: log.Printf,
		DryRun: !z.csvWrite, StvoriObjekte: z.bp16Objekti, BezLetve: z.bezLetve,
	})
	return rep, err
}
