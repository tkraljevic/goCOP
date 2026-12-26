package web

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/obracun"
	"gocop/internal/service"
)

// Plan dežurstava stoji uz dnevnik COP-a: uprava centra ga slaže, dežurni ga
// vidi, a poslije obrane isti zapisi daju obračun sati po osobi.

// ShowDezurstva prikazuje plan dežurstava dnevnika COP-a: popis, obrazac za
// upravu centra, i put do obračuna
func (h *JournalsHandler) ShowDezurstva(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	if j.CentarSektor == "" {
		http.Error(w, "plan dežurstava vodi se uz dnevnik COP-a", http.StatusNotFound)
		return
	}
	data := h.pageData(r)
	data.Journal, data.Area = j, area
	h.fillRights(&data)
	if !h.journals.VidiPlanDezurstava(data.Permissions, data.Opseg, j) {
		http.Error(w, porukaPlanDrugogSektora, http.StatusForbidden)
		return
	}
	data.Dezurstva, _ = h.journals.Dezurstva(r.Context(), j.ID)
	// najnovije dežurstvo prvo, kao na crtežu; repozitorij slaže po početku
	slices.Reverse(data.Dezurstva)
	data.OpisiRada = models.OpisiRada
	data.Areas, _ = h.users.ListAreas(j.CentarSektor)
	h.zaglavljeCOP(r.Context(), &data, j, area, "plan")
	data.Osobe = h.osobeZaPlan(data, j)
	h.render(w, h.tmplDezurstva, "dnevnik_dezurstva.html", data)
}

// osobeZaPlan su osobe koje obrazac plana nudi. Uprava bira bilo koga iz
// sektora, ali program najprije ponudi nju samu — najčešće upisuje sebe;
// ostali upisuju samo sebe.
func (h *JournalsHandler) osobeZaPlan(data JournalPageData, j *models.Journal) []models.User {
	ja := data.CurrentUser
	if !data.UpravaCentra {
		if data.MozeSebe && ja != nil {
			return []models.User{*ja}
		}
		return nil
	}
	osobe, _ := h.users.ListUsers(j.CentarSektor, 0, "", "", "") // bez imenika uprava upisuje bar sebe
	if ja == nil || slices.ContainsFunc(osobe, func(o models.User) bool { return o.ID == ja.ID }) {
		return osobe
	}
	return append([]models.User{*ja}, osobe...)
}

// porukaPlanDrugogSektora: plan dežurstava vide samo sektor centra, uprava
// organizacije i globalni administrator
const porukaPlanDrugogSektora = "Plan dežurstava ovog centra vide uprava i djelatnici njegova sektora, uprava organizacije i globalni administrator."

// HandleSaveDezurstvo upisuje ili mijenja dežurstvo iz obrasca na planu
func (h *JournalsHandler) HandleSaveDezurstvo(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	back := "/dnevnici/" + j.ID + "/dezurstva"
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, back, "error", "Neispravan zahtjev")
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	d := models.Dezurstvo{ID: f("id"), UserID: f("user_id"), Opis: f("opis"), Napomena: r.FormValue("napomena"), RazlogIspravka: f("razlog")}
	// Za koga: broj područja, ili prazno za cijeli sektor
	if n, err := strconv.Atoi(f("podrucje")); err == nil && n > 0 {
		d.Podrucje = &n
	}
	// Ime se uzima iz imenika u trenutku upisa i ostaje uz zapis
	if id, err := uuid.Parse(d.UserID); err == nil {
		if osoba, _ := h.users.GetUserByID(id); osoba != nil {
			d.UserName = osoba.FullName
		}
	}
	var err error
	if d.Od, err = time.ParseInLocation("2006-01-02 15:04", f("od_date")+" "+f("od_time"), models.Zagreb); err != nil {
		redirectWith(w, r, back, "error", "Upiši dan i sat početka")
		return
	}
	doDan := f("do_date")
	if doDan == "" {
		doDan = f("od_date")
	}
	if d.Do, err = time.ParseInLocation("2006-01-02 15:04", doDan+" "+f("do_time"), models.Zagreb); err != nil {
		redirectWith(w, r, back, "error", "Upiši sat kraja")
		return
	}
	if err := h.journals.SpremiDezurstvo(r.Context(), u, perms, h.opseg(j, area), j, &d); err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	redirectWith(w, r, back, "success", "Dežurstvo je upisano u plan.")
}

// HandleMakniDezurstvo miče dežurstvo iz plana
func (h *JournalsHandler) HandleMakniDezurstvo(w http.ResponseWriter, r *http.Request) {
	j, _, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	back := "/dnevnici/" + j.ID + "/dezurstva"
	if err := h.journals.MakniDezurstvo(r.Context(), u, perms, j, r.PathValue("dez"), r.FormValue("razlog")); err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	redirectWith(w, r, back, "success", "Dežurstvo je maknuto iz plana.")
}

// HandlePotvrdiDezurstvo: uprava centra provjerila je upis i potvrđuje ga
func (h *JournalsHandler) HandlePotvrdiDezurstvo(w http.ResponseWriter, r *http.Request) {
	j, _, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	back := "/dnevnici/" + j.ID + "/dezurstva"
	if err := h.journals.PotvrdiDezurstvo(r.Context(), u, perms, j, r.PathValue("dez"), r.FormValue("razlog")); err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	redirectWith(w, r, back, "success", "Dežurstvo je potvrđeno.")
}

// HandleIspraviOpisDezurstva: uprava centra mijenja opis rada dežurstva;
// isti opis ne mijenja ništa, i poruka to kaže
func (h *JournalsHandler) HandleIspraviOpisDezurstva(w http.ResponseWriter, r *http.Request) {
	j, _, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	back := "/dnevnici/" + j.ID + "/dezurstva"
	promijenjeno, err := h.journals.IspraviOpisDezurstva(r.Context(), u, perms, j, r.PathValue("dez"), strings.TrimSpace(r.FormValue("opis")), r.FormValue("razlog"))
	if err != nil {
		redirectWith(w, r, back, "error", err.Error())
		return
	}
	poruka := "Opis rada je ispravljen; dežurstvo čeka potvrdu."
	if j.Ovjeren() {
		poruka = "Opis rada je ispravljen, a razlog je zapisan uz dežurstvo."
	}
	if !promijenjeno {
		poruka = "Opis rada je već takav; ništa nije promijenjeno."
	}
	redirectWith(w, r, back, "success", poruka)
}

// Poruke kad osoba ne smije vidjeti obračun sati ili tuđi IORS
// (JournalService.VidiObracun, VidiIORS)
const (
	porukaObracuna = "Obračun sati vidi voditelj ili zamjenik centra. Svoje sate vidiš na stranici Profil."
	porukaIORS     = "Izvješće o satima vidi voditelj ili zamjenik centra, i osoba sama."
)

// ShowObracun prikazuje sate po osobi za razdoblje; zadano je cijelo
// trajanje dnevnika, a razdoblje se sužava upitom od/do (dan uključivo)
func (h *JournalsHandler) ShowObracun(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	data := h.pageData(r)
	data.Journal, data.Area = j, area
	h.fillRights(&data)
	if !h.journals.VidiObracun(data.Permissions, j) {
		http.Error(w, porukaObracuna, http.StatusForbidden)
		return
	}
	h.zaglavljeCOP(r.Context(), &data, j, area, "obracun")
	od, do := h.razdobljeObracuna(r, j)
	data.From, data.To = od.Format("2006-01-02"), do.AddDate(0, 0, -1).Format("2006-01-02")
	var err error
	if data.Obracun, data.RadnoVrijeme, _, err = h.izracunajObracun(r.Context(), j, od, do); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.render(w, h.tmplObracun, "dnevnik_obracun.html", data)
}

// ucitajPostavkeObracuna čita radno vrijeme, kalendar i koeficijente iz baze;
// kad se nešto ne da pročitati, vraća grešku bez pada na zadane vrijednosti
func (h *JournalsHandler) ucitajPostavkeObracuna(ctx context.Context) (obracun.RadnoVrijeme, obracun.Kalendar, obracun.Koeficijenti, error) {
	postavke := h.postavkeObracuna()
	rv, err := postavke.RadnoVrijeme(ctx)
	if err != nil {
		return obracun.RadnoVrijeme{}, nil, nil, err
	}
	kal, err := postavke.Kalendar(ctx)
	if err != nil {
		return obracun.RadnoVrijeme{}, nil, nil, err
	}
	koef, err := postavke.Koeficijenti(ctx)
	if err != nil {
		return obracun.RadnoVrijeme{}, nil, nil, err
	}
	return rv, kal, koef, nil
}

// izracunajObracun učitava postavke obračuna i računa skupni obračun za razdoblje
func (h *JournalsHandler) izracunajObracun(ctx context.Context, j *models.Journal, od, do time.Time) (service.Obracun, obracun.RadnoVrijeme, obracun.Koeficijenti, error) {
	rv, kal, koef, err := h.ucitajPostavkeObracuna(ctx)
	if err != nil {
		return service.Obracun{}, rv, nil, err
	}
	obr, err := h.journals.Obracun(ctx, j, od, do, kal, koef, h.naziviPodrucja(j.CentarSektor))
	return obr, rv, koef, err
}

// izracunajIORS učitava postavke obračuna i računa IORS jedne osobe za razdoblje
func (h *JournalsHandler) izracunajIORS(ctx context.Context, j *models.Journal, userID string, od, do time.Time) (service.IORS, obracun.RadnoVrijeme, obracun.Koeficijenti, error) {
	rv, kal, koef, err := h.ucitajPostavkeObracuna(ctx)
	if err != nil {
		return service.IORS{}, rv, nil, err
	}
	iors, err := h.journals.ObracunOsobe(ctx, j, userID, od, do, kal, koef, h.naziviPodrucja(j.CentarSektor))
	return iors, rv, koef, err
}

// razdobljeObracuna: zadano od početka dnevnika do kraja plana; ?od i ?do
// (dan uključivo) ga sužavaju
func (h *JournalsHandler) razdobljeObracuna(r *http.Request, j *models.Journal) (od, do time.Time) {
	od = time.Date(1900, 1, 1, 0, 0, 0, 0, models.Zagreb)
	if j.StartedAt != nil {
		od = j.StartedAt.In(models.Zagreb)
	}
	do = time.Now().In(models.Zagreb).AddDate(0, 0, 1)
	if dez, err := h.journals.Dezurstva(r.Context(), j.ID); err == nil {
		for _, d := range dez {
			if kraj := d.Do.In(models.Zagreb).AddDate(0, 0, 1); kraj.After(do) {
				do = time.Date(kraj.Year(), kraj.Month(), kraj.Day(), 0, 0, 0, 0, models.Zagreb)
			}
		}
	}
	if j.EndedAt != nil {
		do = j.EndedAt.In(models.Zagreb).AddDate(0, 0, 1)
	}
	if t, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("od"), models.Zagreb); err == nil {
		od = t
	}
	if t, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("do"), models.Zagreb); err == nil {
		do = t.AddDate(0, 0, 1)
	}
	return od, do
}

// ShowIORS prikazuje izvješće o radnim satima jedne osobe — ono što obrazac
// IORS traži po djelatniku. Vidi ga tko vidi obračun, i osoba sama.
func (h *JournalsHandler) ShowIORS(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	data := h.pageData(r)
	data.Journal, data.Area = j, area
	h.fillRights(&data)
	userID := r.PathValue("user")
	if !h.journals.VidiIORS(data.CurrentUser, data.Permissions, j, userID) {
		http.Error(w, porukaIORS, http.StatusForbidden)
		return
	}
	data.UpravaCentra = h.journals.UpravaCentra(data.Permissions, j)
	od, do := h.razdobljeObracuna(r, j)
	postaviRazdobljeIORS(&data, od, do)
	var err error
	if data.IORS, data.RadnoVrijeme, _, err = h.izracunajIORS(r.Context(), j, userID, od, do); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if data.IORS.UserName == "" {
		if id, err := uuid.Parse(userID); err == nil {
			if osoba, _ := h.users.GetUserByID(id); osoba != nil {
				data.IORS.UserName = osoba.FullName
			}
		}
	}
	data.Razredi = obracun.Razredi
	h.render(w, h.tmplIORS, "dnevnik_iors.html", data)
}

func postaviRazdobljeIORS(data *JournalPageData, od, do time.Time) {
	data.From, data.To = od.Format("2006-01-02"), do.AddDate(0, 0, -1).Format("2006-01-02")
	if !do.After(od) {
		data.ErrorMessage = "Dan „Od” je poslije dana „Do”: provjeri razdoblje."
	}
}

// HandlePreuzmiDezurstvo: operater dolaskom preuzima dežurstvo
func (h *JournalsHandler) HandlePreuzmiDezurstvo(w http.ResponseWriter, r *http.Request) {
	j, area, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	if err := h.journals.PreuzmiDezurstvo(r.Context(), u, perms, h.opseg(j, area), j); err != nil {
		redirectWith(w, r, "/dnevnici/"+j.ID, "error", err.Error())
		return
	}
	redirectWith(w, r, "/dnevnici/"+j.ID+"#kraj", "success", "Dežurstvo je preuzeto.")
}

// HandlePredajDezurstvo: operater odlaskom predaje dežurstvo
func (h *JournalsHandler) HandlePredajDezurstvo(w http.ResponseWriter, r *http.Request) {
	j, _, ok := h.loadJournal(w, r)
	if !ok {
		return
	}
	u, perms := h.base(r)
	if err := h.journals.PredajDezurstvo(r.Context(), u, perms, j); err != nil {
		redirectWith(w, r, "/dnevnici/"+j.ID, "error", err.Error())
		return
	}
	redirectWith(w, r, "/dnevnici/"+j.ID+"#kraj", "success", "Dežurstvo je predano; razmak je u planu dežurstava.")
}
