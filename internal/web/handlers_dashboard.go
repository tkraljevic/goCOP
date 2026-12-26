package web

import (
	"bytes"
	"context"
	"html/template"
	"log"
	"net/http"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

type DashboardHandler struct {
	userService  *service.UserService
	tmpl         *template.Template
	registriTmpl *template.Template

	zid       func() *service.ZidService
	izvjesca  func() *service.IzvjescaService
	mts       func() *service.MtsService
	vodocuvar func() *service.VodocuvarService
	izvori    IzvoriNaslovne // izvori sporih kartica Naslovne (SetIzvori)
	pamcenje  zapamceneLetve // zadnji pregled letava za kartice Naslovne
}

// SetZid daje naslovnoj zid događanja i traku stanja
func (h *DashboardHandler) SetZid(zid func() *service.ZidService, izvjesca func() *service.IzvjescaService, mts func() *service.MtsService) {
	h.zid, h.izvjesca, h.mts = zid, izvjesca, mts
}

// SetVodocuvar daje naslovnoj vodočuvarski dnevnik: vodočuvar na njoj vidi
// upozorenje na dnevne listove koje nije potpisao i predao
func (h *DashboardHandler) SetVodocuvar(f func() *service.VodocuvarService) { h.vodocuvar = f }

// nepredani je upozorenje osobi na njezine nepredane listove; nil bez
// vodočuvarskog dnevnika
func (h *DashboardHandler) nepredani(ctx context.Context, u *models.User, otvaraDokumente bool) *UpozorenjeNepredanih {
	if h.vodocuvar == nil {
		return nil
	}
	return nepredaniZa(ctx, h.vodocuvar(), u, otvaraDokumente)
}

func NewDashboardHandler(userService *service.UserService, tmpl, registriTmpl *template.Template) *DashboardHandler {
	return &DashboardHandler{
		userService:  userService,
		tmpl:         tmpl,
		registriTmpl: registriTmpl,
	}
}

// ShowRegisters prikazuje ulaznu stranicu za registre dostupne korisniku.
func (h *DashboardHandler) ShowRegisters(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(contextKeyUser).(*models.User)
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	data := DashboardViewData{
		CurrentUser:  user,
		Perms:        perms,
		ActiveNav:    "registers",
		ViewAsBanner: viewBanner(r),
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.registriTmpl.ExecuteTemplate(w, "registri.html", data); err != nil {
		http.Error(w, "Greška pri renderiranju registara: "+err.Error(), http.StatusInternalServerError)
	}
}

type DashboardViewData struct {
	CurrentUser *models.User
	Perms       *models.UserPermissions
	Stanja      []service.StanjeObrane
	Zid         []service.Dogadjaj
	Nepredani   *UpozorenjeNepredanih // vlastiti listovi koje vodočuvar nije predao
	// Kartice su Naslovna po ulozi
	Kartice []KarticaNaslovne
	// Traka je stanje obrane vlastitog područja preko cijele širine, za
	// terenske uloge; Akcije su gumbi uloge iznad kartica („Nova prijava”),
	// a Nazovi izbor osoba koje uloga zove
	Traka  *TrakaNaslovne
	Akcije []GumbNaslovne
	Nazovi []OsobaZaPoziv
	// Teren: Naslovna terenske uloge, dva stupca na sredini
	Teren          bool
	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
	// letveUVodostajima: letve kartice Vodostaji, za karticu Događanja
	letveUVodostajima func() map[string]bool
}

// uVodostajima su letve kartice Vodostaji; nil kad se ne znaju
func (d *DashboardViewData) uVodostajima() map[string]bool {
	if d.letveUVodostajima == nil {
		return nil
	}
	return d.letveUVodostajima()
}

func (h *DashboardHandler) ShowDashboard(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(contextKeyUser).(*models.User)
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)

	data := DashboardViewData{
		CurrentUser:  user,
		Perms:        perms,
		ActiveNav:    "dashboard",
		ErrorMessage: r.URL.Query().Get("error"), SuccessMessage: r.URL.Query().Get("success"),
		ViewAsBanner: viewBanner(r),
	}
	data.letveUVodostajima = h.letveUVodostajima(r.Context(), perms, time.Now())
	h.stanjeIZid(r, perms, &data)
	data.Kartice = h.kartice(r, perms, &data)
	h.glavaNaslovne(r, perms, &data, time.Now())
	data.Nepredani = h.nepredani(r.Context(), user, data.Modules.Sees(models.ModuleJournals))

	// Stranica se prvo iscrta cijela, pa tek onda šalje. Predložak koji
	// padne usred iscrtavanja tako dobije pravu grešku, a ne pola stranice s
	// porukom na dnu i drugo zaglavlje („superfluous WriteHeader”).
	var b bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&b, "dashboard.html", data); err != nil {
		log.Printf("početna stranica: %v", err)
		http.Error(w, "Greška pri renderiranju početne stranice: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = b.WriteTo(w) // greška znači samo da je preglednik otišao; drugog odgovora nema
}

// stanjeIZid puni stanje sektora i zid. Izvješća na pločici sektora vidi
// samo račun s Dokumentacijom, sredstva na terenu samo račun s Registrima, a
// zid preskače module koje račun ne vidi.
func (h *DashboardHandler) stanjeIZid(r *http.Request, perms *models.UserPermissions, data *DashboardViewData) {
	zid := h.samoStanjeObrane(r, perms, data)
	if zid == nil {
		return
	}
	f := service.FiltarZida{Modul: r.URL.Query().Get("modul"), Limit: 40, Skriveni: service.SkriveniModuliZida(data.Modules.Sees)}
	if f.Modul == "" {
		// promjene ovlasti su u Događanjima, a zid na početnoj ostaje za obranu
		f.Skriveni = append(f.Skriveni, service.ModulDjelatnici)
	}
	data.Zid, _, _ = zid.Zadnji(r.Context(), perms, f) // bez knjige zid ostane prazan, a početna se i dalje prikaže
}

// samoStanjeObrane puni samo stanje obrane po sektorima, bez zida: kartice
// Naslovne trebaju stanje, a zid čita stotine verzija iz knjige (sekundu i
// više), pa ga traži samo stranica koja ga prikazuje. Vraća servis zida, nil
// kad ga nema.
func (h *DashboardHandler) samoStanjeObrane(r *http.Request, perms *models.UserPermissions, data *DashboardViewData) *service.ZidService {
	if h.zid == nil {
		return nil
	}
	zid := h.zid()
	if zid == nil {
		return nil
	}
	vis := data.Modules
	sektori := h.sektoriNaslovne()
	var izv *service.IzvjescaService
	var mts *service.MtsService
	if h.izvjesca != nil && vis.Sees(models.ModuleJournals) {
		izv = h.izvjesca()
	}
	if h.mts != nil && vis.Sees(models.ModuleRegisters) {
		mts = h.mts()
	}
	data.Stanja = zid.Stanje(r.Context(), perms, sektori, izv, mts)
	return zid
}

func (h *DashboardHandler) sektoriNaslovne() []models.Sector {
	sektori, err := h.userService.ListSectors()
	if err != nil {
		log.Printf("naslovna: popis sektora nije pročitan: %v", err)
	}
	return sektori
}

// cekaUlogu: račun nema nijednu dužnost koja sada vrijedi ni zastavicu
// globalnog administratora. Novi račun nema zadanu ulogu, pa se osoba
// prijavi i samo gleda dok joj je administrator ne dodijeli (Odluke
// (30. 10. 2026.), 15).
func cekaUlogu(u *models.User) bool {
	return u != nil && !u.IsGlobalAdmin && len(models.VazecaZaduzenja(u.Duties, time.Now())) == 0
}

// glavaNaslovne su traka, gumbi i raspored iznad kartica, po ulozi:
// terenske uloge i pregled imaju dva stupca i traku
func (h *DashboardHandler) glavaNaslovne(r *http.Request, perms *models.UserPermissions, data *DashboardViewData, sad time.Time) {
	switch ulogaNaslovne(perms, sad) {
	case uVodocuvar:
		h.naslovnaVodocuvara(r, data, sad)
	case uSkladiste:
		data.Teren = true
		if d := duznostSkladista(&perms.User, sad); podrucjeSkladista(*d) > 0 {
			data.Traka = h.trakaZaPodrucje(r.Context(), podrucjeSkladista(*d), *d.SectorID)
		}
	case uUsluga, uIzvObrana:
		d := duznostUsluga(&perms.User, sad)
		data.Teren, data.Traka = true, h.trakaZaPodrucje(r.Context(), *d.AreaID, *d.SectorID)
	case uObjekt:
		d := duznostNaObjektu(&perms.User, sad)
		data.Teren, data.Traka = true, h.trakaZaPodrucje(r.Context(), *d.AreaID, *d.SectorID)
	case uPregled, uGost:
		data.Teren, data.Traka = true, &TrakaNaslovne{Tekst: TrakaPregleda, Ikona: "eye"}
	case uCeka:
		data.Teren, data.Traka = true, &TrakaNaslovne{Tekst: TrakaCekaUlogu, Ikona: "eye"}
	case uNepotpuno:
		data.Teren, data.Traka = true, &TrakaNaslovne{Tekst: trakaNepotpune(&perms.User, sad), Ikona: "info"}
	}
}
