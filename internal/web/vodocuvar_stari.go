package web

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Stari listovi vodočuvara kojem je zaduženje prestalo: koje su mu stranice
// dnevnika otvorene i kamo ide poslije predaje. Koji su to listovi zna
// VodocuvarService.StariListovi, koji isto provjerava i pri svakom čitanju i
// spremanju.

// otvaraStariList javlja otvara li osoba bez zaduženja svoj stari nepredani
// list: sam list, njegov PDF i fotografije ili spremanje. Koji se list sprema
// piše u obrascu, pa dan provjerava servis.
func (s *Server) otvaraStariList(r *http.Request, u *models.User) bool {
	if s.vodocuvar == nil {
		return false
	}
	if r.Method == http.MethodPost && r.URL.Path == "/vodocuvar/spremi" {
		return s.vodocuvar.PokusajStarog(r.Context(), u, danIzObrasca(r.FormValue("datum")))
	}
	ostatak, ima := strings.CutPrefix(r.URL.Path, "/vodocuvar/")
	id, dio, _ := strings.Cut(ostatak, "/")
	if !ima || !readOnlyRequest(r) || dio != "" && dio != "list.pdf" && !strings.HasPrefix(dio, "prilog/") {
		return false
	}
	return s.vodocuvar.SmijeStari(r.Context(), u, id)
}

// sakrivenDnevnik javlja je li administrator računu izričito sakrio modul u
// kojem je dnevnik; kad se to ne da pročitati, uzima se da jest
func (s *Server) sakrivenDnevnik(ctx context.Context, userID string) bool {
	o, err := s.moduleService.UserOverride(ctx, userID)
	return err != nil || o != nil && slices.Contains(o.Hidden, models.ModuleJournals)
}

// pristupListu je pristup za jedan list: otvara ga i tko u dnevnik više ne
// gleda, ako mu je to stari nepredani list
func (h *VodocuvarHandler) pristupListu(w http.ResponseWriter, r *http.Request, s *service.VodocuvarService, u *models.User) bool {
	return !u.VidiVodocuvarskiDnevnik() && s.SmijeStari(r.Context(), u, r.PathValue("id")) || h.pristup(w, u)
}

// otvaraPredani javlja može li osoba otvoriti svoj list i kad je predan: vodi
// dnevnik, ili ga gleda po drugoj dužnosti, a modul joj je uključen
func otvaraPredani(r *http.Request, u *models.User) bool {
	moduli, _ := r.Context().Value(contextKeyModules).(models.Visibility)
	return service.VodiDnevnik(u) || u.VidiVodocuvarskiDnevnik() && moduli.Sees(models.ModuleJournals)
}

// poslijePredaje je stranica na koju se ide kad je list predan: sam list, a
// kome je bio otvoren samo dok nije predan, Naslovna
func poslijePredaje(r *http.Request, u *models.User, l *models.VodocuvarskiList) string {
	if otvaraPredani(r, u) {
		return "/vodocuvar/" + l.ID
	}
	return "/"
}

// porukaPredajeBezPDF kaže da PDF predanog lista nije nastao. Tko list više ne
// otvara, ne može ga sam potpisati ponovno, pa se javlja rukovoditelju.
func porukaPredajeBezPDF(r *http.Request, u *models.User) string {
	if otvaraPredani(r, u) {
		return porukaBezPDF
	}
	return "List je predan, ali njegov potpisani PDF nije nastao, a predan list više ne možeš otvoriti. Javi rukovoditelju da ga ovjeri bez tvojeg potpisa."
}
