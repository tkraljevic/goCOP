package web

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gocop/internal/arhiva"
	gocopdb "gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/repository"
	"gocop/internal/ulaganje"
	"gocop/internal/uvoz/izvori"
)

// Uvoz niza u arhivu: administrator odabere datoteku s diska, program pogodi
// što je u njoj, čovjek potvrdi ili ispravi, i tek onda se piše.
//
// Datoteka se ne upisuje pri odabiru nego čeka potvrdu, jer ono što program
// pogodi zna biti krivo — a upis mijenja izvorne podatke arhive.

const trajanjeUvoza = 30 * time.Minute

type cekaUvoz struct {
	ime      string
	sadrzaj  []byte
	istice   time.Time
	korisnik string
}

type uvoziUTijeku struct {
	sync.Mutex
	m map[string]cekaUvoz
}

var uvozi = uvoziUTijeku{m: map[string]cekaUvoz{}}

func (u *uvoziUTijeku) spremi(id, ime string, sadrzaj []byte, korisnik string) {
	u.Lock()
	defer u.Unlock()
	sad := time.Now()
	for k, v := range u.m {
		if sad.After(v.istice) {
			delete(u.m, k)
		}
	}
	u.m[id] = cekaUvoz{ime: ime, sadrzaj: sadrzaj, istice: sad.Add(trajanjeUvoza), korisnik: korisnik}
}

func (u *uvoziUTijeku) uzmi(id, korisnik string) (cekaUvoz, bool) {
	u.Lock()
	defer u.Unlock()
	v, ima := u.m[id]
	if !ima || time.Now().After(v.istice) || v.korisnik != korisnik {
		return cekaUvoz{}, false
	}
	return v, true
}

func (u *uvoziUTijeku) makni(id string) {
	u.Lock()
	defer u.Unlock()
	delete(u.m, id)
}

type UvozHandler struct {
	arhivaPut        func() string
	podaciDir        func() string
	paketiDir        func() string
	izgradi          func(letva string, zapisi io.Writer) (arhiva.Izvjestaj, error)
	izgradiUzZamjenu func(letva string, zapisi io.Writer, zamjene ...arhiva.ZamjenaNiza) (arhiva.Izvjestaj, error)
	makniNiz         func(letva, izvor, velicina, vrsta string) (int, error)
	izdaj            func(letva string, probno bool, zapisi io.Writer) (arhiva.IzvjestajIzdanja, error)
	katalog          func() (arhiva.Katalog, error)
	poslovi          *poslovi.Registar
	baza             func() *sql.DB
	cvor             func() string
	knjiga           *ledger.Recorder
	tmpl             *template.Template
	// smijeLetvu javlja smije li osoba dirati podatke te letve. Arhiva je
	// zajednička i sinkronizira se na sve čvorove, pa uvoz nije pravo nad
	// programom nego nad letvom: administrator područja uvozi svoje, kao što
	// i kartice svojih letava uređuje.
	smijeLetvu func(perms *models.UserPermissions, letva string) (bool, error)
	// koteLetve vraća kote nule te letve u starom i novom sustavu. Služi da
	// se sustav snimke korita prepozna iz same brojke umjesto da ga čovjek
	// tvrdi: snimka koja kaže 121,55 je trščanska, koja kaže 121,36 je
	// HVRS71. Kad se ne poklopi ni s jednom, program stane i pita.
	koteLetve func(letva string) (stara, nova float64, ok bool, err error)

	// makniSnimku briše snimku korita koja je ostala bez datoteke u stablu.
	makniSnimku func(letva, datum string) (int, error)
	// makniKrivulje briše krivulje protoka letve kojoj je iz stabla nestala
	// datoteka krivulja.
	makniKrivulje func(letva string) (int, error)

	// Račun za HydroView i naziv letve, za preuzimanje povijesti s telemetrije.
	hvRacuni   func() *repository.HidroViewRepository
	hvKljuc    func() []byte
	nazivLetve func(ctx context.Context, letva string) string
	// hvAdresa zamjenjuje adresu HydroViewa samo u testovima (lažni sustav)
	hvAdresa string
	// karticaLetve daje put do kartice letve i njezin naziv, za mrvicu
	// natrag na letvu s koje je osoba došla
	karticaLetve func(ctx context.Context, letva string) (kartica, naziv string)

	// mapa kaže gdje su stablo i mapa paketa na disku i što učiniti kad
	// relativne nema (mape_arhive.go)
	mapa func(kljuc, zadano string) MapaArhive

	// nakonPospremanja javlja razmjeni koliko je verzija pospremanje
	// obrisalo iz knjige (peers.ObrisanoIzKnjige)
	nakonPospremanja func(obrisano int)
}

func NewUvozHandler(arhivaPut, podaciDir func() string,
	izgradi func(letva string, zapisi io.Writer) (arhiva.Izvjestaj, error), tmpl *template.Template) *UvozHandler {
	// Vlastiti registar da rukovatelj radi i kad mu poslužitelj svoj ne da
	// (u testovima). Gradnja bez registra nema kamo javljati, a stranica bi na
	// upisu pukla.
	return &UvozHandler{arhivaPut: arhivaPut, podaciDir: podaciDir, izgradi: izgradi,
		poslovi: poslovi.NoviRegistar(), tmpl: tmpl, nakonPospremanja: func(int) {}}
}

// SetIzgradiUzZamjenu daje vratima gradnju letve koja dopušta izričitu
// zamjenu odabranih nizova i kad su stigli paketom.
func (h *UvozHandler) SetIzgradiUzZamjenu(f func(letva string, zapisi io.Writer, zamjene ...arhiva.ZamjenaNiza) (arhiva.Izvjestaj, error)) {
	h.izgradiUzZamjenu = f
}

// izgradiLetvu gradi letvu, a kad su zadane izričite zamjene nizova,
// prosljeđuje ih gradnji koja te nizove smije skratiti.
func (h *UvozHandler) izgradiLetvu(letva string, zapisi io.Writer, zamjene ...arhiva.ZamjenaNiza) (arhiva.Izvjestaj, error) {
	if len(zamjene) > 0 && h.izgradiUzZamjenu != nil {
		return h.izgradiUzZamjenu(letva, zapisi, zamjene...)
	}
	return h.izgradi(letva, zapisi)
}

// zamjenaUvoza vraća zamijenjeni niz kad je operater izričito odabrao zamjenu.
func zamjenaUvoza(u UvozNiza) []arhiva.ZamjenaNiza {
	if u.Nacin != "zamijeni" {
		return nil
	}
	return []arhiva.ZamjenaNiza{{Letva: u.Letva, Izvor: u.Izvor, Velicina: u.Velicina, Vrsta: u.Vrsta}}
}

// SetNakonPospremanja daje vratima što javiti kad pospremanje obriše verzije
// iz knjige. Razmjena ih mora brojati kao uvoz, inače bi očitanje koje
// poslije stigne moglo ostati ispod granice odbijenih nekog računala.
func (h *UvozHandler) SetNakonPospremanja(f func(obrisano int)) {
	h.nakonPospremanja = f
}

// SetMakniNiz daje vratima način da maknu niz koji je ostao bez datoteke.
func (h *UvozHandler) SetMakniNiz(f func(letva, izvor, velicina, vrsta string) (int, error)) {
	h.makniNiz = f
}

// SetMakniSnimku daje vratima način da maknu snimku korita koja je ostala bez
// datoteke.
func (h *UvozHandler) SetMakniSnimku(f func(letva, datum string) (int, error)) {
	h.makniSnimku = f
}

// SetMakniKrivulje daje vratima način da maknu krivulje protoka letve kojoj je
// nestala datoteka krivulja.
func (h *UvozHandler) SetMakniKrivulje(f func(letva string) (int, error)) {
	h.makniKrivulje = f
}

// SetIzdavanje daje vratima ono što treba za izdavanje paketa. Čvor koji ne
// izdaje to ne postavlja i onda se odjeljak o izdanjima ne pokazuje.
func (h *UvozHandler) SetIzdavanje(paketiDir func() string,
	izdaj func(letva string, probno bool, zapisi io.Writer) (arhiva.IzvjestajIzdanja, error),
	katalog func() (arhiva.Katalog, error), reg *poslovi.Registar) {
	h.paketiDir, h.izdaj, h.katalog = paketiDir, izdaj, katalog
	if reg != nil {
		h.poslovi = reg
	}
}

// SetOcitanja daje vratima operativnu bazu, da se očitanja iz programa mogu
// uložiti u arhivu. Bez nje se ta vrata ne pokazuju.
func (h *UvozHandler) SetOcitanja(baza func() *sql.DB, cvor func() string) {
	h.baza, h.cvor = baza, cvor
}

// SetKnjiga daje vratima knjigu verzija čvora: bilješke uz uloženo idu u
// nju i potpisuju se ključem čvora
func (h *UvozHandler) SetKnjiga(k *ledger.Recorder) {
	h.knjiga = k
}

// ulaganjeRadi javlja može li se s ovog čvora ulagati.
func (h *UvozHandler) ulaganjeRadi() bool {
	return h.baza != nil && h.baza() != nil && h.podaciDir() != "" && h.arhivaPut() != ""
}

// izdavanjeRadi javlja je li ovaj čvor uopće izdavač.
func (h *UvozHandler) izdavanjeRadi() bool {
	return h.izdaj != nil && h.poslovi != nil && h.paketiDir != nil && h.paketiDir() != ""
}

type UvozPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions

	PodaciDir string
	Letve     []string          // letve koje stablo već ima
	SlivZa    map[string]string // letva → sliv
	Slivovi   []string
	// greskaStabla kaže zašto se stablo nije dalo pročitati; uvoz se tada
	// odbija (stabloCitljivo)
	greskaStabla error
	// greskaPrava pamti grešku čitanja letava pri provjeri ovlasti, da se
	// zbog kvara čitanja ne vrati poruka o nedostatku prava
	greskaPrava error
	Izvori      []string
	Velicine    []string
	Vrste       []string
	Zone        []string

	// Stablo i mapa paketa na disku: puna putanja i, kad relativne mape
	// nema, obavijest umjesto upisa i izdavanja
	Stablo, Paketi MapaArhive

	// Nakon odabira datoteke
	Id       string
	Ime      string
	Pogodak  *Pogodak
	Prijedlg UvozNiza
	Redaka   int
	Preskoc  int
	Od, Do   string
	Najmanje float64
	Najvise  float64
	// Vrijednosti kaže jesu li pročitane vrijednosti dnevne ili satne (opisVrijednosti)
	Vrijednosti string

	// Što niz već ima u stablu, da se vidi što bi zamjena odnijela.
	Zatecen *ZatecenNiz

	Dnevnik   string // ispis gradnje nakon upisa
	Cekaizvor string // izvor koji je upisan a još ne ulazi u spojeni niz

	// Krivulje protoka poslane na uvoz, prije potvrde. Krivulja nije niz pa
	// ide svojim putem, ali kroz isti pregled-pa-potvrda.
	Krivulje *PregledKrivulja

	// Snimke poprečnog profila korita poslane na uvoz, prije potvrde.
	Profili *PregledProfila

	// Posebni izvori: formati koje vrata ne prepoznaju, i povijest s HydroViewa.
	Formati      []izvori.Format
	IzvorPregled *PregledIzvora
	HVRadi       bool

	// Letva s čije je kartice osoba došla (?letva=): polja „Letva” već je
	// imaju, a mrvica vodi natrag na njezinu karticu
	Odabrana *OdabranaLetva

	// Dugi posao u tijeku: stranica crta traku i pita poslužitelja kako stoji.
	PosaoID    string
	PosaoNaziv string

	// Nizovi koji su ostali u arhivi bez datoteke u stablu
	Sirotani []arhiva.Sirotan

	// Ulaganje očitanja iz programa u arhivu
	UlaganjeRadi bool
	Ulaganje     *ulaganje.Pregled
	UlOd, UlDo   string
	UlLetva      string
	Pospremivo   []ulaganje.ZaPospremanje

	// Izdavanje paketa
	IzdavanjeRadi  bool
	Katalog        arhiva.Katalog
	KatalogNastalo string
	Izdanja        *arhiva.IzvjestajIzdanja // prijedlog ili ishod izdavanja
	IzdanjeLetva   string                   // na koju se letvu odnosi; prazno = sve

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

func (h *UvozHandler) pageData(r *http.Request) UvozPageData {
	ctx := r.Context()
	u, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	d := UvozPageData{
		CurrentUser: u, Permissions: perms,
		PodaciDir: h.podaciDir(),
		Velicine:  arhiva.Velicine, Vrste: arhiva.Vrste, Zone: arhiva.Zone,
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		ActiveNav: "admin", ViewAsBanner: viewBanner(r),
	}
	d.Stablo, d.Paketi = h.mapeNaDisku()
	letve, err := arhiva.LetveStabla(d.PodaciDir)
	d.greskaStabla = err
	if err == nil {
		d.SlivZa = letve
		h.popuniLetve(&d, letve)
	}
	if s, err := arhiva.Slivovi(d.PodaciDir); err == nil {
		d.Slivovi = s
	}
	d.Izvori = h.imenaIzvora()
	d.Formati = izvori.Formati
	d.HVRadi = h.hidroviewRadi()
	// Ulaganje, izdanja i nizovi bez datoteke tiču se cijele arhive, pa ih
	// vidi samo globalni administrator (Odluke (30. 10. 2026.), 5)
	if d.Administrator() {
		h.zaAdministratora(&d, r)
	} else {
		d.ActiveNav = "stations"
	}
	d.Odabrana = h.odabranaLetva(r, d.Letve)
	return d
}

// OdabranaLetva je letva s čije je kartice osoba došla na unos u arhivu
type OdabranaLetva struct{ Kod, Naziv, Kartica string }

// odabranaLetva čita letvu iz adrese (?letva=). Uzima se samo letva koju
// stablo ima i koju osoba smije dirati (letve), inače nil.
func (h *UvozHandler) odabranaLetva(r *http.Request, letve []string) *OdabranaLetva {
	kod := strings.TrimSpace(r.URL.Query().Get("letva"))
	if kod == "" || !slices.Contains(letve, kod) {
		return nil
	}
	o := &OdabranaLetva{Kod: kod, Naziv: kod}
	if h.karticaLetve == nil {
		return o
	}
	if kartica, naziv := h.karticaLetve(r.Context(), kod); kartica != "" {
		o.Kartica = kartica
		if naziv != "" {
			o.Naziv = naziv
		}
	}
	return o
}

// SetKarticaLetve daje put do kartice letve i njezin naziv po šifri letve
func (h *UvozHandler) SetKarticaLetve(f func(ctx context.Context, letva string) (kartica, naziv string)) {
	h.karticaLetve = f
}

// Administrator javlja vidi li osoba dijelove stranice nad cijelom arhivom:
// ulaganje, izdanja i nizove bez datoteke
func (d UvozPageData) Administrator() bool {
	return d.Permissions != nil && d.Permissions.IsGlobalAdmin
}

// zaAdministratora puni dijelove stranice nad cijelom arhivom
func (h *UvozHandler) zaAdministratora(d *UvozPageData, r *http.Request) {
	d.UlaganjeRadi = h.ulaganjeRadi()
	if d.UlaganjeRadi {
		h.pospremivoZaStranicu(d, r)
	}
	// Nizovi bez datoteke u stablu gledaju se pri svakom otvaranju, ne samo
	// odmah nakon gradnje: sirotan ne nastaje samo ovdje — datoteka se može
	// maknuti i izravno iz stabla.
	// Relativnog stabla koje još ne postoji ne gleda: ondje bi svaki niz bio
	// bez datoteke, a gdje ga čvor traži kaže obavijest o stablu.
	if d.Stablo.Pregledna() && h.arhivaPut() != "" && len(d.Sirotani) == 0 {
		if o, err := sirotaniUArhivi(h.arhivaPut(), d.PodaciDir); err != nil {
			d.ErrorMessage = "Nizovi bez datoteke se ne daju provjeriti: " + err.Error()
		} else {
			d.Sirotani = o
		}
	}
	d.IzdavanjeRadi = h.izdavanjeRadi()
	if d.IzdavanjeRadi {
		h.katalogZaStranicu(d)
	}
}

// pospremivoZaStranicu čita uložena očitanja koja se smiju pospremiti, za
// odjeljak Ulaganje
func (h *UvozHandler) pospremivoZaStranicu(d *UvozPageData, r *http.Request) {
	p, err := ulaganje.Pospremivo(r.Context(), h.baza())
	if err != nil {
		// Prva izvedba je ovu grešku progutala, pa se odjeljak o
		// pospremanju nije pojavljivao a nitko nije znao zašto.
		d.ErrorMessage = "Popis uloženog se ne čita: " + err.Error()
	}
	d.Pospremivo = p
}

// katalogZaStranicu čita katalog izdanja za odjeljak Izdanja
func (h *UvozHandler) katalogZaStranicu(d *UvozPageData) {
	k, err := h.katalog()
	if err != nil {
		// Katalog koji se ne čita zaustavlja izdavanje, pa je bolje da to
		// piše ovdje nego da čovjek klikne pa dobije grešku.
		d.ErrorMessage = "Katalog izdanja se ne čita: " + err.Error()
		return
	}
	d.Katalog = k
	if !k.Nastalo.IsZero() {
		d.KatalogNastalo = k.Nastalo.In(models.Zagreb).Format("02.01.2006. 15:04")
	}
}

// sirotaniUArhivi otvara arhivu samo za čitanje i pita je za nizove kojima je
// datoteka nestala iz stabla.
func sirotaniUArhivi(arhivaPut, koren string) ([]arhiva.Sirotan, error) {
	db, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(arhivaPut))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return arhiva.Sirotani(db, koren)
}

// imenaIzvora čita izvore iz arhive da se ime ne bi izmišljalo pri svakom
// uvozu. Novo ime se smije upisati, ali se onda vidi da je novo.
func (h *UvozHandler) imenaIzvora() []string {
	put := h.arhivaPut()
	if put == "" {
		return nil
	}
	izvori, _, err := citajIzvoreZaStranicu(put, h.podaciDir())
	if err != nil {
		return nil
	}
	var out []string
	for _, i := range izvori {
		out = append(out, i.Naziv)
	}
	return out
}

// izvorUlaziUSpoj javlja hoće li se upisano uopće vidjeti. Nepoznat izvor
// ulazi isključen, pa upis prođe a na letvi se ništa ne promijeni.
func (h *UvozHandler) izvorUlaziUSpoj(naziv string) bool {
	put := h.arhivaPut()
	if put == "" {
		return false
	}
	izvori, _, err := citajIzvoreZaStranicu(put, h.podaciDir())
	if err != nil {
		return true // ne znamo; bolje ne plašiti nego lagati
	}
	for _, i := range izvori {
		if i.Naziv == naziv {
			return i.Ukljucen
		}
	}
	return false
}

// SetKoteLetve daje vratima kote nule letve, za prepoznavanje sustava snimke.
func (h *UvozHandler) SetKoteLetve(f func(letva string) (stara, nova float64, ok bool, err error)) {
	h.koteLetve = f
}

// SetOvlastiLetve daje vratima provjeru smije li netko dirati pojedinu letvu.
// Bez nje ostaje staro pravilo — samo globalni administrator — pa čvor koji
// provjeru ne preda ne otvara ništa nenamjerno.
func (h *UvozHandler) SetOvlastiLetve(f func(perms *models.UserPermissions, letva string) (bool, error)) {
	h.smijeLetvu = f
}

const porukaCitanjaLetve = "Podaci o letvi trenutačno se ne daju pročitati. Pokušaj ponovno."

// popuniLetve slaže popis letava koje osoba smije dirati; grešku čitanja
// bilježi u dnevnik i čuva u d.greskaPrava da ne izgleda kao manjak prava.
func (h *UvozHandler) popuniLetve(d *UvozPageData, letve map[string]string) {
	for l := range letve {
		smije, err := h.smijeZa(d.Permissions, l)
		if err != nil {
			log.Printf("uvoz: provjera prava za letvu %s: %v", l, err)
			d.greskaPrava = cmp.Or(d.greskaPrava, err)
			continue
		}
		if smije {
			d.Letve = append(d.Letve, l)
		}
	}
	sort.Strings(d.Letve)
	if d.greskaPrava != nil && len(d.Letve) > 0 {
		d.ErrorMessage = cmp.Or(d.ErrorMessage, "Neke letve trenutačno se ne daju provjeriti. Pokušaj ponovno.")
	}
}

// dopustenPristup provjerava smije li osoba na stranicu uvoza; kad čitanje
// prava nije uspjelo, javlja 500 umjesto poruke da nema pravo.
func (h *UvozHandler) dopustenPristup(w http.ResponseWriter, d UvozPageData, zabrana string) bool {
	if h.smije(d) {
		return true
	}
	if d.greskaPrava != nil {
		http.Error(w, "Podaci o letvama trenutačno se ne daju pročitati. Pokušaj ponovno.", http.StatusInternalServerError)
		return false
	}
	http.Error(w, zabrana, http.StatusForbidden)
	return false
}

// provjeriPravoLetve vraća grešku kad osoba ne smije dirati letvu ili se
// pravo ne da pročitati; greška baze ide samo u dnevnik programa.
func (h *UvozHandler) provjeriPravoLetve(perms *models.UserPermissions, letva, zabrana string) error {
	smije, err := h.smijeZa(perms, letva)
	if err != nil {
		log.Printf("uvoz: provjera prava za letvu %s: %v", letva, err)
		return errors.New(porukaCitanjaLetve)
	}
	if !smije {
		return errors.New(zabrana)
	}
	return nil
}

// koteZaLetvu čita kote nule letve; greška čitanja ide u dnevnik, a korisniku
// kratka poruka.
func (h *UvozHandler) koteZaLetvu(letva string) (stara, nova float64, err error) {
	if h.koteLetve == nil {
		return 0, 0, nil
	}
	stara, nova, _, err = h.koteLetve(letva)
	if err != nil {
		log.Printf("uvoz profila: kote letve %s se ne daju pročitati: %v", letva, err)
		return 0, 0, errors.New(porukaCitanjaLetve)
	}
	return stara, nova, nil
}

// smije javlja smije li osoba uopće otvoriti uvoz: globalni administrator
// smije, a administrator područja samo ako mu je barem jedna letva dostupna.
func (h *UvozHandler) smije(d UvozPageData) bool {
	if d.Permissions == nil {
		return false
	}
	if d.Permissions.IsGlobalAdmin {
		return true
	}
	return len(d.Letve) > 0
}

// smijeZa javlja smije li osoba dirati baš tu letvu. Ovo je provjera koja
// štiti upis; smije() samo otvara stranicu.
func (h *UvozHandler) smijeZa(perms *models.UserPermissions, letva string) (bool, error) {
	if perms == nil {
		return false, nil
	}
	if perms.IsGlobalAdmin {
		return true, nil
	}
	if h.smijeLetvu == nil || strings.TrimSpace(letva) == "" {
		return false, nil
	}
	return h.smijeLetvu(perms, letva)
}

// samoGlobalni čuva zahvate nad cijelom arhivom — izdavanje paketa, ulaganje
// očitanja, uklanjanje sirotana. Oni nisu vezani uz jednu letvu, pa ih doseg
// po dionici ne može ograničiti.
func (h *UvozHandler) samoGlobalni(d UvozPageData) bool {
	return d.Permissions != nil && d.Permissions.IsGlobalAdmin
}

func (h *UvozHandler) pisi(w http.ResponseWriter, d UvozPageData) {
	if err := h.tmpl.ExecuteTemplate(w, "uvoz_niza.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ShowUvoz prikazuje prazna vrata: odabir datoteke.
func (h *UvozHandler) ShowUvoz(w http.ResponseWriter, r *http.Request) {
	d := h.pageData(r)
	if !h.dopustenPristup(w, d, "Podatke u arhivu unosi administrator") {
		return
	}
	if d.PodaciDir == "" {
		d.ErrorMessage = "Ovo računalo nema stablo s izvornim datotekama, pa se u arhivu ne može unositi — " +
			"arhiva mu stiže paketom."
	}
	h.pogledajPosao(&d, r)
	h.pisi(w, d)
}

// pogledajPosao puni stranicu onim što posao javlja. Posao koji još traje daje
// samo svoj broj — traku crta preglednik; gotov posao daje ispis i ishod.
func (h *UvozHandler) pogledajPosao(d *UvozPageData, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("posao"))
	if id == "" || h.poslovi == nil || d.CurrentUser == nil {
		return
	}
	p, ima := h.poslovi.Nadi(id, d.CurrentUser.ID.String())
	if !ima {
		return
	}
	if p.Traje() {
		d.PosaoID, d.PosaoNaziv = p.ID, p.Naziv
		return
	}
	d.Dnevnik = p.Dnevnik()
	if g := p.Greska(); g != "" {
		d.ErrorMessage = p.Naziv + " nije uspjela: " + g
	} else {
		d.SuccessMessage = p.Stanje().Sazetak
	}
	switch plod := p.Plod().(type) {
	case *ishodUvoza:
		d.Cekaizvor = plod.Cekaizvor
		d.Sirotani = plod.Sirotani
		d.Izdanja, d.IzdanjeLetva = plod.Izdanja, plod.Letva
	case *arhiva.IzvjestajIzdanja:
		d.Izdanja = plod
		if len(plod.Redci) == 1 {
			d.IzdanjeLetva = plod.Redci[0].Letva
		}
	}
}

// PregledUvoza čita odabranu datoteku i pokazuje što je u njoj. Ništa se ne
// upisuje: datoteka čeka potvrdu pola sata.
func (h *UvozHandler) PregledUvoza(w http.ResponseWriter, r *http.Request) {
	d := h.pageData(r)
	if !h.dopustenPristup(w, d, "Podatke u arhivu unosi administrator") {
		return
	}
	if err := r.ParseMultipartForm(najveciUvoz); err != nil {
		d.ErrorMessage = "datoteka se nije dala pročitati: " + err.Error()
		h.pisi(w, d)
		return
	}
	f, hdr, err := r.FormFile("datoteka")
	if err != nil {
		d.ErrorMessage = "Nije odabrana datoteka."
		h.pisi(w, d)
		return
	}
	defer f.Close()
	if hdr.Size > najveciUvoz {
		d.ErrorMessage = fmt.Sprintf("Datoteka je %d MB, a granica je %d MB.", hdr.Size>>20, najveciUvoz>>20)
		h.pisi(w, d)
		return
	}
	sadrzaj, err := procitajDatoteku(f, najveciUvoz)
	if err != nil {
		d.ErrorMessage = "datoteka se nije dala pročitati: " + err.Error()
		h.pisi(w, d)
		return
	}

	d.Ime = hdr.Filename
	if err := h.popuniPregled(&d, hdr.Filename, sadrzaj, r); err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	d.Id = novIdUvoza()
	korisnik := ""
	if d.CurrentUser != nil {
		korisnik = d.CurrentUser.ID.String()
	}
	uvozi.spremi(d.Id, hdr.Filename, sadrzaj, korisnik)
	h.pisi(w, d)
}

// popuniPregled slaže sve što čovjek treba vidjeti prije potvrde.
func (h *UvozHandler) popuniPregled(d *UvozPageData, ime string, sadrzaj []byte, r *http.Request) error {
	p, tijelo, err := pogodi(ime, sadrzaj)
	if err != nil {
		return err
	}
	d.Pogodak = p
	if p.StupacVrijeme < 0 {
		return fmt.Errorf("ni u jednom stupcu se ne čita vrijeme — provjeri je li ovo tablica s očitanjima")
	}
	if p.StupacVrijednost < 0 {
		return fmt.Errorf("nađen je stupac s vremenom, ali nijedan s brojevima")
	}

	d.Prijedlg = prijedlogIzNaziva(ime, d.SlivZa)
	d.Prijedlg.StupacVrijeme, d.Prijedlg.StupacVrijednost = p.StupacVrijeme, p.StupacVrijednost
	if d.Prijedlg.Zona == "" {
		d.Prijedlg.Zona = arhiva.Zone[0]
	}
	// Prijedlog se prepisuje onim što je čovjek već ispravio, kad se pregled
	// osvježava s promijenjenim izborom.
	primiIzObrasca(&d.Prijedlg, r)
	d.Prijedlg.Vrsta = cmp.Or(d.Prijedlg.Vrsta, predlozenaVrsta(tijelo, d.Prijedlg))
	slivIzStabla(&d.Prijedlg, d.SlivZa)

	// Čija je letva, zna se tek ovdje — prije toga je datoteka samo hrpa
	// bajtova. Zato provjera stoji na ovom jednom mjestu kroz koje prolaze
	// svi: i pregled, i osvježavanje, i upis. Rukovatelj koji je zaboravi
	// dodati kod sebe ostaje pokriven.
	// Uz pravo se gleda i je li se stablo dalo pročitati (smijePrijedlog).
	if err := h.smijePrijedlog(d); err != nil {
		return err
	}

	redci, preskoceno, err := pretvori(tijelo, d.Prijedlg)
	if err != nil {
		return err
	}
	d.Redaka, d.Preskoc, d.Vrijednosti = len(redci), preskoceno, opisVrijednosti(redci)
	if len(redci) == 0 {
		return fmt.Errorf("nijedan redak se nije dao pročitati kao vrijeme i vrijednost")
	}
	d.Od = redci[0].Vrijeme.In(models.Zagreb).Format("02.01.2006.")
	d.Do = redci[len(redci)-1].Vrijeme.In(models.Zagreb).Format("02.01.2006.")
	d.Najmanje, d.Najvise = redci[0].Vrijednost, redci[0].Vrijednost
	for _, x := range redci {
		if x.Vrijednost < d.Najmanje {
			d.Najmanje = x.Vrijednost
		}
		if x.Vrijednost > d.Najvise {
			d.Najvise = x.Vrijednost
		}
	}
	d.Zatecen = zateceno(d.PodaciDir, d.Prijedlg, redci)
	if d.Prijedlg.Nacin == "" {
		// Dopuna je zadano jer ne može ništa odnijeti. Zamjena se bira kad je
		// staro krivo, a tad čovjek vidi koliko toga baca.
		d.Prijedlg.Nacin = "dopuni"
	}
	return nil
}

// ZatecenNiz je ono što niz već ima u stablu. Postoji zato što upis briše
// stariju datoteku istog niza — inače bi gradnja obje pročitala kao dodatne
// godine — pa datoteka koja pokriva uže razdoblje tiho odnese ostatak.
//
// Na Dalju je to bilo 36.477 satnih vrijednosti iz 1986.–2004., među njima i
// poplava 2006.: novi izvoz iz HIS2000 počinjao je 2005., a stara datoteka
// 1986. Nitko to ne bi primijetio dok netko ne zatraži staru poplavu.
type ZatecenNiz struct {
	Redaka   int
	Od, Do   string
	IzvanNov int    // koliko zatečenih vrijednosti nova datoteka uopće ne pokriva
	OdIzvan  string // razdoblje koje bi zamjena odnijela
	DoIzvan  string
	// Greska kaže zašto se zatečeni niz ne da pročitati do kraja. Dopuna ga
	// tada odbije, pa čovjek mora vidjeti i razlog i mogućnost zamjene.
	Greska string
}

// zateceno gleda što niz već ima i koliko bi toga zamjena odnijela.
func zateceno(koren string, u UvozNiza, novi []arhiva.Redak) *ZatecenNiz {
	if koren == "" || len(novi) == 0 {
		return nil
	}
	stare, err := arhiva.PostojeciRedci(koren, u.Sliv, u.Letva, u.Izvor, u.Velicina, u.Vrsta)
	if err != nil {
		return &ZatecenNiz{Greska: err.Error()}
	}
	if len(stare) == 0 {
		return nil
	}
	imaNovi := make(map[int64]bool, len(novi))
	odNov, doNov := novi[0].Vrijeme, novi[0].Vrijeme
	for _, r := range novi {
		imaNovi[r.Vrijeme.Unix()] = true
		if r.Vrijeme.Before(odNov) {
			odNov = r.Vrijeme
		}
		if r.Vrijeme.After(doNov) {
			doNov = r.Vrijeme
		}
	}
	z := &ZatecenNiz{Redaka: len(stare)}
	od, do := stare[0].Vrijeme, stare[0].Vrijeme
	var odIzvan, doIzvan time.Time
	for _, r := range stare {
		if r.Vrijeme.Before(od) {
			od = r.Vrijeme
		}
		if r.Vrijeme.After(do) {
			do = r.Vrijeme
		}
		if imaNovi[r.Vrijeme.Unix()] {
			continue
		}
		z.IzvanNov++
		if odIzvan.IsZero() || r.Vrijeme.Before(odIzvan) {
			odIzvan = r.Vrijeme
		}
		if r.Vrijeme.After(doIzvan) {
			doIzvan = r.Vrijeme
		}
	}
	dan := func(t time.Time) string { return t.In(models.Zagreb).Format("02.01.2006.") }
	z.Od, z.Do = dan(od), dan(do)
	if z.IzvanNov > 0 {
		z.OdIzvan, z.DoIzvan = dan(odIzvan), dan(doIzvan)
	}
	return z
}

// prijedlogIzNaziva čita ono što naziv već kazuje. Datoteka koja dolazi iz
// naše arhive nosi sve u imenu, pa se onda ne mora ništa upisivati.
func prijedlogIzNaziva(ime string, slivZa map[string]string) UvozNiza {
	var u UvozNiza
	osnova := strings.TrimSuffix(strings.TrimSuffix(ime, ".csv"), ".CSV")
	osnova = strings.TrimSuffix(strings.TrimSuffix(osnova, ".xlsx"), ".XLSX")
	dj := strings.Split(osnova, "_")
	if len(dj) >= 4 {
		u.Letva, u.Izvor, u.Velicina, u.Vrsta = dj[0], dj[1], dj[2], dj[3]
		if err := arhiva.ProvjeriDjelove(u.Letva, u.Izvor, u.Velicina, u.Vrsta); err != nil {
			u = UvozNiza{Letva: dj[0], Izvor: dj[1]}
		}
	}
	if s, ima := slivZa[u.Letva]; ima {
		u.Sliv = s
	}
	return u
}

// slivIzStabla daje prijedlogu sliv postojeće letve iz stabla i kad je letvu
// upisao čovjek u obrazac, a ne naziv datoteke. Postojeća letva ostaje u svom
// slivu i kad je u obrascu upisan drugi; upisani sliv vrijedi samo za novu.
func slivIzStabla(u *UvozNiza, slivZa map[string]string) {
	u.Sliv = slivLetve(u.Letva, u.Sliv, slivZa)
}

func primiIzObrasca(u *UvozNiza, r *http.Request) {
	if r == nil {
		return
	}
	set := func(cilj *string, polje string) {
		if v := strings.TrimSpace(r.FormValue(polje)); v != "" {
			*cilj = v
		}
	}
	set(&u.Sliv, "sliv")
	set(&u.Letva, "letva")
	set(&u.Izvor, "izvor")
	set(&u.Velicina, "velicina")
	set(&u.Vrsta, "vrsta")
	set(&u.Zona, "zona")
	set(&u.Nacin, "nacin")
	if v, err := strconv.Atoi(r.FormValue("stupac_vrijeme")); err == nil && v >= 0 {
		u.StupacVrijeme = v
	}
	if v, err := strconv.Atoi(r.FormValue("stupac_vrijednost")); err == nil && v >= 0 {
		u.StupacVrijednost = v
	}
}

// Zatecen javlja samo ono što stranica treba o zatečenom nizu, bez ponovnog
// učitavanja stranice.
//
// Naziv datoteke rijetko kaže kojoj letvi pripada — HIS2000 izvozi "satni.csv"
// — pa čovjek letvu, izvor i vrstu upisuje rukom. Dok to ne stigne ovamo,
// poslužitelj ne zna koji niz gleda i ne može reći što taj niz već ima ni što
// bi zamjena odnijela. Prije se to vidjelo tek nakon klika na "Osvježi
// pregled", pa se moglo i ne vidjeti.
func (h *UvozHandler) Zatecen(w http.ResponseWriter, r *http.Request) {
	d := h.pageData(r)
	if !h.dopustenPristup(w, d, "Podatke u arhivu unosi administrator") {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	korisnik := ""
	if d.CurrentUser != nil {
		korisnik = d.CurrentUser.ID.String()
	}
	ceka, ima := uvozi.uzmi(r.FormValue("id"), korisnik)
	if !ima {
		// Odabir je istekao; stranica onda samo ne pokaže okvir.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		return
	}
	if err := h.popuniPregled(&d, ceka.ime, ceka.sadrzaj, r); err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := h.tmpl.ExecuteTemplate(w, "zatecen-niz", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// PonoviPregled preračunava pregled s onim što je čovjek u međuvremenu
// ispravio — drugi stupac, druga zona — bez ponovnog odabira datoteke.
func (h *UvozHandler) PonoviPregled(w http.ResponseWriter, r *http.Request) {
	d := h.pageData(r)
	if !h.dopustenPristup(w, d, "Podatke u arhivu unosi administrator") {
		return
	}
	if err := r.ParseForm(); err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	korisnik := ""
	if d.CurrentUser != nil {
		korisnik = d.CurrentUser.ID.String()
	}
	id := r.FormValue("id")
	ceka, ima := uvozi.uzmi(id, korisnik)
	if !ima {
		d.ErrorMessage = "Odabir je istekao ili više ne postoji. Odaberi datoteku ponovno."
		h.pisi(w, d)
		return
	}
	d.Id, d.Ime = id, ceka.ime
	if err := h.popuniPregled(&d, ceka.ime, ceka.sadrzaj, r); err != nil {
		d.ErrorMessage = err.Error()
	}
	h.pisi(w, d)
}

// redciPotvrdjenog ponovno čita odabranu datoteku i pretvara je kako je
// potvrđeno na pregledu.
func redciPotvrdjenog(ime string, sadrzaj []byte, u UvozNiza) ([]arhiva.Redak, error) {
	_, tijelo, err := pogodi(ime, sadrzaj)
	if err != nil {
		return nil, err
	}
	redci, _, err := pretvori(tijelo, u)
	return redci, err
}

// UpisiUvoz zapisuje potvrđeni niz u stablo i gradi tu letvu iznova.
func (h *UvozHandler) UpisiUvoz(w http.ResponseWriter, r *http.Request) {
	d := h.pageData(r)
	if !h.dopustenPristup(w, d, "Podatke u arhivu unosi administrator") {
		return
	}
	if err := r.ParseForm(); err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	korisnik := ""
	if d.CurrentUser != nil {
		korisnik = d.CurrentUser.ID.String()
	}
	id := r.FormValue("id")
	ceka, ima := uvozi.uzmi(id, korisnik)
	if !ima {
		d.ErrorMessage = "Odabir je istekao ili više ne postoji. Odaberi datoteku ponovno."
		h.pisi(w, d)
		return
	}

	d.Id, d.Ime = id, ceka.ime
	if err := h.popuniPregled(&d, ceka.ime, ceka.sadrzaj, r); err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	u := d.Prijedlg
	// Pravo na letvu provjerava popuniPregled čim se letva zna, pa i za upis.
	// Prazna letva ondje prolazi jer još nema čiju provjeriti, a ovdje je
	// odbija ProvjeriDjelove.
	if err := arhiva.ProvjeriDjelove(u.Letva, u.Izvor, u.Velicina, u.Vrsta); err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	if u.Sliv == "" {
		d.ErrorMessage = "Nije zadan sliv — nova letva mora doći sa slivom, inače nema gdje stati."
		h.pisi(w, d)
		return
	}

	redci, err := redciPotvrdjenog(ceka.ime, ceka.sadrzaj, u)
	if err != nil {
		d.ErrorMessage = err.Error()
		h.pisi(w, d)
		return
	}
	// Dopuna zadržava ono što niz već ima; zamjena ga baca. Upisi briše
	// stariju datoteku istog niza, pa datoteka koja pokriva uže razdoblje pri
	// zamjeni odnese ostatak — zato je dopuna zadano. Stari niz koji se nije
	// dao maknuti ne zaustavlja gradnju: upozorenje ide u dnevnik posla.
	upis := arhiva.Dopuni
	if u.Nacin == "zamijeni" {
		upis = arhiva.Upisi
	}
	var ostatak strings.Builder
	put, err := upis(h.podaciDir(), u.Sliv, u.Letva, u.Izvor, u.Velicina, u.Vrsta, redci)
	if err = arhiva.JaviOstatak(err, &ostatak); err != nil {
		d.ErrorMessage = "upis nije uspio: " + err.Error()
		h.pisi(w, d)
		return
	}
	uvozi.makni(id)

	// Gradnja ide odmah, jer datoteka koja leži u stablu a nije ušla u arhivu
	// nigdje se ne vidi — a čovjek bi mislio da je posao gotov. Ide u pozadinu:
	// velika letva se gradi minutama, a dotad je preglednik stajao na bijelom
	// jer je poslužitelj bio zauzet baš tim poslom i nije imao odakle javiti
	// gdje je.
	d = h.pageData(r)
	p := h.poslovi.Pokreni("Izgradnja letve "+u.Letva, korisnik,
		"/administracija/uvoz-niza?posao={id}", func(p *poslovi.Posao) error {
			fmt.Fprint(p, ostatak.String())
			izvj, err := h.izgradiLetvu(u.Letva, p, zamjenaUvoza(u)...)
			if err != nil {
				return greskaGradnje(fmt.Errorf("datoteka je zapisana u %s, ali gradnja letve nije uspjela: %w", put, err), izvj.CijeliUKvar)
			}
			ishod := &ishodUvoza{Put: put, Letva: u.Letva, Sirotani: izvj.Sirotani}
			// Novi izvor ulazi isključen — to je namjerno, ali čovjek bi inače
			// mislio da je posao gotov, a podaci bi ležali u arhivi i nigdje se
			// ne bi vidjeli. Pita se tek sad: gradnja je ta koja novi izvor
			// upisuje na popis.
			if !h.izvorUlaziUSpoj(u.Izvor) {
				ishod.Cekaizvor = u.Izvor
			}
			// Odmah se gleda i bi li ova letva dobila novo izdanje. Probno
			// sastavljanje jedne letve traje djelić sekunde, a čovjeku odgovara
			// na pitanje zbog kojeg je i došao: je li se arhiva promijenila.
			if h.izdavanjeRadi() {
				p.Korak("gledam bi li se izdanje promijenilo", 0, 0)
				if iz, err := h.izdaj(u.Letva, true, io.Discard); err == nil {
					ishod.Izdanja = &iz
				} else {
					fmt.Fprintf(p, "\nizdanje se nije dalo provjeriti: %v\n", err)
				}
			}
			p.Zavrsi(fmt.Sprintf("Zapisano u %s; %s je ponovno izgrađena.", put, u.Letva)+CijeliUKvarRijecima(izvj.CijeliUKvar), ishod)
			return nil
		})
	d.PosaoID, d.PosaoNaziv = p.ID, p.Naziv
	h.pisi(w, d)
}

// ishodUvoza je ono što gradnja ostavi stranici: kamo je zapisano, čeka li
// koji izvor da ga se uključi, i bi li letva dobila novo izdanje.
type ishodUvoza struct {
	Put       string
	Letva     string
	Cekaizvor string
	Sirotani  []arhiva.Sirotan
	Izdanja   *arhiva.IzvjestajIzdanja
}

// ProvjeriIzdanja sastavlja pakete nasuho: ništa se ne zapisuje, a vidi se
// koja bi letva dobila novo izdanje i zašto.
func (h *UvozHandler) ProvjeriIzdanja(w http.ResponseWriter, r *http.Request) {
	h.izdavanje(w, r, true)
}

// Izdaj zapisuje nove pakete i osvježava katalog.
func (h *UvozHandler) Izdaj(w http.ResponseWriter, r *http.Request) {
	h.izdavanje(w, r, false)
}

func (h *UvozHandler) izdavanje(w http.ResponseWriter, r *http.Request, probno bool) {
	d := h.pageData(r)
	if !h.samoGlobalni(d) {
		http.Error(w, "Arhivu izdaje globalni administrator", http.StatusForbidden)
		return
	}
	if !h.izdavanjeRadi() {
		d.ErrorMessage = "Ovo računalo ne izdaje arhivu — nije mu zadana mapa u koju bi izdavalo."
		h.pisi(w, d)
		return
	}
	letva := strings.TrimSpace(r.FormValue("letva"))
	korisnik := ""
	if d.CurrentUser != nil {
		korisnik = d.CurrentUser.ID.String()
	}

	naziv := "Izdavanje cijele arhive"
	if letva != "" {
		naziv = "Izdavanje letve " + letva
	}
	if probno {
		naziv = "Provjera izdanja"
		if letva != "" {
			naziv += " — " + letva
		}
	}
	p := h.poslovi.Pokreni(naziv, korisnik, "/administracija/uvoz-niza?posao={id}",
		func(p *poslovi.Posao) error {
			iz, err := h.izdaj(letva, probno, p)
			if err != nil {
				return err
			}
			p.Zavrsi(sazetakIzdanja(iz), &iz)
			return nil
		})
	d.PosaoID, d.PosaoNaziv = p.ID, p.Naziv
	h.pisi(w, d)
}

// sazetakIzdanja je jedna rečenica o tome što se dogodilo.
func sazetakIzdanja(iz arhiva.IzvjestajIzdanja) string {
	if iz.Probno {
		if iz.Promijenjenih == 0 {
			return "Ništa se nije promijenilo — nema što izdati."
		}
		return fmt.Sprintf("%d %s novo izdanje; %d %s.",
			iz.Promijenjenih, models.UzBrojHR(iz.Promijenjenih, "letva bi dobila", "letve bi dobile", "letvi bi dobilo"),
			iz.Istih, istihLetvi(iz.Istih))
	}
	if iz.Promijenjenih == 0 {
		return "Katalog je osvježen; nijedna letva nije trebala novo izdanje."
	}
	return fmt.Sprintf("%d %s novo izdanje u %s; %d %s.",
		iz.Promijenjenih, models.UzBrojHR(iz.Promijenjenih, "letva je dobila", "letve su dobile", "letvi je dobilo"),
		iz.Mapa, iz.Istih, istihLetvi(iz.Istih))
}

// istihLetvi je glagol uz broj letava kojima se izdanje nije promijenilo
func istihLetvi(n int) string {
	return models.UzBrojHR(n, "je nepromijenjena", "su nepromijenjene", "je nepromijenjeno")
}

func novIdUvoza() string {
	return strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.Itoa(os.Getpid())
}
