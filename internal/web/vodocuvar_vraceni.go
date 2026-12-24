package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gocop/internal/service"
)

// Obrazac dnevnog lista koji se vraća kad spremanje ili predaja ne uspije.
// Preusmjeravanje na stranicu lista izgubilo bi sve što je upisano, a
// poslije ponoći i sam list, jer se za prošli dan više ne otvara.

// unosLista čita s obrasca što je vodočuvar upisao na list
func unosLista(r *http.Request) service.UnosLista {
	unos := service.UnosLista{Od: r.FormValue("od"), Do: r.FormValue("do"), Prilike: r.FormValue("prilike"), Naredbe: r.FormValue("naredbe"),
		Opis: r.FormValue("opis"), Zapazanja: r.FormValue("zapazanja"), Zadaci: map[string]service.UnosZadatka{}}
	for k, v := range r.Form {
		if id, ok := strings.CutPrefix(k, "zadatak_status_"); ok && len(v) > 0 {
			unos.Zadaci[id] = service.UnosZadatka{Status: v[0], Obavljeno: r.FormValue("zadatak_obavljeno_" + id)}
		}
	}
	return unos
}

// nijeSpremljen odgovara kad spremanje ili predaja ne uspije. Predaju koju je
// vodočuvar samo ponovio, npr. osvježavanjem stranice, vodi na predani list.
func (h *VodocuvarHandler) nijeSpremljen(w http.ResponseWriter, r *http.Request, dan time.Time, unos service.UnosLista, err error) {
	if p := (*service.PonovljenaPredaja)(nil); errors.As(err, &p) {
		redirectWith(w, r, "/vodocuvar/"+p.List.ID, "success", "List "+strconv.Itoa(p.List.Broj)+" je već predan.")
		return
	}
	h.vratiObrazac(w, r, dan, unos, err)
}

// vratiObrazac pokaže isti obrazac sa svime što je upisano i s razlogom zašto
// list nije spremljen ili predan. Oznaka otvaranja ostaje ista, pa se list
// otvoren prije ponoći poslije ispravka i dalje sprema na svoj dan. Lozinka se
// ne vraća.
func (h *VodocuvarHandler) vratiObrazac(w http.ResponseWriter, r *http.Request, dan time.Time, unos service.UnosLista, err error) {
	u, perms, d := h.base(r)
	d.Vracen, d.ErrorMessage = true, porukaVracenog(err)
	if !unos.Otvoreno.IsZero() {
		d.Otvoreno = r.FormValue("otvoreno")
	}
	w.WriteHeader(http.StatusUnprocessableEntity)
	h.prikazi(w, r, d, perms, h.svc().ListSUpisanim(r.Context(), u, dan, unos), true)
}

// oznaciOtvaranje upisuje na obrazac lista koji još ne postoji kad je otvoren,
// da se spremi na svoj dan i kad ga vodočuvar spremi poslije ponoći. Vraćeni
// obrazac već nosi oznaku s kojom je poslan.
func (h *VodocuvarHandler) oznaciOtvaranje(d *VodocuvarPageData) {
	if d.Moj && d.List.ID == "" && d.Otvoreno == "" {
		d.Otvoreno = h.otvaranje.oznaka(d.List.UserID, d.List.Datum, time.Now())
	}
}

// porukaVracenog kaže što se s listom nije dogodilo, zašto, i gdje je upisano
func porukaVracenog(err error) string {
	razlog := strings.TrimRight(strings.TrimPrefix(err.Error(), "list nije spremljen: "), ".") + "."
	if errors.Is(err, service.ErrOstaoNacrt) {
		return "List nije predan: " + razlog
	}
	return "List nije spremljen: " + razlog + " Upisano je ostalo na stranici."
}
