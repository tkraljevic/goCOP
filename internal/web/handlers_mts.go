package web

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Materijalno-tehnička sredstva na ekranu: pregled sektora, kartica
// skladišta s prometom, obrazac zahvata, knjiga prometa, godišnji popis i
// pogled „gdje ima“ kroz sve sektore. Sve pod /sredstva.

type MtsHandler struct {
	svc        func() *service.MtsService
	users      *service.UserService
	sections   *service.SectionService
	journals   *service.JournalService
	structures *service.StructureService
	org        *service.OrgService
	tmpl       func(string) *template.Template
}

// SetStructures daje rukovatelju registar objekata, za mjesta na terenu
func (h *MtsHandler) SetStructures(s *service.StructureService) { h.structures = s }

func NewMtsHandler(svc func() *service.MtsService, users *service.UserService, sections *service.SectionService,
	journals *service.JournalService, tmpl func(string) *template.Template) *MtsHandler {
	return &MtsHandler{svc: svc, users: users, sections: sections, journals: journals, tmpl: tmpl}
}

// MtsPageData je ono što stranice sredstava trebaju
type MtsPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions

	Sektor   string
	Sektori  []models.Sector
	Podrucja []models.Area

	Skladista         []models.Skladiste
	Skladiste         *models.Skladiste
	Stanje            []models.StanjeVrste
	Grupe             []struct{ ID, Rimski, Naziv string }
	Vrste             []models.VrstaSredstva
	IskljuceneZaOtpis []models.VrstaSredstva
	Vrsta             *models.VrstaSredstva

	// ZaInventuru su skladišta u kojima osoba smije otvoriti inventuru
	ZaInventuru []models.Skladiste
	// PisatiU su ID-ovi tih skladišta, za brisanje praznog nacrta na popisu
	PisatiU map[string]bool
	// GodinePopisa su godine u kojima sektor ima inventuru, za čipove godine
	GodinePopisa []int

	Promet       []models.Promet
	Zahvat       service.Zahvat
	VrstePrometa []struct{ ID, Naziv, Opis string }
	Dionice      []models.Section
	Obrane       []models.Journal
	NaTerenu     []models.Stanje
	MjestaTerena []MjestoNaTerenu // NaTerenu po mjestu, s povratom i utroškom

	Popis  *models.Popis
	Popisi []models.Popis
	Godina int

	Objekti []models.Structure // objekti i nasipi sektora, za mjesto na terenu
	// obrazac skladišta: izbor objekta i firme iz registra
	ObjektiSkladista, FirmeSkladista []IzborRegistra
	MjestaNa                         []models.Stanje // mjesta na terenu na kojima nešto stoji
	// rečenice obrasca zahvata: stanje vrste u skladištu, što stoji na mjestu
	// (ključ mjesta) i dan zadnje zaključene inventure skladišta
	StanjeUSkladistu    map[string]string
	StojiNaMjestu       map[string]string
	ZakljucenaInventura time.Time

	Potrebe        map[string]models.Potreba // po vrsti, za obrazac skladišta
	PotrebeSektora []models.Potreba
	GodinePotreba  []int

	GdjeIma []service.MjestoZalihe
	// Gdje ima: redak zbroja, prijenos iz skladišta i teren (sredstva_gdje_ima.go)
	ZbrojGdjeIma ZbrojGdjeIma
	PrijenosIz   map[string]bool
	TerenVrste   []models.Stanje

	Potvrda         string // veza zahvata koji je upravo upisan, za ispis potvrde
	SmijePisati     bool
	SmijeUrediti    bool
	SmijeOtkljucati bool // zaključenu inventuru vraća u nacrt
	IsEdit          bool
	Danas           string
	Od, Do          string
	// knjiga prometa: redci istog zahvata zajedno, filtar zahvata i listanje
	Knjiga           []RedakKnjige
	ZahvatKnjige     string
	UkupnoZahvata    int
	ZahvataNaZaslonu int
	VrstaUSkladistu  map[string]int // pregled: koliko vrsta ima skladište
	PotrebeUKartici  []RedakPotrebe
	VrstaID          string

	// roba na putu (sredstva_na_putu.go): na skladištu što stiže i što je
	// poslano; obrazac zaprimanja jedne pošiljke
	Stize, Poslano []PosiljkaNaPutu
	Viskovi        []PosiljkaNaPutu // zaprimljeno više nego što je poslano
	Posiljka       *PosiljkaNaPutu
	// pregled na dan i zaseban popis robe na putu ispod tablice
	NaDan         *time.Time
	NaPutuTablica []RedakNaPutuTablice
	NaPutuGreska  string

	Kartica string // kartica modula na kojoj se stoji (sredstva_traka.go)
	// SviSektori: pregled zbraja skladišta svih sektora (?sektor=svi); Sektor je tada prazan
	SviSektori bool

	// Obrazac vraćen zbog greške pokazuje upisano, a ne spremljeno
	// (sredstva_obrazac_brojeva.go)
	VratiUpisano bool
	Upisano      map[string]string
	Neispravno   map[string]bool
	// OznakaObrasca je jednokratna oznaka obrasca zahvata (oznaka_obrasca.go)
	OznakaObrasca OznakaObrasca
	// OznakeRedaka (ključ "vrsta:oblik") uz redak nacrta inventure kažu što
	// još treba prebrojati (sredstva_inventura_oblici.go)
	OznakeRedaka map[string]string

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

// Oblici su svi oblici koji se u stanju pojavljuju, za zaglavlje tablice
func (d MtsPageData) Oblici() []string {
	vidjeno := map[string]bool{}
	var out []string
	for _, sv := range d.Stanje {
		for _, o := range sv.Vrsta.SviOblici() {
			if o != models.OblikOsnovni && !vidjeno[o] {
				vidjeno[o] = true
				out = append(out, o)
			}
		}
	}
	sort.Strings(out)
	return out
}

// PoGrupama slaže stanje po skupinama redom popisa
func (d MtsPageData) PoGrupama() []GrupaStanja {
	var out []GrupaStanja
	for _, g := range models.GrupeSredstava {
		gs := GrupaStanja{ID: g.ID, Rimski: g.Rimski, Naziv: g.Naziv}
		for _, sv := range d.Stanje {
			if sv.Vrsta.Grupa == g.ID {
				gs.Redci = append(gs.Redci, sv)
			}
		}
		if len(gs.Redci) > 0 {
			out = append(out, gs)
		}
	}
	return out
}

// GrupaStanja je skupina sa svojim redcima stanja
type GrupaStanja struct {
	ID, Rimski, Naziv string
	Redci             []models.StanjeVrste
}

// BrojIma je koliko vrsta skupine ima, za „10 od 14” uz naslov skupine
func (g GrupaStanja) BrojIma() int {
	n := 0
	for _, sv := range g.Redci {
		if sv.Ima() {
			n++
		}
	}
	return n
}

// SkupinaSkladista su skladišta jednog branjenog područja na pregledu
type SkupinaSkladista struct {
	Naslov    string
	Skladista []models.Skladiste
}

// SkladistaPoPodrucjima slaže skladišta po branjenim područjima, redom kojim
// ih daje baza (po području); skladište bez područja ide pod sektor
func (d MtsPageData) SkladistaPoPodrucjima() []SkupinaSkladista {
	var out []SkupinaSkladista
	for _, sk := range d.Skladista {
		naslov := "Sektor " + sk.Sektor
		if sk.AreaID > 0 {
			naslov = fmt.Sprintf("BP %d · %s", sk.AreaID, sk.AreaName)
		}
		if len(out) == 0 || out[len(out)-1].Naslov != naslov {
			out = append(out, SkupinaSkladista{Naslov: naslov})
		}
		out[len(out)-1].Skladista = append(out[len(out)-1].Skladista, sk)
	}
	return out
}

// StavkePoGrupama slaže stavke popisa po skupinama, redom popisa
func (d MtsPageData) StavkePoGrupama() []GrupaStavki {
	if d.Popis == nil {
		return nil
	}
	var out []GrupaStavki
	for _, g := range models.GrupeSredstava {
		gs := GrupaStavki{ID: g.ID, Rimski: g.Rimski, Naziv: g.Naziv}
		for _, st := range d.Popis.Stavke {
			if st.Grupa == g.ID {
				gs.Stavke = append(gs.Stavke, st)
			}
		}
		if len(gs.Stavke) > 0 {
			out = append(out, gs)
		}
	}
	return out
}

// GrupaStavki je skupina sa svojim stavkama popisa
type GrupaStavki struct {
	ID, Rimski, Naziv string
	Stavke            []models.PopisnaStavka
}

func (h *MtsHandler) pageData(r *http.Request) MtsPageData {
	ctx := r.Context()
	u, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	d := MtsPageData{
		CurrentUser: u, Permissions: perms,
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
		ActiveNav: "sredstva", ViewAsBanner: viewBanner(r),
		Grupe: models.GrupeSredstava, VrstePrometa: models.VrstePrometa,
		Danas:   time.Now().In(models.Zagreb).Format("2006-01-02"),
		Potvrda: r.URL.Query().Get("potvrda"),
	}
	d.Sektori, _ = h.users.ListSectors()
	d.Sektor = strings.TrimSpace(r.URL.Query().Get("sektor"))
	if d.Sektor == sviSektori {
		d.Sektor, d.SviSektori = "", true
	}
	if d.Sektor == "" && !d.SviSektori {
		d.Sektor = sektorKorisnika(perms, d.Sektori)
	}
	return d
}

// sektorKorisnika bira sektor koji se pokazuje kad ga zahtjev ne kaže: onaj
// u kojem osoba radi, a administratoru prvi po redu
func sektorKorisnika(perms *models.UserPermissions, sektori []models.Sector) string {
	if perms == nil {
		return ""
	}
	var moji []string
	for s := range perms.AdminSectors {
		moji = append(moji, s)
	}
	moji = append(moji, perms.SektoriRada()...)
	sort.Strings(moji)
	if len(moji) > 0 {
		return moji[0]
	}
	for _, s := range sektori {
		if s.ID != "DIREKCIJA" {
			return s.ID
		}
	}
	return ""
}

func (h *MtsHandler) render(w http.ResponseWriter, name string, data MtsPageData) {
	if err := h.tmpl(name).ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ShowPregled prikazuje stanje sektora po vrstama i njegova skladišta
func (h *MtsHandler) ShowPregled(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	svc := h.svc()
	if svc == nil {
		http.Error(w, "sredstva nisu dostupna", http.StatusServiceUnavailable)
		return
	}
	if t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(r.URL.Query().Get("dan")), models.Zagreb); err == nil {
		data.NaDan = &t
	}
	var err error
	if data.Skladista, err = svc.Skladista(r.Context(), data.Sektor, 0, false); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if data.Stanje, err = svc.StanjeSektora(r.Context(), data.Sektor, data.NaDan); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.ucitajNaPutuPregleda(r, svc, &data)
	data.VrstaUSkladistu, _ = svc.BrojVrstaPoSkladistu(r.Context(), data.Sektor) // bez broja kartica skladišta ostaje bez njega
	if !data.SviSektori {                                                        // novo skladište se upisuje u jedan sektor
		data.Podrucja, _ = h.users.ListAreas(data.Sektor) // bez područja gumb vidi samo uprava sektora
		data.SmijeUrediti = svc.SmijeDodatiSkladiste(data.Permissions, data.Sektor, data.Podrucja)
	}
	data.Kartica = "pregled"
	h.render(w, "sredstva.html", data)
}

// RedakNaPutuTablice je jedan redak zasebnog popisa robe na putu ispod tablice
type RedakNaPutuTablice struct {
	Vrsta     string
	Kolicina  float64
	Jedinica  string
	Odakle    string
	Kamo      string
	DanSlanja time.Time
}

// ucitajNaPutuPregleda čita robu na putu za pregled (na zadani dan ili sada).
// Kad se pošiljke ne daju pročitati, upisuje kratku poruku kako bi tablica ostala.
func (h *MtsHandler) ucitajNaPutuPregleda(r *http.Request, svc *service.MtsService, data *MtsPageData) {
	var (
		posiljke []models.Posiljka
		err      error
	)
	if data.NaDan != nil {
		posiljke, err = svc.NaPutuNaDan(r.Context(), data.Sektor, *data.NaDan)
	} else {
		posiljke, err = svc.NaPutu(r.Context(), repository.FiltarPosiljki{Sektor: data.Sektor})
	}
	if err != nil {
		log.Printf("sredstva pregled: roba na putu (%s) nije pročitana: %v", data.Sektor, err)
		data.NaPutuGreska = "Roba na putu sada se ne da pročitati."
		return
	}
	data.NaPutuTablica = redciNaPutuTablice(posiljke, data.Sektor)
}

func redciNaPutuTablice(posiljke []models.Posiljka, sektor string) []RedakNaPutuTablice {
	out := make([]RedakNaPutuTablice, 0, len(posiljke))
	for _, p := range posiljke {
		out = append(out, RedakNaPutuTablice{
			Vrsta:     vrstaPosiljke(p.Slanje),
			Kolicina:  p.NaPutu(),
			Jedinica:  p.Slanje.Jedinica,
			Odakle:    mjestoPosiljke(p.Slanje.MjestoNaziv(), p.Slanje.Sektor, sektor),
			Kamo:      mjestoPosiljke(p.Slanje.PremaNaziv(), p.PremaSektor, sektor),
			DanSlanja: p.Slanje.Datum,
		})
	}
	return out
}

// ---- skladišta

func (h *MtsHandler) ucitajSkladiste(w http.ResponseWriter, r *http.Request, data *MtsPageData) (*models.Skladiste, bool) {
	sk, err := h.svc().Skladiste(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return nil, false
	}
	if sk == nil {
		http.NotFound(w, r)
		return nil, false
	}
	data.Skladiste, data.Sektor = sk, sk.Sektor
	data.SmijePisati = h.svc().SmijePisati(data.Permissions, sk)
	data.SmijeUrediti = h.svc().SmijeUrediti(data.Permissions, sk.Sektor, sk.AreaID)
	return sk, true
}

// ShowSkladiste prikazuje karticu skladišta: stanje i zadnji promet
func (h *MtsHandler) ShowSkladiste(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	sk, ok := h.ucitajSkladiste(w, r, &data)
	if !ok {
		return
	}
	var err error
	if data.Stanje, err = h.svc().StanjeSkladista(r.Context(), sk.ID, nil); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.zadnjiPrometSkladista(r, &data, sk.ID)
	h.potrebeSkladista(r, &data, sk.ID)
	data.Popisi, _ = h.svc().Popisi(r.Context(), "", sk.ID, 0)
	if err := h.naPutuSkladista(r, &data, sk.ID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, "skladiste.html", data)
}

// ShowSkladisteForm prikazuje obrazac za novo skladište ili izmjenu
func (h *MtsHandler) ShowSkladisteForm(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if r.PathValue("id") == "" {
		h.obrazacNovogSkladista(w, r, data)
		return
	}
	if _, ok := h.ucitajSkladiste(w, r, &data); !ok {
		return
	}
	if !data.SmijeUrediti {
		http.Error(w, "Skladišta uređuje uprava branjenog područja ili sektora", http.StatusForbidden)
		return
	}
	data.IsEdit = true
	data.Podrucja, _ = h.users.ListAreas(data.Sektor) // bez popisa područja ostaje upisano područje skladišta
	h.renderObrazacSkladista(w, r, data)
}

// obrazacNovogSkladista nudi samo područja u koja osoba smije upisati
// skladište; tko ne smije ni u jedno, obrazac ne dobiva
func (h *MtsHandler) obrazacNovogSkladista(w http.ResponseWriter, r *http.Request, data MtsPageData) {
	data.Skladiste = &models.Skladiste{Sektor: data.Sektor, Aktivno: true}
	if a, err := strconv.Atoi(r.URL.Query().Get("area")); err == nil {
		data.Skladiste.AreaID = a
	}
	sva, _ := h.users.ListAreas(data.Sektor) // bez popisa područja obrazac nudi samo ono što smije uprava sektora
	data.Podrucja = h.svc().PodrucjaZaSkladista(data.Permissions, data.Sektor, sva)
	data.SmijeUrediti = len(data.Podrucja) > 0 || h.svc().SmijeUrediti(data.Permissions, data.Sektor, 0)
	if !data.SmijeUrediti {
		http.Error(w, "Skladišta upisuje uprava branjenog područja ili sektora.", http.StatusForbidden)
		return
	}
	h.renderObrazacSkladista(w, r, data)
}

// HandleSaveSkladiste upisuje skladište
func (h *MtsHandler) HandleSaveSkladiste(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/sredstva", "error", "Neispravan zahtjev")
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	sk := &models.Skladiste{ID: r.PathValue("id"), Sektor: f("sektor"), Naziv: f("naziv"), KratkoIme: f("kratko_ime"), Adresa: f("adresa"),
		StructureID: f("structure_id"), ContractorID: f("contractor_id"), Centralno: r.FormValue("centralno") == "1",
		Aktivno: r.FormValue("aktivno") != "0", Napomena: f("napomena")}
	sk.AreaID, _ = strconv.Atoi(f("area_id"))
	if sk.ID != "" {
		cur, err := h.svc().Skladiste(r.Context(), sk.ID)
		if err != nil || cur == nil {
			http.NotFound(w, r)
			return
		}
		sk.CreatedAt = cur.CreatedAt
	}
	if err := h.svc().SpremiSkladiste(r.Context(), data.Permissions, sk); err != nil {
		h.ponoviObrazacSkladista(w, r, data, sk, err.Error())
		return
	}
	redirectWith(w, r, "/sredstva/skladista/"+sk.ID, "success", "Skladište je upisano.")
}

// ponoviObrazacSkladista vraća obrazac s upisanim i porukom; tko skladište
// ne smije ni upisati ni urediti, vraća se na prazan obrazac s porukom
func (h *MtsHandler) ponoviObrazacSkladista(w http.ResponseWriter, r *http.Request, data MtsPageData, sk *models.Skladiste, poruka string) {
	natrag := "/sredstva/skladista/novo?sektor=" + sk.Sektor
	sva, _ := h.users.ListAreas(sk.Sektor) // bez popisa područja obrazac nudi samo ono što smije uprava sektora
	data.Podrucja = h.svc().PodrucjaZaSkladista(data.Permissions, sk.Sektor, sva)
	smije := len(data.Podrucja) > 0
	if sk.ID != "" {
		natrag = "/sredstva/skladista/" + sk.ID + "/uredi"
		data.IsEdit, data.Podrucja = true, sva
		cur, _ := h.svc().Skladiste(r.Context(), sk.ID) // postoji: provjereno prije spremanja
		smije = cur != nil && h.svc().SmijeUrediti(data.Permissions, cur.Sektor, cur.AreaID)
	}
	if !smije {
		redirectWith(w, r, natrag, "error", poruka)
		return
	}
	data.Skladiste, data.Sektor, data.SmijeUrediti, data.ErrorMessage = sk, sk.Sektor, true, poruka
	h.renderObrazacSkladista(w, r, data)
}

// ---- promet

// ShowPrometForm prikazuje obrazac zahvata u skladištu
func (h *MtsHandler) ShowPrometForm(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	sk, ok := h.ucitajSkladiste(w, r, &data)
	if !ok {
		return
	}
	if !data.SmijePisati {
		http.Error(w, "Promet sredstava upisuje uprava branjenog područja ili sektora", http.StatusForbidden)
		return
	}
	h.popuniObrazacPrometa(r, &data, sk)
	data.OznakaObrasca = novaOznakaObrasca(r)
	data.Zahvat = zahvatIzAdrese(r.URL.Query(), sk.ID)
	h.render(w, "promet_form.html", data)
}

// popuniObrazacPrometa skuplja što obrazac nudi: vrste, druga skladišta,
// dionice sektora i obrane
func (h *MtsHandler) popuniObrazacPrometa(r *http.Request, data *MtsPageData, sk *models.Skladiste) {
	data.Vrste, _ = h.svc().Vrste(r.Context())
	data.Skladista, _ = h.svc().Skladista(r.Context(), "", 0, false)
	if h.sections != nil {
		data.Dionice, _ = h.sections.ListSections(sk.Sektor, 0, "")
	}
	data.Obrane = h.obraneObrasca(r.Context(), sk.Sektor)
	data.Podrucja, _ = h.users.ListAreas(sk.Sektor)
	if h.structures != nil {
		data.Objekti, _ = h.structures.ListMaticne(r.Context(), sk.Sektor, 0, "", "") // bez registra izbornik ostaje prazan
	}
	data.MjestaNa = h.svc().MjestaNaTerenu(r.Context(), "", sk.Sektor)
	h.receniceObrasca(r, data, sk)
}

// obraneObrasca su obrane koje obrazac zahvata nudi: one koje traju i
// završene uz koje na terenu još stoji roba
func (h *MtsHandler) obraneObrasca(ctx context.Context, sektor string) []models.Journal {
	if h.journals == nil {
		return nil
	}
	sve, err := h.journals.ListCOPJournals(ctx, sektor)
	if err != nil {
		return nil
	}
	sRobom := h.svc().ObraneSRobom(ctx, sektor)
	return slices.DeleteFunc(sve, func(j models.Journal) bool {
		return (j.EndedAt != nil || j.Reconstruction) && !sRobom[j.ID]
	})
}

// HandleSavePromet provodi zahvat
func (h *MtsHandler) HandleSavePromet(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/sredstva", "error", "Neispravan zahtjev")
		return
	}
	id := r.PathValue("id")
	u := noviUpisaniBrojevi(r)
	z := zahvatIzObrasca(r, id)
	if krivo := h.kolicineZahvata(r, u, &z); krivo != "" {
		h.ponoviObrazacZahvata(w, r, data, z, u, krivo)
		return
	}
	z.Oznaka = oznakaIzObrasca(r)
	redci, vec, err := h.svc().ProvediJednom(r.Context(), data.CurrentUser, data.Permissions, z)
	if err != nil {
		if errors.Is(err, service.ErrObrazacVecUpisan) {
			data.OznakaObrasca = novaOznakaObrasca(r)
		}
		h.ponoviObrazacZahvata(w, r, data, z, u, err.Error())
		return
	}
	poruka := models.PrometNaziv(z.Vrsta) + ": " + kolicinaHR(z.Kolicina)
	if len(redci) > 0 && redci[0].Jedinica != "" {
		poruka += " " + redci[0].Jedinica
	}
	poruka += upisanoIliVec(vec)
	upozorenje := upozorenjeInventure(z.Datum, h.zakljucenaInventura(r, id))
	veza := ""
	if len(redci) > 0 {
		veza = redci[0].VezaID
	}
	if r.FormValue("jos") == "1" {
		redirectWith(w, r, "/sredstva/skladista/"+id+"/promet/novo?vrsta="+z.Vrsta+"&potvrda="+veza, "success", poruka+"; sljedeći zahvat."+upozorenje)
		return
	}
	redirectWith(w, r, "/sredstva/skladista/"+id+"?potvrda="+veza, "success", poruka+"."+upozorenje)
}

// zahvatIzObrasca čita polja zahvata iz obrasca; polja prijenosa te mjesta i
// obrane čitaju se samo za vrste zahvata kojima trebaju.
func zahvatIzObrasca(r *http.Request, skladisteID string) service.Zahvat {
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	z := service.Zahvat{
		Vrsta: f("vrsta"), SkladisteID: skladisteID, VrstaID: f("sredstvo"), Oblik: f("oblik"), UOblik: f("u_oblik"),
		Nalozio: f("nalozio"), Preuzeo: f("preuzeo"), Dokument: f("dokument"), Napomena: f("napomena"),
	}
	if z.Vrsta == models.PrometPrijenos {
		z.NaSkladisteID = f("na_skladiste")
	}
	if service.ZahvatImaTeren(z.Vrsta) {
		if areaID, err := strconv.Atoi(f("podrucje")); err == nil {
			z.AreaID = areaID
		}
		z.SectionCode, z.StructureID, z.Mjesto, z.JournalID = f("dionica"), f("objekt"), f("mjesto"), f("obrana")
	}
	if t, err := time.ParseInLocation("2006-01-02", f("datum"), models.Zagreb); err == nil {
		z.Datum = t
	}
	return z
}

// kolicineZahvata čita količinu i oštećeno (samo za pražnjenje), a vraća
// poruku kad se neko ne prima.
func (h *MtsHandler) kolicineZahvata(r *http.Request, u *upisaniBrojevi, z *service.Zahvat) string {
	jedinica := h.jedinicaVrste(r.Context(), z.VrstaID)
	naTerenu := jedinica
	if h.skidaSveSTerena(r.Context(), z, u.tekst("kolicina")) {
		naTerenu = ""
	}
	var poruke []string
	k, krivo := u.kolicina("kolicina", "Količina", naTerenu, "4200")
	if z.Kolicina = k; krivo != "" {
		poruke = append(poruke, krivo)
	}
	if z.Vrsta == models.PrometPraznjenje && u.tekst("osteceno") != "" {
		if z.Osteceno, krivo = u.kolicina("osteceno", "Od toga oštećeno", jedinica, "3 ili ostavi prazno"); krivo != "" {
			poruke = append(poruke, krivo)
		}
	}
	return strings.Join(poruke, " ")
}

// skidaSveSTerena javlja vraća li se ili troši točno ono što na terenu stoji.
// Ondje mogu stajati i decimale komada iz starijih upisa, a inventura ih ne
// ispravlja, pa ih se mora moći skinuti.
func (h *MtsHandler) skidaSveSTerena(ctx context.Context, z *service.Zahvat, upisano string) bool {
	if z.Vrsta != models.PrometPovrat && z.Vrsta != models.PrometUtrosak {
		return false
	}
	stoji, err := h.svc().NaTerenu(ctx, "", "")
	return err == nil && slices.ContainsFunc(stoji, func(s models.Stanje) bool {
		return s.VrstaID == z.VrstaID && kolicinaPlain(s.Kolicina) == upisano
	})
}

// jedinicaVrste je jedinica u kojoj se vrsta vodi; prazna kad vrste nema ili
// se katalog ne da pročitati, a tada zahvat odbije servis
func (h *MtsHandler) jedinicaVrste(ctx context.Context, vrstaID string) string {
	v, err := h.svc().Vrsta(ctx, vrstaID)
	if err != nil || v == nil {
		return ""
	}
	return v.Jedinica
}

// ponoviObrazacZahvata vraća obrazac zahvata s upisanim i porukom; tko u
// skladište ne smije pisati, vraća se na prazan obrazac s porukom
func (h *MtsHandler) ponoviObrazacZahvata(w http.ResponseWriter, r *http.Request, data MtsPageData, z service.Zahvat, u *upisaniBrojevi, poruka string) {
	sk, ok := h.ucitajSkladiste(w, r, &data)
	if !ok {
		return
	}
	if !data.SmijePisati {
		redirectWith(w, r, "/sredstva/skladista/"+sk.ID+"/promet/novo?vrsta="+z.Vrsta+"&sredstvo="+z.VrstaID, "error", poruka)
		return
	}
	h.popuniObrazacPrometa(r, &data, sk)
	if data.OznakaObrasca.Vrijednost == "" { // ništa nije upisano, pa vrijedi ista
		data.OznakaObrasca = zadrzanaOznakaObrasca(r)
	}
	data.Zahvat = z
	data.vratiUpisano(u, poruka)
	h.render(w, "promet_form.html", data)
}

// ShowPromet prikazuje knjigu prometa po filtru
func (h *MtsHandler) ShowPromet(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	q := r.URL.Query()
	fl := repository.FiltarPrometa{Sektor: data.Sektor, SkladisteID: q.Get("skladiste"), VrstaID: q.Get("vrsta"), Zahvat: zahvatKnjige(q.Get("zahvat"))}
	fl.Zahvata = zahvataNaZaslonu(q.Get("n"))
	data.VrstaID, data.ZahvatKnjige, data.ZahvataNaZaslonu = fl.VrstaID, fl.Zahvat, fl.Zahvata
	if t, err := time.ParseInLocation("2006-01-02", q.Get("od"), models.Zagreb); err == nil {
		fl.Od, data.Od = &t, q.Get("od")
	}
	if t, err := time.ParseInLocation("2006-01-02", q.Get("do"), models.Zagreb); err == nil {
		fl.Do, data.Do = &t, q.Get("do")
	}
	if fl.SkladisteID != "" {
		data.Skladiste, _ = h.svc().Skladiste(r.Context(), fl.SkladisteID)
	}
	promet, err := h.svc().Promet(r.Context(), fl)
	if err == nil {
		data.UkupnoZahvata, err = h.svc().BrojZahvata(r.Context(), fl)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data.Knjiga = spojiZahvate(promet)
	data.Skladista, _ = h.svc().Skladista(r.Context(), data.Sektor, 0, true)
	data.Vrste, _ = h.svc().Vrste(r.Context())
	data.Kartica = "promet"
	h.render(w, "promet.html", data)
}

// ShowGdjeIma prikazuje gdje jedne vrste ima, kroz sve sektore
func (h *MtsHandler) ShowGdjeIma(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	v, err := h.svc().Vrsta(r.Context(), r.PathValue("vrsta"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if v == nil {
		http.NotFound(w, r)
		return
	}
	data.Vrsta = v
	if data.GdjeIma, err = h.svc().GdjeIma(r.Context(), v.ID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.dopuniGdjeIma(r, &data)
	h.render(w, "gdje_ima.html", data)
}

// ShowNaTerenu prikazuje što je na terenu jedne obrane
func (h *MtsHandler) ShowNaTerenu(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	journalID := r.URL.Query().Get("obrana")
	var err error
	if data.NaTerenu, err = h.svc().NaTerenu(r.Context(), journalID, data.Sektor); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := h.naPutuTerena(r, &data, journalID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data.Vrste, _ = h.svc().Vrste(r.Context())
	data.MjestaTerena = mjestaNaTerenu(data.NaTerenu, data.Vrste, journalID, h.smijePisatiU(r, data.Permissions))
	if h.journals != nil {
		if sve, err := h.journals.ListCOPJournals(r.Context(), data.Sektor); err == nil {
			data.Obrane = sve
		}
	}
	if journalID != "" {
		data.Promet, _ = h.svc().Promet(r.Context(), repository.FiltarPrometa{JournalID: journalID, Limit: 500})
	}
	data.VrstaID = journalID
	data.Kartica = "teren"
	h.render(w, "na_terenu.html", data)
}

// ---- godišnji popis

// ShowPopisi prikazuje popise sektora po godinama
func (h *MtsHandler) ShowPopisi(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	data.Godina, _ = strconv.Atoi(r.URL.Query().Get("godina"))
	sve, err := h.svc().Popisi(r.Context(), data.Sektor, "", 0)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data.GodinePopisa, data.Popisi = popisiGodine(sve, data.Godina)
	data.Skladista, _ = h.svc().Skladista(r.Context(), data.Sektor, 0, false)
	for _, sk := range data.Skladista {
		if h.svc().SmijePisati(data.Permissions, &sk) {
			data.ZaInventuru = append(data.ZaInventuru, sk)
			if data.PisatiU == nil {
				data.PisatiU = map[string]bool{}
			}
			data.PisatiU[sk.ID] = true
		}
	}
	data.Kartica = "inventura"
	h.render(w, "popisi.html", data)
}

// popisiGodine vraća godine svih inventura (najnovija prva) i inventure
// zadane godine; godina 0 su sve
func popisiGodine(sve []models.Popis, godina int) ([]int, []models.Popis) {
	var godine []int
	var odabrani []models.Popis
	for _, p := range sve {
		if !slices.Contains(godine, p.Godina) {
			godine = append(godine, p.Godina)
		}
		if godina == 0 || p.Godina == godina {
			odabrani = append(odabrani, p)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(godine)))
	return godine, odabrani
}

// ShowPopisNovo otvara popis skladišta na dan: postojeći ili predložak
func (h *MtsHandler) ShowPopisNovo(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	sk, ok := h.ucitajSkladiste(w, r, &data)
	if !ok {
		return
	}
	if !data.SmijePisati {
		http.Error(w, "Inventuru vodi uprava branjenog područja ili sektora", http.StatusForbidden)
		return
	}
	dan := time.Now().In(models.Zagreb)
	if t, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("dan"), models.Zagreb); err == nil {
		dan = t
	}
	p, err := h.svc().PredlozakPopisa(r.Context(), sk.ID, dan)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if p.ID != "" {
		http.Redirect(w, r, adresaPostojecePopisa(p, r.URL.Query().Get("uredi") == "1"), http.StatusSeeOther)
		return
	}
	data.Popis = p
	h.render(w, "popis_form.html", data)
}

// adresaPostojecePopisa je stranica već spremljene inventure; uz uredi se nacrt
// otvara za upis, jer se ondje vraća ono što prije nije spremljeno. Zaključena
// ondje kaže da se više ne može mijenjati (ShowPopisUredi).
func adresaPostojecePopisa(p *models.Popis, uredi bool) string {
	if uredi {
		return "/sredstva/popisi/" + p.ID + "/uredi"
	}
	return "/sredstva/popisi/" + p.ID
}

func (h *MtsHandler) ucitajPopis(w http.ResponseWriter, r *http.Request, data *MtsPageData) (*models.Popis, bool) {
	p, err := h.svc().Popis(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return nil, false
	}
	if p == nil {
		http.NotFound(w, r)
		return nil, false
	}
	sk, err := h.svc().Skladiste(r.Context(), p.SkladisteID)
	if err != nil || sk == nil {
		http.NotFound(w, r)
		return nil, false
	}
	data.Popis, data.Skladiste, data.Sektor = p, sk, sk.Sektor
	data.SmijePisati = h.svc().SmijePisati(data.Permissions, sk)
	data.SmijeOtkljucati = h.svc().SmijeOtkljucati(data.Permissions)
	data.OznakeRedaka = oznakeRedaka(p.Stavke)
	return p, true
}

// ShowPopis prikazuje popis kao dokument
func (h *MtsHandler) ShowPopis(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if _, ok := h.ucitajPopis(w, r, &data); !ok {
		return
	}
	h.render(w, "popis.html", data)
}

// ShowPopisUredi prikazuje obrazac nezaključenog popisa. Zaključen se na istoj
// adresi pokaže kao dokument: ondje se ponudi i upisano koje nije spremljeno
// (javiSacuvano u app.js), da se može prepisati.
func (h *MtsHandler) ShowPopisUredi(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	p, ok := h.ucitajPopis(w, r, &data)
	if !ok {
		return
	}
	if p.Zakljucen() {
		data.ErrorMessage = "Ova inventura je zaključena, pa se više ne može mijenjati."
		w.WriteHeader(http.StatusForbidden)
		h.render(w, "popis.html", data)
		return
	}
	if !data.SmijePisati {
		http.Error(w, "Inventuru vodi uprava branjenog područja ili sektora", http.StatusForbidden)
		return
	}
	data.IsEdit = true
	h.render(w, "popis_form.html", data)
}

// HandleSavePopis upisuje popis iz obrasca; polja su u:<vrsta>:<oblik>,
// p:<vrsta>:<oblik> i n:<vrsta>:<oblik>
func (h *MtsHandler) HandleSavePopis(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/sredstva/popisi", "error", "Neispravan zahtjev")
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	u := noviUpisaniBrojevi(r)
	p := &models.Popis{ID: r.PathValue("id"), SkladisteID: f("skladiste"), Napomena: u.tekst("napomena")}
	if t, err := time.ParseInLocation("2006-01-02", f("dan"), models.Zagreb); err == nil {
		p.Dan = t
	}
	stavke, err := h.stavkeIzObrascaPopisa(r, u)
	if err != nil {
		h.ponoviObrazacPopisa(w, r, data, p, u, err.Error())
		return
	}
	p.Stavke = stavke
	if poruka := u.Poruka("Prebrojano"); poruka != "" {
		h.ponoviObrazacPopisa(w, r, data, p, u, poruka)
		return
	}
	if err := h.svc().SpremiPopis(r.Context(), data.CurrentUser, data.Permissions, p); err != nil {
		h.ponoviObrazacPopisa(w, r, data, p, u, err.Error())
		return
	}
	if r.FormValue("zakljuci") == "1" {
		if err := h.svc().ZakljuciPopis(r.Context(), data.CurrentUser, data.Permissions, p.ID); err != nil {
			redirectWith(w, r, "/sredstva/popisi/"+p.ID, "error", "Inventura je spremljena, ali nije zaključena: "+err.Error())
			return
		}
		redirectWith(w, r, "/sredstva/popisi/"+p.ID, "success", "Inventura je zaključena; razlike su proknjižene.")
		return
	}
	redirectWith(w, r, "/sredstva/popisi/"+p.ID, "success", "Inventura je spremljena kao nacrt.")
}

// stavkeIzObrascaPopisa čita stavke inventure iz obrasca prema katalogu.
// Kad se katalog ne da pročitati, pamti sva upisana polja i vraća poruku,
// da se ne spremi prazan nacrt.
func (h *MtsHandler) stavkeIzObrascaPopisa(r *http.Request, u *upisaniBrojevi) ([]models.PopisnaStavka, error) {
	vrste, err := h.svc().SveVrste(r.Context())
	if err != nil {
		zapamtiPoljaPopisa(u, r)
		return nil, errors.New("Katalog sredstava sada se ne da pročitati, pa inventura nije spremljena. Pokušaj ponovno.")
	}
	var stavke []models.PopisnaStavka
	for _, v := range vrste {
		for _, o := range obliciObrasca(r, v) {
			kljuc := v.ID + ":" + o
			// Sprema se knjižno koje je obrazac pokazao, a ne sadašnje. Inače
			// zaključenje ne bi vidjelo da se u međuvremenu promijenilo.
			kn, _ := parseBroj(strings.TrimSpace(r.FormValue("k:" + kljuc))) // skriveno polje koje je program sam upisao
			stavke = append(stavke, models.PopisnaStavka{
				VrstaID: v.ID, Oblik: o,
				Utvrdjeno: u.broj("u:"+kljuc, redakVrste(v, o), v.Jedinica),
				Knjizno:   kn,
				Napomena:  u.tekst("n:" + kljuc),
			})
		}
	}
	return stavke, nil
}

// zapamtiPoljaPopisa čuva poslana polja prebrojanog i napomena kad se katalog
// ne da pročitati, da se upisano vrati u obrazac.
func zapamtiPoljaPopisa(u *upisaniBrojevi, r *http.Request) {
	for k := range r.Form {
		if strings.HasPrefix(k, "u:") || strings.HasPrefix(k, "n:") {
			u.tekst(k)
		}
	}
}

// obliciObrasca su oblici za koje obrazac inventure nosi prebrojano. Kad se u
// katalogu promijeni kako se vrsta vodi dok je obrazac otvoren, polja su po
// starom; čitaju se takva, a servis ih složi po novom kad inventuru pokaže
// ili zaključi. Vrsta za koju obrazac nema nijedno polje, jer je u katalog
// dodana poslije, nije brojana, pa se ne upisuje. Ako je po knjizi ima, servis
// je pri zaključenju navede kao vrstu koja nedostaje.
func obliciObrasca(r *http.Request, v models.VrstaSredstva) []string {
	var out []string
	for _, o := range obliciInventure {
		if r.Form.Has("u:" + v.ID + ":" + o) {
			out = append(out, o)
		}
	}
	return out
}

// ponoviObrazacPopisa vraća obrazac inventure s upisanim vrijednostima i
// porukom. Upisano je u recima kakvi su sada, i kad je obrazac otvoren prije
// nego što se u katalogu promijenilo kako se vrsta vodi. Inventura bez
// skladišta ili dana nema što pokazati, pa se vraća na obrazac kao prije, samo
// s porukom.
func (h *MtsHandler) ponoviObrazacPopisa(w http.ResponseWriter, r *http.Request, data MtsPageData, p *models.Popis, u *upisaniBrojevi, poruka string) {
	natrag := "/sredstva/skladista/" + p.SkladisteID + "/popis?dan=" + strings.TrimSpace(r.FormValue("dan"))
	if p.ID != "" {
		natrag = "/sredstva/popisi/" + p.ID + "/uredi"
	}
	sk, err := h.svc().Skladiste(r.Context(), p.SkladisteID)
	if err != nil || sk == nil || p.Dan.IsZero() {
		redirectWith(w, r, natrag, "error", poruka)
		return
	}
	prikaz, err := h.svc().PredlozakPopisa(r.Context(), sk.ID, p.Dan)
	if err != nil {
		redirectWith(w, r, natrag, "error", poruka)
		return
	}
	stanje, err := h.svc().StanjeZaPopis(r.Context(), prikaz)
	if err != nil {
		redirectWith(w, r, natrag, "error", poruka)
		return
	}
	data.Skladiste, data.Sektor, data.Popis = sk, sk.Sektor, prikaz
	data.SmijePisati = h.svc().SmijePisati(data.Permissions, sk)
	data.IsEdit = prikaz.ID != ""
	u.uRetkeInventure(prikaz.Stavke)
	oznake, dodano := u.dopuniRetke(prikaz.Stavke, stanje)
	promijenjeno := u.promijenjenoKnjizno(prikaz.Stavke, oznake)
	data.OznakeRedaka = oznakeRedaka(prikaz.Stavke)
	maps.Copy(data.OznakeRedaka, oznake)
	data.vratiUpisano(u, poruka+dodano+promijenjeno)
	h.render(w, "popis_form.html", data)
}

// HandleZakljuciPopis proknjižava razlike
func (h *MtsHandler) HandleZakljuciPopis(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	id := r.PathValue("id")
	if err := h.svc().ZakljuciPopis(r.Context(), data.CurrentUser, data.Permissions, id); err != nil {
		redirectWith(w, r, "/sredstva/popisi/"+id, "error", err.Error())
		return
	}
	redirectWith(w, r, "/sredstva/popisi/"+id, "success", "Inventura je zaključena; razlike su proknjižene.")
}

// HandleObrisiPopis briše prazan nacrt inventure i vraća na popis inventura
func (h *MtsHandler) HandleObrisiPopis(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	id := r.PathValue("id")
	p, err := h.svc().ObrisiPrazanPopis(r.Context(), data.CurrentUser, data.Permissions, id)
	if err != nil {
		redirectWith(w, r, "/sredstva/popisi?sektor="+data.Sektor, "error", err.Error())
		return
	}
	redirectWith(w, r, "/sredstva/popisi?sektor="+p.Sektor, "success", "Prazan nacrt inventure na dan "+p.Dan.Format("2. 1. 2006.")+" je obrisan.")
}

// HandleOtkljucajPopis vraća zaključenu inventuru u nacrt; smije samo
// globalni administrator
func (h *MtsHandler) HandleOtkljucajPopis(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if !h.svc().SmijeOtkljucati(data.Permissions) {
		http.Error(w, "Inventuru otključava samo globalni administrator.", http.StatusForbidden)
		return
	}
	id := r.PathValue("id")
	if err := h.svc().OtkljucajPopis(r.Context(), data.CurrentUser, data.Permissions, id); err != nil {
		redirectWith(w, r, "/sredstva/popisi/"+id, "error", err.Error())
		return
	}
	redirectWith(w, r, "/sredstva/popisi/"+id, "success", "Inventura je vraćena u nacrt. Upiši prebrojano i zaključi je ponovno.")
}

// zadaniOblik: na teren idu napunjene vreće, u skladište stižu prazne
func zadaniOblik(vrstaPrometa string) string {
	switch vrstaPrometa {
	case models.PrometIzdano, models.PrometPovrat, models.PrometUtrosak:
		return models.OblikPunjeno
	}
	return models.OblikPrazno
}

// kolicinaHR piše količinu bez suvišnih decimala, sa zarezom i razmakom
// tisućica: 102550 → "102 550", 12,5 → "12,5"
func kolicinaHR(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatFloat(v, 'f', 3, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	cijeli, dec, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range cijeli {
		if i > 0 && (len(cijeli)-i)%3 == 0 {
			b.WriteRune(' ')
		}
		b.WriteRune(r)
	}
	out := b.String()
	if dec != "" {
		out += "," + dec
	}
	if neg {
		out = "−" + out
	}
	return out
}

// kolicinaPlain je količina za polje obrasca: svi decimali, bez razmaka
func kolicinaPlain(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', -1, 64), ".", ",", 1)
}

// kolicinaSaZnakom piše količinu s predznakom, za knjigu prometa
func kolicinaSaZnakom(v float64) string {
	if v > 0 {
		return "+" + kolicinaHR(v)
	}
	return kolicinaHR(v)
}

// obraneSektora vraća otvorene dnevnike COP-a sektora, za obrasce
func obraneSektora(ctx context.Context, js *service.JournalService, sektor string) []models.Journal {
	if js == nil {
		return nil
	}
	sve, err := js.ListCOPJournals(ctx, sektor)
	if err != nil {
		return nil
	}
	var out []models.Journal
	for _, j := range sve {
		if j.EndedAt == nil && !j.Reconstruction {
			out = append(out, j)
		}
	}
	return out
}

var _ = fmt.Sprintf

// ---- katalog vrsta

// smijeKatalog: katalog je podatak organizacije, uređuje ga uprava sektora ili administrator
func smijeKatalog(perms *models.UserPermissions) bool {
	return perms != nil && (perms.IsGlobalAdmin || len(perms.AdminSectors) > 0)
}

// ShowKatalog prikazuje sve vrste sredstava, i ugašene, s obrascem za novu
func (h *MtsHandler) ShowKatalog(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	var err error
	if data.Vrste, err = h.svc().SveVrste(r.Context()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data.SmijeUrediti = smijeKatalog(data.Permissions)
	if id := r.URL.Query().Get("uredi"); id != "" && data.SmijeUrediti {
		data.Vrsta, _ = h.svc().Vrsta(r.Context(), id)
	}
	data.Kartica = "katalog"
	h.render(w, "katalog.html", data)
}

// HandleSaveVrsta upisuje novu vrstu ili mijenja postojeću
func (h *MtsHandler) HandleSaveVrsta(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if !smijeKatalog(data.Permissions) {
		http.Error(w, "Katalog sredstava uređuje uprava sektora ili administrator", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/sredstva/katalog", "error", "Neispravan zahtjev")
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	v := &models.VrstaSredstva{ID: r.PathValue("id"), Grupa: f("grupa"), Naziv: f("naziv"), Jedinica: f("jedinica"),
		Napomena: f("napomena"), Aktivna: r.FormValue("aktivna") != "0"}
	v.Redoslijed, _ = strconv.Atoi(f("redoslijed"))
	if r.FormValue("oblici") == "vrece" {
		v.Oblici = []string{models.OblikPrazno, models.OblikPunjeno}
	}
	if v.ID != "" {
		cur, err := h.svc().Vrsta(r.Context(), v.ID)
		if err != nil || cur == nil {
			http.NotFound(w, r)
			return
		}
		if v.Redoslijed == 0 {
			v.Redoslijed = cur.Redoslijed
		}
	} else if v.Redoslijed == 0 {
		// nova vrsta ide na kraj svoje skupine
		sve, _ := h.svc().SveVrste(r.Context())
		for _, x := range sve {
			if x.Grupa == v.Grupa && x.Redoslijed >= v.Redoslijed {
				v.Redoslijed = x.Redoslijed + 1
			}
		}
	}
	if err := h.svc().SpremiVrstu(r.Context(), v); err != nil {
		redirectWith(w, r, "/sredstva/katalog", "error", err.Error())
		return
	}
	redirectWith(w, r, "/sredstva/katalog", "success", h.porukaUpisaneVrste(r.Context(), v))
}

// porukaUpisaneVrste kaže da je vrsta upisana, a uz to upozori ako je po
// knjizi negdje ima manje od nule
func (h *MtsHandler) porukaUpisaneVrste(ctx context.Context, v *models.VrstaSredstva) string {
	poruka := "Vrsta „" + v.Naziv + "” je upisana."
	upozorenje, err := h.svc().UpozorenjeManjeOdNule(ctx, v)
	if err != nil {
		return poruka + " Stanje po skladištima nije se dalo pročitati, pa provjeri je li negdje manje od nule."
	}
	if upozorenje != "" {
		poruka += " " + upozorenje
	}
	return poruka
}

// HandleObrisiVrstu miče nekorištenu vrstu iz kataloga
func (h *MtsHandler) HandleObrisiVrstu(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if !smijeKatalog(data.Permissions) {
		http.Error(w, "Katalog sredstava uređuje uprava sektora ili administrator", http.StatusForbidden)
		return
	}
	if err := h.svc().ObrisiVrstu(r.Context(), r.PathValue("id")); err != nil {
		redirectWith(w, r, "/sredstva/katalog", "error", err.Error())
		return
	}
	redirectWith(w, r, "/sredstva/katalog", "success", "Vrsta je uklonjena iz kataloga.")
}

// ---- potrebe za nabavom

// ShowPotrebe prikazuje obrazac potreba skladišta za godinu, uz stanje
func (h *MtsHandler) ShowPotrebe(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	sk, ok := h.ucitajSkladiste(w, r, &data)
	if !ok {
		return
	}
	data.Godina, _ = strconv.Atoi(r.URL.Query().Get("godina"))
	if err := h.prikaziPotrebe(w, r, data, sk); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// prikaziPotrebe slaže obrazac potreba skladišta za godinu iz podataka
func (h *MtsHandler) prikaziPotrebe(w http.ResponseWriter, r *http.Request, data MtsPageData, sk *models.Skladiste) error {
	if data.Godina == 0 {
		data.Godina = models.GodinaPotreba(time.Now().In(models.Zagreb))
	}
	var gStanje, gPotrebe error
	data.Stanje, gStanje = h.svc().StanjeSkladista(r.Context(), sk.ID, nil)
	data.Potrebe, gPotrebe = h.svc().PotrebeSkladista(r.Context(), sk.ID, data.Godina)
	if err := errors.Join(gStanje, gPotrebe); err != nil {
		return err
	}
	data.GodinePotreba = h.svc().GodinePotreba(r.Context(), sk.Sektor)
	h.render(w, "potrebe_form.html", data)
	return nil
}

// HandleSavePotrebe upisuje potrebe skladišta za godinu; polja su pt:<vrsta> i pn:<vrsta>
func (h *MtsHandler) HandleSavePotrebe(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/sredstva", "error", "Neispravan zahtjev")
		return
	}
	id := r.PathValue("id")
	godina, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("godina"))) // kriva godina je 0, a servis je odbije porukom
	u := noviUpisaniBrojevi(r)
	vrste, _ := h.svc().Vrste(r.Context()) // bez kataloga nema ni redaka potreba
	var potrebe []models.Potreba
	for _, v := range vrste {
		potrebe = append(potrebe, models.Potreba{VrstaID: v.ID, Kolicina: u.broj("pt:"+v.ID, v.Naziv, v.Jedinica), Napomena: u.tekst("pn:" + v.ID)})
	}
	poruka := u.Poruka("Potrebno")
	if poruka == "" {
		if err := h.svc().SpremiPotrebe(r.Context(), data.CurrentUser, data.Permissions, id, godina, potrebe); err != nil {
			poruka = err.Error()
		}
	}
	if poruka != "" {
		sk, ok := h.ucitajSkladiste(w, r, &data)
		if !ok {
			return
		}
		data.Godina = godina
		data.vratiUpisano(u, poruka)
		if err := h.prikaziPotrebe(w, r, data, sk); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	redirectWith(w, r, "/sredstva/skladista/"+id+"/potrebe?godina="+strconv.Itoa(godina), "success", "Potrebe za nabavom u "+strconv.Itoa(godina)+". su upisane.")
}

// ShowPotrebeSektora prikazuje potrebe sektora za godinu: vrsta × skladište
func (h *MtsHandler) ShowPotrebeSektora(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	data.Godina, _ = strconv.Atoi(r.URL.Query().Get("godina"))
	if data.Godina == 0 {
		data.Godina = models.GodinaPotreba(time.Now().In(models.Zagreb))
	}
	var err error
	if data.PotrebeSektora, err = h.svc().PotrebeSektora(r.Context(), data.Sektor, data.Godina); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data.Skladista, _ = h.svc().Skladista(r.Context(), data.Sektor, 0, false)
	data.Vrste, _ = h.svc().Vrste(r.Context())
	data.GodinePotreba = h.svc().GodinePotreba(r.Context(), data.Sektor)
	data.Kartica = "potrebe"
	h.render(w, "potrebe.html", data)
}

// PotrebaUSkladistu je potreba vrste u jednom skladištu, za stupac „Po skladištima”
type PotrebaUSkladistu struct {
	Skladiste string
	Kolicina  float64
}

// PoSkladistima vraća upisane potrebe vrste po skladištima sektora, redom kao na popisu skladišta
func (d MtsPageData) PoSkladistima(vrstaID string) []PotrebaUSkladistu {
	var out []PotrebaUSkladistu
	for _, sk := range d.Skladista {
		for _, p := range d.PotrebeSektora {
			if p.SkladisteID == sk.ID && p.VrstaID == vrstaID && p.Kolicina != 0 {
				out = append(out, PotrebaUSkladistu{Skladiste: sk.Kratko(), Kolicina: p.Kolicina})
			}
		}
	}
	return out
}

// UkupnoPotreba zbraja potrebu vrste kroz skladišta
func (d MtsPageData) UkupnoPotreba(vrstaID string) float64 {
	var s float64
	for _, p := range d.PotrebeSektora {
		if p.VrstaID == vrstaID {
			s += p.Kolicina
		}
	}
	return s
}

// Potreba vraća potrebu vrste u obrascu skladišta
func (d MtsPageData) Potreba(vrstaID string) models.Potreba { return d.Potrebe[vrstaID] }
