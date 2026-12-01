package web

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
	"gocop/internal/repository"
	"gocop/internal/vektorskakarta"

	"github.com/google/uuid"
)

// Karta bez interneta kroz pravi poslužitelj (NewServer, rute i prijava
// sesijom): goCOP poslužitelju preda prijenos karte (SetPrijenosKarte), a
// ključ karta u /api/sync/status i u odgovoru gumba „Razmijeni sa svima” te
// rečenica na Administraciji › Karte dolaze od njega. Ključevi i karta su
// isti kao u TestStanjeRazmjeneNosiKartu, koji rukovatelja slaže sam.
// Ključ karta ostaje i kad razmjena nema dopunu znanja, jer ga web uzima od
// prijenosa, a ne iz razmjene.
func TestKartaBezInternetaKrozPosluzitelj(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	ps, baza := cvorIBazaZaWeb(t, "cop-osijek")
	k, kp := prijaviProbnuKartu(t, ps)
	kljuc, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.SavePeer(context.Background(), peers.Peer{NodeID: "laptop-baranja", Name: "Laptop Baranja", PublicKey: razmjena.PublicKeyString(kljuc)}); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO peer_sync (node_id, mogucnosti, mogucnosti_poznate, karta) VALUES ('laptop-baranja', ?, 1, ?)`,
		`["dijelovi-karte/1","razmjena/1"]`, `{"otisak":"`+strings.Repeat("4d", 32)+`","svih":8}`); err != nil {
		t.Fatal(err)
	}
	s, err := NewServer("", o.auth, o.users, nil, nil, o.stations, nil, o.structures, o.readings, nil, o.moduli, nil, nil, nil,
		SupportContact{}, nil, nil, ps, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.SetAkti(o.akti)
	if s.PrijenosKarte() != nil {
		t.Fatal("poslužitelj ima prijenos karte prije SetPrijenosKarte")
	}
	if s.SetPrijenosKarte(kp); s.PrijenosKarte() != kp {
		t.Fatal("poslužitelj nije zapamtio prijenos karte")
	}

	admin := &models.User{ID: uuid.New(), Username: "iivic-admin", FullName: "Ivo Ivić", IsActive: true, IsGlobalAdmin: true, OrgType: models.OrgHrvatskeVode}
	if err := o.userRepo.CreateUser(admin, nil); err != nil {
		t.Fatal(err)
	}
	sesija := func(u *models.User) string {
		t.Helper()
		ses := &models.Session{UserID: u.ID, IPAddress: "192.168.1.50", UserAgent: "test", ExpiresAt: time.Now().Add(time.Hour)}
		if err := o.sesije.CreateSession(ses); err != nil {
			t.Fatal(err)
		}
		return ses.ID.String()
	}
	// drugi korisnik ima modul Administracija, ali nije administrator
	if err := o.moduli.SetUserOverride(context.Background(), &models.UserPermissions{IsGlobalAdmin: true}, o.osobe["dežurni"].ID.String(), []string{models.ModuleAdmin}, nil); err != nil {
		t.Fatal(err)
	}
	sesijaAdmina, sesijaDezurnog := sesija(admin), sesija(o.osobe["dežurni"])
	zovi := func(metoda, put, ses string) []byte {
		t.Helper()
		r := httptest.NewRequest(metoda, put, nil)
		r.AddCookie(&http.Cookie{Name: imeKolacicaSesije, Value: ses})
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", metoda, put, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	moja := `{"otisak":"` + k.Otisak + `","slozena":true,"dijelova":3,"svih":3}`
	provjeri := func(ime string, b []byte) {
		t.Helper()
		if got := kljuceviObjekta(t, b); !slices.Equal(got, kljuceviStanja) {
			t.Errorf("%s: ključevi stanja\n%v\nočekivano\n%v", ime, got, kljuceviStanja)
		}
		var st struct {
			Karta json.RawMessage `json:"karta"`
		}
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatal(err)
		}
		if string(st.Karta) != moja {
			t.Errorf("%s: karta ovog računala %s, očekivano %s", ime, st.Karta, moja)
		}
	}

	provjeri("stanje, administrator", zovi(http.MethodGet, "/api/sync/status", sesijaAdmina))
	provjeri("stanje, drugi korisnik", zovi(http.MethodGet, "/api/sync/status", sesijaDezurnog))
	var odgovor struct {
		Status json.RawMessage `json:"status"`
	}
	if err := json.Unmarshal(zovi(http.MethodPost, "/api/sync/all", sesijaAdmina), &odgovor); err != nil {
		t.Fatal(err)
	}
	provjeri("razmjena sa svima", odgovor.Status)
	ps.DopuniZnanje(nil)
	provjeri("stanje bez dopune znanja", zovi(http.MethodGet, "/api/sync/status", sesijaAdmina))

	// Administracija › Karte: opis zadane karte je zapisan, a karta tek
	// stiže razmjenom u praznu mapu
	zapis, err := json.Marshal(k)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test")).SavePostavka(context.Background(), repository.PostavkaKartaBezInterneta, string(zapis)); err != nil {
		t.Fatal(err)
	}
	stize := vektorskakarta.Novi(filepath.Join(t.TempDir(), "karte"), func() *models.VektorskaKarta { return &k }, nil)
	stize.Cekaj()
	s.SetPrijenosKarte(stize)
	if html := string(zovi(http.MethodGet, "/administracija/karte", sesijaAdmina)); !strings.Contains(html, "Karta stiže razmjenom: 0 B od ") {
		t.Errorf("Administracija › Karte ne piše da karta stiže razmjenom:\n%s", html)
	}
}
