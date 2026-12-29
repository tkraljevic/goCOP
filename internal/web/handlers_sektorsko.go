package web

import (
	"context"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Sektorsko dnevno izvješće: voditelj COP-a slaže ga iz izvješća dionica i
// zapisa dnevnika, pod /sektorsko-izvjesce. Rukovatelj je isti kao za
// izvješća dionica, s dva svoja predloška.

// SektorskoPageData je ono što stranice sektorskog izvješća trebaju
type SektorskoPageData struct {
	IzvjescaPageData
	Sektorsko        *models.SektorskoIzvjesce
	ZatecenSektorsko *models.SektorskoIzvjesce
	Sektor           string
	Centar           string

	// obrazac: što je dostupno za taj dan i što je uključeno
	Dostupna           []models.DnevnoIzvjesce
	Ukljucena          map[string]bool
	DostupniZapisi     []models.ZapisUIzvjescu
	UkljuceniZapisi    map[string]bool
	ObrazacNeprocitano string
	Uprava             bool
}

// SetSektorsko daje rukovatelju predloške sektorskog izvješća
func (h *IzvjescaHandler) SetSektorsko(obrazac, dokument *template.Template) {
	h.tmplSektObr, h.tmplSektDok = obrazac, dokument
}

func (h *IzvjescaHandler) sektorskoData(r *http.Request) SektorskoPageData {
	return SektorskoPageData{IzvjescaPageData: h.pageData(r)}
}

func (h *IzvjescaHandler) renderSektorsko(w http.ResponseWriter, t *template.Template, name string, data SektorskoPageData) {
	if err := t.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// nazivCentra vraća naziv centra sektora iz dnevnika, kad ga ima
func (h *IzvjescaHandler) nazivCentra(sektor string) string {
	if h.zaglavlje != nil {
		return h.zaglavlje(sektor).Centar
	}
	return models.Terms().Sector + " " + sektor
}

// ShowSektorskoNovo prikazuje obrazac za sektor i dan, s predloženim
// tekstom; kad izvješće za taj dan postoji, vodi na uređivanje
func (h *IzvjescaHandler) ShowSektorskoNovo(w http.ResponseWriter, r *http.Request) {
	data := h.sektorskoData(r)
	svc := h.svc()
	sektor := strings.TrimSpace(r.URL.Query().Get("sektor"))
	if sektor == "" {
		if s := svc.SektoriZaSastavljanje(data.Permissions); len(s) > 0 {
			sektor = s[0]
		}
	}
	if sektor == "" || !svc.UpravaSektora(data.Permissions, sektor) {
		http.Error(w, "Izvješće sektora slaže voditelj centra ili rukovoditelj sektora", http.StatusForbidden)
		return
	}
	dan := time.Now().In(models.Zagreb)
	if t, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("dan"), models.Zagreb); err == nil {
		dan = t
	}
	iz, err := svc.PredlozakSektora(r.Context(), sektor, dan)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if iz.ID != "" {
		http.Redirect(w, r, "/sektorsko-izvjesce/"+iz.ID+"/uredi", http.StatusSeeOther)
		return
	}
	h.popuniObrazacSektorskog(r, &data, iz, nil)
	h.renderSektorsko(w, h.tmplSektObr, "sektorsko_form.html", data)
}

// popisiZaSektorsko čita izvješća dionica i zapise dnevnika COP-a za dan
// izvješća sektora. Kad se bilo koji popis ne da pročitati, vraća poruku
// što nije pročitano i uputu da se stranica otvori ponovno malo kasnije.
func popisiZaSektorsko(ctx context.Context, svc *service.IzvjescaService, iz *models.SektorskoIzvjesce) ([]models.DnevnoIzvjesce, []models.ZapisUIzvjescu, string) {
	var fali []string
	dostupna, err := svc.IzvjescaDana(ctx, iz.Sektor, iz.Dan)
	if err != nil {
		log.Printf("izvješće sektora %s: izvješća dionica nisu pročitana: %v", iz.Sektor, err)
		fali = append(fali, "izvješća dionica")
	}
	zapisi, err := svc.ZapisiDana(ctx, iz.Sektor, iz.Dan)
	if err != nil {
		log.Printf("izvješće sektora %s: zapisi dnevnika COP-a nisu pročitani: %v", iz.Sektor, err)
		fali = append(fali, "zapisi dnevnika COP-a")
	}
	if len(fali) > 0 {
		return nil, nil, "Trenutačno se ne daju pročitati: " + nabrojiNeprocitano(fali) + ". Otvori stranicu ponovno malo kasnije."
	}
	return dostupna, zapisi, ""
}

// popuniObrazacSektorskog skuplja što obrazac nudi: izvješća dionica dana i
// zapise dnevnika, s oznakom što je uključeno (nil = predana i svi zapisi).
// Kad se bilo koji popis ne da pročitati, obrazac se ne nudi.
func (h *IzvjescaHandler) popuniObrazacSektorskog(r *http.Request, data *SektorskoPageData, iz *models.SektorskoIzvjesce, ukljucena map[string]bool) {
	svc := h.svc()
	data.Sektorsko, data.Sektor, data.Uprava = iz, iz.Sektor, true
	data.Centar = h.nazivCentra(iz.Sektor)
	dostupna, zapisi, neprocitano := popisiZaSektorsko(r.Context(), svc, iz)
	if neprocitano != "" {
		data.ObrazacNeprocitano = neprocitano
		return
	}
	data.Dostupna = dostupna
	data.Ukljucena = map[string]bool{}
	if ukljucena == nil {
		for _, d := range data.Dostupna {
			data.Ukljucena[d.ID] = d.Predano()
		}
	} else {
		data.Ukljucena = ukljucena
	}
	data.DostupniZapisi = zapisi
	data.UkljuceniZapisi = map[string]bool{}
	if iz.ID == "" {
		for _, z := range data.DostupniZapisi {
			data.UkljuceniZapisi[z.ID] = true
		}
	} else {
		for _, z := range iz.Sadrzaj.Zapisi {
			data.UkljuceniZapisi[z.ID] = true
		}
	}
}

// ucitajSektorsko čita izvješće iz putanje; nil kad ga nema ili se ne smije vidjeti
func (h *IzvjescaHandler) ucitajSektorsko(w http.ResponseWriter, r *http.Request, data *SektorskoPageData) (*models.SektorskoIzvjesce, bool) {
	svc := h.svc()
	iz, err := svc.GetSektorsko(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return nil, false
	}
	if iz == nil {
		http.NotFound(w, r)
		return nil, false
	}
	if !svc.SmijeVidjetiSektor(data.Permissions, iz.Sektor) {
		http.Error(w, "Izvješće sektora vide oni koji rade u sektoru", http.StatusForbidden)
		return nil, false
	}
	data.Sektorsko, data.Sektor, data.Uprava = iz, iz.Sektor, svc.UpravaSektora(data.Permissions, iz.Sektor)
	data.Centar = h.nazivCentra(iz.Sektor)
	return iz, true
}

// ShowSektorsko prikazuje izvješće sektora kao dokument
func (h *IzvjescaHandler) ShowSektorsko(w http.ResponseWriter, r *http.Request) {
	data := h.sektorskoData(r)
	if _, ok := h.ucitajSektorsko(w, r, &data); !ok {
		return
	}
	h.renderSektorsko(w, h.tmplSektDok, "sektorsko.html", data)
}

// ShowSektorskoUredi prikazuje obrazac postojećeg izvješća
func (h *IzvjescaHandler) ShowSektorskoUredi(w http.ResponseWriter, r *http.Request) {
	data := h.sektorskoData(r)
	iz, ok := h.ucitajSektorsko(w, r, &data)
	if !ok {
		return
	}
	if !data.Uprava {
		http.Error(w, "Izvješće sektora slaže voditelj centra ili rukovoditelj sektora", http.StatusForbidden)
		return
	}
	h.svc().DopuniDnevnikSektorskog(r.Context(), iz)
	ukljucena := map[string]bool{}
	for _, pod := range iz.Sadrzaj.Pregled.Podrucja {
		for _, d := range pod.Dionice {
			ukljucena[d.IzvjesceID] = true
		}
	}
	h.popuniObrazacSektorskog(r, &data, iz, ukljucena)
	data.Zatekao = verzijaIzvjesca(iz.UpdatedAt)
	h.renderSektorsko(w, h.tmplSektObr, "sektorsko_form.html", data)
}

// HandleSektorskoSpremi upisuje obrazac (novo ili izmjenu)
func (h *IzvjescaHandler) HandleSektorskoSpremi(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/izvjesca", "error", "Neispravan zahtjev")
		return
	}
	svc := h.svc()
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	iz := &models.SektorskoIzvjesce{ID: r.PathValue("id"), Sektor: f("sektor"), ZatekaoVerziju: zatekaoIzPolja(r, "zatekao")}
	if t, err := time.ParseInLocation("2006-01-02", f("dan"), models.Zagreb); err == nil {
		iz.Dan = t
	}
	iz.Sadrzaj = models.SektorskiSadrzaj{Hidrometeo: r.FormValue("hidrometeo"), Ostecenja: r.FormValue("ostecenja"), Mjere: r.FormValue("mjere"),
		Objekti: r.FormValue("objekti"), Poplavljeno: r.FormValue("poplavljeno"), Evakuacija: r.FormValue("evakuacija"), Napomena: r.FormValue("napomena")}
	if err := svc.SpremiSektorsko(r.Context(), data.CurrentUser, data.Permissions, iz, r.Form["izvjesce"], r.Form["zapis"]); err != nil {
		var sukob *repository.ErrIzvjescePromijenjeno
		if errors.As(err, &sukob) {
			h.vratiSukobSektorskog(w, r, svc, iz, r.Form["izvjesce"], r.Form["zapis"], sukob)
			return
		}
		if errors.Is(err, service.ErrIzvjesceObrisano) {
			h.vratiObrisanoSektorsko(w, r, iz, r.Form["izvjesce"], r.Form["zapis"])
			return
		}
		back := "/sektorsko-izvjesce/novo?sektor=" + iz.Sektor + "&dan=" + iz.Dan.Format("2006-01-02")
		if iz.ID != "" {
			back = "/sektorsko-izvjesce/" + iz.ID + "/uredi"
		}
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	if r.FormValue("predaj") == "1" {
		if err := svc.PredajSektorsko(r.Context(), data.CurrentUser, data.Permissions, iz.ID); err != nil {
			redirectWith(w, r, "/sektorsko-izvjesce/"+iz.ID+"/uredi", "error", "Spremljeno kao nacrt; "+err.Error())
			return
		}
		redirectWith(w, r, "/sektorsko-izvjesce/"+iz.ID, "success", porukaSpremanjaSektorskog(iz, true))
		return
	}
	redirectWith(w, r, "/sektorsko-izvjesce/"+iz.ID, "success", porukaSpremanjaSektorskog(iz, false))
}

// vratiSukobSektorskog vraća obrazac sektorskog izvješća s upisanim tekstom i
// odabirima te spremljenim izvješćem iznad obrasca.
func (h *IzvjescaHandler) vratiSukobSektorskog(w http.ResponseWriter, r *http.Request, svc *service.IzvjescaService, iz *models.SektorskoIzvjesce, izvjesca, zapisi []string, sukob *repository.ErrIzvjescePromijenjeno) {
	data := h.sektorskoData(r)
	zatecen, err := svc.GetSektorsko(r.Context(), sukob.ID)
	if err != nil || zatecen == nil {
		redirectWith(w, r, "/izvjesca", "error", sukob.Error())
		return
	}
	iz.ID = zatecen.ID
	iz.PredanoAt, iz.PrvoPredanoAt = zatecen.PredanoAt, zatecen.PrvoPredanoAt
	h.popuniSUnosom(r, &data, iz, izvjesca, zapisi)
	data.ZatecenSektorsko, data.Zatekao = zatecen, verzijaIzvjesca(zatecen.UpdatedAt)
	data.Razlike = razlikePolja(poljaSektorskogIzvjesca, zatecen, iz)
	// dnevnik COP-a samo za prikaz, kao pri otvaranju obrasca; obrazac ga ne
	// nosi, a spremljeno izvješće i njegov kanal razmjene ostaju kakvi jesu
	iz.JournalID = zatecen.JournalID
	svc.DopuniDnevnikSektorskog(r.Context(), iz)
	data.ErrorMessage = sukob.Error()
	w.WriteHeader(http.StatusUnprocessableEntity)
	h.renderSektorsko(w, h.tmplSektObr, "sektorsko_form.html", data)
}

// vratiObrisanoSektorsko vraća upisano kao novo izvješće kad je ono koje se
// uređivalo u međuvremenu obrisano.
func (h *IzvjescaHandler) vratiObrisanoSektorsko(w http.ResponseWriter, r *http.Request, iz *models.SektorskoIzvjesce, izvjesca, zapisi []string) {
	data := h.sektorskoData(r)
	iz.ID = ""
	h.popuniSUnosom(r, &data, iz, izvjesca, zapisi)
	data.ErrorMessage = porukaObrisanogIzvjesca
	h.renderSektorsko(w, h.tmplSektObr, "sektorsko_form.html", data)
}

// popuniSUnosom puni obrazac onim što je osoba upisala i odabrala
func (h *IzvjescaHandler) popuniSUnosom(r *http.Request, data *SektorskoPageData, iz *models.SektorskoIzvjesce, izvjesca, zapisi []string) {
	uklj := map[string]bool{}
	for _, id := range izvjesca {
		uklj[id] = true
	}
	h.popuniObrazacSektorskog(r, data, iz, uklj)
	data.UkljuceniZapisi = map[string]bool{}
	for _, id := range zapisi {
		data.UkljuceniZapisi[id] = true
	}
}

// porukaSpremanjaSektorskog kaže što je spremanje napravilo. Izmjena
// izvješća koje je već bilo predano vraća ga u nacrt, pa se predaje ponovno;
// predano izvješće spremljeno bez promjene ostaje predano.
func porukaSpremanjaSektorskog(iz *models.SektorskoIzvjesce, predano bool) string {
	switch {
	case iz.Predano():
		return "Izvješće sektora nije mijenjano i ostaje predano Glavnom centru."
	case predano && iz.BiloPredano():
		return "Izvješće sektora je ponovno predano Glavnom centru."
	case predano:
		return "Izvješće sektora je predano Glavnom centru."
	case iz.BiloPredano():
		return "Izmjena je spremljena; izvješće je sada nacrt i treba ga ponovo predati Glavnom centru."
	}
	return "Izvješće sektora je spremljeno kao nacrt."
}

// HandleSektorskoPredaj označava izvješće predanim
func (h *IzvjescaHandler) HandleSektorskoPredaj(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	id := r.PathValue("id")
	if err := h.svc().PredajSektorsko(r.Context(), data.CurrentUser, data.Permissions, id); err != nil {
		redirectWith(w, r, "/sektorsko-izvjesce/"+id, "error", err.Error())
		return
	}
	iz, _ := h.svc().GetSektorsko(r.Context(), id)
	redirectWith(w, r, "/sektorsko-izvjesce/"+id, "success", porukaPredajeSektorskog(iz))
}

// porukaPredajeSektorskog kaže je li izvješće predano prvi put ili ponovno,
// nakon izmjene ili povučene predaje; nil je predano kao i prije
func porukaPredajeSektorskog(iz *models.SektorskoIzvjesce) string {
	if iz != nil && iz.PonovnoPredano() {
		return "Izvješće sektora je ponovno predano Glavnom centru."
	}
	return "Izvješće sektora je predano Glavnom centru."
}

// HandleSektorskoPovuci vraća predano izvješće u nacrt
func (h *IzvjescaHandler) HandleSektorskoPovuci(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	id := r.PathValue("id")
	if err := h.svc().PovuciPredajuSektorskog(r.Context(), data.CurrentUser, data.Permissions, id); err != nil {
		redirectWith(w, r, "/sektorsko-izvjesce/"+id, "error", err.Error())
		return
	}
	redirectWith(w, r, "/sektorsko-izvjesce/"+id, "success", "Predaja je povučena; izvješće sektora je nacrt i treba ga ponovo predati Glavnom centru.")
}

// HandleSektorskoObrisi arhivira izvješće
func (h *IzvjescaHandler) HandleSektorskoObrisi(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)
	id := r.PathValue("id")
	if err := h.svc().ObrisiSektorsko(r.Context(), data.CurrentUser, data.Permissions, id); err != nil {
		redirectWith(w, r, "/sektorsko-izvjesce/"+id, "error", err.Error())
		return
	}
	redirectWith(w, r, "/izvjesca", "success", "Izvješće sektora je obrisano; u povijesti izmjena ostaje arhivirano.")
}

// IzvoziSektorsko piše izvješće sektora kao .xlsx
func (h *IzvjescaHandler) IzvoziSektorsko(w http.ResponseWriter, r *http.Request) {
	data := h.sektorskoData(r)
	iz, ok := h.ucitajSektorsko(w, r, &data)
	if !ok {
		return
	}
	z := ZaglavljeIzvoza{Organizacija: models.Terms().OrgName, Datum: time.Now().In(models.Zagreb)}
	if h.zaglavlje != nil {
		z = h.zaglavlje(iz.Sektor)
	}
	posaljiXLSX(w, "dnevno-izvjesce-sektor-"+iz.Sektor+"-"+iz.Dan.Format("2006-01-02")+".xlsx", KnjigaSektorskog(iz, z))
}
