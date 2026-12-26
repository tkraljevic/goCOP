package web

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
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
	unos.Zatekao = zatekaoIzObrasca(r)
	return unos
}

// zatekaoIzObrasca je vrijeme iz polja napisano: s kojim je zapisom obrazac
// otvoren. Prazno polje je nula (zapisa ili teksta tada nije bilo), a nil znači
// da obrazac polja nema.
func zatekaoIzObrasca(r *http.Request) *time.Time {
	v, ima := r.Form["napisano"]
	if !ima {
		return nil
	}
	zatekao, err := time.Parse(time.RFC3339Nano, v[0])
	if err != nil {
		return &time.Time{}
	}
	return &zatekao
}

// napisanoNaListu je polje obrasca po kojem se pri spremanju zna je li na listu
// u međuvremenu nastao drugi tekst; prazno kad vodočuvar na njemu nije pisao
func napisanoNaListu(l *models.VodocuvarskiList) string {
	if l == nil || l.NapisanoAt == nil {
		return ""
	}
	return l.NapisanoAt.UTC().Format(time.RFC3339Nano)
}

// zatecenoNaVracenom upisuje na vraćeni obrazac s kojim je tekstom otvoren. Kad
// je spremanje prepoznalo drugi tekst, pokazuje ga, pa iduće spremanje vrijedi;
// inače ostaje ono s čime je obrazac poslan, da se ni poslije ispravka greške
// drugi tekst ne prepiše. Jednom pokazan drugi tekst ostaje i uz iduće greške,
// dok se list ne spremi (drugi_tekst).
func (d *VodocuvarPageData) zatecenoNaVracenom(r *http.Request, spremljen *models.VodocuvarskiList, err error) {
	izmijenjen, ostaoNacrt := errors.Is(err, repository.ErrListIzmijenjen), errors.Is(err, service.ErrOstaoNacrt)
	if izmijenjen {
		d.ErrorMessage = porukaDrugogTeksta(r.FormValue("radnja") == "predaj")
	}
	if izmijenjen || r.FormValue("drugi_tekst") != "" && !ostaoNacrt {
		d.Zatecen = spremljen
	}
	if v, ima := r.Form["napisano"]; ima && !izmijenjen && !ostaoNacrt {
		d.Napisano = v[0]
		return
	}
	d.Napisano = napisanoNaListu(spremljen)
}

// nijeSpremljen odgovara kad spremanje ili predaja ne uspije. Predaju koju je
// vodočuvar samo ponovio, npr. osvježavanjem stranice, vodi na predani list.
func (h *VodocuvarHandler) nijeSpremljen(w http.ResponseWriter, r *http.Request, dan time.Time, unos service.UnosLista, err error) {
	u, _, _ := h.base(r)
	var predan *models.VodocuvarskiList
	if p := (*service.PonovljenaPredaja)(nil); errors.As(err, &p) {
		predan = p.List
	} else if errors.Is(err, service.ErrStariPredan) && r.FormValue("radnja") == "predaj" {
		predan = h.svc().VecPredanStari(r.Context(), u, dan, unos)
	}
	if predan != nil {
		redirectWith(w, r, poslijePredaje(r, u, predan), "success", "List "+strconv.Itoa(predan.Broj)+" je već predan.")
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
	d.Vracen, d.ErrorMessage = true, porukaVracenogLista(dan, r.FormValue("radnja") == "predaj", err)
	if !unos.Otvoreno.IsZero() {
		d.Otvoreno = r.FormValue("otvoreno")
	}
	d.zatecenoNaVracenom(r, h.svc().SpremljeniList(r.Context(), u, dan), err)
	w.WriteHeader(http.StatusUnprocessableEntity)
	h.prikazi(w, r, d, perms, h.svc().ListSUpisanim(r.Context(), u, dan, unos), true)
}

// porukaVracenogLista skriva tehničke greške baze (zapisuje ih u dnevnik
// programa bez sadržaja obrasca i lozinke), a naše poruke ostavlja kakve jesu.
func porukaVracenogLista(dan time.Time, predaj bool, err error) string {
	if service.JeTehnickaGreskaBaze(err) {
		log.Printf("vodočuvarski dnevnik: spremanje lista za %s nije uspjelo: %v", dan.Format("2006-01-02"), err)
		if predaj {
			return "List nije predan ni spremljen jer ga program trenutačno nije uspio spremiti. Pokušaj ponovno. Upisano je ostalo na stranici."
		}
		return "List nije spremljen jer ga program trenutačno nije uspio spremiti. Pokušaj ponovno. Upisano je ostalo na stranici."
	}
	return porukaVracenog(err)
}

// oznaciOtvaranje upisuje na obrazac s kojim je tekstom na listu otvoren
// (napisanoNaListu), a na obrazac lista koji još ne postoji i kad je otvoren,
// da se spremi na svoj dan i kad ga vodočuvar spremi poslije ponoći. Vraćeni
// obrazac već nosi oznaku s kojom je poslan.
func (h *VodocuvarHandler) oznaciOtvaranje(d *VodocuvarPageData) {
	if !d.Vracen {
		d.Napisano = napisanoNaListu(d.List)
	}
	if d.Moj && d.List.ID == "" && d.Otvoreno == "" {
		d.Otvoreno = h.otvaranje.oznaka(d.List.UserID, d.List.Datum, time.Now())
	}
}

// porukaDrugogTeksta kaže da je na listu drugi tekst i što s njim
func porukaDrugogTeksta(predaja bool) string {
	nije, opet := "List nije spremljen", "spremi"
	if predaja {
		nije, opet = "List nije predan ni spremljen", "predaj"
	}
	return nije + " jer je u međuvremenu na njemu spremljen drukčiji tekst, npr. na drugom računalu, u drugoj kartici ili s ranije otvorene stranice. " +
		"Taj je tekst iznad obrasca, a ono što si upisao ostalo je u obrascu. Prepiši u obrazac što ti od njega treba i ponovno " + opet + ". Što ne prepišeš, neće ostati na listu."
}

// porukaVracenog kaže što se s listom nije dogodilo, zašto, i gdje je upisano
func porukaVracenog(err error) string {
	razlog := strings.TrimRight(strings.TrimPrefix(err.Error(), "list nije spremljen: "), ".") + "."
	if errors.Is(err, service.ErrOstaoNacrt) {
		return "List nije predan: " + razlog
	}
	return "List nije spremljen: " + razlog + " Upisano je ostalo na stranici."
}
