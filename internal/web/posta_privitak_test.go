package web

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestHandlePosaljiPismoPrivitciPonovoSviOsimLoseg(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "posta_privitci_red.db"))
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
	u := &models.User{ID: uuid.New(), Username: "mproba", FullName: "Marko Proba", Email: "marko.proba@primjer.hr", PasswordHash: "sazetak", IsActive: true}
	if err := userRepo.CreateUser(u, nil); err != nil {
		t.Fatal(err)
	}
	perms := &models.UserPermissions{User: *u, IsGlobalAdmin: true}

	_, kljuc, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	akti.SetKljuc(kljuc)
	srv, err := posta.PokreniProbniEWS("primjer\\marko.proba", "Tajna-2")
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
	if _, err := akti.SpremiRacunPoste(ctx, u, "marko.proba@primjer.hr", "Tajna-2"); err != nil {
		t.Fatal(err)
	}

	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations, nil, nil, nil, nil)
	h.SetSanducic(nil, nil, predlozakStranice(t, "posta_novo.html"))

	var tijelo bytes.Buffer
	mw := multipart.NewWriter(&tijelo)
	for k, v := range map[string]string{
		"za":      "iva.proba@primjer.hr",
		"predmet": "Tri privitka",
		"tekst":   "Tekst uz tri privitka",
	} {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []struct {
		ime     string
		sadrzaj string
	}{
		{"prvi.txt", "sadržaj prvog"},
		{"srednji_prazan.txt", ""},
		{"treci.txt", "sadržaj trećeg"},
	} {
		fw, err := mw.CreateFormFile("privitak", d.ime)
		if err != nil {
			t.Fatal(err)
		}
		if d.sadrzaj != "" {
			if _, err := fw.Write([]byte(d.sadrzaj)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/posta/novo", &tijelo)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	c := context.WithValue(req.Context(), contextKeyUser, u)
	c = context.WithValue(c, contextKeyPerms, perms)
	w := httptest.NewRecorder()
	h.HandlePosaljiPismo(w, req.WithContext(c))

	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, očekivano 422", w.Code)
	}
	html := w.Body.String()
	if !strings.Contains(html, "Privitak srednji_prazan.txt je prazan i nije priložen.") {
		t.Errorf("nedostaje poruka za prazni privitak u HTML-u")
	}
	ocekivanoPonovo := "Pismo nije poslano, pa privitke odaberi ponovno: prvi.txt, treci.txt."
	if !strings.Contains(html, ocekivanoPonovo) {
		t.Errorf("obrazac nema popis %q", ocekivanoPonovo)
	}
	if len(srv.Poruke()) != 0 {
		t.Errorf("poslano %d pisama, očekivano 0", len(srv.Poruke()))
	}
}

func TestShowSanducicNapomenaKadVlastiteMapeNeCitaju(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "sanducic_mape.db"))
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
	u := &models.User{ID: uuid.New(), Username: "amape", FullName: "Ana Mape", Email: "ana.mape@primjer.hr", PasswordHash: "sazetak", IsActive: true}
	if err := userRepo.CreateUser(u, nil); err != nil {
		t.Fatal(err)
	}
	perms := &models.UserPermissions{User: *u, IsGlobalAdmin: true}
	_, kljuc, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	akti.SetKljuc(kljuc)

	// Poslužitelj uspješno vraća pisma i ugrađene mape, ali pada na FindFolder (vlastite mape).
	ews := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		tijelo := string(body)
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		switch {
		case strings.Contains(tijelo, "<m:FindFolder"):
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("kvar-vlastitih-mapa"))
		case strings.Contains(tijelo, "<m:GetFolder>"):
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><m:GetFolderResponse xmlns:m="m" xmlns:t="t"><m:ResponseMessages><m:GetFolderResponseMessage ResponseClass="Success"><m:Folders><t:Folder><t:UnreadCount>2</t:UnreadCount><t:TotalCount>5</t:TotalCount></t:Folder></m:Folders></m:GetFolderResponseMessage></m:ResponseMessages></m:GetFolderResponse></s:Body></s:Envelope>`))
		default:
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><m:FindItemResponse xmlns:m="m" xmlns:t="t"><m:ResponseMessages><m:FindItemResponseMessage ResponseClass="Success"><m:RootFolder TotalItemsInView="0"><t:Items/></m:RootFolder></m:FindItemResponseMessage></m:ResponseMessages></m:FindItemResponse></s:Body></s:Envelope>`))
		}
	}))
	defer ews.Close()

	pp := posta.Postavke{
		Nacin:        posta.NacinEWS,
		Posluzitelj:  ews.URL + "/EWS/Exchange.asmx",
		DopustiBasic: true,
		Istek:        5 * time.Second,
		TLS:          ews.Client().Transport.(*http.Transport).TLSClientConfig,
	}
	akti.SetPosta(pp)
	if err := akti.SpremiPostu(ctx, perms, pp); err != nil {
		t.Fatal(err)
	}
	if _, err := akti.SpremiRacunPoste(ctx, u, "ana.mape@primjer.hr", "Tajna-1"); err != nil {
		t.Fatal(err)
	}

	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations, nil, nil, nil, nil)
	h.SetSanducic(predlozakStranice(t, "posta_sanducic.html"), nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/posta", nil)
	c := context.WithValue(req.Context(), contextKeyUser, u)
	c = context.WithValue(c, contextKeyPerms, perms)
	w := httptest.NewRecorder()
	h.ShowSanducic(w, req.WithContext(c))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	html := w.Body.String()
	for _, mora := range []string{"Vlastite mape sandučića sada se ne daju pročitati", "Ulazna pošta", "Poslano", "Obrisano"} {
		if !strings.Contains(html, mora) {
			t.Errorf("stranica sandučića nema %q", mora)
		}
	}
	if strings.Contains(html, "kvar-vlastitih-mapa") {
		t.Error("stranica ne smije curiti tekst greške poslužitelja")
	}
}

func TestShowPismoMapeKadPosluziteljNeVratiIliPadnuVlastite(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "pismo_mape.db"))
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
	u := &models.User{ID: uuid.New(), Username: "ppismo", FullName: "Petra Pismo", Email: "petra.pismo@primjer.hr", PasswordHash: "sazetak", IsActive: true}
	if err := userRepo.CreateUser(u, nil); err != nil {
		t.Fatal(err)
	}
	perms := &models.UserPermissions{User: *u, IsGlobalAdmin: true}
	_, kljuc, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	akti.SetKljuc(kljuc)

	getFolderPada := true
	ews := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		tijelo := string(body)
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		switch {
		case strings.Contains(tijelo, "<m:GetItem>"):
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><m:GetItemResponse xmlns:m="m" xmlns:t="t"><m:ResponseMessages><m:GetItemResponseMessage ResponseClass="Success"><m:Items><t:Message><t:ItemId Id="p1" ChangeKey="ck1"/><t:Subject>Probno pismo</t:Subject><t:IsRead>true</t:IsRead><t:Body BodyType="Text">Probni tekst</t:Body><t:From><t:Mailbox><t:Name>Ivo Proba</t:Name><t:EmailAddress>ivo.proba@primjer.hr</t:EmailAddress></t:Mailbox></t:From></t:Message></m:Items></m:GetItemResponseMessage></m:ResponseMessages></m:GetItemResponse></s:Body></s:Envelope>`))
		case strings.Contains(tijelo, "<m:GetFolder>"):
			if getFolderPada {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("kvar-mapa"))
				return
			}
			var poruke strings.Builder
			for range posta.Mape {
				poruke.WriteString(`<m:GetFolderResponseMessage ResponseClass="Success"><m:Folders><t:Folder><t:UnreadCount>1</t:UnreadCount><t:TotalCount>3</t:TotalCount></t:Folder></m:Folders></m:GetFolderResponseMessage>`)
			}
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><m:GetFolderResponse xmlns:m="m" xmlns:t="t"><m:ResponseMessages>` + poruke.String() + `</m:ResponseMessages></m:GetFolderResponse></s:Body></s:Envelope>`))
		case strings.Contains(tijelo, "<m:FindFolder"):
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("kvar-vlastitih-mapa"))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer ews.Close()

	pp := posta.Postavke{
		Nacin:        posta.NacinEWS,
		Posluzitelj:  ews.URL + "/EWS/Exchange.asmx",
		DopustiBasic: true,
		Istek:        5 * time.Second,
		TLS:          ews.Client().Transport.(*http.Transport).TLSClientConfig,
	}
	akti.SetPosta(pp)
	if err := akti.SpremiPostu(ctx, perms, pp); err != nil {
		t.Fatal(err)
	}
	if _, err := akti.SpremiRacunPoste(ctx, u, "petra.pismo@primjer.hr", "Tajna-3"); err != nil {
		t.Fatal(err)
	}

	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations, nil, nil, nil, nil)
	h.SetSanducic(nil, predlozakStranice(t, "posta_pismo.html"), nil)

	otvoriPismo := func() string {
		req := httptest.NewRequest(http.MethodGet, "/posta/pismo?id=p1&mapa=inbox", nil)
		c := context.WithValue(req.Context(), contextKeyUser, u)
		c = context.WithValue(c, contextKeyPerms, perms)
		w := httptest.NewRecorder()
		h.ShowPismo(w, req.WithContext(c))
		if w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
		return w.Body.String()
	}

	// 1. Kad poslužitelj uopće ne vrati mape, na pismu nema „Premjesti u…” ni „Arhiviraj”,
	// a nudi se samo povratak u Sandučić.
	getFolderPada = true
	htmlBezMapa := otvoriPismo()
	if !strings.Contains(htmlBezMapa, "← Sandučić") {
		t.Error("bez mapa na pismu nedostaje povratak u Sandučić")
	}
	for _, zabranjeno := range []string{"Premjesti u…", "Arhiviraj"} {
		if strings.Contains(htmlBezMapa, zabranjeno) {
			t.Errorf("kad poslužitelj ne vrati mape, na pismu ne smije biti %q", zabranjeno)
		}
	}

	// 2. Kad se ne pročitaju samo vlastite mape, ugrađene mape ostaju na pismu.
	getFolderPada = false
	htmlSamoUgradjene := otvoriPismo()
	for _, mora := range []string{"← Ulazna pošta", "Premjesti u…", "Arhiviraj", "Poslano", "Obrisano"} {
		if !strings.Contains(htmlSamoUgradjene, mora) {
			t.Errorf("kad padnu samo vlastite mape, na pismu nedostaje %q", mora)
		}
	}
}
