package web

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/posta"
	"gocop/internal/service"
)

// Slanje ovjerenog akta primateljima "na znanje" i račun e-pošte korisnika

// SlanjeData je dio stranice akta o slanju e-poštom
type SlanjeData struct {
	Adresati       []service.Adresat
	BezAdrese      []models.AktPrimatelj
	Slanja         []models.SlanjeAkta
	Podesena       bool
	Posluzitelj    string
	Racun          string    // korisničko ime na poslužitelju; prazno = lozinka nije upisana
	RacunAt        time.Time // kad je lozinka zadnji put upisana
	Posiljatelj    string    // adresa s koje se šalje
	Poruka         service.PorukaAkta
	SmijeSlati     bool
	SpremaPoslano  bool // Exchange sam sprema poslanu poruku u Poslano
	NijePoslanoJos int
	Zabrana        error // zašto se akt ne šalje (poništen, potpis ne vrijedi); nil kad se smije
	// ZapisiNeCitaju: zapisi dosadašnjih slanja ne daju se pročitati, pa
	// stranica ne zna kome je akt već stigao i slanje ne nudi
	ZapisiNeCitaju bool
	// Uspjeh i Greska su poruka o upravo obavljenom slanju: stoji i ovdje, jer
	// se stranica otvori na slanju, a vrh se na mobitelu ne vidi
	Uspjeh, Greska string
}

// prvihPrimatelja je koliko primatelja kartica Slanje pokazuje odmah;
// ostali su ispod „Još N primatelja”, u istom obrascu (crtež 4a)
const prvihPrimatelja = 5

// redSlanja: na vrhu su adrese na koje slanje nije prošlo, pa one kojima
// još nije poslano, a poslane na dnu (crtež 4a)
func redSlanja(x service.Adresat) int {
	switch {
	case x.Zadnje != nil && !x.Zadnje.Uspjelo:
		return 0
	case x.Zadnje == nil:
		return 1
	}
	return 2
}

// BrojPoslanih je broj adresa na koje je akt stigao, za „12 od 14”
func (d *SlanjeData) BrojPoslanih() int { return len(d.Adresati) - d.NijePoslanoJos }

// ImaPokusaja javlja je li akt ikad slan; dotad je popis primatelja sklopljen
func (d *SlanjeData) ImaPokusaja() bool { return len(d.Slanja) > 0 }

// PrviPrimatelji su primatelji koji se vide odmah, a OstaliPrimatelji oni
// ispod „Još N primatelja”
func (d *SlanjeData) PrviPrimatelji() []service.Adresat {
	return d.Adresati[:min(len(d.Adresati), prvihPrimatelja)]
}

func (d *SlanjeData) OstaliPrimatelji() []service.Adresat {
	return d.Adresati[min(len(d.Adresati), prvihPrimatelja):]
}

// PoslanoPrije su adrese na koje je akt stigao do poslužitelja, svaka jednom,
// uz prvo uspješno slanje, i one za koje se ne zna je li stigao: na poništenom
// aktu to je trag slanja do poništenja
func (d *SlanjeData) PoslanoPrije() []models.SlanjeAkta {
	var out []models.SlanjeAkta
	vidjeno := map[string]bool{}
	dodaj := func(ide func(models.SlanjeAkta) bool) {
		for _, s := range d.Slanja {
			if ide(s) && !vidjeno[s.Adresa] {
				vidjeno[s.Adresa] = true
				out = append(out, s)
			}
		}
	}
	dodaj(func(s models.SlanjeAkta) bool { return s.Uspjelo })
	dodaj(models.SlanjeAkta.BezPotvrde)
	return out
}

// SetPosta daje rukovatelju predloške stranice računa e-pošte i postavki poslužitelja
func (h *AktiHandler) SetPosta(racun, admin *template.Template) {
	h.tmplPosta, h.tmplPostaAdmin = racun, admin
}

// AdminPostaData je stranica postavki poslužitelja e-pošte
type AdminPostaData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions
	ActiveNav   string
	ViewAsBanner
	SuccessMessage string
	ErrorMessage   string
	Upozorenje     string // lozinka je spremljena, ali prijava nije provjerena

	Postavke   posta.Postavke
	Spremljene bool // spremljene u programu, ne samo u gocop.toml
	Nalaz      string
}

// ShowAdminPosta prikazuje postavke poslužitelja e-pošte
func (h *AktiHandler) ShowAdminPosta(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.svc(w)
	if s == nil {
		return
	}
	q := r.URL.Query()
	d := AdminPostaData{CurrentUser: u, Permissions: perms, ActiveNav: "admin", ViewAsBanner: viewBanner(r),
		SuccessMessage: q.Get("success"), ErrorMessage: q.Get("error"), Nalaz: q.Get("nalaz"),
		Postavke: s.Posta(r.Context()), Spremljene: s.PostaSpremljena(r.Context())}
	if err := h.tmplPostaAdmin.ExecuteTemplate(w, "administracija_posta.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HandleAdminPosta sprema postavke poslužitelja ili ih ispita bez lozinke
func (h *AktiHandler) HandleAdminPosta(w http.ResponseWriter, r *http.Request) {
	_, perms, _ := h.base(r)
	s := h.svc(w)
	if s == nil {
		return
	}
	port, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("port")))
	p := posta.Postavke{Nacin: r.FormValue("nacin"), Posluzitelj: r.FormValue("posluzitelj"), Port: port,
		Sigurnost: r.FormValue("sigurnost"), Domena: r.FormValue("domena")}
	if r.FormValue("radnja") == "ispitaj" {
		ispitajPostu(w, r, s, p)
		return
	}
	if err := s.SpremiPostu(r.Context(), perms, p); err != nil {
		redirectWith(w, r, "/administracija/posta", "error", err.Error())
		return
	}
	if p.Podesena() {
		redirectWith(w, r, "/administracija/posta", "success", "Postavke poslužitelja su spremljene i vrijede na svim računalima.")
		return
	}
	redirectWith(w, r, "/administracija/posta", "success", "Slanje e-poštom je isključeno.")
}

// HandleProbnoPismo šalje administratoru probno pismo s njegova računa na
// njegovu adresu, istim putem kojim idu ovjereni akti (Odluke (18. 11.
// 2026.), Administracija, novo ponašanje 12). Tako se vidi radi li slanje,
// a ne samo je li poslužitelj dostupan.
func (h *AktiHandler) HandleProbnoPismo(w http.ResponseWriter, r *http.Request) {
	u, _, _ := h.base(r)
	s := h.svc(w)
	if s == nil || u == nil {
		return
	}
	err := s.PosaljiPismo(r.Context(), u, service.NovoPismo{
		Za:      u.Email,
		Predmet: "goCOP: probno pismo",
		Tekst: "Ovo je probno pismo iz goCOP-a, poslano iz Administracije › E-pošta.\n\n" +
			"Slanje s tvog računa radi. Istim putem goCOP šalje ovjerene akte primateljima „na znanje”.",
	})
	if errors.Is(err, posta.ErrNeZnaSeJeLiPoslano) {
		redirectWith(w, r, "/administracija/posta", "error", "Ne zna se je li probno pismo otišlo, jer je veza prekinuta prije potvrde poslužitelja. Pogledaj je li ti stiglo.")
		return
	}
	if err != nil {
		redirectWith(w, r, "/administracija/posta", "error", "Probno pismo nije poslano: "+err.Error())
		return
	}
	redirectWith(w, r, "/administracija/posta", "success", "Probno pismo poslano je na "+u.Email+". Kad stigne, slanje akata e-poštom radi.")
}

// ispitajPostu ispituje poslužitelj e-pošte bez lozinke. Poslužitelj koji
// nije spremljen ispituje se kao provjera veze, samo s ovog računala ili iz
// lokalne mreže; izvana se ispituje samo spremljeni poslužitelj.
func ispitajPostu(w http.ResponseWriter, r *http.Request, s *service.AktService, p posta.Postavke) {
	if z := smijeMijenjatiCvor(r); z != nil && p.Otisak() != s.Posta(r.Context()).Otisak() {
		redirectWith(w, r, "/administracija/posta", "error", z.provjera+" Izvana se ispituje samo spremljeni poslužitelj.")
		return
	}
	nalaz, err := posta.Ispitaj(r.Context(), p)
	if err != nil {
		redirectWith(w, r, "/administracija/posta", "error", "Poslužitelj nije prošao provjeru: "+err.Error())
		return
	}
	redirectWith(w, r, "/administracija/posta", "nalaz", nalaz)
}

// porukaAkta sastavlja predmet i tekst poruke kojom se akt šalje
func porukaAkta(a *models.Akt, sek *models.Sector, u *models.User) service.PorukaAkta {
	v := a.Vrijedi.In(models.Zagreb)
	predmet := a.Naslov() + ", " + a.StationName + ", " + v.Format("02.01.2006. 15:04") + " (" + a.Oznaka() + ")"
	var b strings.Builder
	b.WriteString("Poštovani,\n\n")
	fmt.Fprintf(&b, "u privitku dostavljamo na znanje %s %s", strings.ToLower(a.VrstaNaziv()), strings.TrimPrefix(a.Naslov(), a.Vrsta()+" "))
	if a.StationName != "" {
		fmt.Fprintf(&b, " prema vodomjeru %s", a.StationName)
		if a.Watercourse != "" {
			fmt.Fprintf(&b, " (%s)", a.Watercourse)
		}
	}
	fmt.Fprintf(&b, ", s važenjem od %s u %s sati, oznake %s.\n\n", v.Format("02.01.2006."), v.Format("15:04"), a.Oznaka())
	switch {
	case a.Rucno != nil:
		fmt.Fprintf(&b, "Akt je vlastoručno potpisao %s i ovjeren je žigom; privitak je sken izvornika.\n", a.Rucno.Potpisnik)
	case a.Ovjeren():
		fmt.Fprintf(&b, "Akt je elektronički ovjeren u informacijskom sustavu obrane od poplava goCOP (%s); kod ovjere %s stoji i na PDF-u, pa se ispravnost može provjeriti upitom centru.\n", a.ImePotpisa(), a.OvjeraKod)
	}
	if sek != nil {
		b.WriteString("\nZa sve upite i provjeru vjerodostojnosti: Centar obrane od poplava")
		if sek.CenterCop != "" {
			b.WriteString(" (" + sek.CenterCop + ")")
		}
		if sek.Phone != "" {
			b.WriteString(", tel. " + sek.Phone)
		}
		if sek.Email != "" {
			b.WriteString(", " + sek.Email)
		}
		b.WriteString(".\n")
	}
	b.WriteString("\nS poštovanjem,\n")
	if u != nil {
		b.WriteString(u.FullName + "\n")
		if d := u.PrimaryDuty(); d != nil && d.Title != "" {
			b.WriteString(d.Title + "\n")
		}
	}
	b.WriteString("Hrvatske vode\n\nPoruka je poslana iz sustava obrane od poplava goCOP.\n")
	return service.PorukaAkta{Predmet: predmet, Tekst: b.String(), ImeDatoteke: strings.TrimSuffix(imeDatotekeAkta(a), ".pdf") + ".pdf"}
}

// slanjeZaStranicu puni dio stranice akta o slanju
func (h *AktiHandler) slanjeZaStranicu(r *http.Request, s *service.AktService, perms *models.UserPermissions, u *models.User, a *models.Akt) *SlanjeData {
	if !a.Ovjeren() {
		return nil
	}
	d := &SlanjeData{Podesena: s.PostaPodesena(r.Context()), Posluzitelj: s.PostaPosluzitelj(r.Context()), SmijeSlati: s.SmijeSlati(perms, u, a), SpremaPoslano: s.PostaSpremaPoslano(r.Context())}
	if q := r.URL.Query(); q.Get("uz") == "slanje" {
		d.Uspjeh, d.Greska = q.Get("success"), q.Get("error")
	}
	d.Zabrana = service.ZabranaSlanja(a)
	var err error
	d.Adresati, d.BezAdrese, d.Slanja, err = s.AdresatiAkta(r.Context(), a)
	d.ZapisiNeCitaju = err != nil
	// samo prikaz: papir i slanje drže redoslijed popisa
	slices.SortStableFunc(d.Adresati, func(x, y service.Adresat) int { return redSlanja(x) - redSlanja(y) })
	for _, x := range d.Adresati {
		if !x.Poslano() {
			d.NijePoslanoJos++
		}
	}
	if u != nil {
		d.Racun, d.RacunAt = s.RacunPoste(r.Context(), u.ID.String())
		d.Posiljatelj = u.Email
		sek, _ := h.sektorIPodrucje(a)
		d.Poruka = porukaAkta(a, sek, u)
	}
	return d
}

// porukaKriveAdrese kaže koje dodatne adrese ne valjaju, kad akt zbog njih
// nije poslan
func porukaKriveAdrese(krive []string) string {
	ovo, nju := "ovo nije ispravna adresa", "je"
	if len(krive) > 1 {
		ovo, nju = "ovo nisu ispravne adrese", "ih"
	}
	return "Akt nije poslan nikome, jer " + ovo + ": „" + strings.Join(krive, "”, „") + "”. Ispravi " + nju +
		" ili ukloni, pa pošalji ponovno. Upiši samo adrese, bez imena, i odvoji ih zarezom."
}

// natragPoslijeGreske je stranica akta kad slanje nije prošlo. Kad je dio
// primatelja akt već dobio ili ga upravo dobiva, djelomicno kaže obrascu da
// označene ne vraća (initZadrziUpisano), da im se akt ne pošalje dvaput.
func natragPoslijeGreske(natrag string, ishod *service.IshodSlanja, err error) string {
	if errors.Is(err, service.ErrSlanjeUTijeku) || ishod != nil && ishod.Poslano+len(ishod.Nepotvrdjeno) > 0 {
		return natrag + "&djelomicno=1"
	}
	return natrag
}

// porukaSlanja je poruka nakon slanja akta oznake oznaka. Probno pismo ide
// samo pošiljatelju, pa proba nije prošla kad ga poslužitelj nije primio.
// Uz traženu kopiju poruka kaže je li kopija stigla. Adrese koje nisu
// primile pismo i greška nakon predaje pisama (npr. zapis slanja nije
// spremljen) stoje u istoj poruci, pa slanje tada nije prošlo.
func porukaSlanja(oznaka string, proba, kopija bool, ishod *service.IshodSlanja, greska error) (poruka string, prosla bool) {
	if proba {
		return porukaProbe(oznaka, ishod)
	}
	if ishod.Poslano > 0 || len(ishod.Nepotvrdjeno) == 0 {
		poruka = fmt.Sprintf("Akt %s poslan je na %d %s.", oznaka, ishod.Poslano, models.UzBrojHR(ishod.Poslano, "adresu", "adrese", "adresa"))
	}
	poruka += porukaKopije(kopija, ishod)
	if len(ishod.Greske) > 0 {
		poruka += " Nije prošlo: " + nizRazloga(ishod.Greske) + ". Pokušaj ponovno za te adrese."
	}
	if len(ishod.Nepotvrdjeno) > 0 {
		poruka += " Ne zna se je li akt " + oznaka + " otišao na: " + strings.Join(ishod.Nepotvrdjeno, "; ") + ", jer je veza prekinuta prije potvrde poslužitelja. " +
			"Prije ponovnog slanja pitaj primatelja je li ga dobio."
	}
	if greska != nil {
		poruka += " " + velikoSlovo(strings.TrimSuffix(greska.Error(), ".")) + "."
	}
	return strings.TrimSpace(poruka), len(ishod.Greske)+len(ishod.Nepotvrdjeno) == 0 && greska == nil
}

// nizRazloga spaja razloge za poruku koja se poslije njih nastavlja. Odgovor
// poslužitelja često već završava točkom, pa bi ih bilo dvije.
func nizRazloga(razlozi []string) string {
	bezTocke := make([]string, len(razlozi))
	for i, r := range razlozi {
		bezTocke[i] = strings.TrimRight(r, ". ")
	}
	return strings.Join(bezTocke, "; ")
}

// porukaProbe je poruka poslije probnog slanja, koje ide samo pošiljatelju
func porukaProbe(oznaka string, ishod *service.IshodSlanja) (poruka string, prosla bool) {
	switch {
	case ishod.KopijaNepotvrdjena:
		return "Ne zna se je li probno pismo s aktom " + oznaka + " otišlo, jer je veza prekinuta prije potvrde poslužitelja. Pogledaj je li ti stiglo. Primateljima nije otišlo ništa.", false
	case !ishod.Kopija:
		return "Probno pismo s aktom " + oznaka + " nije poslano: poslužitelj pošte ga nije primio. Pokušaj ponovno za koji trenutak; ako ni tada ne prođe, javi to kukcem.", false
	}
	return "Probno pismo s aktom " + oznaka + " poslano je samo tebi; primateljima nije otišlo ništa. Označeni primatelji i upisane adrese ostali su u obrascu, osim onih koji su akt već dobili ili im slanje nije potvrđeno. Njih po potrebi označi ponovno.", true
}

// porukaKopije kaže je li pošiljatelju otišla kopija koju je tražio
func porukaKopije(kopija bool, ishod *service.IshodSlanja) string {
	switch {
	case !kopija:
		return ""
	case ishod.Kopija:
		return " Kopija je poslana i tebi."
	case ishod.KopijaNepotvrdjena:
		return " Ne zna se je li otišla kopija tebi."
	}
	return " Kopija tebi nije poslana: poslužitelj pošte ju nije primio."
}

// errProbaUzSlanje: proba zatražena dok se isti akt šalje, npr. dvostrukim dodirom
var errProbaUzSlanje = errors.New("Probno pismo nije poslano, jer se ovaj akt upravo šalje. Pričekaj da slanje završi, provjeri kome je akt već poslan, pa pokušaj ponovno.")

// HandlePosalji šalje izvornik akta odabranim adresama "na znanje"
func (h *AktiHandler) HandlePosalji(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	natrag := "/akti/" + a.ID + "?uz=slanje"
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, natrag+"#slanje", "error", "Akt nije poslan, jer podaci iz obrasca nisu stigli cijeli. Pokušaj ponovno.")
		return
	}
	ust := h.ustrojAkta(a)
	por := porukaAkta(a, ust.Sektor, u)
	// privitak je izvornik; crtež bez skena potpisa šalje se samo kad akt
	// izvornika nema, a izvornik koji nije ovdje servis crtežom ne zamjenjuje
	pripremiPDFAkta(r.Context(), s, a, ust, &por)
	dodatne, krive := posta.DodatneAdrese(r.FormValue("dodatne"))
	proba := r.FormValue("proba") == "1"
	kopija := r.FormValue("kopija") == "1" || proba
	adrese := r.Form["adresa"]
	if proba {
		adrese, dodatne, krive = nil, nil, nil // probno slanje ide samo pošiljatelju
	}
	if len(krive) > 0 {
		redirectWith(w, r, natrag+"#slanje", "error", porukaKriveAdrese(krive))
		return
	}
	ishod, err := s.PosaljiNaZnanje(r.Context(), perms, u, a.ID, adrese, dodatne, kopija, por)
	kamo, vrsta, poruka := stranicaPoslijeSlanja(natrag, a.Oznaka(), proba, kopija, ishod, err)
	redirectWith(w, r, kamo+"#slanje", vrsta, poruka)
}

// pripremiPDFAkta slaže zamjenski PDF za akt bez izvornika; ako se žig
// sektora ne da pročitati, pamti grešku pa slanje bez izvornika staje
func pripremiPDFAkta(ctx context.Context, s *service.AktService, a *models.Akt, ust UstrojAkta, por *service.PorukaAkta) {
	otisci, err := s.OtisciIspisa(ctx, a)
	if err != nil {
		por.GreskaPDF = err
		return
	}
	por.PDF = PDFAktaSaZigom(a, models.Terms(), ust, otisci)
}

// stranicaPoslijeSlanja vraća adresu na koju se ide poslije slanja, vrstu i
// tekst poruke
func stranicaPoslijeSlanja(natrag, oznaka string, proba, kopija bool, ishod *service.IshodSlanja, err error) (kamo, vrsta, poruka string) {
	if err != nil && ishod == nil {
		kamo = natragPoslijeGreske(natrag, ishod, err) // akt koji se upravo šalje označeni možda dobivaju
		if proba && errors.Is(err, service.ErrSlanjeUTijeku) {
			err = errProbaUzSlanje
		}
		return kamo, "error", err.Error()
	}
	poruka, prosla := porukaSlanja(oznaka, proba, kopija, ishod, err)
	if !prosla {
		return natragPoslijeGreske(natrag, ishod, err), "error", poruka
	}
	if proba {
		natrag += "&vrati=1" // izbor i adrese ostaju za pravo slanje (initZadrziUpisano)
	}
	return natrag, "success", poruka
}

// PostaPageData je stranica računa e-pošte
type PostaPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions
	ActiveNav   string
	ViewAsBanner
	SuccessMessage string
	ErrorMessage   string
	Upozorenje     string // lozinka je spremljena, ali prijava nije provjerena

	Podesena    bool
	Posluzitelj string
	Domena      string
	Racun       string
	RacunAt     time.Time
}

// ShowPosta prikazuje račun e-pošte za slanje akata
func (h *AktiHandler) ShowPosta(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.svc(w)
	if s == nil || u == nil {
		return
	}
	q := r.URL.Query()
	d := PostaPageData{CurrentUser: u, Permissions: perms, ActiveNav: "profile", ViewAsBanner: viewBanner(r),
		SuccessMessage: q.Get("success"), ErrorMessage: q.Get("error"), Upozorenje: q.Get("upozorenje"), Podesena: s.PostaPodesena(r.Context()), Posluzitelj: s.PostaPosluzitelj(r.Context()), Domena: s.PostaDomena(r.Context())}
	d.Racun, d.RacunAt = s.RacunPoste(r.Context(), u.ID.String())
	if err := h.tmplPosta.ExecuteTemplate(w, "posta_racun.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// naplatiPrijavePoste unaprijed broji prijave računa u domeni koje upis
// lozinke e-pošte potroši, zajedno s računom koji šalje PIN: upisano ime (ili
// adresa osobe), DOMENA\ime iz postavki i, bez domene, još jednom s domenom
// koju objavi poslužitelj. Vraća ključ računa u domeni (ishodPrijaveAD).
func naplatiPrijavePoste(ctx context.Context, s *service.AktService, u *models.User, korisnik string) (string, error) {
	korisnik = strings.TrimSpace(korisnik)
	if korisnik == "" {
		korisnik = u.Email
	}
	if korisnik == "" {
		return "", nil
	}
	n := len(s.Posta(ctx).Imena(korisnik))
	if prijavaBezDomene(korisnik) {
		n++
	}
	return naplatiPrijaveAD(u.ID.String(), korisnik, n)
}

// naplatiUpisPoste unaprijed broji upis lozinke e-pošte osobe (kljuc) i,
// preko naplati, prijave računa u domeni. Bez lozinke nema upisa koji bi se
// brojio, pa se rezervirani upis vraća; vraća se i kad prijave u domeni
// granica više ne dopušta. Vraća ključ računa u domeni (ishodPrijaveAD) i
// grešku s porukom za korisnika.
func naplatiUpisPoste(kljuc string, imaLozinku bool, naplati func() (string, error)) (string, error) {
	if err := rezervirajPonovnuLozinku(kljuc); err != nil {
		return "", err
	}
	if !imaLozinku {
		ponovnaLozinka.VratiSve(kljuc)
		return "", nil
	}
	kljucAD, err := naplati()
	if err != nil {
		ponovnaLozinka.VratiSve(kljuc)
		return "", errors.New(upperFirst(err.Error()) + ".")
	}
	return kljucAD, nil
}

// HandlePosta sprema korisničko ime i lozinku e-pošte
func (h *AktiHandler) HandlePosta(w http.ResponseWriter, r *http.Request) {
	u, _, _ := h.base(r)
	s := h.svc(w)
	if s == nil || u == nil {
		return
	}
	if r.FormValue("obrisi") == "1" {
		if err := s.ObrisiRacunPoste(r.Context(), u); err != nil {
			redirectWith(w, r, "/profile/posta", "error", err.Error())
			return
		}
		redirectWith(w, r, "/profile/posta", "success", "Lozinka e-pošte je obrisana s ovog računala.")
		return
	}
	// Svaki upis lozinke ide na poslužitelj tvrtke, koji nakon nekoliko krivih
	// sam zaključava račun u domeni: broji se svaki upis, jer se kriva lozinka
	// ne razlikuje pouzdano od nedostupnog poslužitelja; upis koji poslužitelj
	// primi vraća svoj pokušaj (ishodPrijaveAD)
	kljuc := kljucPonovneLozinke("posta", u.ID.String())
	kljucAD, err := naplatiUpisPoste(kljuc, r.FormValue("lozinka") != "", func() (string, error) {
		return naplatiPrijavePoste(r.Context(), s, u, r.FormValue("korisnik"))
	})
	if err != nil {
		redirectWith(w, r, "/profile/posta", "error", err.Error())
		return
	}
	upozorenje, err := s.SpremiRacunPoste(r.Context(), u, r.FormValue("korisnik"), r.FormValue("lozinka"))
	if kljucAD != "" {
		ishodPrijaveAD((err == nil && upozorenje == "") || service.PrijavaProsla(err), kljucAD, kljuc)
	}
	if err != nil {
		redirectWith(w, r, "/profile/posta", "error", err.Error())
		return
	}
	if upozorenje != "" {
		redirectWith(w, r, "/profile/posta", "upozorenje", upozorenje)
		return
	}
	redirectWith(w, r, "/profile/posta", "success", "Lozinka je provjerena i spremljena. Kad je u tvrtki promijeniš, upiši novu ovdje.")
}
