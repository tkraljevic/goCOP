package web

import (
	"net/http"

	"gocop/internal/service"
)

// SetPropisi spaja propise (Dokumenti › Propisi)
func (s *Server) SetPropisi(p *service.PropisiService) { s.propisi = p }

// rutePropisa su rute Dokumenti › Propisi. Propise čita svaki prijavljeni
// (Odluke (25. 11. 2026.), O2), pa /propisi nije u modulePaths: vodočuvar
// čita svoj pravilnik i bez modula Dokumenti. Učitava, dopunjuje i uklanja
// ih samo globalni administrator (samoAdmin), kao i pročišćeni tekst
// (slaganje, Odluke 29. 11. 2026.); doslovni segmenti (ucitaj,
// dodaj-izmjenu, izmjene, stanja, pdf, slaganje, ukloni) određeniji su od
// {propis} i {dio}, pa se rute ne sudaraju.
func (s *Server) rutePropisa() {
	h := NewPropisiHandler(func() *service.PropisiService { return s.propisi },
		s.templates["propisi.html"], s.templates["propis.html"], s.templates["propis_izmjena.html"], s.templates["propisi_stanja.html"])
	s.mux.Handle("GET /propisi", s.authMiddleware(http.HandlerFunc(h.Popis)))
	s.mux.Handle("GET /propisi/{propis}", s.authMiddleware(http.HandlerFunc(h.Propis)))
	s.mux.Handle("GET /propisi/{propis}/{dio}", s.authMiddleware(http.HandlerFunc(h.Dio)))
	s.mux.Handle("GET /propisi/{propis}/izmjene/{izmjena}", s.authMiddleware(http.HandlerFunc(h.Izmjena)))
	s.mux.Handle("GET /propisi/{propis}/stanja", s.authMiddleware(http.HandlerFunc(h.Stanja)))
	s.mux.Handle("GET /propisi/{propis}/pdf", s.authMiddleware(http.HandlerFunc(h.PDF)))

	u := NewPropisiUcitajHandler(h, s.templates["propisi_ucitaj.html"], s.templates["propisi_provjera.html"], s.templates["propisi_provjera_izmjene.html"])
	s.mux.Handle("GET /propisi/ucitaj", s.samoAdmin(http.HandlerFunc(u.ObrazacUcitaj)))
	s.mux.Handle("POST /propisi/ucitaj", s.samoAdmin(http.HandlerFunc(u.Ucitaj)))
	s.mux.Handle("GET /propisi/ucitaj/provjera", s.samoAdmin(http.HandlerFunc(u.Provjera)))
	s.mux.Handle("POST /propisi/ucitaj/spremi", s.samoAdmin(http.HandlerFunc(u.SpremiPropis)))
	s.mux.Handle("GET /propisi/{propis}/dodaj-izmjenu", s.samoAdmin(http.HandlerFunc(u.ObrazacIzmjene)))
	s.mux.Handle("POST /propisi/{propis}/dodaj-izmjenu", s.samoAdmin(http.HandlerFunc(u.UcitajIzmjenu)))
	s.mux.Handle("GET /propisi/{propis}/dodaj-izmjenu/provjera", s.samoAdmin(http.HandlerFunc(u.ProvjeraIzmjene)))
	s.mux.Handle("POST /propisi/{propis}/dodaj-izmjenu/spremi", s.samoAdmin(http.HandlerFunc(u.SpremiIzmjenu)))
	s.mux.Handle("POST /propisi/{propis}/ukloni", s.samoAdmin(http.HandlerFunc(u.UkloniPropis)))
	s.mux.Handle("POST /propisi/{propis}/izmjene/{izmjena}/ukloni", s.samoAdmin(http.HandlerFunc(u.UkloniIzmjenu)))

	sl := NewPropisiSlaganjeHandler(h, s.templates[predlozakSlaganja], s.templates[predlozakIspravka])
	s.mux.Handle("GET /propisi/{propis}/slaganje", s.samoAdmin(http.HandlerFunc(sl.Slaganje)))
	s.mux.Handle("GET /propisi/{propis}/slaganje/{izmjena}", s.samoAdmin(http.HandlerFunc(sl.Slaganje)))
	s.mux.Handle("POST /propisi/{propis}/slaganje/{izmjena}/potvrdi", s.samoAdmin(http.HandlerFunc(sl.Potvrdi)))
	s.mux.Handle("GET /propisi/{propis}/slaganje/{izmjena}/ispravi", s.samoAdmin(http.HandlerFunc(sl.ObrazacIspravka)))
	s.mux.Handle("POST /propisi/{propis}/slaganje/{izmjena}/ispravi", s.samoAdmin(http.HandlerFunc(sl.Ispravi)))
}
