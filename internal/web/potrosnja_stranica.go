package web

// Administracija › Potrošnja resursa (crtež 18b · 7): koliko procesora i
// memorije troši goCOP na ovom računalu i koji posao to troši. Stranica je
// samo za globalnog administratora, svojim očima (samoAdmin +
// ogradaPotrosnje), s ovog računala, iz lokalne mreže i izvana kroz tunel
// (Odluke (13. 12. 2026.); dotad samo bez tunela, Odluke (2. 12. 2026.), 1).
// Brojke uživo stranica pita svakih 5 s, i to samo dok je vidljiva.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/potrosnja"
)

// BrojkePotrosnje su brojke sa stranice, već ispisane hrvatski. Isti oblik
// ide u predložak i u JSON za osvježavanje.
type BrojkePotrosnje struct {
	Procesor         string            `json:"procesor"`
	Memorija         string            `json:"memorija"`
	MemorijaNatpis   string            `json:"memorijaNatpis"`
	Zadataka         string            `json:"zadataka"`
	Ciscenje         string            `json:"ciscenje"`
	Dijelovi         []DioMemorije     `json:"dijelovi"`
	MemorijaUkupno   string            `json:"memorijaUkupno"`
	MemorijaBaza     string            `json:"memorijaBaza"`
	Stupci           []StupacProcesora `json:"stupci"`
	ProcesorRecenica string            `json:"procesorRecenica"`
	Poslovi          []RedakPosla      `json:"poslovi"`
	Radi             string            `json:"radi"`
	Snimka           SnimkaUTijeku     `json:"snimka"`
}

// DioMemorije je jedna traka u kartici Memorija.
type DioMemorije struct {
	Naziv      string `json:"naziv"`
	Vrijednost string `json:"vrijednost"`
	Postotak   int    `json:"postotak"` // širina trake, 0–100
}

// StupacProcesora je jedan stupac grafa „Procesor zadnjih 10 minuta”.
type StupacProcesora struct {
	Visina    int    `json:"visina"` // 0–100, prema najvišem stupcu
	SatniKrug bool   `json:"satniKrug"`
	Naslov    string `json:"naslov"` // „14:46 · 41 %”
}

// RedakPosla je jedan redak tablice „Poslovi u pozadini”.
type RedakPosla struct {
	Naziv    string `json:"naziv"`
	Zadnji   string `json:"zadnji"`
	Trajanje string `json:"trajanje"`
	Prosjek  string `json:"prosjek"`
	Sada     string `json:"sada"`
	Radi     bool   `json:"radi"`
}

// ulazPotrosnje je sve što stranica pita program; test ga složi sam
type ulazPotrosnje struct {
	sad, pokrenut time.Time
	proces        potrosnja.Proces
	memorija      potrosnja.MemorijaPrograma
	minuta        float64
	znaMinutu     bool
	stupci        []potrosnja.Stupac
	poslovi       []potrosnja.StanjePosla
}

// ulazSada čita brojke ovog procesa
func ulazSada() ulazPotrosnje {
	sad := time.Now()
	p := potrosnja.ProcesSada()
	minuta, zna := potrosnja.ProcesorZadnjeMinute(p, sad)
	return ulazPotrosnje{
		sad: sad, pokrenut: potrosnja.Pokrenut(), proces: p, memorija: potrosnja.Memorija(),
		minuta: minuta, znaMinutu: zna, stupci: potrosnja.StupciProcesora(), poslovi: potrosnja.Poslovi(),
	}
}

// slozBrojke ispisuje brojke onako kako stoje na stranici
func slozBrojke(u ulazPotrosnje) BrojkePotrosnje {
	b := BrojkePotrosnje{
		Procesor: "—", Memorija: "—", MemorijaNatpis: "memorija programa na računalu",
		Zadataka: grupirajHR(u.memorija.Gorutina), Ciscenje: postotakHR(u.memorija.UdioCiscenja),
		Radi: "radi " + dugoHR(u.sad.Sub(u.pokrenut)),
	}
	if u.znaMinutu {
		b.Procesor = postotakHR(u.minuta)
	}
	m, p := u.memorija, u.proces
	if p.ZnaMemoriju {
		b.Memorija = bajtoviHR(p.Memorija)
		if p.MemorijaNajvise {
			b.MemorijaNatpis = "memorija programa na računalu, najviše od pokretanja"
		}
	}
	b.Dijelovi, b.MemorijaUkupno, b.MemorijaBaza = dijeloviMemorije(m, p)
	b.Stupci, b.ProcesorRecenica = stupciProcesora(u.stupci, p)
	b.Poslovi = redciPoslova(u.poslovi, u.sad)
	return b
}

// dijeloviMemorije su trake kartice Memorija i dvije rečenice ispod njih.
// Traka je udio u memoriji na računalu, a kad se ona ne zna, u onome što
// drži Go. Baza SQLite i ostalo izvan Go-a je razlika do memorije na
// računalu; na macOS-u, gdje se zna samo najviše od pokretanja, nema je.
func dijeloviMemorije(m potrosnja.MemorijaPrograma, p potrosnja.Proces) ([]DioMemorije, string, string) {
	trenutna := p.ZnaMemoriju && !p.MemorijaNajvise
	osnova := m.UkupnoGo
	if trenutna && p.Memorija > osnova {
		osnova = p.Memorija
	}
	dio := func(naziv string, n uint64) DioMemorije {
		d := DioMemorije{Naziv: naziv, Vrijednost: bajtoviHR(n)}
		if osnova > 0 {
			d.Postotak = int(math.Round(float64(n) / float64(osnova) * 100))
		}
		return d
	}
	d := []DioMemorije{
		dio("Podaci programa", m.Podaci),
		dio("Rezerva za nove podatke", m.Rezerva),
		dio("Zadaci (gorutine)", m.Zadaci),
		dio("Ostalo u Go-u", m.OstaloGo),
	}
	cilj := " Sljedeće čišćenje memorije počinje kod " + bajtoviHR(m.CiljCiscenja) + " podataka."
	switch {
	case trenutna:
		var izvan uint64
		if p.Memorija > m.UkupnoGo {
			izvan = p.Memorija - m.UkupnoGo
		}
		d = append(d, dio("Baza SQLite i ostalo izvan Go-a", izvan))
		return d, "Ukupno na računalu " + bajtoviHR(p.Memorija) + "." + cilj,
			"SQLite radi izvan Go-ove memorije, pa se vidi samo kao razlika do ukupnog."
	case p.ZnaMemoriju:
		return d, "Na računalu najviše od pokretanja " + bajtoviHR(p.Memorija) + "; Go sada drži " + bajtoviHR(m.UkupnoGo) + "." + cilj,
			"SQLite radi izvan Go-ove memorije, a ovaj sustav javlja samo najviše od pokretanja, pa se baza ovdje ne vidi."
	}
	return d, "Go drži " + bajtoviHR(m.UkupnoGo) + "; koliko program drži na računalu, ovaj sustav ne javlja." + cilj,
		"SQLite radi izvan Go-ove memorije, pa se ovdje ne vidi."
}

// najnizaVisina je udio procesora koji graf crta punom visinom kad su svi
// stupci niži; da mirno računalo ne izgleda zauzeto
const najnizaVisina = 0.1

// stupciProcesora crta stupce prema najvišem i piše rečenicu ispod grafa
func stupciProcesora(stupci []potrosnja.Stupac, p potrosnja.Proces) ([]StupacProcesora, string) {
	od := ""
	if p.ZnaProcesor {
		od = " Od pokretanja program je potrošio " + trajanjeHR(p.Procesor) + " procesorskog vremena."
	}
	if len(stupci) == 0 {
		if !p.ZnaProcesor {
			return nil, "Ovaj sustav ne javlja koliko procesora program troši."
		}
		return nil, "Prvi stupac stiže 15 sekundi nakon pokretanja programa." + od
	}
	najvisi, zbroj := stupci[0], 0.0
	for _, s := range stupci {
		zbroj += s.Udio
		if s.Udio > najvisi.Udio {
			najvisi = s
		}
	}
	vrh := max(najvisi.Udio, najnizaVisina)
	out := make([]StupacProcesora, len(stupci))
	for i, s := range stupci {
		out[i] = StupacProcesora{
			Visina: int(math.Round(s.Udio / vrh * 100)), SatniKrug: s.SatniKrug,
			Naslov: s.Kraj.In(models.Zagreb).Format("15:04:05") + " · " + postotakHR(s.Udio),
		}
	}
	return out, "Prosjek " + postotakHR(zbroj/float64(len(stupci))) + ", najviše " + postotakHR(najvisi.Udio) +
		" u " + najvisi.Kraj.In(models.Zagreb).Format("15:04") + "." + od
}

// imenaPoslova su nazivi poslova u tablici kad nisu samo ime oznake s
// velikim slovom
var imenaPoslova = map[string]string{
	potrosnja.SatniKrug:      "Satni krug (vodostaji i prognoza)",
	potrosnja.SatniKrugRucno: "Satni krug, pokrenut ručno",
	potrosnja.PosaoWeb:       "Web zahtjevi",
	peers.PosaoSlanje:        "Razmjena s računalima, slanje",
	peers.PosaoPrimanje:      "Razmjena s računalima, primanje",
}

// nazivPosla je naziv u tablici
func nazivPosla(ime string) string {
	if n, ok := imenaPoslova[ime]; ok {
		return n
	}
	if ime == "" {
		return ime
	}
	r := []rune(ime)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// redoslijedPosla: satni krug prvi, web zahtjevi zadnji, ostali po nazivu
func redoslijedPosla(ime string) int {
	switch ime {
	case potrosnja.SatniKrug:
		return 0
	case potrosnja.SatniKrugRucno:
		return 1
	case potrosnja.PosaoWeb:
		return 3
	}
	return 2
}

// redciPoslova ispisuje tablicu „Poslovi u pozadini”. Posao koji radi ima
// „sada” i koliko traje do sada; više istodobnih piše koliko ih je. Web
// zahtjevi uvijek pišu koliko ih je i zadnji dovršeni, jer je jedan od njih
// i ovo osvježavanje stranice.
func redciPoslova(poslovi []potrosnja.StanjePosla, sad time.Time) []RedakPosla {
	poslovi = slices.Clone(poslovi)
	slices.SortStableFunc(poslovi, func(a, b potrosnja.StanjePosla) int {
		return cmp.Or(cmp.Compare(redoslijedPosla(a.Ime), redoslijedPosla(b.Ime)),
			strings.Compare(nazivPosla(a.Ime), nazivPosla(b.Ime)))
	})
	out := make([]RedakPosla, 0, len(poslovi))
	for _, s := range poslovi {
		r := RedakPosla{Naziv: nazivPosla(s.Ime), Zadnji: kadHR(s.ZadnjiPocetak, sad), Trajanje: "—", Prosjek: "—", Sada: "—"}
		if s.Pokretanja > s.RadiSada {
			r.Trajanje, r.Prosjek = trajanjeHR(s.ZadnjeTrajanje), trajanjeHR(s.Prosjek)
		}
		switch {
		case s.RadiSada == 1 && s.Ime != potrosnja.PosaoWeb:
			r.Zadnji, r.Sada, r.Radi = "sada", "radi", true
			r.Trajanje = trajanjeHR(sad.Sub(s.ZadnjiPocetak)) + " do sada"
		case s.RadiSada > 0:
			r.Zadnji, r.Sada, r.Radi = "sada", strconv.Itoa(s.RadiSada), true
		}
		out = append(out, r)
	}
	return out
}

// kadHR je sat zadnjeg početka danas, a za ranije dane i datum
func kadHR(t, sad time.Time) string {
	if t.IsZero() {
		return "—"
	}
	t, sad = t.In(models.Zagreb), sad.In(models.Zagreb)
	if t.YearDay() == sad.YearDay() && t.Year() == sad.Year() {
		return t.Format("15:04")
	}
	return fmt.Sprintf("%d. %d. u %s", t.Day(), int(t.Month()), t.Format("15:04"))
}

// decimalnoHR ispisuje broj s jednom decimalom i zarezom, bez ",0"
func decimalnoHR(x float64) string {
	s := strconv.FormatFloat(math.Round(x*10)/10, 'f', 1, 64)
	s = strings.TrimSuffix(s, ".0")
	return strings.Replace(s, ".", ",", 1)
}

// postotakHR: ispod 10 % s jednom decimalom („1,8 %”), inače cijeli („41 %”)
func postotakHR(udio float64) string {
	p := udio * 100
	if p < 9.95 {
		return decimalnoHR(p) + " %"
	}
	return strconv.Itoa(int(math.Round(p))) + " %"
}

// grupirajHR razdvaja tisućice točkom: 1.214
func grupirajHR(n uint64) string {
	s := strconv.FormatUint(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

// bajtoviHR: „412 MB”, od 10 GB „12 GB”, između „1,2 GB”
func bajtoviHR(n uint64) string {
	const mb, gb = 1 << 20, 1 << 30
	switch {
	case n >= 10*gb:
		return grupirajHR(uint64(math.Round(float64(n)/gb))) + " GB"
	case n >= gb:
		return decimalnoHR(float64(n)/gb) + " GB"
	case n >= mb:
		return grupirajHR(uint64(math.Round(float64(n)/mb))) + " MB"
	}
	return grupirajHR(uint64(math.Round(float64(n)/1024))) + " kB"
}

// trajanjeHR: „manje od 1 ms”, „40 ms”, „0,2 s”, „38 s”, „3 min 52 s”, „2 h 41 min”
func trajanjeHR(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return "manje od 1 ms"
	case d < 100*time.Millisecond:
		return strconv.FormatInt(d.Milliseconds(), 10) + " ms"
	case d < 10*time.Second:
		return decimalnoHR(d.Seconds()) + " s"
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + " s"
	case d < time.Hour:
		if s := int(d.Seconds()) % 60; s > 0 {
			return fmt.Sprintf("%d min %d s", int(d.Minutes()), s)
		}
		return fmt.Sprintf("%d min", int(d.Minutes()))
	}
	if m := int(d.Minutes()) % 60; m > 0 {
		return fmt.Sprintf("%d h %d min", int(d.Hours()), m)
	}
	return fmt.Sprintf("%d h", int(d.Hours()))
}

// dugoHR je koliko program radi: „12 min”, „5 h i 12 min”, „3 dana i 4 h”
func dugoHR(d time.Duration) string {
	switch {
	case d < time.Hour:
		m := max(int(d.Minutes()), 0)
		return fmt.Sprintf("%d min", m)
	case d < 24*time.Hour:
		h, m := int(d.Hours()), int(d.Minutes())%60
		if m == 0 {
			return fmt.Sprintf("%d h", h)
		}
		return fmt.Sprintf("%d h i %d min", h, m)
	}
	dani, h := int(d.Hours())/24, int(d.Hours())%24
	s := fmt.Sprintf("%d %s", dani, models.UzBrojHR(dani, "dan", "dana", "dana"))
	if h > 0 {
		s += fmt.Sprintf(" i %d h", h)
	}
	return s
}

// sustavHR je ime sustava i broj jezgri: „Windows · 8 jezgri”
func sustavHR(goos string, jezgri int) string {
	ime := map[string]string{"windows": "Windows", "linux": "Linux", "darwin": "macOS"}[goos]
	if ime == "" {
		ime = goos
	}
	return fmt.Sprintf("%s · %d %s", ime, jezgri, models.UzBrojHR(jezgri, "jezgra", "jezgre", "jezgri"))
}

// PotrosnjaPageData je stranica Potrošnja resursa.
type PotrosnjaPageData struct {
	CurrentUser    *models.User
	Permissions    *models.UserPermissions
	ActiveNav      string
	Racunalo       string
	Izdanje        string
	Sustav         string
	Brojke         BrojkePotrosnje
	Snimke         PrikazSnimki
	SuccessMessage string
	ErrorMessage   string
	ViewAsBanner
}

// potrosnjaStranica je rukovatelj stranice i brojki uživo
type potrosnjaStranica struct {
	tmpl        *template.Template
	tmplSnimka  *template.Template
	imeRacunala func() string
	ulaz        func() ulazPotrosnje
	snimac      func() *potrosnja.Snimac   // nil kad snimanje nije uključeno
	uObrani     func(context.Context) bool // traje li obrana od poplava
	sad         func() time.Time
}

// brojkeSada su brojke uživo sa stanjem snimke
func (h *potrosnjaStranica) brojkeSada() BrojkePotrosnje {
	b := slozBrojke(h.ulaz())
	b.Snimka = snimkaUTijeku(h.snimac(), h.sad())
	return b
}

// prikazi ispisuje stranicu s brojkama u trenutku otvaranja
func (h *potrosnjaStranica) prikazi(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	data := PotrosnjaPageData{
		CurrentUser: u, Permissions: perms, ActiveNav: "admin", ViewAsBanner: viewBanner(r),
		Racunalo: h.imeRacunala(), Izdanje: verzijaPrograma, Sustav: sustavHR(runtime.GOOS, potrosnja.Jezgri()),
		Brojke: h.brojkeSada(), SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
	}
	data.Snimke = h.prikazSnimki(r)
	if err := h.tmpl.ExecuteTemplate(w, "administracija_potrosnja.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// brojke daje brojke uživo za osvježavanje stranice
func (h *potrosnjaStranica) brojke(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(h.brojkeSada()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// imeOvogRacunala je ime čvora, a bez razmjene ime računala od sustava
func (s *Server) imeOvogRacunala() string {
	if s.peersService != nil {
		if n := s.peersService.Node(); n.Name != "" {
			return n.Name
		}
	}
	ime, _ := os.Hostname() // bez imena od sustava čip ostaje prazan
	return ime
}

// zabranaPotrosnje kaže zašto zahtjev ne smije na Potrošnju resursa; nil
// kad smije. Iste zabrane i poruke kao smijeMijenjatiCvor, ali bez provjere
// odakle zahtjev dolazi.
func zabranaPotrosnje(r *http.Request) *zabranaCvora {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if perms == nil || !perms.IsGlobalAdmin {
		return zabranaNijeAdmin
	}
	if gleda, _ := r.Context().Value(contextKeyViewing).(bool); gleda {
		return zabranaTudjimOcima
	}
	return nil
}

// ogradaPotrosnje pušta samo globalnog administratora, svojim očima, i
// izvana kroz tunel: sve na stranici, od pregleda uživo do brisanja snimki
// (Odluke (13. 12. 2026.)). Ostale ograde čvora (samoNaCvoru) i dalje
// traže ovo računalo ili lokalnu mrežu.
func ogradaPotrosnje(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if z := zabranaPotrosnje(r); z != nil {
			http.Error(w, z.potrosnja, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// stranicaPotrosnje je stranica s pravim brojkama ovog programa
func (s *Server) stranicaPotrosnje() *potrosnjaStranica {
	return &potrosnjaStranica{
		tmpl: s.templates["administracija_potrosnja.html"], tmplSnimka: s.templates["administracija_potrosnja_snimka.html"],
		imeRacunala: s.imeOvogRacunala, ulaz: ulazSada, sad: time.Now,
		snimac:  func() *potrosnja.Snimac { return s.snimacPotrosnje },
		uObrani: func(ctx context.Context) bool { return s.zidService != nil && s.zidService.ObranaTraje(ctx) },
	}
}

// rutePotrosnje spaja stranicu Potrošnja resursa
func (s *Server) rutePotrosnje() {
	h := s.stranicaPotrosnje()
	s.mux.Handle("GET /administracija/potrosnja", s.samoAdmin(ogradaPotrosnje(h.prikazi)))
	s.mux.Handle("GET /administracija/potrosnja/brojke", s.samoAdmin(ogradaPotrosnje(h.brojke)))
	s.mux.Handle("POST /administracija/potrosnja/snimi", s.samoAdmin(ogradaPotrosnje(h.snimi)))
	s.mux.Handle("POST /administracija/potrosnja/prekini", s.samoAdmin(ogradaPotrosnje(h.prekini)))
	s.mux.Handle("GET /administracija/potrosnja/snimke/{ime}", s.samoAdmin(ogradaPotrosnje(h.snimka)))
	s.mux.Handle("GET /administracija/potrosnja/snimke/{ime}/{datoteka}", s.samoAdmin(ogradaPotrosnje(h.preuzmi)))
	s.mux.Handle("POST /administracija/potrosnja/snimke/{ime}/sacuvaj", s.samoAdmin(ogradaPotrosnje(h.sacuvaj)))
	s.mux.Handle("POST /administracija/potrosnja/snimke/{ime}/obrisi", s.samoAdmin(ogradaPotrosnje(h.obrisi)))
}
