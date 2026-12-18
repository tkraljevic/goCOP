package web

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
)

// Ručna oznaka kvara mjernog uređaja na stranici letve (Odluke (18. 12.
// 2026.)): gumb „Označi kvar uređaja”, okvir „Mjerni uređaj je u kvaru od …
// Označio … Prognoza ne uzima njegova očitanja.” s gumbima „Uređaj opet
// radi” i „Obriši oznaku” (pogrešno označeno). Stavlja, zatvara i briše tko
// smije uređivati letvu ili ručno pokrenuti prognozu, a gumb je samo na
// letvama koje prognoza čita (prognoza.LetvaUlaziUPrognozu).

// OznakaKvara je okvir ručne oznake kvara na stranici letve.
type OznakaKvara struct {
	ID      string
	Od      string // npr. „15. 12. u 15 h”
	Oznacio string
	Razlog  string
	Mijenja bool // uređaj se pod oznakom opet mijenja
}

// ObrazacKvara je obrazac „Označi kvar uređaja”; Od je prijedlog za polje
// „Od kada” (datetime-local, po našem vremenu).
type ObrazacKvara struct{ Od string }

// SetOznakeKvara daje rukovatelju ručne oznake kvara i pravo da ih se
// stavlja; bez njih stranica letve gumba nema.
func (h *ReadingsHandler) SetOznakeKvara(repo func() *repository.KvarUredjajaRepository, smije func(*models.UserPermissions, string) bool) {
	h.oznakeKvara, h.smijeOznacitiKvar = repo, smije
}

// pravoNaOznaku javlja smije li osoba stavljati, zatvarati i brisati oznaku
// kvara uređaja letve; bez baze oznaka nema.
func (h *ReadingsHandler) pravoNaOznaku(perms *models.UserPermissions, st *models.Station) bool {
	return st != nil && h.oznakeKvara != nil && h.oznakeKvara() != nil && h.smijeOznacitiKvar != nil && h.smijeOznacitiKvar(perms, st.Code)
}

// smijeOznaciti javlja smije li osoba označiti kvar: uz pravo, samo na letvi
// koju prognoza čita.
func (h *ReadingsHandler) smijeOznaciti(perms *models.UserPermissions, st *models.Station) bool {
	return h.pravoNaOznaku(perms, st) && prognoza.LetvaUlaziUPrognozu(st.Code)
}

// oznakaNaStranici puni okvir ručne oznake, ili obrazac kad uređaj nije
// označen; k je kvar koji traje na letvi (nil kad ga nema).
func (h *ReadingsHandler) oznakaNaStranici(data *ReadingHistoryData, st *models.Station, k *plato.Kvar, sada time.Time) {
	if k != nil && k.Oznaka != nil {
		o := k.Oznaka
		data.OznakaKvara = &OznakaKvara{ID: o.ID, Od: satOznake(o.Od), Oznacio: o.Oznacio, Razlog: o.Razlog, Mijenja: o.Mijenja}
		data.SmijeMaknutiKvar = h.pravoNaOznaku(data.Permissions, st)
		return
	}
	if h.smijeOznaciti(data.Permissions, st) {
		data.ObrazacKvara = &ObrazacKvara{Od: prijedlogPocetka(k, data.Latest, sada)}
	}
}

// prijedlogPocetka je početak kvara koji obrazac nudi: početak prepoznatog
// kvara koji traje, inače zadnje očitanje (ono kojemu se još vjeruje), inače
// sada; na puni sat.
func prijedlogPocetka(k *plato.Kvar, zadnje *models.Reading, sada time.Time) string {
	t := sada
	switch {
	case k != nil && k.Traje:
		t = k.Od
	case zadnje != nil:
		t = zadnje.MeasuredAt
	}
	return t.Truncate(time.Hour).In(models.Zagreb).Format("2006-01-02T15:04")
}

// satOznake je trenutak oznake po našem vremenu, npr. „15. 12. u 15 h”.
func satOznake(t time.Time) string {
	z := t.In(models.Zagreb)
	return z.Format("2. 1.") + " u " + strconv.Itoa(z.Hour()) + " h"
}

// letvaOznake je letva iz adrese i stranica na koju se vraća; ok je false
// kad letve nema, osoba nema pravo ili (oznaci: stavlja novu oznaku)
// prognoza letvu ne čita, a odgovor je tada već poslan.
func (h *ReadingsHandler) letvaOznake(w http.ResponseWriter, r *http.Request, oznaci bool) (*models.Station, string, bool) {
	st, _ := h.gauge(r, r.PathValue("id"), "")
	if st == nil {
		http.NotFound(w, r)
		return nil, "", false
	}
	back := "/readings/station/" + st.ID.String()
	_, perms := h.base(r)
	switch {
	case !h.pravoNaOznaku(perms, st):
		redirectWith(w, r, back, "error", "Nemaš pravo označavati kvar mjernog uređaja na letvi "+st.Name+".")
		return nil, "", false
	case oznaci && !prognoza.LetvaUlaziUPrognozu(st.Code):
		redirectWith(w, r, back, "error", "Kvar nije označen: prognoza ne čita letvu "+st.Name+", pa se kvar njezina uređaja ne označava.")
		return nil, "", false
	}
	return st, back, true
}

// OznaciKvarUredjaja stavlja ručnu oznaku kvara na mjerni uređaj letve.
func (h *ReadingsHandler) OznaciKvarUredjaja(w http.ResponseWriter, r *http.Request) {
	st, back, ok := h.letvaOznake(w, r, true)
	if !ok {
		return
	}
	od, err := time.ParseInLocation("2006-01-02T15:04", r.PostFormValue("od"), models.Zagreb)
	if err != nil {
		redirectWith(w, r, back, "error", "Kvar nije označen: "+models.ErrPocetakKvara.Error()+".")
		return
	}
	k := models.KvarUredjaja{Letva: st.Code, Od: od.Truncate(time.Hour), Razlog: r.PostFormValue("razlog")}
	if u, _ := h.base(r); u != nil {
		k.Oznacio, k.OznacioID = u.FullName, u.ID.String()
	}
	if err := h.oznakeKvara().Oznaci(r.Context(), &k, time.Now()); err != nil {
		redirectWith(w, r, back, "error", "Kvar nije označen: "+porukaOznakeKvara(err))
		return
	}
	h.zaboraviStanje(st.Code)
	redirectWith(w, r, back, "success", "Mjerni uređaj je označen kao pokvaren od "+satOznake(k.Od)+
		". Prognoza od sljedećeg izdanja ne uzima njegova očitanja.")
}

// ZatvoriKvarUredjaja zatvara oznaku: uređaj opet radi od sada.
func (h *ReadingsHandler) ZatvoriKvarUredjaja(w http.ResponseWriter, r *http.Request) {
	st, back, ok := h.oznakaLetve(w, r)
	if !ok {
		return
	}
	var ime, id string
	if u, _ := h.base(r); u != nil {
		ime, id = u.FullName, u.ID.String()
	}
	if err := h.oznakeKvara().Zatvori(r.Context(), r.PathValue("kvar"), ime, id, time.Now()); err != nil {
		redirectWith(w, r, back, "error", "Oznaka nije zatvorena: "+porukaOznakeKvara(err))
		return
	}
	h.zaboraviStanje(st.Code)
	redirectWith(w, r, back, "success", "Oznaka kvara je zatvorena. Prognoza opet uzima očitanja uređaja od sada.")
}

// ObrisiKvarUredjaja briše pogrešnu oznaku; prognoza opet uzima i očitanja
// iz vremena oznake.
func (h *ReadingsHandler) ObrisiKvarUredjaja(w http.ResponseWriter, r *http.Request) {
	st, back, ok := h.oznakaLetve(w, r)
	if !ok {
		return
	}
	if err := h.oznakeKvara().Obrisi(r.Context(), r.PathValue("kvar")); err != nil {
		redirectWith(w, r, back, "error", "Oznaka nije obrisana: "+porukaOznakeKvara(err))
		return
	}
	h.zaboraviStanje(st.Code)
	redirectWith(w, r, back, "success", "Oznaka kvara je obrisana kao pogrešna. Prognoza opet uzima sva očitanja uređaja.")
}

// oznakaLetve provjerava da oznaka iz adrese postoji i pripada letvi iz
// adrese; ok je false kad nije, a odgovor je tada već poslan.
func (h *ReadingsHandler) oznakaLetve(w http.ResponseWriter, r *http.Request) (*models.Station, string, bool) {
	st, back, ok := h.letvaOznake(w, r, false)
	if !ok {
		return nil, "", false
	}
	k, err := h.oznakeKvara().Kvar(r.Context(), r.PathValue("kvar"))
	if err != nil || k == nil || k.Letva != st.Code {
		redirectWith(w, r, back, "error", "Oznaka kvara nije pronađena; možda ju je netko u međuvremenu obrisao.")
		return nil, "", false
	}
	return st, back, true
}

// porukaOznakeKvara je razlog greške riječima korisnika; grešku baze
// zabilježi i kaže da se pokuša ponovno.
func porukaOznakeKvara(err error) string {
	for _, poznata := range []error{models.ErrPocetakKvara, models.ErrKvarUBuducnosti, models.ErrKrajKvara,
		models.ErrDugRazlogKvara, models.ErrKvarVecOznacen, models.ErrLetvaKvara} {
		if errors.Is(err, poznata) {
			return err.Error() + "."
		}
	}
	log.Printf("oznaka kvara mjernog uređaja: %v", err)
	return "spremanje nije uspjelo. Pokušaj ponovno."
}

// zaboraviStanje briše zapamćeno stanje kvara letve, da se promjena oznake
// vidi odmah.
func (h *ReadingsHandler) zaboraviStanje(sifra string) {
	if z, ok := h.mjerila().(interface{ Zaboravi(string) }); ok {
		z.Zaboravi(sifra)
	}
}
