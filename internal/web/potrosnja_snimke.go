package web

// Potrošnja resursa › Snimka po poslovima (crteži 18b · 7a, 7b, 7c i 7d):
// pokretanje i prekid snimke, popis snimki, sačuvane snimke, stranica jedne
// snimke s preuzimanjem i brisanjem. Snimka teče u pozadini; zatvaranje
// stranice je ne prekida. Tablice po poslu na stranici snimke dolaze
// zasebno (čitač snimke).

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"path/filepath"
	"time"

	"gocop/internal/models"
	"gocop/internal/potrosnja"
)

// Poruke snimanja
const (
	porukaSnimkaTece       = "Snimka već traje, pričekaj da završi."
	porukaNemaSnimke       = "Te snimke nema. Možda je obrisana."
	porukaBezSnimanja      = "Snimanje nije uključeno na ovom računalu."
	porukaNijePokrenuta    = "Snimka nije pokrenuta: program ne može pisati u mapu snimki uz bazu. Provjeri ima li mjesta na disku i pokušaj ponovno."
	porukaNijePromijenjena = "Snimka nije promijenjena: program ne može pisati u mapu snimki. Pokušaj ponovno."
	porukaNijeObrisana     = "Snimka nije obrisana: program ne može maknuti njezine datoteke. Pokušaj ponovno."
	adresaPotrosnje        = "/administracija/potrosnja"
	zadnjihSnimki          = 3
	zadnjihSacuvanih       = 4
	sidroSnimke            = "#snimka"
	adresaSnimkePrefix     = adresaPotrosnje + "/snimke/"
)

// SnimkaUTijeku je traka „Snimam 30 sekundi, još 12 s.” na stranici.
type SnimkaUTijeku struct {
	Tece     bool   `json:"tece"`
	Recenica string `json:"recenica"`
	Postotak int    `json:"postotak"`
}

// snimkaUTijeku piše stanje snimke koja teče
func snimkaUTijeku(s *potrosnja.Snimac, sad time.Time) SnimkaUTijeku {
	if s == nil {
		return SnimkaUTijeku{}
	}
	st := s.Stanje()
	if !st.Tece {
		return SnimkaUTijeku{}
	}
	ukupno, proslo := st.Kraj.Sub(st.Pocetak), sad.Sub(st.Pocetak)
	out := SnimkaUTijeku{Tece: true, Postotak: 100}
	if ukupno > 0 {
		out.Postotak = min(max(int(math.Round(float64(proslo)/float64(ukupno)*100)), 0), 100)
	}
	ostalo := st.Kraj.Sub(sad)
	if ostalo <= 0 {
		out.Recenica = "Spremam snimku."
		return out
	}
	out.Recenica = fmt.Sprintf("Snimam %s, još %s. Stranicu smiješ zatvoriti, snimka se sprema i bez nje.",
		sekundiHR(ukupno), trajanjeHR(ostalo.Round(time.Second)))
	return out
}

// sekundiHR: „30 sekundi”
func sekundiHR(d time.Duration) string {
	n := int(d.Round(time.Second).Seconds())
	return fmt.Sprintf("%d %s", n, models.UzBrojHR(n, "sekundu", "sekunde", "sekundi"))
}

// RedakSnimke je jedna snimka u popisu.
type RedakSnimke struct {
	Href     string
	Naslov   string // „2. 12. 2026. u 14:45 · 30 s”
	Opis     string
	Velicina string
	Sacuvana bool
}

// PrikazSnimki je kartica Snimka po poslovima i Sačuvane snimke.
type PrikazSnimki struct {
	Ukljuceno     bool // snimanje postoji na ovom računalu
	PotvrdaObrane bool // prvi pritisak u obrani: pitanje prije snimanja
	Zadnje        []RedakSnimke
	Svih          int
	SveVidljive   bool
	Sacuvane      []RedakSnimke
	Sacuvanih     int
	Mapa          string // „31 snimka · 212 MB od 500 MB”
	MapaPostotak  int
	MapaSacuvane  string // „Od toga 6 sačuvanih, 61 MB.”
	Greska        string
}

// datumSnimkeHR: „2. 12. 2026. u 14:45”
func datumSnimkeHR(t time.Time) string {
	t = t.In(models.Zagreb)
	return fmt.Sprintf("%d. %d. %d. u %s", t.Day(), int(t.Month()), t.Year(), t.Format("15:04"))
}

// opisSnimkeHR je rečenica o snimci: koliko je procesora potrošeno i je li
// prekinuta ili snimana u obrani
func opisSnimkeHR(sn potrosnja.Snimka) string {
	s := "Program je u tom vremenu potrošio " + trajanjeHR(sn.Procesor) + " procesorskog vremena."
	if sn.Prekinuta {
		s += " Snimka je prekinuta nakon " + trajanjeHR(sn.Trajanje.Round(time.Second)) + "."
	}
	if sn.Obrana {
		s += " Za vrijeme snimke trajala je obrana od poplava."
	}
	return s
}

// redakSnimke je snimka u popisu
func redakSnimke(sn potrosnja.Snimka) RedakSnimke {
	return RedakSnimke{
		Href: adresaSnimkePrefix + sn.Ime, Naslov: datumSnimkeHR(sn.Pocetak) + " · " + trajanjeHR(sn.Trajanje.Round(time.Second)),
		Opis: opisSnimkeHR(sn), Velicina: bajtoviHR(uint64(max(sn.Bajtova, 0))), Sacuvana: sn.Sacuvana,
	}
}

// prikazSnimki slaže popis zadnjih i sačuvanih snimki
func (h *potrosnjaStranica) prikazSnimki(r *http.Request) PrikazSnimki {
	sn := h.snimac()
	if sn == nil {
		return PrikazSnimki{}
	}
	p := PrikazSnimki{Ukljuceno: true, PotvrdaObrane: r.URL.Query().Get("potvrda") == "obrana",
		SveVidljive: r.URL.Query().Get("sve") == "1"}
	snimke, err := sn.Snimke()
	if err != nil {
		p.Greska = "Mapa snimki se ne da pročitati: " + err.Error()
		return p
	}
	p.Svih = len(snimke)
	for i, s := range snimke {
		if i < zadnjihSnimki || p.SveVidljive {
			p.Zadnje = append(p.Zadnje, redakSnimke(s))
		}
		if s.Sacuvana {
			p.Sacuvanih++
			if len(p.Sacuvane) < zadnjihSacuvanih {
				p.Sacuvane = append(p.Sacuvane, redakSnimke(s))
			}
		}
	}
	z := potrosnja.ZauzeceSnimki(snimke)
	p.Mapa = fmt.Sprintf("%d %s · %s od %s", z.Snimki, models.UzBrojHR(z.Snimki, "snimka", "snimke", "snimki"),
		bajtoviHR(uint64(z.Bajtova)), bajtoviHR(potrosnja.NajviseBajtova))
	p.MapaPostotak = min(int(math.Round(float64(z.Bajtova)/potrosnja.NajviseBajtova*100)), 100)
	p.MapaSacuvane = fmt.Sprintf("Od toga %d %s, %s.", z.Sacuvanih,
		models.UzBrojHR(z.Sacuvanih, "sačuvana", "sačuvane", "sačuvanih"), bajtoviHR(uint64(z.Sacuvanog)))
	return p
}

// snimi pokreće snimku od 30 s. U obrani prvi pritisak samo pita (crtež
// 7a); snima se tek s potvrdom.
func (h *potrosnjaStranica) snimi(w http.ResponseWriter, r *http.Request) {
	sn := h.snimac()
	if sn == nil {
		redirectWith(w, r, adresaPotrosnje+sidroSnimke, "error", porukaBezSnimanja)
		return
	}
	obrana := h.uObrani != nil && h.uObrani(r.Context())
	if obrana && r.FormValue("potvrda") != "da" {
		http.Redirect(w, r, adresaPotrosnje+"?potvrda=obrana"+sidroSnimke, http.StatusSeeOther)
		return
	}
	if _, err := sn.Pocni(obrana); err != nil {
		poruka := porukaSnimkaTece
		if !errors.Is(err, potrosnja.ErrSnimkaTece) {
			log.Printf("potrošnja resursa: snimka nije pokrenuta: %v", err)
			poruka = porukaNijePokrenuta
		}
		redirectWith(w, r, adresaPotrosnje+sidroSnimke, "error", poruka)
		return
	}
	http.Redirect(w, r, adresaPotrosnje+sidroSnimke, http.StatusSeeOther)
}

// prekini zaustavlja snimku; snimljeno se sprema kao prekinuta snimka
func (h *potrosnjaStranica) prekini(w http.ResponseWriter, r *http.Request) {
	if sn := h.snimac(); sn != nil && sn.Prekini() {
		redirectWith(w, r, adresaPotrosnje+sidroSnimke, "success", "Snimka je prekinuta; snimljeno je spremljeno.")
		return
	}
	http.Redirect(w, r, adresaPotrosnje+sidroSnimke, http.StatusSeeOther)
}

// PotrosnjaSnimkaPageData je stranica jedne snimke.
type PotrosnjaSnimkaPageData struct {
	CurrentUser    *models.User
	Permissions    *models.UserPermissions
	ActiveNav      string
	Snimka         potrosnja.Snimka
	Naslov         string
	Opis           string
	Trajanje       string
	Href           string
	DatotekaCPU    string // ime preuzete datoteke, za naredbu go tool pprof
	SuccessMessage string
	ErrorMessage   string
	ViewAsBanner
}

// nadjiSnimku čita snimku iz adrese ili javlja da je nema
func (h *potrosnjaStranica) nadjiSnimku(w http.ResponseWriter, r *http.Request) (*potrosnja.Snimac, potrosnja.Snimka, bool) {
	s := h.snimac()
	if s == nil {
		redirectWith(w, r, adresaPotrosnje, "error", porukaBezSnimanja)
		return nil, potrosnja.Snimka{}, false
	}
	sn, err := s.Snimka(r.PathValue("ime"))
	if err != nil {
		redirectWith(w, r, adresaPotrosnje+sidroSnimke, "error", porukaNemaSnimke)
		return nil, potrosnja.Snimka{}, false
	}
	return s, sn, true
}

// snimka ispisuje stranicu jedne snimke (crtež 7c, sačuvana 7d)
func (h *potrosnjaStranica) snimka(w http.ResponseWriter, r *http.Request) {
	_, sn, ok := h.nadjiSnimku(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	u, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	trajanje := trajanjeHR(sn.Trajanje.Round(time.Second))
	data := PotrosnjaSnimkaPageData{
		CurrentUser: u, Permissions: perms, ActiveNav: "admin", ViewAsBanner: viewBanner(r),
		Snimka: sn, Naslov: "Snimka " + datumSnimkeHR(sn.Pocetak), Trajanje: trajanje,
		Opis: sekundiHR(sn.Trajanje) + ". " + opisSnimkeHR(sn), Href: adresaSnimkePrefix + sn.Ime,
		DatotekaCPU:    potrosnja.DatotekaProcesor + "-" + sn.Ime + ".pb.gz",
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
	}
	if sn.Trajanje >= time.Minute {
		data.Opis = trajanje + ". " + opisSnimkeHR(sn)
	}
	if err := h.tmplSnimka.ExecuteTemplate(w, "administracija_potrosnja_snimka.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// datotekePreuzimanja su imena u adresi preuzimanja i vrste datoteka
var datotekePreuzimanja = map[string]string{
	"cpu.pb.gz":      potrosnja.DatotekaProcesor,
	"heap.pb.gz":     potrosnja.DatotekaMemorija,
	"gorutine.pb.gz": potrosnja.DatotekaZadaci,
}

// preuzmi daje sirovu snimku za go tool pprof; samo datoteke iz mape snimki
func (h *potrosnjaStranica) preuzmi(w http.ResponseWriter, r *http.Request) {
	s := h.snimac()
	vrsta, ok := datotekePreuzimanja[r.PathValue("datoteka")]
	if s == nil || !ok {
		http.NotFound(w, r)
		return
	}
	put, err := s.Datoteka(r.PathValue("ime"), vrsta)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(put)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, put)
}

// sacuvaj izuzima snimku iz samostalnog brisanja ili je vraća u obične
func (h *potrosnjaStranica) sacuvaj(w http.ResponseWriter, r *http.Request) {
	s, sn, ok := h.nadjiSnimku(w, r)
	if !ok {
		return
	}
	sacuvana := r.FormValue("sacuvana") != "ne"
	if err := s.Sacuvaj(sn.Ime, sacuvana); err != nil {
		log.Printf("potrošnja resursa: snimka %s nije promijenjena: %v", sn.Ime, err)
		redirectWith(w, r, adresaSnimkePrefix+sn.Ime, "error", porukaNijePromijenjena)
		return
	}
	// vraćena u obične može odmah otići ako je bila najstarija iznad
	// granice; tada njezina stranica javi da je nema
	poruka := "Snimka je sačuvana: ne briše se sama."
	if !sacuvana {
		poruka = "Snimka je opet obična: briše se sama kad je mapa snimki puna."
	}
	redirectWith(w, r, adresaSnimkePrefix+sn.Ime, "success", poruka)
}

// obrisi briše snimku i vraća na Potrošnju resursa
func (h *potrosnjaStranica) obrisi(w http.ResponseWriter, r *http.Request) {
	s, sn, ok := h.nadjiSnimku(w, r)
	if !ok {
		return
	}
	if err := s.Obrisi(sn.Ime); err != nil {
		log.Printf("potrošnja resursa: snimka %s nije obrisana: %v", sn.Ime, err)
		redirectWith(w, r, adresaSnimkePrefix+sn.Ime, "error", porukaNijeObrisana)
		return
	}
	redirectWith(w, r, adresaPotrosnje+sidroSnimke, "success", "Snimka od "+datumSnimkeHR(sn.Pocetak)+" je obrisana.")
}
