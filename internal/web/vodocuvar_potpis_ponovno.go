package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/pdfw"
	"gocop/internal/potpis"
	"gocop/internal/service"
)

// List se najprije upiše kao predan ili ovjeren, pa mu nastaje potpisani PDF.
// Kad PDF ne nastane, isti potpis dovršava gumb „Potpiši ponovno”.

const (
	razlogPredaje = "Predaja dnevnog lista,"
	razlogOvjere  = "Ovjera dnevnog lista,"

	potpisiPonovno  = " Na ovoj stranici pritisni „Potpiši ponovno”."
	porukaBezPDF    = "List je predan, ali njegov potpisani PDF nije nastao." + potpisiPonovno
	porukaBezOvjere = "List je ovjeren, ali ovjera nije upisana u njegov PDF." + potpisiPonovno
)

// zakljucajList čuva da PDF istog lista ne slažu dva zahtjeva odjednom; vraća
// otključavanje
func (h *VodocuvarHandler) zakljucajList(id string) func() {
	brava, _ := h.slazePDF.LoadOrStore(id, &sync.Mutex{})
	m := brava.(*sync.Mutex) //nolint:forcetypeassert // u mapi su samo brave
	m.Lock()
	return m.Unlock
}

// manjkaUIzvorniku javlja koji potpis lista nije dospio u PDF. Ovjera se
// traži u samom PDF-u: vrijeme zapisa ne kaže ništa kad je vodočuvar ovjeren
// list potpisao ponovno.
func manjkaUIzvorniku(l *models.VodocuvarskiList, iz *models.IzvornikLista) (predaja, ovjera bool) {
	switch {
	case l.Rekonstrukcija || !l.Predan() || iz.NijeOvdje():
		return false, false
	case iz == nil || len(iz.PDF) == 0:
		return true, l.Potvrden()
	}
	return false, l.Potvrden() && !pdfw.ImaRazlog(iz.PDF, razlogOvjere)
}

// errBezPredaje: ovjera bi nastala u PDF-u bez vodočuvarova potpisa, a on ga
// poslije više ne bi mogao dodati
var errBezPredaje = errors.New("vodočuvar se još nije potpisao u PDF-u. Pričekaj da pritisne „Potpiši ponovno” ili označi da ovjeravaš bez njegova potpisa.")

// smijeBezPredaje odbija ovjeru lista kojem PDF predaje nije nastao, osim kad
// je onaj tko ovjerava to izričito potvrdio
func smijeBezPredaje(r *http.Request, l *models.VodocuvarskiList, iz *models.IzvornikLista) error {
	if predaja, _ := manjkaUIzvorniku(l, iz); predaja && r.FormValue("bez_predaje") != "1" {
		return errBezPredaje
	}
	return nil
}

// provjeriPDFPredaje je smijeBezPredaje za list pred ovjerom
func provjeriPDFPredaje(ctx context.Context, r *http.Request, s *service.VodocuvarService, perms *models.UserPermissions, id string) error {
	l, err := s.Get(ctx, perms, id)
	if err != nil || l == nil || l.Potvrden() {
		return nil // odgovor daje ovjera
	}
	iz, err := s.Izvornik(ctx, perms, id)
	if err != nil {
		return nil // isto
	}
	return smijeBezPredaje(r, l, iz)
}

// potpisujePonovno javlja je li među potpisima koji manjkaju potpis te osobe.
// Tuđim očima se ne dovršava: simulirani potpis zauzeo bi mjesto pravoga.
func potpisujePonovno(ctx context.Context, u *models.User, l *models.VodocuvarskiList, predaja, ovjera bool) (svojuPredaju, svojuOvjeru bool) {
	if viewing, _ := ctx.Value(contextKeyViewing).(bool); viewing || u == nil {
		return false, false
	}
	id := u.ID.String()
	return predaja && l.UserID == id, ovjera && l.PotvrdioID == id
}

// potpisiListPonovno dovršava PDF lista koji pri predaji ili ovjeri nije
// nastao i vraća poruku za stranicu. Vrijeme predaje i ovjere na listu
// ostaje, a u potpis ulazi stvarni trenutak potpisivanja.
func (h *VodocuvarHandler) potpisiListPonovno(r *http.Request, s *service.VodocuvarService, perms *models.UserPermissions, u *models.User, id string) (string, error) {
	if viewing, _ := r.Context().Value(contextKeyViewing).(bool); viewing {
		return "", errors.New("List nije potpisan: dok gledaš tuđim očima, list se ne potpisuje ponovno.")
	}
	potpisnik, err := h.potpisnikZa(r, u, r.FormValue("lozinka"))
	if err != nil {
		return "", fmt.Errorf("List nije potpisan: %w", err)
	}
	ctx, gotovo := service.NakonUpisa(r.Context())
	defer gotovo()
	defer h.zakljucajList(id)()
	l, err := s.Get(ctx, perms, id)
	if err != nil || l == nil {
		return "", errors.New("List nije potpisan jer se nije dao otvoriti. Pokušaj ponovno; ako se ponovi, javi administratoru.")
	}
	iz, err := s.Izvornik(ctx, perms, id)
	if err != nil {
		log.Printf("vodočuvarski dnevnik: izvornik lista %s nije pročitan: %v", id, err)
		return "", errors.New("List nije potpisan: njegov PDF nije se dao pročitati. Pokušaj ponovno; ako se ponovi, javi administratoru.")
	}
	predaja, ovjera := manjkaUIzvorniku(l, iz)
	if poruka := svojPotpisStoji(u, l, predaja, ovjera); poruka != "" {
		return poruka, nil
	}
	if err := provjeriDopunu(r, u, l, iz); err != nil {
		return "", err
	}
	return h.dovrsiPotpis(ctx, s, perms, u, l, potpisnik, predaja, ovjera)
}

// svojPotpisStoji je odgovor kad ta osoba nema što dovršiti, npr. poslije
// ponovljenog slanja; prazno kad ima ili kad list nije njezin
func svojPotpisStoji(u *models.User, l *models.VodocuvarskiList, predaja, ovjera bool) string {
	switch {
	case !predaja && !ovjera:
		return "PDF ovog lista već postoji, pa ga ne trebaš ponovno potpisivati."
	case !predaja && l.UserID == u.ID.String() && l.PotvrdioID != l.UserID:
		return "Tvoj potpis je već u PDF-u. Još nedostaje ovjera, a nju potpisuje " + l.Potvrdio + "."
	}
	return ""
}

// provjeriDopunu traži potvrdu od onoga tko ovjeru dovršava prije vodočuvara
func provjeriDopunu(r *http.Request, u *models.User, l *models.VodocuvarskiList, iz *models.IzvornikLista) error {
	if l.UserID == u.ID.String() || l.PotvrdioID != u.ID.String() {
		return nil
	}
	if err := smijeBezPredaje(r, l, iz); err != nil {
		return fmt.Errorf("Ovjera nije upisana u PDF: %w", err)
	}
	return nil
}

// tkoManjka je osoba čiji potpis PDF-u lista prvi nedostaje
func tkoManjka(l *models.VodocuvarskiList, predaja bool) string {
	if predaja {
		return l.Ime
	}
	return l.Potvrdio
}

func (h *VodocuvarHandler) dovrsiPotpis(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions, u *models.User, l *models.VodocuvarskiList, p *potpis.Potpisnik, predaja, ovjera bool) (string, error) {
	svojuPredaju, svojuOvjeru := potpisujePonovno(ctx, u, l, predaja, ovjera)
	var err error
	var poruka string
	switch {
	case svojuPredaju:
		poruka, err = "List je potpisan i njegov PDF je spremljen.", h.izvornikPredaje(ctx, s, l, p, time.Now())
	case svojuOvjeru:
		poruka, err = "Ovjera je upisana u PDF lista.", h.izvornikOvjere(ctx, s, perms, l, p, time.Now())
	default:
		return "", fmt.Errorf("List nije potpisan: ponovno ga može potpisati samo %s.", tkoManjka(l, predaja))
	}
	if err != nil {
		log.Printf("vodočuvarski dnevnik: PDF lista %s nije nastao: %v", l.ID, err)
		return "", errors.New("List nije potpisan: PDF opet nije nastao. Pokušaj malo kasnije; ako se ponovi, javi administratoru.")
	}
	return poruka, nil
}
