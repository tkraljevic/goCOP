package web

// Ključevi za pomoćnika na Profilu (Odluke (29. 11. 2026.), 2): svaki
// korisnik sam izrađuje i opoziva svoje ključeve, bez administratora. Novi
// ključ se pokaže samo jednom, na stranici odmah iza izrade. Tuđim očima
// ključevi se ne vide i ne mijenjaju; administrator tuđe ključeve ne vidi.

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/service"
)

// putKljucaPomocnika je stranica s novim ključem: odgovor na POST, bez GET-a
const putKljucaPomocnika = "/profile/kljucevi-pomocnika"

// natragPomocnik je odjeljak ključeva na Profilu
const natragPomocnik = "/profile#pomocnik"

// ProfilPomocnika je odjeljak „Ključevi za pomoćnika” vlastitog profila
type ProfilPomocnika struct {
	TudjimOcima bool
	Kljucevi    []RedakKljuca
	Stanje      string              // u popisu odjeljaka: „2 ključa · zadnji danas u 09:12”
	Novi        *NoviKljucPomocnika // upravo izrađen ključ, samo na stranici iza izrade
	Greska      string
}

// RedakKljuca je jedan ključ u popisu
type RedakKljuca struct {
	ID       string
	Ime      string
	Izraden  string // „26. 10. 2026.” ili „danas u 09:31”
	Upotreba string // „zadnji put danas u 09:12” ili „još nije upotrijebljen”
	Upis     bool   // ključ smije i upisivati
}

// NoviKljucPomocnika je ključ koji se pokazuje jedini put
type NoviKljucPomocnika struct {
	Ime   string
	Kljuc string
}

// SetKljuceviPomocnika spaja profil s ključevima pomoćnika; nil dok
// pomoćnik nije pokrenut
func (h *UsersHandler) SetKljuceviPomocnika(f func() *pomocnik.Kljucevi) { h.kljuceviPomocnika = f }

// kljucevi su ključevi pomoćnika, nil kad nisu spojeni
func (h *UsersHandler) kljucevi() *pomocnik.Kljucevi {
	if h.kljuceviPomocnika == nil {
		return nil
	}
	return h.kljuceviPomocnika()
}

// profilPomocnika slaže odjeljak ključeva za stvarnu osobu; nil kad
// pomoćnik nije pokrenut
func (h *UsersHandler) profilPomocnika(r *http.Request, novi *NoviKljucPomocnika) *ProfilPomocnika {
	k := h.kljucevi()
	if k == nil {
		return nil
	}
	u, viewing := stvarnaOsoba(r)
	if viewing || u == nil {
		return &ProfilPomocnika{TudjimOcima: true}
	}
	p := &ProfilPomocnika{Novi: novi}
	kljucevi, err := k.Popis(r.Context(), u.ID.String())
	if err != nil {
		log.Printf("ključevi pomoćnika: %v", err)
		p.Greska = "Ključevi se trenutno ne mogu pročitati. Pokušaj ponovno za koji trenutak."
	}
	p.Kljucevi, p.Stanje = retciKljuceva(kljucevi, time.Now())
	return p
}

// retciKljuceva su retci popisa i stanje za popis odjeljaka
func retciKljuceva(kljucevi []pomocnik.KljucPomocnika, sad time.Time) ([]RedakKljuca, string) {
	var retci []RedakKljuca
	var zadnja time.Time
	for _, k := range kljucevi {
		red := RedakKljuca{ID: k.ID, Ime: k.Ime, Izraden: izradenKljuca(k.Izraden, sad), Upotreba: "još nije upotrijebljen",
			Upis: k.Upis}
		if k.ZadnjaUpotreba != nil {
			red.Upotreba = "zadnji put " + kadKljuca(*k.ZadnjaUpotreba, sad)
			zadnja = maxVrijeme(zadnja, *k.ZadnjaUpotreba)
		}
		retci = append(retci, red)
	}
	return retci, stanjeKljuceva(len(kljucevi), zadnja, sad)
}

// stanjeKljuceva: „nema ključeva”, „1 ključ”, „2 ključa · zadnji danas u 09:12”
func stanjeKljuceva(n int, zadnja, sad time.Time) string {
	if n == 0 {
		return "nema ključeva"
	}
	s := fmt.Sprintf("%d %s", n, models.UzBrojHR(n, "ključ", "ključa", "ključeva"))
	if !zadnja.IsZero() {
		s += " · zadnji " + kadKljuca(zadnja, sad)
	}
	return s
}

// izradenKljuca: „danas u 09:31”, „jučer u 18:40”, inače samo dan
// „26. 10. 2026.”
func izradenKljuca(t, sad time.Time) string {
	if kad := kadKljuca(t, sad); strings.HasPrefix(kad, "danas") || strings.HasPrefix(kad, "jučer") {
		return kad
	}
	return danHR(t.In(models.Zagreb))
}

// kadKljuca: „danas u 09:12”, „jučer u 09:12”, inače „26. 10. 2026. u 09:12”
func kadKljuca(t, sad time.Time) string {
	lt, ls := t.In(models.Zagreb), sad.In(models.Zagreb)
	sat := " u " + lt.Format("15:04")
	switch danHR(lt) {
	case danHR(ls):
		return "danas" + sat
	case danHR(ls.AddDate(0, 0, -1)):
		return "jučer" + sat
	}
	return danHR(lt) + sat
}

// osobaZaKljuc je stvarna osoba koja radi s ključevima, vlastitim očima
func (h *UsersHandler) osobaZaKljuc(r *http.Request) (*models.User, *pomocnik.Kljucevi, error) {
	k := h.kljucevi()
	u, viewing := stvarnaOsoba(r)
	switch {
	case k == nil:
		return nil, nil, errors.New("Pomoćnik nije pokrenut na ovom računalu, pa se ključevi sada ne mogu izraditi ni opozvati.")
	case u == nil:
		return nil, nil, service.ErrUserNotFound
	case viewing:
		return nil, nil, errors.New("Ključevi se ne izrađuju ni ne opozivaju tuđim očima. Vrati se svojim očima.")
	}
	return u, k, nil
}

// HandleNoviKljucPomocnika izrađuje ključ i pokaže ga jednom
func (h *UsersHandler) HandleNoviKljucPomocnika(w http.ResponseWriter, r *http.Request) {
	u, k, err := h.osobaZaKljuc(r)
	if err != nil {
		redirectWith(w, r, natragPomocnik, "error", err.Error())
		return
	}
	tajna, kp, err := k.Izradi(r.Context(), u.ID.String(), r.FormValue("ime"))
	if err != nil {
		redirectWith(w, r, natragPomocnik, "error", porukaKljuca(err))
		return
	}
	h.prikaziProfil(w, r, jednomNaProfilu{kljuc: &NoviKljucPomocnika{Ime: kp.Ime, Kljuc: tajna}})
}

// HandleOpozoviKljucPomocnika opoziva vlastiti ključ
func (h *UsersHandler) HandleOpozoviKljucPomocnika(w http.ResponseWriter, r *http.Request) {
	u, k, err := h.osobaZaKljuc(r)
	if err != nil {
		redirectWith(w, r, natragPomocnik, "error", err.Error())
		return
	}
	if err := k.Opozovi(r.Context(), u.ID.String(), r.PathValue("id")); err != nil {
		redirectWith(w, r, natragPomocnik, "error", porukaKljuca(err))
		return
	}
	redirectWith(w, r, natragPomocnik, "success", "Ključ je opozvan. Program koji ga koristi više ne može čitati goCOP.")
}

// HandleUpisKljucaPomocnika uključuje ili isključuje upis na vlastitom
// ključu (upis=1 uključuje, sve ostalo isključuje)
func (h *UsersHandler) HandleUpisKljucaPomocnika(w http.ResponseWriter, r *http.Request) {
	u, k, err := h.osobaZaKljuc(r)
	if err != nil {
		redirectWith(w, r, natragPomocnik, "error", err.Error())
		return
	}
	upis := r.FormValue("upis") == "1"
	if err := k.PostaviUpis(r.Context(), u.ID.String(), r.PathValue("id"), upis); err != nil {
		redirectWith(w, r, natragPomocnik, "error", porukaKljuca(err))
		return
	}
	poruka := "Upis je isključen. Program s ovim ključem opet samo čita goCOP."
	if upis {
		poruka = "Upis je uključen. Program s ovim ključem može predložiti izmjenu, a upisuje je tek kad je potvrdiš."
	}
	redirectWith(w, r, natragPomocnik, "success", poruka)
}

// porukaKljuca je greška ključa riječima korisnika; greška baze ide u dnevnik
func porukaKljuca(err error) string {
	switch {
	case errors.Is(err, pomocnik.ErrNemaKljuca):
		return "Ključa nema ili je već opozvan."
	case errors.Is(err, pomocnik.ErrImeKljuca):
		return fmt.Sprintf("Upiši ime ključa, najviše %d znakova.", pomocnik.NajviseZnakovaImena)
	case errors.Is(err, pomocnik.ErrPrevisheKljuceva):
		return fmt.Sprintf("Imaš već %d ključeva. Opozovi one koje više ne koristiš.", pomocnik.NajviseKljuceva)
	}
	log.Printf("ključevi pomoćnika: %v", err)
	return "Ključ se trenutno ne može spremiti. Pokušaj ponovno za koji trenutak."
}

// jednomNaProfilu je ono što se na profilu pokazuje samo na stranici iza
// radnje: novi rezervni kodovi ili novi ključ pomoćnika
type jednomNaProfilu struct {
	kodovi []string
	kljuc  *NoviKljucPomocnika
}

// prikaziJednom: stranica s tajnom se ne sprema u pregledniku
func (j jednomNaProfilu) prikaziJednom() bool {
	return j.kodovi != nil || j.kljuc != nil
}
