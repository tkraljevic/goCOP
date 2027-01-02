package web

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"math"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gocop/internal/arhiva"
	gocopdb "gocop/internal/db"
	"gocop/internal/dhmz"
	"gocop/internal/hydro"
	"gocop/internal/javnivodostaji"
	"gocop/internal/kisomjeri"
	"gocop/internal/led"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/obracun"
	"gocop/internal/peers"
	"gocop/internal/poslovi"
	"gocop/internal/potrosnja"
	"gocop/internal/pretplate"
	"gocop/internal/prognoza"
	"gocop/internal/razmjena"
	"gocop/internal/razmjenarijecima"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/snijeg"
	"gocop/internal/ulogecvora"
	"gocop/internal/vektorskakarta"
	webassets "gocop/web"

	"github.com/google/uuid"
)

type contextKey string

const (
	contextKeyUser        contextKey = "current_user"
	contextKeyPerms       contextKey = "current_perms"
	contextKeyRealUsr     contextKey = "real_user"    // prijavljeni administrator
	contextKeyViewing     contextKey = "viewing_as"   // gleda li se tuđim očima
	contextKeyUpisiTudjim contextKey = "upisi_tudjim" // smiju li se u tom pogledu i upisi
	contextKeySession     contextKey = "session_id"
	contextKeyModules     contextKey = "modules"
)

// KartaPostavke je izvor pločica za kartu. Prazan predložak URL-a znači da se
// karta ne prikazuje.
type KartaPostavke struct {
	Plocice  string
	Zasluge  string
	NajviseZ int
}

// Ima javlja može li se karta uopće nacrtati.
func (k KartaPostavke) Ima() bool { return k.Plocice != "" }

type Server struct {
	prijaveGresaka *service.PrijavaGreskeService // prijave grešaka i prijedlozi s kukca u gornjoj traci
	propisi        *service.PropisiService       // Dokumenti › Propisi, propisi_rute.go
	pomocnik       Pomocnik                      // vrata /mcp i ključevi pomoćnika, pomocnik_mcp.go
	ogranicenjeMCP *ogranicenjeUpita             // granica upita na /mcp, po korisniku
	odbijeniMCP    *ogranicenjeUpita             // odbijeni ključevi na /mcp, po adresi

	stareLozinke *stareLozinke                                     // računi sa starom zajedničkom lozinkom, stare_lozinke.go
	postavljanje *PostavljanjeHandler                              // stranica Postavljanje svježeg čvora
	posrednici   *Posrednici                                       // pouzdani posrednici (tunel); nil = zadani, klijent.go
	tailscale    *tailscaleVeze                                    // veze na Tailscale adresu ovog računala; nil = zadano, tailscale.go
	javni        *javnivodostaji.Uvoznik                           // preuzimanje javnih vodostaja; prazno kad nije uključeno
	kvarovi      KvaroviMjerila                                    // kvar mjerila letve; nil kad se ne provjerava
	stadijKvara  *service.ProvjeraKvara                            // stadij letve uz kvar mjernog uređaja; nil bez provjere
	sito         SitoOcitanja                                      // očitanja koja prognoza ne uzima; nil kad se ne provjerava
	sitoIzvoza   SitoIzvoza                                        // sito izvoza izdanja, čeka učenje letve; nil kad se ne provjerava
	pricuvno     func(ctx context.Context) prognoza.PricuvniPodaci // pričuvni Excel prognoze
	// ključ kojim se zaključavaju lozinke za Geolux HydroView; izveden iz
	// ključa čvora, pa lozinka vrijedi samo na ovom računalu
	hidroviewKljuc []byte
	// pripremaModela namješta lanac prognoze iz arhive; postavlja je main,
	// koji drži otvorene baze prognoza i arhive.
	pripremaModela PripremaModela
	// urednikModela sprema nacrte modela prognoze; postavlja ga main
	urednikModela UrednikModela
	akti          *service.AktService // rješenja i obavijesti o stupnju obrane
	vodocuvar     *service.VodocuvarService
	potpis        *service.PotpisService  // elektronički potpisi osoba
	prijave       *service.PrijavaService // prijave i obavijesti s terena
	drugiKorak    *service.DrugiKorak     // drugi korak prijave izvana (PIN); nil dok se ne postavi
	javnaAdresa   string                  // adresa programa izvana, za QR kodove; prazno dok je nema
	lokalnaImena  []string                // [web] lokalna_imena, malim slovima (ime_zahtjeva.go)
	postavke      *postavkeCvora          // gocop.toml ovog čvora; nil dok ga main ne da
	ponovno       ponovnoPokretanje       // tko podiže čvor kad izađe
	pokrenut      time.Time               // kad je ovaj poslužitelj napravljen
	dopustenje    dopustenjeIzdanja       // starije izdanje koje Postava smije postaviti; samo u memoriji
	kljucPostave  string                  // ključ za potpis dopuštenja, od Postave; prazan uz uslugu sustava
	slusa         chan struct{}           // zatvori se kad web prvi put sluša (Slusa)
	slusaJednom   sync.Once
	gasenje       gasenjeWeba     // Ugasi: slušalica, tokovi i zahtjevi u tijeku
	povezivost    povezivostCvora // WEB sync u ovom pokretanju; prazno dok ga main ne da
	signal        http.Handler    // rukovatelj sastajališta (F2b); nil dok ga nema
	skenoviDir    string          // mapa sa skenovima prijava iz ranije evidencije
	orgRepo       *repository.OrgRepository
	karta         KartaPostavke
	arhivaPut     string
	brojkeStanje  brojkeStanje  // brojke podataka za naslovnu, izbrojene najviše svakih pet minuta
	podaciDir     string        // stablo s izvornim datotekama; prazno na čvoru koji samo prima pakete
	paketiDir     string        // mapa u koju se izdaju .cop paketi i u kojoj stoji katalog
	kazaloArhive  arhiva.UMrezi // zadnje izdanje letve u kazalu knjige; nil = samo katalog
	poslovi       *poslovi.Registar
	// arhivaMu čuva pokazivač na čitača arhive. Gradnja, ugradnja i micanje
	// niza zamjenjuju ga iz pozadinske dretve posla, dok ga HTTP zahtjevi
	// čitaju — bez brave je to utrka, a zatvaranje starog čitača može srušiti
	// zahtjev koji ga još drži.
	arhivaMu           sync.RWMutex
	addr               string
	authService        *service.AuthService
	userService        *service.UserService
	sectionService     *service.SectionService
	territoryService   *service.TerritoryService
	stationService     *service.StationService
	watercourseService *service.WatercourseService
	structureService   *service.StructureService
	readingService     *service.ReadingService
	episodeService     *service.EpisodeService
	moduleService      *service.ModuleService
	maintenanceService *service.MaintenanceService
	journalService     *service.JournalService
	obracunService     *service.ObracunService  // postavke obračuna sati; nil dok se ne postavi
	izvjescaService    *service.IzvjescaService // dnevna izvješća; nil dok se ne postavi
	mtsService         *service.MtsService      // sredstva za obranu; nil dok se ne postavi
	kisomjeri          *service.KisomjerService // registar kvazi-kišomjera; nil dok se ne postavi
	kisMjerenja        *kisomjeri.Spremiste     // mjerenja stvarnih kišomjera i oborine s Open-Meteo; nil dok se ne postavi
	kisaSlivova        KisaSlivovaFunc          // kiša po slivovima za naslovnu; nil dok se ne postavi
	greskeKise         dnevnikGresaka           // ponovljene greške čitanja na kartici kiše po slivovima
	snijeg             *snijeg.Izvor            // snijeg na tlu u alpskim slivovima; nil dok se ne postavi
	led                *led.Izvor               // procjena leda na Dravi i Dunavu; nil dok se ne postavi
	prognozeH          *PrognozeHandler         // stranica Prognoze, i za alate pomoćnika; nil prije ruta
	stationsH          *StationsHandler         // stranice letve, i za povijest u alatima pomoćnika; nil prije ruta
	territoriesH       *TerritoriesHandler      // granice područja, i alatu get_geometry; nil prije ruta
	tjedna             func() StanjeTjedne      // tjedna priprema lanca; nil dok se ne postavi
	svjeza             func() SvjezaArhiva      // stanje svježe arhive za Izvore arhive; nil dok se ne postavi
	razmjena           RazmjenaFunc             // stanje razmjene za pločicu na naslovnoj
	vrijemeH           *VrijemeHandler          // vrijeme za mjesto osobe, i za karticu Naslovne
	znak               znakRazmjene             // oznaka razmjene u gornjoj traci, s predmemorijom (skoljka.go)
	dhmzKlijent        *dhmz.Klijent            // otvoreni podaci DHMZ-a za ploču na naslovnoj
	zidService         *service.ZidService      // zid događanja; nil dok se ne postavi
	snimacPotrosnje    *potrosnja.Snimac        // snimke na stranici Potrošnja resursa; nil dok se ne postavi
	orgService         *service.OrgService
	support            SupportContact
	followRepo         *repository.FollowRepository
	onFollowChange     func()
	peersService       *peers.Service
	pretplate          *pretplate.Tablica       // što računalo prati; postavlja SetPretplate
	prijenosKarte      *vektorskakarta.Prijenos // karta bez interneta; nil dok se ne postavi
	db                 *sql.DB
	dbPath             string
	arhiva             *repository.ArhivaRepository
	prognoze           *CitacPrognoza
	recorder           *ledger.Recorder
	sseBroker          *service.SSEBroker
	templates          map[string]*template.Template
	mux                *http.ServeMux
}

// templateFuncs su pomoćnici dostupni svim predlošcima. Stoje izvan NewServer
// da ih ispod istog krova može pozvati i test koji iscrtava stranicu.
// verzijaPrograma je izdanje programa za podnožje stranice; postavlja ga main.
var verzijaPrograma string

// JaviPostavljanje ispisuje u dnevnik kako postaviti svjež čvor, ili gdje
// preuzeti privremene lozinke računa iz imenika: s ovog računala bez koda,
// iz lokalne mreže s jednokratnim kodom. Same lozinke u dnevnik ne idu.
func (s *Server) JaviPostavljanje(addr string) {
	if s.postavljanje == nil {
		return
	}
	port := ""
	if _, p, err := net.SplitHostPort(addr); err == nil && p != "80" && p != "" {
		port = ":" + p
	}
	if s.postavljanje.Svjez() {
		log.Printf("Postavljanje: svjež čvor — na ovom računalu otvori http://localhost%s/postavljanje, a iz lokalne mreže http://<adresa ovog računala>%s/postavljanje?kod=%s", port, port, s.postavljanje.KodPostavljanja())
	}
	if n := s.postavljanje.CekaLozinki(); n > 0 {
		log.Printf("Postavljanje: %d računa iz imenika ima privremenu lozinku — popis se preuzima jednom, u 24 sata od prvog punjenja, na ovom računalu na http://localhost%s/postavljanje/lozinke, a iz lokalne mreže na http://<adresa ovog računala>%s/postavljanje/lozinke?kod=%s", n, port, port, s.postavljanje.KodPostavljanja())
	}
}

// SetPocetneLozinke predaje stranici Postavljanje privremene lozinke računa
// iz prvog punjenja, koje se jednom preuzimaju do roka; obrisi briše popis
// iz baze kad je preuzet ili kad mu prođe rok, da ga ponovno pokretanje više
// ne složi
func (s *Server) SetPocetneLozinke(popis []gocopdb.PocetnaLozinka, rok time.Time, obrisi func() error) {
	if s.postavljanje != nil {
		s.postavljanje.SetPocetneLozinke(popis, rok, obrisi)
	}
}

// SetVerzijaPrograma postavlja verziju koja se ispisuje u podnožju.
func SetVerzijaPrograma(v string) { verzijaPrograma = v }

func templateFuncs() template.FuncMap {
	return template.FuncMap{
		"basisLabel":    models.BasisLabel,
		"velicinaLabel": models.NazivVelicine,
		"kvaliteta":     models.QualityLabel,
		// apsolutna kota vodne plohe u prvom sustavu koji letva ima
		// int(v+0.5) je krivo za negativne brojeve: -109,0 je davalo -108, pa je
		// kota vode ispadala centimetar previsoka. Batina je negativna veći dio
		// godine, a greška se nije vidjela jer je i tablica računala drukčije.
		// Hrvatski broj uz imenicu: 1 vrijednost, 2 vrijednosti, 5 vrijednosti,
		// ali 11 vrijednosti i 21 vrijednost. Bez toga na stranici piše
		// "31 vrijednosti", što odmah bode oko.
		"uzBroj":          models.UzBrojHR,
		"vrstaDnevnika":   models.JournalKindLabel,
		"danTjedna":       danTjednaHR,
		"danKratko":       danKratko,
		"rasponDana":      rasponDana,
		"danNaZaslonu":    danNaZaslonu,
		"statika":         statickaAdresa,
		"granicaDatoteke": granicaDatoteke,
		"recenicePuta":    recenicePuta,
		"frazePuta":       frazePuta,
		// rok članstva ili ovlasti na Postavkama
		"opisRoka":   razmjenarijecima.OpisRoka,
		"oznakaRoka": razmjenarijecima.OznakaRoka,
		// svjeze daje oznaku za poveznicu na izvoz: svako učitavanje stranice
		// daje novu adresu, pa preglednik ne može dati staru spremljenu datoteku
		"svjeze":             func() int64 { return time.Now().Unix() },
		"osStacionaze":       models.OsStacionaze,
		"vrsteBiljeske":      func() []struct{ Vrsta, Naziv, Opis string } { return models.VrsteBiljeske },
		"jeVrstaBiljeske":    models.JeVrstaBiljeske,
		"ledenePojave":       func() []string { return models.LedenePojave },
		"nazivLeda":          models.NazivLeda,
		"vrstaBiljeskeNaziv": models.NazivVrsteBiljeske,
		// ogradeZaNiz spaja izdavačevu ogradu, koja stiže s paketom i stoji uz
		// sam niz, s vlastitima koje je upisao operater.
		"ogradeZaNiz": func(st models.Station, n models.HidroNiz) []models.Ograda {
			var out []models.Ograda
			if t := strings.TrimSpace(n.Napomena); t != "" {
				out = append(out, models.Ograda{Tekst: t, Izdavaceva: true})
			}
			for _, o := range st.OgradeNiza {
				if o.VrijediZa(n.Izvor, n.Velicina) {
					out = append(out, models.Ograda{Tekst: o.Tekst,
						Razdoblje: o.Razdoblje(), Raspon: o.Raspon()})
				}
			}
			return out
		},
		// zastarjelo javlja da očitanje nije stiglo onoliko dugo da to treba
		// primijetiti. Vrijeme već ispisuje ago; ovo je samo prosudba je li
		// predugo. Prag je dan: izvan obrane se očitava jednom dnevno, pa dulje
		// od toga znači propušten dan, a ne mirno stanje.
		"zastarjelo": func(t time.Time) bool {
			return !t.IsZero() && time.Since(t) > 24*time.Hour
		},
		"mjeseci":   func() []int { return []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12} },
		"mjesecIme": models.MjesecIme,
		// sati ispisuje trajanje kao h:mm, kako ga obrazac i čita
		"sati": func(d time.Duration) string {
			if d <= 0 {
				return "–"
			}
			return fmt.Sprintf("%d:%02d", int(d.Hours()), int(d.Minutes())%60)
		},
		"tendencija":    models.TendencijaNaziv,
		"stadijKratica": models.StadijKratica,
		"join":          strings.Join,
		"list":          func(s ...string) []string { return s },
		"seq": func(n int) []int {
			out := make([]int, n)
			for i := range out {
				out[i] = i
			}
			return out
		},
		"round": func(v float64) int { return int(math.Round(v)) },
		// Letva dolazi kao pokazivač sa stranice očitanja, a kao vrijednost s
		// historijata; isti se dio predloška iscrtava na obje.
		"kotaVode": func(letva any, cm float64) float64 {
			var st *models.Station
			switch v := letva.(type) {
			case *models.Station:
				st = v
			case models.Station:
				st = &v
			}
			if st == nil {
				return 0
			}
			// Zaokruživanje, ne odbacivanje decimala: vodostaj -108,95 cm se
			// prikazuje kao -109, pa i kota mora biti ona za -109. Odbacivanje
			// je davalo kotu za -108 i tablica se razilazila s karticom.
			k := st.Kote(int(math.Round(cm)))
			if len(k) == 0 {
				return 0
			}
			return k[0].Kota
		},
		// procjena protoka za jedno očitanje, po krivulji koja je tada
		// vrijedila. Prazno kad krivulje nema ili vodostaj izlazi iz nje —
		// izmišljen protok gori je od nikakvog.
		// Vodostaj dolazi kao *int s očitanja i kao float64 iz arhive; ista
		// procjena vrijedi za oba.
		"protokHR": func(krivulje []models.HQKrivulja, kad time.Time, vodostaj any) string {
			var cm *int
			switch v := vodostaj.(type) {
			case *int:
				cm = v
			case int:
				cm = &v
			case float64:
				n := int(math.Round(v))
				cm = &n
			}
			q, _ := protokIzKrivulje(krivulje, kad, cm)
			return q
		},
		"prosirenjeKrivulje": func() int { return models.ProsirenjeKrivuljeCm },
		"javnaAdresa":        javnivodostaji.AdresaPostaje,
		"flowMethod":         models.FlowMethodLabel,
		"opisProtoka":        models.OpisProtoka,
		"skupinaLabel":       models.SkupinaLabel,
		"redniBrojevi":       models.RedniBrojevi,
		"sluzbaLabel":        models.SluzbaLabel,
		"sluzbaKratko":       sluzbaKratko,
		"sazetakSluzbi":      sazetakSluzbi,
		"flowMethods":        func() []string { return models.FlowMethods },
		// je li procjena protoka produljenje krivulje preko umjerenog raspona
		"protokIzvan": func(krivulje []models.HQKrivulja, kad time.Time, vodostaj any) bool {
			var cm *int
			switch v := vodostaj.(type) {
			case *int:
				cm = v
			case int:
				cm = &v
			case float64:
				n := int(math.Round(v))
				cm = &n
			}
			_, izvan := protokIzKrivulje(krivulje, kad, cm)
			return izvan
		},
		// razmak za crtanje: širina umanjena za desni rub
		"sub": func(a, b int) int { return a - b },
		// datum iz arhive i elaborata u hrvatskom obliku, bez preloma usred
		"datumHR":          datumHRBezPreloma,
		"bezPrelomaDatuma": bezPrelomaDatuma,
		// ima li u sažetku ijedna preračunata krajnost, da se objasni znak ≈
		"imaPreracunatih": func(s []models.SazetakVelicine) bool {
			for _, v := range s {
				if v.ImaPreracunatih() {
					return true
				}
			}
			return false
		},
		// koliko korita ostaje iznad zadnjeg stupnja obrane — brojka zbog koje
		// se presjek i gleda. Prazno kad praga nema ili je već iznad obale.
		"nadObranom": func(st *models.Station, vrhCm int) int {
			if st == nil || !st.State.IsUsable() {
				return 0
			}
			if r := vrhCm - *st.State.Cm; r > 0 {
				return r
			}
			return 0
		},
		// razlika dviju vrijednosti, za prikaz koliko ispravak mijenja
		"sub2":  func(a, b float64) float64 { return a - b },
		"lower": strings.ToLower,
		// udio mjesečnog srednjaka u rasponu niza, za stupčić uz tablicu
		"mjesecUdio": func(v float64, p *models.HidroPregled) int {
			if p == nil || p.Max <= p.Min {
				return 0
			}
			u := int((v - p.Min) / (p.Max - p.Min) * 100)
			if u < 2 {
				return 2
			}
			if u > 100 {
				return 100
			}
			return u
		},
		"izvorLabel": models.NazivIzvora,
		"verzija":    func() string { return verzijaPrograma },
		"vrstaLabel": models.NazivVrste,
		"formatDate": func(t time.Time) string {
			if t.IsZero() {
				return "-"
			}
			return t.In(models.Zagreb).Format("02.01.2006 15:04")
		},
		"istekDuznosti":  istekDuznosti,
		"istekPrijasnje": istekPrijasnje,
		"formatDateShort": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return "Trajno"
			}
			return t.Format("02.01.2006")
		},
		"roleLabel": func(r any) string {
			switch v := r.(type) {
			case models.Role:
				return v.Label()
			case string:
				return models.Role(v).Label()
			}
			return ""
		},
		"orgLabel": func(o models.OrgType) string {
			return o.Label()
		},
		"derefString": func(s *string) string {
			if s == nil {
				return "-"
			}
			return *s
		},
		// json ugrađuje podatke u onclick atribut; predložak ih mora dobiti kao
		// ispravan JS literal, a ne kao escapirani tekst
		"json": func(v any) template.JS {
			data, err := json.Marshal(v)
			if err != nil {
				return template.JS("null")
			}
			return template.JS(data)
		},
		"qualityLabel":      models.QualityLabel,
		"bankLabel":         hydro.BankLabel,
		"muniType":          models.MunicipalityTypeLabel,
		"term":              func(key string) string { return models.Terms().Get(key) },
		"terml":             func(key string) string { return models.Terms().Lower(key) },
		"logo":              LogoURL,
		"temaCSS":           temaCSSAdresa,
		"postavkeKarte":     postavkeKarteZaStranicu,
		"ikonaVrste":        models.IkonaVrste,
		"imaVektorskuKartu": imaVektorskuKartu,
		"roleOptions":       roleOptions,
		"humanBytes":        humanBytes,
		"velicinaDatoteke":  func(n int) string { return velicinaDatoteke(int64(n)) },
		"km":                models.FormatKm,
		"navNaslov":         navNaslov,
		"navSkupina":        navSkupina,
		"sidroPomoci":       sidroPomoci,
		"inicijali":         inicijali,
		"derefTime": func(t *time.Time) time.Time {
			if t == nil {
				return time.Time{}
			}
			return *t
		},
		// Brojevi u sučelju: brojHR/brojHRf/brojHRd za prikaz (razdjelnik
		// tisućica i decimalni zarez), unos/unosD za polje obrasca (bez
		// tisućica). Sve je u brojevi.go, zajedno s čitanjem.
		"brojHR":  brojHR,
		"brojHRf": brojHRf,
		"brojHRd": brojHRd,
		// protok zaokružen kao u alatima (brojProtoka); prazno bez protoka
		"brojProtoka": protokUPredlosku,
		// pragovi letve u popisu postaja: „120 · 200 · 250 · —”
		"pragoviPopisa":  pragoviPopisa,
		"pragSJedinicom": func(cm int) string { return models.VodostajSPredznakom(cm, models.JeKota(cm)) },
		// „Nije ucrtano” na popisu vodotoka vodi na Kartu
		"kartaNeucrtaneVode": kartaNeucrtaneVode,
		// vrijednost iz pokazivača, za predloške koje zanima broj a ne oblik
		"deref": func(v *float64) float64 {
			if v == nil {
				return 0
			}
			return *v
		},
		"unos":        unos,
		"unosD":       unosD,
		"imaVodotok":  imaVodotok,
		"imaLetvu":    imaLetvu,
		"imaObjekt":   imaObjekt,
		"imaPodrucje": imaPodrucjeUIzboru,
		// dan izmjene zapisa kako ga pišu crteži: „4. 11. 2026.”
		"datumDana": func(t time.Time) string { return t.In(models.Zagreb).Format("2. 1. 2006.") },
		"derefFloat": func(f *float64, decimals int) string {
			if f == nil {
				return "-"
			}
			return strconv.FormatFloat(*f, 'f', decimals, 64)
		},
		// dionice sklanja broj dionica po hrvatskoj gramatici (1 dionica,
		// 2-4 dionice, 5+ dionica), uz iznimku za brojeve 11-14
		"postaje": func(n int) string {
			return fmt.Sprintf("%d %s", n, models.UzBrojHR(n, "letva", "letve", "letava"))
		},
		"dionice": func(n int) string {
			return fmt.Sprintf("%d %s", n, models.UzBrojHR(n, "dionica", "dionice", "dionica"))
		},
		"add":              func(a, b int) int { return a + b },
		"kolicina":         kolicinaHR,
		"smjeroviRada":     func() any { return models.SmjeroviRada },
		"kolicinaZnak":     kolicinaSaZnakom,
		"kolicinaPlain":    kolicinaPlain,
		"oblik":            models.OblikNaziv,
		"promet":           models.PrometNaziv,
		"strana":           models.StranaOznaka,
		"grupa":            models.GrupaNaziv,
		"vrijemeHR":        func(t time.Time) string { return t.In(models.Zagreb).Format("2.1.2006. 15:04") },
		"datumSatHR":       datumSatHR,
		"satHR":            func(t time.Time) string { return t.In(models.Zagreb).Format("15:04") },
		"structureKind":    models.StructureKindLabel,
		"registriObjekata": registriObjekataUIzborniku,
		"navObjekta":       navObjekta,
		"jeNavObjekta":     jeNavObjekta,
		"readingSource":    models.ReadingSourceLabel,
		"structureState":   models.StructureStateLabel,
		"gateLabel":        models.GateLabel,
		"natpisJedinice":   NatpisJedinice,
		"localTime":        func(t time.Time) time.Time { return t.In(models.Zagreb) },
		"vrijemeLista":     vrijemeLista,
		// Arhiva od sada drži pravi UTC, pa se pri ispisu pretvara u zagrebačko
		// vrijeme — isto kao operativna očitanja. Dežurni tako svugdje vidi sat
		// kakav pokazuje sat na zidu, bez obzira odakle podatak dolazi.
		"vrijemeNiza": func(t time.Time, satni bool) string {
			if t.IsZero() {
				return "—"
			}
			l := t.In(models.Zagreb)
			if satni {
				return l.Format("02.01.2006. 15:00")
			}
			return l.Format("02.01.2006.")
		},
		"intOf": func(i *int) int {
			if i == nil {
				return 0
			}
			return *i
		},
		"ago":             humanAgo,
		"agoSaSatom":      agoSaSatom,
		"agoVrh":          agoVrh,
		"journalKind":     models.JournalKindLabel,
		"maintenanceKind": models.MaintenanceKindLabel,
		"entryKind":       models.EntryKindLabel,
		"ratingLabel":     models.RatingLabel,
		"countsText":      models.CountsText,
		"countsZbroj":     models.CountsSum,
		"now":             func() time.Time { return time.Now().In(models.Zagreb) },
		// icon crta ikonu iz ugrađenog SVG sprajta (Lucide, ISC). Ikone su
		// dio binarne datoteke, pa izgledaju isto na svakom uređaju i rade
		// bez mreže — emoji su se crtali drukčije na svakom sustavu.
		"stavke": models.Stavke,
		"mjesecHR": func(t time.Time) string {
			return []string{"", "siječanj", "veljača", "ožujak", "travanj", "svibanj", "lipanj", "srpanj", "kolovoz", "rujan", "listopad", "studeni", "prosinac"}[t.Month()] + " " + t.Format("2006.")
		},
		"localDate": func(s string) string {
			if t, err := time.Parse("2006-01-02", s); err == nil {
				return t.Format("02.01.2006.")
			}
			return s
		},
		"vrstaPrijave": models.VrstaPrijaveLabel,
		"najviseSlika": func() int { return models.NajviseSlika },
		"icon": func(name string) template.HTML {
			return template.HTML(`<svg class="icon" aria-hidden="true"><use href="` +
				statickaAdresa("img/icons.svg") + `#` +
				template.HTMLEscapeString(name) + `"/></svg>`)
		},
		"thresholdInput": func(t models.Threshold) string {
			return t.ZaPolje()
		},
		"derefInt": func(i *int) string {
			if i == nil {
				return "-"
			}
			return fmt.Sprintf("%d", *i)
		},
		// websiteURL daje adresu spremnu za href. Zapisi upisani prije
		// provjere u servisu mogu biti bez sheme ("www.grad.hr"), a takva
		// bi poveznica vodila unutar goCOP-a; neispravna adresa vraća
		// prazno, pa se poveznica uopće ne iscrta.
		"websiteURL": func(raw string) string {
			site, ok := models.NormalizeWebsite(raw)
			if !ok {
				return ""
			}
			return site
		},
		// websiteLabel je ista adresa bez sheme i završne kose crte —
		// "https://www.darda.hr/" se na kartici čita kao "www.darda.hr"
		"websiteLabel": func(raw string) string {
			label := strings.TrimPrefix(strings.TrimPrefix(raw, "https://"), "http://")
			return strings.TrimSuffix(label, "/")
		},
		"renderMarkdown": renderMarkdownHTML,
	}
}

func NewServer(
	addr string,
	authService *service.AuthService,
	userService *service.UserService,
	sectionService *service.SectionService,
	territoryService *service.TerritoryService,
	stationService *service.StationService,
	watercourseService *service.WatercourseService,
	structureService *service.StructureService,
	readingService *service.ReadingService,
	episodeService *service.EpisodeService,
	moduleService *service.ModuleService,
	maintenanceService *service.MaintenanceService,
	journalService *service.JournalService,
	orgService *service.OrgService,
	support SupportContact,
	followRepo *repository.FollowRepository,
	onFollowChange func(),
	peersService *peers.Service,
	recorder *ledger.Recorder,
	sseBroker *service.SSEBroker,
) (*Server, error) {
	// Parsiranje HTML predložaka iz ugrađenog embed.FS
	tmplFuncs := templateFuncs()

	templates, err := ucitajPredloske(webassets.Files, tmplFuncs)
	if err != nil {
		return nil, err
	}

	s := &Server{
		addr:               addr,
		authService:        authService,
		userService:        userService,
		sectionService:     sectionService,
		territoryService:   territoryService,
		stationService:     stationService,
		watercourseService: watercourseService,
		structureService:   structureService,
		maintenanceService: maintenanceService,
		journalService:     journalService,
		orgService:         orgService,
		readingService:     readingService,
		episodeService:     episodeService,
		moduleService:      moduleService,
		support:            support,
		followRepo:         followRepo,
		onFollowChange:     onFollowChange,
		peersService:       peersService,
		recorder:           recorder,
		sseBroker:          sseBroker,
		templates:          templates,
		poslovi:            poslovi.NoviRegistar(),
		mux:                http.NewServeMux(),
		pokrenut:           time.Now(),
		slusa:              make(chan struct{}),
	}
	readingService.SetOznakeKvara(s.oznakeKvaraLetve)

	s.setupRoutes()
	return s, nil
}

// oznakeKvaraLetve su ručne oznake kvara mjernog uređaja letve, za
// krajnosti kartica; bez baze nema ih.
func (s *Server) oznakeKvaraLetve(ctx context.Context, letva string) ([]models.KvarUredjaja, error) {
	repo := s.oznakeKvara()
	if repo == nil {
		return nil, nil
	}
	return repo.ZaLetvu(ctx, letva)
}

func (s *Server) setupRoutes() {
	authH := NewAuthHandler(s.authService, s.templates["login.html"])
	s.stareLozinke = &stareLozinke{provjeri: s.authService.ImaStaruLozinku,
		disk: &ishodNaDisku{baza: func() *sql.DB { return s.db }, inacica: service.OznakaStareLozinke()}}
	authH.stareLozinke = s.stareLozinke
	authH.SetSupport(s.support)
	authH.SetAdminContact(s.userService.GlobalAdminContact)
	authH.SetKontaktPomoci(func() models.KontaktPomoci { return models.Terms().Pomoc })
	authH.SetDrugiKorak(func() *service.DrugiKorak { return s.drugiKorak }, s.templates["login_pin.html"])
	usersH := NewUsersHandler(s.userService, s.templates["users.html"])
	usersH.stareLozinke = s.racuniSaStaromLozinkom
	usersH.SetPageTemplates(s.templates["user_detail.html"], s.templates["user_form.html"], s.templates["duty_form.html"], s.templates["profile.html"])
	usersH.SetPlanovi(s.journalService.PlanoviOsobe)
	usersH.SetPotpisSlika(func(ctx context.Context, userID string) (bool, error) {
		if s.akti == nil {
			return false, nil
		}
		p, err := s.akti.PotpisSlika(ctx, userID)
		return p != nil, err
	})
	usersH.SetPosta(func(ctx context.Context, userID string) (string, time.Time) {
		if s.akti == nil {
			return "", time.Time{}
		}
		return s.akti.RacunPoste(ctx, userID)
	})
	dashH := NewDashboardHandler(s.userService, s.templates["dashboard.html"], s.templates["registri.html"])
	dashH.SetZid(func() *service.ZidService { return s.zidService }, func() *service.IzvjescaService { return s.izvjescaService }, func() *service.MtsService { return s.mtsService })
	dashH.SetVodocuvar(func() *service.VodocuvarService { return s.vodocuvar })
	dashH.SetIzvori(s.izvoriNaslovne())
	dogH := NewDogadjanjaHandler(func() *service.ZidService { return s.zidService }, s.userService, s.templates["dogadjanja.html"])
	s.mux.Handle("GET /dogadjanja", s.authMiddleware(http.HandlerFunc(dogH.ShowDogadjanja)))
	s.mux.Handle("GET /dogadjanja.xlsx", s.authMiddleware(http.HandlerFunc(dogH.IzvoziDogadjanja)))
	s.mux.Handle("POST /dogadjanja/obrisi", s.samoAdmin(http.HandlerFunc(dogH.HandleObrisi)))
	dogH.SetOpcije(s.opcije)
	sectionsH := NewSectionsHandler(s.sectionService, s.userService, s.templates["sections.html"])
	sectionsH.SetPageTemplates(s.templates["section_detail.html"], s.templates["section_form.html"], s.stationService, s.territoryService)
	sectionsH.episodeService = s.episodeService
	sectionsH.stanjeObrane = s.stanjeObraneDionice
	sectionsH.naloziNaDionici = s.journalService.NaloziNaDionici
	territoriesH := NewTerritoriesHandler(s.territoryService, s.templates["territories.html"])
	territoriesH.SetPageTemplates(s.templates["county_form.html"], s.templates["municipality_form.html"], s.templates["municipality_detail.html"])
	territoriesH.SetCountyTemplate(s.templates["county_detail.html"])
	territoriesH.SetGeometrija(func() string { return s.dbPath })
	territoriesH.SetKarta(func() KartaPostavke { return s.karta })
	territoriesH.SetVodnaPodrucja(s.userService, s.sectionService)
	s.territoriesH = territoriesH
	stationsH := NewStationsHandler(s.stationService, s.templates["stations.html"])
	s.stationsH = stationsH // i alatima pomoćnika (PovijestPomocnika)
	stationsH.SetPageTemplates(s.templates["station_detail.html"], s.templates["station_form.html"],
		s.templates["station_history.html"], s.templates["station_history_form.html"],
		s.sectionService, s.watercourseService)
	stationsH.SetEpisodeService(s.episodeService)
	stationsH.SetReadingService(s.readingService)
	stationsH.SetProvjeraKvara(func() *service.ProvjeraKvara { return s.stadijKvara })
	stationsH.SetJavniUvoz(func() *javnivodostaji.Uvoznik { return s.javni })
	stationsH.SetHidroView(func() *repository.HidroViewRepository {
		if s.db == nil {
			return nil
		}
		return repository.NewHidroViewRepository(s.db)
	}, func() []byte { return s.hidroviewKljuc })
	stationsH.SetArhiva(s.Arhiva)
	stationsH.SetIspravci(func() *repository.IspravakRepository {
		if s.db == nil {
			return nil
		}
		return repository.NewIspravakRepository(s.db, s.recorder)
	})
	stationsH.SetBiljeske(func() *repository.BiljeskaRepository {
		if s.db == nil {
			return nil
		}
		return repository.NewBiljeskaRepository(s.db, s.recorder)
	})
	stationsH.SetKarta(func() KartaPostavke { return s.karta })
	stationsH.SetUnosUArhivu(s.letvaUStablu)
	stationsH.SetPaket(
		func() string { return s.arhivaPut },
		func() string { return s.recorder.Cvor() },
		s.UgradiPaket,
		s.templates["paket_pregled.html"])
	stationsH.SetPaketiDir(func() string { return s.paketiDir })
	stationsH.SetPotpisnik(s.potpisnikPaketa)
	stationsH.SetSektor(func(ctx context.Context, id string) *models.Sector {
		if s.orgService == nil {
			return nil
		}
		sek, err := s.orgService.GetSector(ctx, id)
		if err != nil {
			// Memorandum nije razlog da izvješće ne nastane.
			log.Printf("izvješće: sektor %s se nije pročitao: %v", id, err)
			return nil
		}
		return sek
	})
	stationsH.SetUstroj(s.ustroj)
	stationsH.SetJutarnji(func() SitoIzvoza { return s.sitoIzvoza }, s.oznakeKvaraLetve,
		func(ctx context.Context) (obracun.Kalendar, error) { return s.obracunService.Kalendar(ctx) }, s.maticniObjekti)
	watercoursesH := NewWatercoursesHandler(s.watercourseService, s.sectionService, s.templates["watercourses.html"])
	structuresH := NewStructuresHandler(s.structureService, s.stationService, s.sectionService, s.userService,
		s.templates["structures.html"], s.templates["structure_detail.html"], s.templates["structure_form.html"])
	sectionsH.SetStructureService(s.structureService)
	structuresH.SetKarta(func() KartaPostavke { return s.karta })
	structuresH.SetPovezanost(s.watercourseService, s.templates["povezanost_objekata.html"])
	structuresH.SetCanRecord(s.readingService.CanRecordStructure)
	sectionsH.SetWatercourseService(s.watercourseService)
	modulesH := NewModulesHandler(s.moduleService, s.templates["moduli.html"])
	s.mux.Handle("GET /moduli", s.authMiddleware(http.HandlerFunc(modulesH.ShowMatrix)))
	s.mux.Handle("POST /moduli/save", s.authMiddleware(http.HandlerFunc(modulesH.HandleSave)))
	usersH.SetModuleService(s.moduleService)
	usersH.SetLozinkaRacuna(s.authService.ProvjeriLozinku)
	s.mux.Handle("POST /users/{id}/modules", s.authMiddleware(http.HandlerFunc(usersH.HandleUserModules)))
	vodH := NewVodocuvarHandler(func() *service.VodocuvarService { return s.vodocuvar }, s.userService, func() *repository.OrgRepository { return s.orgRepo }, s.templates["vodocuvar.html"], s.templates["vodocuvar_list.html"])
	vodH.SetPotpisSlika(func(ctx context.Context, userID string) *models.PotpisSlika {
		if s.akti == nil {
			return nil
		}
		p, err := s.akti.PotpisSlika(ctx, userID)
		if err != nil {
			return nil
		}
		return p
	})
	vodH.SetPotpis(func() *service.PotpisService { return s.potpis })
	vodH.SetOpcije(s.opcije)
	prijaveH := NewPrijaveHandler(func() *service.PrijavaService { return s.prijave }, s.userService, vodH, s.templates["prijave.html"], s.templates["prijava_form.html"], s.templates["prijava.html"])
	prijaveH.SetKarta(func() KartaPostavke { return s.karta })
	vodH.SetKarta(func() KartaPostavke { return s.karta })
	prijaveH.SetJavnaAdresa(func() string { return s.javnaAdresa })
	prijaveH.SetSkenovi(func() string { return s.skenoviDir })
	s.mux.Handle("GET /prijave/{id}/sken.pdf", s.authMiddleware(http.HandlerFunc(prijaveH.Sken)))
	prijaveH.SetRegistri(func(ctx context.Context) []models.Watercourse {
		if s.watercourseService == nil {
			return nil
		}
		v, _ := s.watercourseService.ListWatercourses(ctx, "", "", false)
		return v
	}, func(ctx context.Context, sektor string, area int) []models.Structure {
		if s.structureService == nil {
			return nil
		}
		o, _ := s.structureService.List(ctx, sektor, area, "", "")
		return o
	})
	s.mux.Handle("GET /prijave", s.authMiddleware(http.HandlerFunc(prijaveH.ShowPopis)))
	s.mux.Handle("GET /prijave/nova", s.authMiddleware(http.HandlerFunc(prijaveH.ShowForm)))
	s.mux.Handle("POST /prijave", s.authMiddleware(http.HandlerFunc(prijaveH.HandleSpremi)))
	s.mux.Handle("GET /prijave/{id}", s.authMiddleware(http.HandlerFunc(prijaveH.ShowPrijava)))
	s.mux.Handle("GET /prijave/{id}/uredi", s.authMiddleware(http.HandlerFunc(prijaveH.ShowForm)))
	s.mux.Handle("POST /prijave/{id}/radnja", s.authMiddleware(http.HandlerFunc(prijaveH.HandleRadnja)))
	s.mux.Handle("GET /prijave/{id}/slika/{sid}", s.authMiddleware(http.HandlerFunc(prijaveH.Slika)))
	s.mux.Handle("GET /prijave/{id}/prijava.pdf", s.authMiddleware(http.HandlerFunc(prijaveH.IzvoziPDF)))
	potpisH := NewPotpisHandler(func() *service.PotpisService { return s.potpis }, s.userService, s.templates["administracija_potpisi.html"])
	usersH.SetPotpisniKljuc(potpisH.Podaci)
	authH.SetPrekljucaj(func(ctx context.Context, userID, stara, nova string) error {
		if s.potpis == nil {
			return nil
		}
		return s.potpis.Prekljucaj(ctx, userID, stara, nova)
	})
	if s.userService != nil {
		s.userService.SetUklanjanjeKljuca(func(ctx context.Context, userID string) error {
			if s.potpis == nil {
				return nil
			}
			return s.potpis.UkloniKljuc(ctx, userID)
		})
		s.userService.SetBrisanjeSanducica(func(ctx context.Context, userID string) (bool, error) {
			if s.akti == nil {
				return false, nil
			}
			return s.akti.ZaboraviSanducic(ctx, userID)
		})
	}
	s.mux.Handle("POST /profile/potpisni-kljuc", s.authMiddleware(http.HandlerFunc(potpisH.HandleKljuc)))
	s.mux.Handle("GET /potpis/izdavatelj.pem", s.authMiddleware(http.HandlerFunc(potpisH.Izdavatelj)))
	s.mux.Handle("GET /administracija/potpisi", s.authMiddleware(http.HandlerFunc(potpisH.ShowAdministracija)))
	// adresa za QR kod na dokumentima (gocop.toml) stoji uz potpise akata (Odluke (30. 10. 2026.))
	potpisH.postavkeCvora = s.postavkeStranice
	s.mux.Handle("POST /administracija/potpisi/postavke-cvora", s.samoAdmin(s.spremiPostavkeCvora("/administracija/potpisi", http.HandlerFunc(potpisH.ShowAdministracija))))
	vodH.SetPoslovi(s.poslovi, s.templates["posao.html"])
	s.mux.Handle("GET /vodocuvar", s.authMiddleware(http.HandlerFunc(vodH.ShowPopis)))
	s.mux.Handle("GET /vodocuvar/dan", s.authMiddleware(http.HandlerFunc(vodH.ShowDan)))
	s.mux.Handle("POST /vodocuvar/spremi", s.authMiddleware(http.HandlerFunc(vodH.HandleSpremi)))
	s.mux.Handle("POST /vodocuvar/zadatak", s.authMiddleware(http.HandlerFunc(vodH.HandleZadatak)))
	s.mux.Handle("POST /vodocuvar/upis", s.authMiddleware(http.HandlerFunc(vodH.HandleUpis)))
	s.mux.Handle("GET /vodocuvar/knjiga.pdf", s.authMiddleware(http.HandlerFunc(vodH.IzvoziKnjigu)))
	vodH.SetKalendar(s.templates["vodocuvar_kalendar.html"])
	s.mux.Handle("GET /vodocuvar/kalendar", s.authMiddleware(http.HandlerFunc(vodH.ShowKalendar)))
	s.mux.Handle("GET /vodocuvar/{id}", s.authMiddleware(http.HandlerFunc(vodH.ShowList)))
	s.mux.Handle("POST /vodocuvar/{id}/radnja", s.authMiddleware(http.HandlerFunc(vodH.HandleRadnja)))
	s.mux.Handle("GET /vodocuvar/{id}/list.pdf", s.authMiddleware(http.HandlerFunc(vodH.IzvoziPDF)))
	s.mux.Handle("GET /vodocuvar/{id}/prilog/{prilog}", s.authMiddleware(http.HandlerFunc(vodH.Prilog)))
	s.mux.Handle("GET /organizacija/geokod", s.authMiddleware(http.HandlerFunc(vodH.GeokodJSON)))
	s.mux.Handle("POST /organizacija/podrucja/koordinate", s.authMiddleware(http.HandlerFunc(vodH.HandleKoordinatePodrucja)))
	s.mux.Handle("GET /organizacija/podrucja/koordinate", s.authMiddleware(http.HandlerFunc(vodH.HandleKoordinatePodrucja)))
	s.mux.Handle("GET /teren", s.authMiddleware(http.HandlerFunc(preusmjeriTeren)))
	readingsH := NewReadingsHandler(s.readingService, s.stationService, s.structureService, s.userService,
		s.templates["readings.html"], s.templates["reading_history.html"], s.templates["reading_form.html"])
	readingsH.SetFollow(s.followRepo, s.onFollowChange)
	readingsH.SetArhiva(s.Arhiva)
	readingsH.SetStabloArhive(func() string { return s.podaciDir })
	readingsH.SetPrognoze(s.Prognoze)
	readingsH.SetAkti(func() *service.AktService { return s.akti })
	readingsH.SetKisomjeri(func() *service.KisomjerService { return s.kisomjeri })
	readingsH.SetSektorZaLetvu(func(ctx context.Context, st *models.Station) *models.Sector {
		if st == nil || s.sectionService == nil || s.orgService == nil {
			return nil
		}
		for _, code := range st.SectionCodes {
			sec, err := s.sectionService.GetSectionWithDetails(code)
			if err != nil || sec == nil || sec.SectorID == "" {
				continue
			}
			if sek, err := s.orgService.GetSector(ctx, sec.SectorID); err == nil {
				return sek
			}
		}
		return nil
	})
	readingsH.SetJavniUvoz(func() *javnivodostaji.Uvoznik { return s.javni })
	readingsH.SetKvaroviMjerila(func() KvaroviMjerila { return s.kvarovi })
	readingsH.SetProvjeraKvara(func() *service.ProvjeraKvara { return s.stadijKvara })
	readingsH.SetOznakeKvara(s.oznakeKvara, s.smijeOznacitiKvar)
	// Baza se poslužitelju daje tek nakon sastavljanja, pa se repozitorij gradi
	// pri zahtjevu. Predana vrijednost bila bi zauvijek prazna.
	readingsH.SetIspravci(func() *repository.IspravakRepository {
		if s.db == nil {
			return nil
		}
		return repository.NewIspravakRepository(s.db, s.recorder)
	}, s.templates["arhiva_ispravci.html"])
	watercoursesH.SetPageTemplates(s.templates["watercourse_detail.html"], s.templates["watercourse_form.html"], s.stationService)
	watercoursesH.SetMaintenanceService(s.maintenanceService)
	watercoursesH.SetKarta(func() KartaPostavke { return s.karta })
	maintenanceH := NewMaintenanceHandler(s.maintenanceService, s.userService, s.watercourseService, s.structureService, s.templates["odrzavanje.html"])
	s.mux.Handle("GET /odrzavanje", s.authMiddleware(http.HandlerFunc(maintenanceH.ShowMaintenance)))
	s.mux.Handle("POST /odrzavanje/stavke", s.authMiddleware(http.HandlerFunc(maintenanceH.HandleSaveItem)))
	s.mux.Handle("POST /odrzavanje/stavke/{id}", s.authMiddleware(http.HandlerFunc(maintenanceH.HandleSaveItem)))
	s.mux.Handle("POST /odrzavanje/stavke/{id}/delete", s.authMiddleware(http.HandlerFunc(maintenanceH.HandleDeleteItem)))
	s.mux.Handle("POST /odrzavanje/lokacije/{id}/veza", s.authMiddleware(http.HandlerFunc(maintenanceH.HandleLinkWater)))
	s.mux.Handle("POST /odrzavanje/lokacije/{id}/delete", s.authMiddleware(http.HandlerFunc(maintenanceH.HandleDeleteWater)))
	s.mux.Handle("POST /odrzavanje/lokacije", s.authMiddleware(http.HandlerFunc(maintenanceH.HandleAddWater)))
	s.mux.Handle("POST /odrzavanje/uvoz", s.authMiddleware(http.HandlerFunc(maintenanceH.HandleImportUpload)))
	s.mux.Handle("POST /odrzavanje/uvoz/upisi", s.authMiddleware(http.HandlerFunc(maintenanceH.HandleImportWrite)))
	journalsH := NewJournalsHandler(s.journalService, s.userService, s.maintenanceService, s.sectionService, s.stationService,
		s.templates["dnevnici_izbor.html"], s.templates["dnevnici.html"], s.templates["dnevnik_form.html"], s.templates["dnevnik.html"], s.templates["dnevnik_cop.html"], s.templates["dnevnik_cop_form.html"], s.templates["dnevnik_list.html"], s.templates["dnevnik_ispis.html"], s.templates["dnevnik_obracun.html"], s.templates["dnevnik_dezurstva.html"], s.templates["dnevnik_iors.html"])
	journalsH.SetPotpis(func() *service.PotpisService { return s.potpis })
	journalsH.SetAkti(func() *service.AktService { return s.akti })
	journalsH.SetOpcije(s.opcije)
	prijaveH.SetZaglavlje(func(sektor string) ZaglavljeIzvoza {
		return journalsH.ZaglavljeIzvozaDnevnika(&models.Journal{CentarSektor: sektor})
	})
	s.mux.Handle("GET /dnevnici", s.authMiddleware(http.HandlerFunc(journalsH.ShowJournalKinds)))
	// Popis je doslovna putanja, ne /dnevnici/vrsta/{kind}: ta bi se sudarila s
	// /dnevnici/{id}/edit — obje hvataju "/dnevnici/vrsta/edit". Doslovni
	// segment nadjačava zamjenski, pa /dnevnici/popis prolazi bez sudara.
	s.mux.Handle("GET /dnevnici/popis", s.authMiddleware(http.HandlerFunc(journalsH.ShowJournals)))
	s.mux.Handle("GET /dnevnici/new", s.authMiddleware(http.HandlerFunc(journalsH.ShowJournalForm)))
	// Dnevnik COP-a ima svoj obrazac: centar i početak dežurstva, bez
	// izvođača i nadzora. Doslovni segment, kao i /dnevnici/popis.
	s.mux.Handle("GET /dnevnici/novi-cop", s.authMiddleware(http.HandlerFunc(journalsH.ShowCOPJournalForm)))
	s.mux.Handle("POST /dnevnici/novi-cop", s.authMiddleware(http.HandlerFunc(journalsH.HandleSaveCOPJournal)))
	s.mux.Handle("POST /dnevnici", s.authMiddleware(http.HandlerFunc(journalsH.HandleSaveJournal)))
	s.mux.Handle("GET /dnevnici/{id}", s.authMiddleware(http.HandlerFunc(journalsH.ShowJournal)))
	s.mux.Handle("GET /dnevnici/{id}/edit", s.authMiddleware(http.HandlerFunc(journalsH.ShowJournalForm)))
	s.mux.Handle("POST /dnevnici/{id}", s.authMiddleware(http.HandlerFunc(journalsH.HandleSaveJournal)))
	s.mux.Handle("GET /dnevnici/{id}/ispis", s.authMiddleware(http.HandlerFunc(journalsH.ShowPrint)))
	s.mux.Handle("POST /dnevnici/{id}/listovi", s.authMiddleware(http.HandlerFunc(journalsH.HandleOpenSheet)))
	s.mux.Handle("GET /dnevnici/{id}/listovi/{sheet}", s.authMiddleware(http.HandlerFunc(journalsH.ShowSheet)))
	s.mux.Handle("POST /dnevnici/{id}/listovi/{sheet}/uvjeti", s.authMiddleware(http.HandlerFunc(journalsH.HandleSheetConditions)))
	s.mux.Handle("POST /dnevnici/{id}/listovi/{sheet}/vrijeme", s.authMiddleware(http.HandlerFunc(journalsH.HandleSheetWeather)))
	s.mux.Handle("POST /dnevnici/{id}/listovi/{sheet}/potvrdi", s.authMiddleware(http.HandlerFunc(journalsH.HandleConfirmSheet)))
	s.mux.Handle("POST /dnevnici/{id}/listovi/{sheet}/upisi", s.authMiddleware(http.HandlerFunc(journalsH.HandleAddEntry)))
	s.mux.Handle("POST /dnevnici/{id}/zapisi", s.authMiddleware(http.HandlerFunc(journalsH.HandleAddCOPEntry)))
	s.mux.Handle("POST /dnevnici/{id}/upisi/{entry}/storno", s.authMiddleware(http.HandlerFunc(journalsH.HandleVoidEntry)))
	s.mux.Handle("POST /dnevnici/{id}/upisi/{entry}/ispravak", s.authMiddleware(http.HandlerFunc(journalsH.HandleIspraviPrijepis)))
	s.mux.Handle("GET /dnevnici/{id}/dnevnik.xlsx", s.authMiddleware(http.HandlerFunc(journalsH.IzvoziDnevnik)))
	s.mux.Handle("GET /dnevnici/{id}/dnevnik.pdf", s.authMiddleware(http.HandlerFunc(journalsH.IzvoziDnevnikPDF)))
	s.mux.Handle("POST /dnevnici/{id}/ovjera", s.authMiddleware(http.HandlerFunc(journalsH.HandleOvjeraCOP)))
	s.mux.Handle("POST /dnevnici/{id}/obrisi", s.authMiddleware(http.HandlerFunc(journalsH.HandleObrisiDnevnik)))
	s.mux.Handle("POST /dnevnici/{id}/dezurstvo/preuzmi", s.authMiddleware(http.HandlerFunc(journalsH.HandlePreuzmiDezurstvo)))
	s.mux.Handle("POST /dnevnici/{id}/dezurstvo/predaj", s.authMiddleware(http.HandlerFunc(journalsH.HandlePredajDezurstvo)))
	s.mux.Handle("GET /dnevnici/{id}/dezurstva", s.authMiddleware(http.HandlerFunc(journalsH.ShowDezurstva)))
	s.mux.Handle("POST /dnevnici/{id}/dezurstva", s.authMiddleware(http.HandlerFunc(journalsH.HandleSaveDezurstvo)))
	s.mux.Handle("POST /dnevnici/{id}/dezurstva/{dez}/potvrdi", s.authMiddleware(http.HandlerFunc(journalsH.HandlePotvrdiDezurstvo)))
	s.mux.Handle("POST /dnevnici/{id}/dezurstva/{dez}/makni", s.authMiddleware(http.HandlerFunc(journalsH.HandleMakniDezurstvo)))
	s.mux.Handle("POST /dnevnici/{id}/dezurstva/{dez}/opis", s.authMiddleware(http.HandlerFunc(journalsH.HandleIspraviOpisDezurstva)))
	s.mux.Handle("GET /dnevnici/{id}/obracun.xlsx", s.authMiddleware(http.HandlerFunc(journalsH.IzvoziObracun)))
	s.mux.Handle("GET /dnevnici/{id}/obracun/{user}/iors.xlsx", s.authMiddleware(http.HandlerFunc(journalsH.IzvoziIORS)))
	s.mux.Handle("GET /dnevnici/{id}/obracun/{user}", s.authMiddleware(http.HandlerFunc(journalsH.ShowIORS)))
	s.mux.Handle("GET /dnevnici/{id}/obracun", s.authMiddleware(http.HandlerFunc(journalsH.ShowObracun)))
	s.mux.Handle("POST /dnevnici/{id}/upisi/{entry}/stanje", s.authMiddleware(http.HandlerFunc(journalsH.HandleTaskStatus)))
	s.mux.Handle("POST /dnevnici/{id}/upisi/{entry}/odgovor", s.authMiddleware(http.HandlerFunc(journalsH.HandleOdgovorNaNalog)))
	settingsH := NewSettingsHandler(s.peersService, s.recorder, s.templates["settings.html"])
	settingsH.SetZastitaKljuca(s.authService.ProvjeriLozinku)
	sseH := NewSSEHandler(s.sseBroker)
	sseH.vrijedi = s.prijavaJosVrijedi

	// Statičke datoteke (CSS, JS) poslužene iz embed.FS
	staticFS, err := fs.Sub(webassets.Files, "static")
	if err == nil {
		izracunajOtiske(staticFS)
		s.mux.Handle("GET /static/", sPredmemorijom(http.StripPrefix("/static/", http.FileServer(http.FS(staticFS)))))
		s.mux.HandleFunc("GET /logo", ServeLogo)
	}
	s.mux.HandleFunc("GET /tema.css", ServeTemaCSS)
	s.mux.HandleFunc("GET /karta/ikone.svg", ServeVlastiteIkone)
	// Postava na istom računalu (instalacija, nadogradnja, ikona u traci)
	s.mux.HandleFunc("GET /zdravlje", s.serveZdravlje)

	// Uparivanje: prijavljenima uvijek, neprijavljenima dok je čvor svjež
	pairH := NewPairHandler(s.peersService, s.authService, s.userService, s.templates["uparivanje.html"])
	authH.SetFresh(pairH.Fresh)

	// Postavljanje svježeg čvora: nova mreža s vlastitim administratorom
	s.postavljanje = &PostavljanjeHandler{users: s.userService, auth: s.authService, peers: s.peersService,
		tmpl: s.templates["postavljanje.html"], svjez: pairH.Fresh, nijeVise: pairH.NijeViseSvjez,
		kod: noviKodPostavljanja(), tmplLozinke: s.templates["pocetne_lozinke.html"]}
	pairH.SetKodPostavljanja(s.postavljanje.dopusteno)
	s.mux.HandleFunc("GET /postavljanje", s.postavljanje.Prikazi)
	s.mux.HandleFunc("POST /postavljanje", s.postavljanje.Osnuj)
	s.mux.HandleFunc("GET /postavljanje/zahtjev", s.postavljanje.Zahtjev)
	s.mux.HandleFunc("POST /postavljanje/zahtjev", s.postavljanje.NoviZahtjev)
	s.mux.HandleFunc("POST /postavljanje/potvrda", s.postavljanje.Potvrda)
	s.mux.HandleFunc("GET /postavljanje/lozinke", s.postavljanje.PrikaziLozinke)
	s.mux.HandleFunc("POST /postavljanje/lozinke", s.postavljanje.PreuzmiLozinke)
	s.mux.Handle("GET /uparivanje", pairH.Gate(http.HandlerFunc(pairH.ShowWizard)))
	s.mux.Handle("GET /api/uparivanje/status", pairH.Gate(http.HandlerFunc(pairH.HandleStatus)))
	s.mux.Handle("POST /api/uparivanje/listen", pairH.Gate(http.HandlerFunc(pairH.HandleListen)))
	s.mux.Handle("POST /api/uparivanje/stop", pairH.Gate(http.HandlerFunc(pairH.HandleStop)))
	s.mux.Handle("POST /api/uparivanje/dial", pairH.Gate(http.HandlerFunc(pairH.HandleDial)))
	s.mux.Handle("POST /api/uparivanje/confirm", pairH.Gate(http.HandlerFunc(pairH.HandleConfirm)))
	s.mux.Handle("GET /api/uparivanje/discover", pairH.Gate(http.HandlerFunc(pairH.HandleDiscover)))
	s.mux.Handle("POST /api/uparivanje/sync", pairH.Gate(http.HandlerFunc(pairH.HandleSync)))

	// Javne rute za prijavu
	s.mux.HandleFunc("GET /login", authH.ShowLogin)
	s.mux.HandleFunc("POST /login", authH.HandleLogin)
	// drugi korak prijave izvana: PIN, rezervni ili privremeni kod
	s.mux.HandleFunc("GET /login/pin", authH.ShowPIN)
	s.mux.HandleFunc("POST /login/pin", authH.HandlePIN)
	s.mux.HandleFunc("POST /login/pin/ponovno", authH.HandlePonovniPIN)
	s.mux.HandleFunc("POST /logout", authH.HandleLogout)

	// Događaji uživo, samo prijavljenima: čvor je javno dostupan (tunel), a
	// tok javlja tko je u organizaciji promijenjen
	s.mux.Handle("GET /api/events", s.authMiddleware(http.HandlerFunc(sseH.ServeSSE)))

	// API za dinamička područja: svakom prijavljenom (obrazac djelatnika ga
	// treba i bez modula Registri), ali ne i neprijavljenima kroz tunel
	s.mux.Handle("GET /api/areas", s.authMiddleware(http.HandlerFunc(usersH.HandleGetAreasAPI)))

	// Zaštićene rute (zahtijevaju prijavu)
	s.mux.Handle("GET /{$}", s.authMiddleware(http.HandlerFunc(dashH.ShowDashboard)))
	s.mux.Handle("GET /dashboard", s.authMiddleware(http.HandlerFunc(dashH.ShowDashboard)))
	s.mux.Handle("GET /naslovna/kartica/{id}", s.authMiddleware(http.HandlerFunc(dashH.ShowKartica)))
	s.mux.Handle("GET /registri", s.authMiddleware(http.HandlerFunc(dashH.ShowRegisters)))

	// Pomoć je otvorena svima koji su prijavljeni: nije ni u jednom modulu, jer
	// objašnjava i ono što čitatelj ne vidi, pa zna da postoji.
	pomocH := NewPomocHandler(s.templates["pomoc.html"])
	pomocH.SetKontakt(authH.supportNow)
	s.mux.Handle("GET /pomoc", s.authMiddleware(http.HandlerFunc(pomocH.ShowPomoc)))

	prognozeH := NewPrognozeHandler(s.templates["prognoze.html"], s.Prognoze, s.stationService)
	s.prognozeH = prognozeH // i alatima pomoćnika (PrognozePomocnika)
	prognozeH.SetUsers(s.userService)
	prognozeH.SetMetoda(s.templates["prognoze_metoda.html"])
	prognozeH.SetPostavke(s.templates["prognoze_postavke.html"])
	prognozeH.SetModel(s.templates["prognoze_model.html"])
	prognozeH.SetUrednikModela(urednikIliNista(s), s.templates["prognoze_racun.html"])
	prognozeH.SetSlivovi(s.slivoviZaModel)
	prognozeH.SetKisomjeriModela(s.kisomjeriZaModel)
	prognozeH.SetOpcije(s.procitajOpcije, func(ctx context.Context, p *models.UserPermissions, izmjena func(*models.Opcije)) error {
		if s.akti == nil {
			return fmt.Errorf("opcije se ne mogu spremiti na ovom računalu")
		}
		return s.akti.IzmijeniOpcije(ctx, p, izmjena)
	})
	prognozeH.SetNapomena(s.napomenaPodataka, s.spremiNapomenuPodataka)
	prognozeH.SetSezonaLeda(s.sezonaLeda, s.spremiSezonuLeda)
	prognozeH.SetCuvaniDani(s.cuvaniDani)
	prognozeH.SetReadings(s.readingService)
	prognozeH.SetSito(func() SitoOcitanja { return s.sito })
	prognozeH.SetSitoIzvoza(func() SitoIzvoza { return s.sitoIzvoza })
	prognozeH.SetStanjeSita(stanjeOznaka(s.oznakeKvara, s.readingService.CekanjeRucnog))
	prognozeH.kisa = func() KisaSlivovaFunc { return s.kisaSlivova }
	prognozeH.SetWatercourses(s.watercourseService)
	prognozeH.SetArhiva(s.Arhiva)
	readingsH.SetKrajnosti(prognozeH.KrajnostiLetve)
	readingsH.SetPrikazPrognoze(prognozeH.PrikazZaLetvu)
	readingsH.SetSitoGrafa(s.trenutnoSito)
	prognozeH.SetJavniUvoz(func() *javnivodostaji.Uvoznik { return s.javni })
	prognozeH.SetPricuvno(func(ctx context.Context) (prognoza.PricuvniPodaci, bool) {
		if s.pricuvno == nil {
			return prognoza.PricuvniPodaci{}, false
		}
		return s.pricuvno(ctx), true
	})
	prognozeH.SetPodaciDir(func() string {
		if s.dbPath == "" {
			return ""
		}
		return filepath.Dir(s.dbPath)
	})
	s.mux.Handle("GET /prognoze", s.authMiddleware(http.HandlerFunc(prognozeH.ShowPrognoze)))
	s.mux.Handle("GET /prognoze.xlsx", s.authMiddleware(http.HandlerFunc(prognozeH.IzvoziPrognoze)))
	// Prognoze › Vrijeme: stranica odmah, a vrijeme naknadno kao dio
	prognozeVrijemeH := &VrijemePrognozaHandler{tmpl: s.templates["prognoze_vrijeme.html"], glava: prognozeH.zaglavlje,
		vrijeme: func() *VrijemeHandler { return s.vrijemeH }, kisa: s.podaciKiseSlivova,
		podrucja: s.podrucjaVremena}
	s.mux.Handle("GET /prognoze/vrijeme", s.authMiddleware(http.HandlerFunc(prognozeVrijemeH.ShowVrijeme)))
	s.mux.Handle("GET /prognoze/vrijeme/dio", s.authMiddleware(http.HandlerFunc(prognozeVrijemeH.ShowDio)))
	// Prognoze › Led: zbroj hladnih dana po postajama
	prognozeLedH := &LedPrognozaHandler{tmpl: s.templates["prognoze_led.html"], glava: prognozeH.zaglavlje,
		izvor: func() *led.Izvor { return s.led }, opazanja: s.readingService.ZadnjiLed}
	s.mux.Handle("GET /prognoze/led", s.authMiddleware(http.HandlerFunc(prognozeLedH.ShowLed)))
	s.mux.Handle("GET /prognoze/o-prognozi", s.authMiddleware(http.HandlerFunc(prognozeH.ShowMetoda)))
	s.mux.Handle("GET /prognoze/postavke", s.authMiddleware(http.HandlerFunc(prognozeH.ShowPostavke)))
	s.mux.Handle("GET /prognoze/model", s.authMiddleware(http.HandlerFunc(prognozeH.ShowModel)))
	s.mux.Handle("GET /prognoze/model/racun", s.authMiddleware(http.HandlerFunc(prognozeH.ShowRacun)))
	s.mux.Handle("POST /prognoze/model/racun", s.samoAdmin(http.HandlerFunc(prognozeH.SpremiRacun)))
	s.mux.Handle("POST /prognoze/postavke", s.authMiddleware(http.HandlerFunc(prognozeH.SpremiPostavke)))
	s.mux.Handle("POST /prognoze/postavke/snijeg", s.samoAdmin(http.HandlerFunc(prognozeH.SpremiSnijeg)))
	s.mux.Handle("POST /prognoze/napomena-podataka", s.samoAdmin(http.HandlerFunc(prognozeH.SpremiNapomenu)))
	s.mux.Handle("POST /prognoze/postavke/led", s.samoAdmin(http.HandlerFunc(prognozeH.SpremiSezonuLeda)))
	s.mux.Handle("GET /prognoze/pricuvno.xlsx", s.authMiddleware(http.HandlerFunc(prognozeH.IzvoziPricuvno)))
	// krug traje i po nekoliko minuta i pita sve izvore, pa ga rukom
	// pokreću samo dežurni i administrator (Odluke (30. 10. 2026.), 7)
	s.mux.Handle("POST /prognoze/generiraj", s.authMiddleware(trebaDezurnog(http.HandlerFunc(prognozeH.Generiraj))))
	// dan da izdanja ostanu sva i nakon 90 dana označavaju isti koji rukom
	// pokreću prognozu (Odluke (2. 12. 2026.))
	s.mux.Handle("POST /prognoze/postavke/cuvaj-dan", s.authMiddleware(trebaDezurnog(http.HandlerFunc(prognozeH.CuvajDan))))
	s.mux.Handle("POST /prognoze/postavke/makni-oznaku", s.authMiddleware(trebaDezurnog(http.HandlerFunc(prognozeH.MakniOznakuDana))))
	// Priprema modela mijenja brojke svih prognoza, pa je samo za globalnog
	// administratora. Posao se traži pri pozivu jer ga main postavlja poslije ruta.
	prognozeH.SetPripremaModela(func(ctx context.Context, p *poslovi.Posao) error {
		if s.pripremaModela == nil {
			return fmt.Errorf("priprema modela nije uključena na ovom računalu")
		}
		return s.pripremaModela(ctx, p)
	}, func() bool { return s.pripremaModela != nil }, s.poslovi, s.templates["posao.html"])
	prognozeH.tjedna = s.stanjeTjedne
	s.mux.Handle("POST /prognoze/pripremi-model", s.samoAdmin(http.HandlerFunc(prognozeH.PripremiModel)))
	s.mux.Handle("GET /prognoze/napredak", s.authMiddleware(http.HandlerFunc(prognozeH.NapredakJSON)))
	s.mux.Handle("GET /prognoze/izdanja.csv", s.authMiddleware(http.HandlerFunc(prognozeH.IzvoziIzdanja)))
	s.mux.Handle("GET /prognoze/podaci/{ime}", s.authMiddleware(http.HandlerFunc(prognozeH.PosluziPodatke)))
	s.mux.Handle("GET /prognoze/mjere.R", s.authMiddleware(http.HandlerFunc(prognozeH.PosluziMjereR)))

	// Administracija: ulazna stranica i sve što radi samo administrator
	adminH := NewAdminHandler(s.orgService, s.userService, s.peersService, s.templates["administracija.html"], s.templates["uvozi.html"])
	adminH.SetDrugiKorak(func() *service.DrugiKorak { return s.drugiKorak })
	adminH.SetIzvoriStanja(s.opcijeAdministracije, s.racunTelemetrije, s.postaPodesena)
	adminH.SetVidljivost(s.stanjeVidljivosti)
	s.mux.Handle("GET /administracija", s.authMiddleware(http.HandlerFunc(adminH.ShowAdmin)))
	s.rutePrijavaGresaka(adminH, usersH)
	s.rutePropisa()
	s.mux.Handle("GET /administracija/uvozi", s.authMiddleware(http.HandlerFunc(adminH.ShowImports)))

	// Administrativna organizacija: sektori i branjena područja
	orgH := NewOrgHandler(s.orgService, s.templates["organizacija.html"], s.templates["sector_form.html"], s.templates["area_form.html"], s.templates["contractor_form.html"], s.templates["firme.html"], s.templates["nazivi.html"], s.templates["sudionici.html"])
	orgH.osobeUloge = s.osobeUloge
	s.mux.Handle("GET /organizacija", s.authMiddleware(http.HandlerFunc(orgH.ShowOrganization)))
	s.mux.Handle("GET /organizacija/sektori.csv", s.authMiddleware(http.HandlerFunc(orgH.ExportSectorsCSV)))
	s.mux.Handle("GET /organizacija/podrucja.csv", s.authMiddleware(http.HandlerFunc(orgH.ExportAreasCSV)))
	s.mux.Handle("POST /organizacija/uvoz", s.authMiddleware(http.HandlerFunc(orgH.HandleImportCSV)))
	s.mux.Handle("GET /organizacija/sektori/new", s.authMiddleware(http.HandlerFunc(orgH.ShowSectorForm)))
	s.mux.Handle("GET /organizacija/sektori/{id}/edit", s.authMiddleware(http.HandlerFunc(orgH.ShowSectorForm)))
	s.mux.Handle("POST /organizacija/sektori/save", s.authMiddleware(http.HandlerFunc(orgH.HandleSaveSector)))
	s.mux.Handle("POST /organizacija/sektori/delete", s.authMiddleware(http.HandlerFunc(orgH.HandleDeleteSector)))
	s.mux.Handle("GET /organizacija/podrucja/new", s.authMiddleware(http.HandlerFunc(orgH.ShowAreaForm)))
	s.mux.Handle("GET /organizacija/podrucja/{id}/edit", s.authMiddleware(http.HandlerFunc(orgH.ShowAreaForm)))
	s.mux.Handle("POST /organizacija/podrucja/save", s.authMiddleware(http.HandlerFunc(orgH.HandleSaveArea)))
	s.mux.Handle("POST /organizacija/podrucja/delete", s.authMiddleware(http.HandlerFunc(orgH.HandleDeleteArea)))
	s.mux.Handle("GET /firme", s.authMiddleware(http.HandlerFunc(orgH.ShowContractors)))
	s.mux.Handle("GET /firme.csv", s.authMiddleware(http.HandlerFunc(orgH.ExportContractorsCSV)))
	s.mux.Handle("POST /firme/uvoz", s.authMiddleware(http.HandlerFunc(orgH.HandleImportContractorsCSV)))
	s.mux.Handle("GET /firme/new", s.authMiddleware(http.HandlerFunc(orgH.ShowContractorForm)))
	s.mux.Handle("GET /firme/{id}/edit", s.authMiddleware(http.HandlerFunc(orgH.ShowContractorForm)))
	s.mux.Handle("POST /firme/save", s.authMiddleware(http.HandlerFunc(orgH.HandleSaveContractor)))
	s.mux.Handle("POST /firme/delete", s.authMiddleware(http.HandlerFunc(orgH.HandleDeleteContractor)))
	s.mux.Handle("GET /administracija/nazivi", s.authMiddleware(http.HandlerFunc(orgH.ShowTerms)))
	s.mux.Handle("POST /administracija/nazivi", s.authMiddleware(http.HandlerFunc(orgH.HandleSaveTerms)))
	s.mux.Handle("GET /administracija/sudionici", s.authMiddleware(http.HandlerFunc(orgH.ShowRoleNames)))
	s.mux.Handle("POST /administracija/sudionici", s.authMiddleware(http.HandlerFunc(orgH.HandleSaveRoleNames)))

	s.mux.Handle("GET /users", s.authMiddleware(http.HandlerFunc(usersH.ShowUsers)))
	s.mux.Handle("GET /users/new", s.authMiddleware(http.HandlerFunc(usersH.ShowUserForm)))
	s.mux.Handle("GET /users/{id}", s.authMiddleware(http.HandlerFunc(usersH.ShowUser)))
	s.mux.Handle("GET /users/dezurstva", s.authMiddleware(http.HandlerFunc(NewDezurstvaDjelatnika(s.journalService, s.userService, s.templates["djelatnici_dezurstva.html"]).Show)))
	s.mux.Handle("GET /users/{id}/edit", s.authMiddleware(http.HandlerFunc(usersH.ShowUserForm)))
	s.mux.Handle("GET /users/{id}/duties/new", s.authMiddleware(http.HandlerFunc(usersH.ShowDutyForm)))
	s.mux.Handle("GET /profile", s.authMiddleware(http.HandlerFunc(usersH.ShowProfile)))
	s.mux.Handle("POST /users/create", s.authMiddleware(http.HandlerFunc(usersH.HandleCreateUser)))
	s.mux.Handle("POST /users/update", s.authMiddleware(http.HandlerFunc(usersH.HandleUpdateUser)))
	s.mux.Handle("POST /users/duty/add", s.authMiddleware(http.HandlerFunc(usersH.HandleAddDuty)))
	s.mux.Handle("POST /users/duty/revoke", s.authMiddleware(http.HandlerFunc(usersH.HandleRevokeDuty)))
	s.mux.Handle("GET /users/duties/{duty}/edit", s.authMiddleware(http.HandlerFunc(usersH.ShowDutyEditForm)))
	s.mux.Handle("POST /users/duties/{duty}/update", s.authMiddleware(http.HandlerFunc(usersH.HandleUpdateDuty)))
	s.mux.Handle("POST /users/delete", s.authMiddleware(http.HandlerFunc(usersH.HandleDeleteUser)))
	s.mux.Handle("POST /users/{id}/odlazak", s.authMiddleware(http.HandlerFunc(usersH.HandleOdlazak)))
	s.mux.Handle("POST /users/{id}/reset-password", s.authMiddleware(http.HandlerFunc(usersH.HandleResetPassword)))
	s.mux.Handle("POST /users/{id}/kod-prijave", s.authMiddleware(http.HandlerFunc(usersH.HandleKodPrijave)))
	s.mux.Handle("POST /profile/change-password", s.authMiddleware(http.HandlerFunc(authH.HandleChangePassword)))
	s.mux.Handle("POST /profile/update", s.authMiddleware(http.HandlerFunc(usersH.HandleUpdateProfile)))
	// prijava izvana na profilu: zapamćena računala i rezervni kodovi
	usersH.SetDrugiKorak(func() *service.DrugiKorak { return s.drugiKorak })
	if s.peersService != nil {
		usersH.SetCvor(func() string {
			if n := s.peersService.Node(); n != nil {
				return n.Name
			}
			return ""
		})
	}
	s.mux.Handle("POST /profile/racunala/{id}/zaboravi", s.authMiddleware(http.HandlerFunc(usersH.HandleZaboraviRacunalo)))
	s.mux.Handle("POST /profile/racunala/zaboravi-sva", s.authMiddleware(http.HandlerFunc(usersH.HandleZaboraviSvaRacunala)))
	s.mux.Handle("POST /profile/rezervni-kodovi", s.authMiddleware(http.HandlerFunc(usersH.HandleRezervniKodovi)))
	s.mux.Handle("POST /profile/rezervni-kodovi.txt", s.authMiddleware(http.HandlerFunc(usersH.HandleRezervniKodoviTxt)))
	// pomoćnik: vrata /mcp i osobni ključevi na profilu
	s.rutePomocnika(usersH)

	// Pregled tuđim očima — administrator vidi program kao odabrani djelatnik
	s.mux.Handle("POST /view-as/stop", s.authMiddleware(http.HandlerFunc(authH.HandleStopViewAs)))
	s.mux.Handle("POST /view-as/{userID}", s.authMiddleware(http.HandlerFunc(authH.HandleViewAs)))

	// Štićene dionice i objekti
	s.mux.Handle("GET /sections", s.authMiddleware(http.HandlerFunc(sectionsH.ShowSections)))
	s.mux.Handle("GET /sections/new", s.authMiddleware(http.HandlerFunc(sectionsH.ShowSectionForm)))
	s.mux.Handle("GET /sections/{code}", s.authMiddleware(http.HandlerFunc(sectionsH.ShowSection)))
	s.mux.Handle("GET /sections/{code}/edit", s.authMiddleware(http.HandlerFunc(sectionsH.ShowSectionForm)))
	s.mux.Handle("GET /sections/{code}/dionica.xlsx", s.authMiddleware(http.HandlerFunc(sectionsH.IzvoziDionicu)))
	s.mux.Handle("GET /sections/dionice.xlsx", s.authMiddleware(http.HandlerFunc(sectionsH.IzvoziPopisDionica)))
	s.mux.Handle("GET /api/sections/{code}", s.authMiddleware(http.HandlerFunc(sectionsH.HandleGetSectionAPI)))
	s.mux.Handle("GET /api/sections/prijedlog-veze", s.authMiddleware(http.HandlerFunc(sectionsH.HandlePrijedlogVezeAPI)))
	s.mux.Handle("POST /sections/create", s.authMiddleware(http.HandlerFunc(sectionsH.HandleCreateSection)))
	s.mux.Handle("POST /sections/update", s.authMiddleware(http.HandlerFunc(sectionsH.HandleUpdateSection)))
	// Stanje obrane na dionici mijenja samo ovjeren akt (Akti); izravnih ruta
	// za proglašenje, podizanje i prekid nema

	// Teritorijalne jedinice (županije, gradovi, općine, naselja)
	s.mux.Handle("GET /territories", s.authMiddleware(http.HandlerFunc(territoriesH.ShowTerritories)))
	s.mux.Handle("GET /territories/zupanije.geojson", s.authMiddleware(http.HandlerFunc(territoriesH.HandleGetCountiesGeoJSON)))
	s.mux.Handle("GET /territories/opcine.geojson", s.authMiddleware(http.HandlerFunc(territoriesH.HandleGetMunicipalitiesGeoJSON)))
	s.mux.Handle("GET /territories/naselja.geojson", s.authMiddleware(http.HandlerFunc(territoriesH.HandleGetSettlementsGeoJSON)))
	s.mux.Handle("GET /territories/sektori.geojson", s.authMiddleware(http.HandlerFunc(territoriesH.HandleGetSektoriGeoJSON)))
	s.mux.Handle("GET /territories/branjena-podrucja.geojson", s.authMiddleware(http.HandlerFunc(territoriesH.HandleGetBranjenaPodrucjaGeoJSON)))
	s.mux.Handle("GET /territories/zupanije.csv", s.authMiddleware(http.HandlerFunc(territoriesH.ExportCountiesCSV)))
	s.mux.Handle("GET /territories/gradovi-i-opcine.csv", s.authMiddleware(http.HandlerFunc(territoriesH.ExportMunicipalitiesCSV)))
	s.mux.Handle("GET /territories/naselja.csv", s.authMiddleware(http.HandlerFunc(territoriesH.ExportSettlementsCSV)))
	s.mux.Handle("POST /territories/uvoz", s.authMiddleware(http.HandlerFunc(territoriesH.HandleImportTerritoriesCSV)))
	s.mux.Handle("GET /territories/counties/new", s.authMiddleware(http.HandlerFunc(territoriesH.ShowCountyForm)))
	s.mux.Handle("GET /territories/counties/{id}/edit", s.authMiddleware(http.HandlerFunc(territoriesH.ShowCountyForm)))
	s.mux.Handle("GET /territories/counties/{id}", s.authMiddleware(http.HandlerFunc(territoriesH.ShowCounty)))
	s.mux.Handle("POST /territories/counties/{id}/sluzbe", s.authMiddleware(http.HandlerFunc(territoriesH.HandleSaveSluzba)))
	s.mux.Handle("POST /territories/counties/{id}/sluzbe/{sluzba}/obrisi", s.authMiddleware(http.HandlerFunc(territoriesH.HandleDeleteSluzba)))
	s.mux.Handle("GET /territories/municipalities/new", s.authMiddleware(http.HandlerFunc(territoriesH.ShowMunicipalityForm)))
	s.mux.Handle("GET /territories/municipalities/{id}", s.authMiddleware(http.HandlerFunc(territoriesH.ShowMunicipality)))
	s.mux.Handle("GET /territories/municipalities/{id}/edit", s.authMiddleware(http.HandlerFunc(territoriesH.ShowMunicipalityForm)))
	s.mux.Handle("GET /api/counties", s.authMiddleware(http.HandlerFunc(territoriesH.HandleGetCountiesAPI)))
	s.mux.Handle("GET /api/counties/{countyID}/municipalities", s.authMiddleware(http.HandlerFunc(territoriesH.HandleGetMunicipalitiesAPI)))
	s.mux.Handle("GET /api/municipalities/{municipalityID}/settlements", s.authMiddleware(http.HandlerFunc(territoriesH.HandleGetSettlementsAPI)))
	s.mux.Handle("GET /api/prijepis/ugrozeno", s.authMiddleware(http.HandlerFunc(territoriesH.HandleRazrijesiUgrozenoAPI)))
	s.mux.Handle("GET /api/sections/{code}/territories", s.authMiddleware(http.HandlerFunc(territoriesH.HandleGetSectionTerritoriesAPI)))

	// Upravljanje jedinicama (CRUD)
	s.mux.Handle("POST /territories/county/create", s.authMiddleware(http.HandlerFunc(territoriesH.HandleCreateCounty)))
	s.mux.Handle("POST /territories/county/update", s.authMiddleware(http.HandlerFunc(territoriesH.HandleUpdateCounty)))
	s.mux.Handle("POST /territories/county/delete", s.authMiddleware(http.HandlerFunc(territoriesH.HandleDeleteCounty)))
	s.mux.Handle("POST /territories/municipality/create", s.authMiddleware(http.HandlerFunc(territoriesH.HandleCreateMunicipality)))
	s.mux.Handle("POST /territories/municipality/update", s.authMiddleware(http.HandlerFunc(territoriesH.HandleUpdateMunicipality)))
	s.mux.Handle("POST /territories/municipality/delete", s.authMiddleware(http.HandlerFunc(territoriesH.HandleDeleteMunicipality)))
	s.mux.Handle("POST /api/settlements/create", s.authMiddleware(http.HandlerFunc(territoriesH.HandleCreateSettlementAPI)))
	s.mux.Handle("POST /api/settlements/update", s.authMiddleware(http.HandlerFunc(territoriesH.HandleUpdateSettlementAPI)))
	s.mux.Handle("POST /api/settlements/delete", s.authMiddleware(http.HandlerFunc(territoriesH.HandleDeleteSettlementAPI)))

	// Registar vodomjernih postaja
	s.mux.Handle("GET /stations", s.authMiddleware(http.HandlerFunc(stationsH.ShowStations)))
	s.mux.Handle("GET /stations/jutarnji.xlsx", s.authMiddleware(http.HandlerFunc(stationsH.JutarnjiXLSX)))
	s.mux.Handle("GET /stations/new", s.authMiddleware(http.HandlerFunc(stationsH.ShowStationForm)))
	s.mux.Handle("GET /stations/{id}", s.authMiddleware(http.HandlerFunc(stationsH.ShowStation)))
	s.mux.Handle("GET /stations/{id}/historijat", s.authMiddleware(http.HandlerFunc(stationsH.HistorijatLetve)))
	s.mux.Handle("GET /stations/{id}/historijat/uredi", s.authMiddleware(http.HandlerFunc(stationsH.ObrazacHistorijata)))
	s.mux.Handle("GET /readings/station/{id}/izvjesce.xlsx",
		s.authMiddleware(http.HandlerFunc(readingsH.IzvjesceOcitanjaXLSX)))
	s.mux.Handle("GET /stations/{id}/paket.cop", s.samoAdmin(http.HandlerFunc(stationsH.IzveziPaket)))
	s.mux.Handle("POST /stations/{id}/paket/pregled", s.samoAdmin(http.HandlerFunc(stationsH.PregledPaketa)))
	s.mux.Handle("POST /stations/{id}/paket/ugradi", s.samoAdmin(http.HandlerFunc(stationsH.UgradiPaket)))
	s.mux.Handle("GET /stations/{id}/izvjesce.xlsx", s.authMiddleware(http.HandlerFunc(stationsH.IzvjesceLetveXLSX)))
	s.mux.Handle("GET /stations/{id}/edit", s.authMiddleware(http.HandlerFunc(stationsH.ShowStationForm)))
	s.mux.Handle("GET /api/stations", s.authMiddleware(http.HandlerFunc(stationsH.HandleListStationsAPI)))
	s.mux.Handle("POST /api/stations/create", s.authMiddleware(http.HandlerFunc(stationsH.HandleCreateStationAPI)))
	s.mux.Handle("POST /api/stations/update", s.authMiddleware(http.HandlerFunc(stationsH.HandleUpdateStationAPI)))
	s.mux.Handle("POST /api/stations/delete", s.authMiddleware(http.HandlerFunc(stationsH.HandleDeleteStationAPI)))

	// Registar vodnih tijela
	s.mux.Handle("GET /watercourses", s.authMiddleware(http.HandlerFunc(watercoursesH.ShowWatercourses)))
	s.mux.Handle("GET /structures", s.authMiddleware(http.HandlerFunc(structuresH.ShowStructures)))
	s.rutaRegistaraObjekata(structuresH)
	s.mux.Handle("GET /readings", s.authMiddleware(http.HandlerFunc(readingsH.ShowOverview)))
	s.mux.Handle("GET /readings/new", s.authMiddleware(http.HandlerFunc(readingsH.ShowForm)))
	s.mux.Handle("GET /readings/edit/{id}", s.authMiddleware(http.HandlerFunc(readingsH.ShowForm)))
	s.mux.Handle("GET /readings/station/{id}", s.authMiddleware(http.HandlerFunc(readingsH.ShowHistory)))
	s.mux.Handle("GET /readings/station/{id}/graf", s.authMiddleware(http.HandlerFunc(readingsH.ShowGraf)))
	s.mux.Handle("GET /readings/station/{id}/uvoz-izvoz", s.authMiddleware(http.HandlerFunc(readingsH.ShowUvozIzvoz)))
	s.mux.Handle("GET /readings/station/{id}/izvoz.csv", s.authMiddleware(http.HandlerFunc(readingsH.HandleArhivaIzvoz)))
	s.mux.Handle("POST /readings/station/{id}/uvoz", s.authMiddleware(http.HandlerFunc(readingsH.HandleArhivaUvoz)))
	s.mux.Handle("POST /readings/station/{id}/zalijepi", s.authMiddleware(http.HandlerFunc(readingsH.HandleZalijepiPregled)))
	s.mux.Handle("POST /readings/station/{id}/zalijepi/potvrdi", s.authMiddleware(http.HandlerFunc(readingsH.HandleZalijepiPotvrda)))
	s.mux.Handle("POST /readings/station/{id}/javni", s.authMiddleware(http.HandlerFunc(readingsH.HandlePreuzmiJavno)))
	s.mux.Handle("POST /readings/station/{id}/uvoz/potvrdi", s.authMiddleware(http.HandlerFunc(readingsH.HandleArhivaPotvrda)))
	s.mux.Handle("POST /readings/station/{id}/kvar-uredjaja", s.authMiddleware(http.HandlerFunc(readingsH.OznaciKvarUredjaja)))
	s.mux.Handle("POST /readings/station/{id}/kvar-uredjaja/{kvar}/zatvori", s.authMiddleware(http.HandlerFunc(readingsH.ZatvoriKvarUredjaja)))
	s.mux.Handle("POST /readings/station/{id}/kvar-uredjaja/{kvar}/obrisi", s.authMiddleware(http.HandlerFunc(readingsH.ObrisiKvarUredjaja)))

	// Izvoz i ispravak operativnih očitanja. Iste tri rute i za postaju i za
	// objekt, jer i jedno i drugo nosi letvu.
	for _, vrsta := range []string{"station", "structure"} {
		s.mux.Handle("GET /readings/"+vrsta+"/{id}/ocitanja.csv", s.authMiddleware(http.HandlerFunc(readingsH.HandleOcitanjaIzvoz)))
		s.mux.Handle("POST /readings/"+vrsta+"/{id}/ocitanja/uvoz", s.authMiddleware(http.HandlerFunc(readingsH.HandleOcitanjaUvoz)))
		s.mux.Handle("POST /readings/"+vrsta+"/{id}/ocitanja/potvrdi", s.authMiddleware(http.HandlerFunc(readingsH.HandleOcitanjaPotvrda)))
	}
	s.mux.Handle("GET /readings/structure/{id}", s.authMiddleware(http.HandlerFunc(readingsH.ShowHistory)))
	s.mux.Handle("GET /readings/structure/{id}/uvoz-izvoz", s.authMiddleware(http.HandlerFunc(readingsH.ShowUvozIzvoz)))
	s.mux.Handle("POST /readings/create", s.authMiddleware(http.HandlerFunc(readingsH.HandleCreate)))
	s.mux.Handle("POST /readings/update", s.authMiddleware(http.HandlerFunc(readingsH.HandleUpdate)))
	s.mux.Handle("POST /readings/delete", s.authMiddleware(http.HandlerFunc(readingsH.HandleDelete)))
	s.mux.Handle("POST /readings/follow", s.authMiddleware(samoNaCvoru(zaPovijest, http.HandlerFunc(readingsH.HandleFollow))))
	s.mux.Handle("GET /structures/new", s.authMiddleware(http.HandlerFunc(structuresH.ShowStructureForm)))
	s.mux.Handle("GET /structures/{id}", s.authMiddleware(http.HandlerFunc(structuresH.ShowStructure)))
	s.mux.Handle("GET /structures/{id}/edit", s.authMiddleware(http.HandlerFunc(structuresH.ShowStructureForm)))
	s.mux.Handle("POST /structures/create", s.authMiddleware(http.HandlerFunc(structuresH.HandleCreate)))
	s.mux.Handle("POST /structures/update", s.authMiddleware(http.HandlerFunc(structuresH.HandleUpdate)))
	s.mux.Handle("POST /structures/delete", s.authMiddleware(http.HandlerFunc(structuresH.HandleDelete)))
	s.mux.Handle("POST /api/structures/geometry", s.authMiddleware(http.HandlerFunc(structuresH.HandleGeometryAPI)))
	s.mux.Handle("GET /watercourses/new", s.authMiddleware(http.HandlerFunc(watercoursesH.ShowWatercourseForm)))
	s.mux.Handle("GET /watercourses/{code}", s.authMiddleware(http.HandlerFunc(watercoursesH.ShowWatercourse)))
	s.mux.Handle("GET /watercourses/{code}/edit", s.authMiddleware(http.HandlerFunc(watercoursesH.ShowWatercourseForm)))
	s.mux.Handle("GET /api/watercourses", s.authMiddleware(http.HandlerFunc(watercoursesH.HandleListWatercoursesAPI)))
	s.mux.Handle("POST /api/watercourses/create", s.authMiddleware(http.HandlerFunc(watercoursesH.HandleCreateWatercourseAPI)))
	s.mux.Handle("POST /api/watercourses/update", s.authMiddleware(http.HandlerFunc(watercoursesH.HandleUpdateWatercourseAPI)))
	s.mux.Handle("POST /api/watercourses/geometry", s.authMiddleware(http.HandlerFunc(watercoursesH.HandleUpdateWatercourseGeometryAPI)))
	s.mux.Handle("POST /api/watercourses/delete", s.authMiddleware(http.HandlerFunc(watercoursesH.HandleDeleteWatercourseAPI)))
	s.mux.Handle("POST /api/stations/watercourse", s.authMiddleware(http.HandlerFunc(watercoursesH.HandleAssignStationWatercourseAPI)))

	// Registar slivova: slivovi između letvi, na njima rijeke, letve i kvazi-kišomjeri
	// Karta: sve ucrtano na jednoj karti, sa slojevima (Odluke (3. 11. 2026.))
	kartaH := NewKartaHandler(
		func(ctx context.Context) ([]models.Structure, error) {
			return s.structureService.List(ctx, "", 0, "", "")
		},
		func(ctx context.Context) ([]models.Watercourse, error) {
			return s.watercourseService.ListWatercourses(ctx, "", "", false)
		},
		func(ctx context.Context) ([]models.Station, error) {
			return s.stationService.ListStations(ctx, "", "", "", false)
		},
		func(context.Context) ([]models.Section, error) { return s.sectionService.ListSections("", 0, "") },
		func() KartaPostavke { return s.karta }, s.templates["karta.html"])
	s.mux.Handle("GET /karta", s.authMiddleware(http.HandlerFunc(kartaH.ShowKarta)))
	s.mux.Handle("GET /karta/podaci.json", s.authMiddleware(http.HandlerFunc(kartaH.HandlePodaci)))
	kartaH.SetUredjivanje(KartaUredjivanje{
		SmijeObjekt: s.structureService.CanEdit,
		SmijeLetvu: func(perms *models.UserPermissions, st *models.Station) bool {
			return s.stationService.ProvjeriIzmjenu(perms, st) == nil
		},
		Objekt:       s.structureService.Get,
		Tok:          s.watercourseService.GetWatercourse,
		PolozajLetve: s.stationService.PostaviPolozaj,
	})
	s.mux.Handle("GET /karta/objekt/{id}", s.authMiddleware(http.HandlerFunc(kartaH.HandleObjekt)))
	s.mux.Handle("GET /karta/vodotok/{kod}", s.authMiddleware(http.HandlerFunc(kartaH.HandleTok)))
	s.mux.Handle("POST /karta/letva/{id}/polozaj", s.authMiddleware(http.HandlerFunc(kartaH.HandlePolozajLetve)))
	kartaH.SetGranice(territoriesH.GranicePodrucja)
	s.mux.Handle("GET /karta/podrucja/{datoteka}", s.authMiddleware(http.HandlerFunc(kartaH.HandlePodrucje)))
	slivH := NewSlivoviHandler(func() *service.KisomjerService { return s.kisomjeri }, s.watercourseService, s.stationService,
		func(ime string) *template.Template { return s.templates[ime] }, func() KartaPostavke { return s.karta })
	slivH.SetKisa(s.podaciKiseSlivova)
	slivH.SetSnijeg(func() *snijeg.Izvor { return s.snijeg })
	s.mux.Handle("GET /slivovi", s.authMiddleware(http.HandlerFunc(slivH.ShowSlivovi)))
	if s.dhmzKlijent == nil {
		s.dhmzKlijent = &dhmz.Klijent{}
	}
	vrijemeH := &VrijemeHandler{dhmz: s.dhmzKlijent, org: s.orgService,
		kisomjeri: func() *service.KisomjerService { return s.kisomjeri },
		mjerenja:  func() *kisomjeri.Spremiste { return s.kisMjerenja }}
	s.vrijemeH = vrijemeH
	s.mux.Handle("GET /vrijeme/podrucje", s.authMiddleware(http.HandlerFunc(vrijemeH.ShowPloca)))
	s.mux.Handle("GET /vrijeme/kisa-slivova", s.authMiddleware(http.HandlerFunc(s.ShowKisaSlivova)))
	s.mux.Handle("GET /razmjena/plocica", s.authMiddleware(http.HandlerFunc(s.ShowRazmjena)))
	s.mux.Handle("GET /razmjena/znak", s.authMiddleware(http.HandlerFunc(s.ShowRazmjenaZnak)))
	// Razmjena kroz web tunel: bez prijave korisnika, jer se čvor dokazuje
	// ključem unutar TLS-a koji teče kroz WebSocket; nepoznati ključ ne prolazi.
	if s.peersService != nil {
		s.mux.Handle("GET "+razmjena.PutTunela, ograditiTunel(s.peersService.TunelHandler()))
	}
	// Sastajalište za WEB sync, isto bez prijave korisnika (ograda_signala.go)
	s.mux.Handle("GET "+razmjena.PutSignala, ograditiSignal(http.HandlerFunc(s.handleSignal)))
	// Brojke podataka stoje na početnoj stranici, pa su samo za prijavljene:
	// uz zbrojeve nose i najviše izmjerene vodostaje, ali samo računu koji
	// vidi Očitanja (ShowBrojke).
	s.mux.Handle("GET /podaci/brojke", s.authMiddleware(http.HandlerFunc(s.ShowBrojke)))
	s.mux.Handle("GET /slivovi/kisomjer/new", s.authMiddleware(http.HandlerFunc(slivH.ShowKisomjerForm)))
	s.mux.Handle("GET /slivovi/kisomjer/{code}/edit", s.authMiddleware(http.HandlerFunc(slivH.ShowKisomjerForm)))
	// Stranica kišomjera: očitanja (svježe i prognoza) i historijat (arhiva)
	kisH := &KisomjerStranicaHandler{svc: func() *service.KisomjerService { return s.kisomjeri },
		arhiva: s.Arhiva, mjerenja: func() *kisomjeri.Spremiste { return s.kisMjerenja },
		tmpl: func(ime string) *template.Template { return s.templates[ime] }, snijeg: func() *snijeg.Izvor { return s.snijeg }}
	s.mux.Handle("GET /slivovi/kisomjer/{code}", s.authMiddleware(http.HandlerFunc(kisH.ShowOcitanja)))
	s.mux.Handle("GET /slivovi/kisomjer/{code}/historijat", s.authMiddleware(http.HandlerFunc(kisH.ShowHistorijat)))
	s.mux.Handle("GET /api/slivovi", s.authMiddleware(http.HandlerFunc(slivH.HandleListAPI)))
	s.mux.Handle("POST /api/slivovi/kisomjer/create", s.authMiddleware(http.HandlerFunc(slivH.HandleCreate)))
	s.mux.Handle("POST /api/slivovi/kisomjer/update", s.authMiddleware(http.HandlerFunc(slivH.HandleUpdate)))
	s.mux.Handle("POST /api/slivovi/kisomjer/delete", s.authMiddleware(http.HandlerFunc(slivH.HandleDelete)))
	s.mux.Handle("POST /api/slivovi/kisomjer/polozaji", s.authMiddleware(http.HandlerFunc(slivH.HandlePolozaji)))
	s.mux.Handle("POST /api/slivovi/sliv", s.authMiddleware(http.HandlerFunc(slivH.HandleSliv)))
	s.mux.Handle("POST /api/slivovi/sliv/delete", s.authMiddleware(http.HandlerFunc(slivH.HandleDeleteSliv)))

	// Što ovo računalo prati: pretplate na kanale; stranicu vidi svaki prijavljeni
	subsH := NewSubscriptionsHandler(s.peersService, func() *pretplate.Tablica { return s.pretplate }, s.orgService, s.templates["pretplate.html"])
	subsH.osnovaCtx = func() (context.Context, context.CancelFunc) {
		return s.gasenje.zaTok(context.Background())
	}
	s.mux.Handle("GET /pretplate", s.authMiddleware(http.HandlerFunc(subsH.ShowSubscriptions)))
	// mijenja samo globalni administrator, s ovog računala ili iz lokalne
	// mreže; ostali stranicu samo gledaju (Odluke (30. 10. 2026.), 6)
	s.mux.Handle("POST /pretplate/dodaj", s.authMiddleware(smijePratiti(http.HandlerFunc(subsH.HandleAdd))))
	s.mux.Handle("POST /pretplate/ukloni", s.authMiddleware(smijePratiti(http.HandlerFunc(subsH.HandleRemove))))
	s.mux.Handle("POST /pretplate/obrisi", s.authMiddleware(smijePratiti(http.HandlerFunc(subsH.HandlePurge))))
	subsH.postavkeCvora = s.postavkeStranice
	s.mux.Handle("POST /pretplate/postavke-cvora", s.samoAdmin(s.spremiPostavkeCvora("/pretplate", http.HandlerFunc(subsH.ShowSubscriptions))))

	// Održavanje baze: brojke, sažimanje, VACUUM, izvoz i uvoz kanala
	dbH := NewDBMaintHandler(func() *sql.DB { return s.db }, s.recorder, s.peersService, func() string { return s.dbPath }, s.templates["baza.html"])
	// Dugi poslovi: stranica pita kako stoje dok traju.
	s.mux.Handle("GET /poslovi/{id}", s.authMiddleware(http.HandlerFunc(s.StanjePosla)))

	izvoriH := NewIzvoriHandler(func() string { return s.arhivaPut }, func() string { return s.podaciDir },
		s.PostaviIzvor, s.templates["izvori.html"])
	izvoriH.svjeza = s.stanjeSvjezeArhive
	s.mux.Handle("GET /administracija/izvori", s.samoAdmin(http.HandlerFunc(izvoriH.ShowIzvori)))

	obracunH := NewObracunPostavkeHandler(func() *service.ObracunService { return s.obracunService }, s.templates["obracun_postavke.html"])
	s.mux.Handle("GET /administracija/obracun", s.samoAdmin(http.HandlerFunc(obracunH.ShowPostavke)))
	s.mux.Handle("POST /administracija/obracun/blagdani", s.samoAdmin(http.HandlerFunc(obracunH.HandleSpremiBlagdan)))
	s.mux.Handle("POST /administracija/obracun/blagdani/{id}/makni", s.samoAdmin(http.HandlerFunc(obracunH.HandleMakniBlagdan)))
	s.mux.Handle("POST /administracija/obracun/koeficijenti", s.samoAdmin(http.HandlerFunc(obracunH.HandleSpremiKoeficijente)))
	s.mux.Handle("POST /administracija/obracun/radno-vrijeme", s.samoAdmin(http.HandlerFunc(obracunH.HandleSpremiRadnoVrijeme)))
	journalsH.SetObracun(func() *service.ObracunService { return s.obracunService })
	journalsH.SetIzvjesca(func() *service.IzvjescaService { return s.izvjescaService })

	aktiH := NewAktiHandler(func() *service.AktService { return s.akti }, s.userService, s.stationService,
		s.templates["akti.html"], s.templates["akt_form.html"], s.templates["akt.html"], s.templates["primatelji.html"])
	aktiH.SetSpranca(s.templates["spranca.html"])
	aktiH.SetOcitanja(s.readingService)
	// akti su ovdje dnevnik-svjesni: aktivna obrana je otvoren dnevnik COP-a
	aktiH.SetPosta(s.templates["posta_racun.html"], s.templates["administracija_posta.html"])
	aktiH.SetSanducic(s.templates["posta_sanducic.html"], s.templates["posta_pismo.html"], s.templates["posta_novo.html"])
	s.mux.Handle("POST /posta/pismo", s.authMiddleware(http.HandlerFunc(aktiH.HandlePismoRadnja)))
	s.mux.Handle("POST /posta/radnja", s.authMiddleware(http.HandlerFunc(aktiH.HandleSkupnaRadnja)))
	s.mux.Handle("GET /posta/adrese.json", s.authMiddleware(http.HandlerFunc(aktiH.AdreseJSON)))
	aktiH.SetPotpis(s.templates["posta_potpis.html"])
	aktiH.SetZig(s.templates["sektor.html"])
	aktiH.SetOpcije(s.templates["administracija_opcije.html"])
	aktiH.SetPrijavaIzvana(s.templates["administracija_prijava_izvana.html"])
	s.mux.Handle("GET /administracija/opcije", s.samoAdmin(http.HandlerFunc(aktiH.ShowOpcije)))
	s.mux.Handle("POST /administracija/opcije", s.samoAdmin(http.HandlerFunc(aktiH.HandleOpcije)))
	aktiH.postavkeCvora = s.postavkeStranice
	aktiH.SetTema(s.templates["administracija_tema.html"])
	s.mux.Handle("GET /administracija/tema", s.samoAdmin(http.HandlerFunc(aktiH.ShowTema)))
	s.mux.Handle("POST /administracija/tema", s.samoAdmin(http.HandlerFunc(aktiH.HandleTema)))
	s.mux.Handle("POST /administracija/tema/pregled", s.samoAdmin(http.HandlerFunc(aktiH.PregledTeme)))
	aktiH.SetPostavkeKarte(s.templates["administracija_karte.html"])
	s.mux.Handle("GET /administracija/karte", s.samoAdmin(http.HandlerFunc(aktiH.ShowPostavkeKarte)))
	s.mux.Handle("POST /administracija/karte", s.samoAdmin(http.HandlerFunc(aktiH.HandlePostavkeKarte)))
	s.mux.Handle("POST /administracija/karte/postavke-cvora", s.samoAdmin(s.spremiPostavkeCvora("/administracija/karte", http.HandlerFunc(aktiH.ShowPostavkeKarte))))
	s.mux.Handle("POST /administracija/karte/ikona", s.samoAdmin(http.HandlerFunc(aktiH.HandleVlastitaIkona)))
	s.mux.Handle("POST /administracija/karte/ikona/obrisi", s.samoAdmin(http.HandlerFunc(aktiH.HandleObrisiIkonu)))
	aktiH.SetPeers(s.peersService)
	aktiH.SetPrijenosKarte(func() *vektorskakarta.Prijenos { return s.prijenosKarte })
	s.mux.Handle("POST /administracija/karte/vektorska", s.samoAdmin(http.HandlerFunc(aktiH.HandleUcitajKartu)))
	s.mux.Handle("GET /administracija/karte/vektorska.cop", s.samoAdmin(http.HandlerFunc(aktiH.HandleIzveziKartu)))
	s.mux.Handle("POST /administracija/karte/vektorska/makni", s.samoAdmin(http.HandlerFunc(aktiH.HandleMakniKartu)))
	s.mux.Handle("GET /karta/vektor/{ime}", s.authMiddleware(http.HandlerFunc(ServeVektorskaKarta)))
	// žig je na stranici sektora (Odluke (30. 10. 2026.)); stare adrese ostaju
	s.mux.Handle("GET /organizacija/sektori/{id}", s.authMiddleware(http.HandlerFunc(aktiH.ShowSektor)))
	s.mux.Handle("POST /organizacija/sektori/{id}/zig", s.authMiddleware(http.HandlerFunc(aktiH.HandleZig)))
	s.mux.Handle("GET /organizacija/sektori/{id}/zig/slika", s.authMiddleware(http.HandlerFunc(aktiH.ZigSlika)))
	s.mux.Handle("GET /administracija/zig", s.authMiddleware(http.HandlerFunc(aktiH.ShowZig)))
	s.mux.Handle("POST /administracija/zig", s.authMiddleware(http.HandlerFunc(aktiH.HandleZig)))
	s.mux.Handle("GET /administracija/zig/slika", s.authMiddleware(http.HandlerFunc(aktiH.ZigSlika)))
	s.mux.Handle("POST /profile/potpis-slika", s.authMiddleware(http.HandlerFunc(aktiH.HandlePotpisSlika)))
	s.mux.Handle("GET /profile/potpis-slika", s.authMiddleware(http.HandlerFunc(aktiH.PotpisSlika)))
	s.mux.Handle("GET /posta/logo.png", s.authMiddleware(http.HandlerFunc(aktiH.Logo)))
	s.mux.Handle("GET /profile/potpis", s.authMiddleware(http.HandlerFunc(aktiH.ShowPotpis)))
	s.mux.Handle("POST /profile/potpis", s.authMiddleware(http.HandlerFunc(aktiH.HandlePotpis)))
	aktiH.SetImenik(s.templates["imenik_exchange.html"], s.poslovi)
	s.mux.Handle("GET /users/exchange", s.authMiddleware(http.HandlerFunc(aktiH.ShowImenik)))
	s.mux.Handle("POST /users/exchange", s.authMiddleware(http.HandlerFunc(aktiH.HandleImenikPrimijeni)))
	s.mux.Handle("POST /users/exchange/usporedi", s.authMiddleware(http.HandlerFunc(aktiH.HandleImenikUsporedi)))
	s.mux.Handle("GET /posta/novo", s.authMiddleware(http.HandlerFunc(aktiH.ShowNovoPismo)))
	s.mux.Handle("POST /posta/novo", s.authMiddleware(http.HandlerFunc(aktiH.HandlePosaljiPismo)))
	s.mux.Handle("GET /posta", s.authMiddleware(http.HandlerFunc(aktiH.ShowSanducic)))
	s.mux.Handle("GET /posta/pismo", s.authMiddleware(http.HandlerFunc(aktiH.ShowPismo)))
	s.mux.Handle("GET /posta/privitak", s.authMiddleware(http.HandlerFunc(aktiH.Privitak)))
	s.mux.Handle("GET /administracija/posta", s.samoAdmin(http.HandlerFunc(aktiH.ShowAdminPosta)))
	s.mux.Handle("POST /administracija/posta", s.samoAdmin(http.HandlerFunc(aktiH.HandleAdminPosta)))
	s.mux.Handle("POST /administracija/posta/proba", s.samoAdmin(http.HandlerFunc(aktiH.HandleProbnoPismo)))
	// račun koji s ovog čvora šalje PIN za prijavu izvana i sklopka
	aktiH.SetDrugiKorak(func() *service.DrugiKorak { return s.drugiKorak })
	s.mux.Handle("GET /administracija/prijava-izvana", s.samoAdmin(http.HandlerFunc(aktiH.ShowPrijavaIzvana)))
	s.mux.Handle("POST /administracija/posta/pin", s.samoAdmin(http.HandlerFunc(aktiH.HandlePINPosiljatelj)))
	s.mux.Handle("POST /administracija/posta/pin/proba", s.samoAdmin(http.HandlerFunc(aktiH.HandlePINProba)))
	s.mux.Handle("POST /administracija/posta/pin/sklopka", s.samoAdmin(http.HandlerFunc(aktiH.HandlePINSklopka)))
	s.mux.Handle("GET /profile/posta", s.authMiddleware(http.HandlerFunc(aktiH.ShowPosta)))
	s.mux.Handle("POST /profile/posta", s.authMiddleware(http.HandlerFunc(aktiH.HandlePosta)))
	s.mux.Handle("GET /akti", s.authMiddleware(http.HandlerFunc(aktiH.ShowPopis)))
	s.mux.Handle("GET /akti/novi", s.authMiddleware(http.HandlerFunc(aktiH.ShowForm)))
	s.mux.Handle("POST /akti/novi", s.authMiddleware(http.HandlerFunc(aktiH.HandleCreate)))
	s.mux.Handle("GET /akti/primatelji", s.authMiddleware(http.HandlerFunc(aktiH.ShowPrimatelji)))
	s.mux.Handle("POST /akti/primatelji", s.authMiddleware(http.HandlerFunc(aktiH.HandleSavePrimatelj)))
	s.mux.Handle("POST /akti/primatelji/{id}/obrisi", s.authMiddleware(http.HandlerFunc(aktiH.HandleObrisiPrimatelja)))
	s.mux.Handle("GET /akti/spranca", s.authMiddleware(http.HandlerFunc(aktiH.ShowSpranca)))
	s.mux.Handle("POST /akti/spranca", s.authMiddleware(http.HandlerFunc(aktiH.HandleSpranca)))
	s.mux.Handle("GET /akti/{id}", s.authMiddleware(http.HandlerFunc(aktiH.ShowAkt)))
	s.mux.Handle("POST /akti/{id}/tekst", s.authMiddleware(http.HandlerFunc(aktiH.HandleTekst)))
	s.mux.Handle("POST /akti/{id}/vodostaj", s.authMiddleware(http.HandlerFunc(aktiH.HandleVodostaj)))
	s.mux.Handle("GET /akti/{id}/akt.pdf", s.authMiddleware(http.HandlerFunc(aktiH.IzvoziPDF)))
	s.mux.Handle("POST /akti/{id}/ovjeri", s.authMiddleware(http.HandlerFunc(aktiH.HandleOvjeri)))
	s.mux.Handle("POST /akti/{id}/storno", s.authMiddleware(http.HandlerFunc(aktiH.HandleStorno)))
	s.mux.Handle("POST /akti/{id}/oznaka", s.authMiddleware(http.HandlerFunc(aktiH.HandleRijesiOznaku)))
	s.mux.Handle("POST /akti/{id}/slozi-primatelje", s.authMiddleware(http.HandlerFunc(aktiH.HandleSloziPrimatelje)))
	s.mux.Handle("GET /akti/{id}/za-ispis.pdf", s.authMiddleware(http.HandlerFunc(aktiH.IzvoziZaIspis)))
	s.mux.Handle("POST /akti/{id}/sken", s.authMiddleware(http.HandlerFunc(aktiH.HandleUcitajSken)))
	s.mux.Handle("POST /akti/{id}/zamjena-skena", s.authMiddleware(http.HandlerFunc(aktiH.HandleZamijeniSken)))
	s.mux.Handle("GET /akti/{id}/sken/{sazetak}", s.authMiddleware(http.HandlerFunc(aktiH.IzvoziZamijenjeniSken)))
	s.mux.Handle("POST /akti/{id}/posalji", s.authMiddleware(http.HandlerFunc(aktiH.HandlePosalji)))
	s.mux.Handle("POST /akti/{id}/obrisi", s.authMiddleware(http.HandlerFunc(aktiH.HandleObrisi)))

	mtsH := NewMtsHandler(func() *service.MtsService { return s.mtsService }, s.userService, s.sectionService, s.journalService,
		func(ime string) *template.Template { return s.templates[ime] })
	mtsH.SetStructures(s.structureService)
	mtsH.SetOrg(s.orgService)
	s.mux.Handle("GET /sredstva", s.authMiddleware(http.HandlerFunc(mtsH.ShowPregled)))
	s.mux.Handle("GET /sredstva/promet", s.authMiddleware(http.HandlerFunc(mtsH.ShowPromet)))
	s.mux.Handle("GET /sredstva/mts.xlsx", s.authMiddleware(http.HandlerFunc(mtsH.IzvoziTablicu)))
	s.mux.Handle("GET /sredstva/promet.xlsx", s.authMiddleware(http.HandlerFunc(mtsH.IzvoziPromet)))
	s.mux.Handle("GET /sredstva/potrebe.xlsx", s.authMiddleware(http.HandlerFunc(mtsH.IzvoziPotrebe)))
	s.mux.Handle("GET /sredstva/katalog", s.authMiddleware(http.HandlerFunc(mtsH.ShowKatalog)))
	s.mux.Handle("POST /sredstva/katalog", s.authMiddleware(http.HandlerFunc(mtsH.HandleSaveVrsta)))
	s.mux.Handle("POST /sredstva/katalog/{id}", s.authMiddleware(http.HandlerFunc(mtsH.HandleSaveVrsta)))
	s.mux.Handle("POST /sredstva/katalog/{id}/obrisi", s.authMiddleware(http.HandlerFunc(mtsH.HandleObrisiVrstu)))
	s.mux.Handle("GET /sredstva/na-terenu", s.authMiddleware(http.HandlerFunc(mtsH.ShowNaTerenu)))
	s.mux.Handle("GET /sredstva/gdje/{vrsta}", s.authMiddleware(http.HandlerFunc(mtsH.ShowGdjeIma)))
	s.mux.Handle("GET /sredstva/skladista/novo", s.authMiddleware(http.HandlerFunc(mtsH.ShowSkladisteForm)))
	s.mux.Handle("POST /sredstva/skladista", s.authMiddleware(http.HandlerFunc(mtsH.HandleSaveSkladiste)))
	s.mux.Handle("GET /sredstva/skladista/{id}", s.authMiddleware(http.HandlerFunc(mtsH.ShowSkladiste)))
	s.mux.Handle("GET /sredstva/skladista/{id}/uredi", s.authMiddleware(http.HandlerFunc(mtsH.ShowSkladisteForm)))
	s.mux.Handle("POST /sredstva/skladista/{id}", s.authMiddleware(http.HandlerFunc(mtsH.HandleSaveSkladiste)))
	s.mux.Handle("GET /sredstva/skladista/{id}/promet/novo", s.authMiddleware(http.HandlerFunc(mtsH.ShowPrometForm)))
	s.mux.Handle("POST /sredstva/skladista/{id}/promet", s.authMiddleware(http.HandlerFunc(mtsH.HandleSavePromet)))
	s.mux.Handle("GET /sredstva/skladista/{id}/popis", s.authMiddleware(http.HandlerFunc(mtsH.ShowPopisNovo)))
	s.mux.Handle("GET /sredstva/skladista/{id}/potrebe", s.authMiddleware(http.HandlerFunc(mtsH.ShowPotrebe)))
	s.mux.Handle("POST /sredstva/skladista/{id}/potrebe", s.authMiddleware(http.HandlerFunc(mtsH.HandleSavePotrebe)))
	s.mux.Handle("GET /sredstva/potrebe", s.authMiddleware(http.HandlerFunc(mtsH.ShowPotrebeSektora)))
	s.mux.Handle("GET /sredstva/skladista/{id}/skladiste.xlsx", s.authMiddleware(http.HandlerFunc(mtsH.IzvoziSkladiste)))
	s.mux.Handle("GET /sredstva/promet/{veza}/potvrda.xlsx", s.authMiddleware(http.HandlerFunc(mtsH.IzvoziPotvrdu)))
	s.mux.Handle("GET /sredstva/promet/{veza}/potvrda.pdf", s.authMiddleware(http.HandlerFunc(mtsH.IzvoziPotvrduPDF)))
	s.mux.Handle("GET /sredstva/na-putu/{veza}", s.authMiddleware(http.HandlerFunc(mtsH.ShowZaprimi)))
	s.mux.Handle("POST /sredstva/na-putu/{veza}", s.authMiddleware(http.HandlerFunc(mtsH.HandleZaprimi)))
	s.mux.Handle("POST /sredstva/na-putu/{veza}/manjak", s.authMiddleware(http.HandlerFunc(mtsH.HandleManjak)))
	s.mux.Handle("GET /sredstva/popisi", s.authMiddleware(http.HandlerFunc(mtsH.ShowPopisi)))
	s.mux.Handle("POST /sredstva/popisi", s.authMiddleware(http.HandlerFunc(mtsH.HandleSavePopis)))
	s.mux.Handle("GET /sredstva/popisi/{id}", s.authMiddleware(http.HandlerFunc(mtsH.ShowPopis)))
	s.mux.Handle("GET /sredstva/popisi/{id}/uredi", s.authMiddleware(http.HandlerFunc(mtsH.ShowPopisUredi)))
	s.mux.Handle("POST /sredstva/popisi/{id}", s.authMiddleware(http.HandlerFunc(mtsH.HandleSavePopis)))
	s.mux.Handle("POST /sredstva/popisi/{id}/zakljuci", s.authMiddleware(http.HandlerFunc(mtsH.HandleZakljuciPopis)))
	s.mux.Handle("POST /sredstva/popisi/{id}/obrisi", s.authMiddleware(http.HandlerFunc(mtsH.HandleObrisiPopis)))
	s.mux.Handle("POST /sredstva/popisi/{id}/otkljucaj", s.authMiddleware(http.HandlerFunc(mtsH.HandleOtkljucajPopis)))
	s.mux.Handle("GET /sredstva/popisi/{id}/inventura.xlsx", s.authMiddleware(http.HandlerFunc(mtsH.IzvoziInventuru)))

	izvjescaH := NewIzvjescaHandler(func() *service.IzvjescaService { return s.izvjescaService },
		s.templates["izvjesca.html"], s.templates["izvjesce_form.html"], s.templates["izvjesce.html"])
	s.mux.Handle("GET /izvjesca", s.authMiddleware(http.HandlerFunc(izvjescaH.ShowPopis)))
	s.mux.Handle("GET /izvjesca/novo", s.authMiddleware(http.HandlerFunc(izvjescaH.ShowNovo)))
	s.mux.Handle("POST /izvjesca", s.authMiddleware(http.HandlerFunc(izvjescaH.HandleSpremi)))
	s.mux.Handle("GET /izvjesca/{id}", s.authMiddleware(http.HandlerFunc(izvjescaH.ShowIzvjesce)))
	s.mux.Handle("GET /izvjesca/{id}/uredi", s.authMiddleware(http.HandlerFunc(izvjescaH.ShowUredi)))
	s.mux.Handle("POST /izvjesca/{id}", s.authMiddleware(http.HandlerFunc(izvjescaH.HandleSpremi)))
	s.mux.Handle("POST /izvjesca/{id}/predaj", s.authMiddleware(http.HandlerFunc(izvjescaH.HandlePredaj)))
	s.mux.Handle("POST /izvjesca/{id}/obrisi", s.authMiddleware(http.HandlerFunc(izvjescaH.HandleObrisi)))
	s.mux.Handle("GET /izvjesca/{id}/izvjesce.xlsx", s.authMiddleware(http.HandlerFunc(izvjescaH.IzvoziIzvjesce)))
	izvjescaH.SetSektorsko(s.templates["sektorsko_form.html"], s.templates["sektorsko.html"])
	izvjescaH.SetSektori(s.sektoriZaPopis)
	s.mux.Handle("GET /sektorsko-izvjesce/novo", s.authMiddleware(http.HandlerFunc(izvjescaH.ShowSektorskoNovo)))
	s.mux.Handle("POST /sektorsko-izvjesce", s.authMiddleware(http.HandlerFunc(izvjescaH.HandleSektorskoSpremi)))
	s.mux.Handle("GET /sektorsko-izvjesce/{id}", s.authMiddleware(http.HandlerFunc(izvjescaH.ShowSektorsko)))
	s.mux.Handle("GET /sektorsko-izvjesce/{id}/uredi", s.authMiddleware(http.HandlerFunc(izvjescaH.ShowSektorskoUredi)))
	s.mux.Handle("POST /sektorsko-izvjesce/{id}", s.authMiddleware(http.HandlerFunc(izvjescaH.HandleSektorskoSpremi)))
	s.mux.Handle("POST /sektorsko-izvjesce/{id}/predaj", s.authMiddleware(http.HandlerFunc(izvjescaH.HandleSektorskoPredaj)))
	s.mux.Handle("POST /sektorsko-izvjesce/{id}/povuci", s.authMiddleware(http.HandlerFunc(izvjescaH.HandleSektorskoPovuci)))
	s.mux.Handle("POST /sektorsko-izvjesce/{id}/obrisi", s.authMiddleware(http.HandlerFunc(izvjescaH.HandleSektorskoObrisi)))
	s.mux.Handle("GET /sektorsko-izvjesce/{id}/izvjesce.xlsx", s.authMiddleware(http.HandlerFunc(izvjescaH.IzvoziSektorsko)))
	izvjescaH.SetZaglavlje(func(sektor string) ZaglavljeIzvoza {
		return journalsH.ZaglavljeIzvozaDnevnika(&models.Journal{CentarSektor: sektor})
	})
	s.mux.Handle("POST /administracija/izvori", s.samoAdmin(http.HandlerFunc(izvoriH.SpremiIzvor)))
	uvozH := NewUvozHandler(func() string { return s.arhivaPut }, func() string { return s.podaciDir },
		s.IzgradiLetvu, s.templates["uvoz_niza.html"])
	uvozH.SetIzgradiUzZamjenu(s.IzgradiLetvuUzZamjenu)
	// Uvoz podataka jedne letve nije pravo nad programom nego nad letvom, pa
	// vrata puštaju svakog prijavljenog, a rukovatelj traži pravo na tu letvu
	// — isto ono koje treba i za uređivanje njezine kartice. Zahvati nad
	// cijelom arhivom (sirotani, ulaganje, izdavanje) ostaju na globalnom
	// administratoru: njih doseg po dionici ne može ograničiti.
	uvozH.SetOvlastiLetve(s.smijeUrediLetvu)
	uvozH.SetKarticaLetve(s.karticaLetve)
	uvozH.SetKoteLetve(s.koteNuleLetve)
	uvozH.SetMape(s.mapaArhive)
	s.mux.Handle("GET /administracija/uvoz-niza", s.authMiddleware(http.HandlerFunc(uvozH.ShowUvoz)))
	s.mux.Handle("POST /administracija/uvoz-niza/pregled", s.authMiddleware(http.HandlerFunc(uvozH.PregledUvoza)))
	s.mux.Handle("POST /administracija/uvoz-niza/pregled-opet", s.authMiddleware(http.HandlerFunc(uvozH.PonoviPregled)))
	uvozH.SetMakniNiz(s.MakniNiz)
	uvozH.SetNakonPospremanja(func(obrisano int) { s.peersService.ObrisanoIzKnjige(obrisano) })
	s.mux.Handle("POST /administracija/uvoz-niza/makni-niz", s.samoAdmin(http.HandlerFunc(uvozH.MakniSirotana)))
	uvozH.SetMakniSnimku(s.MakniSnimku)
	s.mux.Handle("POST /administracija/uvoz-niza/makni-snimku", s.samoAdmin(http.HandlerFunc(uvozH.MakniSnimkuBezDatoteke)))
	uvozH.SetMakniKrivulje(s.MakniKrivulje)
	s.mux.Handle("POST /administracija/uvoz-niza/makni-krivulje", s.samoAdmin(http.HandlerFunc(uvozH.MakniKrivuljeBezDatoteke)))
	s.mux.Handle("POST /administracija/uvoz-niza/zatecen", s.authMiddleware(http.HandlerFunc(uvozH.Zatecen)))
	s.mux.Handle("POST /administracija/uvoz-niza/upisi", s.authMiddleware(http.HandlerFunc(uvozH.UpisiUvoz)))
	// Posebni izvori (ARSO, eHYD, GKD, PEGELONLINE, SEBA, HIS-2000, godišnjaci
	// RHMZ-a) i povijest s HydroViewa: ista ograda po letvi i isti red
	// pregled-pa-potvrda kao na vratima.
	uvozH.SetHidroView(func() *repository.HidroViewRepository {
		if s.db == nil {
			return nil
		}
		return repository.NewHidroViewRepository(s.db)
	}, func() []byte { return s.hidroviewKljuc }, s.nazivLetvePoSifri)
	s.mux.Handle("POST /administracija/uvoz-izvora/pregled", s.authMiddleware(http.HandlerFunc(uvozH.PregledIzvora)))
	s.mux.Handle("POST /administracija/uvoz-izvora/upisi", s.authMiddleware(http.HandlerFunc(uvozH.UpisiIzvor)))
	s.mux.Handle("POST /administracija/uvoz-izvora/hidroview", s.authMiddleware(http.HandlerFunc(uvozH.PreuzmiHidroView)))
	// Krivulja nije vremenski niz pa ne prolazi kroz uvoz niza; ide svojim
	// putem, ali kroz istu ogradu po letvi i isti red pregled-pa-potvrda.
	s.mux.Handle("POST /administracija/uvoz-krivulja/pregled", s.authMiddleware(http.HandlerFunc(uvozH.PregledUvozaKrivulja)))
	s.mux.Handle("POST /administracija/uvoz-krivulja/upisi", s.authMiddleware(http.HandlerFunc(uvozH.UpisiKrivulje)))
	s.mux.Handle("POST /administracija/uvoz-profila/pregled", s.authMiddleware(http.HandlerFunc(uvozH.PregledUvozaProfila)))
	s.mux.Handle("POST /administracija/uvoz-profila/upisi", s.authMiddleware(http.HandlerFunc(uvozH.UpisiProfile)))
	uvozH.SetIzdavanje(func() string { return s.paketiDir }, s.IzdajArhivu, s.KatalogIzdanja, s.poslovi)
	uvozH.SetOcitanja(func() *sql.DB { return s.db }, func() string { return s.recorder.Cvor() })
	uvozH.SetKnjiga(s.recorder)
	s.mux.Handle("POST /administracija/ulaganje/pregled", s.samoAdmin(http.HandlerFunc(uvozH.PregledUlaganja)))
	s.mux.Handle("POST /administracija/ulaganje", s.samoAdmin(http.HandlerFunc(uvozH.UloziOcitanja)))
	s.mux.Handle("POST /administracija/ulaganje/pospremi", s.samoAdmin(http.HandlerFunc(uvozH.Pospremi)))
	s.mux.Handle("POST /administracija/izdavanje/provjera", s.samoAdmin(http.HandlerFunc(uvozH.ProvjeriIzdanja)))
	s.mux.Handle("POST /administracija/izdavanje", s.samoAdmin(http.HandlerFunc(uvozH.Izdaj)))
	s.mux.Handle("POST /administracija/uvoz-niza/izgradi", s.samoAdmin(http.HandlerFunc(uvozH.IzgradiIznova)))
	s.mux.Handle("GET /administracija/baza", s.samoAdmin(http.HandlerFunc(dbH.ShowMaintenance)))
	s.mux.Handle("POST /administracija/baza/sazmi", s.authMiddleware(http.HandlerFunc(dbH.HandleCompact)))
	s.mux.Handle("POST /administracija/baza/vacuum", s.authMiddleware(http.HandlerFunc(dbH.HandleVacuum)))
	s.mux.Handle("POST /administracija/baza/obnovi", s.authMiddleware(http.HandlerFunc(dbH.HandleReplay)))
	s.mux.Handle("POST /administracija/baza/ocisti-knjigu", s.authMiddleware(samoNaCvoru(zaKnjigu, http.HandlerFunc(dbH.HandleOcistiKnjigu))))
	s.mux.Handle("POST /administracija/baza/ispravak-pregledan", s.authMiddleware(samoNaCvoru(zaIspravke, http.HandlerFunc(dbH.HandleIspravakPregledan))))
	s.mux.Handle("POST /administracija/baza/popravljena-vremena", s.samoAdmin(http.HandlerFunc(dbH.HandlePopravljenoPregledano)))
	s.mux.Handle("POST /administracija/baza/spomenici", s.authMiddleware(http.HandlerFunc(dbH.HandlePurgeTombstones)))
	dbH.SetOpcije(s.procitajOpcije)
	dbH.SetPregledPaketa(s.templates["baza_paket.html"])
	dbH.SetArhivaPut(func() string { return s.arhivaPut })
	dbH.SetIzmjenaOpcija(s.izmijeniOpcije)
	s.mux.Handle("POST /administracija/baza/pohrana", s.samoAdmin(http.HandlerFunc(dbH.HandlePohrana)))
	s.mux.Handle("GET /administracija/baza/izvoz", s.authMiddleware(http.HandlerFunc(dbH.HandleExport)))
	s.mux.Handle("POST /administracija/baza/uvoz", s.authMiddleware(http.HandlerFunc(dbH.HandleImport)))
	s.mux.Handle("POST /administracija/baza/uvoz/ugradi", s.authMiddleware(http.HandlerFunc(dbH.HandleUgradiPaket)))
	dbH.postavkeCvora = s.postavkeStranice
	s.mux.Handle("POST /administracija/baza/postavke-cvora", s.samoAdmin(s.spremiPostavkeCvora("/administracija/baza", http.HandlerFunc(dbH.ShowMaintenance))))

	// Nadzorna ploča sinkronizacije
	syncH := NewSyncHandler(s.peersService, s.templates["sinkronizacija.html"])
	syncH.dohvatljivost = s.dohvatljivost
	syncH.gumbProvjere = s.gumbProvjereVeze
	syncH.mjeriMrezu = s.mjeriMrezu
	syncH.prava = s.potvrdePrava()
	syncH.ispravaka = func(ctx context.Context) int { return brojIspravaka(ctx, s.db, s.recorder) }
	syncH.znanjeKarte = func() *vektorskakarta.ZnanjeKarte { return s.prijenosKarte.Znanje() }
	s.mux.Handle("GET /sinkronizacija", s.authMiddleware(http.HandlerFunc(syncH.ShowDashboard)))
	s.mux.Handle("POST /sinkronizacija/provjeri-vezu", s.samoAdmin(http.HandlerFunc(syncH.handleProvjeriRacunalo)))
	s.mux.Handle("POST /sinkronizacija/prava", s.samoAdmin(http.HandlerFunc(syncH.handleOdlukaPrava)))
	s.mux.Handle("GET /api/sync/status", s.authMiddleware(http.HandlerFunc(syncH.HandleStatus)))
	s.mux.Handle("POST /api/sync/all", s.authMiddleware(http.HandlerFunc(syncH.HandleSyncAll)))

	// Postavke: čvor, uparivanje, pronalaženje, sinkronizacija, povijest
	s.mux.Handle("GET /settings", s.authMiddleware(http.HandlerFunc(settingsH.ShowSettings)))
	s.mux.Handle("POST /settings/uloge", s.authMiddleware(smijeMijenjatiUloge(http.HandlerFunc(settingsH.HandleUloge))))
	// Postavke ovog čvora (gocop.toml) i ponovno pokretanje: samo
	// administrator, izravno iz lokalne mreže (postavke_cvora.go)
	settingsH.postavkeCvora = s.postavkeStranice
	s.mux.Handle("POST /settings/postavke-cvora", s.samoAdmin(s.spremiPostavkeCvora("/settings", http.HandlerFunc(settingsH.ShowSettings))))
	s.mux.Handle("POST /settings/ponovno-pokretanje", s.samoAdmin(http.HandlerFunc(s.handlePonovnoPokretanje)))
	s.mux.Handle("GET /settings/ponovno-pokretanje", s.samoAdmin(http.HandlerFunc(s.handleStanjePokretanja)))
	s.mux.Handle("POST /settings/starije-izdanje", s.samoAdmin(http.HandlerFunc(s.handleStarijeIzdanje)))
	s.rutePovezivosti()
	s.rutePotrosnje()
	telemetrijaH := NewTelemetrijaHandler(func() *repository.HidroViewRepository {
		if s.db == nil {
			return nil
		}
		return repository.NewHidroViewRepository(s.db)
	}, func() []byte { return s.hidroviewKljuc }, s.stationService, s.templates["administracija_telemetrija.html"])
	telemetrijaH.preuzima = func() bool { return s.peersService == nil || ulogecvora.Preuzima(s.peersService) }
	telemetrijaH.stanje = s.stanjePreuzimanja
	s.mux.Handle("GET /administracija/telemetrija", s.samoAdmin(http.HandlerFunc(telemetrijaH.Prikazi)))
	telemetrijaH.sustavi = func() *repository.RacuniSustavaRepository {
		if s.db == nil {
			return nil
		}
		return repository.NewRacuniSustavaRepository(s.db)
	}
	telemetrijaH.racunPoste = func(ctx context.Context, u *models.User) (string, string, error) {
		if s.akti == nil {
			return "", "", fmt.Errorf("e-pošta nije uključena")
		}
		return s.akti.RacunPosteOtkljucan(ctx, u)
	}
	s.mux.Handle("POST /administracija/telemetrija", s.samoAdmin(http.HandlerFunc(telemetrijaH.Spremi)))
	s.mux.Handle("POST /administracija/telemetrija/mletva", s.samoAdmin(http.HandlerFunc(telemetrijaH.SpremiMLetvu)))
	s.mux.Handle("GET /api/peers/pair/status", s.authMiddleware(http.HandlerFunc(settingsH.HandlePairStatus)))
	s.mux.Handle("POST /api/peers/pair/listen", s.authMiddleware(http.HandlerFunc(settingsH.HandlePairListen)))
	s.mux.Handle("POST /api/peers/pair/stop", s.authMiddleware(http.HandlerFunc(settingsH.HandlePairStop)))
	s.mux.Handle("POST /api/peers/pair/dial", s.authMiddleware(http.HandlerFunc(settingsH.HandlePairDial)))
	s.mux.Handle("POST /api/peers/pair/confirm", s.authMiddleware(http.HandlerFunc(settingsH.HandlePairConfirm)))
	s.mux.Handle("POST /api/peers/{node}/sync", s.authMiddleware(http.HandlerFunc(settingsH.HandleSyncNow)))
	s.mux.Handle("POST /api/peers/{node}/forget", s.authMiddleware(http.HandlerFunc(settingsH.HandleForgetPeer)))
	s.mux.Handle("POST /api/peers/{node}/bootstrap", s.authMiddleware(http.HandlerFunc(settingsH.HandleSetBootstrap)))
	s.mux.Handle("POST /api/peers/{node}/adrese", s.authMiddleware(http.HandlerFunc(settingsH.HandlePublicAddress)))
	s.mux.Handle("GET /api/history/{entity}/{id}", s.authMiddleware(http.HandlerFunc(settingsH.HandleHistory)))
	s.mux.Handle("POST /api/network/create", s.authMiddleware(http.HandlerFunc(settingsH.HandleCreateNetwork)))
	s.mux.Handle("GET /api/network/members", s.samoAdmin(http.HandlerFunc(settingsH.HandleMembers)))
	s.mux.Handle("POST /api/network/members/{node}/revoke", s.authMiddleware(http.HandlerFunc(settingsH.HandleRevokeMember)))
	s.mux.Handle("POST /api/network/members/{node}/ovlast", s.authMiddleware(http.HandlerFunc(settingsH.HandleIzdajOvlast)))
	s.mux.Handle("POST /api/network/members/{node}/ovlast/opozovi", s.authMiddleware(http.HandlerFunc(settingsH.HandleOpozoviOvlast)))
	s.mux.Handle("POST /api/network/obnovi", s.authMiddleware(http.HandlerFunc(settingsH.HandleObnoviClanstvo)))
	s.mux.Handle("POST /api/network/members/{node}/obnovi", s.authMiddleware(http.HandlerFunc(settingsH.HandleObnoviClana)))
	s.mux.Handle("POST /api/network/kljuc/kopija", s.authMiddleware(http.HandlerFunc(settingsH.HandleKopijaKljuca)))
	s.mux.Handle("POST /api/network/kljuc/ucitaj", s.authMiddleware(http.HandlerFunc(settingsH.HandleUcitajKopijuKljuca)))
	s.mux.Handle("POST /api/network/zahtjev/procitaj", s.authMiddleware(http.HandlerFunc(settingsH.HandleProcitajZahtjev)))
	s.mux.Handle("POST /api/network/zahtjev/primi", s.authMiddleware(http.HandlerFunc(settingsH.HandlePrimiZahtjev)))

	// Mjerodavni vodomjeri dionice
	s.mux.Handle("GET /api/sections/{code}/stations", s.authMiddleware(http.HandlerFunc(stationsH.HandleGetSectionStationsAPI)))
}

// DijeloviPredloska kaže koje datoteke stranica treba uz sebe.
//
// Blokovi letve — pragovi obrane, kota nule, zabilježeni ekstremi — stoje u
// vlastitoj datoteci jer ih koriste i kartica letve i kartica dionice koja se
// po toj letvi vodi. Jedna definicija; dvije bi se s vremenom razišle, a
// razlika bi se vidjela tek kad ista letva na dvije stranice pokaže dva praga.
// opcije vraća opće prekidače; dok servis akata nije spojen, sve je isključeno
func (s *Server) opcije(ctx context.Context) models.Opcije {
	if s.akti == nil {
		return models.Opcije{}
	}
	return s.akti.Opcije(ctx)
}

// procitajOpcije su opcije s greškom čitanja, za stranicu koja ih uređuje
func (s *Server) procitajOpcije(ctx context.Context) (models.Opcije, error) {
	if s.akti == nil {
		return models.Opcije{}, nil
	}
	return s.akti.ProcitajOpcije(ctx)
}

// napomenaPodataka vraća napomenu sa stranice Prognoze; dok servis akata nije
// spojen, napomene nema
func (s *Server) napomenaPodataka(ctx context.Context) string {
	if s.akti == nil {
		return ""
	}
	return s.akti.NapomenaPodataka(ctx)
}

// spremiNapomenuPodataka sprema napomenu; dok servis akata nije spojen, ništa
// se ne sprema
func (s *Server) spremiNapomenuPodataka(ctx context.Context, p *models.UserPermissions, tekst string) error {
	if s.akti == nil {
		return fmt.Errorf("Napomena nije spremljena: na ovom računalu to sada nije moguće.")
	}
	return s.akti.SpremiNapomenuPodataka(ctx, p, tekst)
}

// sezonaLeda vraća sezonu leda; dok servis akata nije spojen, vrijedi ona s
// kojom računalo radi
func (s *Server) sezonaLeda(ctx context.Context) led.Sezona {
	if s.akti == nil {
		return led.SezonaURadu()
	}
	return s.akti.SezonaLeda(ctx)
}

// spremiSezonuLeda sprema sezonu leda; dok servis akata nije spojen, ništa
// se ne sprema
func (s *Server) spremiSezonuLeda(ctx context.Context, p *models.UserPermissions, sez led.Sezona) error {
	if s.akti == nil {
		return fmt.Errorf("Sezona leda nije spremljena: na ovom računalu to sada nije moguće.")
	}
	return s.akti.SpremiSezonuLeda(ctx, p, sez)
}

// izmijeniOpcije mijenja dio općih prekidača; dok servis akata nije spojen,
// ništa se ne sprema
func (s *Server) izmijeniOpcije(ctx context.Context, p *models.UserPermissions, izmjena func(*models.Opcije)) error {
	if s.akti == nil {
		return fmt.Errorf("opcije se ne mogu spremiti na ovom računalu")
	}
	return s.akti.IzmijeniOpcije(ctx, p, izmjena)
}

func DijeloviPredloska(stranica string) []string {
	dijelovi := []string{"base.html", stranica}
	switch stranica {
	case "station_detail.html", "section_detail.html":
		dijelovi = append(dijelovi, "letva_blokovi.html")
	case "akti.html", "akt_form.html":
		dijelovi = append(dijelovi, "obrana_nacin.html")
	case "akt.html":
		dijelovi = append(dijelovi, "akt_papir.html")
	case "dashboard.html":
		dijelovi = append(dijelovi, "naslovna_kartice.html")
	case "prognoze.html", "prognoze_vrijeme.html", "prognoze_led.html":
		dijelovi = append(dijelovi, "prognoze_kartice.html")
	case "settings.html", "pretplate.html", "baza.html", "administracija_karte.html", "administracija_potpisi.html":
		dijelovi = append(dijelovi, "postavke_cvora.html")
	case "propis.html", "propis_izmjena.html", "propisi_provjera.html", "propisi_provjera_izmjene.html", "propisi_slaganje.html", "propisi_ispravi.html":
		dijelovi = append(dijelovi, "propisi_dijelovi.html")
	case "vodocuvar_list.html":
		// Oznaka stanja lista stoji u vodocuvar.html. Stranica lista čita se zadnja,
		// pa naslov i sadržaj ostaju njezini.
		dijelovi = []string{"base.html", "vodocuvar.html", stranica}
	}
	return dijelovi
}

// samoAdmin je ograda nad rutom, ne nad gumbom.
//
// Skrivanje gumba nije ovlast: ruta je i dalje ondje i prima zahtjev. Gumbi za
// ugradnju i izvoz paketa prikazivali su se samo administratoru, ali su rute
// imale samo opći autentifikacijski sloj — prijavljeni korisnik bez prava mogao
// je poslati POST i zamijeniti kompletan historijat letve.
//
// Sve što mijenja hidrološku arhivu prolazi ovuda, pa se ne može zaboraviti u
// pojedinom rukovatelju. Provjere u rukovateljima ostaju; ovo je prvi sloj, ne
// jedini.
// rutePovezivosti su rute WEB synca u Administraciji, sve samo za
// administratora: ponovno uključivanje nakon padova i provjera veze
func (s *Server) rutePovezivosti() {
	s.mux.Handle("POST /settings/web-sync/ukljuci", s.samoAdmin(http.HandlerFunc(s.handleUkljuciWebSync)))
	s.mux.Handle("POST /settings/provjeri-vezu", s.samoAdmin(http.HandlerFunc(s.handleProvjeriVezu)))
}

// rutePrijavaGresaka: prijava s kukca za svakog prijavljenog, a popis i
// odgovor samo za administratora
func (s *Server) rutePrijavaGresaka(adminH *AdminHandler, usersH *UsersHandler) {
	svc := func() *service.PrijavaGreskeService { return s.prijaveGresaka }
	h := NewPrijaveGresakaHandler(svc, s.templates["administracija_prijave.html"], s.templates["administracija_prijava.html"])
	s.mux.Handle("POST /prijava-greske", s.authMiddleware(http.HandlerFunc(h.HandlePosalji)))
	s.mux.Handle("GET /prijava-greske/{id}/slika", s.authMiddleware(http.HandlerFunc(h.Slika)))
	s.mux.Handle("GET "+putPopisaPrijava, s.samoAdmin(http.HandlerFunc(h.ShowPopis)))
	s.mux.Handle("GET "+putIzvozaPitanja, s.samoAdmin(http.HandlerFunc(h.IzvozPitanja)))
	s.mux.Handle("GET "+putPopisaPrijava+"/{id}", s.samoAdmin(http.HandlerFunc(h.ShowPrijava)))
	s.mux.Handle("POST "+putPopisaPrijava+"/{id}", s.samoAdmin(http.HandlerFunc(h.HandleOdgovor)))
	adminH.prijaveNove = s.brojNovihPrijava
	usersH.mojePrijave = s.prijaveOsobe
}

func (s *Server) samoAdmin(next http.Handler) http.Handler {
	return s.authMiddleware(trebaAdmina(s.odbij, next))
}

// porukaSamoAdmin je rečenica odbijenice za stranice globalnog administratora
const porukaSamoAdmin = "Ovo radi globalni administrator."

// trebaAdmina je sama provjera prava, odvojena od prijave da se može ispitati
// bez baze i sesije (s goloOdbijanje).
func trebaAdmina(odbij odbijanje, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
		if perms == nil || !perms.IsGlobalAdmin {
			odbij(w, r, Odbijenica{Poruka: porukaSamoAdmin})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// trebaDezurnog pušta dežurnog, upravu sektora (s voditeljem centra) i
// globalnog administratora (SmijeGeneriratiPrognozu)
func trebaDezurnog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
		if !perms.SmijeGeneriratiPrognozu() {
			http.Error(w, "Prognozu rukom pokreću dežurni operater, voditelj centra, uprava sektora i globalni administrator. Ako ti treba odmah, javi dežurnom.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// provjeriSesiju vraća prijavu za token sesije, ili nil kad je odgovor već
// poslan. Sesija koja više ne vrijedi (istekla, nepoznata, račun isključen)
// vodi na prijavu. Neočekivana greška (npr. baze) nije odjava: zapisuje se u
// dnevnik i vraća 500, a kolačić ostaje, pa prijava radi čim baza proradi.
func (s *Server) provjeriSesiju(w http.ResponseWriter, r *http.Request, sessionID uuid.UUID) *service.SessionView {
	view, err := s.authService.AuthenticateSessionView(sessionID)
	switch {
	case err != nil && !sesijaNevaljana(err):
		log.Printf("provjera sesije (%s %s): %v", r.Method, r.URL.Path, err)
		http.Error(w, "Prijava se trenutno ne može provjeriti. Pokušaj ponovno za koji trenutak.", http.StatusInternalServerError)
		return nil
	case err != nil || view.User == nil:
		obrisiNevaljanuSesiju(w, r, err)
		naPrijavu(w, r)
		return nil
	}
	return view
}

// prijavaJosVrijedi javlja vrijedi li još sesija iz kolačića zahtjeva, za
// tok koji je otvoren dulje (/api/events). Prolazna greška (npr. baze) nije
// odjava, kao u provjeriSesiju.
func (s *Server) prijavaJosVrijedi(r *http.Request) bool {
	cookie, err := r.Cookie(imeKolacicaSesije)
	if err != nil {
		return false
	}
	id, err := uuid.Parse(cookie.Value)
	if err != nil {
		return false
	}
	_, err = s.authService.AuthenticateSessionView(id)
	return err == nil || !sesijaNevaljana(err)
}

// authMiddleware provjerava sesijski kolačić i postavlja korisnika u context
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(imeKolacicaSesije)
		if err != nil {
			naPrijavu(w, r)
			return
		}

		sessionID, err := uuid.Parse(cookie.Value)
		if err != nil {
			naPrijavu(w, r)
			return
		}

		view := s.provjeriSesiju(w, r, sessionID)
		if view == nil {
			return
		}

		// Privremenu lozinku zna i onaj tko ju je dao, pa račun s njom još
		// nije posve osobni. Dok je osoba ne promijeni, otvara se samo
		// stranica profila; provjera je ovdje da je nijedna stranica ne zaobiđe.
		if view.RealUser.MustChangePassword && !passwordChangeAllowed(r.URL.Path) {
			http.Redirect(w, r, "/profile?force=1#lozinka", http.StatusSeeOther)
			return
		}

		// Tuđim se očima samo gleda. Zapis pod tuđim imenom ne smije nastati
		// ni omaškom, pa se zaustavlja ovdje, prije svakog rukovatelja.
		// Isključen račun samo se čita i uz uključene upise.
		upisiTudjim := s.upisiTudjimOcima(r, view)
		if view.Viewing && !readOnlyRequest(r) {
			if !upisiTudjim {
				s.odbij(w, s.zaOdbijenicu(r, view, sessionID, upisiTudjim), Odbijenica{Poruka: porukaSamoCitanje(view)})
				return
			}
			log.Printf("upis tuđim očima: %s piše kao %s (%s %s)", view.RealUser.Username, view.User.Username, r.Method, r.URL.Path)
		}
		// Tuđi sandučić je tuđa pošta: ni tuđim očima se ne otvara, ni samo
		// za čitanje (otvoreno pismo označi se pročitanim na poslužitelju).
		// Isto vrijedi za tuđi potpis e-pošte i sken vlastoručnog potpisa.
		if poruka := zatvorenoTudjimOcima(r.URL.Path); view.Viewing && poruka != "" {
			s.odbij(w, s.zaOdbijenicu(r, view, sessionID, upisiTudjim), Odbijenica{Poruka: poruka})
			return
		}
		if view.Viewing {
			// ni drugdje (adresar, slanje akta) tuđa lozinka e-pošte se ne otključava
			r = r.WithContext(service.TudjimOcima(r.Context()))
		}

		// Moduli: što račun vidi. Skriveni modul ne otvara se ni izravnom
		// adresom; pri pregledu tuđim očima vrijedi tuđi skup.
		visible, err := s.moduleService.Visibility(r.Context(), view.User, view.Perms)
		if err != nil {
			http.Error(w, "Greška pri čitanju vidljivosti modula: "+err.Error(), http.StatusInternalServerError)
			return
		}
		r = r.WithContext(kontekstPrijave(r.Context(), view, visible, upisiTudjim, sessionID))
		if mod := s.zatvorenModul(r, view.User, visible); mod != "" {
			s.odbij(w, r, Odbijenica{Naslov: models.ModuleLabel(mod), Poruka: "Modul „" + models.ModuleLabel(mod) + "“ nije uključen za tvoj račun."})
			return
		}

		next.ServeHTTP(uzOdgovorSlanja(w, r), r)
	})
}

// modulePaths preslikava početak putanje na modul; što nije navedeno
// (početna, profil, pregled tuđim očima, statika) otvoreno je svima
var modulePaths = []struct{ prefix, module string }{
	{"/readings", models.ModuleReadings}, {"/prognoze", models.ModuleReadings},
	{"/registri", models.ModuleRegisters},
	{"/sections", models.ModuleRegisters}, {"/stations", models.ModuleRegisters},
	{"/structures", models.ModuleRegisters}, {"/nasipi", models.ModuleRegisters}, {"/crpne-stanice", models.ModuleRegisters},
	{"/ustave", models.ModuleRegisters}, {"/brane", models.ModuleRegisters}, {"/sifoni", models.ModuleRegisters},
	{"/pregrade", models.ModuleRegisters}, {"/ostali-objekti", models.ModuleRegisters}, {"/watercourses", models.ModuleRegisters}, {"/slivovi", models.ModuleRegisters},
	{"/territories", models.ModuleRegisters}, {"/odrzavanje", models.ModuleRegisters},
	{"/dnevnici", models.ModuleJournals}, {"/izvjesca", models.ModuleJournals}, {"/sektorsko-izvjesce", models.ModuleJournals},
	// zasebnog modula Akti nema, pa akti, vodočuvarski dnevnik i događanja
	// idu pod Dnevnike (Odluke (30. 10. 2026.), 11)
	{"/akti", models.ModuleJournals}, {"/vodocuvar", models.ModuleJournals}, {"/dogadjanja", models.ModuleJournals},
	{"/sredstva", models.ModuleRegisters}, {"/api/structures", models.ModuleRegisters}, {"/karta/letva", models.ModuleRegisters},
	{"/api/sections", models.ModuleRegisters}, {"/api/stations", models.ModuleRegisters},
	{"/api/watercourses", models.ModuleRegisters}, {"/api/slivovi", models.ModuleRegisters}, {"/api/settlements", models.ModuleRegisters},
	{"/api/counties", models.ModuleRegisters}, {"/api/municipalities", models.ModuleRegisters}, {"/api/prijepis", models.ModuleRegisters},
	{"/users", models.ModuleUsers},
	{"/administracija", models.ModuleAdmin}, {"/organizacija", models.ModuleRegisters},
	{"/firme", models.ModuleRegisters},
	{"/sinkronizacija", models.ModuleAdmin}, {"/api/sync", models.ModuleAdmin},
	{"/moduli", models.ModuleAdmin}, {"/settings", models.ModuleAdmin},
	{"/api/peers", models.ModuleAdmin}, {"/api/network", models.ModuleAdmin},
	{"/api/history", models.ModuleAdmin},
}

// vlastitiKarton javlja gleda li osoba svoj zapis u imeniku. Svoja zaduženja
// dio su profila, ne imenika djelatnika: vodočuvar koji modul „Djelatnici”
// nema mora moći vidjeti tko je, što mu je zaduženje i tko mu je nadređen.
// Tuđi karton i svaka izmjena ostaju iza modula.
func vlastitiKarton(r *http.Request, u *models.User) bool {
	if u == nil || !readOnlyRequest(r) {
		return false
	}
	return r.URL.Path == "/users/"+u.ID.String()
}

// zatvorenModul je modul koji putanja traži, a račun ga ne vidi; prazno
// kad se stranica otvara (svoj karton, svoj vodočuvarski dnevnik)
func (s *Server) zatvorenModul(r *http.Request, u *models.User, visible models.Visibility) string {
	mod := moduleForPath(r.URL.Path)
	if mod == "" || visible.Sees(mod) || vlastitiKarton(r, u) || s.vlastitaKnjiga(r, u) || trazenjeUAdresaru(r) {
		return ""
	}
	return mod
}

// trazenjeUAdresaru javlja traži li se kontakt u Adresaru tvrtke: to smije
// svatko s računom (Odluke (16. 11. 2026.), Djelatnici 8), a usporedba i
// preuzimanje u imenik ostaju modulu Djelatnici
func trazenjeUAdresaru(r *http.Request) bool {
	return readOnlyRequest(r) && r.URL.Path == "/users/exchange" && r.URL.Query().Get("rezultat") == ""
}

// vlastitaKnjiga javlja otvara li vodočuvar svoj vodočuvarski dnevnik.
// Dnevnik je pod modulom Dnevnici, a terenske uloge taj modul zadano ne
// vide; vodočuvar svoj dnevnik ipak vodi (Odluke (30. 10. 2026.), 8). Zato
// ga otvara tko sada ima valjanu dužnost vodočuvara, osim kad mu je
// administrator Dnevnike izričito sakrio za taj račun (Moduli i ovlasti).
// Kome je ta dužnost prestala, otvara samo stare nepredane listove.
// Što u njemu smije, i da tuđe listove ne čita, provjerava
// VodocuvarService.
func (s *Server) vlastitaKnjiga(r *http.Request, u *models.User) bool {
	if !vodiSvojuKnjigu(r.URL.Path, u) && !s.otvaraStariList(r, u) {
		return false
	}
	o, err := s.moduleService.UserOverride(r.Context(), u.ID.String())
	return err == nil && (o == nil || !slices.Contains(o.Hidden, models.ModuleJournals))
}

// vodiSvojuKnjigu: putanja je pod /vodocuvar, a osoba sada ima valjanu
// dužnost vodočuvara
func vodiSvojuKnjigu(putanja string, u *models.User) bool {
	if u == nil || !samoPodPutanjom(putanja, "/vodocuvar") {
		return false
	}
	for _, d := range models.VazecaZaduzenja(u.Duties, time.Now()) {
		if d.Role == models.RoleWaterGuard {
			return true
		}
	}
	return false
}

// izuzetiOdModula su putanje pod modulom koje ne ograđuje vidljivost modula,
// nego pravo na letvu: unos u arhivu jedne letve smije svatko tko smije
// uređivati tu letvu (Odluke (30. 10. 2026.), 5). Rukovatelj unosa to
// provjerava za svaku letvu (SetOvlastiLetve), a zahvati nad cijelom
// arhivom pod istim putanjama (makni-*) ostaju iza samoAdmin.
// Putanje su /administracija/uvoz-<ime>.
var izuzetiOdModula = []string{"niza", "izvora", "krivulja", "profila"}

func moduleForPath(path string) string {
	for _, ime := range izuzetiOdModula {
		if samoPodPutanjom(path, "/administracija/uvoz-"+ime) {
			return ""
		}
	}
	for _, mp := range modulePaths {
		if podPutanjom(path, mp.prefix) {
			return mp.module
		}
	}
	return ""
}

// podPutanjom javlja je li putanja baš prefix, ispod njega ili njegova
// datoteka (/firme.csv uz /firme, /prognoze.xlsx uz /prognoze)
func podPutanjom(path, prefix string) bool {
	return samoPodPutanjom(path, prefix) || strings.HasPrefix(path, prefix+".")
}

// samoPodPutanjom javlja je li putanja baš prefix ili ispod njega; izuzeća od
// modula vrijede samo tako, bez datoteka uz putanju
func samoPodPutanjom(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// kontekstPrijave nosi prijavljenog djelatnika, njegova prava i module
// rukovateljima i izborniku
func kontekstPrijave(ctx context.Context, view *service.SessionView, visible models.Visibility, upisiTudjim bool, sessionID uuid.UUID) context.Context {
	ctx = uzStanjeSita(ctx)
	ctx = context.WithValue(ctx, contextKeyUser, view.User)
	ctx = context.WithValue(ctx, contextKeyModules, visible)
	ctx = context.WithValue(ctx, contextKeyPerms, view.Perms)
	ctx = context.WithValue(ctx, contextKeyRealUsr, view.RealUser)
	ctx = context.WithValue(ctx, contextKeyViewing, view.Viewing)
	ctx = context.WithValue(ctx, contextKeyUpisiTudjim, upisiTudjim)
	return context.WithValue(ctx, contextKeySession, sessionID)
}

// zaOdbijenicu je zahtjev s kontekstom prijave za odbijenicu prije provjere
// modula, da stranica ima izbornik. Moduli se čitaju samo kad se mogu; bez
// njih izbornik ima samo stavke koje vide svi.
func (s *Server) zaOdbijenicu(r *http.Request, view *service.SessionView, sessionID uuid.UUID, upisiTudjim bool) *http.Request {
	visible := models.Visibility{}
	if s.moduleService != nil {
		if v, err := s.moduleService.Visibility(r.Context(), view.User, view.Perms); err == nil {
			visible = v
		}
	}
	return r.WithContext(kontekstPrijave(r.Context(), view, visible, upisiTudjim, sessionID))
}

// zatvorenoTudjimOcima je poruka za putanju koja se tuđim očima ne otvara
// ni samo za čitanje; prazno kad se otvara
func zatvorenoTudjimOcima(putanja string) string {
	if tudjaPosta(putanja) {
		return "Tuđi sandučić e-pošte ne otvara se ni tuđim očima. Vrati se sebi pa otvori svoj."
	}
	if tudjiPotpis(putanja) {
		return "Tuđi potpis e-pošte i sken vlastoručnog potpisa ne otvaraju se ni ne mijenjaju tuđim očima. Vrati se sebi pa otvori svoj."
	}
	return ""
}

// tudjiPotpis: potpis e-pošte i sken vlastoručnog potpisa osobe
func tudjiPotpis(putanja string) bool {
	return putanja == "/profile/potpis" || putanja == "/profile/potpis-slika"
}

// tudjaPosta: putanje osobnog sandučića i spremljene lozinke e-pošte
func tudjaPosta(putanja string) bool {
	if putanja == "/posta/logo.png" {
		return false // logo organizacije u potpisu, ne osobna pošta
	}
	return putanja == "/posta" || strings.HasPrefix(putanja, "/posta/") || putanja == "/profile/posta"
}

// readOnlyRequest javlja smije li zahtjev proći dok se gleda tuđim očima:
// samo čitanje, i izlaz iz pregleda natrag k sebi.
func readOnlyRequest(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return strings.HasPrefix(r.URL.Path, "/view-as")
}

// bezPriruckeMemorije zabranjuje spremanje odgovora u priručnu memoriju
// posrednika (Cloudflare) i preglednika: osim /static/ sve je iza prijave ili
// se mijenja svaki sat. Cloudflare je inače izvoz prognoze (.xlsx) čuvao 4 sata
// i davao ga svakome, i bez prijave. Rukovatelj koji to smije (pločice karte,
// geometrija) svoje zaglavlje postavlja sam i time ovo pregazi.
func bezPriruckeMemorije(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			w.Header().Set("Cache-Control", "private, no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// SetAddr mijenja adresu prije (ponovnog) pokretanja — za pad s porta 80 na 8080
// SetDatabase daje poslužitelju bazu i njezinu putanju, za održavanje
func (s *Server) SetDatabase(db *sql.DB, path string) {
	s.db, s.dbPath = db, path
	postaviMapuKarata(path)
}

// SetPrijenosKarte daje poslužitelju prijenos karte bez interneta ovog
// računala (vektorskakarta.Novi, prijavljen razmjeni): Administracija ›
// Karte iz njega piše koliko je karte stiglo, a stanje razmjene nosi kartu
// ovog računala. Zove se prije Start.
func (s *Server) SetPrijenosKarte(p *vektorskakarta.Prijenos) { s.prijenosKarte = p }

// PrijenosKarte je prijenos karte bez interneta koji je poslužitelj dobio
// (SetPrijenosKarte); nil bez njega
func (s *Server) PrijenosKarte() *vektorskakarta.Prijenos { return s.prijenosKarte }

// SetKarta daje poslužitelju izvor pločica za kartu. Prazan predložak URL-a
// znači da se karta ne prikazuje — čvor bez interneta i bez preuzetih pločica
// nema što crtati, pa je bolje ne prikazati ništa nego prazan okvir.
func (s *Server) SetKarta(plocice, zasluge string, najviseZ int) {
	s.karta = KartaPostavke{Plocice: plocice, Zasluge: zasluge, NajviseZ: najviseZ}
}

// SetPretplate daje stranici Pretplate pravila računala, iste koje pita
// razmjena
func (s *Server) SetPretplate(t *pretplate.Tablica) { s.pretplate = t }

// SetObracun daje poslužitelju postavke obračuna sati (blagdani i koeficijenti)
func (s *Server) SetObracun(o *service.ObracunService) { s.obracunService = o }

// SetIzvjesca daje poslužitelju dnevna izvješća rukovoditelja dionica
func (s *Server) SetIzvjesca(i *service.IzvjescaService) { s.izvjescaService = i }

// SetMts daje poslužitelju evidenciju sredstava za obranu
func (s *Server) SetMts(m *service.MtsService) { s.mtsService = m }

// SetKisomjeriMjerenja daje poslužitelju radnu bazu mjerenja stvarnih
// kišomjera (i oborina s Open-Meteo), za ploču na naslovnoj
func (s *Server) SetKisomjeriMjerenja(sp *kisomjeri.Spremiste) { s.kisMjerenja = sp }

// SetSnijegNaTlu daje poslužitelju snijeg na tlu u alpskim slivovima
// (SNOWGRID): kartica na Naslovnoj, stranica kišomjera i Slivovi.
func (s *Server) SetSnijegNaTlu(i *snijeg.Izvor) { s.snijeg = i }

// SetLed daje poslužitelju procjenu leda na Dravi i Dunavu
func (s *Server) SetLed(i *led.Izvor) { s.led = i }

// stanjaLeda je procjena leda po postajama; bez izvora prazna
func (s *Server) stanjaLeda() ([]led.Stanje, error) {
	if s.led == nil {
		return nil, nil
	}
	return s.led.Stanja()
}

// snijegSlivova je snijeg na tlu po alpskim međuslivovima; bez izvora
// prazan
func (s *Server) snijegSlivova() ([]snijeg.StanjeSliva, error) {
	if s.snijeg == nil {
		return nil, nil
	}
	return s.snijeg.Slivovi()
}

// SetKisomjeri daje poslužitelju registar kvazi-kišomjera
func (s *Server) SetKisomjeri(k *service.KisomjerService) { s.kisomjeri = k }

// SetAkti daje poslužitelju servis akata
func (s *Server) SetAkti(a *service.AktService) { s.akti = a }

// stanjeObraneDionice je sadašnje stanje obrane dionice iz ovjerenih akata;
// servis akata stiže poslije sastavljanja ruta, pa se čita tek pri zahtjevu
func (s *Server) stanjeObraneDionice(ctx context.Context, sektor, dionica string) (models.StanjeObrane, []models.Akt, error) {
	if s.akti == nil {
		return models.StanjeObrane{}, nil, nil
	}
	return s.akti.StanjeObrane(ctx, sektor, dionica, time.Now())
}

// SetSkenovi daje poslužitelju mapu sa skenovima prijava iz uvoza
func (s *Server) SetSkenovi(dir string) { s.skenoviDir = dir }

// SetJavnaAdresa daje poslužitelju javnu adresu za QR kodove na dokumentima
func (s *Server) SetJavnaAdresa(a string) {
	s.javnaAdresa = strings.TrimRight(strings.TrimSpace(a), "/")
}

// SetPrijave daje poslužitelju servis prijava s terena
func (s *Server) SetPrijave(p *service.PrijavaService) { s.prijave = p }

// SetDrugiKorak daje poslužitelju drugi korak prijave izvana (PIN na
// službenu e-poštu, zapamćena računala, rezervni i privremeni kodovi)
func (s *Server) SetDrugiKorak(d *service.DrugiKorak) { s.drugiKorak = d }

// SetPotpis daje poslužitelju servis elektroničkih potpisa
func (s *Server) SetPotpis(p *service.PotpisService) { s.potpis = p }

// SetVodocuvar daje poslužitelju servis vodočuvarskog dnevnika i registar organizacije
func (s *Server) SetVodocuvar(v *service.VodocuvarService, org *repository.OrgRepository) {
	s.vodocuvar, s.orgRepo = v, org
	if v != nil {
		v.SetSakrivenDnevnik(s.sakrivenDnevnik)
	}
}

// stanjePreuzimanja je zadnje preuzimanje letve s izvora (Telemetrija ›
// Zadnji dohvat); laž kad uvoznika nema ili letva nije preuzimana
func (s *Server) stanjePreuzimanja(stationID string) (javnivodostaji.StanjeLetve, bool) {
	if s.javni == nil {
		return javnivodostaji.StanjeLetve{}, false
	}
	return s.javni.Stanje(stationID)
}

// SetJavniUvoz daje poslužitelju uvoznika javnih vodostaja
func (s *Server) SetJavniUvoz(u *javnivodostaji.Uvoznik) { s.javni = u }

// SetKvaroviMjerila daje poslužitelju prepoznavanje kvara mjerila letve
// (stranica letve, popis Operativni vodostaji).
func (s *Server) SetKvaroviMjerila(k KvaroviMjerila) { s.kvarovi = k }

// SetProvjeraKvara daje naslovnoj, popisu letava, stranici letve, zidu i
// izvješću letve provjeru kvara mjernog uređaja za stadij letve.
func (s *Server) SetProvjeraKvara(p *service.ProvjeraKvara) { s.stadijKvara = p }

// ProvjeraKvara je provjera kvara koju zasloni koriste; nil bez nje.
func (s *Server) ProvjeraKvara() *service.ProvjeraKvara { return s.stadijKvara }

// SetSitoPrognoze daje stranici Prognoze sito očitanja: što prognoza ne
// uzima kao mjerenje, ne ulazi ni u srednjak dana letvi iz susjeda ni u
// jutro i mjerilo uzdužnog profila.
// Isto sito čisti i krajnosti iz očitanja na stranici letve i u
// get_station, i one iz arhive (s očitanjima iz arhive).
func (s *Server) SetSitoPrognoze(k SitoOcitanja) {
	s.sito = k
	s.readingService.SetSitoKrajnosti(sitoKrajnosti(s.trenutnoSito))
	s.readingService.SetSitoArhive(sitoKrajnostiArhive(s.trenutnoSito))
}

// SetSitoIzvoza daje izvozu izdanja sito koje čeka da se svojstva letve
// nauče. Sito stranice (SetSitoPrognoze) dotad vidi samo ručne oznake kvara,
// pa bi automatski prepoznat kvar ušao u izmjereno.
func (s *Server) SetSitoIzvoza(k SitoIzvoza) { s.sitoIzvoza = k }

// trenutnoSito je sito koje poslužitelj sada ima; krajnosti ga pitaju pri
// svakom čitanju.
func (s *Server) trenutnoSito() SitoOcitanja { return s.sito }

// SetPricuvno daje poslužitelju račun pričuvnog Excela prognoze (veze iz
// arhive i predupis tuđih prognoza); bez njega se Excel ne nudi.
func (s *Server) SetPricuvno(f func(ctx context.Context) prognoza.PricuvniPodaci) { s.pricuvno = f }

// SetHidroViewKljuc daje poslužitelju ključ kojim se zaključavaju lozinke za
// Geolux HydroView. Izvodi se iz ključa čvora, pa lozinka vrijedi samo na
// ovom računalu.
func (s *Server) SetHidroViewKljuc(k []byte) { s.hidroviewKljuc = k }

// SetZid daje poslužitelju zid događanja iz knjige verzija
func (s *Server) SetZid(z *service.ZidService) { s.zidService = z }

// SetSnimacPotrosnje daje stranici Potrošnja resursa snimanje po poslovima
func (s *Server) SetSnimacPotrosnje(sn *potrosnja.Snimac) { s.snimacPotrosnje = sn }

// SetArhiva daje poslužitelju hidrološku arhivu. Arhiva je zasebna datoteka i
// smije je ne biti: čvor koji je nije preuzeo radi bez povijesti, ne pada.
func (s *Server) SetArhiva(a *repository.ArhivaRepository) {
	s.zamijeniArhivu(a)
}

// SetArhivaPut govori poslužitelju gdje arhiva stoji. Bez toga se paket može
// izvesti, ali ne i ugraditi: arhiva se za čitanje otvara samo za čitanje, pa
// upis traži vlastito otvaranje.
func (s *Server) SetArhivaPut(put string) {
	s.arhivaPut = put
}

// Arhiva vraća trenutnog čitača arhive. Zahtjev ga uzme jednom i drži do kraja
// posluživanja; zamjena čeka da ga svi otpuste.
func (s *Server) Arhiva() *repository.ArhivaRepository {
	s.arhivaMu.RLock()
	defer s.arhivaMu.RUnlock()
	return s.arhiva
}

// Prognoze vraća čitača baze prognoza, ili nil kad baze nema. Prognoza je
// račun, ne zapis: program mora raditi i bez nje, samo bez crte koja ide dalje
// od zadnjeg očitanja.
// slivoviZaModel su međuslivovi registra; prazno dok registar kišomjera nije
// postavljen ili se ne da pročitati.
func (s *Server) slivoviZaModel(ctx context.Context) []models.Sliv {
	if s.kisomjeri == nil {
		return nil
	}
	slivovi, err := s.kisomjeri.ListSlivovi(ctx)
	if err != nil {
		return nil
	}
	return slivovi
}

// kisomjeriZaModel su kišomjeri registra; prazno dok registar kišomjera nije
// postavljen ili se ne da pročitati.
func (s *Server) kisomjeriZaModel(ctx context.Context) []models.Kisomjer {
	if s.kisomjeri == nil {
		return nil
	}
	kisomjeri, err := s.kisomjeri.ListKisomjeri(ctx)
	if err != nil {
		return nil
	}
	return kisomjeri
}

// SetUrednikModela uključuje slaganje modela prognoze na ovom čvoru.
func (s *Server) SetUrednikModela(u UrednikModela) { s.urednikModela = u }

// SetPripremaModela uključuje pripremu modela prognoze na ovom čvoru.
func (s *Server) SetPripremaModela(f PripremaModela) { s.pripremaModela = f }

func (s *Server) Prognoze() *CitacPrognoza {
	s.arhivaMu.RLock()
	defer s.arhivaMu.RUnlock()
	return s.prognoze
}

// SetPrognoze daje poslužitelju čitača baze prognoza.
func (s *Server) SetPrognoze(c *CitacPrognoza) {
	s.arhivaMu.Lock()
	defer s.arhivaMu.Unlock()
	s.prognoze = c
}

// zamijeniArhivu stavlja novog čitača i zatvara starog. Zatvaranje ide pod
// pisačom bravom, pa nijedan zahtjev u tom trenutku ne drži staru vezu.
func (s *Server) zamijeniArhivu(novo *repository.ArhivaRepository) {
	s.arhivaMu.Lock()
	staro := s.arhiva
	s.arhiva = novo
	s.arhivaMu.Unlock()
	if staro != nil && staro != novo {
		staro.Close()
	}
}

// SetPaketiDir kazuje gdje stoje izdani paketi i katalog. Po katalogu se zna
// koje je izdanje koje letve zadnje izdano, pa se broj više ne upisuje rukom.
func (s *Server) SetPaketiDir(dir string) {
	s.paketiDir = dir
}

// SetKazaloArhive daje izdavanju zadnje izdanje svake letve iz kazala u
// knjizi, da vraćeni katalog ne dodijeli isti broj drugom sadržaju
func (s *Server) SetKazaloArhive(f arhiva.UMrezi) {
	s.kazaloArhive = f
}

// SetPodaciDir kazuje gdje stoji zajedničko stablo s izvornim datotekama.
// Čvor koji arhivu dobiva paketom ga nema — ondje se ne gradi, nego prima.
func (s *Server) SetPodaciDir(dir string) {
	s.podaciDir = dir
}

// UgradiPaket upisuje paket u arhivu i ponovno je otvara, da program odmah
// vidi novu povijest. Bez ponovnog otvaranja stara veza pokazuje staro stanje
// dok se program ne pokrene iznova.
func (s *Server) UgradiPaket(sadrzaj *arhiva.Sadrzaj) error {
	if s.arhivaPut == "" {
		return fmt.Errorf("nije poznato gdje arhiva stoji")
	}
	db, err := sql.Open("sqlite", arhiva.AdresaZaPisanje(s.arhivaPut))
	if err != nil {
		return err
	}
	if err := arhiva.PripremiPraznu(db); err != nil {
		db.Close()
		return err
	}
	if err := arhiva.Ugradi(db, s.arhivaPut, sadrzaj); err != nil {
		db.Close()
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}
	return s.ponovoOtvoriArhivu()
}

// ponovoOtvoriArhivu otvara arhivu iznova i zamjenjuje čitača. Zove se kad je
// izmjena već upisana, pa neuspjelo otvaranje ne smije izgledati kao neuspio
// upis: dotadašnja otvorena arhiva ostaje u radu, a razlog ide u dnevnik
// programa. Greška se vraća samo kad nijedna arhiva nije otvorena.
func (s *Server) ponovoOtvoriArhivu() error {
	novo, err := repository.OpenArhiva(s.arhivaPut)
	if err == nil && novo == nil {
		err = fmt.Errorf("arhiva %s nije pronađena nakon upisa", s.arhivaPut)
	}
	if err == nil {
		s.zamijeniArhivu(novo)
		return nil
	}
	if s.Arhiva() == nil {
		return err
	}
	log.Printf("Arhiva vodostaja nije ponovno otvorena (%s), ostaje dosadašnja: %v", s.arhivaPut, err)
	return nil
}

// PostaviIzvor pod bravom arhive mijenja izvor i u istoj transakciji ponovno
// spaja letve kojih se tiče. Arhiva je otvorena samo za čitanje, pa se za upis
// otvara zasebno i po završetku se čitač zamjenjuje novim — inače bi stranice
// još neko vrijeme pokazivale spoj kakav je bio prije promjene.
func (s *Server) PostaviIzvor(i arhiva.Izvor) ([]string, error) {
	if s.arhivaPut == "" {
		return nil, fmt.Errorf("nije poznato gdje arhiva stoji")
	}
	brava, err := arhiva.Uzmi(s.arhivaPut, "promjena izvora "+i.Naziv, "")
	if err != nil {
		return nil, err
	}
	defer brava.Pusti()
	db, err := sql.Open("sqlite", gocopdb.ZaPisanje(s.arhivaPut, "_pragma=journal_mode(WAL)"))
	if err != nil {
		return nil, err
	}
	defer db.Close() //nolint:errcheck // izmjena je već potvrđena u transakciji
	letve, err := arhiva.PostaviIzvor(db, i)
	if err != nil || len(letve) == 0 {
		return nil, err
	}
	return letve, s.ponovoOtvoriArhivu()
}

// IzgradiLetvu gradi jednu letvu iz stabla s datotekama. Tijek se piše u
// zapisi — naredbenom retku na zaslon, stranici u posao koji crta traku.
// Arhiva je otvorena samo za čitanje, pa gradnja ide zasebnom vezom, a po
// završetku se čitač zamjenjuje novim.
func (s *Server) IzgradiLetvu(letva string, zapisi io.Writer) (arhiva.Izvjestaj, error) {
	return s.IzgradiLetvuUzZamjenu(letva, zapisi)
}

// IzgradiLetvuUzZamjenu gradi jednu letvu kao IzgradiLetvu, dopuštajući
// izričito zamijenjenim nizovima da budu kraći od primljenog paketa.
func (s *Server) IzgradiLetvuUzZamjenu(letva string, zapisi io.Writer, zamjene ...arhiva.ZamjenaNiza) (arhiva.Izvjestaj, error) {
	var iz arhiva.Izvjestaj
	if s.podaciDir == "" {
		return iz, fmt.Errorf("ovo računalo nema stablo s izvornim datotekama")
	}
	if s.arhivaPut == "" {
		return iz, fmt.Errorf("nije poznato gdje arhiva stoji")
	}
	if zapisi == nil {
		zapisi = io.Discard
	}
	iz, err := arhiva.Izgradi(s.podaciDir, s.arhivaPut, letva, zapisi, zamjene...)
	if err != nil {
		return iz, err
	}
	fmt.Fprintf(zapisi, "\nnizova %d, očitanja %d, spojenih vrijednosti %d\n", iz.Nizova, iz.Ocitanja, iz.Spojenih)
	return iz, s.ponovoOtvoriArhivu()
}

// potpisnikPaketa javlja tko je potpisao paket letve; bez razmjene računalo
// ne zna čiji je ključ, kao dok nije u mreži
func (s *Server) potpisnikPaketa(ctx context.Context, izdao string, javni ed25519.PublicKey) (peers.Potpisnik, error) {
	if s.peersService == nil {
		return peers.PotpisnikNeprovjeren, nil
	}
	return s.peersService.PotpisnikPaketa(ctx, izdao, javni)
}

// MakniNiz briše niz koji je ostao u arhivi iako mu datoteke u stablu više
// nema, pa zatim otvara arhivu iznova da program odmah vidi novo stanje.
func (s *Server) MakniNiz(letva, izvor, velicina, vrsta string) (int, error) {
	return s.urediArhivu(func(db *sql.DB) (int, error) {
		return arhiva.MakniNiz(db, s.arhivaPut, s.podaciDir, letva, izvor, velicina, vrsta)
	})
}

// urediArhivu otvara arhivu za izmjenu koju zatraži operater, npr. micanje niza
// ili snimke bez datoteke, a poslije je otvara iznova da program odmah vidi
// novo stanje.
func (s *Server) urediArhivu(izmjena func(db *sql.DB) (int, error)) (int, error) {
	if s.arhivaPut == "" {
		return 0, fmt.Errorf("nije poznato gdje arhiva stoji")
	}
	db, _ := sql.Open("sqlite", gocopdb.ZaPisanje(s.arhivaPut)) // upravljač je upisan, a adresu provjerava tek prva naredba
	defer db.Close()
	n, err := izmjena(db)
	if err != nil {
		return 0, err
	}
	return n, s.ponovoOtvoriArhivu()
}

// MakniSnimku briše snimku korita koja je ostala u arhivi iako joj datoteke u
// stablu više nema, pa zatim otvara arhivu iznova da program odmah vidi novo
// stanje.
func (s *Server) MakniSnimku(letva, datum string) (int, error) {
	return s.urediArhivu(func(db *sql.DB) (int, error) {
		return arhiva.MakniSnimku(db, s.arhivaPut, s.podaciDir, letva, datum)
	})
}

// MakniKrivulje briše krivulje protoka letve kojoj je iz stabla nestala
// datoteka krivulja, pa zatim otvara arhivu iznova da program odmah vidi novo
// stanje.
func (s *Server) MakniKrivulje(letva string) (int, error) {
	return s.urediArhivu(func(db *sql.DB) (int, error) {
		return arhiva.MakniKrivulje(db, s.arhivaPut, s.podaciDir, letva)
	})
}

// IzdajArhivu sastavlja .cop pakete i osvježava katalog. Probno izdavanje sve
// izračuna a ništa ne zapiše — po njemu se prije klika vidi što bi se
// promijenilo i zašto.
func (s *Server) IzdajArhivu(letva string, probno bool, zapisi io.Writer) (arhiva.IzvjestajIzdanja, error) {
	var iz arhiva.IzvjestajIzdanja
	if s.arhivaPut == "" {
		return iz, fmt.Errorf("nije poznato gdje arhiva stoji")
	}
	if s.paketiDir == "" {
		return iz, fmt.Errorf("nije zadana mapa u koju se izdaje")
	}
	db, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(s.arhivaPut))
	if err != nil {
		return iz, err
	}
	defer db.Close()
	return arhiva.Izdaj(db, s.paketiDir, s.recorder.Cvor(), letva, probno, s.kazaloArhive, zapisi)
}

// KatalogIzdanja čita što je dosad izdano. Mape koje nema nije greška: na ovom
// čvoru se još nije izdavalo.
func (s *Server) KatalogIzdanja() (arhiva.Katalog, error) {
	if s.paketiDir == "" {
		return arhiva.Katalog{}, nil
	}
	return arhiva.UcitajKatalog(s.paketiDir)
}

func (s *Server) SetAddr(addr string) {
	s.addr = addr
	if s.postavke != nil {
		s.postavke.postaviAddr(addr)
	}
}

// danTjednaHR piše dan riječju, kako stoji u naslovu lista dnevnika.
func danTjednaHR(t time.Time) string {
	return [...]string{"Nedjelja", "Ponedjeljak", "Utorak", "Srijeda",
		"Četvrtak", "Petak", "Subota"}[int(t.Weekday())]
}

// nazivLetvePoSifri daje naziv letve iz registra po šifri; grešku čitanja
// bilježi u dnevnik programa i vraća prazno da stranica nastavi.
func (s *Server) nazivLetvePoSifri(ctx context.Context, letva string) string {
	if s.stationService == nil {
		return ""
	}
	st, err := s.stationService.GetStationByCode(ctx, letva)
	if err != nil {
		log.Printf("uvoz HydroView: naziv letve %s se ne da pročitati: %v", letva, err)
		return ""
	}
	if st == nil {
		return ""
	}
	return st.Name
}

// karticaLetve daje put do kartice letve i njezin naziv po šifri; prazno
// kad letve nema u registru ili se ne da pročitati
func (s *Server) karticaLetve(ctx context.Context, letva string) (kartica, naziv string) {
	if s.stationService == nil {
		return "", ""
	}
	st, err := s.stationService.GetStationByCode(ctx, letva)
	if err != nil {
		log.Printf("kartica letve %s se ne da pročitati: %v", letva, err)
		return "", ""
	}
	if st == nil {
		return "", ""
	}
	return "/stations/" + st.ID.String(), st.Name
}

// smijeUrediLetvu javlja smije li osoba dirati podatke letve zadane šifrom.
// Pravilo je isto kao za uređivanje kartice (StationService.ProvjeriIzmjenu):
// globalni administrator smije sve, a uprava i rukovoditelji samo letve na
// dionicama svog dosega. Arhiva je zajednička i sinkronizira se na sve
// čvorove, pa uvoz tuđe letve nije nered nego tuđi podatak prepisan tuđom
// rukom.
//
// Letva koju registar ne poznaje ne pripada nikome, pa je smije dirati samo
// globalni administrator.
func (s *Server) smijeUrediLetvu(perms *models.UserPermissions, letva string) (bool, error) {
	if perms == nil || perms.IsGlobalAdmin {
		return perms != nil, nil
	}
	st, err := s.letvaIzRegistra(letva)
	if err != nil {
		return false, err
	}
	return st != nil && s.stationService.ProvjeriIzmjenu(perms, st) == nil, nil
}

// letvaIzRegistra je letva zadana šifrom; nil kad je registar nema
func (s *Server) letvaIzRegistra(letva string) (*models.Station, error) {
	if s.stationService == nil || strings.TrimSpace(letva) == "" {
		return nil, nil
	}
	return s.stationService.GetStationByCode(context.Background(), strings.TrimSpace(letva))
}

// oznakeKvara je repozitorij ručnih oznaka kvara mjernog uređaja; nil bez
// baze.
func (s *Server) oznakeKvara() *repository.KvarUredjajaRepository {
	if s.db == nil {
		return nil
	}
	return repository.NewKvarUredjajaRepository(s.db, s.recorder)
}

// smijeOznacitiKvar javlja smije li osoba stavljati, zatvarati i brisati
// ručnu oznaku kvara mjernog uređaja letve (Odluke (18. 12. 2026.), pravo
// b)): tko smije uređivati letvu, ima dužnost na njezinoj dionici ili smije
// ručno pokrenuti prognozu, a to su globalni administrator, dežurni i uprava
// bilo kojeg sektora. Bez njih 36 letvi koje prognoza čita ne bi imao tko
// označiti, jer nemaju dionicu. Oznaka kvara nije izmjena registra, pa je
// stavlja i vodočuvar te dionice.
func (s *Server) smijeOznacitiKvar(perms *models.UserPermissions, letva string) (bool, error) {
	if perms == nil {
		return false, nil
	}
	if perms.SmijeGeneriratiPrognozu() {
		return true, nil
	}
	st, err := s.letvaIzRegistra(letva)
	if err != nil || st == nil {
		return false, err
	}
	if s.stationService.ProvjeriIzmjenu(perms, st) == nil {
		return true, nil
	}
	return slices.ContainsFunc(st.SectionCodes, func(code string) bool { return perms.AllowedSections[code] }), nil
}

// letvaUStablu javlja drži li ovaj čvor izvorne datoteke letve: unos u
// arhivu piše u to stablo, pa bez njega nema što unijeti
func (s *Server) letvaUStablu(letva string) bool {
	letve, err := arhiva.Letve(s.podaciDir)
	_, ima := letve[strings.TrimSpace(letva)]
	return err == nil && ima
}

// koteNuleLetve vraća kote nule letve u starom i novom sustavu. Snimka korita
// nosi kotu nule u zaglavlju, ali ne i sustav — pa se sustav prepoznaje tako
// da se ta brojka usporedi s ove dvije. Razlika je na Dravi dvadesetak
// centimetara: premalo da iskoči kao greška, dovoljno da izgleda kao da se
// korito produbilo.
func (s *Server) koteNuleLetve(letva string) (stara, nova float64, ok bool, err error) {
	st, err := s.letvaIzRegistra(letva)
	if err != nil || st == nil {
		return 0, 0, false, err
	}
	if st.ZeroDatum != nil {
		stara = *st.ZeroDatum
	}
	if st.ZeroDatumNew != nil {
		nova = *st.ZeroDatumNew
	}
	return stara, nova, stara != 0 || nova != 0, nil
}

// sektoriZaPopis su sektori za čipove na popisima; bez imenika nema ih.
func (s *Server) sektoriZaPopis() ([]models.Sector, error) {
	if s.userService == nil {
		return nil, nil
	}
	return s.userService.ListSectors()
}
