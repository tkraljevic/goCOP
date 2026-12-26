package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Obrazac koji pamti upisano (data-zadrzi-upisano, initZadrziUpisano u app.js)
// sačuvanu kopiju smije zaboraviti tek kad zna da je slanje stiglo do programa.
// Otvorena stranica to ne znači: kad na terenu padne veza, vodočuvar se vrati u
// program, a ono što je pritisnuo „Spremi” nikad nije stiglo. Zato svako slanje
// u adresi nosi svoju oznaku (slanje=…), a program je uz odgovor vrati
// kolačićem. Kolačić stiže već s preusmjeravanjem, pa vrijedi i kad se veza
// prekine prije nego što se učita iduća stranica.

const (
	poljeSlanja       = "slanje"
	predmetakOdgovora = "gocop_slanje_" // isto stoji u app.js (SLANJE)
	odgovorPrimljeno  = "1"
	odgovorGreska     = "0" // osoba je tek mora vidjeti, pa se upisano dotad čuva
	odgovorIstekla    = "2" // prijava je istekla, pa slanje nije došlo do spremanja
	trajanjeOdgovora  = 24 * 60 * 60
)

// reOznakaSlanja: oznaka ide u ime kolačića, pa se drugo ne prima
var reOznakaSlanja = regexp.MustCompile(`^[0-9a-f]{24}$`)

// odgovorSlanja uz odgovor na poslan obrazac dodaje kolačić s oznakom slanja
type odgovorSlanja struct {
	http.ResponseWriter
	r       *http.Request
	oznaka  string
	javljen bool
}

// uzOdgovorSlanja vraća w koji javlja da je slanje stiglo; zahtjev bez oznake
// ostaje kakav jest
func uzOdgovorSlanja(w http.ResponseWriter, r *http.Request) http.ResponseWriter {
	oznaka := oznakaSlanja(r)
	if oznaka == "" {
		return w
	}
	return &odgovorSlanja{ResponseWriter: w, r: r, oznaka: oznaka}
}

// oznakaSlanja je oznaka poslanog obrasca, a prazno kad je nema
func oznakaSlanja(r *http.Request) string {
	oznaka := r.URL.Query().Get(poljeSlanja)
	if r.Method != http.MethodPost || !reOznakaSlanja.MatchString(oznaka) {
		return ""
	}
	return oznaka
}

// naPrijavu odbija zahtjev bez važeće prijave. Uz poslan obrazac javlja da baš
// to slanje nije spremljeno; za ranije, na koje odgovor nije stigao, to se ne zna.
func naPrijavu(w http.ResponseWriter, r *http.Request) {
	if oznaka := oznakaSlanja(r); oznaka != "" {
		javiOdgovor(w, r, oznaka, odgovorIstekla)
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func javiOdgovor(w http.ResponseWriter, r *http.Request, oznaka, odgovor string) {
	http.SetCookie(w, &http.Cookie{
		Name: predmetakOdgovora + oznaka, Value: odgovor, Path: "/", MaxAge: trajanjeOdgovora,
		Secure: klijentIz(r).HTTPS, SameSite: http.SameSiteLaxMode, // čita ga skripta, pa nije HttpOnly
	})
}

// Unwrap daje izvorni odgovor, da rokovi zahtjeva (http.ResponseController) rade
func (o *odgovorSlanja) Unwrap() http.ResponseWriter { return o.ResponseWriter }

func (o *odgovorSlanja) WriteHeader(status int) {
	if !o.javljen {
		o.javljen = true
		if odgovor := ishodSlanja(status, o.Header()); odgovor != "" {
			javiOdgovor(o.ResponseWriter, o.r, o.oznaka, odgovor)
		}
	}
	o.ResponseWriter.WriteHeader(status)
}

func (o *odgovorSlanja) Write(b []byte) (int, error) {
	if !o.javljen {
		o.WriteHeader(http.StatusOK)
	}
	return o.ResponseWriter.Write(b)
}

// ishodSlanja: preusmjeravanje poslije spremanja ili stranica na kojoj je
// obrazac s upisanim. Prazno je kad odgovor nije ni jedno ni drugo, npr. gola
// poruka o kvaru: upisano tada nije ni spremljeno ni na stranici.
func ishodSlanja(status int, h http.Header) string {
	switch {
	case status >= http.StatusBadRequest && status != http.StatusUnprocessableEntity:
		return ""
	case status >= http.StatusMultipleChoices && status < http.StatusBadRequest:
		return ishodPreusmjeravanja(h.Get("Location"))
	}
	if v := h.Get("Content-Type"); v != "" && !strings.HasPrefix(v, "text/html") {
		return ""
	}
	return odgovorPrimljeno
}

// ishodPreusmjeravanja: kad na prijavu vodi rukovatelj, ne zna se je li prije
// toga nešto spremio, a uz error u adresi obrazac se vraća s porukom
func ishodPreusmjeravanja(kamo string) string {
	u, err := url.Parse(kamo)
	switch {
	case err != nil || u.Path == "/login":
		return ""
	case u.Query().Has("error"):
		return odgovorGreska
	}
	return odgovorPrimljeno
}
