package web

import (
	"bytes"
	"context"
	"database/sql"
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
		redirectWith(w, r, natragNaPohranu(r), "error", "Rok čuvanja fotografija nije spremljen: "+err.Error()+".")
		return
	}
	redirectWith(w, r, "/administracija/baza", "success", "Rok čuvanja fotografija je spremljen i vrijedi na svim računalima.")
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
		redirectWith(w, r, "/administracija/baza", "error", err.Error())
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
	Spomenika             int           // arhiviranih verzija (spomenika)
	Neispravnih           int           // verzija u knjizi koje razmjena danas ne bi primila
	BrisanjePovijesti     bool          // prekidač uključen
	Opcije                models.Opcije // dio „Pohrana”: rok čuvanja fotografija s terena
	RokNeprocitan         bool          // opcije se nisu dale pročitati, pa Pohrana pokazuje zadani rok
	UpisaniRok            string        // vraćeni unos roka kad je spremanje odbijeno
	ImaUpisaniRok         bool
	Readings              int
	Journals              int
	Sessions              int
	VelicinaNeprocitana   bool // datoteka baze nije se dala pročitati (os.Stat)
	StatsNeprocitani      bool // stanje knjige verzija nije pročitano
	KanaliNeprocitani     bool // popis kanala nije pročitan
	SazimanjeNeprocitano  bool // broj verzija za sažimanje nije pročitan
	SpomeniciNeprocitani  bool // broj spomenika nije pročitan
	NeispravniNeprocitani bool // provjera neispravnih zapisa nije pročitana
	BrojkeNeprocitane     bool // broj očitanja, dnevnika ili sesija nije pročitan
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

	var nedostaje []string
	nedostaje = append(nedostaje, ucitajVelicinuBaze(&data)...)
	nedostaje = append(nedostaje, h.ucitajKnjiguBaze(ctx, &data)...)
	nedostaje = append(nedostaje, h.ucitajKanaleIBrojkeBaze(ctx, &data)...)
	sve := data.StatsNeprocitani && data.KanaliNeprocitani && data.BrojkeNeprocitane
	data.ErrorMessage = spojiPorukuGreske(data.ErrorMessage, porukaNeprocitanih(nedostaje, sve))

	if err := h.tmpl.ExecuteTemplate(w, "baza.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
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

func (h *DBMaintHandler) ucitajKnjiguBaze(ctx context.Context, data *DBMaintPageData) []string {
	var nedostaje []string
	if st, err := h.rec.Stats(ctx); err == nil {
		data.Stats = st
	} else {
		log.Printf("Održavanje baze: stanje povijesti izmjena: %v", err)
		data.StatsNeprocitani = true
		nedostaje = append(nedostaje, "stanje povijesti izmjena")
	}
	if n, _, err := h.rec.NeispravneUKnjizi(ctx, time.Now(), 0); err == nil {
		data.Neispravnih = n
	} else {
		log.Printf("Održavanje baze: provjera neispravnih zapisa: %v", err)
		data.NeispravniNeprocitani = true
		nedostaje = append(nedostaje, "provjera neispravnih zapisa")
	}
	if n, err := repository.ZaSazimanje(ctx, h.rec, time.Now().AddDate(0, 0, -data.KeepDays)); err == nil {
		data.Compactable = n
	} else {
		log.Printf("Održavanje baze: broj verzija za sažimanje: %v", err)
		data.SazimanjeNeprocitano = true
		nedostaje = append(nedostaje, "broj verzija za sažimanje")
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
		redirectWith(w, r, "/administracija/baza", "error", err.Error())
		return
	}
	log.Printf("Knjiga verzija: %s je s adrese %s sažeo knjigu uz rok od %d dana i obrisao %d %s", opisOsobe(prijavljeni(r)), klijentIz(r), days, n, models.UzBrojHR(int(n), "stariju verziju", "starije verzije", "starijih verzija"))
	redirectWith(w, r, "/administracija/baza", "success", fmt.Sprintf("Povijest izmjena je sažeta. Obrisano: %d %s; zadnje verzije i spomenici ostaju.", n, models.UzBrojHR(int(n), "starija verzija", "starije verzije", "starijih verzija")))
}

// HandleReplay obnavlja površinu iz zadnjih verzija u knjizi
func (h *DBMaintHandler) HandleReplay(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	n, err := repository.ReplaySurface(r.Context(), h.db(), h.rec)
	vrsta, poruka := porukaObnoveZapisa(n, err)
	redirectWith(w, r, "/administracija/baza", vrsta, poruka)
}

// porukaObnoveZapisa bira vrstu i poruku ishoda obnove zapisa iz povijesti
// izmjena: sve obnovljeno, dio obnovljen ili ništa nije obnovljeno.
func porukaObnoveZapisa(n int, err error) (vrsta, poruka string) {
	switch {
	case err == nil:
		return "success", fmt.Sprintf("Zapisi su obnovljeni iz povijesti izmjena: %d %s.",
			n, models.UzBrojHR(n, "zapis", "zapisa", "zapisa"))
	case n == 0:
		return "error", fmt.Sprintf("Nijedan zapis nije obnovljen iz povijesti izmjena: %v", err)
	default:
		return "error", fmt.Sprintf("Obnovljeno iz povijesti izmjena: %d %s; neki su zapisi preskočeni: %v",
			n, models.UzBrojHR(n, "zapis", "zapisa", "zapisa"), err)
	}
}

// HandleOcistiKnjigu briše iz knjige verzije koje razmjena danas ne bi
// primila i zatim obnovi zapise iz knjige. Smije samo globalni administrator
// s ovog računala ili iz lokalne mreže (ruta je iza samoNaCvoru), a dnevnik
// programa zapiše tko je to napravio i odakle.
func (h *DBMaintHandler) HandleOcistiKnjigu(w http.ResponseWriter, r *http.Request) {
	n, err := h.rec.ObrisiNeispravne(r.Context(), time.Now())
	if err != nil {
		redirectWith(w, r, "/administracija/baza", "error", "Povijest izmjena nije očišćena: "+err.Error())
		return
	}
	log.Printf("Knjiga verzija: %s je s adrese %s obrisao %d neispravnih verzija", opisOsobe(prijavljeni(r)), klijentIz(r), n)
	obrisano := obrisaneNeispravneVerzije(n)
	vrsta, poruka := "success", "Iz povijesti izmjena "+obrisano+", a zapisi su obnovljeni."
	if _, err := repository.ReplaySurface(r.Context(), h.db(), h.rec); err != nil {
		vrsta, poruka = "error", fmt.Sprintf("%s, ali zapisi se nisu obnovili iz povijesti izmjena: %v. Pokreni Obnovi zapise iz povijesti.", velikimSlovom(obrisano), err)
	}
	redirectWith(w, r, "/administracija/baza", vrsta, poruka)
}

// obrisaneNeispravneVerzije slaže glagol i imenicu uz broj obrisanih
// neispravnih verzija u poruci nakon čišćenja povijesti izmjena.
func obrisaneNeispravneVerzije(n int) string {
	return fmt.Sprintf("%s %d %s",
		models.UzBrojHR(n, "obrisana je", "obrisane su", "obrisano je"),
		n,
		models.UzBrojHR(n, "neispravna verzija", "neispravne verzije", "neispravnih verzija"))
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
		redirectWith(w, r, "/administracija/baza", "error", "VACUUM nije uspio: "+err.Error())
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
			redirectWith(w, r, "/administracija/baza", "error", err.Error())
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
		redirectWith(w, r, "/administracija/baza", "error", err.Error())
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
		redirectWith(w, r, "/administracija/baza", "error", velikimSlovom(razmjenarijecima.Greska(err)))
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
		redirectWith(w, r, "/administracija/baza", "error", err.Error())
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
