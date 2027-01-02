package web

// Promjene prava koje čekaju potvrdu, na stranici Stanje razmjene (Odluke
// (30. 10. 2026.), 1 i dopuna 16). Primljena promjena koja nekome daje ili
// oduzima zastavicu globalnog administratora ili dužnost uprave
// organizacije, ili mijenja lozinku ili uključenost računa globalnog
// administratora, ne ide na površinu dok o njoj ne odluči globalni
// administrator (repository/apply_ograda_prava.go). U mreži se odlučuje
// jednom, na računalu koje drži ključ mreže: odluka se potpiše tim ključem i
// razmjenom vrijedi svugdje (repository/apply_potvrda_prava.go). Na ostalim
// računalima mreže popis se samo vidi. Računalo koje nije u mreži odlučuje
// samo za sebe. Popis vidi samo globalni administrator, a odlučuje samo
// svojim očima, s ovog računala ili iz lokalne mreže, a izvana uz lozinku
// svog računa.

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
	"gocop/internal/repository"
)

// odlukaPravaNaStranici je koliko zadnjih odluka stranica pokazuje
const odlukaPravaNaStranici = 10

// potvrdePrava su baza i knjiga za potvrde promjena prava; baza se čita u
// trenutku zahtjeva, jer je uvoz baze zna zamijeniti
type potvrdePrava struct {
	baza    func() *sql.DB
	rec     *ledger.Recorder
	potpis  repository.PotpisMreze        // ključ mreže, kad ga ovo računalo drži
	lozinka func(uuid.UUID, string) error // lozinka računa za odluku izvana
	// uskladi preračuna istek privremenih dužnosti poslije odluke; nil kad ga nema
	uskladi func() error
}

// potvrdePrava su potvrde promjena prava ovog poslužitelja, s ključem
// mreže iz razmjene kad je ima
func (s *Server) potvrdePrava() *potvrdePrava {
	p := &potvrdePrava{baza: func() *sql.DB { return s.db }, rec: s.recorder, lozinka: s.authService.ProvjeriLozinku}
	if s.peersService != nil {
		p.potpis = s.peersService
	}
	if s.userService != nil {
		p.uskladi = s.userService.UskladiPrivremene
	}
	return p
}

// PravaPrikaz je blok „Promjene prava koje čekaju potvrdu”
type PravaPrikaz struct {
	Ceka         []repository.PromjenaPrava
	Odluke       []repository.PromjenaPrava
	Nacin        string // gdje se odlučuje (repository.Odluka*)
	Nudi         bool   // gumbi Potvrdi i Odbij: globalni administrator svojim očima
	TraziLozinku bool   // izvana odluka traži lozinku računa
	Zabrana      string // zašto gumba nema
	// PrijelazCeka su računi zbog kojih ovo računalo još nije potpisalo
	// prava za cijelu mrežu (repository.PrijelazCeka)
	PrijelazCeka []string
	// BezRacuna su dužnosti koje na ovom računalu ne vrijede jer njihova
	// računa ovdje nema (repository.DuznostiBezRacuna)
	BezRacuna []string
	Greska    string
}

// Kljucem, Drugdje i Ovdje kažu predlošku gdje se odlučuje
func (p *PravaPrikaz) Kljucem() bool { return p.Nacin == repository.OdlukaKljucem }
func (p *PravaPrikaz) Drugdje() bool { return p.Nacin == repository.OdlukaDrugdje }
func (p *PravaPrikaz) Ovdje() bool   { return p.Nacin == repository.OdlukaOvdje }

// porukaOdlukeDrugdje kaže gdje se odlučuje kad ovo računalo ne drži ključ
// mreže
const porukaOdlukeDrugdje = "O ovim promjenama odlučuje globalni administrator na računalu koje drži ključ mreže. " +
	"Kad ondje potvrdi ili odbije, odluka stigne ovamo razmjenom i ovdje vrijedi bez nove potvrde."

// porukaLozinkePrava je odgovor kad izvana nedostaje lozinka računa
const porukaLozinkePrava = "Izvana se o promjeni prava odlučuje samo uz lozinku tvog računa. Upiši je pa pokušaj ponovno."

// zabranaOdlukePrava je razlog zbog kojeg ovaj zahtjev ne smije potvrditi
// ni odbiti promjenu prava; prazno kad smije
func zabranaOdlukePrava(r *http.Request) string {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if perms == nil || !perms.IsGlobalAdmin {
		return "Promjene prava potvrđuje samo globalni administrator."
	}
	if gleda, _ := r.Context().Value(contextKeyViewing).(bool); gleda {
		return "Promjene prava potvrđuju se svojim očima, ne tuđim."
	}
	return ""
}

// nacin kaže gdje se na ovom računalu odlučuje o promjenama prava
func (p *potvrdePrava) nacin(r *http.Request) (string, error) {
	return repository.NacinOdlukePrava(r.Context(), p.baza(), p.potpis)
}

// dodajPrava puni blok promjena prava, samo za globalnog administratora
func (h *SyncHandler) dodajPrava(r *http.Request, data *SyncPageData) {
	if h.prava == nil || data.Permissions == nil || !data.Permissions.IsGlobalAdmin {
		return
	}
	p := &PravaPrikaz{Zabrana: zabranaOdlukePrava(r), TraziLozinku: klijentIz(r).Izvana()}
	nacin, err := h.prava.nacin(r)
	// bez ključa mreže stranica kaže gdje se odlučuje (Nacin), bez gumba
	p.Nacin = nacin
	p.Nudi = p.Zabrana == "" && err == nil && nacin != repository.OdlukaDrugdje
	ceka, odluke, e := repository.PromjenePrava(r.Context(), h.prava.baza(), h.prava.rec, h.prava.potpis, odlukaPravaNaStranici)
	prijelaz, ep := repository.PrijelazCeka(r.Context(), h.prava.baza(), h.prava.potpis)
	bezRacuna, eb := repository.DuznostiBezRacuna(r.Context(), h.prava.baza(), h.prava.potpis)
	if err = errors.Join(err, e, ep, eb); err != nil {
		log.Printf("razmjena: promjene prava nisu pročitane: %v", err)
		p.Greska = "Promjene prava nisu pročitane. Osvježi stranicu. Ako se ponovi, razlog je u dnevniku programa."
	}
	p.Ceka, p.Odluke, p.PrijelazCeka, p.BezRacuna = ceka, odluke, prijelaz, bezRacuna
	data.Prava = p
}

// odlukePrava su odluke koje obrazac šalje
var odlukePrava = map[string]struct {
	radnja func(*potvrdePrava, *http.Request, string, string) error
	gotovo map[string]string // poruka po mjestu odluke
}{
	"potvrdi": {func(p *potvrdePrava, r *http.Request, id, tko string) error {
		return repository.PotvrdiPromjenuPrava(r.Context(), p.baza(), p.rec, p.potpis, id, tko)
	}, map[string]string{
		repository.OdlukaOvdje:   "Promjena je potvrđena i vrijedi na ovom računalu.",
		repository.OdlukaKljucem: "Promjena je potvrđena ključem mreže. Vrijedi ovdje, a na ostalim računalima čim im stigne razmjenom.",
	}},
	// zakašnjelo oduzimanje provodi se novom izmjenom, samo uz ključ mreže
	"provedi": {func(p *potvrdePrava, r *http.Request, id, tko string) error {
		if err := p.kaoNaStranici(r, id); err != nil {
			return err
		}
		return repository.PotvrdiPromjenuPrava(r.Context(), p.baza(), p.rec, p.potpis, id, tko)
	}, map[string]string{
		repository.OdlukaKljucem: "Oduzimanje je provedeno i potpisano ključem mreže. Vrijedi ovdje, a na ostalim računalima čim im stigne razmjenom.",
	}},
	"odbij": {func(p *potvrdePrava, r *http.Request, id, tko string) error {
		return repository.OdbijPromjenuPrava(r.Context(), p.baza(), p.rec, p.potpis, id, tko)
	}, map[string]string{
		repository.OdlukaOvdje:   "Promjena je odbijena. Ostaje zapisana, ali na ovom računalu ne vrijedi.",
		repository.OdlukaKljucem: "Promjena je odbijena ključem mreže. Ostaje zapisana, ali ne vrijedi ni ovdje ni na ostalim računalima.",
	}},
}

// errStigloJos: popis oduzimanja više nije onaj koji je stranica pokazala
var errStigloJos = errors.New("popis oduzimanja za taj račun u međuvremenu se promijenio. Pregledaj ga pa pokušaj ponovno.")

// kaoNaStranici javlja grešku kad bi se uz promjenu id sad provelo nešto drugo
// od onoga što je stranica pokazala, npr. jer je razmjenom stiglo još jedno
// oduzimanje istog računa
func (p *potvrdePrava) kaoNaStranici(r *http.Request, id string) error {
	ceka, _, err := repository.PromjenePrava(r.Context(), p.baza(), p.rec, p.potpis, 0)
	for _, c := range ceka {
		if err == nil && c.VersionID == id && c.Provodi != r.FormValue("provodi") {
			err = errStigloJos
		}
	}
	return err
}

// handleOdlukaPrava potvrđuje ili odbija jednu promjenu prava
// (POST /sinkronizacija/prava)
func (h *SyncHandler) handleOdlukaPrava(w http.ResponseWriter, r *http.Request) {
	if z := zabranaOdlukePrava(r); z != "" {
		http.Error(w, z, http.StatusForbidden)
		return
	}
	o, ima := odlukePrava[r.FormValue("odluka")]
	if !ima || h.prava == nil {
		http.Error(w, "Nepoznata odluka", http.StatusBadRequest)
		return
	}
	nacin, err := h.prava.nacin(r)
	if err == nil && nacin == repository.OdlukaDrugdje {
		http.Error(w, porukaOdlukeDrugdje, http.StatusForbidden)
		return
	}
	if err == nil {
		err = h.prava.lozinkaIzvana(r)
	}
	id, tko := strings.TrimSpace(r.FormValue("verzija")), korisnikZahtjeva(r)
	if err == nil {
		err = h.prava.odluci(r, o.radnja, id, tko)
	}
	if err != nil {
		log.Printf("razmjena: odluka o promjeni prava %q nije zapisana: %v", id, err)
		redirectWith(w, r, "/sinkronizacija#prava", "error", odlukaNijeZapisana(err))
		return
	}
	log.Printf("razmjena: promjenu prava %s (%s) odlučio %q, s adrese %s", id, r.FormValue("odluka"), tko, klijentIz(r).String())
	redirectWith(w, r, "/sinkronizacija#prava", "success", o.gotovo[nacin])
}

// odluci zapisuje odluku, pa odmah preračuna istek privremenih dužnosti: potvrđeno
// produženje inače bi vrijedilo tek od sljedećeg redovnog kruga. Odluka je tada već
// zapisana, pa se greška preračuna samo bilježi (krug ga ponavlja).
func (p *potvrdePrava) odluci(r *http.Request, radnja func(*potvrdePrava, *http.Request, string, string) error, id, tko string) error {
	if err := radnja(p, r, id, tko); err != nil || p.uskladi == nil {
		return err
	}
	if err := p.uskladi(); err != nil {
		log.Printf("privremene dužnosti nakon odluke o promjeni prava %s: %v", id, err)
	}
	return nil
}

// greskeZaOsobu su greške odluke kojima je tekst napisan za osobu koja odlučuje.
// Svaka druga (npr. kvar baze) piše samo u dnevniku programa.
var greskeZaOsobu = []error{repository.ErrNemaPromjenePrava, repository.ErrPromjenaPravaNijeZadnja, repository.ErrZadnjiAdministrator,
	repository.ErrOdlukaNaRacunaluSKljucem, repository.ErrRacunCekaPotvrdu, repository.ErrDuznostCekaPotvrdu, repository.ErrDuznostBezRacuna,
	repository.ErrRacunNijePregledan, ledger.ErrNovijaShema, razmjena.ErrBezKljucaMreze, errStigloJos, errLozinkaPrava}

// errLozinkaPrava prati svaku grešku provjere lozinke uz odluku izvana
var errLozinkaPrava = errors.New("lozinka uz odluku o promjeni prava")

// greskaLozinkePrava je errLozinkaPrava s tekstom za osobu
type greskaLozinkePrava struct{ error }

func (greskaLozinkePrava) Is(target error) bool { return target == errLozinkaPrava }

// odlukaNijeZapisana je poruka o odluci koja nije prošla. Greška o satu već
// počinje onim što se nije dogodilo, pa ide bez uvoda.
func odlukaNijeZapisana(err error) string {
	if errors.Is(err, repository.ErrSatOdluke) {
		return velikoSlovo(repository.ErrSatOdluke.Error())
	}
	if !slices.ContainsFunc(greskeZaOsobu, func(z error) bool { return errors.Is(err, z) }) {
		return "Odluka nije zapisana. Pokušaj ponovno. Ako se ponovi, razlog je u dnevniku programa."
	}
	return "Odluka nije zapisana: " + err.Error()
}

// lozinkaIzvana: izvana se o promjeni prava odlučuje uz lozinku računa,
// kao pri primanju u mrežu; odbijeni pokušaj ide u dnevnik programa
func (p *potvrdePrava) lozinkaIzvana(r *http.Request) error {
	err := lozinkaIzvana(r, p.lozinka, prijavljeni(r), r.FormValue("lozinka_racuna"))
	if err == nil {
		return nil
	}
	log.Printf("razmjena: odluka o promjeni prava izvana bez točne lozinke računa odbijena: %q, s adrese %s",
		opisOsobe(prijavljeni(r)), klijentIz(r).String())
	if errors.Is(err, errLozinkaIzvana) {
		err = errors.New(porukaLozinkePrava)
	}
	return greskaLozinkePrava{err}
}
