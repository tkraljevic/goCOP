package web

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/pdfw"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/slike"
)

// PrijaveHandler vodi prijave i obavijesti s terena: vodočuvar ih sastavlja
// s fotografijama i mjestom na karti, objavi i potpiše; rukovoditelji ih
// čitaju i označe riješenima. Potpis i sken dijeli s dnevnim listom.
type PrijaveHandler struct {
	svc       func() *service.PrijavaService
	users     *service.UserService
	vod       *VodocuvarHandler // potpis, skenirani potpisi, registar organizacije
	karta     func() KartaPostavke
	zaglavlje func(sektor string) ZaglavljeIzvoza // memorandum centra
	adresa    func() string                       // javna adresa za QR
	vode      func(ctx context.Context) []models.Watercourse
	objekti   func(ctx context.Context, sektor string, area int) []models.Structure
	skenovi   func() string // mapa sa skenovima iz ranije evidencije, uz bazu
	tmplPopis *template.Template
	tmplForm  *template.Template
	tmplView  *template.Template
	greske    dnevnikGresaka
}

// NewPrijaveHandler sastavlja rukovatelja
func NewPrijaveHandler(svc func() *service.PrijavaService, users *service.UserService, vod *VodocuvarHandler, popis, form, view *template.Template) *PrijaveHandler {
	return &PrijaveHandler{svc: svc, users: users, vod: vod, tmplPopis: popis, tmplForm: form, tmplView: view, karta: func() KartaPostavke { return KartaPostavke{} }}
}

// SetSkenovi daje rukovatelju mapu sa skenovima potpisanih ispisa iz uvoza
func (h *PrijaveHandler) SetSkenovi(f func() string) { h.skenovi = f }

// Sken daje sken potpisanog ispisa iz ranije evidencije, kad ga ovaj čvor ima
func (h *PrijaveHandler) Sken(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	p, err := s.Get(r.Context(), perms, r.PathValue("id"))
	if err != nil || p == nil || p.Sken == "" || h.skenovi == nil || h.skenovi() == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="sken-`+sigurnoIme(p.Oznaka())+`.pdf"`)
	http.ServeFile(w, r, filepath.Join(h.skenovi(), filepath.Base(p.Sken)))
}

// SetKarta daje rukovatelju postavke karte
func (h *PrijaveHandler) SetKarta(f func() KartaPostavke) { h.karta = f }

// SetZaglavlje daje rukovatelju memorandum centra za dokument
func (h *PrijaveHandler) SetZaglavlje(f func(sektor string) ZaglavljeIzvoza) { h.zaglavlje = f }

// SetJavnaAdresa daje rukovatelju javnu adresu programa za QR kod
func (h *PrijaveHandler) SetJavnaAdresa(f func() string) { h.adresa = f }

// SetRegistri daje rukovatelju vode i objekte za izbor mjesta
func (h *PrijaveHandler) SetRegistri(vode func(ctx context.Context) []models.Watercourse, objekti func(ctx context.Context, sektor string, area int) []models.Structure) {
	h.vode, h.objekti = vode, objekti
}

// PrijavePageData je stranica prijava s terena
type PrijavePageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions
	ActiveNav   string
	ViewAsBanner
	SuccessMessage string
	ErrorMessage   string

	VodiDnevnik bool
	Danas       string
	Sektori     []models.Sector
	Podrucja    []models.Area
	Godine      []int
	Filtar      repository.FiltarPrijava
	Prijave     []models.PrijavaSTerena
	Vrste       []string
	// listanje: po 24 kartice, s brojem svih koje izbor daje
	Ukupno, Stranica, Prethodna, Sljedeca int
	Upit                                  string // tekući izbor bez broja stranice, za poveznice
	// JosNemaPrijava: osoba vodi dnevnik, ništa nije birala i nema nijednu svoju prijavu
	JosNemaPrijava       bool
	PrijaveNisuProcitane bool

	// jedna prijava
	Prijava       *models.PrijavaSTerena
	Moja          bool
	Podrucje      *models.Area
	Karta         KartaPostavke
	Vode          []models.Watercourse
	Objekti       []models.Structure
	Izvornik      potpisiIzvornika
	ImaKljuc      bool
	Simulacija    bool
	SmijeRijesiti bool
	// UrudzbaCekaIzvornik: urudžba se dopisuje na izvornik prijave, a on nije
	// na ovom računalu (Izvornik.NijeOvdje), pa obrasca urudžbe nema
	UrudzbaCekaIzvornik bool
	// ObjavaDo je rok za objavu nacrta iz prošle godine; prazno bez roka
	ObjavaDo string
	// RazlogBezObjave kaže zašto se nacrt ne može objaviti; tada nema ni gumba
	// ni polja za lozinku
	RazlogBezObjave string
	// DnevniList je list na kojem je prijava, s brojem kakav sada ima
	DnevniList *models.VodocuvarskiList
	Lat, Lon   string
	// Napisano je polje obrasca po kojem se pri spremanju i objavi zna je li
	// nacrt u međuvremenu promijenjen (napisanoNaNacrtu). Izmijenjen: baš je to
	// zaustavilo spremanje, pa je iznad obrasca ono što je sada spremljeno.
	Napisano   string
	Izmijenjen bool
	// OznakaObrasca je jednokratna oznaka obrasca nove prijave (oznaka_obrasca.go)
	OznakaObrasca OznakaObrasca
	// SukobNacrta pokazuje raniju inačicu nacrta uređivanog na drugom računalu
	// prije razmjene; SukobNecitljiv javlja kvar provjere u knjizi verzija.
	SukobNacrta    *models.SukobNacrtaPrijave
	SukobNecitljiv bool
}

func (h *PrijaveHandler) base(r *http.Request) (*models.User, *models.UserPermissions, PrijavePageData) {
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	q := r.URL.Query()
	d := PrijavePageData{CurrentUser: u, Permissions: perms, ActiveNav: "journals", ViewAsBanner: viewBanner(r),
		SuccessMessage: q.Get("success"), ErrorMessage: q.Get("error"), Danas: time.Now().In(models.Zagreb).Format("2006-01-02"), Vrste: models.VrstePrijava}
	if u != nil {
		if cijeli, err := h.users.GetUserByID(u.ID); err == nil && cijeli != nil {
			d.VodiDnevnik = service.VodiDnevnik(cijeli)
			d.CurrentUser = cijeli
		}
	}
	d.Sektori, _ = h.users.ListSectors()
	d.Karta = h.karta()
	return u, perms, d
}

func (h *PrijaveHandler) service(w http.ResponseWriter) *service.PrijavaService {
	s := h.svc()
	if s == nil {
		http.Error(w, "prijave s terena nisu spremne", http.StatusServiceUnavailable)
	}
	return s
}

// ShowPopis je popis prijava koje osoba smije vidjeti, s filtrima
func (h *PrijaveHandler) ShowPopis(w http.ResponseWriter, r *http.Request) {
	u, perms, d := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	if !h.vod.pristup(w, u) {
		return
	}
	q := r.URL.Query()
	d.Filtar = repository.FiltarPrijava{Sektor: q.Get("sektor"), Status: q.Get("status"), Trazi: q.Get("q"), Limit: 500}
	d.Filtar.AreaID, _ = strconv.Atoi(q.Get("podrucje"))
	d.Filtar.Godina, _ = strconv.Atoi(q.Get("godina"))
	if _, ima := q["sektor"]; !ima {
		if pd := d.CurrentUser.PrimaryDuty(); pd != nil && pd.SectorID != nil {
			d.Filtar.Sektor = *pd.SectorID
		}
	}
	for g := time.Now().In(models.Zagreb).Year(); g >= 2022; g-- {
		d.Godine = append(d.Godine, g)
	}
	if d.Filtar.Sektor != "" {
		d.Podrucja, _ = h.users.ListAreas(d.Filtar.Sektor)
	}
	d.Filtar.Limit = 5000
	sve, err := s.List(r.Context(), perms, d.Filtar)
	d.PrijaveNisuProcitane = zabiljeziNeprocitano(&d.ErrorMessage, "prijave s terena, popis", prijaveNisuProcitane, err)
	const poStranici = 24
	d.Ukupno = len(sve)
	d.Stranica, _ = strconv.Atoi(q.Get("stranica"))
	if d.Stranica < 1 {
		d.Stranica = 1
	}
	if (d.Stranica-1)*poStranici >= len(sve) && d.Stranica > 1 {
		d.Stranica = (len(sve)-1)/poStranici + 1
	}
	od := (d.Stranica - 1) * poStranici
	do := od + poStranici
	if do > len(sve) {
		do = len(sve)
	}
	if od < do {
		d.Prijave = sve[od:do]
	}
	if d.Stranica > 1 {
		d.Prethodna = d.Stranica - 1
	}
	if do < len(sve) {
		d.Sljedeca = d.Stranica + 1
	}
	upit := r.URL.Query()
	upit.Del("stranica")
	d.Upit = upit.Encode()
	d.JosNemaPrijava = josNemaPrijava(r.Context(), s, perms, &d, u.ID.String(), q)
	if err := h.tmplPopis.ExecuteTemplate(w, "prijave.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// josNemaPrijava javlja smije li popis reći „Još nemate prijava.”: popis je prazan,
// osoba vodi dnevnik, ništa nije birala i nema nijednu svoju prijavu. Prazan zadani
// sektor to još ne znači, jer vodočuvar može imati prijave iz sektora u kojem je
// prije radio.
func josNemaPrijava(ctx context.Context, s *service.PrijavaService, perms *models.UserPermissions, d *PrijavePageData, userID string, q url.Values) bool {
	if d.PrijaveNisuProcitane || d.Ukupno > 0 || !d.VodiDnevnik {
		return false
	}
	for _, izbor := range []string{"sektor", "podrucje", "status", "godina", "q"} {
		if _, ima := q[izbor]; ima {
			return false
		}
	}
	svoje, err := s.List(ctx, perms, repository.FiltarPrijava{UserID: userID, Limit: 1})
	return err == nil && len(svoje) == 0
}

// popuniMjesto daje obrascu i prikazu područje, kartu, vode i objekte
func (h *PrijaveHandler) popuniMjesto(ctx context.Context, d *PrijavePageData, p *models.PrijavaSTerena) {
	if org := h.vod.org(); org != nil && p.AreaID > 0 {
		d.Podrucje, _ = org.GetArea(ctx, p.AreaID)
	}
	if h.vode != nil {
		d.Vode = h.vode(ctx)
	}
	if h.objekti != nil {
		d.Objekti = h.objekti(ctx, p.Sektor, p.AreaID)
	}
	if p.ImaKoordinate() {
		d.Lat, d.Lon = strconv.FormatFloat(*p.Latitude, 'f', 6, 64), strconv.FormatFloat(*p.Longitude, 'f', 6, 64)
	} else if d.Podrucje != nil && d.Podrucje.ImaKoordinate() {
		d.Lat, d.Lon = strconv.FormatFloat(d.Podrucje.Latitude, 'f', 6, 64), strconv.FormatFloat(d.Podrucje.Longitude, 'f', 6, 64)
	}
}

// ShowForm je obrazac nove prijave ili nacrta
func (h *PrijaveHandler) ShowForm(w http.ResponseWriter, r *http.Request) {
	u, _, d := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	p, err := prijavaZaObrazac(r.Context(), s, u, d.Permissions, r.PathValue("id"))
	if err != nil {
		redirectWith(w, r, "/prijave", "error", err.Error())
		return
	}
	d.Prijava, d.Moja, d.Napisano = p, true, napisanoNaNacrtu(p)
	d.Izmijenjen, d.OznakaObrasca = r.URL.Query().Has("izmijenjen"), novaOznakaObrasca(r)
	h.ucitajSukobNacrta(r.Context(), s, &d)
	h.popuniMjesto(r.Context(), &d, p)
	if err := h.tmplForm.ExecuteTemplate(w, "prijava_form.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ucitajSukobNacrta za vlastiti spremljeni nacrt provjerava je li uređivan na
// više računala prije razmjene kako bi stranica pokazala raniji tekst.
func (h *PrijaveHandler) ucitajSukobNacrta(ctx context.Context, s *service.PrijavaService, d *PrijavePageData) {
	if !trebaProvjeruSukobaNacrta(d) {
		return
	}
	sukob, err := s.SukobNacrta(ctx, d.Prijava.ID)
	if err != nil {
		h.greske.zapisi(time.Now(), "prijava_sukob", "nacrt prijave %s: provjera nezavisnih izmjena: %v", d.Prijava.ID, err)
		d.SukobNecitljiv = true
		return
	}
	d.SukobNacrta = sukob
}

// trebaProvjeruSukobaNacrta javlja odnosi li se stranica na vlastiti već
// spremljeni nacrt prijave.
func trebaProvjeruSukobaNacrta(d *PrijavePageData) bool {
	return d.Moja && d.Prijava != nil && d.Prijava.ID != "" && !d.Prijava.Objavljena()
}

// napisanoNaNacrtu je kad je nacrt zadnji put izmijenjen, za polje napisano;
// prazno za prijavu koja još nije spremljena
func napisanoNaNacrtu(p *models.PrijavaSTerena) string {
	if p.UpdatedAt.IsZero() {
		return ""
	}
	return p.UpdatedAt.UTC().Format(time.RFC3339Nano)
}

// prijavaZaObrazac je nova prijava, ili nacrt osobe s tom oznakom; greška kad
// osoba više ne piše prijave ili nacrt više nije nacrt
func prijavaZaObrazac(ctx context.Context, s *service.PrijavaService, u *models.User, perms *models.UserPermissions, id string) (*models.PrijavaSTerena, error) {
	if id == "" {
		return s.Nova(ctx, u)
	}
	p, err := s.Get(ctx, perms, id)
	if err == nil && p == nil {
		err = errNacrtObrisan
	}
	if err == nil && (p.UserID != u.ID.String() || p.Status != models.PrijavaNacrt) {
		err = service.ErrNijeNacrt
	}
	return p, err
}

// errNacrtObrisan: nacrta s kojeg je obrazac otvoren više nema
var errNacrtObrisan = errors.New("u međuvremenu je obrisan. Ako ti prijava i dalje treba, napiši novu.")

// zastoBezObrasca kaže vodočuvaru zašto se obrazac u koji je pisao više ne može otvoriti
func zastoBezObrasca(err error) string {
	switch {
	case errors.Is(err, service.ErrNijeNacrt):
		return "prijava je u međuvremenu objavljena i više se ne mijenja. Ako je treba ispraviti ili dopuniti, napiši novu."
	case errors.Is(err, service.ErrNijeVodocuvar):
		return "nemaš važeće zaduženje vodočuvara, pa ne možeš pisati prijave. Ako ti je zaduženje isteklo, javi se rukovoditelju."
	}
	return err.Error()
}

// errFotografijeNisuStigle: obrazac se nije dao pročitati do kraja
var errFotografijeNisuStigle = errors.New("fotografije su prevelike ili nisu stigle cijele. Svaka smije imati do 20 MB; dodaj ih manje odjednom.")

// natragNaNacrt je obrazac nove prijave ili nacrta na koji se vraća kad nije
// spremljen. Uz izmijenjen obrazac pokaže što je sada spremljeno, a iduće
// spremanje vrijedi.
func natragNaNacrt(id string, razlog error) string {
	if id == "" {
		return "/prijave/nova"
	}
	if errors.Is(razlog, repository.ErrPrijavaIzmijenjena) {
		return "/prijave/" + id + "/uredi?izmijenjen=1"
	}
	return "/prijave/" + id + "/uredi"
}

// nacrtNijeSpremljen vraća na obrazac s razlogom. Kad se obrazac više ne može
// otvoriti, jer je nacrt objavljen drugdje ili je zaduženje isteklo, vodi na
// popis, a tko popis više ne otvara na početnu; nesacuvano ondje ispod poruke
// pokaže upisano (initZadrziUpisano), a ostane dok ga osoba ne odbaci.
func nacrtNijeSpremljen(w http.ResponseWriter, r *http.Request, s *service.PrijavaService, u *models.User, id string, razlog error) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	natrag, zasto := natragNaNacrt(id, razlog), strings.TrimPrefix(razlog.Error(), "Nacrt nije spremljen: ")
	if _, err := prijavaZaObrazac(r.Context(), s, u, perms, id); err != nil {
		zasto = zastoBezObrasca(err)
		natrag = "/prijave?nesacuvano=1"
		if !u.VidiVodocuvarskiDnevnik() {
			natrag = "/?nesacuvano=1"
		}
	}
	if !strings.HasPrefix(zasto, "Nacrt nije spremljen ") {
		zasto = "Nacrt nije spremljen: " + zasto
	}
	redirectWith(w, r, natragUzOznaku(r, natrag, razlog), "error", zasto)
}

// provjeriKoordinatePrijave javlja koja koordinata nije broj
func provjeriKoordinatePrijave(r *http.Request) error {
	p := &provjeraBrojeva{}
	p.broj("Širina", r.FormValue("lat"))
	p.broj("Dužina", r.FormValue("lon"))
	return p.greska("Nacrt nije spremljen")
}

var rePutNacrta = regexp.MustCompile(`^/prijave/([0-9a-f-]{36})/uredi$`)

// oznakaNacrta je oznaka nacrta s čijeg je obrasca zahtjev poslan, a za novu
// prijavu prazna. Koristi se kad se sam obrazac ne da pročitati.
func oznakaNacrta(r *http.Request) string {
	if u, err := url.Parse(r.Referer()); err == nil {
		if m := rePutNacrta.FindStringSubmatch(u.Path); m != nil {
			return m[1]
		}
	}
	return ""
}

// HandleSpremi sprema nacrt iz obrasca i priložene fotografije
func (h *PrijaveHandler) HandleSpremi(w http.ResponseWriter, r *http.Request) {
	u, _, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		nacrtNijeSpremljen(w, r, s, u, oznakaNacrta(r), errFotografijeNisuStigle)
		return
	}
	id := r.FormValue("id")
	unos, err := unosPrijaveIz(r)
	if err != nil {
		nacrtNijeSpremljen(w, r, s, u, id, err)
		return
	}
	nove, err := fotografijeIzObrasca(r)
	if err != nil {
		nacrtNijeSpremljen(w, r, s, u, id, err)
		return
	}
	p, vec, err := s.SpremiIzObrasca(r.Context(), u, id, oznakaIzObrasca(r), unos, nove...)
	if err != nil {
		nacrtNijeSpremljen(w, r, s, u, id, err)
		return
	}
	kljuc, poruka := "success", "Prijava je već spremljena."
	if !vec {
		kljuc, poruka = porukaNacrta(s, p, len(nove))
	}
	redirectWith(w, r, "/prijave/"+p.ID, kljuc, poruka)
}

// unosPrijaveIz je upisano u obrazac; greška kad koordinata nije broj
func unosPrijaveIz(r *http.Request) (service.UnosPrijave, error) {
	unos := service.UnosPrijave{Vrsta: r.FormValue("vrsta"), Naslov: r.FormValue("naslov"), Opis: r.FormValue("opis"),
		VodotokCode: r.FormValue("vodotok_code"), Vodotok: r.FormValue("vodotok"), DionicaCode: r.FormValue("dionica"),
		ObjektID: r.FormValue("objekt_id"), Objekt: r.FormValue("objekt"), Stacionaza: r.FormValue("stacionaza"),
		Element: r.FormValue("element"), Vaznost: r.FormValue("vaznost"),
		Latitude: parseOptionalFloat(r.FormValue("lat")), Longitude: parseOptionalFloat(r.FormValue("lon")), Zatekao: zatekaoIzObrasca(r)}
	if r.FormValue("vodotok_code") != "" && unos.Vodotok == "" {
		unos.Vodotok = r.FormValue("vodotok_code")
	}
	if t, err := time.ParseInLocation("2006-01-02", r.FormValue("datum"), models.Zagreb); err == nil {
		unos.Datum = t
	}
	return unos, provjeriKoordinatePrijave(r)
}

type odbijenaFotografija struct {
	naziv, razlog string
	prekinuta     bool
}

const najviseImenaFotografija = 5

// fotografijeIzObrasca smanjuje fotografije poslane s obrascem, a da ništa ne
// sprema. Provjeri sve poslane fotografije i kad bilo koja ne valja, javi
// svaku odbijenu i zašto (najviše pet imena, pa „i još N”), a nacrt se ne
// sprema ni s ostalima.
func fotografijeIzObrasca(r *http.Request) ([]service.NovaFotografija, error) {
	if r.MultipartForm == nil {
		return nil, nil
	}
	var nove []service.NovaFotografija
	var odbijene []odbijenaFotografija
	for _, fh := range r.MultipartForm.File["slike"] {
		f, odb := pripremiPoslanuFotografiju(fh)
		if odb != nil {
			odbijene = append(odbijene, *odb)
			continue
		}
		nove = append(nove, f)
	}
	if len(odbijene) > 0 {
		return nil, porukaOdbijenihFotografija(odbijene)
	}
	return nove, nil
}

func pripremiPoslanuFotografiju(fh *multipart.FileHeader) (service.NovaFotografija, *odbijenaFotografija) {
	naziv := strings.TrimSpace(fh.Filename)
	if naziv == "" {
		naziv = "bez imena"
	}
	podaci, err := procitajFotografiju(fh)
	if err != nil {
		return service.NovaFotografija{}, &odbijenaFotografija{naziv: naziv, razlog: "nije stigla cijela", prekinuta: true}
	}
	f, err := service.PripremiFotografiju(naziv, podaci)
	if err != nil {
		return service.NovaFotografija{}, &odbijenaFotografija{naziv: naziv, razlog: err.Error()}
	}
	return f, nil
}

func porukaOdbijenihFotografija(odbijene []odbijenaFotografija) error {
	if len(odbijene) == 1 {
		o := odbijene[0]
		if o.prekinuta {
			return fmt.Errorf("fotografija %s nije stigla cijela. Pokušaj ponovno.", o.naziv)
		}
		return fmt.Errorf("fotografija %s ne može se dodati: %s.", o.naziv, o.razlog)
	}
	prikazi := odbijene
	ostatak := 0
	if len(odbijene) > najviseImenaFotografija {
		prikazi = odbijene[:najviseImenaFotografija]
		ostatak = len(odbijene) - najviseImenaFotografija
	}
	stavke := make([]string, len(prikazi))
	for i, o := range prikazi {
		stavke[i] = fmt.Sprintf("%s (%s)", o.naziv, o.razlog)
	}
	popis := strings.Join(stavke, "; ")
	if ostatak > 0 {
		popis += fmt.Sprintf(" i još %d", ostatak)
	}
	return fmt.Errorf("ove fotografije ne mogu se dodati: %s.", popis)
}

// procitajFotografiju čita poslanu fotografiju; od prevelike samo toliko da se
// vidi da je prevelika
func procitajFotografiju(fh *multipart.FileHeader) ([]byte, error) {
	f, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, slike.NajveciUlaz+1))
}

// porukaNacrta je poruka poslije spremanja nacrta s toliko novih fotografija.
// Nacrt koji se neće moći objaviti, npr. napisan u siječnju o događaju iz
// prošle godine, to kaže odmah, a ne tek pri objavi.
func porukaNacrta(s *service.PrijavaService, p *models.PrijavaSTerena, dodano int) (kljuc, poruka string) {
	spremljen := "Nacrt je spremljen"
	if dodano > 0 {
		spremljen += " s " + strconv.Itoa(dodano) + " " +
			models.UzBrojHR(dodano, "fotografijom (smanjena je za dokument)", "fotografije (smanjene su za dokument)", "fotografija (smanjene su za dokument)")
	}
	if err := s.ProvjeriRokObjave(p, spremljen+", ali se neće moći objaviti"); err != nil {
		return "error", err.Error() + ". Ako dan događaja nije točan, ispravi ga."
	}
	return "success", spremljen + "; pregledaj ga, pa objavi i potpiši."
}

// ShowPrijava prikazuje prijavu. Vodočuvar svoju otvara uvijek, i kad mu je
// zaduženje isteklo; tko tuđu prijavu ne smije čitati, a u dnevnike
// vodočuvara ne gleda, dobiva isto objašnjenje kao na popisu.
func (h *PrijaveHandler) ShowPrijava(w http.ResponseWriter, r *http.Request) {
	u, perms, d := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	p, err := s.Get(r.Context(), perms, r.PathValue("id"))
	if err != nil || p == nil {
		h.nedostupna(w, r, u, err)
		return
	}
	d.Prijava, d.Moja, d.Napisano = p, p.UserID == u.ID.String(), napisanoNaNacrtu(p)
	d.SmijeRijesiti = s.SmijeRijesiti(perms, p)
	h.ucitajSukobNacrta(r.Context(), s, &d)
	h.popuniMjesto(r.Context(), &d, p)
	if h.vod.potpis != nil {
		if ps := h.vod.potpis(); ps != nil {
			d.ImaKljuc = ps.Ima(r.Context(), u.ID.String())
		}
	}
	d.Simulacija = h.vod.simulacijaKljuca(r)
	d.ObjavaDo, d.RazlogBezObjave = s.ObjavaDo(p), s.RazlogBezObjave(p)
	if d.Moja && !p.Objavljena() && d.RazlogBezObjave == "" {
		if err := service.ProvjeriFotografije(p, s.Slike(r.Context(), p), "Prijava se još ne može objaviti"); err != nil {
			d.RazlogBezObjave = err.Error()
		}
	}
	if p.Objavljena() {
		d.DnevniList = s.ListPrijave(r.Context(), p)
		h.izvornikNaStranici(r.Context(), s, perms, p, &d)
	}
	if err := h.tmplView.ExecuteTemplate(w, "prijava.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// izvornikNaStranici puni potpise izvornika objavljene prijave. Kad izvornik
// postoji, a nije ovdje, stranica to kaže, a urudžbe, koja se dopisuje na
// izvornik, ne nudi.
func (h *PrijaveHandler) izvornikNaStranici(ctx context.Context, s *service.PrijavaService, perms *models.UserPermissions, p *models.PrijavaSTerena, d *PrijavePageData) {
	iz, err := s.Izvornik(ctx, perms, p.ID)
	if err != nil || iz == nil {
		return
	}
	if iz.NijeOvdje() {
		d.Izvornik = potpisiIzvornika{Ima: true, NijeOvdje: true}
		d.UrudzbaCekaIzvornik = p.Vrsta == models.PrijavaPrijava
		return
	}
	d.Izvornik.Ima = true
	if h.vod.potpis != nil {
		if ps := h.vod.potpis(); ps != nil {
			d.Izvornik.Potpisi = ps.Provjeri(ctx, iz.PDF)
		}
	}
}

// nedostupna odgovara na prijavu koju osoba ne dobiva: tko u dnevnike
// vodočuvara ne gleda (izvođač, strojar), dobiva objašnjenje kao na popisu,
// a tko gleda, ali ovu prijavu ne smije čitati (rukovoditelj dionice kojoj
// nije vezana, iako joj naslov vidi na dnevnom listu), objašnjenje tko
// prijave čita; nepostojeća prijava i tuđi nacrt su 404
func (h *PrijaveHandler) nedostupna(w http.ResponseWriter, r *http.Request, u *models.User, err error) {
	if !errors.Is(err, service.ErrUnauthorized) || errors.Is(err, service.ErrTudjiNacrt) {
		http.NotFound(w, r)
		return
	}
	if h.vod.pristup(w, u) {
		http.Error(w, "Ovu prijavu ne možeš otvoriti. Prijave s terena čitaju vodočuvar koji ih je objavio, dežurni operater sektora, rukovoditelj branjenog područja, ovlaštenici tog područja te uprava sektora i organizacije, a rukovoditelj dionice samo prijave vezane uz svoju dionicu.", http.StatusForbidden)
	}
}

// prilog skuplja što uz prijavu ide u dokument: sektor, područje, slike i
// isječak karte s pločica programa. Sken potpisa dodaje se samo izvorniku,
// pri objavi.
func (h *PrijaveHandler) prilog(ctx context.Context, r *http.Request, s *service.PrijavaService, p *models.PrijavaSTerena) prilogPrijave {
	pr := prilogPrijave{Slike: s.Slike(ctx, p), Otisci: models.OtisciLista{}}
	if h.zaglavlje != nil {
		pr.Zaglavlje = h.zaglavlje(p.Sektor)
	}
	if h.adresa != nil {
		pr.Adresa = h.adresa()
	}
	if org := h.vod.org(); org != nil && p.AreaID > 0 {
		pr.Podrucje, _ = org.GetArea(ctx, p.AreaID)
	}
	if sektori, err := h.users.ListSectors(); err == nil {
		for i := range sektori {
			if sektori[i].ID == p.Sektor {
				pr.Sektor = &sektori[i]
			}
		}
	}
	if p.ImaKoordinate() {
		if k := slozKartu(ctx, h.karta(), *p.Latitude, *p.Longitude, "http://"+r.Host+"/"); k != nil {
			pr.Karta, pr.Zasluge = k.PNG, k.Zasluge
		}
	}
	return pr
}

func urudzbaIzObrasca(r *http.Request) service.Urudzba {
	ur := service.Urudzba{Klasa: r.FormValue("klasa"), Urbroj: r.FormValue("urbroj")}
	if t, err := time.ParseInLocation("2006-01-02", r.FormValue("primljeno"), models.Zagreb); err == nil {
		ur.Primljeno = t
	}
	return ur
}

// biljeskaUrudzbe dopisuje klasu i urbroj preko štambilja na potpisani
// izvornik, kao bilješku bez potpisa: prijava ostaje isključivo dokument
// vodočuvara i nitko je ne parafira
func (h *PrijaveHandler) biljeskaUrudzbe(r *http.Request, s *service.PrijavaService, u *models.User) func(p *models.PrijavaSTerena, izvornik []byte) ([]byte, error) {
	return func(p *models.PrijavaSTerena, izvornik []byte) ([]byte, error) {
		return pdfw.Dodaj(izvornik, dodatakUrudzbe(p, u.FullName, time.Now(), prilozi(p, h.prilog(r.Context(), r, s, p))))
	}
}

// pratiDopis javlja je li bilješka urudžbe dopisana na PDF: prijava bez
// izvornika dobiva klasu i urbroj bez bilješke
func pratiDopis(izradi func(p *models.PrijavaSTerena, izvornik []byte) ([]byte, error)) (func(p *models.PrijavaSTerena, izvornik []byte) ([]byte, error), *bool) {
	dopisano := new(bool)
	return func(p *models.PrijavaSTerena, izvornik []byte) ([]byte, error) {
		pdf, err := izradi(p, izvornik)
		*dopisano = err == nil
		return pdf, err
	}, dopisano
}

// porukaUrudzbe kaže je li urudžba dopisana i na PDF
func porukaUrudzbe(dopisano bool) string {
	if dopisano {
		return "Klasa i urudžbeni broj su upisani i dopisani na PDF; potpis vodočuvara ostaje kakav jest."
	}
	return "Klasa i urudžbeni broj su upisani."
}

// HandleRadnja: objavi (s lozinkom za potpis), riješi, urudžbiraj, obriši nacrt, makni sliku
func (h *PrijaveHandler) HandleRadnja(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	id := r.PathValue("id")
	natrag := "/prijave/" + id
	var err error
	poruka := ""
	switch r.FormValue("radnja") {
	case "objavi":
		potpisnik, e := h.vod.potpisnikZa(r, u, r.FormValue("lozinka"))
		if e != nil {
			err = fmt.Errorf("Prijava nije objavljena: %w", e)
			break
		}
		var bezLista string
		_, bezLista, err = s.Objavi(r.Context(), u, id, zatekaoIzObrasca(r), func(p *models.PrijavaSTerena) ([]byte, error) {
			pr := h.prilog(r.Context(), r, s, p)
			if err := service.ProvjeriFotografije(p, pr.Slike, "Prijava nije objavljena"); err != nil {
				return nil, err
			}
			pr.Otisci = h.vod.otisakPotpisnika(r.Context(), p.UserID, potpisnik)
			otisci := pr.Otisci
			pdf, m := pdfPrijave(p, pr, models.Terms(), potpisnik == nil)
			if potpisnik == nil {
				return pdf, nil
			}
			kad := *p.ObjavljenoAt
			simulacija := potpisnik.Simulacija
			razlog := "Objava prijave s terena " + p.Oznaka()
			if simulacija {
				razlog = "SIMULACIJA potpisa (testiranje, bezvrijedno): " + razlog
			}
			dod := pdfw.Dodatak{Stranica: m.stranica, X: m.xVodocuvar, Y: m.y, W: m.w, H: m.h, Ime: p.Ime, Razlog: razlog, Mjesto: p.Cvor, Kad: kad,
				Crtaj: func(d *pdfw.Doc) {
					crtajPotpisLista(d, 0, 0, m.w, p.Ime, &kad, "prijava "+p.Oznaka(), p.Kod(), p.Cvor, otisci[p.UserID], true, simulacija)
				}}
			return potpisiIzvornik(pdf, potpisnik, dod)
		})
		poruka = porukaObjavePrijave(potpisnik != nil, bezLista)
	case "rijesi":
		_, err = s.RijesiSUrudzbom(r.Context(), perms, u, id, urudzbaIzObrasca(r), h.biljeskaUrudzbe(r, s, u))
		poruka = "Prijava je označena kao pregledana i riješena."
	case "urudzbiraj":
		izradi, dopisano := pratiDopis(h.biljeskaUrudzbe(r, s, u))
		_, err = s.Urudzbiraj(r.Context(), perms, u, id, urudzbaIzObrasca(r), izradi)
		poruka = porukaUrudzbe(*dopisano)
	case "obrisi":
		err = s.Obrisi(r.Context(), u, id)
		poruka = "Nacrt je obrisan."
		natrag = "/prijave"
	case "obrisi-sliku":
		_, err = s.ObrisiSliku(r.Context(), u, id, r.FormValue("slika"))
		poruka = "Fotografija je maknuta."
	default:
		err = service.ErrUnauthorized
	}
	if err != nil {
		redirectWith(w, r, "/prijave/"+id, "error", err.Error())
		return
	}
	redirectWith(w, r, natrag, "success", poruka)
}

// porukaObjavePrijave je poruka o objavljenoj prijavi. bezLista je razlog zašto nije
// upisana na dnevni list, prazan kad jest.
func porukaObjavePrijave(potpisana bool, bezLista string) string {
	const potpis = "elektronički potpisana tvojim ključem"
	switch {
	case bezLista != "" && potpisana:
		return "Prijava je objavljena i " + potpis + ", ali nije upisana na tvoj dnevni list. " + bezListaObjave(bezLista)
	case bezLista != "":
		return "Prijava je objavljena, ali nije upisana na tvoj dnevni list. " + bezListaObjave(bezLista)
	case potpisana:
		return "Prijava je objavljena, " + potpis + " i upisana na tvoj dnevni list."
	}
	return "Prijava je objavljena i upisana na tvoj dnevni list."
}

func bezListaObjave(razlog string) string {
	if razlog == service.ListPrijavePredan {
		return "List je već predan. Prijavu ne objavljuj ponovno, a rukovoditelja zamoli da je upiše u dnevnik."
	}
	return "Upiši je na list pod „Posebna zapažanja”, a prijavu ne objavljuj ponovno. Razlog: " + strings.TrimSuffix(razlog, ".") + "."
}

// Slika daje smanjenu fotografiju uz prijavu
func (h *PrijaveHandler) Slika(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	b, err := s.Slika(r.Context(), perms, r.PathValue("id"), r.PathValue("sid"))
	if err != nil || len(b) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(b)
}

// IzvoziPDF daje izvornik objavljene prijave, ili nacrt kao pregled
func (h *PrijaveHandler) IzvoziPDF(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	p, err := s.Get(r.Context(), perms, r.PathValue("id"))
	if err != nil || p == nil {
		http.NotFound(w, r)
		return
	}
	izvornik, gotovo := izvornikPrijaveZaIspis(w, r, s, perms, p)
	if gotovo {
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="prijava-`+sigurnoIme(p.Oznaka())+`.pdf"`)
	if izvornik != nil {
		_, _ = w.Write(izvornik)
		return
	}
	// nacrt, ili prenesena iz ranije evidencije bez izvornika: crta se
	// iznova, bez potpisa
	pdf, _ := pdfPrijave(p, h.prilog(r.Context(), r, s, p), models.Terms(), true)
	_, _ = w.Write(pdf)
}

// porukaPDFPrijaveNijeOvdje: izvornik prijave postoji, a PDF nije na ovom
// računalu. Ne obećava da će PDF stići: uz pretplatu bez PDF-ova ne stiže
// nikad, a otpušten nakon roka ne traži se ponovno. Prenesena prijava nije
// objavljena ni na jednom računalu: PDF joj je složen pri prijenosu.
func porukaPDFPrijaveNijeOvdje(p *models.PrijavaSTerena) string {
	if p.Rekonstrukcija {
		return "PDF prijave nije otvoren: na ovom računalu nema PDF-a koji je složen pri prijenosu prijave iz ranije evidencije. " +
			"Otvori ga na računalu na kojem je prijava prenesena ili koje prati PDF-ove prijava s terena."
	}
	return "PDF prijave nije otvoren: na ovom računalu nema izvornika prijave, PDF-a kakav je objavljen. " +
		"Otvori ga na računalu na kojem je prijava objavljena ili koje prati PDF-ove prijava s terena."
}

// izvornikPrijaveZaIspis daje PDF izvornika objavljene prijave kad je ovdje;
// nil za nacrt i za prenesenu prijavu bez izvornika, koje se crtaju iznova.
// Kad izvornik postoji, a nije ovdje, ili se ne da pročitati, sam odgovori i
// javi gotovo: crtež bi pod imenom izvornika dao PDF bez potpisa.
func izvornikPrijaveZaIspis(w http.ResponseWriter, r *http.Request, s *service.PrijavaService, perms *models.UserPermissions, p *models.PrijavaSTerena) (pdf []byte, gotovo bool) {
	if !p.Objavljena() {
		return nil, false
	}
	iz, err := s.Izvornik(r.Context(), perms, p.ID)
	switch {
	case err != nil:
		http.Error(w, "PDF prijave nije otvoren: izvornik prijave nije se dao pročitati.", http.StatusInternalServerError)
		return nil, true
	case iz.NijeOvdje():
		redirectWith(w, r, "/prijave/"+p.ID, "error", porukaPDFPrijaveNijeOvdje(p))
		return nil, true
	case iz != nil && len(iz.PDF) > 0:
		return iz.PDF, false
	case !p.Rekonstrukcija:
		http.Error(w, "izvornik objavljene prijave nedostaje", http.StatusConflict)
		return nil, true
	}
	return nil, false
}
