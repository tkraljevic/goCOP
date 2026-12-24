package web

import (
	"html/template"
	"net/http"

	"gocop/internal/models"
)

// Stranica pomoći. Jedna stranica za cijeli program, a znak "?" u zaglavlju
// svake stranice vodi na njezin odjeljak — sidro je ActiveNav, isto ono po
// kojem se u izborniku zna gdje ste. Tako pomoć ne treba znati ništa o
// stranici s koje se došlo, a ipak otvara pravo mjesto.

type PomocHandler struct {
	tmpl    *template.Template
	kontakt func() SupportContact // kome se javiti za pomoć; nil = ne pokazuje se
}

func NewPomocHandler(tmpl *template.Template) *PomocHandler {
	return &PomocHandler{tmpl: tmpl}
}

// SetKontakt daje stranici osobu kojoj se korisnici javljaju za pomoć
func (h *PomocHandler) SetKontakt(f func() SupportContact) { h.kontakt = f }

type PomocPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner

	// Poveznice iz teksta u program vode samo onoga tko taj dio ima; ostali
	// čitaju isti tekst bez poveznice umjesto gole stranice 403
	VidiAdministraciju bool
	VidiDokumente      bool
	VidiOcitanja       bool
	// VidiVodocuvarskiDnevnik: vodočuvar, rukovoditelji i uprava koji dnevnik vode ili čitaju
	VidiVodocuvarskiDnevnik bool

	// Kontakt je osoba za pomoć, ista kao na stranici prijave
	Kontakt SupportContact
}

func (h *PomocHandler) ShowPomoc(w http.ResponseWriter, r *http.Request) {
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	data := PomocPageData{
		CurrentUser: u, Permissions: perms,
		ActiveNav: "pomoc", ViewAsBanner: viewBanner(r),
	}
	moduli, _ := r.Context().Value(contextKeyModules).(models.Visibility)
	data.VidiAdministraciju = moduli.Sees(models.ModuleAdmin)
	data.VidiDokumente = moduli.Sees(models.ModuleJournals)
	data.VidiOcitanja = moduli.Sees(models.ModuleReadings)
	data.VidiVodocuvarskiDnevnik = u != nil && u.VidiVodocuvarskiDnevnik()
	if h.kontakt != nil {
		data.Kontakt = h.kontakt()
	}
	if err := h.tmpl.ExecuteTemplate(w, "pomoc.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
