package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
)

// Plan optimizacije diska, korak 3d (crtež 13a · Prognoze, „Postavke
// prognoze · Ranija prognoza · čuvanje dana”): uz nađeno ranije izdanje
// redak dana kaže što će od dana ostati i nudi „Čuvaj cijeli dan”. Odluke
// (2. 12. 2026.): označavaju oni koji rukom pokreću prognozu, razlog je
// obavezan, a prorijeđen dan nema gumba jer se obrisana izdanja ne vraćaju.

// RedakDana je redak dana uz nađeno ranije izdanje
type RedakDana struct {
	Dan          string // 2006-01-02
	Naslov       string // „Dan 28. 10. 2026.”
	Stanje       string // uz naslov; prazno kad je dan označen (tada stoji čip)
	Opis         string
	Oznacen      bool
	MozeOznaciti bool
	MozeMaknuti  bool
	Upis         bool   // otvoren upis razloga
	Sat          int    // sat traženog izdanja, za povratak na isto
	Odustani     string // poveznica koja zatvara upis razloga
	Oznaci       string // poveznica koja otvara upis razloga
}

// OznaceniDan je jedan redak popisa „Dani označeni rukom”
type OznaceniDan struct {
	Dan, Naslov, Opis string
}

// CuvanjeDana je redak dana i popis označenih dana u odjeljku „Ranija
// prognoza”
type CuvanjeDana struct {
	Redak    *RedakDana
	Oznaceni []OznaceniDan
	Smije    bool // smije označiti i maknuti oznaku
}

// SetCuvaniDani daje stranici oznake dana iz glavne baze. Baza se traži
// tek uz zahtjev: poslužitelj je dobiva (SetDatabase) nakon što složi rute.
func (h *PrognozeHandler) SetCuvaniDani(f func() *repository.CuvaniDaniRepository) {
	h.cuvaniDani = f
}

// oznakeDana su oznake dana u glavnoj bazi; nil bez nje
func (h *PrognozeHandler) oznakeDana() *repository.CuvaniDaniRepository {
	if h.cuvaniDani == nil {
		return nil
	}
	return h.cuvaniDani()
}

// cuvaniDani su oznake dana u glavnoj bazi; nil bez nje
func (s *Server) cuvaniDani() *repository.CuvaniDaniRepository {
	if s.db == nil {
		return nil
	}
	return repository.NewCuvaniDaniRepository(s.db, s.recorder)
}

// datumDana je „28. 10. 2026.” za dan 2006-01-02
func datumDana(dan string) string {
	d, err := time.ParseInLocation(time.DateOnly, dan, models.Zagreb)
	if err != nil {
		return dan
	}
	return d.Format("2. 1. 2006.")
}

// izdanjaDana je „Sva 24 izdanja čuvaju se”, „Svih 25 izdanja čuva se” ili
// „Jedino izdanje toga dana čuva se”, s glagolom u jednini ili množini
func izdanjaDana(n int, jednina, mnozina string) string {
	switch {
	case n == 1:
		return "Jedino izdanje toga dana " + jednina
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return fmt.Sprintf("Sva %d izdanja %s", n, mnozina)
	}
	return fmt.Sprintf("Svih %d izdanja %s", n, jednina)
}

// opisOznake je „Označio Ana Anić 2. 12. 2026.: razlog.”
func opisOznake(o *models.CuvaniDan) string {
	tko := o.Oznacio
	if tko == "" {
		tko = "netko"
	}
	return fmt.Sprintf("Označio %s %s: %s.", tko, o.Oznaceno.In(models.Zagreb).Format("2. 1. 2006."), strings.TrimSuffix(o.Razlog, "."))
}

// opisRanijegDana kaže što će od neoznačenog dana ostati
func opisRanijegDana(s prognoza.StanjeDana, dan string, sad time.Time, smije, upis bool) (stanje, opis string) {
	d, _ := time.ParseInLocation(time.DateOnly, dan, models.Zagreb) // dan je provjeren
	do := prognoza.CuvaSeDo(d)
	switch {
	case s.Dogadaj:
		return "uz događaj", izdanjaDana(s.Izdanja, "ostaje", "ostaju") + " i nakon 90 dana."
	case s.Prorijedjen:
		return "prorijeđen", "Od dana je " + izdanjaPreostalo(s.Izdanja) + "; obrisana se ne vraćaju."
	}
	stanje, ostaje := "bez događaja", "ostaje jedno"
	if s.NiskaVoda {
		stanje, ostaje = "niska voda", "ostaju četiri"
	}
	opis = izdanjaDana(s.Izdanja, "čuva se", "čuvaju se") + " do " + do.Format("2. 1. 2006.")
	if do.Before(sad) {
		opis = izdanjaDana(s.Izdanja, "je još u bazi", "su još u bazi") + "."
	}
	switch {
	case upis:
		return stanje, opis + " Upiši zašto dan treba ostati cijeli; razlog vide svi."
	case smije:
		return stanje, opis + " Poslije " + ostaje + ", osim ako dan označiš."
	}
	return stanje, opis + " Poslije " + ostaje + "."
}

// izdanjaPreostalo je „ostalo jedno izdanje” ili „ostalo 4 izdanja”
func izdanjaPreostalo(n int) string {
	if n == 1 {
		return "ostalo jedno izdanje"
	}
	return fmt.Sprintf("ostalo %d %s", n, models.UzBrojHR(n, "izdanje", "izdanja", "izdanja"))
}

// natragNaIzdanje je stranica s istim traženim izdanjem
func natragNaIzdanje(dan string, sat int, dodatak string) string {
	q := url.Values{"dan": {dan}, "sat": {fmt.Sprint(sat)}}
	if dodatak != "" {
		q.Set(dodatak, "1")
	}
	return "/prognoze/postavke?" + q.Encode() + "#ranije"
}

// cuvanjeDana slaže redak dana uz nađeno izdanje i popis označenih dana
func (h *PrognozeHandler) cuvanjeDana(r *http.Request, ranije RanijiIzvoz, perms *models.UserPermissions) CuvanjeDana {
	oznake := h.oznakeDana()
	if oznake == nil {
		return CuvanjeDana{}
	}
	out := CuvanjeDana{Smije: perms.SmijeGeneriratiPrognozu()}
	popis, err := oznake.Popis(r.Context())
	if err != nil {
		log.Printf("dani označeni rukom: %v", err)
	}
	for i := range popis {
		out.Oznaceni = append(out.Oznaceni, OznaceniDan{Dan: popis[i].Dan, Naslov: datumDana(popis[i].Dan), Opis: opisOznake(&popis[i])})
	}
	if ranije.URL == "" {
		return out
	}
	out.Redak = h.redakDana(r.Context(), oznake, ranije, out.Smije, r.URL.Query().Get("razlog") == "1")
	return out
}

// redakDana je redak dana traženog izdanja; nil kad se stanje ne da pročitati
func (h *PrognozeHandler) redakDana(ctx context.Context, oznake *repository.CuvaniDaniRepository, ranije RanijiIzvoz, smije, upis bool) *RedakDana {
	c := h.citacBaze()
	if c == nil {
		return nil
	}
	s, err := prognoza.StanjeDanaZa(c.db, ranije.Dan)
	if err != nil {
		log.Printf("stanje dana %s: %v", ranije.Dan, err)
		return nil
	}
	o, err := oznake.Dan(ctx, ranije.Dan)
	if err != nil {
		log.Printf("oznaka dana %s: %v", ranije.Dan, err)
		return nil
	}
	red := &RedakDana{Dan: ranije.Dan, Naslov: "Dan " + datumDana(ranije.Dan), Sat: ranije.Sat,
		Odustani: natragNaIzdanje(ranije.Dan, ranije.Sat, ""), Oznaci: natragNaIzdanje(ranije.Dan, ranije.Sat, "razlog")}
	if o != nil {
		red.Oznacen, red.MozeMaknuti = true, smije
		red.Opis = opisOznake(o) + " " + izdanjaDana(s.Izdanja, "ostaje", "ostaju") + " i nakon 90 dana, na svim računalima."
		return red
	}
	red.MozeOznaciti = smije && !s.Dogadaj && !s.Prorijedjen
	red.Upis = upis && red.MozeOznaciti
	red.Stanje, red.Opis = opisRanijegDana(s, ranije.Dan, time.Now(), red.MozeOznaciti, red.Upis)
	return red
}

// povratakIzObrasca je stranica s izdanjem iz obrasca, a bez njega odjeljak
func povratakIzObrasca(r *http.Request, dodatak string) string {
	dan, sat := r.PostFormValue("dan"), r.PostFormValue("sat")
	if _, err := time.Parse(time.DateOnly, dan); err != nil || sat == "" {
		return "/prognoze/postavke#ranije"
	}
	var h int
	if _, err := fmt.Sscan(sat, &h); err != nil || h < 0 || h > 23 {
		return "/prognoze/postavke#ranije"
	}
	return natragNaIzdanje(dan, h, dodatak)
}

// CuvajDan označi dan da njegova izdanja ostanu sva i nakon 90 dana
func (h *PrognozeHandler) CuvajDan(w http.ResponseWriter, r *http.Request) {
	oznake := h.oznakeDana()
	if oznake == nil {
		redirectWith(w, r, "/prognoze/postavke#ranije", "error", "Dan nije označen: na ovom računalu nema baze za oznake.")
		return
	}
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	d := models.CuvaniDan{Dan: r.PostFormValue("dan"), Razlog: r.PostFormValue("razlog")}
	if u != nil {
		d.Oznacio, d.OznacioID = u.FullName, u.ID.String()
	}
	if err := oznake.Oznaci(r.Context(), &d); err != nil {
		redirectWith(w, r, povratakIzObrasca(r, "razlog"), "error", "Dan nije označen: "+porukaOznake(err))
		return
	}
	redirectWith(w, r, povratakIzObrasca(r, ""), "success", "Dan "+datumDana(d.Dan)+" ostaje cijeli i nakon 90 dana, na svim računalima.")
}

// MakniOznakuDana miče oznaku dana; izdanja koja su još u bazi poslije 90
// dana se prorjeđuju
func (h *PrognozeHandler) MakniOznakuDana(w http.ResponseWriter, r *http.Request) {
	oznake := h.oznakeDana()
	if oznake == nil {
		redirectWith(w, r, "/prognoze/postavke#ranije", "error", "Oznaka nije maknuta: na ovom računalu nema baze za oznake.")
		return
	}
	dan := r.PostFormValue("dan")
	if err := oznake.Makni(r.Context(), dan); err != nil {
		log.Printf("micanje oznake dana %s: %v", dan, err)
		redirectWith(w, r, povratakIzObrasca(r, ""), "error", "Oznaka nije maknuta zbog greške u bazi. Pokušaj ponovno.")
		return
	}
	redirectWith(w, r, povratakIzObrasca(r, ""), "success", "Oznaka dana "+datumDana(dan)+" je maknuta.")
}

// porukaOznake kaže korisniku što ne valja s oznakom
func porukaOznake(err error) string {
	for _, poznata := range []error{models.ErrDanCuvanja, models.ErrRazlogCuvanja, models.ErrDugRazlog} {
		if errors.Is(err, poznata) {
			return err.Error() + "."
		}
	}
	log.Printf("oznaka dana: %v", err)
	return "greška u bazi. Pokušaj ponovno."
}
