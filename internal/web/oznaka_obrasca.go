package web

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"gocop/internal/service"
)

// Obrazac iz kojeg nastaje nov zapis (zahvat u skladištu, očitanje, prijava)
// pri otvaranju dobije jednokratnu oznaku. Isti obrazac poslan dvaput nosi istu
// oznaku i upiše se jednom (service/obrazac_jednom.go). Oznaka je polje s
// data-zadrzi, pa je i upisano vraćeno poslije prekida veze nosi dalje.
//
// Nije isto što i slanje u adresi (odgovor_slanja.go): ono je novo pri svakom
// pritisku gumba i govori samo je li odgovor stigao.

const poljeOznakeObrasca = "oznaka_obrasca"

// OznakaObrasca je oznaka koju obrazac dobije. Potrosena je ona pod kojom je
// već upisano nešto drugo: upisano vraćeno u obrazac nju ne smije vratiti
// (data-potroseno, app.js).
type OznakaObrasca struct {
	Vrijednost string
	Potrosena  string
}

func novaOznakaObrasca(r *http.Request) OznakaObrasca {
	return OznakaObrasca{Vrijednost: uuid.NewString(), Potrosena: procitajOznaku(r.URL.Query().Get("potrosena"))}
}

// zadrzanaOznakaObrasca je oznaka obrasca koji se vraća s porukom o grešci
func zadrzanaOznakaObrasca(r *http.Request) OznakaObrasca {
	return OznakaObrasca{Vrijednost: cmp.Or(oznakaIzObrasca(r), uuid.NewString())}
}

// oznakaIzObrasca je oznaka poslana s obrascem. Prazna je kad je obrazac nema,
// npr. otvoren je prije nadogradnje programa: tada se upisuje bez te provjere.
func oznakaIzObrasca(r *http.Request) string {
	return procitajOznaku(r.PostFormValue(poljeOznakeObrasca))
}

func procitajOznaku(s string) string {
	id, err := uuid.Parse(s)
	if err != nil {
		return ""
	}
	return id.String()
}

// natragUzOznaku je adresa obrasca na koji se vraća kad upis nije prošao. Je li
// iz obrasca već upisano nešto drugo, idući pritisak upisuje novo.
func natragUzOznaku(r *http.Request, natrag string, razlog error) string {
	if !errors.Is(razlog, service.ErrObrazacVecUpisan) {
		return natrag
	}
	spoj := "?"
	if strings.Contains(natrag, "?") {
		spoj = "&"
	}
	return natrag + spoj + "potrosena=" + url.QueryEscape(oznakaIzObrasca(r))
}

// upisanoIliVec je kraj poruke o zahvatu
func upisanoIliVec(vec bool) string {
	if vec {
		return " je već upisano"
	}
	return " je upisano"
}
