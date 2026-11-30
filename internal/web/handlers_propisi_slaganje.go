package web

import (
	"errors"
	"html/template"
	"log"
	"net/http"
	"net/url"

	"gocop/internal/service"
)

// Slaganje pročišćenog teksta (crtež 15g, 6b i 7): stranica izmjene s
// člancima koje dira, potvrda članka i uređivač za ispravak. Rute su samo
// za globalnog administratora (samoAdmin, Odluke 29. 11. 2026.), a servis
// to provjerava još jednom.

// Rečenice slaganja koje slaže web
const (
	porukaClanakPromijenjen = "Članak se u međuvremenu promijenio: netko je promijenio izmjenu ili potvrdio članak prije njega. Pogledajte ga ponovno."
	porukaClanakNeCeka      = "Ova izmjena ne dira taj članak. Izaberite članak s popisa."
	porukaRazlogIspravka    = "Upišite razlog ispravka. Bez njega se ispravak ne sprema."
	porukaIspravakBrisanog  = "Brisan članak nema teksta koji bi se ispravljao. Ako ga izmjena ne briše, javite to administratoru programa."
	porukaPotvrdaNeSprema   = "Program sada ne može spremiti potvrdu. Ništa nije promijenjeno. Pokušajte ponovno za koji trenutak."
	predlozakSlaganja       = "propisi_slaganje.html"
	predlozakIspravka       = "propisi_ispravi.html"
)

// PropisiSlaganjeHandler je slaganje pročišćenog teksta
type PropisiSlaganjeHandler struct {
	*PropisiHandler
	tSlaganje, tIspravi *template.Template
}

// NewPropisiSlaganjeHandler sastavlja rukovatelja slaganja uz rukovatelja
// čitanja propisa
func NewPropisiSlaganjeHandler(citanje *PropisiHandler, slaganje, ispravi *template.Template) *PropisiSlaganjeHandler {
	return &PropisiSlaganjeHandler{PropisiHandler: citanje, tSlaganje: slaganje, tIspravi: ispravi}
}

// porukaSlaganja je rečenica za grešku potvrde ili ispravka; kvar ide u
// dnevnik
func porukaSlaganja(err error) string {
	var g service.GreskaPropisa
	switch {
	case errors.As(err, &g):
		return g.Error()
	case errors.Is(err, service.ErrClanakPromijenjen):
		return porukaClanakPromijenjen
	case errors.Is(err, service.ErrClanakNeCeka):
		return porukaClanakNeCeka
	case errors.Is(err, service.ErrRazlogIspravka):
		return porukaRazlogIspravka
	case errors.Is(err, service.ErrIspravakBrisanog):
		return porukaIspravakBrisanog
	}
	log.Printf("propisi, slaganje: %v", err)
	return porukaPotvrdaNeSprema
}

// putSlaganja je stranica slaganja izmjene, s člankom kad je zadan
func putSlaganja(r *http.Request, oznaka string) string {
	u := putPropisa(r) + "/slaganje"
	if iz := r.PathValue("izmjena"); iz != "" {
		u += "/" + url.PathEscape(iz)
	}
	if oznaka != "" {
		u += "?clanak=" + url.QueryEscape(oznaka)
	}
	return u
}

// Slaganje je stranica „Složi pročišćeni tekst”
func (h *PropisiSlaganjeHandler) Slaganje(w http.ResponseWriter, r *http.Request) {
	svc := h.servis(w)
	if svc == nil {
		return
	}
	st, err := svc.Slaganje(r.Context(), r.PathValue("propis"), r.PathValue("izmjena"), r.URL.Query().Get("clanak"))
	if err != nil {
		h.greska(w, r, svc, err, "izmjene „"+r.PathValue("izmjena")+"”")
		return
	}
	d := h.podaci(r)
	d.Slaganje = st
	iscrtajPropise(w, h.tSlaganje, predlozakSlaganja, http.StatusOK, d)
}

// Potvrdi sprema potvrdu prijedloga programa za jedan članak i vodi na
// sljedeći koji čeka
func (h *PropisiSlaganjeHandler) Potvrdi(w http.ResponseWriter, r *http.Request) {
	svc := h.servis(w)
	if svc == nil {
		return
	}
	d := h.podaci(r)
	oznaka := r.PostFormValue("clanak")
	err := svc.PotvrdiClanak(r.Context(), d.Permissions, d.CurrentUser, r.PathValue("propis"), r.PathValue("izmjena"), oznaka,
		r.PostFormValue("otisak_izmjene"), r.PostFormValue("otisak_prije"))
	switch {
	case nemaPropisa(err):
		h.greska(w, r, svc, err, "izmjene „"+r.PathValue("izmjena")+"”")
	case err != nil:
		redirectWith(w, r, putSlaganja(r, oznaka), "error", porukaSlaganja(err))
	default:
		h.naSljedeci(w, r, svc, oznaka, "Članak je potvrđen.")
	}
}

// naSljedeci vodi na sljedeći članak koji čeka, a kad ne čeka nijedan, na
// potvrđeni članak s porukom da je stanje potvrđeno
func (h *PropisiSlaganjeHandler) naSljedeci(w http.ResponseWriter, r *http.Request, svc *service.PropisiService, oznaka, poruka string) {
	st, err := svc.Slaganje(r.Context(), r.PathValue("propis"), r.PathValue("izmjena"), oznaka)
	switch {
	case err != nil:
		redirectWith(w, r, putSlaganja(r, oznaka), "success", poruka)
	case st.Sljedeci != "":
		redirectWith(w, r, st.Sljedeci, "success", poruka)
	default:
		redirectWith(w, r, putSlaganja(r, oznaka), "success", poruka+" Potvrđeni su svi članci izmjene "+st.Izmjena.NN.Kratko()+".")
	}
}

// ObrazacIspravka je uređivač za jedan članak
func (h *PropisiSlaganjeHandler) ObrazacIspravka(w http.ResponseWriter, r *http.Request) {
	svc := h.servis(w)
	if svc == nil {
		return
	}
	oznaka := r.URL.Query().Get("clanak")
	u, err := svc.Uredjivanje(r.Context(), r.PathValue("propis"), r.PathValue("izmjena"), oznaka, nil)
	h.iscrtajIspravak(w, r, svc, oznaka, u, err, http.StatusOK)
}

// Ispravi pokazuje promjene upisanog teksta (gumb „Pokaži promjene”) ili
// sprema ispravak s razlogom
func (h *PropisiSlaganjeHandler) Ispravi(w http.ResponseWriter, r *http.Request) {
	svc := h.servis(w)
	if svc == nil {
		return
	}
	d := h.podaci(r)
	oznaka := r.PostFormValue("clanak")
	isp := service.IspravakClanka{Naslov: r.PostFormValue("naslov"), Tekst: r.PostFormValue("tekst"), Razlog: r.PostFormValue("razlog"),
		OtisakIzmjene: r.PostFormValue("otisak_izmjene"), OtisakPrije: r.PostFormValue("otisak_prije")}
	if r.PostFormValue("radnja") != "pregled" {
		err := svc.IspraviClanak(r.Context(), d.Permissions, d.CurrentUser, r.PathValue("propis"), r.PathValue("izmjena"), oznaka, isp)
		var g service.GreskaPropisa
		switch {
		case err == nil:
			h.naSljedeci(w, r, svc, oznaka, "Ispravak je spremljen i članak je potvrđen.")
		case errors.Is(err, service.ErrRazlogIspravka), errors.As(err, &g):
			// obrazac se vraća s upisanim tekstom i rečenicom što ne valja
			u, errU := svc.Uredjivanje(r.Context(), r.PathValue("propis"), r.PathValue("izmjena"), oznaka, &isp)
			if errU == nil && u.Greska == "" {
				u.Greska = porukaSlaganja(err)
			}
			h.iscrtajIspravak(w, r, svc, oznaka, u, errU, http.StatusUnprocessableEntity)
		default:
			h.iscrtajIspravak(w, r, svc, oznaka, nil, err, 0)
		}
		return
	}
	u, err := svc.Uredjivanje(r.Context(), r.PathValue("propis"), r.PathValue("izmjena"), oznaka, &isp)
	h.iscrtajIspravak(w, r, svc, oznaka, u, err, http.StatusOK)
}

// iscrtajIspravak iscrtava uređivač ili vraća na slaganje s rečenicom
func (h *PropisiSlaganjeHandler) iscrtajIspravak(w http.ResponseWriter, r *http.Request, svc *service.PropisiService, oznaka string,
	u *service.UredjivanjeClanka, err error, status int) {
	switch {
	case nemaPropisa(err):
		h.greska(w, r, svc, err, "izmjene „"+r.PathValue("izmjena")+"”")
		return
	case err != nil:
		redirectWith(w, r, putSlaganja(r, oznaka), "error", porukaSlaganja(err))
		return
	}
	d := h.podaci(r)
	d.Uredjivanje = u
	iscrtajPropise(w, h.tIspravi, predlozakIspravka, status, d)
}
