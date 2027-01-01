package web

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Privremenoj upravi „dok traje obrana” rok je prošao, a na drugom je računalu
// produžen. Čim se produženje uz ključ mreže potvrdi, dužnost ondje opet vrijedi, bez
// čekanja na redovni krug. Kad preračun ne prođe, odluka ipak vrijedi, a greška je u
// dnevniku. Osoba je izmišljena.
func TestPotvrdaProduzenjaVrijediOdmah(t *testing.T) {
	ctx := context.Background()
	s, baza := cvorIBazaZaWeb(t, "cop-osijek")
	if err := s.CreateNetwork(ctx, "Probna mreža"); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "cop-osijek")
	racuni := repository.NewUserRepository(baza, rec)
	racuni.PostaviPotpisMreze(s)
	u := models.User{ID: uuid.New(), Username: "aanic", FullName: "Ana Anić", PasswordHash: "s", IsActive: true, OrgType: models.OrgHrvatskeVode}
	jucer := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second)
	d := models.Duty{ID: uuid.New(), UserID: u.ID, Title: "Uprava", Role: models.RoleGlobalAdmin, ScopeType: models.ScopeAll, IsActive: true,
		IsTemporary: true, IsticeSObranom: true, Reason: "ispomoć", Rok: &jucer, ExpiresAt: &jucer}
	if err := errors.Join(racuni.CreateUser(&u, nil), racuni.AddDuty(&d)); err != nil {
		t.Fatal(err)
	}
	produzi := func(dana int) ledger.Version {
		t.Helper()
		time.Sleep(2 * time.Millisecond)
		rok := jucer.AddDate(0, 0, dana)
		nova := d
		nova.Rok, nova.ExpiresAt = &rok, &rok
		p, err := json.Marshal(nova)
		if err != nil {
			t.Fatal(err)
		}
		v := ledger.Version{VersionID: uuid.Must(uuid.NewV7()).String(), Entity: repository.EntityDuties, EntityID: d.ID.String(),
			NodeID: "laptop-baranja", Payload: p, CreatedAt: time.Now(), SchemaVersion: ledger.SchemaVersion}
		_, err = rec.Apply(ctx, []ledger.Version{v})
		if err = errors.Join(err, repository.ApplyVersions(ctx, baza, rec, []ledger.Version{v})); err != nil {
			t.Fatal(err)
		}
		return v
	}
	usluga := service.NewUserService(racuni, service.NewAuthService(racuni, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	h := NewSyncHandler(s, predlozakStranice(t, "sinkronizacija.html"))
	h.prava = (&Server{db: baza, recorder: rec, peersService: s, userService: usluga, authService: service.NewAuthService(racuni, repository.NewSessionRepository(baza))}).potvrdePrava()
	h.prava.baza = func() *sql.DB { return baza }
	potvrdi := func(v ledger.Version) {
		t.Helper()
		w := httptest.NewRecorder()
		h.handleOdlukaPrava(w, zahtjevPostavki(http.MethodPost, "/sinkronizacija/prava", url.Values{"odluka": {"potvrdi"}, "verzija": {v.VersionID}}, kaoAdmin))
		if l := w.Header().Get("Location"); !strings.Contains(l, "success=") {
			t.Fatalf("potvrda produženja: %d %s", w.Code, l)
		}
	}
	potvrdi(produzi(3))
	if vazece, err := racuni.GetDutiesForUser(u.ID); err != nil || len(vazece) != 1 {
		t.Errorf("produžena dužnost nakon potvrde ne vrijedi: %+v, %v", vazece, err)
	}

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	h.prava.uskladi = func() error { return errors.New("baza je zauzeta") }
	potvrdi(produzi(5))
	if !strings.Contains(zapis.String(), "privremene dužnosti nakon odluke") || !strings.Contains(zapis.String(), "baza je zauzeta") {
		t.Errorf("greška preračuna nije u dnevniku: %q", zapis.String())
	}
}
