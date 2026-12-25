package web

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/posta"
	"gocop/internal/repository"
	"gocop/internal/service"
)

func TestHandlePosaljiPismoOdbijaPrazanINecitljivPrivitak(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "posta_privitak.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	rec := ledger.New(baza, "cop-primjerovo")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	sections := service.NewSectionService(sectionRepo, service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	episodes := service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo)
	aktiRepo := repository.NewAktiRepository(baza, rec)
	akti := service.NewAktService(aktiRepo, stationRepo, sectionRepo, repository.NewTerritoryRepository(baza, rec), readingRepo, users, episodes, "cop-primjerovo")
	stations := service.NewStationService(stationRepo, sections, service.NewSSEBroker())

	ctx := context.Background()
	u := &models.User{ID: uuid.New(), Username: "iproba", FullName: "Ivo Proba", Email: "ivo.proba@primjer.hr", PasswordHash: "sazetak", IsActive: true}
	if err := userRepo.CreateUser(u, nil); err != nil {
		t.Fatal(err)
	}
	perms := &models.UserPermissions{User: *u, IsGlobalAdmin: true}

	_, kljuc, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	akti.SetKljuc(kljuc)
	srv, err := posta.PokreniProbniEWS("primjer\\ivo.proba", "Tajna-1")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Zatvori()
	pp := srv.Postavke()
	pp.Domena = "primjer"
	akti.SetPosta(pp)
	if err := akti.SpremiPostu(ctx, perms, pp); err != nil {
		t.Fatal(err)
	}
	if _, err := akti.SpremiRacunPoste(ctx, u, "ivo.proba@primjer.hr", "Tajna-1"); err != nil {
		t.Fatal(err)
	}

	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations, nil, nil, nil, nil)
	h.SetSanducic(nil, nil, predlozakStranice(t, "posta_novo.html"))

	zovi := func(r *http.Request) *httptest.ResponseRecorder {
		c := context.WithValue(r.Context(), contextKeyUser, u)
		c = context.WithValue(c, contextKeyPerms, perms)
		w := httptest.NewRecorder()
		h.HandlePosaljiPismo(w, r.WithContext(c))
		return w
	}

	// 1. Prazna datoteka kao privitak ne smije poslati pismo bez nje.
	var tijelo bytes.Buffer
	mw := multipart.NewWriter(&tijelo)
	for k, v := range map[string]string{
		"za":      "ana.proba@primjer.hr",
		"predmet": "Probni predmet",
		"tekst":   "Tekst probnog pisma",
	} {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := mw.CreateFormFile("privitak", "prazna.txt"); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	reqPrazna := httptest.NewRequest(http.MethodPost, "/posta/novo", &tijelo)
	reqPrazna.Header.Set("Content-Type", mw.FormDataContentType())
	wPrazna := zovi(reqPrazna)
	if wPrazna.Code != http.StatusUnprocessableEntity {
		t.Fatalf("prazan privitak: status %d (location %q), očekivano 422", wPrazna.Code, wPrazna.Header().Get("Location"))
	}
	bodyPrazna := wPrazna.Body.String()
	for _, mora := range []string{"prazna.txt", "ana.proba@primjer.hr", "Probni predmet", "Tekst probnog pisma"} {
		if !strings.Contains(bodyPrazna, mora) {
			t.Errorf("prazan privitak: vraćeni obrazac nema %q", mora)
		}
	}

	// 2. Privitak koji se ne da otvoriti ne smije se tiho preskočiti.
	reqNecitljiv := httptest.NewRequest(http.MethodPost, "/posta/novo", nil)
	reqNecitljiv.Header.Set("Content-Type", "multipart/form-data; boundary=proba")
	reqNecitljiv.MultipartForm = &multipart.Form{
		Value: map[string][]string{
			"za":      {"pero.proba@primjer.hr"},
			"predmet": {"Drugi probni predmet"},
			"tekst":   {"Drugi tekst pisma"},
		},
		File: map[string][]*multipart.FileHeader{
			"privitak": {{Filename: "necitljiva.pdf"}},
		},
	}
	reqNecitljiv.PostForm = reqNecitljiv.MultipartForm.Value
	reqNecitljiv.Form = reqNecitljiv.MultipartForm.Value
	wNecitljiv := zovi(reqNecitljiv)
	if wNecitljiv.Code != http.StatusUnprocessableEntity {
		t.Fatalf("nečitljiv privitak: status %d (location %q), očekivano 422", wNecitljiv.Code, wNecitljiv.Header().Get("Location"))
	}
	bodyNecitljiv := wNecitljiv.Body.String()
	for _, mora := range []string{"necitljiva.pdf", "pero.proba@primjer.hr", "Drugi probni predmet", "Drugi tekst pisma"} {
		if !strings.Contains(bodyNecitljiv, mora) {
			t.Errorf("nečitljiv privitak: vraćeni obrazac nema %q", mora)
		}
	}
	if strings.Contains(bodyNecitljiv, "no such file") {
		t.Errorf("poruka ne smije curiti tehničku grešku sustava")
	}

	// Nijedno pismo nije smjelo biti poslano.
	if len(srv.Poruke()) != 0 {
		t.Errorf("poslano %d pisama, očekivano 0", len(srv.Poruke()))
	}
}
