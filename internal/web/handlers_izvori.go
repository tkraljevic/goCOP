package web

import (
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gocop/internal/arhiva"
	gocopdb "gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Izvori arhive: tko javlja, koliko mu se vjeruje i ulazi li u spojeni niz.
// Dok je taj popis stajao u kodu, niz iz izvora kojeg na njemu nema učitao bi
// se u bazu i nikad se ne bi vidio — pa se nije dalo razlikovati namjeru od
// propusta. Ovdje se vidi oboje, i tko je što odlučio.

type IzvoriHandler struct {
	arhivaPut func() string
	podaciDir func() string // zajedničko stablo s izvornim datotekama
	svjeza    func() *SvjezaArhiva
	postavi   func(arhiva.Izvor) ([]string, error)
	tmpl      *template.Template
	greske    dnevnikGresaka
}

func NewIzvoriHandler(arhivaPut, podaciDir func() string, postavi func(arhiva.Izvor) ([]string, error),
	tmpl *template.Template) *IzvoriHandler {
	return &IzvoriHandler{arhivaPut: arhivaPut, podaciDir: podaciDir, postavi: postavi, tmpl: tmpl}
}

// IzvorURedu je izvor s onim što se o njemu vidi iz arhive i s diska.
type IzvorURedu struct {
	arhiva.Izvor
	Nizova int
	Zapisa int
	Letve  []string

	// Odakle se čitaju datoteke ovog izvora i što je ondje sada. Arhiva pamti
	// samo imena datoteka koje su u nju ušle; da se vidi je li stiglo nešto
	// novo — ili je disk otkvačen — mora se pogledati na disk.
	Stablo    string // stvarno stablo: vlastita mapa ili zajedničko
	Vlastito  bool
	Dostupno  bool
	Datoteka  int
	GreskaPut string

	// NijeNaPopisu je preračun koji ima nizove, a popis izvora ga nema: ulazi
	// u spoj sa zadanom točnošću i ne može se urediti, jer nema što spremiti
	NijeNaPopisu bool
}

// Skupina svrstava izvor po redu povjerenja — ovjereno, s letve, operativno.
func (i IzvorURedu) Skupina() string { return models.SkupinaIzvora(i.Naziv, i.Red) }

// TocnostTekst vraća točnost za unos u polje, po hrvatski i sa svim
// decimalama koje ima, da spremanje ne zaokruži broj.
func (i IzvorURedu) TocnostTekst() string {
	return strings.ReplaceAll(strconv.FormatFloat(i.Tocnost, 'f', -1, 64), ".", ",")
}

// ImaPodatke javlja stoji li iza izvora išta. Izvor bez ijednog niza je zapis
// o odluci, ne o podacima.
func (i IzvorURedu) ImaPodatke() bool { return i.Nizova > 0 }

// Neiskoristen je izvor koji ima podatke a ne ulazi u spoj — dakle nešto što
// leži u bazi i nigdje se ne vidi.
func (i IzvorURedu) Neiskoristen() bool { return i.Nizova > 0 && i.Iskljucen() }

// Preracun je izvor preračunat s druge letve: ulazi uvijek, na kraj, samo
// ondje gdje mjerenja nema, pa nema kvačice ni reda povjerenja.
func (i IzvorURedu) Preracun() bool { return arhiva.JePreracun(i.Naziv) }

// Kvar je izvor u koji program odlaže sate mjernog uređaja u kvaru (-kvar):
// ne ulazi u spojeni niz, pa stranica ne nudi kvačicu.
func (i IzvorURedu) Kvar() bool { return arhiva.JeKvar(i.Naziv) }

// Iskljucen je izvor koji ne ulazi u spoj. Preračun nikad nije isključen,
// kako god mu stoji kvačica u popisu.
func (i IzvorURedu) Iskljucen() bool { return !i.Ukljucen && !i.Preracun() }

type IzvoriPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions

	Izvori     []IzvorURedu
	Zanemareno int // zapisa koji leže u arhivi a ne ulaze u spoj
	// Svjeza je kartica Svježa arhiva; nil kad program ne daje stanje
	Svjeza    *SvjezaArhiva
	PodaciDir string // zajedničko stablo, ono koje vrijedi kad izvor nema svoje
	// Zabrana kaže zašto se izvori odavde ne mijenjaju; prazno kad se
	// mijenjaju (Odluke (30. 10. 2026.), 10)
	Zabrana string

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

func (h *IzvoriHandler) pageData(r *http.Request) IzvoriPageData {
	ctx := r.Context()
	u, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	return IzvoriPageData{
		CurrentUser: u, Permissions: perms,
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		ActiveNav: "admin", ViewAsBanner: viewBanner(r),
		Zabrana: porukaZabrane(r, zaIzvore),
		Svjeza:  h.stanjeSvjeze(),
	}
}

// stanjeSvjeze je kartica Svježa arhiva; nil kad je program ne daje.
func (h *IzvoriHandler) stanjeSvjeze() *SvjezaArhiva {
	if h.svjeza == nil {
		return nil
	}
	return h.svjeza()
}

func (h *IzvoriHandler) ShowIzvori(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if data.Permissions == nil || !data.Permissions.IsGlobalAdmin {
		http.Error(w, "Izvore arhive uređuje administrator", http.StatusForbidden)
		return
	}
	if put := h.arhivaPut(); put == "" {
		data.ErrorMessage = "Nije poznato gdje arhiva stoji."
	} else if izvori, zanemareno, err := citajIzvoreStranice(put, h.podaciDir()); err != nil {
		h.greske.zapisi(time.Now(), "izvori", "izvori arhive: %v", err)
		data.ErrorMessage = "Arhiva vodostaja se trenutačno ne da pročitati."
	} else {
		data.Izvori, data.Zanemareno = izvori, zanemareno
		data.PodaciDir = h.podaciDir()
	}
	if err := h.tmpl.ExecuteTemplate(w, "izvori.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// citajIzvoreStranice čita izvore za stranicu Izvori arhive: kad arhive još
// nema ili je prazna, vraća prazan popis bez greške; kad postoji a ne da se
// pročitati, vraća grešku.
func citajIzvoreStranice(put, podaciDir string) ([]IzvorURedu, int, error) {
	arh, err := repository.OpenArhiva(put)
	if err != nil || arh == nil {
		return nil, 0, err
	}
	defer func() {
		if cerr := arh.Close(); cerr != nil {
			log.Printf("izvori arhive: zatvaranje arhive: %v", cerr)
		}
	}()
	return citajIzvoreZaStranicu(put, podaciDir)
}

// citajIzvoreZaStranicu spaja popis izvora s onim što o njima piše u nizovima.
// Namjerno ne broji vrijednosti u spoju: to je prolaz kroz šest milijuna
// redaka, a odgovor je ionako u stupcu "uključen".
// statIzvora je ono što arhiva ima od jednog izvora
type statIzvora struct {
	nizova, zapisa int
	letve          []string
}

func citajIzvoreZaStranicu(put, podaciDir string) ([]IzvorURedu, int, error) {
	db, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(put)+"&_pragma=busy_timeout(3000)")
	if err != nil {
		return nil, 0, err
	}
	defer db.Close()

	izvori, err := arhiva.Izvori(db)
	if err != nil {
		return nil, 0, err
	}
	stanje := map[string]*statIzvora{}
	rows, err := db.Query(`SELECT izvor, letva, zapisa FROM nizovi`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var izvor, letva string
		var zapisa int
		if err := rows.Scan(&izvor, &letva, &zapisa); err != nil {
			return nil, 0, err
		}
		s := stanje[izvor]
		if s == nil {
			s = &statIzvora{}
			stanje[izvor] = s
		}
		s.nizova++
		s.zapisa += zapisa
		if !sadrzi(s.letve, letva) {
			s.letve = append(s.letve, letva)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	out := make([]IzvorURedu, 0, len(izvori))
	zanemareno := 0
	for _, i := range izvori {
		red := IzvorURedu{Izvor: i}
		if s := stanje[i.Naziv]; s != nil {
			sort.Strings(s.letve)
			red.Nizova, red.Zapisa, red.Letve = s.nizova, s.zapisa, s.letve
		}
		if red.Neiskoristen() {
			zanemareno += red.Zapisa
		}
		red.Stablo, red.Vlastito = podaciDir, false
		if m := strings.TrimSpace(i.Mapa); m != "" {
			red.Stablo, red.Vlastito = m, true
		}
		red.Dostupno, red.Datoteka, red.GreskaPut = stanjeNaDisku(red.Stablo, i.Naziv)
		out = append(out, red)
		delete(stanje, i.Naziv)
	}
	return append(out, preracuniIzvanPopisa(stanje, podaciDir)...), zanemareno, nil
}

// preracuniIzvanPopisa su preračuni koji imaju nizove, a popis izvora ih nema
// (gradnja ih na popis ne upisuje): i oni ulaze u spoj, pa se moraju vidjeti
func preracuniIzvanPopisa(stanje map[string]*statIzvora, podaciDir string) []IzvorURedu {
	var out []IzvorURedu
	for naziv, s := range stanje {
		if !arhiva.JePreracun(naziv) {
			continue
		}
		sort.Strings(s.letve)
		red := IzvorURedu{Izvor: arhiva.Izvor{Naziv: naziv, Tocnost: arhiva.ZadanaTocnost(naziv)},
			Nizova: s.nizova, Zapisa: s.zapisa, Letve: s.letve, Stablo: podaciDir, NijeNaPopisu: true}
		red.Dostupno, red.Datoteka, red.GreskaPut = stanjeNaDisku(podaciDir, naziv)
		out = append(out, red)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Naziv < out[b].Naziv })
	return out
}

// stanjeNaDisku broji datoteke tog izvora u stablu. Naziv datoteke je ugovor —
// letva_izvor_velicina_vrsta_razdoblje.csv — pa se izvor iz njega i prepoznaje.
func stanjeNaDisku(stablo, izvor string) (dostupno bool, datoteka int, greska string) {
	if stablo == "" {
		return false, 0, "nije zadano gdje datoteke stoje"
	}
	if st, err := os.Stat(stablo); err != nil || !st.IsDir() {
		return false, 0, "mapa nije dostupna"
	}
	puts, err := filepath.Glob(filepath.Join(stablo, "*", "*", "*_"+izvor+"_*.csv"))
	if err != nil {
		return true, 0, "putanja se ne da pročitati"
	}
	return true, len(puts), ""
}

// provjeriIzvorObrasca provjerava mapu i dopuštenost uključivanja izvora prije
// upisa u arhivu; prazno znači da je unos u redu.
func provjeriIzvorObrasca(i arhiva.Izvor) string {
	if i.Mapa != "" {
		if st, err := os.Stat(i.Mapa); err != nil || !st.IsDir() {
			return "Mape " + i.Mapa + " nema, ili nije mapa. Ostavi prazno za zajedničko stablo arhive."
		}
	}
	if arhiva.JeKvar(i.Naziv) && i.Ukljucen {
		return fmt.Sprintf("Izvor %q čuva sate mjernog uređaja u kvaru i ne može se uključiti u spojeni niz.", i.Naziv)
	}
	return ""
}

func sadrzi(s []string, x string) bool {
	for _, v := range s {
		if v == x {
			return true
		}
	}
	return false
}

// SpremiIzvor mijenja jedan izvor i odmah ponovno spaja letve kojih se tiče.
// Spajanje ide u istom zahtjevu, jer polovična promjena — nova točnost a
// stari spoj — znači da stranica pokazuje jedno a arhiva drugo. Izvori su
// postavka ovog računala, pa ih globalni administrator mijenja samo s ovog
// računala ili iz lokalne mreže, kao postavke čvora (Odluke (30. 10. 2026.),
// 10). Odbija se prije nego se išta pročita, pa ni odbijena mapa ne otkriva
// postoji li na disku.
func (h *IzvoriHandler) SpremiIzvor(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if data.Permissions == nil || !data.Permissions.IsGlobalAdmin {
		http.Error(w, "Izvore arhive uređuje administrator", http.StatusForbidden)
		return
	}
	if data.Zabrana != "" {
		http.Error(w, data.Zabrana, http.StatusForbidden)
		return
	}
	naziv := strings.TrimSpace(r.FormValue("naziv"))
	if naziv == "" {
		redirectWith(w, r, "/administracija/izvori", "error", "Izvor bez naziva.")
		return
	}
	tocnost, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(r.FormValue("tocnost")), ",", "."), 64)
	if err != nil || tocnost < 0 {
		redirectWith(w, r, "/administracija/izvori", "error", "Točnost mora biti broj, i ne može biti negativna.")
		return
	}
	red, err := strconv.Atoi(strings.TrimSpace(r.FormValue("red")))
	if err != nil || red < 1 {
		redirectWith(w, r, "/administracija/izvori", "error", "Red povjerenja mora biti cijeli broj veći od nule.")
		return
	}
	i := arhiva.Izvor{
		Naziv: naziv, Tocnost: tocnost, Red: red,
		Ukljucen: r.FormValue("ukljucen") == "1",
		Mapa:     strings.TrimSpace(r.FormValue("mapa")),
		Napomena: strings.TrimSpace(r.FormValue("napomena")),
	}
	if poruka := provjeriIzvorObrasca(i); poruka != "" {
		redirectWith(w, r, "/administracija/izvori", "error", poruka)
		return
	}
	letve, err := h.postavi(i)
	if err != nil {
		log.Printf("izvori arhive: spremanje %s: %v", naziv, err)
		redirectWith(w, r, "/administracija/izvori", "error", "Izvor se trenutačno ne da promijeniti.")
		return
	}
	poruka := fmt.Sprintf("Izvor %s je spremljen.", naziv)
	if n := len(letve); n > 0 {
		poruka = fmt.Sprintf("Izvor %s je spremljen; ponovno %s %d %s: %s.",
			naziv, models.UzBrojHR(n, "spojena", "spojene", "spojeno"), n,
			models.UzBrojHR(n, "letva", "letve", "letava"), strings.Join(letve, ", "))
	}
	redirectWith(w, r, "/administracija/izvori", "success", poruka)
}

// CipIzvora je čip filtra iznad kartica izvora: ključ, natpis i koliko
// izvora pokazuje (Odluke (18. 11. 2026.), Administracija, novo ponašanje 11)
type CipIzvora struct {
	Kljuc, Naziv string
	Broj         int
}

// Cipovi su čipovi filtra: svi, po skupini povjerenja (redom ovjereno, s
// letve, operativno, preračun), isključeni i oni čiji se podaci nigdje ne
// vide. Skupina, isključeni ili nevidljivi bez ijednog izvora nemaju čipa.
func (d IzvoriPageData) Cipovi() []CipIzvora {
	broj := map[string]int{}
	for _, i := range d.Izvori {
		broj[i.Skupina()]++
		if i.Iskljucen() {
			broj["iskljuceni"]++
		}
		if i.Neiskoristen() {
			broj["nevidi"]++
		}
	}
	out := []CipIzvora{{Kljuc: "sve", Naziv: "Svi", Broj: len(d.Izvori)}}
	for _, c := range []CipIzvora{
		{Kljuc: models.SkupinaOvjereno, Naziv: "Ovjereno"}, {Kljuc: models.SkupinaSLetve, Naziv: "S letve"},
		{Kljuc: models.SkupinaOperativno, Naziv: "Operativno"}, {Kljuc: models.SkupinaPreracun, Naziv: "Preračun"},
		{Kljuc: "iskljuceni", Naziv: "Isključeni"}, {Kljuc: "nevidi", Naziv: "Ne vidi se"},
	} {
		if c.Broj = broj[c.Kljuc]; c.Broj > 0 {
			out = append(out, c)
		}
	}
	return out
}
