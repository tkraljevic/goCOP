package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/potpis"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/weather"
)

// Vodočuvarski dnevnik: dnevni listovi, kao papirna knjiga

type VodocuvarHandler struct {
	svc                 func() *service.VodocuvarService
	users               *service.UserService
	org                 func() *repository.OrgRepository // registar organizacije, spojen poslije pokretanja
	geokoder            *weather.Geokoder
	poslovi             *poslovi.Registar
	tmplPopis, tmplList *template.Template
	tmplKalendar        *template.Template
	tmplPosao           *template.Template
	karta               func() KartaPostavke                                         // izvor pločica za karte obuhvata
	potpisSlika         func(ctx context.Context, userID string) *models.PotpisSlika // sken potpisa, za ispis
	potpis              func() *service.PotpisService                                // elektronički potpisi; prazno bez servisa
	opcije              func(ctx context.Context) models.Opcije                      // opće opcije (simulacija ključa)
	otvaranje           *oznakeOtvaranja                                             // potpisani trenutak otvaranja obrasca lista
	slazePDF            sync.Map                                                     // brave listova kojima nastaje PDF (zakljucajList)
}

// SetOpcije daje rukovatelju čitanje općih opcija
func (h *VodocuvarHandler) SetOpcije(f func(ctx context.Context) models.Opcije) { h.opcije = f }

// SetPotpis daje rukovatelju servis elektroničkih potpisa
func (h *VodocuvarHandler) SetPotpis(f func() *service.PotpisService) { h.potpis = f }

// SetPotpisSlika daje rukovatelju izvor skeniranih potpisa za ispis listova
func (h *VodocuvarHandler) SetPotpisSlika(f func(ctx context.Context, userID string) *models.PotpisSlika) {
	h.potpisSlika = f
}

// otisakPotpisnika je sken potpisa osobe koja list upravo potpisuje, za
// izvornik: sken ide samo u izvornik, u trenutku potpisa, a ispisi i knjiga
// crtaju se bez njega. Tuđim očima i uz simulirani ključ sken se ne crta.
func (h *VodocuvarHandler) otisakPotpisnika(ctx context.Context, userID string, p *potpis.Potpisnik) models.OtisciLista {
	o := models.OtisciLista{}
	viewing, _ := ctx.Value(contextKeyViewing).(bool)
	if h.potpisSlika == nil || userID == "" || viewing || (p != nil && p.Simulacija) {
		return o
	}
	o[userID] = h.potpisSlika(ctx, userID)
	return o
}

func NewVodocuvarHandler(svc func() *service.VodocuvarService, users *service.UserService, org func() *repository.OrgRepository, popis, list *template.Template) *VodocuvarHandler {
	if org == nil {
		org = func() *repository.OrgRepository { return nil }
	}
	return &VodocuvarHandler{svc: svc, users: users, org: org, geokoder: &weather.Geokoder{}, tmplPopis: popis, tmplList: list,
		otvaranje: noveOznakeOtvaranja()}
}

// SetPoslovi daje rukovatelju registar poslova i predložak stranice s trakom napretka
func (h *VodocuvarHandler) SetPoslovi(p *poslovi.Registar, t *template.Template) {
	h.poslovi, h.tmplPosao = p, t
}

// SetGeokoder daje rukovatelju drugi geokoder (za testove)
func (h *VodocuvarHandler) SetGeokoder(g *weather.Geokoder) { h.geokoder = g }

// KnjigaVodocuvara su listovi jednog vodočuvara, jer svaki ima svoju knjigu
type KnjigaVodocuvara struct {
	UserID  string
	Ime     string
	AreaID  int
	Listovi []models.VodocuvarskiList
	Cekaju  int              // predani, a neovjereni
	Zadaci  []models.Zadatak // otvoreni zadaci koji čekaju vodočuvara
	// Mjeseci dijele godinu na mjesece: knjiga zna imati stotine listova, a
	// odjednom se gleda jedan mjesec
	Mjeseci   []MjesecKnjige
	Preneseni int // listovi iz ranije evidencije, bez potpisa i broja
	// SmijeUpisati: osoba smije upisati bilješku u ovu knjigu (obrazac
	// „Upiši” uz knjigu)
	SmijeUpisati bool
	// OznakaUpisa je jednokratna oznaka obrasca bilješke uz ovu knjigu
	OznakaUpisa OznakaObrasca
	// IstiBrojevi su listovi ove knjige koji nose isti redni broj, za osobu
	// koja knjigu vodi ili ovjerava
	IstiBrojevi []service.IstiBrojLista
}

// MjesecKnjige je jedan mjesec knjige, s listovima tog mjeseca
type MjesecKnjige struct {
	Mjesec    time.Time
	Listovi   []models.VodocuvarskiList
	Cekaju    int
	Preneseni int
	Otvoren   bool // najnoviji mjesec je otvoren, ostali sklopljeni
}

// VodocuvarPageData je stranica popisa ili jednog lista
type VodocuvarPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions
	ActiveNav   string
	ViewAsBanner
	SuccessMessage string
	ErrorMessage   string

	VodiDnevnik bool
	Godina      int
	Godine      []int
	Moji        []models.VodocuvarskiList
	Tudji       []models.VodocuvarskiList
	Knjige      []KnjigaVodocuvara // tuđi listovi po vodočuvaru
	Podrucja    []models.Area
	Sektori     []models.Sector
	Filtar      repository.FiltarListova
	// što se nije dalo pročitati (javiNeprocitano)
	MojiNisuProcitani, TudjiNisuProcitani, SektoriNisuProcitani, PodrucjaNisuProcitana, VodocuvariNisuProcitani bool
	// ZadatakNeprovjerljiv: stanje obrane ili popis dionica nisu se dali pročitati,
	// pa se ne zna smije li rukovoditelj dionice zadati zadatak
	ZadatakNeprovjerljiv bool
	// Neprocitano je što još piše o tome što se nije pročitalo (nijeProcitano)
	Neprocitano []string
	// Stari: osobi je zaduženje prestalo, pa joj je otvoren samo ovaj
	// nepredani list, a ne i knjiga (vodocuvar_stari.go)
	Stari bool
	// Ceka sužava knjige na listove koji nešto čekaju (cekaOvjeru…); prazno
	// kad su svi. SveGodine: ti listovi su iz svih godina, a Godina je tekuća
	Ceka        string
	SveGodine   bool
	MojiMjeseci []MjesecKnjige // vlastiti listovi po mjesecima
	SamoMoj     bool           // vodočuvar bez tuđih knjiga: zaslon bez filtara
	Danas       string
	NajdaljeDan string // zadnji dan za koji se list priprema unaprijed (30 dana)
	// Knjiga odabrane godine, a na stranici lista godine lista: Arhivirana je
	// zaključena, a UPredaji je knjiga prošle godine čiji se nepredani listovi
	// još smiju predati do RokKnjige, npr. „15. siječnja 2027.”
	Arhivirana bool
	UPredaji   bool
	RokKnjige  string
	// Dvostruki su dani s više dnevnih listova istog vodočuvara, za
	// rukovoditelja branjenog područja i administratora; Dvojnici su uz
	// predan list brojevi drugih predanih listova istog dana
	Dvostruki       []service.DvostrukiDan
	Dvojnici        map[string][]int
	MojiIstiBrojevi []service.IstiBrojLista // listovi s istim brojem u vlastitoj knjizi
	// Nepredani su vlastiti listovi koje vodočuvar nije potpisao i predao,
	// a dan im je prošao; nil kad ih nema
	Nepredani *UpozorenjeNepredanih

	// rečenica o zadacima bez upisanog odgovora: stoji na jednom od dva mjesta
	ObjasnjenjeNaVrhu    string
	ObjasnjenjeUZadacima string

	Vodocuvari    []models.User    // kojima osoba smije zadavati zadatke
	ZadaciOsobe   []models.Zadatak // zadaci vodočuvara čiji je list otvoren
	List          *models.VodocuvarskiList
	Moj           bool
	ImaKljuc      bool             // osoba ima potpisni ključ, pa predaja i ovjera traže lozinku
	Simulacija    bool             // tuđim očima uz opciju: potpisuje se simuliranim ključem, bez lozinke
	Izvornik      potpisiIzvornika // potpisi u potpisanom PDF-u lista
	SmijeOvjeriti bool
	// OvjeraCekaIzvornik: osoba bi list smjela ovjeriti, ali izvornik
	// predaje nije na ovom računalu (Izvornik.NijeOvdje)
	OvjeraCekaIzvornik bool
	// OvjeraUmjesto: osoba list ovjerava umjesto rukovoditelja branjenog
	// područja, pa obrazac traži potvrdu (OvjeravaUmjesto)
	OvjeraUmjesto   bool
	SmijeParafirati bool
	SmijeUpisati    bool // bilješka na tuđi list
	// UpisNaredba: upis osobe na ovaj list stoji pod naredbama, jer ga smije
	// parafirati; inače je bilješka pod posebnim zapažanjima
	UpisNaredba       bool
	Parafirao         bool
	Podrucje          *models.Area
	DrugiPredani      []models.VodocuvarskiList // drugi predani listovi istog dana: dvostruki list
	DrugiSIstimBrojem []models.VodocuvarskiList // drugi listovi iste knjige s istim rednim brojem
	// Otvoreno je potpisani trenutak otvaranja obrasca za list koji još ne
	// postoji (oznakeOtvaranja)
	Otvoreno string
	// Vracen: spremanje ili predaja nije uspjela, pa stranica vraća obrazac sa
	// svime što je upisano (vratiObrazac)
	Vracen bool
	// Napisano je polje obrasca lista (napisanoNaListu). Zatecen je list kakav
	// je spremljen u međuvremenu, kad ga spremanje nije prepisalo.
	Napisano string
	Zatecen  *models.VodocuvarskiList
	// OznakaObrasca je jednokratna oznaka obrasca zadatka (oznaka_obrasca.go)
	OznakaObrasca OznakaObrasca
}

// stanjeKnjige upisuje je li knjiga godine zaključena i do kada se u nju
// predaje
func (d *VodocuvarPageData) stanjeKnjige(s *service.VodocuvarService, godina int) {
	d.Arhivirana, d.UPredaji, d.RokKnjige = s.Arhivirana(godina), s.ProslaUPredaji(godina), service.RokKnjigeTekst(godina)
}

func (h *VodocuvarHandler) base(r *http.Request) (*models.User, *models.UserPermissions, VodocuvarPageData) {
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	q := r.URL.Query()
	d := VodocuvarPageData{CurrentUser: u, Permissions: perms, ActiveNav: "journals", ViewAsBanner: viewBanner(r),
		SuccessMessage: q.Get("success"), ErrorMessage: q.Get("error"), Danas: time.Now().In(models.Zagreb).Format("2006-01-02"),
		NajdaljeDan: time.Now().In(models.Zagreb).AddDate(0, 0, models.NajdaljePlaniranje).Format("2006-01-02"), OznakaObrasca: novaOznakaObrasca(r)}
	if u != nil {
		// osoba iz prijave već nosi dužnosti: kad se ne da ponovno pročitati,
		// vodočuvaru ne smije nestati njegov dnevnik
		d.VodiDnevnik = service.VodiDnevnik(u)
		if cijeli, err := h.users.GetUserByID(u.ID); err == nil && cijeli != nil {
			d.VodiDnevnik = service.VodiDnevnik(cijeli)
			d.CurrentUser = cijeli
		}
	}
	var err error
	if d.Sektori, err = h.users.ListSectors(); err != nil {
		d.SektoriNisuProcitani = true
		log.Printf("filtar sektori: %v", err)
	}
	return d.CurrentUser, perms, d
}

// pristup zatvara dnevnike onima koji u njih ne gledaju: strojar, rukovatelj,
// terenski radnik, skladištar i poslovođa izvođača dobiju obavijest, ne popis
func (h *VodocuvarHandler) pristup(w http.ResponseWriter, u *models.User) bool {
	if u == nil || u.VidiVodocuvarskiDnevnik() {
		return true
	}
	http.Error(w, "Vodočuvarski dnevnik vode vodočuvari, a čitaju ga rukovoditelji, ovlaštenici, uprava i dežurni operater; strojari, rukovatelji i skladištari imaju svoje dnevnike, a izvođači dnevnike usluga.", http.StatusForbidden)
	return false
}

func (h *VodocuvarHandler) service(w http.ResponseWriter) *service.VodocuvarService {
	s := h.svc()
	if s == nil {
		http.Error(w, "vodočuvarski dnevnik nije spreman", http.StatusServiceUnavailable)
	}
	return s
}

// ShowPopis prikazuje moj dnevnik i listove vodočuvara koje smijem vidjeti
func (h *VodocuvarHandler) ShowPopis(w http.ResponseWriter, r *http.Request) {
	u, perms, d := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	if !h.pristup(w, u) {
		return
	}
	d.izborPopisa(r.URL.Query(), u)
	// godine idu do najstarijeg lista koji čvor ima, a ne do proizvoljne
	// granice: prijenosom starije evidencije knjige sežu unatrag
	d.Godine = godineKnjiga(time.Now(), h.najstarijaGodina(r.Context()))
	d.stanjeKnjige(s, d.Godina)
	d.procitajMoje(r.Context(), s, u)
	d.procitajPodrucja(h.users)
	d.procitajTudje(r.Context(), s, perms)
	// obrazac bilješke uz knjigu nudi današnji dan, pa se pokazuje po
	// današnjem pravu, a ne po najnovijem listu u knjizi
	zaBiljesku := d.procitajVodocuvare(r.Context(), s, perms)
	smijeUpisati := poIdentitetu(zaBiljesku)
	// po vodočuvaru: svaki ima svoju knjigu
	poOsobi := map[string]*KnjigaVodocuvara{}
	for _, l := range d.Tudji {
		k := poOsobi[l.UserID]
		if k == nil {
			k = &KnjigaVodocuvara{UserID: l.UserID, Ime: l.Ime, AreaID: l.AreaID, SmijeUpisati: smijeUpisati[l.UserID]}
			poOsobi[l.UserID] = k
			d.Knjige = append(d.Knjige, *k)
		}
	}
	for i := range d.Knjige {
		for _, l := range d.Tudji {
			if l.UserID == d.Knjige[i].UserID {
				d.Knjige[i].Listovi = append(d.Knjige[i].Listovi, l)
				if l.Predan() && !l.Potvrden() {
					d.Knjige[i].Cekaju++
				}
				if l.Rekonstrukcija {
					d.Knjige[i].Preneseni++
				}
			}
		}
		d.Knjige[i].Mjeseci = poMjesecima(d.Knjige[i].Listovi)
	}
	// vodočuvari kojima se zadaje i oni u čije se knjige upisuje bilješka:
	// samo iz odabranog sektora i područja; tko prima bilješku ima svoju
	// knjigu i kad je još prazna
	for _, v := range uOdabiru(zaBiljesku, d.Filtar) {
		if v.ID.String() == u.ID.String() || poOsobi[v.ID.String()] != nil {
			continue
		}
		k := KnjigaVodocuvara{UserID: v.ID.String(), Ime: v.FullName, SmijeUpisati: true}
		if pd := v.PrimaryDuty(); pd != nil && pd.AreaID != nil {
			k.AreaID = *pd.AreaID
		}
		poOsobi[k.UserID] = &k
		d.Knjige = append(d.Knjige, k)
	}
	d.procitajOtvoreneZadatke(r.Context(), s)
	dodijeliOznakeUpisa(d.Knjige, d.OznakaObrasca.Potrosena)
	d.MojiMjeseci = poMjesecima(d.Moji)
	d.Nepredani = nepredaniZa(r.Context(), s, u, true)
	d.procitajDvostruke(r.Context(), s, perms)
	d.procitajIsteBrojeve(r.Context(), s, perms)
	// Vodočuvar koji ne vidi ničiji tuđi dnevnik i nikome ne zadaje zadatke
	// dobiva samo svoju knjigu: filtri i tuđe knjige mu ništa ne znače, a
	// svaki suvišan gumb je razlog manje da program uopće otvori.
	d.SamoMoj = d.jeSamoMoj()
	d.javiNeprocitano()
	if err := h.tmplPopis.ExecuteTemplate(w, "vodocuvar.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// jeSamoMoj javlja treba li stranica prikazati samo vlastitu knjigu vodočuvara
func (d *VodocuvarPageData) jeSamoMoj() bool {
	return d.VodiDnevnik && len(d.Knjige) == 0 && len(d.Vodocuvari) == 0 && !d.ZadatakNeprovjerljiv
}

// dodijeliOznakeUpisa svakoj knjizi daje vlastitu jednokratnu oznaku obrasca
// bilješke, uz potrošenu oznaku iz adrese
func dodijeliOznakeUpisa(knjige []KnjigaVodocuvara, potrosena string) {
	for i := range knjige {
		knjige[i].OznakaUpisa = OznakaObrasca{Vrijednost: uuid.NewString(), Potrosena: potrosena}
	}
}

// poIdentitetu je skup identifikatora osoba
func poIdentitetu(osobe []models.User) map[string]bool {
	out := make(map[string]bool, len(osobe))
	for _, u := range osobe {
		out[u.ID.String()] = true
	}
	return out
}

// uOdabiru ostavlja vodočuvare čije je glavno zaduženje, ili neko valjano
// zaduženje vodočuvara (npr. privremena ispomoć na drugom području), u
// odabranom sektoru i području; prazan izbor ne miče nikoga
func uOdabiru(svi []models.User, f repository.FiltarListova) []models.User {
	var out []models.User
	for _, v := range svi {
		if f.Sektor == "" && f.AreaID == 0 || uOdabiruZaduzenje(v.PrimaryDuty(), f) || imaVodocuvarskoUOdabiru(v, f) {
			out = append(out, v)
		}
	}
	return out
}

// godineKnjiga su godine koje popis nudi, od najnovije: od godine
// najdaljeg dana za koji se list smije pripremiti unaprijed (30 dana, pa od
// 2. prosinca i iduća godina, Odluke (8. 10. 2026.), pitanje 5) do
// najstarijeg lista na čvoru
func godineKnjiga(sad time.Time, najstarija int) []int {
	var out []int
	for g := sad.In(models.Zagreb).AddDate(0, 0, models.NajdaljePlaniranje).Year(); g >= najstarija; g-- {
		out = append(out, g)
	}
	return out
}

// imaVodocuvarskoUOdabiru javlja ima li osoba valjano zaduženje vodočuvara
// u odabranom sektoru i području
func imaVodocuvarskoUOdabiru(v models.User, f repository.FiltarListova) bool {
	for _, d := range models.VazecaZaduzenja(v.Duties, time.Now()) {
		if d.Role == models.RoleWaterGuard && uOdabiruZaduzenje(&d, f) {
			return true
		}
	}
	return false
}

// uOdabiruZaduzenje javlja je li zaduženje u odabranom sektoru i području
func uOdabiruZaduzenje(d *models.Duty, f repository.FiltarListova) bool {
	if d == nil {
		return false
	}
	if f.Sektor != "" && (d.SectorID == nil || *d.SectorID != f.Sektor) {
		return false
	}
	return f.AreaID <= 0 || d.AreaID != nil && *d.AreaID == f.AreaID
}

func danIzObrasca(s string) time.Time {
	if t, err := time.ParseInLocation("2006-01-02", s, models.Zagreb); err == nil {
		return t
	}
	n := time.Now().In(models.Zagreb)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, models.Zagreb)
}

// ShowDan prikazuje list za dan: postojeći ili novi, popunjen
func (h *VodocuvarHandler) ShowDan(w http.ResponseWriter, r *http.Request) {
	u, perms, d := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	// obrazac otvoren prije ponoći, a vraćen jer je prijava istekla, nosi
	// oznaku otvaranja, pa se list otvara na svoj dan
	dan, oznaka := danIzObrasca(r.URL.Query().Get("datum")), r.URL.Query().Get("otvoreno")
	otvoreno := h.otvaranje.otvoreno(oznaka, u.ID.String(), dan)
	l, err := s.PripremiOtvoren(r.Context(), u, dan, otvoreno)
	if err != nil {
		redirectWith(w, r, "/vodocuvar", "error", err.Error())
		return
	}
	if !otvoreno.IsZero() && l.ID == "" {
		d.Otvoreno = oznaka
	}
	h.prikazi(w, r, d, perms, l, true)
}

// ShowList prikazuje spremljeni list
func (h *VodocuvarHandler) ShowList(w http.ResponseWriter, r *http.Request) {
	u, perms, d := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	if !h.pristupListu(w, r, s, u) {
		return
	}
	l, err := s.Get(r.Context(), perms, r.PathValue("id"))
	if err != nil || l == nil {
		http.NotFound(w, r)
		return
	}
	h.prikazi(w, r, d, perms, l, l.UserID == u.ID.String())
}

// izvornikNaStranici puni potpise izvornika predanog lista. Ovjera se
// dopisuje na izvornik predaje, pa kad on nije ovdje gumba ovjere nema, a
// stranica kaže zašto.
func (h *VodocuvarHandler) izvornikNaStranici(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions, l *models.VodocuvarskiList, d *VodocuvarPageData) {
	if l.ID == "" || !l.Predan() {
		return
	}
	d.Izvornik = h.provjeriIzvornik(ctx, s, perms, d.CurrentUser, l)
	if d.Izvornik.NijeOvdje && d.SmijeOvjeriti {
		d.SmijeOvjeriti, d.OvjeraUmjesto, d.OvjeraCekaIzvornik = false, false, true
	}
}

// nudiOvjeru javlja nudi li stranica lista gumb „Ovjeri list”: osoba list
// smije ovjeriti, list je predan, nije ni ovjeren ni prenesen iz ranije
// evidencije, a njegov je dan počeo (Odluke (8. 10. 2026.), pitanje 5)
func nudiOvjeru(s *service.VodocuvarService, perms *models.UserPermissions, l *models.VodocuvarskiList) bool {
	return s.SmijeOvjeriti(perms, l) && l.Predan() && !l.Potvrden() && !l.Rekonstrukcija && s.DanListaPoceo(l)
}

// ponudaOvjere: nudi li stranica ovjeru (nudiOvjeru) i traži li ovjera
// potvrdu da osoba ovjerava umjesto rukovoditelja područja (OvjeravaUmjesto)
func ponudaOvjere(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions, l *models.VodocuvarskiList) (nudi, umjesto bool) {
	nudi = nudiOvjeru(s, perms, l)
	return nudi, nudi && s.OvjeravaUmjesto(ctx, perms, l)
}

// vrijemeLista piše trenutak na dnevnom listu. Potpis ili upis s razmjene može
// stići bez vremena, pa tada stoji crtica, a ne godina 1.
func vrijemeLista(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.In(models.Zagreb).Format("2. 1. 2006. 15:04")
}

func (h *VodocuvarHandler) prikazi(w http.ResponseWriter, r *http.Request, d VodocuvarPageData, perms *models.UserPermissions, l *models.VodocuvarskiList, moj bool) {
	s := h.svc()
	d.List, d.Moj = l, moj
	d.stanjeKnjige(s, l.Datum.In(models.Zagreb).Year())
	h.oznaciOtvaranje(&d)
	d.SmijeOvjeriti, d.OvjeraUmjesto = ponudaOvjere(r.Context(), s, perms, l)
	if h.potpis != nil && perms != nil {
		if ps := h.potpis(); ps != nil {
			d.ImaKljuc = ps.Ima(r.Context(), perms.User.ID.String())
		}
	}
	d.Simulacija = h.simulacijaKljuca(r)
	h.izvornikNaStranici(r.Context(), s, perms, l, &d)
	d.UpisNaredba = s.SmijeParafirati(perms, l)
	d.SmijeParafirati = d.UpisNaredba && l.Predan() && !l.Rekonstrukcija
	d.SmijeUpisati = nudiUpis(s, perms, l)
	d.Parafirao = perms != nil && l.Parafirao(perms.User.ID.String())
	d.procitajUzList(r.Context(), s, perms)
	if org := h.org(); org != nil && l.AreaID > 0 {
		d.Podrucje, _ = org.GetArea(r.Context(), l.AreaID)
	}
	d.ObjasnjenjeNaVrhu, d.ObjasnjenjeUZadacima = objasnjenjeBezOdgovora(l, d.ZadaciOsobe)
	if err := h.tmplList.ExecuteTemplate(w, "vodocuvar_list.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// nudiUpis javlja nudi li stranica lista obrazac upisa. Na stranici prenesenog
// lista obrasca nema (Odluke (7. 11. 2026.)); bilješka preko obrasca uz knjigu i
// dalje ide na taj list (Odluke (8. 10. 2026.), pitanje 6), pa je servis ne odbija.
// Obrazac uz knjigu ide po današnjem pravu, pa ga nema tko na list smije samo po
// danu lista (TestPreneseniListBezObrascaPoDanasnjemPravu).
func nudiUpis(s *service.VodocuvarService, perms *models.UserPermissions, l *models.VodocuvarskiList) bool {
	return s.SmijeUpisati(perms, l) && !l.Rekonstrukcija
}

// objasnjenjeBezOdgovora kaže gdje stoji rečenica o zadacima bez upisanog
// odgovora, da bude jednom na stranici: na vrhu lista za čitanje koji takve
// zadatke ima, a inače iznad popisa zadataka osobe, jer se ne tiče baš tog lista
func objasnjenjeBezOdgovora(l *models.VodocuvarskiList, zadaci []models.Zadatak) (naVrhu, uZadacima string) {
	if l.Zakljucen() && l.ImaBezOdgovora() {
		return models.RazlogBezOdgovora, ""
	}
	if slices.ContainsFunc(zadaci, func(z models.Zadatak) bool { return z.Status == models.ZadatakBezOdgovora }) {
		return "", models.RazlogBezOdgovora
	}
	return "", ""
}

// HandleSpremi sprema ili predaje list za dan
func (h *VodocuvarHandler) HandleSpremi(w http.ResponseWriter, r *http.Request) {
	u, _, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	dan := danIzObrasca(r.FormValue("datum"))
	unos := unosLista(r)
	unos.Otvoreno = h.otvaranje.otvoreno(r.FormValue("otvoreno"), u.ID.String(), dan)
	predaj := r.FormValue("radnja") == "predaj"
	var potpisnik *potpis.Potpisnik
	if predaj {
		// ključ se otključava prije predaje, da kriva lozinka ne ostavi list predan bez potpisa
		var err error
		if potpisnik, err = h.potpisnikZa(r, u, r.FormValue("lozinka")); err != nil {
			h.vratiObrazac(w, r, dan, unos, err)
			return
		}
	}
	ctx := r.Context()
	if predaj {
		// predan list mora dobiti PDF i kad se veza s mobitelom prekine
		var gotovo context.CancelFunc
		ctx, gotovo = service.NakonUpisa(ctx)
		defer gotovo()
	}
	l, napomena, err := s.SpremiSPorukom(ctx, u, dan, unos, predaj)
	if err != nil {
		h.nijeSpremljen(w, r, dan, unos, err)
		return
	}
	if l.Predan() {
		natrag := poslijePredaje(r, u, l)
		defer h.zakljucajList(l.ID)()
		if err := h.izvornikPredaje(ctx, s, l, potpisnik, *l.PredanoAt); err != nil {
			log.Printf("vodočuvarski dnevnik: PDF predanog lista %s nije nastao: %v", l.ID, err)
			redirectWith(w, r, natrag, "error", porukaPredajeBezPDF(r, u))
			return
		}
		poruka := "List " + strconv.Itoa(l.Broj) + " je potpisan i predan; čeka ovjeru rukovoditelja."
		if potpisnik != nil {
			poruka = "List " + strconv.Itoa(l.Broj) + " je elektronički potpisan tvojim ključem i predan; čeka ovjeru rukovoditelja."
		}
		// zadatak koji je već zaključio drugi list javlja se uz predaju
		redirectWith(w, r, natrag, "success", strings.TrimSpace(poruka+" "+napomena))
		return
	}
	redirectWith(w, r, "/vodocuvar/"+l.ID, "success", porukaSpremljenog(s, l.Datum))
}

// porukaSpremljenog je poruka poslije spremanja lista koji nije predan. Dan
// koji je prošao već je gotov, pa se list samo još predaje, a list iz prošle
// godine do roka.
func porukaSpremljenog(s *service.VodocuvarService, dan time.Time) string {
	godina := dan.In(models.Zagreb).Year()
	switch {
	case s.ProslaUPredaji(godina):
		return "List je spremljen; predaj ga do " + service.RokKnjigeTekst(godina)
	case s.DanProsao(dan):
		return "List je spremljen; još ga trebaš predati."
	}
	return "List je spremljen; predaj ga kad je dan gotov."
}

// HandleRadnja: ovjeri, parafiraj ili obriši
func (h *VodocuvarHandler) HandleRadnja(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	id := r.PathValue("id")
	natrag := "/vodocuvar/" + id
	var err error
	poruka := ""
	switch r.FormValue("radnja") {
	case "ovjeri":
		poruka, err = h.ovjeriList(r, s, perms, u, id)
		if errors.Is(err, service.ErrListVecOvjeren) {
			// list je već ovjeren: samo obavijest, izvornik se ne dira
			redirectWith(w, r, natrag, "success", err.Error())
			return
		}
	case "potpisi-ponovno":
		poruka, err = h.potpisiListPonovno(r, s, perms, u, id)
	case "parafiraj":
		if !h.pristup(w, u) {
			return
		}
		_, err = s.Parafiraj(r.Context(), perms, u, id)
		poruka = "List je parafiran."
	case "obrisi":
		err = s.Obrisi(r.Context(), u, id)
		poruka = "List je obrisan."
		natrag = "/vodocuvar"
	default:
		err = service.ErrUnauthorized
	}
	if err != nil {
		redirectWith(w, r, "/vodocuvar/"+id, "error", err.Error())
		return
	}
	redirectWith(w, r, natrag, "success", poruka)
}

// ovjeriList ovjerava list i upisuje ovjeru u izvornik, a vraća poruku za
// stranicu. Za već ovjeren list vraća ErrListVecOvjeren i ništa ne mijenja.
func (h *VodocuvarHandler) ovjeriList(r *http.Request, s *service.VodocuvarService, perms *models.UserPermissions, u *models.User, id string) (string, error) {
	potpisnik, err := h.potpisnikZa(r, u, r.FormValue("lozinka"))
	if err != nil {
		return "", fmt.Errorf("List nije ovjeren: %w", err)
	}
	// ovjeren list mora dobiti ovjeru u PDF-u i kad se veza prekine
	ctx, gotovo := service.NakonUpisa(r.Context())
	defer gotovo()
	defer h.zakljucajList(id)()
	if err := provjeriPDFPredaje(ctx, r, s, perms, id); err != nil {
		return "", fmt.Errorf("List nije ovjeren: %w", err)
	}
	l, err := s.Ovjeri(ctx, perms, u, id, r.FormValue("umjesto") == "1")
	if err != nil {
		return "", err
	}
	if err := h.izvornikOvjere(ctx, s, perms, l, potpisnik, *l.PotvrdenoAt); err != nil {
		log.Printf("vodočuvarski dnevnik: ovjera lista %s nije upisana u PDF: %v", l.ID, err)
		return "", errors.New(porukaBezOvjere)
	}
	if potpisnik != nil {
		return "List je ovjeren i elektronički potpisan tvojim ključem.", nil
	}
	return "List je ovjeren.", nil
}

// porukaUpisa je poruka nakon upisane (ili već upisane) bilješke na list
func porukaUpisa(l *models.VodocuvarskiList, vec bool) string {
	if vec {
		return "Upis je već u dnevniku, " + naListu(l) + ", s tvojim imenom i vremenom."
	}
	return "Upis je u dnevniku, " + naListu(l) + ", s tvojim imenom i vremenom."
}

// HandleUpis upisuje bilješku rukovoditelja u dnevnik vodočuvara
func (h *VodocuvarHandler) HandleUpis(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil || !h.pristup(w, u) {
		return
	}
	natrag := povratnaPutanja(r.FormValue("natrag"), "/vodocuvar")
	l, vec, err := s.UpisiNaListJednom(r.Context(), perms, u, r.FormValue("vodocuvar"), danIzObrasca(r.FormValue("datum")), r.FormValue("list"), r.FormValue("tekst"), oznakaIzObrasca(r))
	if err != nil {
		redirectWith(w, r, natragUzOznaku(r, natrag, err), "error", err.Error())
		return
	}
	redirectWith(w, r, "/vodocuvar/"+l.ID, "success", porukaUpisa(l, vec))
}

// naListu kaže na koji je list upisano: s brojem, na prenesen list, koji broj
// nikad ne dobiva, ili na nacrt za dan koji još nije počeo, koji broj dobiva
// prvim spremanjem kad taj dan počne
func naListu(l *models.VodocuvarskiList) string {
	if l.Rekonstrukcija {
		return "na prenesenom listu od " + l.Datum.Format("02.01.2006.")
	}
	if l.Broj == 0 {
		return "na nacrtu lista bez broja od " + l.Datum.Format("02.01.2006.") + " (broj dobiva prvim spremanjem kad taj dan počne)"
	}
	return "na listu " + strconv.Itoa(l.Broj) + " od " + l.Datum.Format("02.01.2006.")
}

// porukaZadatka je poruka nakon zadanog (ili već zadanog) zadatka
func porukaZadatka(z *models.Zadatak, vec bool) string {
	kad := "na sljedećem listu"
	if !z.Za.IsZero() {
		kad = "na listu za " + z.Za.Format("02.01.2006.")
	}
	stanje := "je zadan"
	if vec {
		stanje = "je već zadan"
	}
	return "Zadatak " + stanje + "; pojavit će se " + kad + " pod naredbama, s tvojim imenom, dok ga vodočuvar ne obavi (" + z.Tekst + ")."
}

// HandleZadatak zadaje zadatak vodočuvaru
func (h *VodocuvarHandler) HandleZadatak(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil || !h.pristup(w, u) {
		return
	}
	natrag := povratnaPutanja(r.FormValue("natrag"), "/vodocuvar")
	var za time.Time
	if v := r.FormValue("za"); v != "" {
		za, _ = time.ParseInLocation("2006-01-02", v, models.Zagreb)
	}
	z, vec, err := s.ZadajZadatakJednom(r.Context(), perms, u, r.FormValue("vodocuvar"), r.FormValue("tekst"), za, oznakaIzObrasca(r))
	if err != nil {
		redirectWith(w, r, natragUzOznaku(r, natrag, err), "error", err.Error())
		return
	}
	redirectWith(w, r, natrag, "success", porukaZadatka(z, vec))
}

// SetKarta daje rukovatelju postavke karte, za obuhvat obilaska u ispisu
func (h *VodocuvarHandler) SetKarta(f func() KartaPostavke) { h.karta = f }

// karteObuhvata crta karte za zadatke lista koji nose ucrtani obuhvat; bez
// mreže ili postavki karte vraća prazno, pa se list ispisuje bez njih
func (h *VodocuvarHandler) karteObuhvata(ctx context.Context, s *service.VodocuvarService, l *models.VodocuvarskiList) (map[string][]byte, string) {
	if h.karta == nil || s == nil {
		return nil, ""
	}
	k := h.karta()
	if !k.Ima() {
		return nil, ""
	}
	out := map[string][]byte{}
	zasluge := ""
	for _, z := range s.ZadaciLista(ctx, l.ID) {
		if z.Obuhvat == "" {
			continue
		}
		if karta := slozKartuObuhvata(ctx, k, z.Obuhvat, "http://localhost/"); karta != nil {
			out[z.ID], zasluge = karta.PNG, karta.Zasluge
		}
	}
	return out, zasluge
}

// priloziLista su bajtovi priloga lista, za ugradnju u dokument
func (h *VodocuvarHandler) priloziLista(ctx context.Context, s *service.VodocuvarService, l *models.VodocuvarskiList) map[string][]byte {
	if s == nil {
		return nil
	}
	return s.Prilozi(ctx, l)
}

// Prilog daje fotografiju priloženu listu
func (h *VodocuvarHandler) Prilog(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	if !h.pristupListu(w, r, s, u) {
		return
	}
	b, vrsta, err := s.Prilog(r.Context(), perms, r.PathValue("id"), r.PathValue("prilog"))
	if err != nil || len(b) == 0 {
		http.NotFound(w, r)
		return
	}
	if vrsta == "" {
		vrsta = "image/jpeg"
	}
	// vrsta stiže iz BP16 ili razmjenom: prikazuje se samo obična slika
	posluziTudjuDatoteku(w, vrsta, "", true)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(b)
}

// IzvoziPDF daje list u obliku papirnate stranice
func (h *VodocuvarHandler) IzvoziPDF(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	if !h.pristupListu(w, r, s, u) {
		return
	}
	l, err := s.Get(r.Context(), perms, r.PathValue("id"))
	if err != nil || l == nil {
		http.NotFound(w, r)
		return
	}
	pdf, gotovo := izvornikZaIspis(w, r, s, perms, l)
	if gotovo {
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="dnevni-list-`+l.Datum.In(models.Zagreb).Format("2006-01-02")+`.pdf"`)
	if pdf != nil {
		_, _ = w.Write(pdf)
		return
	}
	// bez izvornika list se crta iznova, bez skena potpisa
	pr := PrilogListaPDF{Slike: h.priloziLista(r.Context(), s, l)}
	pr.Karte, pr.Zasluge = h.karteObuhvata(r.Context(), s, l)
	_, _ = w.Write(PDFListaSPrilozima(l, models.Terms(), h.podrucje(r.Context(), l), models.OtisciLista{}, pr))
}

// izvornikZaIspis daje PDF izvornika lista kad je ovdje; nil kad izvornika
// nema, pa se list crta iznova (nacrt). Kad izvornik postoji, a nije ovdje,
// ili se ne da pročitati, sam odgovori i javi gotovo: crtež bi izgledao kao
// potpisan list, a potpisa nema.
func izvornikZaIspis(w http.ResponseWriter, r *http.Request, s *service.VodocuvarService, perms *models.UserPermissions, l *models.VodocuvarskiList) (pdf []byte, gotovo bool) {
	iz, err := s.Izvornik(r.Context(), perms, l.ID)
	if err != nil {
		http.Error(w, "PDF lista nije otvoren: izvornik lista nije se dao pročitati.", http.StatusInternalServerError)
		return nil, true
	}
	if iz.NijeOvdje() {
		redirectWith(w, r, "/vodocuvar/"+l.ID, "error", porukaPDFNijeOvdje)
		return nil, true
	}
	if iz != nil && len(iz.PDF) > 0 {
		return iz.PDF, false
	}
	return nil, false
}

// IzvoziKnjigu daje cijelu godišnju knjigu vodočuvara kao PDF
func (h *VodocuvarHandler) IzvoziKnjigu(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	if !h.pristup(w, u) {
		return
	}
	q := r.URL.Query()
	vodocuvar := q.Get("vodocuvar")
	if vodocuvar == "" {
		vodocuvar = u.ID.String()
	}
	godina, _ := strconv.Atoi(q.Get("godina"))
	if godina == 0 {
		godina = time.Now().In(models.Zagreb).Year()
	}
	listovi, err := s.Knjiga(r.Context(), perms, vodocuvar, godina)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	ime := u.FullName
	var area *models.Area
	if len(listovi) > 0 {
		ime = listovi[0].Ime
		if org := h.org(); org != nil && listovi[0].AreaID > 0 {
			area, _ = org.GetArea(r.Context(), listovi[0].AreaID)
		}
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="vodocuvarski-dnevnik-`+strconv.Itoa(godina)+`-`+sigurnoIme(ime)+`.pdf"`)
	pok := make([]*models.VodocuvarskiList, len(listovi))
	for i := range listovi {
		pok[i] = &listovi[i]
	}
	prilozi := map[string][]byte{}
	for i := range listovi {
		for id, b := range s.Prilozi(r.Context(), &listovi[i]) {
			prilozi[id] = b
		}
	}
	// knjiga se crta iznova, bez skena potpisa (sken je samo u izvornicima listova)
	_, _ = w.Write(PDFVodocuvarskaKnjiga(listovi, ime, godina, models.Terms(), area, models.OtisciLista{}, prilozi))
}

// GeokodJSON nalazi koordinate za adresu ili mjesto (obrazac područja)
func (h *VodocuvarHandler) GeokodJSON(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	t, err := h.geokoder.Nadji(r.Context(), r.URL.Query().Get("q"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]string{"greska": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"lat": t.Lat, "lon": t.Lon, "naziv": t.Naziv})
}

// PosaoData je stranica s trakom napretka dugog posla
type PosaoData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions
	ActiveNav   string
	ViewAsBanner
	SuccessMessage, ErrorMessage string
	PosaoID, PosaoNaziv, Natrag  string
}

// HandleKoordinatePodrucja nalazi koordinate svim područjima bez njih, po
// mjestu ispostave ili podcentra: posao u pozadini s trakom napretka, jer
// OpenStreetMap dopušta jedan upit u sekundi
func (h *VodocuvarHandler) HandleKoordinatePodrucja(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		http.Redirect(w, r, "/organizacija", http.StatusSeeOther)
		return
	}
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	u, perms, _ := h.base(r)
	org := h.org()
	if org == nil || h.poslovi == nil || h.tmplPosao == nil {
		redirectWith(w, r, "/organizacija", "error", "Traženje koordinata nije spremno")
		return
	}
	areas, err := org.ListAreas(r.Context(), "")
	if err != nil {
		redirectWith(w, r, "/organizacija", "error", err.Error())
		return
	}
	var bez []models.Area
	for _, a := range areas {
		if !a.ImaKoordinate() {
			bez = append(bez, a)
		}
	}
	if len(bez) == 0 {
		redirectWith(w, r, "/organizacija", "success", "Sva područja već imaju koordinate.")
		return
	}
	geo := h.geokoder
	p := h.poslovi.Pokreni("Koordinate branjenih područja", u.ID.String(), "/organizacija", func(zad *poslovi.Posao) error {
		n, greske := 0, []string{}
		for i, a := range bez {
			mjesto := weather.MjestoIzNaziva(a.VgiName)
			if mjesto == "" {
				mjesto = weather.MjestoIzNaziva(a.Subcenter)
			}
			zad.Korak(fmt.Sprintf("BP %d: %s", a.ID, mjesto), i, len(bez))
			if mjesto == "" {
				greske = append(greske, fmt.Sprintf("%d (nema mjesta)", a.ID))
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			t, err := geo.Nadji(ctx, mjesto)
			cancel()
			if err != nil {
				greske = append(greske, fmt.Sprintf("%d (%s)", a.ID, mjesto))
				fmt.Fprintf(zad, "BP %d, %s: %v\n", a.ID, mjesto, err)
			} else if dodano, err := spremiKoordinatePodrucja(context.Background(), org, a.ID, mjesto, t, zad); err != nil {
				greske = append(greske, fmt.Sprint(a.ID))
			} else {
				n += dodano
			}
			if i < len(bez)-1 {
				time.Sleep(1100 * time.Millisecond) // OpenStreetMap traži najviše jedan upit u sekundi
			}
		}
		poruka := fmt.Sprintf("Koordinate su nađene za %d %s po mjestu ispostave; provjeri ih na obrascu područja.", n, models.UzBrojHR(n, "područje", "područja", "područja"))
		if len(greske) > 0 {
			zad.Odrediste = "/organizacija?" + url.Values{"error": {poruka + " Nije nađeno za: " + strings.Join(greske, ", ")}}.Encode()
		} else {
			zad.Odrediste = "/organizacija?" + url.Values{"success": {poruka}}.Encode()
		}
		zad.Zavrsi(poruka, nil)
		return nil
	})
	d := PosaoData{CurrentUser: u, Permissions: perms, ActiveNav: "registers", ViewAsBanner: viewBanner(r), PosaoID: p.ID, PosaoNaziv: p.Naziv, Natrag: "/organizacija"}
	if err := h.tmplPosao.ExecuteTemplate(w, "posao.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// spremiKoordinatePodrucja ponovno čita područje iz baze prije upisa kako ne bi
// vratilo polja promijenjena u međuvremenu; obrisano područje i ono koje je već
// dobilo koordinate preskače bez greške.
func spremiKoordinatePodrucja(ctx context.Context, org *repository.OrgRepository, id int, mjesto string, t *weather.Tocka, zad *poslovi.Posao) (int, error) {
	svjeze, err := org.GetArea(ctx, id)
	if err != nil {
		return 0, err
	}
	if svjeze == nil {
		fmt.Fprintf(zad, "BP %d: obrisano u međuvremenu, preskočeno\n", id)
		return 0, nil
	}
	if svjeze.ImaKoordinate() {
		fmt.Fprintf(zad, "BP %d: već ima koordinate, preskočeno\n", id)
		return 0, nil
	}
	svjeze.Latitude, svjeze.Longitude = t.Lat, t.Lon
	if err := org.SaveArea(ctx, svjeze); err != nil {
		return 0, err
	}
	fmt.Fprintf(zad, "BP %d, %s: %.5f, %.5f (%s)\n", id, mjesto, t.Lat, t.Lon, t.Naziv)
	return 1, nil
}

// poMjesecima dijeli listove knjige na mjesece, najnoviji prvo; otvoren je
// samo prvi, jer knjiga zna imati stotine listova
func poMjesecima(listovi []models.VodocuvarskiList) []MjesecKnjige {
	var out []MjesecKnjige
	po := map[string]int{}
	for _, l := range listovi {
		dan := l.Datum.In(models.Zagreb)
		kljuc := dan.Format("2006-01")
		i, ima := po[kljuc]
		if !ima {
			out = append(out, MjesecKnjige{Mjesec: time.Date(dan.Year(), dan.Month(), 1, 0, 0, 0, 0, models.Zagreb)})
			i = len(out) - 1
			po[kljuc] = i
		}
		out[i].Listovi = append(out[i].Listovi, l)
		if l.Predan() && !l.Potvrden() {
			out[i].Cekaju++
		}
		if l.Rekonstrukcija {
			out[i].Preneseni++
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Mjesec.After(out[b].Mjesec) })
	for i := range out {
		// otvoren je najnoviji mjesec, i svaki koji nešto čeka na ovjeru
		out[i].Otvoren = i == 0 || out[i].Cekaju > 0
	}
	return out
}

// najstarijaGodina je godina najstarijeg lista na ovom čvoru; kad listova
// nema, tekuća
func (h *VodocuvarHandler) najstarijaGodina(ctx context.Context) int {
	sada := time.Now().In(models.Zagreb).Year()
	if h.svc == nil {
		return sada
	}
	s := h.svc()
	if s == nil {
		return sada
	}
	g := s.NajstarijaGodina(ctx)
	if g <= 0 || g > sada {
		return sada
	}
	return g
}

// KalendarData je kalendarski pregled zadataka jednog vodočuvara// KalendarData je kalendarski pregled zadataka jednog vodočuvara
type KalendarData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions
	ActiveNav   string
	ViewAsBanner
	SuccessMessage string
	ErrorMessage   string

	Vodocuvar  *models.User
	Vodocuvari []models.User
	Mjesec     time.Time
	Prethodni  string
	Sljedeci   string
	Tjedni     [][]DanKalendara
	Danas      string
	Najdalje   string // zadnji dan do kojeg se smije planirati
	// NajdaljeOpis je isti dan kako stoji na zaslonu: „25. 11. 2026.”
	NajdaljeOpis string
	SmijeZadati  bool
	Otvorenih    int
	// ImaBezOdgovora: u mjesecu ima prenesenih zadataka bez upisanog odgovora, pa ih legenda objašnjava
	ImaBezOdgovora bool
	// SamoSvoj: osoba vodi svoju knjigu i ne bira drugu osobu, pa je kalendar njen i naslov je bez imena
	SamoSvoj bool
	// što se nije dalo pročitati, pa stranica ne smije reći da toga nema
	ZadaciNisuProcitani, VodocuvariNisuProcitani, ZadatakNeprovjerljiv bool

	Popis PopisDana
}

// DanKalendara je jedno polje kalendara
type DanKalendara struct {
	Datum     time.Time
	Kljuc     string
	UMjesecu  bool
	Danas     bool
	Proslost  bool
	Predaleko bool
	Zadaci    []models.Zadatak
	// Zadaj: dan nudi + za novi zadatak. VodocuvarID i Natrag idu u taj obrazac.
	Zadaj         bool
	VodocuvarID   string
	Natrag        string
	OznakaObrasca OznakaObrasca
}

// SetKalendar daje rukovatelju predložak kalendara
func (h *VodocuvarHandler) SetKalendar(t *template.Template) { h.tmplKalendar = t }

// ShowKalendar prikazuje zadatke vodočuvara po danima mjeseca
func (h *VodocuvarHandler) ShowKalendar(w http.ResponseWriter, r *http.Request) {
	u, perms, base := h.base(r)
	s := h.service(w)
	if s == nil || u == nil {
		return
	}
	if !h.pristup(w, u) {
		return
	}
	q := r.URL.Query()
	d := KalendarData{CurrentUser: u, Permissions: perms, ActiveNav: "journals", ViewAsBanner: viewBanner(r), SuccessMessage: base.SuccessMessage, ErrorMessage: base.ErrorMessage}
	n := time.Now().In(models.Zagreb)
	danas := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, models.Zagreb)
	d.Danas = danas.Format("2006-01-02")
	najdalje := danas.AddDate(0, 0, models.NajdaljePlaniranje)
	d.Najdalje = najdalje.Format("2006-01-02")
	d.NajdaljeOpis = najdalje.Format("2. 1. 2006.")
	d.Mjesec = time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, models.Zagreb)
	if m, err := time.ParseInLocation("2006-01", q.Get("mjesec"), models.Zagreb); err == nil {
		d.Mjesec = m
	}
	d.Prethodni = d.Mjesec.AddDate(0, -1, 0).Format("2006-01")
	d.Sljedeci = d.Mjesec.AddDate(0, 1, 0).Format("2006-01")
	var errVodocuvari error
	d.Vodocuvari, errVodocuvari = s.Vodocuvari(r.Context(), perms)
	id := q.Get("vodocuvar")
	if id == "" {
		if service.VodiDnevnik(u) {
			id = u.ID.String()
		} else if len(d.Vodocuvari) > 0 {
			id = d.Vodocuvari[0].ID.String()
		}
	}
	if id != "" {
		if vid, err := uuid.Parse(id); err == nil {
			d.Vodocuvar, _ = h.users.GetUserByID(vid)
		}
	}
	zadaci := map[string][]models.Zadatak{}
	if d.Vodocuvar != nil {
		var err error
		zadaci, err = s.Kalendar(r.Context(), perms, d.Vodocuvar.ID.String(), d.Mjesec)
		if err != nil {
			d.ErrorMessage, d.ZadaciNisuProcitani = err.Error(), true
		}
		for _, v := range d.Vodocuvari {
			if v.ID == d.Vodocuvar.ID {
				d.SmijeZadati = true
			}
		}
		for _, zs := range zadaci {
			for _, z := range zs {
				if z.Otvoren() {
					d.Otvorenih++
				}
				d.ImaBezOdgovora = d.ImaBezOdgovora || z.Status == models.ZadatakBezOdgovora
			}
		}
		d.SamoSvoj = d.Vodocuvar.ID == u.ID && len(d.Vodocuvari) == 0 && service.VodiDnevnik(u)
	}
	d.Tjedni = mrezaKalendara(d.Mjesec, danas, d.Najdalje, zadaci)
	if d.SmijeZadati {
		ponudiZadavanje(d.Tjedni, d.Vodocuvar.ID.String(), d.Mjesec)
		oznaciPotrosenu(d.Tjedni, procitajOznaku(q.Get("potrosena")))
	}
	d.Popis = slozPopisDana(d.Tjedni, d.Mjesec)
	d.javiVodocuvare(errVodocuvari)
	if err := h.tmplKalendar.ExecuteTemplate(w, "vodocuvar_kalendar.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
