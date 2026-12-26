package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
	webassets "gocop/web"
)

// GreskaZahtjevaPageData su podaci stranice za 413 (prevelik zahtjev) i 400
// (nečitljiv obrazac) kad je zahtjev došao iz obrasca u pregledniku.
type GreskaZahtjevaPageData struct {
	CurrentUser    *models.User
	Permissions    *models.UserPermissions
	Naslov         string
	Poruka         string
	Napomena       string
	NatragURL      string
	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

// obrazacUPregledniku javlja je li zahtjev poslan iz HTML obrasca u pregledniku
// (navigacijski POST), a ne iz skripte (fetch/XHR), alata ili razmjene.
func obrazacUPregledniku(r *http.Request) bool {
	if r == nil || jsonTijelo(r) {
		return false
	}
	if strings.EqualFold(r.Header.Get("X-Requested-With"), "XMLHttpRequest") {
		return false
	}
	return zeliStranicu(r)
}

var (
	zadaniGreskaJednom sync.Once
	zadaniGreskaTmpl   *template.Template
)

func zadaniPredlozakGreske() *template.Template {
	zadaniGreskaJednom.Do(func() {
		templatesFS, err := fs.Sub(webassets.Files, "templates")
		if err != nil {
			return
		}
		t, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("greska_zahtjeva.html")...)
		if err == nil {
			zadaniGreskaTmpl = t
		}
	})
	return zadaniGreskaTmpl
}

func (s *Server) predlozakGreske() *template.Template {
	if s != nil && s.templates != nil {
		if t := s.templates["greska_zahtjeva.html"]; t != nil {
			return t
		}
	}
	return zadaniPredlozakGreske()
}

func sesijaIzKolacica(r *http.Request) (uuid.UUID, bool) {
	cookie, err := r.Cookie(imeKolacicaSesije)
	if err != nil {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(cookie.Value)
	return id, err == nil
}

func (s *Server) vidljivostKorisnika(ctx context.Context, view *service.SessionView) models.Visibility {
	if s.moduleService != nil {
		if v, err := s.moduleService.Visibility(ctx, view.User, view.Perms); err == nil {
			return v
		}
	}
	return models.Visibility{}
}

// kontekstIzKolacica puni prijavu i vidljivost modula iz sesijskog kolačića
// kad zahtjev još nije prošao authMiddleware (npr. 413 u sloju rokova), da
// stranica greške nosi izbornik prijavljene osobe.
func (s *Server) kontekstIzKolacica(r *http.Request) *http.Request {
	if s == nil || s.authService == nil || r.Context().Value(contextKeyUser) != nil {
		return r
	}
	sessionID, ok := sesijaIzKolacica(r)
	if !ok {
		return r
	}
	view, err := s.authService.AuthenticateSessionView(sessionID)
	if err != nil || view == nil || view.User == nil {
		return r
	}
	visible := s.vidljivostKorisnika(r.Context(), view)
	return r.WithContext(kontekstPrijave(r.Context(), view, visible, s.upisiTudjimOcima(r, view), sessionID))
}

// posaljiGreskuZahtjeva šalje punu stranicu programa s izbornikom, porukom i
// sigurnom poveznicom natrag kad zahtjev dolazi iz obrasca u pregledniku, a
// običan tekst skripti, alatu i razmjeni. Status ostaje zadan (413 ili 400).
func posaljiGreskuZahtjeva(w http.ResponseWriter, r *http.Request, t *template.Template, status int, naslov, poruka, napomena, zadanoNatrag string) {
	if !obrazacUPregledniku(r) {
		http.Error(w, poruka, status)
		return
	}
	if t == nil {
		t = zadaniPredlozakGreske()
	}
	if t == nil {
		http.Error(w, poruka, status)
		return
	}
	data := GreskaZahtjevaPageData{
		Naslov:       naslov,
		Poruka:       poruka,
		Napomena:     napomena,
		NatragURL:    sigurnaPovratnaAdresa(r, povratnaPutanja(zadanoNatrag, "")),
		ActiveNav:    "greska",
		ViewAsBanner: viewBanner(r),
	}
	data.CurrentUser, _ = r.Context().Value(contextKeyUser).(*models.User)
	data.Permissions, _ = r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "base.html", data); err != nil {
		log.Printf("stranica greške (%d %s): %v", status, r.URL.Path, err)
		http.Error(w, poruka, status)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := buf.WriteTo(w); err != nil {
		log.Printf("slanje stranice greške (%d %s): %v", status, r.URL.Path, err)
	}
}

// odgovorNeispravnogObrasca odgovara na nečitljiv ili prevelik obrazac:
// zahtjevu iz preglednika vraća stranicu programa sa statusom 400 ili 413, a
// skripti i API klijentu običan tekst kao dosad.
func odgovorNeispravnogObrasca(w http.ResponseWriter, r *http.Request, err error, zadanoNatrag string) {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		w.Header().Set("Connection", "close")
		poruka := fmt.Sprintf("Zahtjev je prevelik: najviše %s.", opisVelicine(mbe.Limit))
		posaljiGreskuZahtjeva(w, r, nil, http.StatusRequestEntityTooLarge,
			"Datoteka ili obrazac je prevelik", poruka, "Odaberi manju datoteku ili smanji unos pa pokušaj ponovno.", zadanoNatrag)
		return
	}
	if !obrazacUPregledniku(r) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	log.Printf("nečitljiv obrazac (%s): %v", r.URL.Path, err)
	posaljiGreskuZahtjeva(w, r, nil, http.StatusBadRequest,
		"Obrazac se ne da pročitati", porukaZaObrazac(err), "Vrati se na obrazac i pokušaj ponovno.", zadanoNatrag)
}

func porukaZaObrazac(err error) string {
	s := strings.TrimSpace(err.Error())
	if s == "Neispravan identifikator letve" || s == "Šifra vodnog tijela je obavezna" {
		return s + "."
	}
	return "Podaci iz obrasca nisu stigli u čitljivom obliku."
}

// granicaDatoteke vraća najveću dopuštenu veličinu datoteke (u bajtovima) za
// POST rutu iz pravilaRuta. Broj stoji na jednom mjestu (pravilaRuta) i
// predlošci ga čitaju ovom funkcijom.
func granicaDatoteke(put string) int64 {
	put, _, _ = strings.Cut(put, "?")
	put, _, _ = strings.Cut(put, "#")
	if p, ok := pravilaRuta["POST "+put]; ok {
		return bajtovaDatoteke(p)
	}
	for uzorak, p := range pravilaRuta {
		if uzorakOdgovaraPutu(uzorak, "POST "+put) {
			return bajtovaDatoteke(p)
		}
	}
	return najveceTijelo
}

func bajtovaDatoteke(p pravilo) int64 {
	if p.datoteka > 0 {
		return p.datoteka
	}
	if p.tijelo > 0 {
		return p.tijelo
	}
	return najveceTijelo
}

func segmentOdgovara(u, s string) bool {
	if strings.HasPrefix(u, "{") && strings.HasSuffix(u, "}") {
		return s != ""
	}
	return u == s
}

func uzorakOdgovaraPutu(uzorak, trazeno string) bool {
	if !strings.HasPrefix(uzorak, "POST ") || !strings.Contains(uzorak, "{") {
		return false
	}
	a := strings.Split(strings.TrimPrefix(uzorak, "POST "), "/")
	b := strings.Split(strings.TrimPrefix(trazeno, "POST "), "/")
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !segmentOdgovara(a[i], b[i]) {
			return false
		}
	}
	return true
}
