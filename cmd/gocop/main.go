package main

import (
	"runtime/debug"
	_ "time/tzdata"

	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/brisanjekanala"
	"gocop/internal/config"
	"gocop/internal/db"
	"gocop/internal/hidroview"
	"gocop/internal/imecvora"
	"gocop/internal/importer/csvlevels"
	"gocop/internal/importer/ugovor"
	"gocop/internal/javnivodostaji"
	"gocop/internal/led"
	"gocop/internal/ledger"
	"gocop/internal/mletva"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/plato"
	"gocop/internal/pomocnik"
	"gocop/internal/posta"
	"gocop/internal/potrosnja"
	"gocop/internal/pravilocuvanja"
	"gocop/internal/propisi"
	"gocop/internal/razmjenarijecima"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
	"gocop/internal/service"
	"gocop/internal/svjeza"
	"gocop/internal/ulogecvora"
	"gocop/internal/web"
)

// verzijaPrograma je izdanje goCOP-a. Alfa traje dok se ne zaokruže
// funkcionalnosti koje program treba imati; mijenja se pri izdavanju.
const verzijaPrograma = "0.0.102-alfa"

// version se može zadati pri prevođenju (-ldflags "-X main.version=…");
// prazno znači verzijaPrograma, s oznakom commita iz kojega je prevedeno.
var version = ""

// punaVerzija vraća verziju s kratkom oznakom commita, kad je Go zna
// (gradnja iz git stabla), i zvjezdicom kad stablo ima nespremljenih izmjena.
func punaVerzija() string {
	if version != "" {
		return version
	}
	v := verzijaPrograma
	if bi, ok := debug.ReadBuildInfo(); ok {
		var rev string
		izmjene := false
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.modified":
				izmjene = s.Value == "true"
			}
		}
		if len(rev) >= 7 {
			v += " (" + rev[:7]
			if izmjene {
				v += "*"
			}
			v += ")"
		}
	}
	return v
}

// redakIzdanja je ono što ispiše -version: "goCOP 0.0.33-alfa", bez oznake
// commita, jer ga Postava uspoređuje s oznakom izdanja
func redakIzdanja() string { return "goCOP " + verzijaPrograma }

// cekajZatvaranjeUlaza čita ulaz do kraja (Postava ništa ne šalje) i tada
// traži gašenje; ako gašenje već čeka, ne blokira
func cekajZatvaranjeUlaza(ulaz io.Reader, stop chan<- os.Signal) {
	_, _ = io.Copy(io.Discard, ulaz)
	log.Printf("Standardni ulaz zatvoren — gasim čvor na zahtjev Postave")
	select {
	case stop <- os.Interrupt:
	default:
	}
}

// gasivWeb je web poslužitelj koji se zna ugasiti (web.Server)
type gasivWeb interface {
	Ugasi(ctx context.Context) error
}

// ugasiWeb gasi web: novi zahtjevi se više ne primaju, tok događaja se
// prekida, a zahtjevi u tijeku imaju rok da završe. Što ne završi, javi se
// u dnevniku.
func ugasiWeb(w gasivWeb, rok time.Duration) {
	ctx, otkazi := context.WithTimeout(context.Background(), rok)
	defer otkazi()
	if err := w.Ugasi(ctx); err != nil {
		log.Printf("Web: rok gašenja od %s je istekao (%v)", rok, err)
	}
}

// zastavice su zastavice naredbenog retka; zadane kaže koje su doista upisane
// (za -podaci i -pakete zadano nije prazno, pa se samo tako zna)
type zastavice struct {
	configPath       string
	addr             string
	db               string
	arhiva           string
	skenovi          string
	podaci           string
	paketi           string
	node             string
	name             string
	syncPort         int
	pairPort         int
	discoveryPort    int
	autoSync         string
	zastaviceBP16    // privremeno, uvoz_bp16.go
	csvFile          string
	csvHour          int
	csvOrigin        string
	csvSkip          string
	csvLinks         string
	csvQuality       string
	csvDerived       string
	csvMethod        string
	csvWrite         bool
	ukloniKvarove    string
	ispraviProtoke   string
	contractFile     string
	contractLinks    string
	contractAllItems bool
	ponistiLozinku   string
	aktivirajRacun   bool
	ispisiIzdanje    bool
	podPostavom      bool
	pripremi         bool
	noviKljucCvora   bool
	otisakLetvice    bool
	pregledOpoziva   string
	korisnik         string
	usporedbaLanca   int
	zadane           map[string]bool
}

// procitajZastavice čita zastavice naredbenog retka (bez imena programa)
func procitajZastavice(args []string) (zastavice, error) {
	var z zastavice
	fs := flag.NewFlagSet("gocop", flag.ContinueOnError)
	// Postavke: zastavica > gocop.toml > zadano. Zastavice bez vrijednosti
	// znače "nije zadano", pa se tek nakon čitanja datoteke zna što vrijedi.
	fs.StringVar(&z.configPath, "config", "", "Putanja do gocop.toml (zadano: uz bazu ili uz program)")
	fs.StringVar(&z.addr, "addr", "", "Adresa i port web sučelja (zadano :80; ako nije dostupan, sam prelazi na :8080)")
	fs.StringVar(&z.db, "db", "", "Putanja do SQLite baze (zadano data/gocop.db)")
	fs.StringVar(&z.arhiva, "arhiva", "", "Putanja do arhive vodostaja (zadano vodostaji.db uz bazu); može na drugi disk")
	fs.StringVar(&z.skenovi, "skenovi", "", "Mapa sa skenovima prijava (zadano skenovi uz bazu)")
	fs.StringVar(&z.podaci, "podaci", "vodostaji", "Stablo s izvornim datotekama arhive; prazno na računalu koje arhivu samo prima")
	fs.StringVar(&z.paketi, "pakete", "pakete", "Mapa u koju se izdaju .cop paketi i u kojoj stoji katalog; prazno isključuje izdavanje")
	fs.StringVar(&z.node, "node", "", "Identifikator ovog računala za sinkronizaciju")
	fs.StringVar(&z.name, "name", "", "Naziv ovog računala za druga računala (zadano: ime računala u sustavu)")
	fs.IntVar(&z.syncPort, "sync-port", -1, "Port razmjene s drugim računalima (0 isključuje)")
	fs.IntVar(&z.pairPort, "pair-port", -1, "Port uparivanja")
	fs.IntVar(&z.discoveryPort, "discovery-port", -1, "UDP port pronalaženja na lokalnoj mreži (0 isključuje)")
	fs.StringVar(&z.autoSync, "auto-sync", "", "Razmak automatske sinkronizacije, npr. 5m (0 isključuje)")
	z.dodajZastaviceBP16(fs)
	fs.StringVar(&z.csvFile, "tablica", "", "Tablica dnevnih vodostaja (CSV): stupci su postaje, redci datumi")
	fs.IntVar(&z.csvHour, "tablica-sat", 7, "Sat jutarnjeg očitanja u tablici")
	fs.StringVar(&z.csvOrigin, "tablica-izvor", "", "Odakle tablica potječe, npr. \"COP Osijek — dnevna tablica\"")
	fs.StringVar(&z.csvSkip, "tablica-preskoci", "", "Stupci koje ne uvozimo, odvojeni zarezom (npr. protoci)")
	fs.StringVar(&z.csvLinks, "tablica-veze", "", "Ručno vezivanje stupaca na letve: \"stupac=sifra,stupac=sifra\"")
	fs.StringVar(&z.csvQuality, "tablica-kvaliteta", "", "Podrijetlo vrijednosti: prazno = izmjereno, REKONSTRUIRANO za preračun iz druge postaje")
	fs.StringVar(&z.csvDerived, "tablica-izvedeno-iz", "", "Postaja iz koje je preračunato, npr. \"postaja Bezdan\"")
	fs.StringVar(&z.csvMethod, "tablica-nacin", "", "Kako je preračunato: formula, korekcija, razdoblje valjanosti")
	fs.BoolVar(&z.csvWrite, "upisi", false, "Bez ove zastavice uvoz tablice, uklanjanje kvarova i ispravak protoka samo izvještavaju, ništa ne upisuju")
	fs.StringVar(&z.ispraviProtoke, "ispravi-protoke", "", "Datoteka s letvama (letva;od;do;danubehis): jednom zamijeni protok s vizugy.hu pročitan krivo protokom s DanubeHIS-a ili ga obriši; radi samo dok program ne radi")
	fs.StringVar(&z.ukloniKvarove, "ukloni-kvarove", "", "Datoteka s razdobljima kvara mjernog uređaja (letva;od;do;najmanje;najvise;napomena): jednom ukloni preuzeta očitanja izvan općeg raspona i u tim razdobljima; radi samo dok program ne radi")
	fs.StringVar(&z.contractFile, "ugovor", "", "Ugovor o održavanju A.02 (xlsx iz dodatka Hrvatskih voda): uvozi popis lokacija i stavke radova")
	fs.StringVar(&z.contractLinks, "ugovor-veze", "", "Ručno vezivanje lokacija na registar: \"naziv iz popisa=sifra,naziv=sifra\"")
	fs.BoolVar(&z.contractAllItems, "ugovor-sve-stavke", false, "Uz stavke koje ugovor koristi upisati i cijeli ponudbeni troškovnik (opisi i jedinice, bez cijena)")
	fs.StringVar(&z.ponistiLozinku, "ponisti-lozinku", "", "Oporavak s konzole računala: računu s tim korisničkim imenom postavi privremenu lozinku, ispiše je i završi (uz -config i -db kao pri pokretanju)")
	fs.BoolVar(&z.aktivirajRacun, "aktiviraj", false, "Uz -ponisti-lozinku: isključen račun i uključi")
	fs.BoolVar(&z.ispisiIzdanje, "version", false, "Ispiši izdanje (\"goCOP 0.0.x-alfa\") i završi")
	fs.BoolVar(&z.podPostavom, "upravitelj", false, "Program pod Postavom: uredno se gasi kad mu se zatvori standardni ulaz")
	fs.BoolVar(&z.pripremi, "pripremi", false, "Zapiši gocop.toml uz bazu s imenom računala (-node) prije prvog pokretanja i završi; postojeće ime se ne mijenja")
	fs.BoolVar(&z.otisakLetvice, "otisak-letvice", false, "Za probe Letvice: ispiši uputu, alate i otisak ovog izdanja (JSON) i završi; uz -db i -korisnik ono što Letvica šalje tom korisniku (baza samo za čitanje). -db samo na izmišljenoj bazi ili probnoj kopiji s probnim računima, nikad na bazi instalacije ni na kućnom serveru")
	fs.StringVar(&z.korisnik, "korisnik", "", "Uz -otisak-letvice: korisničko ime čije alate ispisati")
	fs.StringVar(&z.pregledOpoziva, "pregled-opoziva", "", "Prije nadogradnje: na kopiji baze s te putanje ispiši dužnosti koje će prestati vrijediti jer su već opozvane, i završi; kopija se samo čita")
	fs.IntVar(&z.usporedbaLanca, "usporedba-lanca", 0, "Ispiši koliko su stara prognoza i novi lanac na probi promašili i koliko je izmjerenog palo u njihov pojas u zadnjih toliko dana, zajedno i po letvama, i završi (uz -config i -db kao pri pokretanju; baza samo za čitanje)")
	fs.BoolVar(&z.noviKljucCvora, peers.ZastavicaNovogKljuca, false, "Postojećoj bazi bez ključa računala (node-key) izričito dopusti novi ključ, dakle novi identitet u mreži; samo za jedno pokretanje")
	if err := fs.Parse(args); err != nil {
		return z, err
	}
	z.zadane = map[string]bool{}
	fs.Visit(func(f *flag.Flag) { z.zadane[f.Name] = true })
	return z, nil
}

// odrediPostavke slaže postavke čvora: zastavica > gocop.toml > zadano.
// Vraća i odakle su pročitane te ime čvora iz datoteke (prije -node). Kad
// -podaci i -pakete nisu upisane, uzima ih iz datoteke (u z).
func odrediPostavke(z *zastavice) (cfg config.Config, cfgFrom, imeIzDatoteke string, err error) {
	// baza se mora znati prije datoteke, jer datoteka živi uz bazu
	dbForConfig := z.db
	if dbForConfig == "" {
		dbForConfig = config.Default().DB
	}
	cfg, cfgFrom, err = config.Load(config.Candidates(z.configPath, dbForConfig))
	if err != nil {
		return cfg, "", "", err
	}
	if z.addr != "" {
		cfg.Addr = z.addr
	}
	if z.db != "" {
		cfg.DB = z.db
	}
	if cfg.ZamijeniZatvoreneIzvore() {
		log.Printf("Karta: Wikimedia više ne daje pločice drugim stranicama; koristi se OpenStreetMap (u %s promijeni [karta] plocice)", cfgFrom)
	}
	imeIzDatoteke = cfg.Node.ID
	if z.node != "" {
		cfg.Node.ID = z.node
	}
	if z.name != "" {
		cfg.Node.Name = z.name
	}
	if z.syncPort >= 0 {
		cfg.Sync.ExchangePort = z.syncPort
	}
	if z.pairPort >= 0 {
		cfg.Sync.PairPort = z.pairPort
	}
	if z.discoveryPort >= 0 {
		cfg.Sync.DiscoveryPort = z.discoveryPort
	}
	if z.autoSync != "" {
		cfg.Sync.AutoSync = z.autoSync
	}
	// Putanje: zastavica ima prednost, pa datoteka postavki, pa zadano. Za
	// -podaci i -pakete zadano nije prazno, pa se gleda je li zastavica
	// doista zadana.
	if z.arhiva != "" {
		cfg.Arhiva = z.arhiva
	}
	if z.skenovi != "" {
		cfg.Skenovi = z.skenovi
	}
	if !z.zadane["podaci"] && cfg.Podaci != "" {
		z.podaci = cfg.Podaci
	}
	if !z.zadane["pakete"] && cfg.Pakete != "" {
		z.paketi = cfg.Pakete
	}
	return cfg, cfgFrom, imeIzDatoteke, mjestoBazePrograma(z.zadane, cfg.DB)
}

// Ime čvora: upisano u gocop.toml, zadano zastavicom -node, ili ga svjež
// čvor izabere sam (ime računala i četiri nasumična znaka). Postojeća
// baza bez upisanog imena (npr. kad je gocop.toml premješten) uzima ime pod
// kojim pamti ključ ovog čvora, a kad ga ne zna, dosadašnje zadano ime
// gocop-cvor: pod njim su njezini zapisi. Ime se nikad ne mijenja samo.
func odrediImeCvora(cfg *config.Config) (noviIme bool) {
	if cfg.Node.ID == "" {
		if _, err := os.Stat(cfg.DB); err == nil {
			cfg.Node.ID = imeIzBaze(cfg.DB)
		} else {
			racunalo, _ := os.Hostname()
			cfg.Node.ID = imecvora.Nasumicno(racunalo)
			noviIme = true
		}
	}
	if err := imecvora.Provjeri(cfg.Node.ID); err != nil {
		log.Printf("Ime čvora %q: %v", cfg.Node.ID, err)
	}
	return noviIme
}

// imeIzBaze je ime postojećeg čvora kojemu postavke ime nemaju: ime pod
// kojim baza pamti ključ iz node-key, a kad ga ne zna ili se ne da
// pročitati, staro zadano gocop-cvor
func imeIzBaze(dbPath string) string {
	ime, err := peers.ImeIzBaze(dbPath)
	if err != nil {
		log.Printf("Ime čvora: u bazi %s ne može se pročitati pod kojim imenom zna ključ čvora: %v", dbPath, err)
	}
	if ime == "" {
		return imecvora.Stari
	}
	log.Printf("Ime čvora %s pročitano iz baze: pod tim imenom baza zna ključ ovog čvora (%s)", ime, peers.KeyFileName)
	return ime
}

// Uvoz tablice vodostaja. Bez -upisi je samo izvješće: koje su postaje
// prepoznate, koliko bi zapisa bilo novo i gdje se izvori ne slažu.
func uveziTablicu(z zastavice, deps csvlevels.Deps) {
	rep, err := csvlevels.Run(context.Background(), csvlevels.Options{
		Path: z.csvFile, Hour: &z.csvHour, Origin: z.csvOrigin, DryRun: !z.csvWrite, Log: log.Printf,
		Skip: splitList(z.csvSkip), Aliases: splitPairs(z.csvLinks),
		Quality: strings.ToUpper(strings.TrimSpace(z.csvQuality)), Derived: z.csvDerived, Method: z.csvMethod,
		Deps: deps,
	})
	if err != nil {
		log.Fatalf("Tablica vodostaja: %v", err)
	}
	log.Printf("Tablica vodostaja: %s", rep.Summary())
	for _, c := range rep.Matched {
		log.Printf("  stupac %-28q → %-28s %6d očitanja", c.Header, c.Name, c.Values)
	}
	for _, sk := range rep.Skipped2 {
		log.Printf("  preskočeno na zahtjev: %q", sk)
	}
	for _, u := range rep.Unmatched {
		log.Printf("  NIJE PREPOZNATO: %q — nema takve letve u registru", u)
	}
	for _, a := range rep.Ambiguous {
		log.Printf("  DVOZNAČNO: %q — nije uvezeno (više letvi nosi taj naziv ili letvu već puni drugi stupac)", a)
	}
	for _, d := range rep.Differs {
		log.Printf("  RAZLIKA: %s %s — u bazi %d cm (%s%s), u tablici %d cm",
			d.Gauge, d.Day.Format("02.01.2006."), d.Have, d.HaveAt.Format("15:04"),
			map[bool]string{true: "", false: ", " + d.From}[d.From == ""], d.New)
	}
	if rep.DryRun {
		log.Printf("Ništa nije upisano. Kad odlučiš koji je izvor mjerodavan, dodaj -upisi.")
	}
}

// Uvoz ugovora o održavanju: popis lokacija s kategorijom i stavke radova.
// Bez -upisi samo izvješće: što je prepoznato, što bi bilo novo, gdje treba ruka.
func uveziUgovor(z zastavice, users *service.UserService, deps ugovor.Deps) {
	areas, err := users.ListAreas("")
	if err != nil {
		log.Fatalf("Ugovor: %v", err)
	}
	deps.Areas = areas
	rep, err := ugovor.Run(context.Background(), ugovor.Options{
		Path: z.contractFile, DryRun: !z.csvWrite, Aliases: splitPairs(z.contractLinks), AllItems: z.contractAllItems, Log: log.Printf,
		Deps: deps,
	})
	if err != nil {
		log.Fatalf("Ugovor: %v", err)
	}
	log.Printf("Ugovor: %s", rep.Summary())
	for _, m := range rep.Locations {
		log.Print(redakLokacije(m))
	}
	if rep.Suggested+rep.Ambiguous > 0 {
		log.Printf("Prijedloge i dvoznačne lokacije veži zastavicom -ugovor-veze \"naziv=sifra\"; bez toga ostaju u popisu bez veze na registar.")
	}
	if rep.DryRun {
		log.Printf("Ništa nije upisano. Kad je popis u redu, dodaj -upisi.")
	}
}

// redakLokacije je redak ispisa uvoza ugovora: što je s lokacijom odlučeno, a
// uz zadržanu vezu i što bi uvoz sam izabrao.
func redakLokacije(m ugovor.Match) string {
	pocetak := func(status string) string {
		return fmt.Sprintf("  %-10s %-6s %-45q → ", status, m.Location.Seq, m.Location.Name)
	}
	switch m.Status {
	case ugovor.StatusExisting, ugovor.StatusKept:
		redak := pocetak(m.Status) + fmt.Sprintf("%s (%s)", m.Display, m.Code)
		if m.ImportChoice != "" {
			redak += fmt.Sprintf(" [zadržana postojeća veza; uvoz bi izabrao: %s]", m.ImportChoice)
		}
		return redak
	case ugovor.StatusNew:
		if m.Structure {
			return pocetak("NOVO") + "nasip se dodaje u registar"
		}
		return pocetak("NOVO") + "voda se dodaje u registar"
	default:
		return pocetak(strings.ToUpper(m.Status)) + strings.Join(m.Options, "; ")
	}
}

// zapisiPrimjerPostavki: pri prvom pokretanju zapiše gocop.toml s
// komentarima; inače upiše ime čvora koje datoteka nije imala. Uz
// postojeću bazu gocop.toml se ne zapisuje. Primjer gocop.toml.primjer, s
// opisima ove inačice, zapiše se uvijek.
func zapisiPrimjerPostavki(cfg config.Config, cfgFrom, imeIzDatoteke string, noviIme, imeIzZastavice bool) {
	// Pri prvom pokretanju zapiši datoteku s komentarima da korisnik ima što urediti
	// Primjer nosi ZADANE vrijednosti, ne one iz zastavica ovog pokretanja —
	// zastavica je za jedan put, datoteka je za uvijek; jedino identifikator
	// čvora ide iz pokretanja jer se nakon uparivanja ne smije mijenjati.
	examplePath := filepath.Join(filepath.Dir(cfg.DB), config.FileName)
	_, bazaPostoji := os.Stat(cfg.DB)
	switch {
	case cfgFrom == "" && bazaPostoji == nil:
		// Postojeći čvor bez postavki: datoteka je premještena ili
		// izgubljena (kućni server, 5. 10. 2026.). Primjer bi tiho zamijenio
		// izvorne postavke, pa se ne zapisuje.
		log.Printf("Postavke: nema %s, a baza %s već postoji. Primjer se ne zapisuje, da ne zamijeni izvorne postavke; čvor %s radi sa zadanim postavkama i zastavicama pokretanja. Vrati izvornu datoteku iz sigurnosne kopije ili s diska na koji je premještena pa ponovno pokreni čvor.",
			examplePath, cfg.DB, cfg.Node.ID)
	case cfgFrom == "":
		example := config.Default()
		example.Node.ID = cfg.Node.ID
		if written, err := config.WriteExample(examplePath, example); err != nil {
			log.Printf("Postavke: primjer datoteke nije zapisan: %v", err)
		} else if written {
			log.Printf("Postavke: zapisan primjer %s — uredi ga i ponovno pokreni", examplePath)
		}
	default:
		log.Printf("Postavke: čitane iz %s", cfgFrom)
		// ime koje datoteka nije imala (izabrano sada ili zadano zastavicom)
		// mora preživjeti ponovno pokretanje bez zastavice
		if imeIzDatoteke == "" && (noviIme || imeIzZastavice) {
			if err := config.UpisiIme(cfgFrom, cfg.Node.ID); err != nil {
				log.Printf("Postavke: ime čvora nije upisano u %s: %v", cfgFrom, err)
			}
		}
	}
	if noviIme {
		log.Printf("Novi čvor dobio je ime %s (upisano u postavke; ne mijenja se)", cfg.Node.ID)
	}
	// Primjer s opisima ove inačice ide uz bazu i kad gocop.toml postoji:
	// postojeća datoteka se ne dira, pa bi nadograđeni čvor inače ostao sa
	// starim opisima. Program ga ne čita.
	if _, err := config.ZapisiPrimjer(filepath.Dir(cfg.DB)); err != nil {
		log.Printf("Postavke: %s nije zapisan: %v", config.PrimjerFileName, err)
	}
}

// otvoriBazu otvori bazu (WAL) i shemu, spremište sadržaja uz nju (s
// preseljenjem starog sadržaja i fotografijama dnevnih listova) i upiše
// početne podatke. Vraća i privremene lozinke računa iz imenika, kad se
// baza tek napunila ili kad popis iz prethodnog pokretanja nitko nije
// preuzeo. Kad vrati grešku uz otvorenu bazu, pozivatelj je zatvara kao i
// inače.
func otvoriBazu(dbPath string) (*sql.DB, *sadrzaj.Spremiste, []db.PocetnaLozinka, error) {
	return otvoriBazuMjereno(dbPath, nil)
}

// otvoriBazuMjereno je otvoriBazu s oznakama koraka pokretanja u mjerilu
func otvoriBazuMjereno(dbPath string, m *mjeriloPokretanja) (*sql.DB, *sadrzaj.Spremiste, []db.PocetnaLozinka, error) {
	// 1. Otvaranje SQLite baze u WAL modu
	database, err := db.OpenDB(dbPath)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("Kritična greška pri otvaranju baze: %w", err)
	}

	// 2. Inicijalizacija sheme
	if err := db.InitSchema(database); err != nil {
		_ = database.Close() // vraća se greška otvaranja, ne zatvaranja
		return nil, nil, nil, fmt.Errorf("Kritična greška pri inicijalizaciji sheme: %w", err)
	}
	m.korak("otvaranje baze i shema")

	// 2a. Spremište sadržaja: PDF-ovi i slike po otisku, kao datoteke u mapi
	// sadrzaj uz glavnu bazu, s popisom u sadrzaj.db, da baze rastu s brojem
	// zapisa a ne s megabajtima
	spremiste, err := otvoriSadrzaj(putSadrzaja(dbPath))
	if err != nil {
		_ = database.Close() // vraća se greška otvaranja, ne zatvaranja
		return nil, nil, nil, fmt.Errorf("Kritična greška pri otvaranju spremišta sadržaja: %w", err)
	}
	repository.SetSpremiste(spremiste)
	go preseliSadrzaj(func() { time.Sleep(odgodaSeljenja) }, spremiste)
	if n, bajtova, err := repository.PreseliSadrzaj(context.Background(), database); err != nil {
		return database, spremiste, nil, fmt.Errorf("Seljenje sadržaja u spremište: %w", err)
	} else if n > 0 {
		log.Printf("Preseljeno u spremište sadržaja: %d datoteka, %.1f MB", n, float64(bajtova)/1e6)
	}
	popraviPrilogeListova(context.Background(), database)
	if st, err := spremiste.Stanje(context.Background()); err == nil {
		log.Printf("Spremište sadržaja: %d sadržaja, %.1f MB, %d za dohvat", st.Sadrzaja, float64(st.Bajtova)/1e6, st.Zeljenih)
	}
	m.korak("spremište sadržaja")

	// 3. Popunjavanje početnih podataka (organizacija, registri, djelatnici iz imenika i početni račun admin)
	// Registri i imenik stoje uz bazu, izvan programa; čitaju se samo pri prvom punjenju.
	// U knjigu verzija djelatnike i organizaciju upisuje tek upisiPunjenjeUKnjigu, i to samo na računalu koje je osnovalo mrežu.
	db.DataDir = filepath.Dir(dbPath)
	db.ImenikPath = db.DataFile("imenik.json")
	lozinke, err := db.SeedInitialData(database)
	if err != nil {
		return database, spremiste, nil, fmt.Errorf("Greška pri unosu početnih podataka: %w", err)
	}
	m.korak("početni podaci i registri")
	popis := popisZaPreuzimanje(database, lozinke, time.Now())
	m.korak("popis privremenih lozinki")
	return database, spremiste, popis, nil
}

// popisZaPreuzimanje je popis privremenih lozinki iz punjenja, a bez njega
// nov popis za račune čiji popis iz prethodnog pokretanja nitko nije
// preuzeo, dok mu ne prođe rok od prvog punjenja
func popisZaPreuzimanje(database *sql.DB, izPunjenja []db.PocetnaLozinka, sada time.Time) []db.PocetnaLozinka {
	if izPunjenja != nil {
		return izPunjenja
	}
	istekao, err := db.IstekniPocetneLozinke(database, sada)
	if err != nil {
		log.Printf("Rok popisa privremenih lozinki nije provjeren: %v", err)
		return nil
	}
	if istekao {
		return nil
	}
	popis, err := db.ObnoviPocetneLozinke(database)
	if err != nil {
		log.Printf("Privremene lozinke računa iz imenika nisu ponovno složene: %v", err)
	}
	return popis
}

// rokPopisaLozinki je rok popisa privremenih lozinki, kad popis postoji
func rokPopisaLozinki(database *sql.DB, popis []db.PocetnaLozinka) time.Time {
	if len(popis) == 0 {
		return time.Time{}
	}
	rok, err := db.RokPocetnihLozinki(database)
	if err != nil {
		// bez roka popis ne smije ostati: istječe odmah, a lozinke se daju poništenjem
		log.Printf("Rok popisa privremenih lozinki nije pročitan: %v", err)
		return time.Unix(0, 0)
	}
	return rok
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	kod := run(ctx, os.Args[1:], os.Stdin)
	stop()
	os.Exit(kod)
}

// samoIspis: naredbe koje samo ispišu i završe, bez postavki čvora; ok je
// false kad nije zadana nijedna
func samoIspis(z zastavice, izlaz io.Writer) (int, bool) {
	switch {
	case z.ispisiIzdanje:
		// Ugovor s Postavom (docs/postava.md): Postava ovim
		// provjerava preuzetu datoteku prije zamjene, pa redak ostaje točno
		// ovakav i ništa se prije njega ne ispisuje.
		_, _ = fmt.Fprintln(izlaz, redakIzdanja()) // standardni izlaz: greška ispisa nema kamo
		return 0, true
	case z.otisakLetvice:
		// baza samo za čitanje
		return otisakLetvice(z.db, z.korisnik, izlaz), true
	case z.pregledOpoziva != "":
		// kopija baze, samo za čitanje
		return pregledOpoziva(z.pregledOpoziva, izlaz), true
	case z.usporedbaLanca != 0 || z.zadane["usporedba-lanca"]:
		return usporedbaLanca(z, time.Now(), izlaz), true
	}
	return 0, false
}

// run je cijeli život programa: zastavice, postavke, jednokratni načini rada
// (izdanje, priprema, oporavak lozinke, uvozi) ili čvor dok ctx traje (ili
// dok Postava ne zatvori ulaz). Vraća izlazni kod.
func run(ctx context.Context, args []string, ulaz io.Reader) int {
	z, err := procitajZastavice(args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if izlaz, ok := samoIspis(z, os.Stdout); ok {
		return izlaz
	}
	log.Printf("goCOP %s", punaVerzija())
	mjerilo := novoMjeriloPokretanja(time.Now, log.Printf)
	web.SetVerzijaPrograma(punaVerzija())

	cfg, cfgFrom, imeIzDatoteke, err := odrediPostavke(&z)
	if err != nil {
		log.Fatalf("Postavke: %v", err)
	}
	zadane := z.zadane
	noviIme := odrediImeCvora(&cfg)

	// -pripremi: Postava prije prvog pokretanja upiše ime čvora iz
	// instalacijskog programa. Postojeće ime se ne mijenja.
	if z.pripremi {
		return pripremiPostavke(cfg, cfgFrom, imeIzDatoteke, os.Stdout)
	}

	// Oporavak lozinke s konzole: samo baza, bez poslužitelja i razmjene;
	// postavke se ne zapisuju, jer ovo nije pokretanje čvora
	if zadane["ponisti-lozinku"] {
		return ponistiLozinkuSKonzole(cfg.DB, cfg.Node.ID, cfg.Sync.Protokol, z.ponistiLozinku, z.aktivirajRacun, os.Stdout)
	}
	if z.aktivirajRacun {
		log.Fatalf("-aktiviraj vrijedi samo uz -ponisti-lozinku")
	}

	addr := &cfg.Addr
	dbPath := &cfg.DB
	nodeID := &cfg.Node.ID
	nodeName := &cfg.Node.Name
	syncPort := &cfg.Sync.ExchangePort
	pairPort := &cfg.Sync.PairPort
	discoveryPort := &cfg.Sync.DiscoveryPort
	autoSyncValue := cfg.AutoSyncDuration()
	autoSync := &autoSyncValue

	// Postojeći čvor bez ključa ne kreće: novi ključ bio bi novi identitet,
	// koji upareni čvorovi odbijaju (kućni server, 5. 10. 2026.). Ne kreće ni
	// baza pokrenuta s drugim imenom protokola mreže od onog pod kojim je
	// ušla u mrežu. Provjera samo čita bazu, prije nego što se išta zapiše.
	// Pod Postavom odbijeni čvor čeka da ga ona zaustavi, da ga ne zamijeni
	// prethodnim izdanjem. Uvoz iz BP16 prije toga provjeri smije li krenuti.
	if err := provjeriPokretanjeIliUvoz(z, cfg, cfgFrom); err != nil {
		return odbijPokretanje(ctx, z.podPostavom, cfg.Addr, err, ulaz)
	}

	zapisiPrimjerPostavki(cfg, cfgFrom, imeIzDatoteke, noviIme, z.node != "")

	log.Printf("=== goCOP — Centar obrane od poplava (Hrvatske vode) ===")
	log.Printf("Pokretanje čvora: %s", *nodeID)
	log.Printf("Baza podataka (čisti Go SQLite): %s", *dbPath)

	mjerilo.korak("postavke i provjera pokretanja")
	database, spremiste, pocetneLozinke, err := otvoriBazuMjereno(*dbPath, mjerilo)
	if database != nil {
		defer database.Close()
	}
	if spremiste != nil {
		defer spremiste.Zatvori()
	}
	if err != nil {
		log.Fatal(err)
	}
	// Zajednički znak za kraj za razmjenu i sve poslove u pozadini: otkazuje
	// se pri gašenju (i kad gasi Postava ili administrator iz programa, ne
	// samo na SIGINT/SIGTERM), prije zatvaranja baze.
	syncCtx, stopSync := context.WithCancel(ctx)
	defer stopSync()

	// 4. Inicijalizacija repozitorija i servisa
	// Knjiga verzija: svaki upis ostavlja verziju u ime ovog čvora
	recorder := ledger.New(database, *nodeID)
	recorder.PostaviImeAplikacije("goCOP")
	postaviEntitete()
	recorder.NaNovost(func(n ledger.Novost) {
		log.Printf("razmjena: %s — nadogradi goCOP", n)
	})
	if err := recorder.UcitajNovosti(context.Background()); err != nil {
		log.Printf("Knjiga verzija: pregled novijih zapisa nije uspio: %v", err)
	}
	mjerilo.korak("pregled novijih zapisa u knjizi")

	// Koliko povijesti očitanja ovaj čvor prima razmjenom
	followRepo := repository.NewFollowRepository(database)
	applyReadingPolicy := func() {
		postaviPraviloCuvanja(context.Background(), followRepo.Keys, cfg.Readings.HistoryMonths)
	}
	applyReadingPolicy()
	ucitajObrisanaOcitanja(context.Background(), database)
	mjerilo.korak("pravilo čuvanja i obrisana javna očitanja")

	// Identitet čvora (ključ uz bazu). Učitava se prije prvog upisa u
	// knjigu: svaku verziju koju ovo računalo upiše potpisuje ključem čvora,
	// i one iz popravaka podataka (Odluke (26. 11. 2026.), 8).
	node, err := peers.LoadNode(*dbPath, *nodeID, *nodeName, punaVerzija())
	if err != nil {
		log.Fatalf("Kritična greška: %v", err)
	}
	recorder.PostaviPotpisnika(node.PotpisnikVerzija(cfg.Sync.Protokol))
	mjerilo.korak("ključ čvora")

	// prije svega što čita zapise: redak s nečitljivim vremenom zaustavio bi ga
	if err := popraviVremena(context.Background(), database, recorder); err != nil {
		log.Fatalf("Program se nije pokrenuo, jer bi se računima i dužnostima moglo vratiti ranije stanje. Provjeri ima li mjesta na disku i smije li program pisati u bazu, pa ga pokreni ponovno. Razlog: %v", err)
	}

	// Jednokratni popravci podataka koji moraju ostaviti verziju u knjizi
	if err := repository.RunFixups(context.Background(), database, recorder); err != nil {
		log.Fatalf("Popravci podataka nisu uspjeli: %v", err)
	}
	mjerilo.korak("popravci podataka")

	// Sinkronizacija s drugim čvorovima
	peersService, err := peers.NewService(database, recorder, node, peers.Ports{
		Exchange: *syncPort, Pair: *pairPort, Discovery: *discoveryPort,
	})
	if err != nil {
		log.Fatalf("Kritična greška (mreža čvora): %v", err)
	}
	// prije prvog primanja: na računalu s ključem mreže primljena izmjena računa ne ide
	// na površinu dok se ne usporedi s odlukama, i kad program prije toga stane
	recorder.UzPrimljeno(repository.ZabiljeziZaPregled(peersService))
	// odmah, prije svakog puta do osnivanja mreže i primanja u nju
	postaviPrimanjeUMrezu(peersService)
	// pretplate računala: bez njih razmjena traži samo zajednički kanal
	pretplateRacunala := postaviPretplate(peersService, database)
	// koraci brisanja kanala: bez njih se na Pretplatama nijedan kanal ne
	// da obrisati; i potvrde prava, koje vrijede po potpisu ključem mreže
	if err := errors.Join(prijaviBrisanje(peersService), prijaviPotvrdePrava(peersService, database)); err != nil {
		log.Fatalf("Kritična greška (prijave razmjeni): %v", err)
	}
	// izdanje putuje u razmjeni, da drugi čvorovi vide tko radi na starijem
	peersService.PostaviProgram(verzijaPrograma, punaVerzija())
	// razmjena se u snimci potrošnje resursa vidi kao svoj posao
	peersService.PostaviOmotPosla(potrosnja.Radi)
	// od sada ono što program u knjizi ne razumije ide i u zapis odbijenog
	// (G7); zamjenjuje dnevnik postavljen gore, pa ono što je u knjizi već
	// bilo pri pokretanju ide samo u dnevnik i ne broji se iznova
	peersService.PratiNovosti(recorder)
	// Prava i mreža: nepotpisana verzija autora koji već potpisuje, i ovog
	// računala, ne ulazi u knjigu kad stigne od računala koje potpis prenosi
	// (Odluke (26. 11. 2026.), 7)
	peersService.PostaviStrogePotpise(repository.EntityUsers, repository.EntityDuties, repository.EntityRoleModules,
		repository.EntityUserModules, repository.EntityPotvrdePrava, peers.EntityMemberships, peers.EntityOvlasti,
		peers.EntityOpozivi, peers.EntityZahtjeviObnove)
	// Računu i dužnosti nemoguće vrijeme nastanka popravi se i pri primanju,
	// jednako kao u knjizi (popraviVremena), umjesto da se verzija odbije
	peersService.PostaviPopravakNastanka(repository.EntitetiPrava()...)
	// Stare vlastite verzije tih entiteta, napisane bez potpisa, potpišu se
	// jednom, da ih novo računalo može primiti (Odluke (27. 11. 2026.)).
	// Popis je onaj iz PostaviStrogePotpise, a poziv ide prije razmjene.
	if n, err := peersService.PotpisiVlastiteStare(context.Background()); err != nil {
		log.Printf("Potpis starih zapisa prava i mreže nije potpun (potpisano %d): %v", n, err)
	} else if n > 0 {
		log.Printf("Naknadno potpisano %d zapisa prava i mreže pod imenom ovog računala", n)
	}
	// Paketi se potpisuju ključem čvora. Nepotpisan paket je samo tvrdnja o
	// tome tko ga je izdao — svaki koji danas izađe nepotpisan ostaje takav,
	// jer se onaj koji je već otišao ne da naknadno potpisati.
	arhiva.PostaviKljucIzdavaca(node.PrivateKey())
	postaviOgraduPrihvata(peersService)
	if err := peersService.OsvjeziSebe(context.Background()); err != nil {
		log.Printf("Zapis ovog čvora nije osvježen: %v", err)
	}
	mjerilo.korak("mreža čvora i potpis starih zapisa")
	// Uloge ovog računala za mrežu: preuzima li vodostaje, izdaje li prognozu
	if err := ulogecvora.Prijavi(peersService); err != nil {
		log.Printf("Uloge čvora nisu prijavljene razmjeni: %v", err)
	}
	_, ulogePostavljene, ulogeErr := ulogecvora.Ucitaj(context.Background(), peersService)
	if ulogeErr != nil {
		log.Printf("Uloge čvora nisu pročitane: %v", ulogeErr)
	}
	postaviRazmjenu(peersService, cfg)
	spojiSpremisteRazmjene(peersService, spremiste, database)
	var razmjenaArh *razmjenaArhive    // arhiva razmjenom; postavlja se kad je poznato gdje arhiva stoji
	var uskladiPrivremene func() error // istek privremenih dužnosti; postavlja se kad su servisi spremni
	peersService.OnApplied(func(ctx context.Context, versions []ledger.Version) error {
		err := primljeno(ctx, database, recorder, peersService, razmjenaArh, versions)
		istekNakonPrimjene(versions, uskladiPrivremene)
		return err
	})
	// Površina se pri pokretanju obnovi iz knjige, da zapela primjena s
	// prethodne razmjene ne ostavi čvor sa starim stanjem
	mjerilo.korak("uloge i razmjena")
	obnovaPriPokretanju(context.Background(), database, recorder, peersService)
	mjerilo.korak("obnova površine iz knjige")
	go javiNeispravneUKnjizi(syncCtx, recorder, ledger.Sada())

	userRepo := repository.NewUserRepository(database, recorder)
	// Na računalu s ključem mreže izmjena prava odmah dobiva potvrdu
	// potpisanu ključem mreže, a stanje koje ga još nema dobiva je pri
	// pokretanju i kad računalo dobije ključ (Odluke (30. 10. 2026.), 16)
	userRepo.PostaviPotpisMreze(peersService)
	orgRepo := repository.NewOrgRepository(database, recorder)
	// djelatnici i organizacija iz prvog punjenja ulaze u knjigu verzija,
	// pa stižu i na druga računala: samo s računala koje je osnovalo mrežu,
	// pri pokretanju i čim dobije ključ mreže, a računi s popisa početnih lozinki tek
	// kad se popis preuzme ili mu prođe rok (Odluke (26. 11. 2026.))
	upisiPunjenje := func(ctx context.Context) (int, error) { return userRepo.UpisiPunjenje(ctx, orgRepo) }
	upisiPunjenjeUKnjigu(context.Background(), upisiPunjenje)
	potpisiStanjePrava := potpisStanjaPrava(database, recorder, peersService)
	potpisiStanjePrava(context.Background())
	mjerilo.korak("punjenje u knjigu i potpis prava")
	peersService.NakonKljucaMreze(nakonKljucaMreze(upisiPunjenje, potpisiStanjePrava))
	sessionRepo := repository.NewSessionRepository(database)
	sectionRepo := repository.NewSectionRepository(database, recorder)

	authService := service.NewAuthService(userRepo, sessionRepo)
	sseBroker := service.NewSSEBroker()
	userService := service.NewUserService(userRepo, authService, sseBroker)
	sectionService := service.NewSectionService(sectionRepo, sseBroker)
	territoryRepo := repository.NewTerritoryRepository(database, recorder)
	territoryService := service.NewTerritoryService(territoryRepo, sectionService)
	userService.SetFirme(orgRepo.ListContractors)
	orgService := service.NewOrgService(orgRepo, sseBroker)
	if terms, err := orgRepo.GetTerms(context.Background()); err == nil {
		models.SetTerms(terms)
	}
	stationRepo := repository.NewStationRepository(database, recorder)
	stationService := service.NewStationService(stationRepo, sectionService, sseBroker)
	watercourseRepo := repository.NewWatercourseRepository(database, recorder)
	watercourseService := service.NewWatercourseService(watercourseRepo)
	watercourseService.SetPostaje(stationService)
	structureRepo := repository.NewStructureRepository(database, recorder)
	structureService := service.NewStructureService(structureRepo)
	readingRepo := repository.NewReadingRepository(database, recorder)
	moduleRepo := repository.NewModuleRepository(database, recorder)
	moduleService := service.NewModuleService(moduleRepo)
	readingService := service.NewReadingService(readingRepo, stationRepo, structureRepo, sectionService, userService)
	episodeRepo := repository.NewEpisodeRepository(database, recorder)
	episodeService := service.NewEpisodeService(episodeRepo, readingRepo, stationRepo)
	maintenanceRepo := repository.NewMaintenanceRepository(database, recorder)
	maintenanceService := service.NewMaintenanceService(maintenanceRepo, watercourseRepo, structureRepo)
	journalRepo := repository.NewJournalRepository(database, recorder)
	journalService := service.NewJournalService(journalRepo, stationRepo, readingRepo)
	// tko je bio poslovođa izvođača, u dnevnicima usluga ostaje izvođač
	journalService.SetImaoUlogu(userService.ImaoUlogu)
	journalService.SetPovijestZaduzenja(userService.PovijestZaduzenja)
	// dok za program nema ovlaštenika, nadzor u dnevniku usluge je uprava
	journalService.SetImaOvlastenika(userService.ImaOvlastenikaUgovora)
	obracunRepo := repository.NewObracunRepository(database, recorder)
	if err := obracunRepo.Osiguraj(context.Background()); errors.Is(err, ledger.ErrNovijaShema) {
		log.Printf("Postavke obračuna sati nisu dopunjene: %v", err)
	} else if err != nil {
		log.Fatalf("postavke obračuna sati: %v", err)
	}
	obracunService := service.NewObracunService(obracunRepo)
	mtsRepo := repository.NewMtsRepository(database, recorder)
	if err := mtsRepo.OsigurajKatalog(context.Background()); errors.Is(err, ledger.ErrNovijaShema) {
		log.Printf("Katalog sredstava za obranu nije dopunjen: %v", err)
	} else if err != nil {
		log.Fatalf("katalog sredstava za obranu: %v", err)
	}
	mjerilo.korak("servisi, obračun sati i katalog sredstava")
	mtsService := service.NewMtsService(mtsRepo, sectionRepo, userRepo)
	mtsService.SetStructures(structureRepo)
	// račun autora izvješća odlučuje tko mijenja predano (Odluke (30. 10. 2026.), 10)
	izvjescaService := service.NewIzvjescaService(repository.NewIzvjescaRepository(database, recorder), sectionRepo, stationRepo, readingRepo, episodeRepo, journalRepo,
		userRepo)

	if z.csvFile != "" {
		uveziTablicu(z, csvlevels.Deps{Readings: readingRepo, Stations: stationRepo, Structures: structureRepo})
		return 0
	}
	if naziv, datoteka, ispravak := ispravakOcitanja(z); ispravak != nil {
		if programRadi(cfg.Addr, cfg.Sync.ExchangePort) {
			log.Printf("%s: program na ovom računalu radi (%s). Zaustavi ga, pa pokreni naredbu ponovno.", naziv, cfg.Addr)
			return 1
		}
		if err := ispravak(ctx, readingRepo, datoteka, z.csvWrite, os.Stdout, time.Now()); err != nil {
			log.Printf("%s: %v", naziv, err)
			return 1
		}
		return 0
	}
	if z.contractFile != "" {
		uveziUgovor(z, userService, ugovor.Deps{Waters: watercourseRepo, Structures: structureRepo, Maintenance: maintenanceRepo})
		return 0
	}

	// Uvoz iz Directusa je zaseban način rada: uveze i završi (privremeno,
	// uvoz_bp16.go)
	if z.trazenUvozBP16() {
		return uveziBP16(ctx, z, ovisnostiUvozaBP16{
			baza: database, knjiga: recorder, cvor: node,
			dnevnici: journalRepo, odrzavanje: maintenanceRepo, organizacija: orgRepo,
			ocitanja: readingRepo, postaje: stationRepo, objekti: structureRepo,
			korisnici: userRepo, djelatnici: userService, vode: watercourseRepo,
			karta: web.KartaPostavke{Plocice: cfg.Karta.Plocice, Zasluge: cfg.Karta.Zasluge, NajviseZ: cfg.Karta.NajviseZ},
			ispis: os.Stdout,
		})
	}

	// Drugi korak prijave izvana (PIN na službenu e-poštu, zapamćena
	// računala, rezervni i privremeni kodovi): sve samo na ovom čvoru, s
	// ključem izvedenim iz ključa čvora; postavke poslužitelja e-pošte
	// dobiva kad se sastavi servis akata
	drugiKorak := service.NewDrugiKorak(repository.NewDrugiKorakRepository(database),
		repository.NewRacuniSustavaRepository(database), userRepo, repository.NewAktiRepository(database, recorder))
	drugiKorak.SetKljuc(node.PrivateKey().Seed())
	authService.SetZastitaPrijave(drugiKorak)

	// Čišćenje starih sesija (i isteklog drugog koraka prijave) periodički
	go cistiSesije(syncCtx, sessionRepo, drugiKorak, razmakCiscenjaSesija)

	// 5. Inicijalizacija web poslužitelja s ugrađenim embed.FS resursima
	server, err := web.NewServer(*addr, authService, userService, sectionService, territoryService, stationService, watercourseService, structureService, readingService, episodeService, moduleService, maintenanceService, journalService, orgService, supportContact(cfg),
		followRepo, applyReadingPolicy, peersService, recorder, sseBroker)
	if err != nil {
		log.Fatalf("Greška pri inicijalizaciji web poslužitelja: %v", err)
	}
	mjerilo.korak("web poslužitelj")
	server.SetDatabase(database, *dbPath)
	server.SetObracun(obracunService)
	server.SetPretplate(pretplateRacunala)
	izvjescaService.SetSektorska(repository.NewSektorskaIzvjescaRepository(database, recorder))
	server.SetIzvjesca(izvjescaService)
	server.SetMts(mtsService)
	server.SetKisomjeri(service.NewKisomjerService(repository.NewKisomjerRepository(database, recorder)))
	aktService := service.NewAktService(repository.NewAktiRepository(database, recorder), stationRepo, sectionRepo, territoryRepo, readingRepo, userService, episodeService, node.ID)
	// stanje obrane računa se iz ovjerenih akata (docs/stadiji-obrane.md)
	izvjescaService.SetStanjeObrane(aktService.StanjeObrane)
	// privremeno imenovanje ističe s krajem redovne i izvanredne obrane
	userService.SetPrestanakObrane(aktService.PrestanakObraneDuznosti)
	uskladiPrivremene = userService.UskladiPrivremene
	preracunajIstek(uskladiPrivremene)
	go pratiPrivremeneDuznosti(syncCtx, userService, 10*time.Minute)
	go pratiAkteNaSnazi(syncCtx, aktService, 10*time.Minute)
	models.SetTema(aktService.Tema(context.Background()))
	models.SetPostavkeKarte(aktService.PostavkeKarte(context.Background()))
	ucitajKartuBezInterneta(ctx, aktService.KartaBezInterneta)
	led.SetSezona(aktService.SezonaLeda(context.Background()))
	aktService.SetKljuc(node.PrivateKey())
	aktService.SetVode(watercourseRepo)
	aktService.SetPosta(posta.Postavke{Nacin: cfg.Posta.Nacin, Posluzitelj: cfg.Posta.Posluzitelj, Domena: cfg.Posta.Domena, Port: cfg.Posta.Port, Sigurnost: cfg.Posta.Sigurnost})
	server.SetAkti(aktService)
	drugiKorak.SetPosta(aktService.Posta)
	// lozinke e-pošte iz ranijih izdanja vežu se uz poslužitelj upisan sad
	// (jednom, prije prve uporabe), a one koje više ne vrijede brišu se
	if err := service.PripremiSpremljeneLozinke(context.Background(), aktService, drugiKorak); err != nil {
		log.Printf("e-pošta: spremljene lozinke nisu pripremljene: %v (takve se lozinke ne koriste dok se ne upišu ponovno)", err)
	}
	server.SetDrugiKorak(drugiKorak)
	// rok članstva u mreži i kopija ključa mreže: e-pošta administratorima
	// (G9b); zaustavlja se prije zatvaranja baze
	defer pokreniObavijesti(ctx, peersService, drugiKorak)()
	vodocuvarService := service.NewVodocuvarService(repository.NewVodocuvarRepository(database, recorder), userService, node.ID)
	vodocuvarService.SetOrg(orgRepo)
	// rukovoditelj dionice zadaje zadatke vodočuvaru samo dok traje obrana
	vodocuvarService.SetStanjaObrane(aktService.StanjaSektora)
	vodocuvarService.SetDionice(sectionRepo)
	// prijava pokazuje na dionice objekta koji navodi
	vodocuvarService.SetObjekti(structureRepo)
	vodocuvarService.SetRadnoVrijeme(func(ctx context.Context) (string, string) {
		rv, err := obracunRepo.RadnoVrijeme(ctx)
		if err != nil {
			return "", ""
		}
		return rv.OdTekst(), rv.DoTekst()
	})
	server.SetVodocuvar(vodocuvarService, orgRepo)
	// dok na području traje obrana, nalog u dnevnik A.02 pišu i rukovoditelji dionica i uprava
	journalService.SetObrana(aktService.StanjaSektora, sectionService.ListSections)
	// izvođač primljeni nalog veže na osobu s dužnošću u obrani sektora
	journalService.SetOsobeSektora(func(sektor string) ([]models.User, error) {
		return userService.ListUsers(sektor, 0, "", "", "")
	})
	// akti samo u aktivnoj obrani (otvoren dnevnik COP-a), a ovjereni idu u dnevnike
	aktService.SetObrana(journalService.AktivnaObrana, service.NewObjavaAkta(journalService, vodocuvarService).Objavi)
	aktService.SetPocetakObrane(journalService.PocetakAktivneObrane)
	prijavaService := service.NewPrijavaService(repository.NewPrijavaRepository(database, recorder), userService, vodocuvarService, node.ID)
	prijavaService.SetOpcije(aktService.Opcije)
	server.SetPrijave(prijavaService)
	prijaveGresaka := service.NewPrijavaGreskeService(repository.NewPrijavaGreskeRepository(database, recorder), imeCvora(node))
	server.SetPrijaveGresaka(prijaveGresaka)
	// Propisi; dohvaća ih samo ovo računalo, kad globalni administrator učita propis
	propisiService := service.NewPropisiService(repository.NewPropisiRepository(database, recorder), propisi.NoviDohvat(javnivodostaji.JavniKlijent(30*time.Second)))
	server.SetPropisi(propisiService)
	// e-pošta o novoj prijavi ide u pozadini; zaustavlja se prije zatvaranja baze
	defer prijaveGresaka.PokreniPoruke(ctx, drugiKorak, func() string { return cfg.JavnaAdresa })()
	// slika zaslona briše se 30 dana nakon što je prijava riješena
	defer prijaveGresaka.PokreniCiscenjeSlika(ctx)()
	// primljeni sadržaj kojem je istekao rok otpušta se, a višak datoteka miče
	go pospremajSadrzaj(func() bool { time.Sleep(pospremanjeSadrzajaSvakih); return true }, peersService.OtpustiStare, spremiste)
	// izvorne fotografije s terena brišu se nakon roka iz opcija; PDF ih nosi trajno
	go brisiStareFotografije(syncCtx, aktService, prijavaService, razmakBrisanjaFotografija)
	potpisService := service.NewPotpisService(repository.NewPotpisRepository(database, recorder), userService, node.ID, node.PrivateKey(), authService.CheckPassword)
	if err := potpisService.Pokreni(context.Background()); err != nil {
		log.Printf("izdavatelj potpisa nije spreman, novi potpisni ključevi se ne izdaju: %v", err)
	}
	// i bez izdavatelja: osoba koja ključ ima ne smije predati list bez potpisa
	server.SetPotpis(potpisService)
	zid := service.NewZidService(recorder, journalRepo, sectionRepo, mtsRepo, userRepo, stationRepo, episodeRepo)
	postaviZid(zid, aktService, prijavaService, journalService)
	// karta bez interneta stiže razmjenom u dijelovima; dok traje obrana,
	// samo u lokalnoj mreži. Prijenos se prijavi razmjeni prije Serve,
	// Announce, RunAutoSync i weba.
	if err := prijaviKartu(server, peersService, *dbPath, zid.ObranaTraje); err != nil {
		log.Fatal(err)
	}
	server.SetZid(zid)
	server.SetKarta(cfg.Karta.Plocice, cfg.Karta.Zasluge, cfg.Karta.NajviseZ)
	if len(cfg.Web.PouzdaniPosrednici) > 0 || cfg.Web.ZaglavljeKlijenta != "" { // prazan popis = zadane mreže
		posrednici, err := web.NoviPosrednici(cfg.Web.PouzdaniPosrednici, cfg.Web.ZaglavljeKlijenta)
		if err != nil {
			log.Fatalf("gocop.toml [web]: %v", err)
		}
		server.SetPosrednici(posrednici)
	}
	server.SetJavnaAdresa(cfg.JavnaAdresa)
	server.SetLokalnaImena(cfg.Web.LokalnaImena)
	postaviTailscale(server, cfg)
	server.SetKljucPostave(kljucPostave(z.podPostavom, os.Getenv, os.Unsetenv))
	server.SetPocetneLozinke(pocetneLozinke, rokPopisaLozinki(database, pocetneLozinke), nakonPopisaLozinki(database, upisiPunjenje))
	// prijava otvorena starom zajedničkom lozinkom prestaje pri prvom zahtjevu
	authService.SetZakljucanaLozinka(server.StaraLozinkaZakljucava)
	// ponovno pokretanje iz Administracije (postavke čvora niže, uz putanje)
	ponovno := make(chan struct{}, 1)
	server.SetPonovnoPokretanje(nacinRada(z.podPostavom, os.Getenv, postojiDatoteka, os.Getppid()), zatraziPonovno(ponovno))
	skenovi := cfg.Skenovi
	if skenovi == "" {
		skenovi = filepath.Join(filepath.Dir(*dbPath), "skenovi")
	}
	server.SetSkenovi(filepath.Join(skenovi, "prijave"))

	// Hidrološka arhiva stoji uz bazu, kao zasebna datoteka. Smije je ne biti:
	// čvor koji je nije preuzeo radi bez povijesnih nizova, a ne pada.
	prognozePut := filepath.Join(filepath.Dir(*dbPath), "prognoze.db")

	arhivaPut := cfg.Arhiva
	if arhivaPut == "" {
		arhivaPut = filepath.Join(filepath.Dir(*dbPath), "vodostaji.db")
	}
	server.SetPodaciDir(z.podaci)
	server.SetPaketiDir(z.paketi)
	// postavke iz gocop.toml u Administraciji, s putanjama koje čvor stvarno koristi
	postavkeCvora := postavkeZaPosluzitelj(cfg, cfgFrom, z, map[string]string{
		"db": *dbPath, "arhiva": arhivaPut, "skenovi": skenovi, "podaci": z.podaci, "pakete": z.paketi})
	server.SetPostavkeCvora(postavkeCvora)
	javiMapeArhive(postavkeCvora, z.podaci, z.paketi, log.Printf)
	server.SetArhivaPut(arhivaPut)
	if arhiva := otvoriArhivuNaPokretanju(arhivaPut, log.Printf); arhiva != nil {
		defer arhiva.Close()
		server.SetArhiva(arhiva)
	}
	mjerilo.korak("postavke poslužitelja i arhiva vodostaja")
	// javna očitanja obrisana iz baze jer ih drži arhiva čitaju se iz arhive
	readingRepo.PostaviJavnaIzArhive(server.Arhiva, svjeza.IzvoriUzivo)

	// Sinkronizacija: prima razmjene, odgovara na probe s lokalne mreže,
	// povremeno sam nazove poznate čvorove
	razmjenaArh = novaRazmjenaArhive(database, recorder, spremiste, server, peersService, arhivaPut, z.paketi)
	server.SetKazaloArhive(razmjenaArh.uKazalu)
	go razmjenaArh.vrti(syncCtx)
	var pbRazmjena *sql.DB // baza prognoza, za pločicu razmjene; postavlja se niže
	// slobodno mjesto na diskovima čvora; malo mjesta javlja pločica razmjene
	// i e-pošta osobama koje su ovdje spremile lozinku sandučića
	nadzorDiska := pokreniNadzorDiska(syncCtx, *dbPath, arhivaPut, z.podaci, z.paketi,
		func() string { return imeCvora(peersService.Node()) }, aktService.ObavijestiSanducima)
	server.SetRazmjena(func(ctx context.Context) web.RazmjenaStanje {
		st := stanjeRazmjene(ctx, peersService, recorder, spremiste, razmjenaArh, pbRazmjena, nadzorDiska)
		st.Upozorenja = append(st.Upozorenja, upozorenjeUprave(ctx, database, st.Cvorovi)...)
		return st
	})
	if *syncPort > 0 {
		go func() {
			if err := peersService.Serve(syncCtx); err != nil {
				log.Printf("Razmjena s čvorovima nije dostupna: %v", err)
			}
		}()
	}
	if *discoveryPort > 0 {
		go func() {
			if err := pronalazenjeNaLAN(syncCtx, peersService); err != nil {
				log.Printf("Pronalaženje na lokalnoj mreži nije dostupno: %v", err)
			}
		}()
	}
	go peersService.RunAutoSync(syncCtx, *autoSync)

	// Javni vodostaji: svaki sat u istoj minuti preuzmi očitanja letvi koje
	// su povezane s javnim izvorom i označene za preuzimanje. Bez interneta
	// samo javi grešku na letvi i pokuša idući sat.
	javniUvoznik := javnivodostaji.NoviUvoznik(repository.NewJavniSpremiste(database, readingRepo), log.Printf)
	// Prag lažnog skoka po letvi, iz arhive; isti vrijedi pri preuzimanju i
	// u prognozi (Odluke (25. 10. 2026.)). Bez arhive vrijedi zadani prag.
	pragovi := pragoviSkoka(arhivaPut)
	javniUvoznik.Prag = pragovi.Za
	// Protok iz naše krivulje kad izvor da samo vodostaj (Hrvatske vode od
	// 6. 11. 2026. na novim brojevima postaja).
	javniUvoznik.Krivulje = krivuljeLetvi(arhivaPut)
	// Kvar mjerila (zaglavljen ili odskočen uređaj) prepoznaje se iz
	// očitanja ovog čvora uz svojstva iz arhive; isto vide stranica letve i
	// prognoza (Odluke (25. 10. 2026.)).
	kvarovi := kvaroviMjerila(*dbPath, arhivaPut, pragovi)
	server.SetKvaroviMjerila(kvarovi)
	// Akt, izvješće u 07:00 i list dnevnika COP-a ne upisuju sami vrijednost
	// uređaja u kvaru (Odluke (23. 12. 2026.)). Isto pravilo daje stadij
	// letve na naslovnoj, popisu letava, stranici letve, zidu i izvješću letve.
	kvarRepo := repository.NewKvarUredjajaRepository(database, recorder)
	provjeraKvara := spojiProvjeruKvara(kvarovi, kvarRepo, readingRepo,
		primateljiKvara{akt: aktService, izvjesca: izvjescaService, dnevnik: journalService, server: server, zid: zid})
	// Vrijednost s izvora više od 100 cm iznad najvišeg zabilježenog
	// vodostaja i najvišeg praga obrane letve ne upisuje se; ista granica
	// vrijedi i u prognozi.
	javniUvoznik.Granica = kvarovi.GornjaGranica
	// Iz sati kvara ne izvodi se ispravak po ručnom očitanju; računalo bez
	// arhive ne mijenja već upisane sate.
	javniUvoznik.Kvarovi = kvaroviZaIspravak(sitoIspravka(*dbPath, pragovi, kvarovi))
	javniUvoznik.ImaArhivu = imaDatotekuArhive(arhivaPut)
	// Što prognoza ne uzima kao mjerenje (lažni skok, vrijednost iznad
	// granice letve, kvar koji potvrđuje susjedna letva), ne uzima ni
	// stranica Prognoze kad sama čita očitanja.
	cekanje := spojiSita(server, readingRepo, *dbPath, pragovi, kvarovi)
	go potrosnja.Radi(syncCtx, potrosnja.KvaroviMjerila, func(ctx context.Context) { pripremiKvarove(ctx, kvarovi) })
	go prebrojiOcitanja(syncCtx, readingRepo)
	// procesor zadnjih 10 minuta za stranicu Potrošnja resursa
	go potrosnja.Uzorkuj(syncCtx)
	// snimke po poslovima u mapi potrosnja uz bazu; ne idu razmjenom. Pri
	// gašenju se snimka u tijeku zaustavi i spremi.
	snimac := potrosnja.NoviSnimac(filepath.Join(filepath.Dir(*dbPath), "potrosnja"),
		func() string { return imeCvora(peersService.Node()) }, punaVerzija())
	server.SetSnimacPotrosnje(snimac)
	defer snimac.Zaustavi()
	// sloj alata pomoćnika (sjemenke.db uz bazu); izlazi na /mcp. Slaže se
	// tek uz kvar mjerila, jer ga get_station javlja kao stranica letve.
	// Prognoze, kišu, snijeg, povijest letve (arhiva) i uzdužni profil alati
	// čitaju s poslužitelja pri pozivu: baza prognoza otvara se niže
	// (postaviCitacPrognoza), a kiša i snijeg u pokreniPrognozu.
	pomocnikCvora := pokreniPomocnika(*dbPath, database, izvoriPomocnika{moduli: moduleService, ustroj: orgService,
		letve: stationService, ocitanja: readingService, odbacene: readingService, kvarovi: kvarovi, prognoze: server.PrognozePomocnika(),
		stadij: provjeraKvara, uzKvar: func(ctx context.Context, l []models.GaugeSummary) []models.GaugeSummary {
			return readingService.UzKvar(ctx, provjeraKvara, l, nil)
		},
		registri: pomocnik.IzvoriRegistara{Dionice: sectionService, Teritorij: territoryService, Objekti: structureService,
			Vode: watercourseService, Letve: stationService, Ocitanja: readingService, Obrana: aktService, Epizode: episodeService,
			Imenik: userService, Zid: zid, Ustroj: orgService, Rukovodstvo: orgService, Moduli: moduleService,
			Granice: server.GranicePomocnika()},
		povijest: server.PovijestPomocnika(), arhiva: nizoviServera(server), oznake: kvarRepo, krajnosti: server.KrajnostiPomocnika(), profili: server.PrognozePomocnika(), propisi: propisiService,
		racunalo: pomocnik.IzvoriRacunala{Razmjena: peersService, ZadnjeIzdanje: zadnjeIzdanjeServera(server),
			Dnevnik: filepath.Join(filepath.Dir(*dbPath), "gocop.log")},
		prijave: prijaveGresaka,
		upis: pomocnik.IzvoriUpisa{Letve: stationService, Vode: watercourseService, Uredjivanje: stationService,
			VodaLetve: watercourseService, Tok: watercourseService, Dnevnici: journalService, Ustroj: orgService,
			Ocitanja: readingService, Ispravak: readingRepo, Podrijetla: podrijetlaPreuzetih()}}, punaVerzija())
	defer pomocnikCvora.Zatvori() //nolint:errcheck // sjemenke.db se slaže iznova pri svakom pokretanju
	server.SetPomocnik(pomocnikCvora.Web())
	javniUvoznik.Preuzima = func() bool { return ulogecvora.Preuzima(peersService) }
	javniUvoznik.Minuta = minutaPreuzimanja(cfg, log.Printf)
	javniUvoznik.Biljeg = filepath.Join(filepath.Dir(*dbPath), biljegPreuzimanja)
	nazivCvora := node.Name
	if nazivCvora == "" {
		nazivCvora = node.ID
	}

	// Prognoza se obnavlja čim stignu novi vodostaji (satni krug uz javne
	// vodostaje); bez baze prognoza poslužitelj radi bez prognoze.
	pbRazmjena = pokreniPrognozu(ovisnostiPrognoze{
		baza: database, knjiga: recorder, mreza: peersService, cvor: node, posluzitelj: server,
		uvoznik: javniUvoznik, razmjenaArh: razmjenaArh, ctx: syncCtx,
		dbPath: *dbPath, prognozePut: prognozePut, arhivaPut: arhivaPut, pragovi: pragovi, kvarovi: kvarovi, granica: kvarovi.GornjaGranica,
		strogo: plato.Strogo{P: kvarovi},
		podaci: z.podaci, nazivCvora: nazivCvora,
		ulogePostavljene: ulogePostavljene, ulogeErr: ulogeErr,
		obrana:  obranaUAktima(zid.ObranaTraje, aktService.StanjaSektora, aktService.Get),
		cekanje: cekanje,
	})
	mjerilo.korak("razmjena arhive, nadzor diska i priprema prognoze")
	go pokreniBrisanjeJavnih(syncCtx, &brisanjeJavnih{zaboravi: readingRepo.ZaboraviJavna,
		obrana: obranaUAktima(zid.ObranaTraje, aktService.StanjaSektora, aktService.Get),
		pamti:  novoPamcenjeDana(database, posaoBrisanjeJavnih)})
	// Čitač prognoza dolazi tek sad: veza samo za čitanje bazu koje nema ne
	// otvori, a pokreniPrognozu je napravi.
	postaviCitacPrognoza(server, prognozePut)
	// Letve na Geolux HydroViewu traže prijavu. Račun stoji na ovom čvoru,
	// šifriran ključem čvora, i traži se pri svakom preuzimanju — tako
	// promjena lozinke odmah vrijedi, bez ponovnog pokretanja. Letva može
	// imati svoj račun; kad nema, vrijedi račun čvora.
	hidroviewKljuc := hidroview.Kljuc(node.PrivateKey().Seed())
	javniUvoznik.PostaviHidroViewRacun(hidroViewRacun(database, repository.NewHidroViewRepository(database), hidroviewKljuc))
	// mletva.voda.hr, zatvorena mobilna stranica Hrvatskih voda, ima jedan
	// račun čvora za sve postaje: ondje su istjecanja hidroelektrana na Dravi.
	// Lozinka se zaključava istim ključem kao HydroView.
	javniUvoznik.PostaviMLetvaRacun(racunSustava(repository.NewRacuniSustavaRepository(database), hidroviewKljuc, mletva.Podrijetlo))
	server.SetJavniUvoz(javniUvoznik)
	server.SetHidroViewKljuc(hidroviewKljuc)
	u := ulogecvora.Trenutne(peersService)
	log.Printf("Uloge čvora: vodostaje s izvora %s, prognozu %s; krug svaki sat u :%02d", map[bool]string{true: "preuzima", false: "ne preuzima (stižu razmjenom)"}[u.Preuzima],
		map[bool]string{true: "izdaje", false: "ne izdaje (stiže razmjenom)"}[u.Izdaje], javniUvoznik.Minuta)
	go javniUvoznik.Pokreni(syncCtx)
	log.Printf("Čvor %s (ključ %.12s…) — razmjena :%d, uparivanje :%d, pronalaženje :%d",
		node.ID, node.PublicKey(), *syncPort, *pairPort, *discoveryPort)
	log.Print(opisMreze(peersService.NetworkInfo()))

	// WEB sync: UDP utičnica i provjera mreže kreću u pozadini kad web
	// sluša; zaustavljanje ide prije gašenja razmjene i baze
	defer pokreniPovezivost(syncCtx, cfg.Povezivost, filepath.Dir(*dbPath), peersService, server, log.Printf)()

	// Graceful shutdown
	stop := make(chan os.Signal, 1)
	server.JaviPostavljanje(*addr)
	go potrosnja.Radi(syncCtx, potrosnja.ProvjeraStareLozinke, server.PregledajStareLozinke)
	if z.podPostavom {
		// Windows nema SIGTERM, pa Postava čvor gasi zatvaranjem cijevi na
		// standardnom ulazu. Zatvori se i kad Postava padne, pa čvor ne
		// ostane siroče.
		go cekajZatvaranjeUlaza(ulaz, stop)
	}

	mjerilo.korak("ostalo prije slušanja")
	go mjerilo.cekajSlusanje(syncCtx, server.Slusa())
	go func() {
		log.Printf("Poslužitelj spreman na %s", adresaUPregledniku(*addr))
		log.Printf("Prijava korisničkim imenom iz imenika; privremena lozinka se mijenja pri prvoj prijavi")
		err := server.Start()
		if err != nil && err != http.ErrServerClosed && *addr == ":80" {
			// Port 80 na Linuxu i macOS-u traži administratorska prava; radije
			// raditi na 8080 nego ne raditi uopće — uz jasnu poruku.
			log.Printf("Port 80 nije dostupan (%v) — prelazim na :8080. Za port 80 pokreni s administratorskim pravima ili dodijeli pravo binaryju.", err)
			*addr = ":8080"
			server.SetAddr(*addr)
			log.Printf("Poslužitelj spreman na %s", adresaUPregledniku(*addr))
			err = server.Start()
		}
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("Greška web poslužitelja: %v", err)
		}
	}()

	kod := cekajKraj(ctx, stop, ponovno)
	fmt.Println("\nZaustavljanje goCOP poslužitelja...")
	// web se gasi prije razmjene i baze (odgođeni koraci gore), da zahtjevi
	// u tijeku završe prije nego što se baza zatvori. Zahtjev koji ne završi
	// u roku i ne prati svoj kontekst može i dalje raditi; to se upiše u
	// dnevnik.
	ugasiWeb(server, web.RokGasenja)
	stopSync()
	time.Sleep(500 * time.Millisecond)
	fmt.Println("goCOP poslužitelj ugašen.")
	return kod
}

// opisMreze je redak dnevnika pri pokretanju: u kojoj je mreži čvor i smije
// li primati članove
func opisMreze(net *peers.Network) string {
	switch {
	case net == nil:
		return "Računalo još nije ni u jednoj mreži — osnuj je na stranici Ovo računalo i mreža ili neka te primi nositelj ključa mreže ili ovlašteni primatelj"
	case net.DrziKljuc:
		return fmt.Sprintf("Mreža %q — ovo računalo drži ključ mreže i može primati članove", net.Name)
	case net.CanAdmit:
		return fmt.Sprintf("Mreža %q — ovlašteni primatelj: ovo računalo može primati članove", net.Name)
	}
	return fmt.Sprintf("Mreža %q — član", net.Name)
}

// supportContact prenosi kontakt iz postavki čvora na stranicu prijave
func supportContact(cfg config.Config) web.SupportContact {
	return web.SupportContact{
		Center: cfg.Support.Center, CenterPhone: cfg.Support.CenterPhone, CenterLink: web.TelLink(cfg.Support.CenterPhone),
	}
}

// splitList čita popis odvojen zarezom iz zastavice
func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// splitPairs čita "stupac=sifra,stupac=sifra" iz zastavice
func splitPairs(s string) map[string]string {
	out := map[string]string{}
	for _, p := range splitList(s) {
		if k, v, ok := strings.Cut(p, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// postaviRazmjenu prenosi postavke iz [sync] u razmjenu: prati li čvor sve,
// smije li razmjena koristiti Tailscale ([sync] tailscale = false: radi
// kao da Tailscalea nema) i ime protokola mreže. Poziva se prije Serve i
// Announce, koji rade pod imenom zadanim u tom trenutku. Uz to zadaje
// pravilo za ime računala u zahtjevu za primanje na daljinu: isto ono
// koje vrijedi za ime ovog čvora (imecvora.Provjeri), i naše vrijeme za
// datume u dnevniku razmjene.
func postaviRazmjenu(s *peers.Service, cfg config.Config) {
	s.SetWantsAll(cfg.Sync.All)
	s.PostaviTailscale(cfg.Sync.Tailscale)
	s.PostaviProtokol(cfg.Sync.Protokol)
	s.PostaviPraviloImena(imecvora.Provjeri)
	s.PostaviZapisIshoda(razmjenarijecima.ZapisiIshod)
	s.PostaviZonuDnevnika(models.Zagreb)
}

// postaviPrimanjeUMrezu zadaje razmjeni što radi kad računalo uđe u mrežu
// koja je postojala i prije: odbaci oznake prvog punjenja, jer djelatnike i
// organizaciju tada daje mreža, a verzije iz datoteka uz bazu bile bi
// novije od svega u njoj i vratile bi stanje iz datoteka na sva računala
// (db.OdbaciPunjenjePriPrimanju, Odluke (26. 11. 2026.))
func postaviPrimanjeUMrezu(s *peers.Service) {
	s.PostaviPriPrimanjuUMrezu(db.OdbaciPunjenjePriPrimanju)
}

// postaviOgraduPrihvata daje razmjeni goCOP-ovu ogradu povijesti
// očitanja: koje tuđe verzije prima (repository.KeepVersion), kad je
// pravilo čuvanja promijenjeno (granica odbijenih) i pravilo čuvanja po
// kojem i nakon ponovnog pokretanja zna da je prošireno (rupe u nizu). Pri
// prvom pokretanju s ogradom jednom zapiše da za tuđa očitanja ispod svoje
// granice ne jamči. Bez pravila razmjena nema ograde ni zapisa pravila.
func postaviOgraduPrihvata(s *peers.Service) {
	s.Accept(repository.KeepVersion)
	s.PostaviStanjePrihvata(repository.StanjeOgradePovijesti)
	s.PostaviPraviloPrihvata(pravilocuvanja.Novo(repository.PraviloCuvanjaOcitanja, repository.StanjeOgradePovijesti))
	s.PripremiRupe(context.Background())
}

// prijaviBrisanje prijavljuje razmjeni goCOP-ove korake brisanja kanala:
// koje tablice pripadaju kanalu i koji njihovi redci ostaju jer su nastali
// na ovom računalu (brisanjekanala)
func prijaviBrisanje(s *peers.Service) error {
	return brisanjekanala.Prijavi(s)
}

// ucitajObrisanaOcitanja: javna očitanja obrisana jer ih drži arhiva ne
// vraćaju se razmjenom, obnovom površine ni uvozom
func ucitajObrisanaOcitanja(ctx context.Context, baza *sql.DB) {
	if err := repository.UcitajZaboravljeno(ctx, baza); err != nil {
		log.Printf("Vodostaji: obrisana javna očitanja nisu pročitana: %v", err)
	}
}

// prijaviPotvrdePrava prijavljuje razmjeni potvrde prava. Odluka potpisana
// ključem mreže tada vrijedi čim stigne, i kad verzija koja je nosi ne može u
// knjigu (repository.ProvjeraPotvrde).
func prijaviPotvrdePrava(s *peers.Service, baza *sql.DB) error {
	return s.PrijaviSamostalne(repository.EntityPotvrdePrava, repository.ProvjeraPotvrde(baza))
}

// potpisStanjaPrava potpisuje stanje prava ključem mreže, kad ga ovo
// računalo drži (repository.PotpisiStanjePrava), i javlja ishod u dnevnik
func potpisStanjaPrava(baza *sql.DB, rec *ledger.Recorder, potpis repository.PotpisMreze) func(context.Context) {
	return func(ctx context.Context) {
		zabiljeziPotpisStanja(repository.PotpisiStanjePrava(ctx, baza, rec, potpis))
	}
}

// upisiPunjenjeUKnjigu upisuje u knjigu verzija djelatnike i organizaciju
// iz prvog punjenja (repository.UpisiPunjenje). Greška ide samo u dnevnik:
// čvor radi i bez toga, a upis se ponovi pri sljedećem pokretanju.
func upisiPunjenjeUKnjigu(ctx context.Context, upisi func(context.Context) (int, error)) {
	n, err := upisi(ctx)
	switch {
	case err != nil:
		log.Printf("Djelatnici i organizacija iz prvog punjenja nisu upisani za razmjenu (%v); pokušava se pri sljedećem pokretanju", err)
	case n > 0:
		log.Printf("Prvo punjenje: %d zapisa djelatnika i organizacije upisano je za razmjenu s drugim računalima", n)
	}
}

// nakonKljucaMreze je ono što se radi kad računalo dobije ključ mreže
// (osnuje mrežu ili učita kopiju ključa): djelatnike i organizaciju iz
// prvog punjenja upiše u knjigu, pa potpiše stanje prava
func nakonKljucaMreze(upisi func(context.Context) (int, error), potpisi func(context.Context)) func(context.Context) {
	return func(ctx context.Context) {
		upisiPunjenjeUKnjigu(ctx, upisi)
		potpisi(ctx)
	}
}

// nakonPopisaLozinki briše popis početnih lozinki iz baze kad je preuzet ili
// mu je prošao rok, pa račune s njega upiše u knjigu verzija. Greška upisa
// ide samo u dnevnik i ne vraća se: preuzimanje popisa ne smije pasti zbog
// nje, a upis se ponovi pri sljedećem pokretanju.
func nakonPopisaLozinki(database *sql.DB, upisi func(context.Context) (int, error)) func() error {
	return func() error {
		if err := db.PocetneLozinkePreuzete(database); err != nil {
			return err
		}
		upisiPunjenjeUKnjigu(context.Background(), upisi)
		return nil
	}
}

// zabiljeziPotpisStanja upisuje u dnevnik koliko je potvrda stanja prava
// potpisano, ili zašto nisu
func zabiljeziPotpisStanja(n int, err error) {
	if err != nil {
		log.Printf("razmjena: potvrde stanja prava ključem mreže nisu sve potpisane: %v", err)
	}
	if n > 0 {
		log.Printf("razmjena: potpisano %d potvrda stanja prava ključem mreže", n)
	}
}

// otvoriArhivuNaPokretanju otvara arhivu pri pokretanju programa. „Nije
// pronađena” bilježi se samo kad datoteke nema; oštećena ili zauzeta arhiva
// ide u dnevnik s razlogom, a program se svejedno pokreće.
func otvoriArhivuNaPokretanju(arhivaPut string, logf func(string, ...any)) *repository.ArhivaRepository {
	arhiva, err := repository.OpenArhiva(arhivaPut)
	if err != nil {
		logf("Arhiva vodostaja ne da se otvoriti (%s): %v", arhivaPut, err)
		return nil
	}
	if arhiva == nil {
		logf("Arhiva vodostaja nije pronađena (%s) — letve rade bez povijesti; paket se može učitati", arhivaPut)
		return nil
	}
	logf("Arhiva vodostaja: %s", arhivaPut)
	return arhiva
}
