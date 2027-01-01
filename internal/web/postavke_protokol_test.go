package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/config"
	"gocop/internal/db"
)

// TestPostavkeCvoraDrugoImeProtokola provjerava da promjena [sync] protokol
// u gocop.toml na bazi koja pripada drugoj mreži (ili neispravno ime) javlja
// grešku na stranici Ovo računalo i mreža i zabranjuje ponovno pokretanje.
func TestPostavkeCvoraDrugoImeProtokola(t *testing.T) {
	dir := t.TempDir()
	dbPut := filepath.Join(dir, "gocop.db")
	baza, err := db.BazaIzPredloska(dbPut)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO network (id, name, public_key, joined_at, protokol)
		VALUES (1, 'Probna mreža', 'kljuc', '2026-06-01 07:00:00', 'gocop')`); err != nil {
		t.Fatal(err)
	}
	baza.Close()

	napraviServer := func(t *testing.T, sadrzaj string, zastavice map[string]string) (*Server, chan struct{}) {
		t.Helper()
		put := filepath.Join(t.TempDir(), config.FileName)
		if err := os.WriteFile(put, []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
		vrijedi := config.Default()
		vrijedi.Node.ID = testniCvor
		vrijedi.DB = dbPut
		pocetna := config.Default()
		pocetna.Node.ID = testniCvor
		s := &Server{}
		s.SetPostavkeCvora(PostavkeCvora{
			Put:       put,
			Vrijedi:   vrijedi,
			Zastavice: zastavice,
			Pocetna:   pocetna,
			Putanje:   map[string]string{"db": dbPut},
		})
		zatrazeno := make(chan struct{}, 1)
		s.SetPonovnoPokretanje(UslugaSustava, func() { zatrazeno <- struct{}{} })
		s.ponovno.odgoda = 0
		return s, zatrazeno
	}

	t.Run("drugo ime protokola u gocop.toml je greška i brani ponovno pokretanje", func(t *testing.T) {
		s, zatrazeno := napraviServer(t, "[sync]\nprotokol = 'gocop-sim'\n", nil)
		p := s.postavkeStranice(zahtjevPostavki(http.MethodGet, "/settings", nil, kaoAdmin), "/settings")
		if p.CekaPonovno {
			t.Error("CekaPonovno je true umjesto greške za drugo ime protokola")
		}
		b := p.Dio("mreza")
		if b.Greska == "" || !strings.Contains(b.Greska, "gocop") || !strings.Contains(b.Greska, "gocop-sim") {
			t.Errorf("blok mreže ne upozorava na drugo ime protokola: %q", b.Greska)
		}
		if b.Uredivo || !b.Otvoren {
			t.Errorf("blok mreže mora biti otvoren i neurediv: Uredivo=%v Otvoren=%v", b.Uredivo, b.Otvoren)
		}
		if p.Ponovno == nil || p.Ponovno.Nudi || p.Ponovno.Zabrana == "" {
			t.Errorf("ponovno pokretanje mora biti zabranjeno: %+v", p.Ponovno)
		}
		w := httptest.NewRecorder()
		s.handlePonovnoPokretanje(w, zahtjevPostavki(http.MethodPost, "/settings/ponovno-pokretanje", nil, kaoAdmin))
		if w.Code != http.StatusConflict {
			t.Errorf("POST ponovno-pokretanje: kod %d, očekivano 409 (%s)", w.Code, w.Body.String())
		}
		select {
		case <-zatrazeno:
			t.Error("ponovno pokretanje je pokrenuto unatoč drugom imenu protokola")
		case <-time.After(50 * time.Millisecond):
		}
	})

	t.Run("neispravno ime protokola u gocop.toml je greška i brani ponovno pokretanje", func(t *testing.T) {
		s, _ := napraviServer(t, "[sync]\nprotokol = 'LOSE IME!'\n", nil)
		p := s.postavkeStranice(zahtjevPostavki(http.MethodGet, "/settings", nil, kaoAdmin), "/settings")
		b := p.Dio("mreza")
		if b.Greska == "" || !strings.Contains(b.Greska, "protokol") {
			t.Errorf("blok mreže ne upozorava na neispravno ime protokola: %q", b.Greska)
		}
		if p.Ponovno == nil || p.Ponovno.Nudi {
			t.Errorf("ponovno pokretanje mora biti zabranjeno za neispravno ime: %+v", p.Ponovno)
		}
	})

	t.Run("isto ime protokola ili nova baza u gocop.toml prolazi uredno", func(t *testing.T) {
		s, _ := napraviServer(t, "[sync]\nprotokol = 'gocop'\n", nil)
		p := s.postavkeStranice(zahtjevPostavki(http.MethodGet, "/settings", nil, kaoAdmin), "/settings")
		if b := p.Dio("mreza"); b.Greska != "" || !b.Uredivo {
			t.Errorf("isto ime protokola dalo grešku: %+v", b)
		}
		if p.Ponovno == nil || !p.Ponovno.Nudi {
			t.Errorf("uz ispravnu datoteku ponovno pokretanje mora biti dopušteno: %+v", p.Ponovno)
		}
		// Kad gocop.toml upućuje na novu bazu (bez -db zastavice), drugo ime protokola je dopušteno
		novaDB := filepath.Join(t.TempDir(), "nova.db")
		s2, _ := napraviServer(t, "db = '"+novaDB+"'\n[sync]\nprotokol = 'gocop-sim'\n", nil)
		p2 := s2.postavkeStranice(zahtjevPostavki(http.MethodGet, "/settings", nil, kaoAdmin), "/settings")
		if b := p2.Dio("mreza"); b.Greska != "" {
			t.Errorf("nova baza s drugim protokolom dala grešku: %q", b.Greska)
		}
	})
}
