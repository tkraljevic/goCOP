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
	if r.Method != http.MethodPost {
		return w
	}
	oznaka := r.URL.Query().Get(poljeSlanja)
	if !reOznakaSlanja.MatchString(oznaka) {
		return w
	}
	return &odgovorSlanja{ResponseWriter: w, r: r, oznaka: oznaka}
}

// Unwrap daje izvorni odgovor, da rokovi zahtjeva (http.ResponseController) rade
func (o *odgovorSlanja) Unwrap() http.ResponseWriter { return o.ResponseWriter }

func (o *odgovorSlanja) WriteHeader(status int) {
	if !o.javljen {
		o.javljen = true
		if odgovor := ishodSlanja(status, o.Header()); odgovor != "" {
			http.SetCookie(o.ResponseWriter, &http.Cookie{
				Name: predmetakOdgovora + o.oznaka, Value: odgovor, Path: "/", MaxAge: trajanjeOdgovora,
				Secure: klijentIz(o.r).HTTPS, SameSite: http.SameSiteLaxMode, // čita ga skripta, pa nije HttpOnly
			})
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

// ishodPreusmjeravanja: na prijavu vodi kad je sesija istekla, pa ništa nije
// spremljeno, a uz error u adresi obrazac se vraća s porukom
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
