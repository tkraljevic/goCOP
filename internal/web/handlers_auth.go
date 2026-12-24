package web

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strings"
	"sync"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	authService  *service.AuthService
	tmpl         *template.Template
	limiter      *loginLimiter
	support      SupportContact
	adminContact func() (name, phone, email string, ok bool)
	upisan       func() models.KontaktPomoci                                 // kontakt za pomoć sa stranice Nazivi; nil = ne čita se
	fresh        func() bool                                                 // čvor bez djelatnika: prijava nudi uparivanje s uredom
	prekljucaj   func(ctx context.Context, userID, stara, nova string) error // potpisni ključ prati lozinku
	drugiKorak   func() *service.DrugiKorak                                  // PIN za prijavu izvana; nil = nema ga
	tmplPIN      *template.Template                                          // stranica upisa PIN-a ili koda
	// računi sa starom zajedničkom početnom lozinkom, za administratora; nil = ne bilježe se
	stareLozinke *stareLozinke
	// mijenjaLozinku drži promjenu lozinke i potpisnog ključa zajedno
	mijenjaLozinku sync.Mutex
}

// SetPrekljucaj daje rukovatelju način da uz promjenu lozinke prekljuca
// potpisni ključ osobe
func (h *AuthHandler) SetPrekljucaj(f func(ctx context.Context, userID, stara, nova string) error) {
	h.prekljucaj = f
}

// SupportContact je kontakt za pomoć oko prijave. Osoba je ona koju je
// administrator upisao na stranici Nazivi, a kad je nema, glavni administrator iz
// registra djelatnika, pa se mijenja s njim; centar i
// njegov telefon su postavke čvora, jer program pokriva cijelu Hrvatsku, a
// dežurni operater je uvijek operater jednog centra
type SupportContact struct {
	Name        string
	Phone       string
	PhoneLink   string
	Email       string
	Center      string
	CenterPhone string
	CenterLink  string
	// Upisan: osobu je administrator upisao u Nazivima i ne mora biti administrator
	Upisan bool
}

// HasPerson javlja ima li čvor upisanu osobu za pomoć oko prijave
func (s SupportContact) HasPerson() bool { return s.Name != "" && (s.Phone != "" || s.Email != "") }

// HasCenter javlja treba li prikazati redak o dežurnom operateru
func (s SupportContact) HasCenter() bool { return s.Center != "" && s.CenterPhone != "" }

func NewAuthHandler(authService *service.AuthService, tmpl *template.Template) *AuthHandler {
	return &AuthHandler{
		authService: authService,
		tmpl:        tmpl,
		limiter:     newLoginLimiter(),
	}
}

type LoginPageData struct {
	Error   string
	Success string
	Support SupportContact
	Fresh   bool // računalo još nema djelatnike, pa mu treba uparivanje
}

// SetSupport daje rukovatelju kontakt centra ovog čvora
func (h *AuthHandler) SetSupport(c SupportContact) { h.support = c }

// SetFresh daje rukovatelju provjeru je li čvor svjež (bez djelatnika)
func (h *AuthHandler) SetFresh(f func() bool) { h.fresh = f }

func (h *AuthHandler) isFresh() bool { return h.fresh != nil && h.fresh() }

// svjezLokalno javlja treba li stranica prijave ponuditi uparivanje bez
// prijave: samo svjež čvor i samo izravnom klijentu, jer kroz tunel
// uparivanja bez prijave nema (handlers_pairing.go)
func (h *AuthHandler) svjezLokalno(r *http.Request) bool {
	return klijentIz(r).IzLokalneMreze() && h.isFresh()
}

// prikaziPrijavu iscrtava stranicu prijave s porukom
func (h *AuthHandler) prikaziPrijavu(w http.ResponseWriter, r *http.Request, status int, poruka string) {
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	iscrtajPrijavu(h.tmpl, w, "login.html", LoginPageData{Error: poruka, Support: h.supportNow(), Fresh: h.svjezLokalno(r)}, "prijava: stranica prijave")
}

// iscrtajPrijavu iscrtava stranicu prijave ili PIN-a. Predložak koji se ne da
// iscrtati zapisuje se u dnevnik pod opisom: zaglavlja su već poslana, pa
// drugog odgovora nema, a bez retka u dnevniku prazna stranica ne bi ostavila
// traga.
func iscrtajPrijavu(t *template.Template, w http.ResponseWriter, ime string, podaci any, opis string) {
	if err := t.ExecuteTemplate(w, ime, podaci); err != nil {
		log.Printf("%s: %v", opis, err)
	}
}

// porukaStareLozinke odbija prijavu starom zajedničkom početnom lozinkom,
// odakle god stigla
const porukaStareLozinke = "Ovaj račun još ima staru zajedničku lozinku i zato je zaključan. Zamoli administratora da ti poništi lozinku i preda novu privremenu. Ako si ti jedini administrator, na računalu na kojem goCOP radi pokreni gocop -ponisti-lozinku sa svojim korisničkim imenom."

// SetAdminContact daje rukovatelju izvor kontakta glavnog administratora
func (h *AuthHandler) SetAdminContact(f func() (name, phone, email string, ok bool)) {
	h.adminContact = f
}

// SetKontaktPomoci daje rukovatelju izvor kontakta upisanog u Nazivima
func (h *AuthHandler) SetKontaktPomoci(f func() models.KontaktPomoci) { h.upisan = f }

// supportNow slaže kontakt za stranicu prijave i Pomoć: osoba iz Naziva,
// a kad nije upisana, iz registra u ovom trenutku; centar iz postavki
func (h *AuthHandler) supportNow() SupportContact {
	c := h.support
	if h.upisan != nil {
		if k := h.upisan(); k.Upisan() {
			c.Name, c.Phone, c.PhoneLink, c.Email, c.Upisan = k.Ime, k.Telefon, TelLink(k.Telefon), k.Eposta, true
			return c
		}
	}
	if h.adminContact != nil {
		if name, phone, email, ok := h.adminContact(); ok {
			c.Name, c.Phone, c.PhoneLink, c.Email = name, phone, TelLink(phone), email
		}
	}
	return c
}

// TelLink pretvara telefon kako ga ljudi pišu u oblik za poveznicu tel:
func TelLink(s string) string {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	switch {
	case digits == "":
		return ""
	case strings.HasPrefix(digits, "00"):
		// međunarodni prefiks: „00385 31…” je „+385 31…”
		return "+" + digits[2:]
	case strings.HasPrefix(digits, "0"):
		return "+385" + digits[1:]
	}
	return "+" + digits
}

// ShowLogin prikazuje formu za prijavu
func (h *AuthHandler) ShowLogin(w http.ResponseWriter, r *http.Request) {
	// Ako je već prijavljen, preusmjeri na početnu stranicu
	if cookie, err := r.Cookie(imeKolacicaSesije); err == nil {
		if sessionID, err := uuid.Parse(cookie.Value); err == nil {
			if _, _, err := h.authService.AuthenticateSession(sessionID); err == nil {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
		}
	}

	h.prikaziPrijavu(w, r, http.StatusOK, "")
}

// HandleLogin obrađuje unos korisničkog imena i lozinke
func (h *AuthHandler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.prikaziPrijavu(w, r, http.StatusOK, "Neispravan zahtjev")
		return
	}

	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	klijent := klijentIz(r)
	ip := klijent.String()
	keys := kljuceviPrijave(username, klijent)

	// Previše neuspjeha: odgovor je isti bez obzira na to postoji li ime,
	// da se iz njega ne može zaključiti tko ima račun. Pokušaj se broji prije
	// provjere lozinke, pa ni istodobni zahtjevi ne prolaze granicu.
	if ok, wait := h.limiter.Rezerviraj(keys...); !ok {
		minutes := int(wait.Minutes()) + 1
		h.prikaziPrijavu(w, r, http.StatusTooManyRequests, fmt.Sprintf("Previše neuspjelih pokušaja prijave. Pokušaj ponovno za %d min.", minutes))
		return
	}

	// Deaktiviran račun javlja se tek nakon točne lozinke, inače bi poruka
	// otkrila da ime postoji; i on ostaje brojen kao neuspjeh
	user, err := h.authService.ProvjeriPrijavu(username, password)
	if errors.Is(err, service.ErrStaraLozinka) {
		// lozinka je točna, pa se ne broji kao pogađanje imena; brojač adrese
		// ostaje, da se s jedne adrese ne može bez granice tražiti koji
		// računi još imaju staru lozinku
		h.limiter.VratiSve(bezAdrese(keys)...)
		h.stareLozinke.zabiljezi(user)
		h.prikaziPrijavu(w, r, http.StatusForbidden, porukaStareLozinke)
		return
	}
	if err != nil {
		errMsg := "Neispravno korisničko ime ili lozinka"
		if errors.Is(err, service.ErrAccountInactive) {
			errMsg = "Korisnički račun je isključen"
		}
		h.prikaziPrijavu(w, r, http.StatusOK, errMsg)
		return
	}
	h.limiter.VratiSve(keys...) // točna lozinka nije neuspjeh

	// Izvana, kad je PIN uključen, točna lozinka otvara samo prijavu na
	// čekanju; brojač imena ostaje dok ne prođe i PIN ili kod, inače bi
	// ukradena lozinka brisala brojač pogađanja PIN-a. Zapamćeno računalo
	// preskače samo PIN, lozinka je već provjerena.
	if dk := h.dk(); dk.TrebaDrugiKorak(r.Context(), klijent.Izvana()) &&
		!dk.ProvjeriRacunalo(r.Context(), user, vrijednostKolacica(r, imeKolacicaRacunala), ip) {
		h.zapocniDrugiKorak(w, r, dk, user, ip)
		return
	}

	h.otvoriPrijavu(w, r, user, keys)
}

// bezAdrese su ključevi prijave bez brojača adrese
func bezAdrese(keys []string) []string {
	var ostali []string
	for _, k := range keys {
		if !strings.HasPrefix(k, kljucAdresa) {
			ostali = append(ostali, k)
		}
	}
	return ostali
}

// otvoriPrijavu pušta osobu u program nakon što je prošla sve korake
// prijave: briše brojač imena, otvara sesiju i vodi dalje
func (h *AuthHandler) otvoriPrijavu(w http.ResponseWriter, r *http.Request, user *models.User, keys []string) {
	// Briše se brojač imena, ne i adrese: inače bi napadač s jednim pravim
	// računom između pokušaja na tuđe brisao vlastitu adresu
	for _, k := range bezAdrese(keys) {
		h.limiter.Reset(k)
	}

	session, err := h.authService.OtvoriSesiju(user, klijentIz(r).String(), r.UserAgent())
	if err != nil {
		h.prikaziPrijavu(w, r, http.StatusInternalServerError, "Prijava nije uspjela: "+err.Error())
		return
	}
	postaviSesiju(w, r, session.ID.String(), session.ExpiresAt)

	// S privremenom lozinkom prvo na promjenu lozinke, tek onda u program
	if user.MustChangePassword {
		http.Redirect(w, r, "/profile?force=1#lozinka", http.StatusSeeOther)
		return
	}
	// Nakon prijave svi prvo dolaze na početnu stranicu; ona prikazuje sadržaj
	// prilagođen ulozi korisnika i odatle vodi u pojedine module.
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// HandleLogout odjavljuje korisnika i briše kolačić; s njim i prijavu na
// čekanju, a zapamćeno računalo ostaje
func (h *AuthHandler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(imeKolacicaSesije); err == nil {
		if sessionID, err := uuid.Parse(cookie.Value); err == nil {
			_ = h.authService.Logout(sessionID)
		}
	}

	obrisiSesiju(w, r)
	if _, err := r.Cookie(imeKolacicaPrijave); err == nil {
		obrisiPrijavuNaCekanju(w, r)
	}

	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// HandleChangePassword obrađuje promjenu lozinke trenutno prijavljenog korisnika
func (h *AuthHandler) HandleChangePassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, ok := ctx.Value(contextKeyUser).(*models.User)
	if !ok || currUser == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	returnURL := odjeljakProfila(povratnaAdresaProfila(r, "/"), "lozinka")

	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, returnURL, "error", "Neispravan zahtjev")
		return
	}

	currentPassword := r.FormValue("current_password")
	newPassword := r.FormValue("new_password")
	confirmPassword := r.FormValue("confirm_password")

	if newPassword != confirmPassword {
		redirectWith(w, r, returnURL, "error", "Nova lozinka i potvrda lozinke se ne podudaraju")
		return
	}

	// Trenutna lozinka se provjerava prvo i s ograničenjem pokušaja: ukradena
	// sesija ne smije biti proročište za pogađanje lozinke
	err := uzGranicuPonovne(kljuceviLozinkeRacuna(ctx, currUser.ID.String()), func() error { return h.authService.ProvjeriLozinku(currUser.ID, currentPassword) })
	if err != nil {
		redirectWith(w, r, returnURL, "error", err.Error())
		return
	}

	// potpisni ključ je zaključan lozinkom: prvo se prekljuca, pa se lozinka
	// mijenja; ako prekljucavanje ne uspije, ni lozinka se ne mijenja. Pravila
	// nove lozinke provjeravaju se prije, da ključ ne ostane zaključan
	// lozinkom koju račun odbije.
	if err := service.ProvjeriNovuLozinku(currentPassword, newPassword); err != nil {
		redirectWith(w, r, returnURL, "error", err.Error())
		return
	}
	if err := h.promijeniLozinkuIKljuc(ctx, currUser.ID, currentPassword, newPassword); err != nil {
		redirectWith(w, r, returnURL, "error", err.Error())
		return
	}

	redirectWith(w, r, returnURL, "success", "Lozinka je uspješno promijenjena! Ako je ovdje bila spremljena lozinka e-pošte tvrtke, upiši je ponovno (Profil › E-pošta tvrtke).")
}

// promijeniLozinkuIKljuc zaključa potpisni ključ novom lozinkom pa promijeni
// lozinku računa. Kad se lozinka ne upiše, ključ se vraća na trenutnu: inače
// bi ga otvarala lozinka koja ne vrijedi. Ide jedna promjena za drugom, da
// druga istodobna ne vrati ključ na staru nakon što je prva uspjela.
func (h *AuthHandler) promijeniLozinkuIKljuc(ctx context.Context, id uuid.UUID, trenutna, nova string) error {
	h.mijenjaLozinku.Lock()
	defer h.mijenjaLozinku.Unlock()
	prekljucaj := h.prekljucaj
	if prekljucaj == nil {
		prekljucaj = func(context.Context, string, string, string) error { return nil }
	}
	if err := prekljucaj(ctx, id.String(), trenutna, nova); err != nil {
		return fmt.Errorf("Lozinka nije promijenjena: %w", err)
	}
	// ostale prijave se gase, ova ostaje
	sessionID, _ := ctx.Value(contextKeySession).(uuid.UUID)
	err := h.authService.ChangePassword(id, trenutna, nova, sessionID)
	if err == nil || errors.Is(err, service.ErrLozinkaPromijenjena) {
		return err
	}
	if h.authService.ProvjeriLozinku(id, nova) == nil {
		return nil // istu je lozinku upravo upisao drugi zahtjev, pa i ključ ostaje na njoj
	}
	log.Printf("promjena lozinke računa %s: %v", id, err)
	// i kad je preglednik u međuvremenu odustao
	if e := prekljucaj(context.WithoutCancel(ctx), id.String(), nova, trenutna); e != nil {
		log.Printf("promjena lozinke računa %s: ključ nije vraćen na dosadašnju: %v", id, e)
		return errKljucNaNovojLozinci
	}
	return razlogNeupisaneLozinke(err)
}

// errKljucNaNovojLozinci: lozinka nije upisana, a ni ključ se nije dao vratiti
var errKljucNaNovojLozinci = errors.New("Lozinka nije promijenjena: prijavljuj se dosadašnjom. Ako imaš potpisni ključ, sad ga možda otvara samo nova lozinka, " +
	"pa potpisivanje neće raditi. Ponovno promijeni lozinku i upiši istu novu; ako ne uspije, javi administratoru.")

// razlogNeupisaneLozinke je poruka zašto lozinka nije promijenjena; tehnički
// uzrok je u dnevniku programa
func razlogNeupisaneLozinke(err error) error {
	switch {
	case errors.Is(err, bcrypt.ErrPasswordTooLong):
		return errors.New("Lozinka nije promijenjena jer je nova preduga. Upiši kraću: najviše 72 znaka, a slova č, ć, đ, š i ž broje se kao dva.")
	case errors.Is(err, service.ErrKrivaLozinka):
		return errors.New("Nova lozinka nije spremljena jer je tvoja lozinka maloprije promijenjena, npr. u drugoj kartici ili na drugom računalu. Vrijedi lozinka upisana ondje. Ako to nisi bio ti, odmah javi administratoru.")
	case errors.Is(err, repository.ErrRacunCekaPotvrdu):
		return errors.New("Lozinka nije promijenjena, vrijedi dosadašnja. Za tvoj račun čeka potvrda promjene prava. " +
			"Zamoli globalnog administratora da o njoj odluči na stranici Stanje razmjene, pa ponovno promijeni lozinku.")
	}
	return errors.New("Lozinka nije promijenjena jer je računalo nije uspjelo spremiti. Vrijedi dosadašnja. Pokušaj ponovno, a ako se ponovi, javi administratoru.")
}

// HandleViewAs pokreće pregled programa očima odabranog djelatnika
func (h *AuthHandler) HandleViewAs(w http.ResponseWriter, r *http.Request) {
	sessionID, ok := r.Context().Value(contextKeySession).(uuid.UUID)
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	realUser, _ := r.Context().Value(contextKeyRealUsr).(*models.User)
	if !ok || realUser == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Ovlasti iz konteksta su ovlasti onoga čijim se očima gleda; pravo na
	// pokretanje pregleda ima prijavljeni administrator, pa se traže njegove.
	if viewing, _ := r.Context().Value(contextKeyViewing).(bool); viewing {
		var err error
		perms, err = h.authService.PermissionsFor(realUser.ID)
		if err != nil {
			http.Error(w, "Greška pri provjeri ovlasti: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	targetID, err := uuid.Parse(r.PathValue("userID"))
	if err != nil {
		http.Error(w, "Neispravan identifikator djelatnika", http.StatusBadRequest)
		return
	}

	if err := h.authService.StartViewingAs(sessionID, perms, targetID); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
}

// HandleStopViewAs vraća administratora njegovim vlastitim očima
func (h *AuthHandler) HandleStopViewAs(w http.ResponseWriter, r *http.Request) {
	sessionID, ok := r.Context().Value(contextKeySession).(uuid.UUID)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := h.authService.StopViewingAs(sessionID); err != nil {
		http.Error(w, "Greška pri povratku: "+err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, povratnaPutanja(r.FormValue("back"), "/users"), http.StatusSeeOther)
}
