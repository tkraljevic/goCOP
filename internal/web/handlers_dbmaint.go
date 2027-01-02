package web

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjenarijecima"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
)

// Održavanje baze: koliko je velika i od čega, sažimanje knjige verzija,
// VACUUM, te izvoz i uvoz kanala u datoteku. Sve radi samo administrator,
// jer sažimanje i uvoz mijenjaju knjigu ovog čvora.

// Baza i putanja stižu poslužitelju tek nakon što su rute složene, pa ih
// rukovatelj čita kroz zatvarače, ne pri stvaranju
type DBMaintHandler struct {
	db     func() *sql.DB
	knjiga func() time.Time // vrijeme po kojem program piše u knjigu; nil je ledger.Sada
	rec    *ledger.Recorder
	peers  *peers.Service
	dbPath func() string
	tmpl   *template.Template
	// tmplPregled je stranica pregleda paketa prije ugradnje
	tmplPregled *template.Template
	opcije      func(ctx context.Context) (models.Opcije, error) // nil = sve isključeno
	// izmijeniOpcije sprema dio „Pohrana”: rok čuvanja fotografija s terena
	// stoji u općim opcijama, pa se mijenjaju samo njegova polja
	izmijeniOpcije func(ctx context.Context, p *models.UserPermissions, izmjena func(*models.Opcije)) error
	// gocop.toml: gdje je, kopije i putanje
	postavkeCvora izvorPostavki
	// arhivaPut je datoteka arhive vodostaja (kartica Što zauzima prostor);
	// nil ili prazno kad je nema
	arhivaPut func() string
}

// SetArhivaPut daje rukovatelju putanju arhive vodostaja
func (h *DBMaintHandler) SetArhivaPut(f func() string) { h.arhivaPut = f }

// arhiva je putanja arhive vodostaja; prazno kad nije spojena
func (h *DBMaintHandler) arhiva() string {
	if h.arhivaPut == nil {
		return ""
	}
	return h.arhivaPut()
}

// DatotekaProstora je jedan redak kartice „Što zauzima prostor”: datoteka
// ovog računala s WAL-om, veličina i gdje se njome upravlja (Odluke
// (18. 11. 2026.), Administracija, novo ponašanje 9)
type DatotekaProstora struct {
	Naziv, Put        string
	Bajtova           int64
	Postotak          int // širina trake prema najvećoj datoteci, 1–100
	Poveznica, Natpis string
	mapa              string // mapa čije se datoteke broje uz datoteku (sadržaj)
}

// prostorDatoteka su datoteke koje čvor puni, od najveće: baza i datoteke
// uz nju (sadržaj, prognoze, oborine) i arhiva vodostaja. Datoteke koje ne
// postoje se ne nabrajaju.
func prostorDatoteka(dbPath, arhivaPut string) []DatotekaProstora {
	dir := filepath.Dir(dbPath)
	if arhivaPut == "" {
		arhivaPut = filepath.Join(dir, "vodostaji.db")
	}
	var out []DatotekaProstora
	var najvise int64
	for _, d := range []DatotekaProstora{
		{Naziv: "Arhiva vodostaja", Put: arhivaPut, Poveznica: "/administracija/uvoz-niza", Natpis: "Unos u arhivu"},
		{Naziv: "Prognoze", Put: filepath.Join(dir, "prognoze.db")},
		{Naziv: "Baza", Put: dbPath, Poveznica: "#baz-knjiga", Natpis: "Povijest izmjena"},
		{Naziv: "Sadržaj, PDF-ovi i slike", Put: filepath.Join(dir, "sadrzaj.db"), Poveznica: "#pohrana", Natpis: "Pohrana",
			mapa: sadrzaj.MapaUz(filepath.Join(dir, "sadrzaj.db"))},
		{Naziv: "Oborine", Put: filepath.Join(dir, "oborine.db")},
	} {
		fi, err := os.Stat(d.Put)
		if err != nil {
			continue
		}
		d.Bajtova = fi.Size()
		if wal, err := os.Stat(d.Put + "-wal"); err == nil {
			d.Bajtova += wal.Size()
		}
		if d.mapa != "" {
			d.Bajtova += velicinaMape(d.mapa)
		}
		najvise = max(najvise, d.Bajtova)
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Bajtova > out[j].Bajtova })
	for i := range out {
		out[i].Postotak = 1
		if najvise > 0 {
			out[i].Postotak = max(1, int(out[i].Bajtova*100/najvise))
		}
	}
	return out
}

// SetOpcije daje rukovatelju uvid u opće prekidače, s greškom čitanja
func (h *DBMaintHandler) SetOpcije(f func(ctx context.Context) (models.Opcije, error)) { h.opcije = f }

// SetIzmjenaOpcija daje rukovatelju spremanje roka čuvanja fotografija
func (h *DBMaintHandler) SetIzmjenaOpcija(f func(ctx context.Context, p *models.UserPermissions, izmjena func(*models.Opcije)) error) {
	h.izmijeniOpcije = f
}

const (
	minCuvanjeSlikaDana = 7
	maxCuvanjeSlikaDana = 3650
)

// rokCuvanjaIzObrasca provjerava upisani rok čuvanja fotografija u danima:
// polje ne smije biti prazno, mora biti cijeli broj i u rasponu 7–3650 dana.
func rokCuvanjaIzObrasca(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("upiši rok čuvanja fotografija u danima (od %d do %d)", minCuvanjeSlikaDana, maxCuvanjeSlikaDana)
	}
	dana, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("rok čuvanja „%s” nije cijeli broj dana", s)
	}
	if dana < minCuvanjeSlikaDana || dana > maxCuvanjeSlikaDana {
		return 0, fmt.Errorf("rok čuvanja mora biti od %d do %d dana", minCuvanjeSlikaDana, maxCuvanjeSlikaDana)
	}
	return dana, nil
}

// natragNaPohranu slaže povratak na stranicu baze uz upisane vrijednosti
// obrasca Pohrane, kako se unos ne bi izgubio kad spremanje bude odbijeno.
func natragNaPohranu(r *http.Request) string {
	q := url.Values{}
	q.Set("cuvanje_slika_dana", strings.TrimSpace(r.FormValue("cuvanje_slika_dana")))
	if r.FormValue("slike_odmah") == "1" {
		q.Set("slike_odmah", "1")
	} else {
		q.Set("slike_odmah", "0")
	}
	return "/administracija/baza?" + q.Encode()
}

// HandlePohrana sprema rok čuvanja fotografija s terena i brisanje odmah po
// objavi. Postavka je ista kao prije na stranici Opcije (isti ključ i
// JSON), pa je stariji čvorovi čitaju jednako; ostale opcije ostaju kakve
// jesu (Odluke (30. 10. 2026.)).
func (h *DBMaintHandler) HandlePohrana(w http.ResponseWriter, r *http.Request) {
	// bez sidra #pohrana: poruka o uspjehu ili grešci stoji na vrhu stranice
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if h.izmijeniOpcije == nil {
		redirectWith(w, r, "/administracija/baza", "error", "Rok čuvanja fotografija ne može se spremiti na ovom računalu.")
		return
	}
	dana, err := rokCuvanjaIzObrasca(r.FormValue("cuvanje_slika_dana"))
	if err != nil {
		redirectWith(w, r, natragNaPohranu(r), "error", "Rok čuvanja fotografija nije spremljen: "+err.Error()+".")
		return
	}
	slikeOdmah := r.FormValue("slike_odmah") == "1"
	err = h.izmijeniOpcije(r.Context(), perms, func(o *models.Opcije) {
		o.CuvanjeSlikaDana = dana
		o.SlikeOdmah = slikeOdmah
	})
	if err != nil {
		redirectWith(w, r, natragNaPohranu(r), "error", porukaPohrane(err))
		return
	}
	redirectWith(w, r, "/administracija/baza", "success", "Rok čuvanja fotografija je spremljen i vrijedi na svim računalima.")
}

// porukaPohrane je poruka kad rok čuvanja fotografija nije spremljen
func porukaPohrane(err error) string {
	const poruka = "Rok čuvanja fotografija nije spremljen"
	if greskaIzBaze(err) {
		return uDnevnik(poruka, err) + " Pokušaj ponovno."
	}
	return poruka + ": " + err.Error() + "."
}

func (h *DBMaintHandler) brisanjePovijesti(ctx context.Context) bool {
	o, _ := h.citajOpcije(ctx) // nepročitano je isključeno: povijest se tada ne briše
	return o.BrisanjePovijestiVerzija
}

// citajOpcije su opći prekidači; bez izvora sve je isključeno
func (h *DBMaintHandler) citajOpcije(ctx context.Context) (models.Opcije, error) {
	if h.opcije == nil {
		return models.Opcije{}, nil
	}
	return h.opcije(ctx)
}

// HandlePurgeTombstones briše spomenike obrisanih zapisa, uz uključen prekidač
func (h *DBMaintHandler) HandlePurgeTombstones(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if !h.brisanjePovijesti(r.Context()) {
		redirectWith(w, r, "/administracija/baza", "error", "Brisanje povijesti verzija je isključeno (Administracija › Opcije)")
		return
	}
	n, err := h.rec.PurgeArchived(r.Context())
	if err != nil {
		redirectWith(w, r, "/administracija/baza", "error", uDnevnik("Spomenici obrisanih zapisa nisu obrisani", err)+" Pokušaj ponovno.")
		return
	}
	log.Printf("Knjiga verzija: %s je s adrese %s obrisao %d %s", opisOsobe(prijavljeni(r)), klijentIz(r), n, models.UzBrojHR(int(n), "spomenik obrisanog zapisa", "spomenika obrisanih zapisa", "spomenika obrisanih zapisa"))
	redirectWith(w, r, "/administracija/baza", "success", fmt.Sprintf("Obrisano: %d %s.", n, models.UzBrojHR(int(n), "spomenik obrisanog zapisa", "spomenika obrisanih zapisa", "spomenika obrisanih zapisa")))
}

func NewDBMaintHandler(db func() *sql.DB, rec *ledger.Recorder, peersSvc *peers.Service, dbPath func() string, tmpl *template.Template) *DBMaintHandler {
	return &DBMaintHandler{db: db, rec: rec, peers: peersSvc, dbPath: dbPath, tmpl: tmpl}
}

type DBMaintPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions

	DBPath                string
	Prostor               []DatotekaProstora
	SizeBytes             int64
	WALBytes              int64
	Stats                 ledger.Stats
	Channels              []peers.ChannelStat
	Compactable           int // verzija koje bi sažimanje maknulo uz zadani rok
	KeepDays              int
	Spomenika             int                          // arhiviranih verzija (spomenika)
	Neispravnih           int                          // verzija u knjizi koje razmjena ne bi primila
	PonovnoPokreni        bool                         // sat je vraćen unatrag, pa se ne briše dok se program ponovno ne pokrene
	SatRacunala           string                       // što sad pokazuje sat ovog računala, uz Neispravnih
	ProvjeraSata          *ProvjeraSata                // nakon odbijenog brisanja neispravnih: što provjeriti prije potvrde
	Ispravci              PopisIspravaka               // ispravci koji se ne vide jer sat na jednom od računala nije bio točan
	Vraceni               []repository.VracenaIzmjena  // računi kojima je nadogradnja vratila izmjenu; samo globalnom administratoru
	Opozvane              []repository.OpozvanaDuznost // opozvane dužnosti koje je nadogradnja ugasila; samo globalnom administratoru
	BrisanjePovijesti     bool                         // prekidač uključen
	Opcije                models.Opcije                // dio „Pohrana”: rok čuvanja fotografija s terena
	RokNeprocitan         bool                         // opcije se nisu dale pročitati, pa Pohrana pokazuje zadani rok
	UpisaniRok            string                       // vraćeni unos roka kad je spremanje odbijeno
	ImaUpisaniRok         bool
	Readings              int
	Journals              int
	Sessions              int
	Popravljeno           []repository.PopravljenZapis // zapisi s nečitljivim vremenom koje administrator još nije pregledao
	VelicinaNeprocitana   bool                         // datoteka baze nije se dala pročitati (os.Stat)
	StatsNeprocitani      bool                         // stanje knjige verzija nije pročitano
	KanaliNeprocitani     bool                         // popis kanala nije pročitan
	SazimanjeNeprocitano  bool                         // broj verzija za sažimanje nije pročitan
	SpomeniciNeprocitani  bool                         // broj spomenika nije pročitan
	NeispravniNeprocitani bool                         // provjera neispravnih zapisa nije pročitana
	BrojkeNeprocitane     bool                         // broj očitanja, dnevnika ili sesija nije pročitan
	Import                *peers.ImportReport
	Postavke              *PostavkeStranice // postavke ovog čvora iz gocop.toml; nil za ne-administratora

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

// DefaultKeepDays je koliko dana povijesti izmjena sažimanje zadano ostavlja
const DefaultKeepDays = 90

func (h *DBMaintHandler) pageData(r *http.Request) DBMaintPageData {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	o, err := h.citajOpcije(ctx)
	if err != nil {
		log.Printf("Održavanje baze: rok čuvanja fotografija nije pročitan: %v", err)
	}
	q := r.URL.Query()
	if q.Has("slike_odmah") {
		o.SlikeOdmah = q.Get("slike_odmah") == "1"
	}
	return DBMaintPageData{
		CurrentUser: currUser, Permissions: perms, KeepDays: DefaultKeepDays, Opcije: o, RokNeprocitan: err != nil,
		UpisaniRok: q.Get("cuvanje_slika_dana"), ImaUpisaniRok: q.Has("cuvanje_slika_dana"),
		SuccessMessage: q.Get("success"), ErrorMessage: q.Get("error"),
		ActiveNav: "admin", ViewAsBanner: viewBanner(r),
	}
}

// vraceniRacuni je popis računa kojima je nadogradnja vratila izmjenu, samo
// za globalnog administratora; bez popisa se dio stranice ne pokaže
func vraceniRacuni(ctx context.Context, db *sql.DB, perms *models.UserPermissions) []repository.VracenaIzmjena {
	if perms == nil || !perms.IsGlobalAdmin {
		return nil
	}
	popis, err := repository.VraceneIzmjene(ctx, db)
	if err != nil {
		log.Printf("Održavanje baze: popis računa s vraćenim izmjenama nije pročitan: %v", err)
	}
	return popis
}

// opozvaneDuznosti je popis opozvanih dužnosti koje je nadogradnja ugasila, samo za
// globalnog administratora; bez popisa se dio stranice ne pokaže
func opozvaneDuznosti(ctx context.Context, db *sql.DB, perms *models.UserPermissions) []repository.OpozvanaDuznost {
	if perms == nil || !perms.IsGlobalAdmin {
		return nil
	}
	popis, err := repository.OpozvaneDuznosti(ctx, db)
	if err != nil {
		log.Printf("Održavanje baze: popis opozvanih dužnosti nije pročitan: %v", err)
	}
	return popis
}

// ShowMaintenance prikazuje stanje baze i radnje
func (h *DBMaintHandler) ShowMaintenance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := h.pageData(r)
	data.BrisanjePovijesti = h.brisanjePovijesti(ctx)
	if days, ok := rokSazimanjaIzUpita(r, data.BrisanjePovijesti); ok {
		data.KeepDays = days
	}
	data.DBPath = h.dbPath()
	data.Postavke = h.postavkeCvora.za(r, "/administracija/baza")
	data.Prostor = prostorDatoteka(data.DBPath, h.arhiva())

	sada := time.Now()
	data.SatRacunala = satRacunala(sada)
	data.PonovnoPokreni = h.trebaPonovnoPokrenuti(sada)
	var nedostaje []string
	nedostaje = append(nedostaje, ucitajVelicinuBaze(&data)...)
	nedostaje = append(nedostaje, h.ucitajKnjiguBaze(ctx, sada, &data)...)
	nedostaje = append(nedostaje, h.ucitajKanaleIBrojkeBaze(ctx, &data)...)
	sve := data.StatsNeprocitani && data.KanaliNeprocitani && data.BrojkeNeprocitane
	data.ErrorMessage = spojiPorukuGreske(data.ErrorMessage, porukaNeprocitanih(nedostaje, sve))
	if db := h.db(); db != nil {
		h.dodajIspravke(ctx, db, sada, &data)
		h.dodajProvjeruSata(r, sada, &data)
		h.dodajPopravljeno(ctx, db, &data)
		data.Vraceni = vraceniRacuni(ctx, db, data.Permissions)
		data.Opozvane = opozvaneDuznosti(ctx, db, data.Permissions)
	}

	if err := h.tmpl.ExecuteTemplate(w, "baza.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// dodajIspravke stavi na stranicu popis ispravaka koji se ne vide; vidi ga
// samo globalni administrator
func (h *DBMaintHandler) dodajIspravke(ctx context.Context, db *sql.DB, sada time.Time, data *DBMaintPageData) {
	if data.Permissions == nil || !data.Permissions.IsGlobalAdmin {
		return
	}
	var err error
	if data.Ispravci, err = slozeniPopis(ctx, db, h.rec, sada); err != nil {
		log.Printf("Ispravci koji se ne vide: %v", zaZapisnik(err))
		data.ErrorMessage = spojiPorukuGreske(data.ErrorMessage, "Popis ispravaka koji se ne vide sada se ne može prikazati: "+popisSeNeCita)
	}
}

// dodajPopravljeno daje stranici popis zapisa s nečitljivim vremenom; samo
// globalnom administratoru, jer nosi imena i ručno upisane vrijednosti
func (h *DBMaintHandler) dodajPopravljeno(ctx context.Context, baza *sql.DB, data *DBMaintPageData) {
	if data.Permissions == nil || !data.Permissions.IsGlobalAdmin {
		return
	}
	var err error
	if data.Popravljeno, err = repository.PopravljenaVremena(ctx, baza); err != nil {
		log.Printf("Popis zapisa s neispravnim vremenom: %v", zaZapisnik(err))
		data.ErrorMessage = spojiPorukuGreske(data.ErrorMessage, "Popis zapisa s neispravnim vremenom nije pročitan: "+popisSeNeCita)
	}
}

// HandlePopravljenoPregledano bilježi da je globalni administrator pregledao
// popis zapisa s nečitljivim vremenom
func (h *DBMaintHandler) HandlePopravljenoPregledano(w http.ResponseWriter, r *http.Request) {
	if err := repository.PotvrdiPopravljenaVremena(r.Context(), h.db()); err != nil {
		redirectWith(w, r, "/administracija/baza", "error", uDnevnik("Potvrda nije spremljena", err)+" Pokušaj ponovno.")
		return
	}
	redirectWith(w, r, "/administracija/baza", "success", "Popis zapisa s neispravnim vremenom je pregledan.")
}

func rokSazimanjaIzUpita(r *http.Request, brisanje bool) (int, bool) {
	s := r.URL.Query().Get("days")
	days, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	if days > 0 || (days == 0 && s == "0" && brisanje) {
		return days, true
	}
	return 0, false
}

func ucitajVelicinuBaze(data *DBMaintPageData) []string {
	var nedostaje []string
	if data.DBPath != "" {
		if fi, err := os.Stat(data.DBPath); err == nil {
			data.SizeBytes = fi.Size()
		} else if !os.IsNotExist(err) {
			log.Printf("Održavanje baze: veličina datoteke baze: %v", err)
			data.VelicinaNeprocitana = true
			nedostaje = append(nedostaje, "veličina datoteke baze")
		}
		if fi, err := os.Stat(data.DBPath + "-wal"); err == nil {
			data.WALBytes = fi.Size()
		} else if !os.IsNotExist(err) {
			log.Printf("Održavanje baze: veličina WAL datoteke: %v", err)
		}
	}
	return nedostaje
}

func (h *DBMaintHandler) ucitajKnjiguBaze(ctx context.Context, sada time.Time, data *DBMaintPageData) []string {
	var nedostaje []string
	if st, err := h.rec.Stats(ctx); err == nil {
		data.Stats = st
	} else {
		log.Printf("Održavanje baze: stanje povijesti izmjena: %v", err)
		data.StatsNeprocitani = true
		nedostaje = append(nedostaje, "stanje povijesti izmjena")
	}
	if n, _, err := h.rec.NeispravneUKnjizi(ctx, sada, 0); err == nil {
		data.Neispravnih = n
	} else {
		log.Printf("Održavanje baze: provjera neispravnih zapisa: %v", err)
		data.NeispravniNeprocitani = true
		nedostaje = append(nedostaje, "provjera neispravnih zapisa")
	}
	if db := h.db(); db != nil {
		if n, err := repository.ZaSazimanje(ctx, db, h.rec, sada.AddDate(0, 0, -data.KeepDays)); err == nil {
			data.Compactable = n
		} else {
			log.Printf("Održavanje baze: broj verzija za sažimanje: %v", err)
			data.SazimanjeNeprocitano = true
			nedostaje = append(nedostaje, "broj verzija za sažimanje")
		}
	}
	if data.BrisanjePovijesti {
		if n, err := h.rec.SpomeniciZaBrisanje(ctx); err == nil {
			data.Spomenika = n
		} else {
			log.Printf("Održavanje baze: broj spomenika: %v", err)
			data.SpomeniciNeprocitani = true
			nedostaje = append(nedostaje, "broj spomenika")
		}
	}
	return nedostaje
}

func (h *DBMaintHandler) ucitajKanaleIBrojkeBaze(ctx context.Context, data *DBMaintPageData) []string {
	var nedostaje []string
	if ch, err := h.peers.Channels(ctx); err == nil {
		data.Channels = ch
	} else {
		log.Printf("Održavanje baze: popis kanala: %v", err)
		data.KanaliNeprocitani = true
		nedostaje = append(nedostaje, "kanali na računalu")
	}
	if db := h.db(); db != nil {
		okR := brojRedakaBaze(ctx, db, `SELECT COUNT(*) FROM readings`, "očitanja", &data.Readings)
		okJ := brojRedakaBaze(ctx, db, `SELECT COUNT(*) FROM journals`, "dnevnici", &data.Journals)
		okS := brojRedakaBaze(ctx, db, `SELECT COUNT(*) FROM sessions`, "sesije", &data.Sessions)
		if !okR || !okJ || !okS {
			data.BrojkeNeprocitane = true
			nedostaje = append(nedostaje, "broj zapisa u bazi")
		}
	}
	return nedostaje
}

func brojRedakaBaze(ctx context.Context, db *sql.DB, upit, naziv string, dst *int) bool {
	if err := db.QueryRowContext(ctx, upit).Scan(dst); err != nil {
		log.Printf("Održavanje baze: broj redaka (%s): %v", naziv, err)
		return false
	}
	return true
}

// rokSazimanjaZaUpis provjerava upisani broj dana za „Sažmi povijest”.
// Prazno polje znači zadani rok (DefaultKeepDays). Neispravan upis odbija
// bez sažimanja i kaže koji broj prima.
func rokSazimanjaZaUpis(sirovo string, brisanje bool) (int, error) {
	s := strings.TrimSpace(sirovo)
	if s == "" {
		return DefaultKeepDays, nil
	}
	raspon := "cijeli broj 1 ili više"
	if brisanje {
		raspon = "cijeli broj 0 ili više"
	}
	days, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("rok sažimanja „%s” nije ispravan: upiši %s (ili ostavi prazno za %d dana)", s, raspon, DefaultKeepDays)
	}
	if days == 0 && !brisanje {
		return 0, fmt.Errorf("rok sažimanja mora biti cijeli broj 1 ili više (za rok 0 prvo uključi Brisanje povijesti verzija u Opcijama)")
	}
	if days < 0 {
		return 0, fmt.Errorf("rok sažimanja mora biti %s (ili ostavi prazno za %d dana)", raspon, DefaultKeepDays)
	}
	return days, nil
}

// HandleCompact sažima knjigu: ostaju zadnje verzije i spomenici
func (h *DBMaintHandler) HandleCompact(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/administracija/baza", "error", "Neispravan zahtjev")
		return
	}
	days, err := rokSazimanjaZaUpis(r.FormValue("days"), h.brisanjePovijesti(r.Context()))
	if err != nil {
		redirectWith(w, r, "/administracija/baza", "error", "Povijest izmjena nije sažeta: "+err.Error()+".")
		return
	}
	// dnevni list vodočuvara složen iz povijesti prvo se upisuje kakav
	// vrijedi, da sažimanje ne vrati nacrt preko predanog lista
	n, err := repository.SazmiKnjigu(r.Context(), h.db(), h.rec, time.Now().AddDate(0, 0, -days))
	if err != nil {
		redirectWith(w, r, "/administracija/baza", "error", uDnevnik("Povijest izmjena nije sažeta", err)+" Pokušaj ponovno.")
		return
	}
	log.Printf("Knjiga verzija: %s je s adrese %s sažeo knjigu uz rok od %d dana i obrisao %d %s", opisOsobe(prijavljeni(r)), klijentIz(r), days, n, models.UzBrojHR(int(n), "stariju verziju", "starije verzije", "starijih verzija"))
	redirectWith(w, r, "/administracija/baza", "success", fmt.Sprintf("Povijest izmjena je sažeta. Obrisano: %d %s; zadnje verzije i spomenici ostaju.", n, models.UzBrojHR(int(n), "starija verzija", "starije verzije", "starijih verzija")))
}

// uskladiIstekle na računalu s ključem mreže usklađuje račune kojima je
// privremena uprava istekla ili im primljene izmjene čekaju usporedbu s odlukama.
// Ide prije svake obnove iz knjige: obnova bi promjenu koja na njima čeka provela
// bez ičije odluke. Što s greškom, kaže bezNeuskladjenih. h.peers se gleda posebno,
// jer nil u sučelju nije nil.
func (h *DBMaintHandler) uskladiIstekle(ctx context.Context) error {
	if h.peers == nil {
		return nil
	}
	if err := repository.UskladiIstekleUprave(ctx, h.db(), h.rec, h.peers); err != nil {
		return fmt.Errorf("računi nisu usklađeni s odlukama: %w", err)
	}
	return nil
}

// bezNeuskladjenih: račune koji se nisu dali uskladiti obnova uz vraćeni kontekst
// preskače, a imena im idu u poruku i razlog u dnevnik. Drugu grešku usklađivanja
// vraća; zapela je sama baza, pa obnove nema.
func bezNeuskladjenih(ctx context.Context, err error) (uz context.Context, preskoceni []string, greska error) {
	var n *repository.NeuskladjeniRacuni
	if !errors.As(err, &n) {
		return ctx, nil, err
	}
	log.Printf("Obnova iz povijesti izmjena: %v", err)
	return repository.BezNeuskladjenih(ctx, err), n.Imena(), nil
}

// obnoviIzKnjige obnavlja površinu iz zadnjih verzija u knjizi, nakon
// uskladiIstekle. Vraća koliko je zapisa obnovljeno i koji su računi preskočeni.
func (h *DBMaintHandler) obnoviIzKnjige(ctx context.Context) (int, []string, error) {
	ctx, preskoceni, err := bezNeuskladjenih(ctx, h.uskladiIstekle(ctx))
	if err != nil {
		return 0, nil, err
	}
	n, err := repository.ReplaySurface(ctx, h.db(), h.rec)
	return n, preskoceni, err
}

// obnoviNakonBrisanja obnavlja zapise obrisanih neispravnih verzija, nakon
// uskladiIstekle, i vraća koji su računi preskočeni. Kad zapne sama baza, ti zapisi
// čekaju sljedeću primjenu.
func (h *DBMaintHandler) obnoviNakonBrisanja(ctx context.Context, obrisane []ledger.Version) (repository.ObnovaNakonBrisanja, []string, error) {
	ctx, preskoceni, err := bezNeuskladjenih(ctx, h.uskladiIstekle(ctx))
	if err != nil {
		repository.OdgodiObnovu(obrisane)
		return repository.ObnovaNakonBrisanja{}, nil, err
	}
	obnova, err := repository.ObnoviNakonBrisanja(ctx, h.db(), h.rec, obrisane)
	return obnova, preskoceni, err
}

// HandleReplay obnavlja površinu iz zadnjih verzija u knjizi (obnoviIzKnjige)
func (h *DBMaintHandler) HandleReplay(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	n, preskoceni, err := h.obnoviIzKnjige(r.Context())
	vrsta, poruka := porukaObnoveZapisa(n, err)
	vrsta, poruka = uzPreskocene(vrsta, poruka, preskoceni)
	redirectWith(w, r, "/administracija/baza", vrsta, poruka)
}

// porukaObnoveZapisa bira vrstu i poruku ishoda obnove zapisa iz povijesti
// izmjena: sve obnovljeno, dio obnovljen ili ništa nije obnovljeno. Razlog ide u
// dnevnik programa.
func porukaObnoveZapisa(n int, err error) (vrsta, poruka string) {
	switch {
	case err == nil:
		return "success", fmt.Sprintf("Zapisi su obnovljeni iz povijesti izmjena: %d %s.",
			n, models.UzBrojHR(n, "zapis", "zapisa", "zapisa"))
	case n == 0:
		return "error", uDnevnik("Nijedan zapis nije obnovljen iz povijesti izmjena", err)
	default:
		return "error", uDnevnik(fmt.Sprintf("Obnovljeno iz povijesti izmjena: %d %s, a neki su zapisi preskočeni",
			n, models.UzBrojHR(n, "zapis", "zapisa", "zapisa")), err)
	}
}

// uDnevnik je poruka o radnji koja nije uspjela. Sama greška, često na engleskom i iz
// baze, ide u dnevnik programa.
func uDnevnik(poruka string, err error) string {
	log.Printf("Održavanje baze: %s: %v", poruka, err)
	return poruka + ". Razlog je u dnevniku programa."
}

// razlogIliDnevnik je razlog koji je program sam napisao, a za grešku baze uDnevnik
func razlogIliDnevnik(poruka string, err error) string {
	if greskaIzBaze(err) {
		return uDnevnik(poruka, err)
	}
	return razmjenarijecima.Greska(err)
}

// uzPreskocene poruci o obnovi dodaje koji su računi preskočeni i što s njima treba
func uzPreskocene(vrsta, poruka string, racuni []string) (string, string) {
	switch len(racuni) {
	case 0:
		return vrsta, poruka
	case 1:
		return "error", poruka + " Račun " + racuni[0] + " nije se dao uskladiti, pa nije obnovljen. Odluči o promjeni na stranici Stanje razmjene, " +
			"a ako ni to ne prođe, razlog je u dnevniku programa."
	default:
		return "error", poruka + " Računi " + strings.Join(racuni, ", ") + " nisu se dali uskladiti, pa nisu obnovljeni. Odluči o promjenama na stranici Stanje razmjene, " +
			"a ako ni to ne prođe, razlog je u dnevniku programa."
	}
}

// satRacunala je vrijeme koje pokazuje sat ovog računala, za čovjeka koji ga
// uspoređuje s točnim
func satRacunala(sada time.Time) string {
	return sada.In(models.Zagreb).Format("2. 1. 2006. u 15:04")
}

// HandleOcistiKnjigu briše iz knjige verzije koje razmjena ne bi
// primila i zatim te zapise vrati na ono što je u knjizi ostalo
// (repository.ObnoviNakonBrisanja). Smije samo globalni administrator
// s ovog računala ili iz lokalne mreže (ruta je iza samoNaCvoru), a dnevnik
// programa zapiše tko je to napravio i odakle. Kad sat ovog računala možda
// kasni, prvi klik ne briše ništa, nego pokaže što provjeriti (ProvjeraSata);
// briše tek zasebna potvrda da je sat točan. Dok program nakon vraćanja sata
// nije ponovno pokrenut, ne briše ni uz potvrdu.
func (h *DBMaintHandler) HandleOcistiKnjigu(w http.ResponseWriter, r *http.Request) {
	sada, satJeTocan := time.Now(), r.FormValue("sat") == "tocan"
	if h.trebaPonovnoPokrenuti(sada) {
		redirectWith(w, r, "/administracija/baza", "error", "Ništa nije obrisano. Sat ovog računala vraćen je unatrag, a program još piše po vremenu prije toga. Provjeri je li sat točan, ponovno pokreni program, pa pokušaj ponovno.")
		return
	}
	obrisane, err := h.rec.ObrisiNeispravne(r.Context(), sada, satJeTocan)
	if errors.Is(err, ledger.ErrSatKasni) {
		redirectWith(w, r, stranicaProvjereSata, "error", "Ništa nije obrisano. Sat ovog računala možda kasni ili je prije išao naprijed. Što treba provjeriti, piše niže, u dijelu Povijest izmjena.")
		return
	}
	if err != nil {
		redirectWith(w, r, "/administracija/baza", "error", uDnevnik("Povijest izmjena nije očišćena", err)+" Pokušaj ponovno.")
		return
	}
	log.Printf("Knjiga verzija: %s je s adrese %s obrisao %d neispravnih verzija (potvrda da je sat točan: %v)", opisOsobe(prijavljeni(r)), klijentIz(r), len(obrisane), satJeTocan)
	// brisanje je gotovo, pa obnova ide do kraja i kad preglednik prekine vezu
	ctx := context.WithoutCancel(r.Context())
	if err := h.peers.PrebrojiNeispravne(ctx); err != nil {
		log.Printf("Knjiga verzija: broj zapisa koji se ne šalju drugima nije osvježen: %v", err)
	}
	obnova, preskoceni, err := h.obnoviNakonBrisanja(ctx, obrisane)
	vrsta, poruka := porukaNakonBrisanja(len(obrisane), obnova, err)
	vrsta, poruka = uzPreskocene(vrsta, poruka, preskoceni)
	redirectWith(w, r, "/administracija/baza", vrsta, poruka)
}

// HandleVacuum vraća prostor obrisanih redaka operacijskom sustavu
func (h *DBMaintHandler) HandleVacuum(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	before := int64(0)
	if fi, err := os.Stat(h.dbPath()); err == nil {
		before = fi.Size()
	}
	db := h.db()
	if db == nil {
		redirectWith(w, r, "/administracija/baza", "error", "Baza nije dostupna")
		return
	}
	if _, err := db.ExecContext(r.Context(), `VACUUM`); err != nil {
		redirectWith(w, r, "/administracija/baza", "error", uDnevnik("Baza nije sažeta na disku", err)+" Pokušaj ponovno.")
		return
	}
	after := int64(0)
	if fi, err := os.Stat(h.dbPath()); err == nil {
		after = fi.Size()
	}
	redirectWith(w, r, "/administracija/baza", "success", fmt.Sprintf("Baza je sažeta na disku: %s → %s.", humanBytes(before), humanBytes(after)))
}

// HandleExport šalje kanale kao potpisano .cop izdanje na preuzimanje; uz
// oblik=db daje staru SQLite arhivu bez potpisa i sadržaja
func (h *DBMaintHandler) HandleExport(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	area, _ := strconv.Atoi(r.URL.Query().Get("area"))
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	if area == 0 && year == 0 {
		redirectWith(w, r, "/administracija/baza", "error", "Za izvoz odaberi bar područje ili godinu")
		return
	}
	channels, err := h.peers.ChannelsFor(r.Context(), kind, area, year)
	if err != nil || len(channels) == 0 {
		redirectWith(w, r, "/administracija/baza", "error", "Nema nijednog kanala za taj odabir na ovom računalu")
		return
	}
	if r.URL.Query().Get("oblik") != "db" {
		obuhvat := peers.CopObuhvat{Vrsta: kind, AreaID: area, Od: year, Do: year}
		var b bytes.Buffer
		m, err := h.peers.IzveziCop(r.Context(), obuhvat, channels, r.URL.Query().Get("sadrzaj") != "0", &b)
		if err != nil {
			redirectWith(w, r, "/administracija/baza", "error", razlogIliDnevnik("Paket nije izdan", err))
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+peers.CopIme(m)+`"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(b.Bytes())
		return
	}
	name := peers.ArchiveFileName(kind, area, year)
	tmp := h.peers.TempArchivePath(name)
	defer os.Remove(tmp)
	if _, err := h.peers.ExportFile(r.Context(), tmp, channels); err != nil {
		redirectWith(w, r, "/administracija/baza", "error", razlogIliDnevnik("Arhiva nije izvezena", err))
		return
	}
	f, err := os.Open(tmp)
	if err != nil {
		redirectWith(w, r, "/administracija/baza", "error", err.Error())
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = io.Copy(w, f)
}

// HandleImport prima arhivu i primjenjuje je kao razmjenu
func (h *DBMaintHandler) HandleImport(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if poruka := h.zabranaNeprovjerenog(r); poruka != "" {
		http.Error(w, poruka, http.StatusForbidden)
		return
	}
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		redirectWith(w, r, "/administracija/baza", "error", "Datoteka nije primljena: "+err.Error())
		return
	}
	file, header, err := r.FormFile("archive")
	if err != nil {
		redirectWith(w, r, "/administracija/baza", "error", "Odaberi datoteku arhive")
		return
	}
	defer file.Close()
	ocistiStarePakete()
	tmp := h.peers.TempArchivePath(header.Filename)
	out, err := os.Create(tmp)
	if err != nil {
		redirectWith(w, r, "/administracija/baza", "error", err.Error())
		return
	}
	if _, err := spremiUcitano(out, file); err != nil {
		_ = os.Remove(tmp) // privremena datoteka; ako ostane, ocistiStarePakete je pobriše
		redirectWith(w, r, "/administracija/baza", "error", err.Error())
		return
	}
	if jeCop(tmp) && h.tmplPregled != nil {
		h.pregledajCop(w, r, tmp, header.Filename) // paket čeka ugradnju
		return
	}
	defer os.Remove(tmp) //nolint:errcheck // privremena datoteka; ako ostane, ocistiStarePakete je pobriše
	if jeCop(tmp) {
		h.uveziCop(w, r, tmp)
		return
	}
	h.uveziStaruArhivu(w, r, tmp)
}

// zabranaNeprovjerenog: dok ovo računalo još nije u mreži, ne zna čiji je
// potpis na paketu, pa paket vrijedi koliko i stara .db arhiva bez potpisa i
// uvozi se samo s ovog računala ili iz lokalne mreže (Odluke (30. 10. 2026.),
// 13). Odbija se prije nego se datoteka primi.
func (h *DBMaintHandler) zabranaNeprovjerenog(r *http.Request) string {
	if h.peers.NetworkInfo() != nil {
		return ""
	}
	return porukaZabrane(r, zaNeprovjereno)
}

// uveziCop ugrađuje potpisani .cop paket
func (h *DBMaintHandler) uveziCop(w http.ResponseWriter, r *http.Request, tmp string) {
	rep, err := h.peers.UveziCop(r.Context(), tmp)
	if err != nil {
		redirectWith(w, r, "/administracija/baza", "error", velikimSlovom(razlogIliDnevnik("Paket nije ugrađen", err)))
		return
	}
	poruka := fmt.Sprintf("Ugrađeno izdanje %d (%s) računala %s: %d %s u paketu, %d %s; sadržaja upisano %d, za dohvat %d.",
		rep.Manifest.Izdanje, rep.Manifest.Obuhvat.Kljuc(), rep.Manifest.Izdao, rep.Verzija, models.UzBrojHR(rep.Verzija, "zapis", "zapisa", "zapisa"),
		rep.Novih, models.UzBrojHR(rep.Novih, "novi", "nova", "novih"), rep.SadrzajaUpisano, rep.SadrzajaZeljeno)
	redirectWith(w, r, "/administracija/baza", "success", poruka)
}

// porukaStaraBezMreze kaže zašto računalo izvan mreže ne uvozi staru .db
// arhivu i što učiniti
const porukaStaraBezMreze = "Stara .db arhiva nije uvezena. Nema potpis, a ovo računalo još nije u mreži, " +
	"pa ne zna od koga je arhiva. Primi ovo računalo u mrežu, pa arhivu uvezi ponovno. " +
	"Vlastiti .cop paket ovo računalo ugrađuje i prije toga."

// uveziStaruArhivu uvozi staru .db arhivu. Ona nema potpis, pa je globalni
// administrator uvozi samo s ovog računala ili iz lokalne mreže, kao postavke
// čvora, i samo kad je računalo u mreži (Odluke (30. 10. 2026.)).
func (h *DBMaintHandler) uveziStaruArhivu(w http.ResponseWriter, r *http.Request, tmp string) {
	if poruka := porukaZabrane(r, zaStaruArhivu); poruka != "" {
		http.Error(w, poruka, http.StatusForbidden)
		return
	}
	if h.peers.NetworkInfo() == nil {
		redirectWith(w, r, "/administracija/baza", "error", porukaStaraBezMreze)
		return
	}
	rep, err := h.peers.ImportFile(r.Context(), tmp)
	if err != nil {
		redirectWith(w, r, "/administracija/baza", "error", razlogIliDnevnik("Arhiva nije uvezena", err))
		return
	}
	var parts []string
	for ch, n := range rep.Channels {
		parts = append(parts, fmt.Sprintf("%s: %d", ch, n))
	}
	redirectWith(w, r, "/administracija/baza", "success",
		fmt.Sprintf("Uvezena arhiva računala %s: %d %s u datoteci, %d %s (%s).", rep.From, rep.Versions, models.UzBrojHR(rep.Versions, "verzija", "verzije", "verzija"),
			rep.Applied, models.UzBrojHR(rep.Applied, "nova", "nove", "novih"), strings.Join(parts, "; ")))
}

// jeCop prepoznaje .cop paket po ZIP zaglavlju; stara arhiva je SQLite
func jeCop(put string) bool {
	f, err := os.Open(put)
	if err != nil {
		return false
	}
	defer f.Close()
	var glava [4]byte
	if _, err := io.ReadFull(f, glava[:]); err != nil {
		return false
	}
	return glava[0] == 'P' && glava[1] == 'K'
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return strings.Replace(fmt.Sprintf("%.2f GB", float64(n)/(1<<30)), ".", ",", 1)
	case n >= 1<<20:
		return strings.Replace(fmt.Sprintf("%.1f MB", float64(n)/(1<<20)), ".", ",", 1)
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// velicinaMape zbraja datoteke u mapi i podmapama; mapa koje nema je 0
func velicinaMape(mapa string) int64 {
	var n int64
	filepath.WalkDir(mapa, func(_ string, e fs.DirEntry, err error) error { //nolint:errcheck // nečitljivo se ne broji, zbroj je ono što se dalo pročitati
		if err == nil && !e.IsDir() {
			if fi, err := e.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil // nečitljiva datoteka ili mapa ne broji se
	})
	return n
}
