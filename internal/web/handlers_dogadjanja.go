package web

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
	"gocop/internal/xlsxw"
)

// Događanja: isti zid kao na naslovnoj, ali s razdobljem, modulom, osobom
// i područjem, i s izvozom — kronologija obrane koja se prilaže izvješću.

type DogadjanjaHandler struct {
	zid           func() *service.ZidService
	users         *service.UserService
	tmpl          *template.Template
	opcije        func(ctx context.Context) models.Opcije // nil = sve isključeno
	graniceIzvoza service.GraniceIzvoza                   // nula = zadane granice servisa
}

// SetOpcije daje rukovatelju uvid u opće prekidače
func (h *DogadjanjaHandler) SetOpcije(f func(ctx context.Context) models.Opcije) { h.opcije = f }

// HandleObrisi briše zapis s oglasne ploče, uz uključen prekidač
func (h *DogadjanjaHandler) HandleObrisi(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	natrag := "/dogadjanja"
	if h.opcije == nil || !h.opcije(r.Context()).BrisanjeSOglasnePloce {
		redirectWith(w, r, natrag, "error", "Brisanje iz Događanja je isključeno (Administracija › Opcije).")
		return
	}
	z := h.zid()
	if z == nil {
		http.Error(w, "Događanja trenutačno nisu dostupna.", http.StatusServiceUnavailable)
		return
	}
	if err := z.ObrisiDogadjaj(r.Context(), perms, r.FormValue("verzija")); err != nil {
		redirectWith(w, r, natrag, "error", err.Error())
		return
	}
	redirectWith(w, r, natrag, "success", "Redak je obrisan iz Događanja na ovom računalu.")
}

func NewDogadjanjaHandler(zid func() *service.ZidService, users *service.UserService, tmpl *template.Template) *DogadjanjaHandler {
	return &DogadjanjaHandler{zid: zid, users: users, tmpl: tmpl}
}

// DogadjanjaPageData je stranica događanja
type DogadjanjaPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions

	Dogadjaji    []service.Dogadjaj
	Sektori      []models.Sector
	Podrucja     []models.Area
	Filtar       service.FiltarZida
	Od, Do       string
	Dalje        string // oznaka za listanje unatrag
	PregledanoDo string // datum i sat do kojeg je stranica tražila unatrag

	CipoviModula []CipPopisa
	Razdoblje    string // „19. – 26. 10. 2026.”
	IzvozURL     string // Excel po istim filtrima
	StarijeURL   string // prazno kad starijih nema

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner

	SmijeBrisati bool // uprava organizacije uz uključen prekidač
}

// PoDanima grupira događaje po danu, najnoviji dan prvi
func (d DogadjanjaPageData) PoDanima() []DanDogadjaja {
	return grupirajPoDanima(d.Dogadjaji)
}

// DanDogadjaja je jedan dan na zidu
type DanDogadjaja struct {
	Dan       time.Time
	Dogadjaji []service.Dogadjaj
}

func grupirajPoDanima(sve []service.Dogadjaj) []DanDogadjaja {
	var out []DanDogadjaja
	for _, d := range sve {
		dan := d.Kad.In(models.Zagreb)
		dan = time.Date(dan.Year(), dan.Month(), dan.Day(), 0, 0, 0, 0, models.Zagreb)
		if n := len(out); n > 0 && out[n-1].Dan.Equal(dan) {
			out[n-1].Dogadjaji = append(out[n-1].Dogadjaji, d)
			continue
		}
		out = append(out, DanDogadjaja{Dan: dan, Dogadjaji: []service.Dogadjaj{d}})
	}
	return out
}

func (h *DogadjanjaHandler) filtar(r *http.Request, perms *models.UserPermissions) (service.FiltarZida, string, string) {
	q := r.URL.Query()
	f := service.FiltarZida{Modul: q.Get("modul"), Sektor: q.Get("sektor"), Osoba: strings.TrimSpace(q.Get("osoba")), Prije: q.Get("prije"), Limit: 100}
	vis, _ := r.Context().Value(contextKeyModules).(models.Visibility)
	f.Skriveni = service.SkriveniModuliZida(vis.Sees)
	f.AreaID, _ = strconv.Atoi(q.Get("podrucje"))
	od, do := q.Get("od"), q.Get("do")
	if t, err := time.ParseInLocation("2006-01-02", od, models.Zagreb); err == nil {
		f.Od = t
	}
	if t, err := time.ParseInLocation("2006-01-02", do, models.Zagreb); err == nil {
		f.Do = t.AddDate(0, 0, 1)
	}
	return f, od, do
}

// ShowDogadjanja prikazuje zid s filtrima
func (h *DogadjanjaHandler) ShowDogadjanja(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	svc := h.zid()
	if svc == nil {
		http.Error(w, "događanja nisu dostupna", http.StatusServiceUnavailable)
		return
	}
	f, od, do := h.filtar(r, perms)
	st, err := svc.Stranica(ctx, perms, f)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	vis, _ := ctx.Value(contextKeyModules).(models.Visibility)
	data := DogadjanjaPageData{CurrentUser: u, Permissions: perms, Dogadjaji: ocistiPovezniceDogadjaja(st.Dogadjaji, vis), Filtar: f, Od: od, Do: do,
		Dalje: st.Dalje, PregledanoDo: formatPregledanoDo(st.PregledanoDo),
		ActiveNav: "journals", ViewAsBanner: viewBanner(r)}
	data.Sektori, _ = h.users.ListSectors()
	data.Podrucja, _ = h.users.ListAreas(f.Sektor)
	izgledDogadjanja(&data, r.URL.Query())
	data.SmijeBrisati = h.opcije != nil && perms != nil && perms.IsGlobalAdmin && h.opcije(r.Context()).BrisanjeSOglasnePloce
	if err := h.tmpl.ExecuteTemplate(w, "dogadjanja.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func formatPregledanoDo(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(models.Zagreb).Format("2. 1. 2006. 15:04")
}

// ocistiPovezniceDogadjaja skida poveznice s događanja koje vode u modul koji
// osoba ne vidi (npr. izvođaču na /sections/...), pa naslov ostaje kao tekst.
func ocistiPovezniceDogadjaja(dogadjaji []service.Dogadjaj, vis models.Visibility) []service.Dogadjaj {
	out := slices.Clone(dogadjaji)
	for i := range out {
		if out[i].Link != "" && !vidiPutanju(out[i].Link, vis) {
			out[i].Link = ""
		}
	}
	return out
}

// IzvoziDogadjanja piše kronologiju po istim filtrima kao .xlsx
func (h *DogadjanjaHandler) IzvoziDogadjanja(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	svc := h.zid()
	if svc == nil {
		http.Error(w, "događanja nisu dostupna", http.StatusServiceUnavailable)
		return
	}
	f, od, do := h.filtar(r, perms)
	f.Prije = ""
	const stupaca = 8
	k, l, redPodnaslova, podnaslov := h.pripremiListDogadjanja(f, od, do, stupaca)
	var redci []service.Dogadjaj
	ishod, err := svc.Izvezi(ctx, perms, f, h.graniceIzvoza, func(d service.Dogadjaj) error {
		redci = append(redci, d)
		return nil
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	service.PoVremenu(redci)
	for _, d := range redci {
		dodajRedakDogadjanja(l, d)
	}
	if ishod.Skraceno {
		azurirajPodnaslovIzvoza(l, redPodnaslova, stupaca, podnaslovSkraceno(podnaslov, ishod.OdDatuma))
	}
	napomenaLista(l, "Iz programa goCOP: svaka promjena zapisa, s vremenom i osobom koja ju je napravila; očitanja samo iznad praga obrane. Stupac Obrisano: kad je zapis poslije obrisan i tko ga je obrisao.", stupaca, 24)
	posaljiXLSX(w, "dogadjanja_"+time.Now().In(models.Zagreb).Format("2006-01-02")+".xlsx", k)
}

func (h *DogadjanjaHandler) pripremiListDogadjanja(f service.FiltarZida, od, do string, stupaca int) (*xlsxw.Knjiga, *xlsxw.List, int, string) {
	z := h.zaglavljeDogadjanja(f.Sektor)
	podnaslov := podnaslovDogadjanja(f, od, do)
	k := &xlsxw.Knjiga{LogoPNG: z.LogoPNG}
	B := xlsxw.T
	l := k.NoviList("Događanja")
	l.Vodoravno = true
	l.Sirine = []float64{16, 13, 28, 54, 20, 7, 6, 25}
	sljedeci := zaglavljeLista(l, z, "KRONOLOGIJA DOGAĐANJA", podnaslov, stupaca)
	rr := l.Redak()
	l.Dodaj(B("Vrijeme", xlsxw.Zaglavlje), B("Modul", xlsxw.Zaglavlje), B("Događaj", xlsxw.Zaglavlje), B("Što", xlsxw.Zaglavlje), B("Tko", xlsxw.Zaglavlje), B("Sektor", xlsxw.Zaglavlje), B("BP", xlsxw.Zaglavlje), B("Obrisano", xlsxw.Zaglavlje))
	l.Visina(rr, 22)
	l.PonoviRetke(rr, rr)
	return k, l, sljedeci - 2, podnaslov
}

func (h *DogadjanjaHandler) zaglavljeDogadjanja(sektor string) ZaglavljeIzvoza {
	terms := models.Terms()
	z := ZaglavljeIzvoza{Organizacija: terms.OrgName, Sektor: sektor, Datum: time.Now().In(models.Zagreb)}
	if terms.HasLogo() && terms.LogoMime == "image/png" {
		z.LogoPNG = terms.Logo
	}
	if sektori, err := h.users.ListSectors(); err == nil {
		for _, s := range sektori {
			if s.ID == sektor {
				z.Odjel, z.Centar = s.VgoName, s.CenterCop
			}
		}
	}
	return z
}

func podnaslovDogadjanja(f service.FiltarZida, od, do string) string {
	var opis []string
	if od != "" {
		opis = append(opis, "od "+od)
	}
	if do != "" {
		opis = append(opis, "do "+do)
	}
	if f.Modul != "" {
		opis = append(opis, service.ModulNaziv(f.Modul))
	}
	if f.Osoba != "" {
		opis = append(opis, f.Osoba)
	}
	if len(opis) == 0 {
		return "sva događanja, najnovije prvo"
	}
	return strings.Join(opis, " · ")
}

func podnaslovSkraceno(podnaslov string, odDatuma time.Time) string {
	dodatak := "kronologija je skraćena"
	if !odDatuma.IsZero() {
		dodatak = "kronologija je skraćena, podaci od " + odDatuma.In(models.Zagreb).Format("2. 1. 2006.")
	}
	if podnaslov == "" {
		return dodatak
	}
	return podnaslov + " · " + dodatak
}

func azurirajPodnaslovIzvoza(l *xlsxw.List, red, stupaca int, podnaslov string) {
	if red < 0 || red >= len(l.Redci) || len(l.Redci[red]) == 0 {
		return
	}
	l.Redci[red][0] = xlsxw.T(podnaslov, xlsxw.Tekst)
	var sirina float64
	for i := 0; i < stupaca && i < len(l.Sirine); i++ {
		sirina += l.Sirine[i]
	}
	if sirina > 0 {
		l.Visina(red, visinaTeksta(podnaslov, int(sirina*1.1), 15, 0))
	}
}

func dodajRedakDogadjanja(l *xlsxw.List, d service.Dogadjaj) {
	B := xlsxw.T
	bp := ""
	if d.AreaID > 0 {
		bp = strconv.Itoa(d.AreaID)
	}
	obrisano := stupacObrisano(d)
	r := l.Redak()
	l.Dodaj(B(d.Kad.In(models.Zagreb).Format("02.01.2006. 15:04"), xlsxw.TablicaSredina), B(d.ModulNaziv(), xlsxw.Tablica), B(d.Naslov, xlsxw.Tablica),
		B(d.Tekst, xlsxw.TablicaTekst), B(d.Tko, xlsxw.Tablica), B(d.Sektor, xlsxw.TablicaSredina), B(bp, xlsxw.TablicaSredina), B(obrisano, xlsxw.TablicaTekst))
	l.Visina(r, visinaTeksta(d.Tekst, 54, 18, visinaTeksta(obrisano, 25, 18, 0)))
}

// stupacObrisano je stupac Obrisano u izvozu: kad i tko je zapis retka
// obrisao; prazno dok zapis vrijedi
func stupacObrisano(d service.Dogadjaj) string {
	if d.Ponisteno == nil {
		return ""
	}
	return d.Ponisteno.Izvoz()
}
