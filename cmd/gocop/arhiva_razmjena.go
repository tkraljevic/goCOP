package main

// Arhiva vodostaja putuje razmjenom kao .cop paketi letvi. Čvor koji izdaje
// arhivu (Uvozi → Izdavanje) za svaki paket iz kataloga zapiše u knjigu
// kazalo — letva, izdanje, otisak, razdoblje, veličina — a sam paket stavi u
// spremište sadržaja. Kazalo drže svi čvorovi; paket dohvaća samo čvor
// kojemu ga pretplata pokriva (vrsta „arhiva” ili „sve vrste” za područje
// ili sektor letve ili za sva područja, bez obzira na godine i na razinu
// sadržaja, ili čvor koji prati sve; vidi pretplate.Subscription.matches i
// pretplate.Wants.ZeliSadrzaj), i to od bilo kojeg čvora koji ga već ima. Kad
// paket stigne i prođe provjeru otiska, ugradi se kao i paket učitan ručno.
// Rok držanja iz pretplate poslije otpusti primljeni paket sa spremišta, a
// ugrađena arhiva ostaje i paket se ne traži ponovno.

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/disk"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/potrosnja"
	"gocop/internal/prognoza"
	"gocop/internal/razmjenarijecima"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
	"gocop/internal/ulogecvora"
	"gocop/internal/web"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// EntitetArhive je kazalo jednog paketa u knjizi; ključ je letva
const EntitetArhive = "arhiva_paket"

// VrstaPaketa je vrsta .cop paketa u spremištu sadržaja
const VrstaPaketa = "application/vnd.gocop.arhiva"

// otvoriSadrzaj otvara spremište sadržaja i prijavljuje mu mapu paketa
// arhive: paketi-arhive/GGGG-MM/<otisak>.cop. Prijava ide prije prvog
// upisa i prije seljenja iz baze, inače bi novi paketi završili u ostalo,
// bez nastavka.
func otvoriSadrzaj(put string) (*sadrzaj.Spremiste, error) {
	return otvoriSadrzajSMapomPaketa(put, "paketi-arhive", ".cop")
}

// otvoriSadrzajSMapomPaketa otvara spremište i prijavljuje mu mapu i
// nastavak paketa arhive; spremište kojem prijava ne uspije zatvara
func otvoriSadrzajSMapomPaketa(put, mapa, nastavak string) (*sadrzaj.Spremiste, error) {
	sp, err := sadrzaj.Otvori(put)
	if err != nil {
		return nil, err
	}
	if err := sp.PostaviMapuVrste(VrstaPaketa, mapa, nastavak); err != nil {
		_ = sp.Zatvori() // vraća se greška prijave, ne zatvaranja
		return nil, err
	}
	return sp, nil
}

// paketUKnjizi je kazalo paketa kako stoji u knjizi
type paketUKnjizi struct {
	Letva   string `json:"letva"`
	Izdanje int    `json:"izdanje"`
	Otisak  string `json:"otisak"`  // otisak podataka, kao u manifestu
	Sadrzaj string `json:"sadrzaj"` // SHA-256 datoteke, ime u spremištu
	Bajtova int64  `json:"bajtova"`
	Nizova  int    `json:"nizova"`
	Zapisa  int    `json:"zapisa"`
	Od      string `json:"od"`
	Do      string `json:"do"`
	Izdao   string `json:"izdao"`
	Kanal   string `json:"kanal"` // arhiva/područje/0
}

type razmjenaArhive struct {
	baza      *sql.DB
	rec       *ledger.Recorder
	sp        *sadrzaj.Spremiste
	ugradi    func(*arhiva.Sadrzaj) error                         // ugradnja i ponovno otvaranje arhive (Server.UgradiPaket)
	zeli      func(ctx context.Context, kanal, vrsta string) bool // pokriva li pretplata sadržaj
	preuzima  func() bool                                         // čvor sam preuzima vodostaje (uloga)
	arhivaPut string
	paketiDir string

	mu       sync.Mutex             // jedan krug objave i primanja u isto vrijeme
	jm       sync.Mutex             // čuva javljeno; stanje ga čita dok krug traje
	javljeno map[string]bool        // što je jednom zapisano u dnevnik, da se ne ponavlja svaki krug
	zapele   map[string]zapeliPaket // paket koji nije ugrađen ili objavljen (gubitak očitanja, nečitljiva datoteka, smetnja pri ugradnji), po „primanje:”, „objava:”, „necitljiv:” ili „ugradnja:” i letvi (pod jm)
	potakni  chan struct{}
	nakon    func() // zove se nakon ugradnje primljenih paketa (pod jm); nil bez nje
}

// naUgradnju postavi što se zove kad se ugrade paketi primljeni razmjenom:
// snijeg na tlu tada iznova računa pragove iz arhive.
func (r *razmjenaArhive) naUgradnju(f func()) {
	r.jm.Lock()
	r.nakon = f
	r.jm.Unlock()
}

func novaRazmjenaArhive(baza *sql.DB, rec *ledger.Recorder, sp *sadrzaj.Spremiste, srv *web.Server, p *peers.Service, arhivaPut, paketiDir string) *razmjenaArhive {
	return &razmjenaArhive{baza: baza, rec: rec, sp: sp, ugradi: srv.UgradiPaket, zeli: p.ZeliSadrzaj,
		preuzima: func() bool { return ulogecvora.Preuzima(p) }, arhivaPut: arhivaPut, paketiDir: paketiDir,
		javljeno: map[string]bool{}, zapele: map[string]zapeliPaket{}, potakni: make(chan struct{}, 1)}
}

// kanalLetve je kanal sadržaja paketa: područje prve dionice uz letvu, a
// strana i meteorološka letva (nema retka) su područje 0. Greška čitanja
// vraća se pozivatelju, da paket ne ode u kanal bez područja.
func kanalLetve(ctx context.Context, baza *sql.DB, letva string) (string, error) {
	var area int
	err := baza.QueryRowContext(ctx, `SELECT s.area_id FROM stations st
		JOIN section_stations ss ON ss.station_id = st.id
		JOIN sections s ON s.code = ss.section_code
		WHERE st.code = ? ORDER BY s.code LIMIT 1`, letva).Scan(&area)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	return fmt.Sprintf("%s/%d/0", ledger.ChannelArhiva, area), nil
}

// objavi zapisuje u knjigu kazalo svakog paketa iz kataloga ovog čvora
// kojega knjiga još nema u tom izdanju. Paket ide u spremište sadržaja.
func (r *razmjenaArhive) objavi(ctx context.Context) (int, error) {
	paketi, err := r.paketiZaObjavu()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range paketi {
		objavljen, err := r.objaviPaket(ctx, p)
		if err != nil {
			return n, err
		}
		if objavljen {
			n++
		}
	}
	return n, nil
}

// paketiZaObjavu daje retke kataloga ovog čvora. Objavljuje samo onaj tko je
// katalog izdao: mapa paketa prenesena s drugog računala nije ovog čvora.
func (r *razmjenaArhive) paketiZaObjavu() ([]arhiva.UPaketu, error) {
	if r.paketiDir == "" || r.sp == nil {
		return nil, nil
	}
	k, err := arhiva.UcitajKatalog(r.paketiDir)
	if err != nil {
		return nil, err
	}
	if k.Izdao != "" && k.Izdao != r.rec.Cvor() {
		return nil, nil
	}
	return k.Paketi, nil
}

// objaviPaket upisuje kazalo jednog retka kataloga i kaže je li upisano.
// Redak bez letve ili bez datoteke preskače bez traga: takve je zapisivalo
// izdanje 0.0.37, paketa za njih nema, a pokušaj čitanja javljao je grešku u
// dnevnik svake dvije minute. Isto i redak čija letva ili datoteka nije
// obično ime u mapi paketa (arhiva.ProvjeriRedKataloga): sljedeće izdavanje
// ga izbaci iz kataloga. Objavljeni paket je najnoviji paket letve, pa s
// pločice odlazi i tuđi paket te letve koji ovdje nije ugrađen: primanje
// vlastiti paket preskače, pa ga inače ne bi maknulo do ponovnog pokretanja.
func (r *razmjenaArhive) objaviPaket(ctx context.Context, p arhiva.UPaketu) (bool, error) {
	if p.Letva == "" || p.Datoteka == "" || arhiva.ProvjeriRedKataloga(p) != nil {
		return false, nil
	}
	if preskoci, err := r.neObjavljuje(ctx, p); preskoci || err != nil {
		return false, err
	}
	b, err := os.ReadFile(filepath.Join(r.paketiDir, p.Datoteka))
	if err != nil {
		log.Printf("arhiva: paket %s nije pročitan: %v", p.Datoteka, err)
		return false, nil
	}
	if r.odnosiObjavljeno(ctx, p, b) {
		return false, nil
	}
	return r.objaviUKazalo(ctx, p, b)
}

// objaviUKazalo određuje kanal letve i upisuje paket u spremište i kazalo.
// Greška čitanja područja zadržava samo taj paket za idući krug i ide u
// dnevnik najviše jednom dok traje.
func (r *razmjenaArhive) objaviUKazalo(ctx context.Context, p arhiva.UPaketu, b []byte) (bool, error) {
	kanal, err := kanalLetve(ctx, r.baza, p.Letva)
	if err != nil {
		r.javiJednom("kanal:"+p.Letva, "arhiva: područje letve %s nije pročitano, paket čeka idući krug: %v", p.Letva, err)
		return false, nil
	}
	r.zaboraviJavljeno("kanal:" + p.Letva)
	if err := r.upisiUKazalo(ctx, p, b, kanal); err != nil {
		return false, err
	}
	r.makniZapelu("objava:" + p.Letva)
	r.makniZapelu("primanje:" + p.Letva)
	r.makniZapelu("necitljiv:" + p.Letva)
	r.makniZapelu("ugradnja:" + p.Letva)
	return true, nil
}

// neObjavljuje: kazalo već ima ovo ili novije izdanje, ili je ovaj paket već
// jednom zadržan jer bi odnio tuđa očitanja (isti otisak, pa se ne računa
// iznova svaki krug).
func (r *razmjenaArhive) neObjavljuje(ctx context.Context, p arhiva.UPaketu) (bool, error) {
	vec, err := r.vecUKazalu(ctx, p)
	if err != nil {
		return true, err
	}
	if vec {
		// paket koji nije objavljen više nije važan
		r.makniZapelu("objava:" + p.Letva)
		return true, nil
	}
	return r.jeJavljeno(kljucNeobjavljenog(p)), nil
}

func kljucNeobjavljenog(p arhiva.UPaketu) string {
	return "neobjavljeno:" + p.Letva + "|" + p.Otisak
}

// odnosiObjavljeno uspoređuje paket b sa zadnjim tuđim paketom letve u
// kazalu. Uloge su prešle na ovo računalo, a njegovo stablo nema ono što je
// međuvremeni izdavatelj već objavio, i ne cijeli niz koji tuđi paket ima
// (arhiva.GubitakPremaPaketu, drugi izdavatelj): paket se tada ne
// objavljuje, to se javi u dnevnik i na pločicu i vrati true. Paket koji se
// ne da pročitati ide kao i prije.
func (r *razmjenaArhive) odnosiObjavljeno(ctx context.Context, p arhiva.UPaketu, b []byte) bool {
	prije, izdao := r.tudiPaketUKazalu(ctx, p.Letva)
	if prije == nil {
		return false
	}
	novi, err := arhiva.Procitaj(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return false
	}
	g := arhiva.GubitakPremaPaketu(prije, novi)
	if !g.Ima() {
		return false
	}
	r.javiJednom(kljucNeobjavljenog(p), "arhiva: paket letve %s (v%d) nije objavljen: u njemu nema %d očitanja %s koja je objavilo računalo %s.%s Na ovom računalu treba dopuniti izvorne datoteke.",
		p.Letva, p.Izdanje, g.Ocitanja, g.Razdoblje(models.Zagreb), izdao, nizoviRijecima(g.Nizovi))
	r.zapamtiZapelu("objava:"+p.Letva, zapeliPaket{objava: true, letva: p.Letva, racunalo: izdao, razdoblje: g.Razdoblje(models.Zagreb),
		nizovi: g.Nizovi})
	return true
}

// tudiPaketUKazalu čita zadnji paket letve u kazalu kad ga je izdalo drugo
// računalo, i kaže koje. Paket koji je zadnji izdalo ovo računalo ne
// uspoređuje se: izdavatelj smije sam mijenjati svoje podatke. Bez bajtova
// prethodnog paketa (ErrNema) nema usporedbe; tada štiti primanje na drugim
// računalima.
func (r *razmjenaArhive) tudiPaketUKazalu(ctx context.Context, letva string) (*arhiva.Sadrzaj, string) {
	v, err := r.rec.Latest(ctx, EntitetArhive, letva)
	var bio paketUKnjizi
	if err != nil || v.Archived || v.NodeID == r.rec.Cvor() || json.Unmarshal(v.Payload, &bio) != nil {
		return nil, ""
	}
	b, _, err := r.sp.Citaj(ctx, bio.Sadrzaj)
	if err != nil {
		return nil, ""
	}
	s, err := arhiva.Procitaj(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, ""
	}
	return s, v.NodeID
}

// uMrezi javlja ima li kazalo paket arhive letve ili točke, s bilo kojeg
// računala i bez obzira je li ovdje ugrađen. Povučen paket (spomenik) se
// ne broji.
func (r *razmjenaArhive) uMrezi(letva string) (bool, error) {
	v, err := r.rec.Latest(context.Background(), EntitetArhive, letva)
	if errors.Is(err, ledger.ErrNoVersion) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !v.Archived, nil
}

// zapeliPaket je paket koji nije ugrađen ili objavljen (gubitak očitanja,
// nečitljiva datoteka ili smetnja pri ugradnji). Letva i računalo su šifre;
// rečenicu s nazivima slaže pločica (zapeleRijecima), jer dežurni šifre ne zna.
type zapeliPaket struct {
	objava    bool     // ovo računalo nije objavilo svoj paket; inače nije ugradilo tuđi
	necitljiv bool     // paket koji je stigao ne da se pročitati s diska
	ceka      bool     // ugradnja nije uspjela zbog prolazne smetnje i ponavlja se
	letva     string   // šifra letve
	racunalo  string   // tko je izdao paket koji nije ugrađen, ili tko je objavio očitanja koja nedostaju
	razdoblje string   // razdoblje očitanja koja bi nestala, arhiva.Gubitak.Razdoblje
	nizovi    []string // nizovi kojih u paketu nema uopće, arhiva.Gubitak.Nizovi (samo pri objavi)
}

// recenica je zapeli paket riječima dežurnog, uz naziv letve i računala
func (z zapeliPaket) recenica(letva, racunalo string) string {
	if z.necitljiv {
		return fmt.Sprintf("Paket letve %s ne da se pročitati s diska. Provjeri disk i prava datoteka ili javi administratoru.", letva)
	}
	if z.ceka {
		return fmt.Sprintf("Paket letve %s nije ugrađen. Program će pokušati ponovno. Provjeri ima li na disku mjesta ili javi administratoru.", letva)
	}
	if z.objava {
		return fmt.Sprintf("Nije objavljeno: paket letve %s nema očitanja %s koja je objavilo računalo %s.%s "+
			"Na ovom računalu treba dopuniti izvorne datoteke (javi administratoru). Na drugim računalima ostaju dosadašnja očitanja.",
			letva, z.razdoblje, racunalo, nizoviRijecima(z.nizovi))
	}
	return fmt.Sprintf("Odbijeno: paket letve %s s računala %s nije ugrađen, jer bi nestala očitanja %s "+
		"Na računalu %s treba dopuniti izvorne datoteke (javi administratoru). Ovdje ostaju dosadašnja očitanja.",
		letva, racunalo, z.razdoblje, racunalo)
}

// nizoviRijecima je rečenica o nizovima kojih u paketu nema, s razmakom
// ispred; prazna kad ih nema.
func nizoviRijecima(nizovi []string) string {
	switch len(nizovi) {
	case 0:
		return ""
	case 1:
		return " U paketu nema niza " + nizovi[0] + "."
	}
	return " U paketu nema nizova " + strings.Join(nizovi, ", ") + "."
}

// zapamtiZapelu pamti zapeli paket pod ključem
func (r *razmjenaArhive) zapamtiZapelu(kljuc string, z zapeliPaket) {
	r.jm.Lock()
	defer r.jm.Unlock()
	if r.zapele == nil {
		r.zapele = map[string]zapeliPaket{}
	}
	r.zapele[kljuc] = z
}

// makniZapelu briše zapeli paket pod ključem: paket je ugrađen ili
// objavljen, ili više nije važan
func (r *razmjenaArhive) makniZapelu(kljuc string) {
	r.jm.Lock()
	defer r.jm.Unlock()
	delete(r.zapele, kljuc)
}

// makniRijesene briše zapele primljene pakete letvi kojima paket više ne
// treba: ugrađen je sa stranice Paket, stiglo je novije izdanje, letva se
// više ne prati ili je njezin paket povučen. Bez toga bi upozorenje ostalo na
// pločici do ponovnog pokretanja. Neobjavljeni paketi ostaju.
func (r *razmjenaArhive) makniRijesene(ceka map[string]bool) {
	r.jm.Lock()
	defer r.jm.Unlock()
	maps.DeleteFunc(r.zapele, func(_ string, z zapeliPaket) bool { return !z.objava && !ceka[z.letva] })
}

// zapeleRijecima su rečenice zapelih paketa za pločicu: letva nazivom iz
// registra, računalo nazivom koji pločica inače koristi (cvorovi, po šifri
// čvora). Bez naziva ostaje šifra.
func (r *razmjenaArhive) zapeleRijecima(ctx context.Context, zapele []zapeliPaket, cvorovi map[string]string) []string {
	var out []string
	for _, z := range zapele {
		out = append(out, z.recenica(r.nazivLetve(ctx, z.letva), cmp.Or(cvorovi[z.racunalo], z.racunalo)))
	}
	return out
}

// nazivLetve je naziv letve iz registra; bez njega šifra
func (r *razmjenaArhive) nazivLetve(ctx context.Context, letva string) string {
	var naziv string
	if r.baza != nil {
		_ = r.baza.QueryRowContext(ctx, `SELECT name FROM stations WHERE code = ?`, letva).Scan(&naziv) // bez retka ostaje šifra
	}
	return cmp.Or(naziv, letva)
}

// naziviCvorova su nazivi računala po šifri čvora, kako ih pločica piše
// (cvorRazmjene)
func naziviCvorova(ps []peers.PeerStatus) map[string]string {
	n := map[string]string{}
	for _, p := range ps {
		n[p.NodeID] = cmp.Or(p.Name, p.NodeID)
	}
	return n
}

// vecUKazalu kaže drži li kazalo u knjizi već to izdanje ili novije.
// Objavljuje se samo novije od onoga što kazalo već ima. Kad je drugi čvor
// izdao novije (kućni server noćas za kišomjere), ovaj čvor šuti: inače su se dva
// čvora svake dvije minute nadglasavala istim paketima i knjiga je rasla po
// 1.200 zapisa na sat.
func (r *razmjenaArhive) vecUKazalu(ctx context.Context, p arhiva.UPaketu) (bool, error) {
	v, err := r.rec.Latest(ctx, EntitetArhive, p.Letva)
	if errors.Is(err, ledger.ErrNoVersion) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var bio paketUKnjizi
	return json.Unmarshal(v.Payload, &bio) == nil &&
		(bio.Izdanje > p.Izdanje || (bio.Izdanje == p.Izdanje && bio.Otisak == p.Otisak)), nil
}

// uKazalu je zadnje izdanje letve u kazalu knjige, s bilo kojeg čvora: broj
// i otisak; 0 kad ga nema ili se ne da pročitati, pa broj ide samo po
// katalogu, kao prije. Izdavanje po njemu bira broj, da katalog vraćen na
// stariji ne dodijeli isti broj drugom sadržaju.
func (r *razmjenaArhive) uKazalu(letva string) (int, string) {
	var p paketUKnjizi
	v, err := r.rec.Latest(context.Background(), EntitetArhive, letva)
	if err != nil || json.Unmarshal(v.Payload, &p) != nil {
		return 0, ""
	}
	return p.Izdanje, p.Otisak
}

// upisiUKazalo stavlja paket u spremište sadržaja i upisuje njegovo kazalo u
// knjigu pod zadanim kanalom, u jednoj transakciji da čitanje zadnje verzije
// i upis nove budu u ispravnom poretku.
func (r *razmjenaArhive) upisiUKazalo(ctx context.Context, p arhiva.UPaketu, b []byte, kanal string) error {
	otisak, err := r.sp.Upisi(ctx, VrstaPaketa, b, "ovdje",
		sadrzaj.Veza{Entitet: EntitetArhive, EntitetID: p.Letva, Uloga: "paket", Kanal: kanal})
	if err != nil {
		return err
	}
	tx, err := r.baza.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := r.rec.Record(ctx, tx, EntitetArhive, p.Letva, paketUKnjizi{
		Letva: p.Letva, Izdanje: p.Izdanje, Otisak: p.Otisak, Sadrzaj: otisak, Bajtova: int64(len(b)),
		Nizova: p.Nizova, Zapisa: p.Zapisa, Od: p.Od, Do: p.Do, Izdao: r.rec.Cvor(), Kanal: kanal,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// primi prolazi kazalo u knjizi: što ovaj čvor prati, a nema u tom izdanju,
// zatraži od drugih čvorova; što je stiglo, ugradi. Kad arhivu drži drugi
// posao, ostali paketi tog kruga čekaju idući, da se za svaki ne čeka iznova.
func (r *razmjenaArhive) primi(ctx context.Context) {
	if r.sp == nil || r.arhivaPut == "" {
		return
	}
	verzije, err := r.rec.LatestOf(ctx, []string{EntitetArhive})
	if err != nil {
		log.Printf("arhiva: kazalo: %v", err)
		return
	}
	var ro *sql.DB
	if _, err := os.Stat(r.arhivaPut); err == nil {
		if ro, err = sql.Open("sqlite", db.SamoZaCitanje(r.arhivaPut)); err == nil {
			defer ro.Close()
		}
	}
	trazeno, ugradjeno, zauzeta := 0, 0, false
	ceka := map[string]bool{} // letve čiji paket ovdje još treba
	for _, v := range verzije {
		if v.NodeID == r.rec.Cvor() || v.Archived {
			continue
		}
		var p paketUKnjizi
		if err := json.Unmarshal(v.Payload, &p); err != nil || !ugradivo(p) {
			continue
		}
		var imamo *arhiva.PrimljenoIzdanje
		if ro != nil {
			imamo, _ = arhiva.Primljeno(ro, p.Letva) // stara arhiva bez tablice: kao da paket nije primljen
			if imamo != nil && imamo.Izdanje >= p.Izdanje {
				continue
			}
			if imamo == nil {
				if ostaje, zasto := r.ovdjeOstaje(ro, p); ostaje {
					r.javiJednom("ovdje:"+p.Letva, "arhiva: letva %s sagrađena je na ovom čvoru (%s), paket v%d s čvora %s se ne ugrađuje", p.Letva, zasto, p.Izdanje, p.Izdao)
					continue
				}
			}
		}
		if !r.zeli(ctx, p.Kanal, VrstaPaketa) {
			continue
		}
		ceka[p.Letva] = true
		if !r.sp.Ima(ctx, p.Sadrzaj) {
			if err := r.sp.Zeli(ctx, p.Sadrzaj, VrstaPaketa, int(p.Bajtova), "arhiva", p.Kanal); err == nil {
				trazeno++
			}
			continue
		}
		if zauzeta {
			continue
		}
		var gotov bool
		if gotov, zauzeta = r.ugradiStigli(ctx, ro, v.NodeID, p); !gotov {
			continue
		}
		ugradjeno++
		if ro == nil {
			if ro, err = sql.Open("sqlite", db.SamoZaCitanje(r.arhivaPut)); err == nil {
				defer ro.Close()
			}
		}
	}
	r.makniRijesene(ceka)
	if trazeno > 0 {
		log.Printf("arhiva: zatraženo %d paketa od drugih čvorova", trazeno)
	}
	if ugradjeno > 0 {
		log.Printf("arhiva: ugrađeno %d paketa primljenih razmjenom", ugradjeno)
		r.jm.Lock()
		nakon := r.nakon
		r.jm.Unlock()
		if nakon != nil {
			nakon()
		}
	}
}

// trajnaGreskaPaketa označava grešku paketa koju ponavljanje ne može
// popraviti: kriv sadržaj, neslaganje s kazalom, krivi izdavatelj, starije
// izdanje ili kršenje ograničenja tablice pri upisu.
type trajnaGreskaPaketa struct{ err error }

func (e trajnaGreskaPaketa) Error() string { return e.err.Error() }
func (e trajnaGreskaPaketa) Unwrap() error { return e.err }

// jeTrajnaGreskaUgradnje javlja je li greška iz r.ugradi nastala zbog
// sadržaja samog paketa (starije izdanje ili neispravan redak koji odbija
// ograničenje baze), a ne zbog diska, brave ili prekida.
func jeTrajnaGreskaUgradnje(err error) bool {
	var unatrag *arhiva.Unatrag
	if errors.As(err, &unatrag) {
		return true
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		osnovni := se.Code() & 0xff
		return osnovni == sqlite3.SQLITE_CONSTRAINT || osnovni == sqlite3.SQLITE_MISMATCH
	}
	return false
}

// smetaSvimPaketima javlja je li ugradnja pala zbog arhive ili njezina diska
// (nema mjesta, samo za čitanje, oštećena datoteka). Ista bi smetnja srušila
// i svaki sljedeći paket u krugu.
func smetaSvimPaketima(err error) bool {
	var se *sqlite.Error
	if errors.As(err, &se) {
		return slices.Contains([]int{sqlite3.SQLITE_FULL, sqlite3.SQLITE_READONLY, sqlite3.SQLITE_IOERR,
			sqlite3.SQLITE_CANTOPEN, sqlite3.SQLITE_CORRUPT, sqlite3.SQLITE_NOTADB}, se.Code()&0xff)
	}
	var staza *os.PathError // npr. brava uz arhivu na punom disku
	return errors.As(err, &staza)
}

// ugradiStigli ugradi paket koji je već stigao i javi je li ugrađen. Trajno
// neispravan paket pamti se kao odbijen i više se ne pokušava. Privremena
// greška ugradnje (npr. pun disk) i zauzeta arhiva čekaju idući krug; stani
// kaže da ostale pakete u ovom krugu ne treba ni pokušavati.
func (r *razmjenaArhive) ugradiStigli(ctx context.Context, ro *sql.DB, autor string, p paketUKnjizi) (ugradjen, stani bool) {
	kljuc := fmt.Sprintf("%s|%d", p.Letva, p.Izdanje)
	if r.jeJavljeno("neuspjelo:" + kljuc) {
		return false, false
	}
	b, _, err := r.sp.Citaj(ctx, p.Sadrzaj)
	if err != nil {
		r.javiJednom("necitljiv:"+kljuc, "arhiva: paket letve %s (v%d) ne da se pročitati s diska: %v", p.Letva, p.Izdanje, err)
		r.zapamtiZapelu("necitljiv:"+p.Letva, zapeliPaket{necitljiv: true, letva: p.Letva})
		return false, false
	}
	r.zaboraviJavljeno("necitljiv:" + kljuc)
	r.makniZapelu("necitljiv:" + p.Letva)
	odbijen, err := r.ugradiPaket(ro, autor, p, b)
	if err == nil {
		r.zaboraviJavljeno("ugradnja:" + kljuc)
		r.zaboraviJavljeno("zauzeto:" + kljuc)
		r.makniZapelu("ugradnja:" + p.Letva)
		return !odbijen, false
	}
	return false, r.obradiGreskuUgradnje(kljuc, p, err)
}

// obradiGreskuUgradnje bilježi grešku ugradnje u dnevnik najviše jednom i
// javlja treba li krug stati (arhiva je zauzeta ili joj smeta disk). Trajne
// greške paketa pamte se kao „neuspjelo”, a privremene čekaju idući krug i
// stoje na pločici.
func (r *razmjenaArhive) obradiGreskuUgradnje(kljuc string, p paketUKnjizi, err error) bool {
	var trajna trajnaGreskaPaketa
	switch {
	case arhiva.JeZauzeta(err):
		r.javiJednom("zauzeto:"+kljuc, "arhiva: paket letve %s (v%d) čeka idući krug, jer arhivu sad drži drugi posao: %v", p.Letva, p.Izdanje, err)
		return true
	case errors.As(err, &trajna):
		r.javiJednom("neuspjelo:"+kljuc, "arhiva: paket %s v%d nije ugrađen: %v", p.Letva, p.Izdanje, err)
		r.makniZapelu("ugradnja:" + p.Letva)
	default:
		r.javiJednom("ugradnja:"+kljuc, "arhiva: paket letve %s (v%d) čeka idući krug, ugradnja nije uspjela: %v", p.Letva, p.Izdanje, err)
		r.zapamtiZapelu("ugradnja:"+p.Letva, zapeliPaket{ceka: true, letva: p.Letva})
		return smetaSvimPaketima(err)
	}
	return false
}

// procitajIProvjeriPaket čita bajtove paketa i provjerava slaganje s kazalom
// i izdavateljem. Svaka greška ovdje je trajna za to izdanje paketa.
func procitajIProvjeriPaket(autor string, p paketUKnjizi, b []byte) (*arhiva.Sadrzaj, error) {
	s, err := arhiva.Procitaj(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, trajnaGreskaPaketa{err}
	}
	if s.Manifest.Letva != p.Letva || s.Manifest.Izdanje != p.Izdanje || s.Manifest.Otisak != p.Otisak {
		return nil, trajnaGreskaPaketa{fmt.Errorf("paket je %s v%d, a kazalo kaže %s v%d",
			s.Manifest.Letva, s.Manifest.Izdanje, p.Letva, p.Izdanje)}
	}
	if s.Manifest.Izdao != autor {
		return nil, trajnaGreskaPaketa{fmt.Errorf("paket je izdalo računalo %q, a u kazalo ga je upisalo %s",
			s.Manifest.Izdao, autor)}
	}
	return s, nil
}

// ugradiPaket čita primljeni paket b, koji je u kazalo upisalo računalo
// autor, i ugrađuje ga. Paket koji je izdalo drugo računalo nego ono koje ga
// je upisalo ne ugrađuje se: po izdavatelju se odlučuje koje se skupine
// uspoređuju (gubitakPrimanja). Kad bi paket odnio očitanja koja arhiva ima
// (gubitakPrimanja), ne ugrađuje ga: to javi u dnevnik i na pločicu i vrati
// true. Kad se arhiva ne da pročitati, vraća grešku, pa paket ide u idući krug.
func (r *razmjenaArhive) ugradiPaket(ro *sql.DB, autor string, p paketUKnjizi, b []byte) (bool, error) {
	s, err := procitajIProvjeriPaket(autor, p, b)
	if err != nil {
		return false, err
	}
	g, err := gubitakPrimanja(ro, s)
	if err != nil {
		return false, fmt.Errorf("arhiva se ne da pročitati: %w", err)
	}
	if g.Ima() {
		r.javiGubitakPrimanja(s, p, g)
		return true, nil
	}
	s.BezGubitka = true
	if err := r.ugradi(s); err != nil {
		return r.obradiGreskuPaketa(s, p, err)
	}
	r.makniZapelu("primanje:" + p.Letva)
	return false, nil
}

// javiGubitakPrimanja zapisuje u dnevnik i na pločicu da paket nije ugrađen
// jer bi odnio očitanja koja arhiva već ima.
func (r *razmjenaArhive) javiGubitakPrimanja(s *arhiva.Sadrzaj, p paketUKnjizi, g arhiva.Gubitak) {
	izdao := s.Manifest.Izdao
	r.javiJednom(fmt.Sprintf("neuspjelo:%s|%d", p.Letva, p.Izdanje),
		"arhiva: paket letve %s (v%d) s računala %s nije ugrađen, jer bi nestalo %d očitanja %s Na računalu %s treba dopuniti izvorne datoteke; ovdje ostaju dosadašnja očitanja.",
		p.Letva, p.Izdanje, izdao, g.Ocitanja, g.Razdoblje(models.Zagreb), izdao)
	r.zapamtiZapelu("primanje:"+p.Letva, zapeliPaket{letva: p.Letva, racunalo: izdao, razdoblje: g.Razdoblje(models.Zagreb)})
}

// obradiGreskuPaketa razvrstava grešku ugradnje paketa: gubitak očitanja
// opažen tek pod bravom javlja isto kao početna provjera, trajnu grešku
// paketa označava za odbijanje, a privremenu vraća za idući krug.
func (r *razmjenaArhive) obradiGreskuPaketa(s *arhiva.Sadrzaj, p paketUKnjizi, err error) (bool, error) {
	var gg arhiva.GreskaGubitka
	if errors.As(err, &gg) {
		r.javiGubitakPrimanja(s, p, gg.Gubitak)
		return true, nil
	}
	if jeTrajnaGreskaUgradnje(err) {
		return false, trajnaGreskaPaketa{err}
	}
	return false, err
}

// gubitakPrimanja kaže što bi paket s odnio iz arhive ro: rupe u skupinama
// koje paket nosi, i to u onima koje je ovo računalo sagradilo ili primilo
// od drugog izdavatelja. Paket s računala čije je stablo zastarjelo ne smije
// odnijeti ono što je već tu. Skupinu koju je izdavatelj paketa sam donio
// smije mijenjati (zamjena niza, uvoz stranog izvora, ukinut ispravak po
// ručnom), i kad je letvu u međuvremenu izdalo drugo računalo
// (arhiva.GubitakUArhivi).
func gubitakPrimanja(ro *sql.DB, s *arhiva.Sadrzaj) (arhiva.Gubitak, error) {
	if ro == nil {
		return arhiva.Gubitak{}, nil
	}
	return arhiva.GubitakUArhivi(ro, s)
}

// ovdjeOstaje javlja da letvu koju je ovaj čvor sagradio iz svog stabla (a
// nije je primio paketom) paket ne zamjenjuje, i zašto. Čvor koji sam
// preuzima vodostaje drži svoje letve. Čvor koji ne preuzima sagradio ih je
// dok je još preuzimao, pa mu stoje: paket ih zamjenjuje kad nosi sve što
// one imaju — do istog ili kasnijeg dana i barem jednako zapisa. Inače je
// laptop, otkad kućni server preuzima, ostao bez novih kiša Pljuska.
func (r *razmjenaArhive) ovdjeOstaje(ro *sql.DB, p paketUKnjizi) (bool, string) {
	var nizova, zapisa int
	var do sql.NullString
	_ = ro.QueryRow(`SELECT count(*), coalesce(sum(zapisa), 0), max(do_) FROM nizovi WHERE letva = ?`, p.Letva).Scan(&nizova, &zapisa, &do)
	switch {
	case nizova == 0:
		return false, ""
	case r.preuzima == nil || r.preuzima():
		return true, "čvor sam preuzima vodostaje"
	case p.Do < do.String:
		return true, "ovdje seže do " + do.String + ", paket do " + p.Do
	case p.Zapisa < zapisa:
		return true, fmt.Sprintf("ovdje %d zapisa, paket %d", zapisa, p.Zapisa)
	}
	return false, ""
}

func (r *razmjenaArhive) javiJednom(kljuc, format string, args ...any) {
	r.jm.Lock()
	bilo := r.javljeno[kljuc]
	r.javljeno[kljuc] = true
	r.jm.Unlock()
	if !bilo {
		log.Printf(format, args...)
	}
}

func (r *razmjenaArhive) jeJavljeno(kljuc string) bool {
	r.jm.Lock()
	defer r.jm.Unlock()
	return r.javljeno[kljuc]
}

func (r *razmjenaArhive) zaboraviJavljeno(kljuc string) {
	r.jm.Lock()
	delete(r.javljeno, kljuc)
	r.jm.Unlock()
}

// stanjeArhive je napredak arhive za pločicu razmjene
type stanjeArhive struct {
	UKazalu     int    // paketa u kazalu (svih čvorova)
	Vlastitih   int    // izdao ih je ovaj čvor
	Ugradjeno   int    // primljeni i ugrađeni, ili letva sagrađena ovdje
	Ceka        int    // prati ih, a još nisu ugrađeni
	CekaBajtova int64  // od toga još nisu ni stigli
	Stiglo      int    // od onih koji čekaju, toliko ih je stiglo i čeka samo ugradnju
	NePrati     int    // pretplata ih ne pokriva
	Odbijeno    int    // nisu se dali ugraditi
	Trenutno    string // posao koji upravo drži arhivu
	// Zapele su paketi koji nisu ugrađeni ili objavljeni (gubitak očitanja,
	// nečitljiva datoteka ili smetnja pri ugradnji), poredani po ključu
	Zapele []zapeliPaket
}

// kazaloZaStanje čita kazalo iz verzije; verzija bez letve nije kazalo.
func kazaloZaStanje(v ledger.Version) (paketUKnjizi, bool) {
	var p paketUKnjizi
	if v.Archived || json.Unmarshal(v.Payload, &p) != nil {
		return p, false
	}
	return p, p.Letva != ""
}

// ugradivo: kazalo ima paket i letvu čiji naziv vrijedi (isti filtar kao
// primi); drugo se nikad ne ugrađuje.
func ugradivo(p paketUKnjizi) bool {
	return arhiva.ProvjeriLetvu(p.Letva) == nil && p.Sadrzaj != ""
}

// stanje broji isto što i primi, bez dohvata i ugradnje
func (r *razmjenaArhive) stanje(ctx context.Context) stanjeArhive {
	var st stanjeArhive
	if r == nil {
		return st
	}
	verzije, err := r.rec.LatestOf(ctx, []string{EntitetArhive})
	if err != nil {
		return st
	}
	var ro *sql.DB
	if _, err := os.Stat(r.arhivaPut); err == nil {
		if ro, err = sql.Open("sqlite", db.SamoZaCitanje(r.arhivaPut)); err == nil {
			defer ro.Close()
		}
	}
	for _, v := range verzije {
		p, ima := kazaloZaStanje(v)
		if !ima {
			continue
		}
		st.UKazalu++
		if !ugradivo(p) {
			st.Odbijeno++
			continue
		}
		if v.NodeID == r.rec.Cvor() {
			st.Vlastitih++
			continue
		}
		if ro != nil {
			imamo, _ := arhiva.Primljeno(ro, p.Letva)
			if imamo != nil && imamo.Izdanje >= p.Izdanje {
				st.Ugradjeno++
				continue
			}
			if ostaje, _ := r.ovdjeOstaje(ro, p); imamo == nil && ostaje {
				st.Ugradjeno++
				continue
			}
		}
		if r.zeli != nil && !r.zeli(ctx, p.Kanal, VrstaPaketa) {
			st.NePrati++
			continue
		}
		if r.jeJavljeno(fmt.Sprintf("neuspjelo:%s|%d", p.Letva, p.Izdanje)) {
			st.Odbijeno++
			continue
		}
		st.Ceka++
		if r.sp != nil && !r.sp.Ima(ctx, p.Sadrzaj) {
			st.CekaBajtova += p.Bajtova
			continue
		}
		st.Stiglo++
	}
	st.Trenutno = arhiva.PosaoUTijeku(r.arhivaPut)
	st.Zapele = r.zapeleRedom()
	return st
}

// zapeleRedom su zapeli paketi poredani po ključu, dakle po letvi
func (r *razmjenaArhive) zapeleRedom() []zapeliPaket {
	r.jm.Lock()
	defer r.jm.Unlock()
	var z []zapeliPaket
	for _, k := range slices.Sorted(maps.Keys(r.zapele)) {
		z = append(z, r.zapele[k])
	}
	return z
}

// zapelihNaPlocici je koliko zapelih letvi pločica navodi rečenicom
const zapelihNaPlocici = 5

// najviseZapelih daje prvih zapelihNaPlocici rečenica i koliko ih je još
func najviseZapelih(zapele []string) ([]string, int) {
	if len(zapele) <= zapelihNaPlocici {
		return zapele, 0
	}
	return zapele[:zapelihNaPlocici], len(zapele) - zapelihNaPlocici
}

// pospremanjeSvakih je razmak između dva pospremanja starih paketa u
// spremištu sadržaja
const pospremanjeSvakih = 6 * time.Hour

// paketiKojiOstaju su otisci paketa koje spremište zadržava: po letvi
// paketi zadnjih arhiva.ZadrziIzdanja izdanja iz kazala u knjizi. Nema li
// kazala, vraća nil, pa se ništa ne briše.
func (r *razmjenaArhive) paketiKojiOstaju(ctx context.Context) (map[string]bool, error) {
	zadnje, err := r.rec.LatestOf(ctx, []string{EntitetArhive})
	if err != nil || len(zadnje) == 0 {
		return nil, err
	}
	ostaju := map[string]bool{}
	for _, v := range zadnje {
		povijest, err := r.rec.History(ctx, EntitetArhive, v.EntityID)
		if err != nil {
			return nil, err
		}
		for _, o := range zadnjaIzdanja(povijest) {
			ostaju[o] = true
		}
	}
	return ostaju, nil
}

// zadnjaIzdanja su otisci paketa zadnjih arhiva.ZadrziIzdanja izdanja iz
// povijesti kazala jedne letve (od najnovije verzije prema starijima)
func zadnjaIzdanja(povijest []ledger.Version) []string {
	izdanja := map[int]string{}
	for _, h := range povijest {
		var p paketUKnjizi
		if json.Unmarshal(h.Payload, &p) == nil && p.Sadrzaj != "" && izdanja[p.Izdanje] == "" {
			izdanja[p.Izdanje] = p.Sadrzaj
		}
	}
	brojevi := slices.Sorted(maps.Keys(izdanja))
	var out []string
	for _, b := range brojevi[max(0, len(brojevi)-arhiva.ZadrziIzdanja):] {
		out = append(out, izdanja[b])
	}
	return out
}

// pospremi briše iz spremišta sadržaja pakete starijih izdanja, na svakom
// čvoru: i one koje je izdao i one koje je primio
func (r *razmjenaArhive) pospremi(ctx context.Context) {
	if r.sp == nil {
		return
	}
	ostaju, err := r.paketiKojiOstaju(ctx)
	if err != nil || ostaju == nil {
		if err != nil {
			log.Printf("arhiva: pospremanje starih paketa: %v", err)
		}
		return
	}
	n, err := r.sp.PospremiVrstu(ctx, VrstaPaketa, EntitetArhive, ostaju)
	switch {
	case err != nil:
		log.Printf("arhiva: pospremanje starih paketa: %v", err)
	case n > 0:
		log.Printf("arhiva: obrisano %d starih paketa; ostaju zadnja %d izdanja svake letve", n, arhiva.ZadrziIzdanja)
	}
}

// primljeno javlja da su razmjenom stigle verzije; kazalo arhive pokreće krug
func (r *razmjenaArhive) primljeno(verzije []ledger.Version) {
	for _, v := range verzije {
		if v.Entity == EntitetArhive {
			r.potakniKrug()
			return
		}
	}
}

// potakniKrug pokreće objavu i primanje odmah, ne za dvije minute
func (r *razmjenaArhive) potakniKrug() {
	select {
	case r.potakni <- struct{}{}:
	default:
	}
}

// vrti objavljuje i prima: odmah, na poticaj i svake dvije minute (sadržaj
// stiže u krugovima razmjene, do 48 MB po krugu). Stare pakete pospremi
// odmah nakon pokretanja i zatim svakih šest sati.
func (r *razmjenaArhive) vrti(ctx context.Context) {
	t := time.NewTicker(2 * time.Minute)
	defer t.Stop()
	var pospremljeno time.Time
	for {
		potrosnja.Radi(ctx, potrosnja.RazmjenaArhive, func(ctx context.Context) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if n, err := r.objavi(ctx); err != nil {
				log.Printf("arhiva: objava kazala: %v", err)
			} else if n > 0 {
				log.Printf("arhiva: u kazalo za razmjenu upisano %d paketa", n)
			}
			r.primi(ctx)
			if time.Since(pospremljeno) >= pospremanjeSvakih {
				r.pospremi(ctx)
				pospremljeno = time.Now()
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-r.potakni:
		}
	}
}

// imaStablo javlja drži li čvor stablo izvornih datoteka arhive: barem jednu
// mapu sliva s letvama. Čvor koji je arhivu dobio paketima stablo nema.
func imaStablo(koren string) bool {
	slivovi, err := os.ReadDir(koren)
	if err != nil {
		return false
	}
	for _, s := range slivovi {
		if !s.IsDir() {
			continue
		}
		if letve, err := os.ReadDir(filepath.Join(koren, s.Name())); err == nil && len(letve) > 0 {
			return true
		}
	}
	return false
}

// cvorRazmjene je jedno računalo na pločici. Sirova greška razmjene ne ide
// na pločicu, jer nosi adrese: pločica kaže put i razlog rečenicom, a
// grešku vidi administrator na stranici Sinkronizacija.
func cvorRazmjene(ps peers.PeerStatus, josPrima bool, preko string) web.CvorRazmjene {
	c := web.CvorRazmjene{Naziv: ps.Name, Dostupnost: ps.Reachability, Zadnja: ps.State.LastOK,
		Primljeno: ps.State.Applied, Poslano: ps.State.Sent, Zaostaje: ps.Backlog,
		Neuspjelih: ps.State.Fails, SamoDolazi: ps.SamoDolazi,
		Verzija: ps.Program, Razlicita: ps.RazlicitProgram, JosPrima: josPrima,
		Put: ps.State.Put.Naziv, RTTMs: ps.State.Put.RTTMs, RazlogPuta: ps.State.Put.Razlog, PonovnoU: ps.State.Put.PonovnoU,
		PrekoPosluzitelja: prekoPosluziteljaZa(ps, preko)}
	if c.Naziv == "" {
		c.Naziv = ps.NodeID
	}
	return c
}

// stanjeRazmjene slaže pločicu razmjene za naslovnu: čvorove iz nadzorne
// ploče sinkronizacije, napredak arhive, sadržaj koji čeka, izdavača
// prognoze, zapise koji čekaju nadogradnju i upozorenje kad na disku
// ostaje malo mjesta.
func stanjeRazmjene(ctx context.Context, p *peers.Service, rec *ledger.Recorder, sp *sadrzaj.Spremiste, ra *razmjenaArhive, pb *sql.DB, nd *disk.Nadzor) web.RazmjenaStanje {
	out := web.RazmjenaStanje{Disk: upozorenjaDiska(nd, p.Node())}
	st, err := p.Status(ctx, false)
	if err != nil {
		log.Printf("razmjena: stanje se ne da pročitati: %v", err)
		out.Neprocitano = true
		out.Upozorenja = append(out.Upozorenja, "Stanje razmjene se ne da pročitati. Osvježi stranicu. Ako se ponovi, razlog je u dnevniku programa.")
		return out
	}
	razmjenarijecima.Popuni(st)
	out.UMrezi = st.Network != nil
	out.Verzija = st.Program
	out.Upozorenja = append(out.Upozorenja, st.Alerts...)
	// ograda povijesti uz računala sa starijim programom, i ono što se
	// predugo traži (rupe u nizu, internal/peers/rupe.go)
	out.Upozorenja = append(out.Upozorenja, upozorenjeOgrade(repository.MjeseciPovijestiOcitanja(), st.Peers)...)
	out.Upozorenja = append(out.Upozorenja, razmjenarijecima.Ploca(p.NedostajeDulje(ctx))...)
	// računala koja zovu ovo, a ovdje nisu članovi, i promjene s krivim
	// potpisom autora (zapis odbijenog, G7)
	kvarovi, err := p.KvaroviRazmjene(ctx)
	if err != nil {
		log.Printf("razmjena: zapis odbijenih razmjena se ne da pročitati: %v", err)
		out.Upozorenja = append(out.Upozorenja, razmjenarijecima.OdbijenoSeNeCita())
	}
	out.Upozorenja = append(out.Upozorenja, razmjenarijecima.Ploca(kvarovi)...)
	// zapisi koje je poslao noviji program, ovdje i na drugim računalima:
	// čuvaju se i prosljeđuju, a primijene nakon nadogradnje
	out.Upozorenja = append(out.Upozorenja, upozorenjaNadogradnje(ctx, rec, st.Peers, time.Now())...)
	// drugi čvor zna za verzije koje ovaj prati, a još nema (bez onih koje
	// je ovaj od njega odbio)
	josPrima := p.PrimaJos(ctx)
	preko := prekoPosluzitelja(st.Peers)
	for _, ps := range st.Peers {
		out.Cvorovi = append(out.Cvorovi, cvorRazmjene(ps, josPrima(ps), preko))
	}
	a := ra.stanje(ctx)
	out.Arhiva = web.ArhivaRazmjene{UKazalu: a.UKazalu, Vlastitih: a.Vlastitih, Ugradjeno: a.Ugradjeno, Ceka: a.Ceka,
		CekaBajtova: a.CekaBajtova, Stiglo: a.Stiglo, NePrati: a.NePrati, Odbijeno: a.Odbijeno, Trenutno: a.Trenutno}
	out.Arhiva.Zapele, out.Arhiva.ZapeleJos = najviseZapelih(ra.zapeleRijecima(ctx, a.Zapele, naziviCvorova(st.Peers)))
	if sp != nil {
		if s, err := sp.Stanje(ctx); err == nil {
			out.SadrzajCeka, out.SadrzajBajtova = s.Zeljenih, s.ZeljenihBajtova
		}
	}
	out.Prognoza.Izdaje = ulogecvora.Izdaje(p)
	if o, ok := prognoza.OpisZadnjegIzdanja(pb); ok {
		out.Prognoza.Ima, out.Prognoza.Izdano, out.Prognoza.Nastalo, out.Prognoza.Primljeno = true, o.Izdano, o.Nastalo, o.Primljeno
		out.Prognoza.Izdavac = o.Cvor
	}
	return out
}
