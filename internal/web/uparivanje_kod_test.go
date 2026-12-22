package web

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"net"
	"net/http"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
)

// pozvaniLaptop glumi drugo računalo: primi poziv računala s, pa kod s čeka
// odluku. Kad s potvrdi, i ono potvrdi, a greška njegove potvrde stigne
// kanalom.
func pozvaniLaptop(t *testing.T, s *peers.Service) <-chan error {
	t.Helper()
	_, kljuc, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	potvrda := make(chan error, 1)
	go func() {
		veza, err := ln.Accept()
		if err != nil {
			potvrda <- err
			return
		}
		res, err := razmjena.AcceptOn(veza, kljuc, razmjena.Identity{Protocol: peers.Protocol, DeviceID: "laptop-vinkovci", Name: "Laptop"})
		if err != nil {
			potvrda <- err
			return
		}
		_, _, err = res.Finish(true, nil)
		potvrda <- err
	}()
	if err := s.DialPair(context.Background(), ln.Addr().String()); err != nil {
		t.Fatal(err)
	}
	return potvrda
}

// Potvrda iz čarobnjaka i iz postavki vrijedi samo uz kod koji je pisao na
// stranici. Uz drugi kod ili bez njega računalo se ne upari, a uparivanje i
// dalje čeka odluku.
func TestPotvrdaUparivanjaTraziKodSaStranice(t *testing.T) {
	m := novaMrezaIzvana(t)
	for ime, rukovatelj := range map[string]func(*peers.Service) http.HandlerFunc{
		"postavke":  func(s *peers.Service) http.HandlerFunc { return (&SettingsHandler{peers: s}).HandlePairConfirm },
		"čarobnjak": func(s *peers.Service) http.HandlerFunc { return NewPairHandler(s, nil, nil, nil).HandleConfirm },
	} {
		t.Run(ime, func(t *testing.T) {
			dnevnik := dnevnikPrograma(t)
			ured := primateljNaDaljinu(t)
			potvrda := pozvaniLaptop(t, ured)
			kod := ured.PairStatus().SAS
			for _, tijelo := range []map[string]any{{"approved": true}, {"approved": true, "sas": kod + "0"}} {
				w := m.lokalno.zovi(t, rukovatelj(ured), "", tijelo)
				if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "kod na ekranu više ne vrijedi") {
					t.Errorf("potvrda s kodom %v: %d %q", tijelo["sas"], w.Code, w.Body.String())
				}
				if st := ured.PairStatus(); !st.Pending || st.SAS != kod {
					t.Fatalf("uparivanje više ne čeka odluku: %+v", st)
				}
			}
			w := m.lokalno.zovi(t, rukovatelj(ured), "", map[string]any{"approved": true, "sas": kod})
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"paired":true`) {
				t.Fatalf("potvrda pravim kodom: %d %q", w.Code, w.Body.String())
			}
			if err := <-potvrda; err != nil {
				t.Errorf("potvrda na drugom računalu: %v", err)
			}
			// u mrežu prima samo prijavljeni administrator, a to ide u dnevnik
			if primio := strings.Contains(dnevnik.String(), `primio je u mrežu računalo "laptop-vinkovci" uparivanjem`); primio != (ime == "postavke") {
				t.Errorf("dnevnik: %s", dnevnik.String())
			}
		})
	}
}

// Obje stranice uz odluku šalju kod koji čovjek vidi
func TestStraniceUparivanjaSaljuPrikazaniKod(t *testing.T) {
	var carobnjak, postavke bytes.Buffer
	if err := predlozakStranice(t, "uparivanje.html").ExecuteTemplate(&carobnjak, "uparivanje.html", PairPageData{}); err != nil {
		t.Fatal(err)
	}
	admin := SettingsPageData{CurrentUser: &models.User{FullName: "Ana Ivić"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true}}
	if err := predlozakStranice(t, "settings.html").ExecuteTemplate(&postavke, "settings.html", admin); err != nil {
		t.Fatal(err)
	}
	for stranica, dijelovi := range map[string][]string{
		carobnjak.String(): {`id="sas"`, `/api/uparivanje/confirm', {approved, sas: $('sas').textContent,`},
		postavke.String():  {`id="pair-sas"`, `/api/peers/pair/confirm', {approved, sas: document.getElementById('pair-sas').textContent,`},
	} {
		for _, d := range dijelovi {
			if !strings.Contains(stranica, d) {
				t.Errorf("stranica nema %q", d)
			}
		}
	}
}
