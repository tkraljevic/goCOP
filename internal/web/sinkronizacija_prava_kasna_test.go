package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
)

// verzijaRacunaZaWeb je izmjena računa napravljena sada na drugom računalu
func verzijaRacunaZaWeb(t *testing.T, u models.User) ledger.Version {
	t.Helper()
	time.Sleep(2 * time.Millisecond)
	p, err := json.Marshal(struct {
		models.User
		PasswordHash string `json:"password_hash"`
	}{u, u.PasswordHash})
	if err != nil {
		t.Fatal(err)
	}
	return ledger.Version{VersionID: uuid.Must(uuid.NewV7()).String(), Entity: repository.EntityUsers, EntityID: u.ID.String(),
		NodeID: "laptop-baranja", Payload: p, CreatedAt: time.Now(), SchemaVersion: ledger.SchemaVersion}
}

// Oduzimanje prava koje stigne nakon novije odluke stoji na popisu s
// napomenom i gumbom kojim se provodi; promjena lozinke koja čeka kaže da s
// potvrdom vrijedi lozinka iz nje.
func TestKasnoOduzimanjeNaStanjuRazmjene(t *testing.T) {
	ctx := context.Background()
	s, baza := cvorIBazaZaWeb(t, "cop-osijek")
	if err := s.CreateNetwork(ctx, "Probna mreža"); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "cop-osijek")
	racuni := repository.NewUserRepository(baza, rec)
	racuni.PostaviPotpisMreze(s)
	u := models.User{ID: uuid.New(), Username: "prvi", FullName: "Račun prvi", PasswordHash: "s", IsActive: true, IsGlobalAdmin: true, OrgType: models.OrgHrvatskeVode}
	drugi := u
	drugi.ID, drugi.Username, drugi.FullName = uuid.New(), "drugi", "Račun drugi"
	for _, r := range []*models.User{&u, &drugi} {
		if err := racuni.CreateUser(r, nil); err != nil {
			t.Fatal(err)
		}
	}
	bez := u
	bez.IsGlobalAdmin = false
	kasna := verzijaRacunaZaWeb(t, bez)
	u.PasswordHash = "nova"
	lozinka := verzijaRacunaZaWeb(t, u)

	h := NewSyncHandler(s, predlozakStranice(t, "sinkronizacija.html"))
	h.prava = &potvrdePrava{baza: func() *sql.DB { return baza }, rec: rec, potpis: s}
	stigne := func(v ledger.Version) string {
		t.Helper()
		if _, err := rec.Apply(ctx, []ledger.Version{v}); err != nil {
			t.Fatal(err)
		}
		if err := repository.ApplyVersions(ctx, baza, rec, []ledger.Version{v}); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ShowDashboard(w, zahtjevPostavki(http.MethodGet, "/sinkronizacija", nil, kaoAdmin))
		return w.Body.String()
	}
	odluci := func(odluka, verzija, provodi string) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.handleOdlukaPrava(w, zahtjevPostavki(http.MethodPost, "/sinkronizacija/prava", url.Values{"odluka": {odluka}, "verzija": {verzija}, "provodi": {provodi}}, kaoAdmin))
		l, err := url.QueryUnescape(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}

	if str := stigne(lozinka); !strings.Contains(str, "vrijedi i lozinka iz te promjene") || strings.Contains(str, "nije provedena") {
		t.Error("promjena koja čeka ne kaže što biva s lozinkom ili piše da je zakasnila")
	}
	if l := odluci("potvrdi", lozinka.VersionID, ""); !strings.Contains(l, "success=") {
		t.Fatalf("potvrda lozinke: %s", l)
	}
	str := stigne(kasna)
	for _, ima := range []string{"oduzima zastavicu globalnog administratora", "Stigla je nakon novije odluke",
		"sve što je zakasnilo: oduzima zastavicu globalnog administratora.", `name="provodi" value="oduzima zastavicu globalnog administratora"`, ">Provedi oduzimanje</button>", ">Odbij</button>"} {
		if !strings.Contains(str, ima) {
			t.Errorf("uz zakašnjelo oduzimanje nema %q", ima)
		}
	}
	for _, nema := range []string{">Potvrdi</button>", "vrijedi i lozinka iz te promjene", "Nijedna promjena prava ne čeka potvrdu"} {
		if strings.Contains(str, nema) {
			t.Errorf("uz zakašnjelo oduzimanje piše %q", nema)
		}
	}
	if l := odluci("provedi", kasna.VersionID, "isključuje račun globalnog administratora"); !strings.Contains(l, "u međuvremenu se promijenio") || !zastavicaRacuna(t, baza, "prvi") {
		t.Errorf("provodi se nešto drugo od onoga što je stranica pokazala: %s", l)
	}
	if l := odluci("provedi", kasna.VersionID, "oduzima zastavicu globalnog administratora"); !strings.Contains(l, "Oduzimanje je provedeno") || zastavicaRacuna(t, baza, "prvi") {
		t.Errorf("provođenje oduzimanja: %s", l)
	}
}

// Dok prijelaz mreže čeka zbog zapisa s vremenom koje još nije došlo, stranica
// kaže o čijem se računu radi i što napraviti. Drugi korisnik to ne vidi.
func TestPrijelazCekaNaStanjuRazmjene(t *testing.T) {
	s, baza := cvorIBazaZaWeb(t, "cop-osijek")
	if err := s.CreateNetwork(context.Background(), "Hrvatske vode"); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "cop-osijek")
	h := NewSyncHandler(s, predlozakStranice(t, "sinkronizacija.html"))
	h.prava = &potvrdePrava{baza: func() *sql.DB { return baza }, rec: rec, potpis: s}
	stranica := func(u uvjetiZahtjeva) string {
		w := httptest.NewRecorder()
		h.ShowDashboard(w, zahtjevPostavki(http.MethodGet, "/sinkronizacija", nil, u))
		return w.Body.String()
	}
	u := models.User{ID: uuid.New(), Username: "ana.anic", FullName: "Ana Anić", PasswordHash: "s", IsActive: true, IsGlobalAdmin: true}
	if err := repository.NewUserRepository(baza, rec).CreateUser(&u, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stranica(kaoAdmin), `id="prava-prijelaz"`) {
		t.Error("napomena stoji i kad ništa ne čeka")
	}
	buducnost := []byte(uuid.Must(uuid.NewV7()).String())
	copy(buducnost, "7") // vrijeme daleko ispred sata
	if _, err := baza.Exec(`UPDATE record_versions SET version_id = ? WHERE entity = 'users' AND entity_id = ?`, string(buducnost), u.ID.String()); err != nil {
		t.Fatal(err)
	}
	str := stranica(kaoAdmin)
	for _, ima := range []string{`id="prava-prijelaz"`, "vremenom koje još nije došlo: Ana Anić (ana.anic).", "Provjeri datum i vrijeme", `href="/administracija/baza"`} {
		if !strings.Contains(str, ima) {
			t.Errorf("na stranici nema %q", ima)
		}
	}
	drugi := kaoAdmin
	drugi.perms = &models.UserPermissions{User: models.User{ID: uuid.New()}}
	if strings.Contains(stranica(drugi), `id="prava-prijelaz"`) {
		t.Error("napomenu vidi i korisnik koji nije globalni administrator")
	}
}

// Dužnost čijeg računa ovdje nema ne zaustavlja potpis stanja prava, a
// stranica je navede globalnom administratoru
func TestDuznostBezRacunaNaStanjuRazmjene(t *testing.T) {
	s, baza := cvorIBazaZaWeb(t, "cop-osijek")
	if err := s.CreateNetwork(context.Background(), "Hrvatske vode"); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "cop-osijek")
	d := models.Duty{ID: uuid.New(), UserID: uuid.New(), Title: "Gost na sastanku", Role: models.RoleGuest, ScopeType: models.ScopeAll,
		IsActive: true, CreatedAt: time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)}
	sadrzaj, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	v := ledger.Version{VersionID: uuid.Must(uuid.NewV7()).String(), Entity: repository.EntityDuties, EntityID: d.ID.String(),
		NodeID: "laptop-baranja", Payload: sadrzaj, CreatedAt: time.Now(), SchemaVersion: ledger.SchemaVersion}
	if _, err := rec.Apply(context.Background(), []ledger.Version{v}); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.PotpisiStanjePrava(context.Background(), baza, rec, s); err != nil {
		t.Fatal(err)
	}
	h := NewSyncHandler(s, predlozakStranice(t, "sinkronizacija.html"))
	h.prava = &potvrdePrava{baza: func() *sql.DB { return baza }, rec: rec, potpis: s}
	stranica := func(u uvjetiZahtjeva) string {
		w := httptest.NewRecorder()
		h.ShowDashboard(w, zahtjevPostavki(http.MethodGet, "/sinkronizacija", nil, u))
		return w.Body.String()
	}
	if str := stranica(kaoAdmin); !strings.Contains(str, `id="prava-bez-racuna"`) || !strings.Contains(str, "Gost na sastanku, dodijeljena 3. 11. 2026.") {
		t.Error("stranica ne navodi dužnost bez računa")
	}
	drugi := kaoAdmin
	drugi.perms = &models.UserPermissions{User: models.User{ID: uuid.New()}}
	if strings.Contains(stranica(drugi), `id="prava-bez-racuna"`) {
		t.Error("napomenu vidi i korisnik koji nije globalni administrator")
	}
}

// Poruka o satu ne ponavlja uvod, a druge greške ga imaju. Tekst greške baze ne
// pokazuje se, ni kad je uz nju naša greška.
func TestOdlukaNijeZapisana(t *testing.T) {
	if p := odlukaNijeZapisana(fmt.Errorf("users/x: %w", repository.ErrSatOdluke)); !strings.HasPrefix(p, "Promjena prava nije spremljena: ") {
		t.Errorf("poruka o satu: %s", p)
	}
	if p := odlukaNijeZapisana(repository.ErrZadnjiAdministrator); !strings.HasPrefix(p, "Odluka nije zapisana: ") {
		t.Errorf("druga greška: %s", p)
	}
	if p := odlukaNijeZapisana(greskaLozinkePrava{errors.New("trenutna lozinka nije točna")}); p != "Odluka nije zapisana: trenutna lozinka nije točna" {
		t.Errorf("lozinka: %s", p)
	}
	if p := odlukaNijeZapisana(errors.New("constraint failed: proba (1811)")); p != "Odluka nije zapisana. Pokušaj ponovno. Ako se ponovi, razlog je u dnevniku programa." {
		t.Errorf("greška baze: %s", p)
	}
}
