package web

import (
	"errors"
	"html/template"
	"log"
	"net/http"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Opcije: opći prekidači programa u Administraciji, s objašnjenjem

// OpcijeData je stranica opcija
type OpcijeData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions
	ActiveNav   string
	ViewAsBanner
	SuccessMessage string
	ErrorMessage   string

	Opcije models.Opcije
	// Neprocitane: opcije se nisu dale pročitati, pa obrazac pokazuje zadano
	Neprocitane bool
	// Ostecene: spremljeni zapis opcija je oštećen JSON i globalni ga
	// administrator smije zamijeniti novim uz izričitu potvrdu
	Ostecene bool
}

// Ukljucene su imena uključenih testnih prekidača (traka na vrhu)
func (d OpcijeData) Ukljucene() []string { return ukljuceneTestne(d.Opcije) }

// SetOpcije daje rukovatelju predložak stranice opcija
func (h *AktiHandler) SetOpcije(t *template.Template) { h.tmplOpcije = t }

// ShowOpcije prikazuje prekidače
func (h *AktiHandler) ShowOpcije(w http.ResponseWriter, r *http.Request) {
	u, perms, base := h.base(r)
	s := h.svc(w)
	if s == nil || u == nil {
		return
	}
	o, err := s.ProcitajOpcije(r.Context())
	if err != nil {
		log.Printf("stranica Opcije: opcije nisu pročitane: %v", err)
	}
	d := OpcijeData{CurrentUser: u, Permissions: perms, ActiveNav: "admin", ViewAsBanner: viewBanner(r), SuccessMessage: base.SuccessMessage, ErrorMessage: base.ErrorMessage,
		Opcije: o, Neprocitane: err != nil, Ostecene: errors.Is(err, service.ErrOpcijeOstecene)}
	if err := h.tmplOpcije.ExecuteTemplate(w, "administracija_opcije.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HandleOpcije sprema prekidače s ove stranice; način prikaza prognoze i
// dani iz susjeda (Postavke prognoze) te rok čuvanja fotografija
// (Održavanje baze › Pohrana) ostaju kakvi jesu. Samo uz izričitu potvrdu na
// stranici i za globalnog administratora dopušta zamjenu oštećenog zapisa.
func (h *AktiHandler) HandleOpcije(w http.ResponseWriter, r *http.Request) {
	_, perms, _ := h.base(r)
	s := h.svc(w)
	if s == nil {
		return
	}
	if r.FormValue("zamijeni_ostecene") == "da" {
		h.zamijeniOsteceneOpcije(w, r, s, perms)
		return
	}
	err := s.IzmijeniOpcije(r.Context(), perms, func(o *models.Opcije) {
		primijeniPrekidaceOpcija(r, o)
	})
	if err != nil {
		redirectWith(w, r, "/administracija/opcije", "error", "Opcije nisu spremljene: "+err.Error()+".")
		return
	}
	redirectWith(w, r, "/administracija/opcije", "success", "Opcije su spremljene i vrijede na svim računalima.")
}

// primijeniPrekidaceOpcija upisuje prekidače sa stranice Opcije u zadane opcije
func primijeniPrekidaceOpcija(r *http.Request, o *models.Opcije) {
	o.BrisanjeOvjerenihAkata = r.FormValue("brisanje_ovjerenih_akata") == "1"
	o.BrisanjePovijestiVerzija = r.FormValue("brisanje_povijesti_verzija") == "1"
	o.BrisanjeSOglasnePloce = r.FormValue("brisanje_s_oglasne_ploce") == "1"
	o.UpisTudjimOcima = r.FormValue("upis_tudjim_ocima") == "1"
	o.SimulacijaKljuca = r.FormValue("simulacija_kljuca") == "1"
}

// zamijeniOsteceneOpcije uz izričitu potvrdu zamjenjuje oštećeni zapis općih
// opcija novim za globalnog administratora, a neuspjeh baze zapisuje u dnevnik
func (h *AktiHandler) zamijeniOsteceneOpcije(w http.ResponseWriter, r *http.Request, s *service.AktService, perms *models.UserPermissions) {
	var o models.Opcije
	primijeniPrekidaceOpcija(r, &o)
	err := s.ZamijeniOsteceneOpcije(r.Context(), perms, o)
	switch {
	case errors.Is(err, service.ErrUnauthorized):
		redirectWith(w, r, "/administracija/opcije", "error", "Oštećeni zapis općih opcija smije zamijeniti samo globalni administrator.")
	case errors.Is(err, service.ErrOpcijeNisuOstecene):
		redirectWith(w, r, "/administracija/opcije", "error", "Opcije nisu zamijenjene jer zapis nije oštećen ili se baza trenutačno ne da pročitati. Učitaj stranicu ponovno pa spremi izmjenu.")
	case err != nil:
		log.Printf("stranica Opcije: zamjena oštećenog zapisa nije uspjela: %v", err)
		redirectWith(w, r, "/administracija/opcije", "error", "Oštećeni zapis općih opcija nije se dao zamijeniti (pojedinosti su u dnevniku programa).")
	default:
		redirectWith(w, r, "/administracija/opcije", "success", "Oštećeni zapis općih opcija je zamijenjen novim; stari zapis ostao je u povijesti izmjena. Provjeri rok čuvanja fotografija na Održavanju baze i postavke prikaza prognoze, jer su vraćeni na zadano.")
	}
}
