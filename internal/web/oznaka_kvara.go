package web

import (
	"context"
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
// radi” i „Oznaka je pogrešna” (briše oznaku). Ispod je popis zadnjih oznaka
// letve, i zatvorenih, svaka s gumbom „Oznaka je pogrešna”. Stavlja, zatvara
// i briše tko smije uređivati letvu ili ručno pokrenuti prognozu, a gumb je
// samo na letvama koje prognoza čita (prognoza.LetvaUlaziUPrognozu).

// OznakaKvara je okvir ručne oznake kvara na stranici letve.
type OznakaKvara struct {
	ID      string
	Od      string // npr. „15. 12. u 15 h”
	Oznacio string
	Razlog  string
	Mijenja bool // uređaj se pod oznakom opet mijenja
	// Otvorenih je koliko letva ima otvorenih oznaka: dvije nastanu kad je
	// označe dva računala bez veze, a gumb „Oznaka je pogrešna” u okviru
	// briše sve.
	Otvorenih int
}

// ObrazacKvara je obrazac „Označi kvar uređaja”; Od je prijedlog za polje
// „Od kada” (datetime-local, po našem vremenu).
type ObrazacKvara struct{ Od string }

// RedakOznake je jedna ručna oznaka kvara u popisu na stranici letve; Do je
// prazno dok oznaka traje.
type RedakOznake struct {
	ID, Od, Do        string
	Oznacio, Zatvorio string
	Razlog            string
}

// SetOznakeKvara daje rukovatelju ručne oznake kvara i pravo da ih se
// stavlja; bez njih stranica letve gumba nema.
func (h *ReadingsHandler) SetOznakeKvara(repo func() *repository.KvarUredjajaRepository, smije func(*models.UserPermissions, string) bool) {
	h.oznakeKvara, h.smijeOznacitiKvar = repo, smije
}

// repoOznaka je repozitorij ručnih oznaka kvara; nil bez baze.
func (h *ReadingsHandler) repoOznaka() *repository.KvarUredjajaRepository {
	if h.oznakeKvara == nil {
		return nil
	}
	return h.oznakeKvara()
}

// pravoNaOznaku javlja smije li osoba stavljati, zatvarati i brisati oznaku
// kvara uređaja letve; bez baze oznaka nema.
func (h *ReadingsHandler) pravoNaOznaku(perms *models.UserPermissions, st *models.Station) bool {
	return st != nil && h.repoOznaka() != nil && h.smijeOznacitiKvar != nil && h.smijeOznacitiKvar(perms, st.Code)
}

// smijeOznaciti javlja smije li osoba označiti kvar: uz pravo, samo na letvi
// koju prognoza čita.
func (h *ReadingsHandler) smijeOznaciti(perms *models.UserPermissions, st *models.Station) bool {
	return h.pravoNaOznaku(perms, st) && prognoza.LetvaUlaziUPrognozu(st.Code)
}

// oznakaNaStranici puni okvir ručne oznake, ili obrazac kad uređaj nije
// označen, i popis zadnjih oznaka letve; k je kvar koji traje na letvi (nil
// kad ga nema).
func (h *ReadingsHandler) oznakaNaStranici(ctx context.Context, data *ReadingHistoryData, st *models.Station, k *plato.Kvar, sada time.Time) {
	data.SmijeMaknutiKvar = h.pravoNaOznaku(data.Permissions, st)
	oznake := h.oznakeLetve(ctx, st)
	data.OznakeKvara = popisOznaka(oznake, sada)
	if k != nil && k.Oznaka != nil {
		o := k.Oznaka
		data.OznakaKvara = &OznakaKvara{ID: o.ID, Od: satOznake(o.Od), Oznacio: o.Oznacio, Razlog: o.Razlog, Mijenja: o.Mijenja,
			Otvorenih: max(otvorenih(oznake), 1)}
		return
	}
	if h.smijeOznaciti(data.Permissions, st) {
		data.ObrazacKvara = &ObrazacKvara{Od: prijedlogPocetka(k, data.Latest, sada, krajZadnje(oznake))}
	}
}

// oznakeLetve su ručne oznake kvara letve, najnovija prva; prazno bez baze
// ili kad se ne daju pročitati.
func (h *ReadingsHandler) oznakeLetve(ctx context.Context, st *models.Station) []models.KvarUredjaja {
	repo := h.repoOznaka()
	if repo == nil {
		return nil
	}
	oznake, err := repo.ZaLetvu(ctx, st.Code)
	if err != nil {
		log.Printf("oznake kvara letve %s: %v", st.Code, err)
		return nil
	}
	return oznake
}

// krajZadnje je najkasniji kraj zatvorenih oznaka; nula kad ih nema.
func krajZadnje(oznake []models.KvarUredjaja) time.Time {
	var kraj time.Time
	for _, o := range oznake {
		if o.Do != nil && o.Do.After(kraj) {
			kraj = *o.Do
		}
	}
	return kraj
}

// otvorenih je broj otvorenih oznaka.
func otvorenih(oznake []models.KvarUredjaja) int {
	n := 0
	for _, o := range oznake {
		if o.Aktivan() {
			n++
		}
	}
	return n
}

// popisOznaka su retci popisa oznaka na stranici letve: sve koje još sežu
// u vrijeme koje prognoza čita (plato.NajdaljeUnatrag do sada), jer
// prognoza ne uzima njihove sate, pa svaka mora imati gumb za brisanje.
func popisOznaka(oznake []models.KvarUredjaja, sada time.Time) []RedakOznake {
	granica := sada.Add(-plato.NajdaljeUnatrag)
	var out []RedakOznake
	for _, o := range oznake {
		if o.Do != nil && o.Do.Before(granica) {
			continue
		}
		r := RedakOznake{ID: o.ID, Od: satOznake(o.Od), Oznacio: o.Oznacio, Zatvorio: o.Zatvorio, Razlog: o.Razlog}
		if o.Do != nil {
			r.Do = satOznake(*o.Do)
		}
		out = append(out, r)
	}
	return out
}

// prijedlogPocetka je početak kvara koji obrazac nudi: početak prepoznatog
// kvara koji traje, inače zadnje očitanje (ono kojemu se još vjeruje), inače
// sada; na puni sat. Nikad ne pada u zatvorenu oznaku: kad bi bio prije
// njezina kraja (poslije), nudi prvi puni sat iza nje, ali ne poslije sada.
func prijedlogPocetka(k *plato.Kvar, zadnje *models.Reading, sada, poslije time.Time) string {
	t := sada
	switch {
	case k != nil && k.Traje:
		t = k.Od
	case zadnje != nil:
		t = zadnje.MeasuredAt
	}
	t = t.Truncate(time.Hour)
	if !t.After(poslije) {
		t = poslije.Truncate(time.Hour).Add(time.Hour)
	}
	if t.After(sada) {
		t = sada.Truncate(time.Hour)
	}
	return t.In(models.Zagreb).Format("2006-01-02T15:04")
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
	if err := h.repoOznaka().Oznaci(r.Context(), &k, time.Now()); err != nil {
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
	if err := h.repoOznaka().Zatvori(r.Context(), r.PathValue("kvar"), ime, id, time.Now()); err != nil {
		redirectWith(w, r, back, "error", "Oznaka nije zatvorena: "+porukaOznakeKvara(err))
		return
	}
	h.zaboraviStanje(st.Code)
	redirectWith(w, r, back, "success", "Oznaka kvara je zatvorena. Prognoza opet uzima očitanja uređaja od sada.")
}

// ObrisiKvarUredjaja briše pogrešnu oznaku: gumb u popisu oznaka (samo=1)
// samo nju, a gumb u okviru uz otvorenu i sve druge otvorene oznake letve;
// prognoza opet uzima i očitanja iz vremena oznake.
func (h *ReadingsHandler) ObrisiKvarUredjaja(w http.ResponseWriter, r *http.Request) {
	st, back, ok := h.oznakaLetve(w, r)
	if !ok {
		return
	}
	n, err := h.obrisiOznaku(r)
	if err != nil {
		redirectWith(w, r, back, "error", "Oznaka nije obrisana: "+porukaOznakeKvara(err))
		return
	}
	h.zaboraviStanje(st.Code)
	if n > 1 {
		redirectWith(w, r, back, "success", "Sve otvorene oznake kvara ("+strconv.Itoa(n)+") obrisane su kao pogrešne. Prognoza opet uzima očitanja uređaja iz vremena oznaka.")
		return
	}
	redirectWith(w, r, back, "success", "Oznaka kvara je obrisana kao pogrešna. Prognoza opet uzima očitanja uređaja iz vremena oznake.")
}

// obrisiOznaku briše oznaku iz adrese: iz popisa samo nju, a iz okvira i
// sve druge otvorene oznake letve. Vraća koliko je oznaka obrisano.
func (h *ReadingsHandler) obrisiOznaku(r *http.Request) (int, error) {
	id := r.PathValue("kvar")
	if r.FormValue("samo") == "1" {
		return 1, h.repoOznaka().ObrisiSamo(r.Context(), id)
	}
	return h.repoOznaka().Obrisi(r.Context(), id)
}

// oznakaLetve provjerava da oznaka iz adrese postoji i pripada letvi iz
// adrese; ok je false kad nije, a odgovor je tada već poslan.
func (h *ReadingsHandler) oznakaLetve(w http.ResponseWriter, r *http.Request) (*models.Station, string, bool) {
	st, back, ok := h.letvaOznake(w, r, false)
	if !ok {
		return nil, "", false
	}
	k, err := h.repoOznaka().Kvar(r.Context(), r.PathValue("kvar"))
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
