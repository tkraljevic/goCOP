package vektorskakarta

// Paket karte (.cop) na jednom čvoru: čvor učita paket koji je sam izdao,
// i prije nego što je u mreži, a krivi paket odbije. Paket između izdavača
// i primatelja iz iste mreže je u internal/peers (cop_karta_uvoz_test.go,
// peers_test), jer mrežu s dva člana slaže samo paket peers.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// paketKarte piše paket karte k iz mape u datoteku; izdaje ga čvor s
func paketKarte(t *testing.T, s *peers.Service, k models.VektorskaKarta, mapa string) string {
	t.Helper()
	put := filepath.Join(t.TempDir(), ImePaketaKarte(k))
	f, err := os.Create(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := IzveziKartu(s.Node(), k, PutKarte(mapa, k.Otisak), f); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return put
}

// izmijenjenPaket je paket s manifestom koji promijeni izmijeni; karta je
// ista
func izmijenjenPaket(t *testing.T, put string, izmijeni func(*KartaManifest)) string {
	t.Helper()
	zr, err := zip.OpenReader(put)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	m, kf, err := citajPaketKarte(&zr.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rc, err := kf.Open()
	if err != nil {
		t.Fatal(err)
	}
	var karta bytes.Buffer
	_, err = karta.ReadFrom(rc)
	rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	izmijeni(&m)
	mb, _ := json.Marshal(m) // samo tekst i brojevi
	novi := filepath.Join(t.TempDir(), "izmijenjen.cop")
	if err := os.WriteFile(novi, zipCopa(t, datotekaCopa{ime: "manifest.json", b: mb}, datotekaCopa{ime: "karta.pmtiles", b: karta.Bytes()}), 0o600); err != nil {
		t.Fatal(err)
	}
	return novi
}

// Čvor učita svoj paket i kad nije u mreži, a u mreži i dalje. Paket drugog
// čvora prije mreže ne može provjeriti, a u mreži ga odbije jer izdavač nije
// član. Paket bez karte, bez opisa, s krivim opisom, bez potpisa, s krivim
// ključem ili potpisom, ili od novijeg programa se odbija i ne ostavlja
// ništa u mapi karata.
func TestPaketKarteVlastitogCvora(t *testing.T) {
	s := noviCvor(t, "cop-osijek")
	mapa := filepath.Join(t.TempDir(), "karte")
	k := spremiProbnuKartu(t, mapa)
	put := paketKarte(t, s, k, mapa)
	if dobio, err := UveziKartu(ctxRub, s, put, filepath.Join(t.TempDir(), "prije-mreze")); err != nil || !reflect.DeepEqual(dobio, k) {
		t.Fatalf("vlastiti paket prije mreže: %+v %v", dobio, err)
	}

	drugi := noviCvor(t, "laptop-baranja")
	tudji := paketKarte(t, drugi, k, mapa)
	if _, err := UveziKartu(ctxRub, s, tudji, t.TempDir()); err == nil || !strings.Contains(err.Error(), "nije u mreži") {
		t.Errorf("tuđi paket prije mreže: %v", err)
	}
	if err := s.CreateNetwork(ctxRub, "Hrvatske vode"); err != nil {
		t.Fatal(err)
	}
	if _, err := UveziKartu(ctxRub, s, put, filepath.Join(t.TempDir(), "u-mrezi")); err != nil {
		t.Errorf("vlastiti paket u mreži: %v", err)
	}
	if _, err := UveziKartu(ctxRub, s, tudji, t.TempDir()); err == nil {
		t.Error("u mreži je prošao paket čvora koji nije član")
	}

	nijeZip := filepath.Join(t.TempDir(), "nije.cop")
	if err := os.WriteFile(nijeZip, []byte("nije zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	bezKarte := filepath.Join(t.TempDir(), "bez-karte.cop")
	mb, _ := json.Marshal(KartaManifest{Inacica: KartaInacica, Vrsta: VrstaPaketaKarte}) // samo tekst
	if err := os.WriteFile(bezKarte, zipCopa(t, datotekaCopa{ime: "manifest.json", b: mb}), 0o600); err != nil {
		t.Fatal(err)
	}
	bezOpisa := filepath.Join(t.TempDir(), "bez-opisa.cop")
	if err := os.WriteFile(bezOpisa, zipCopa(t, datotekaCopa{ime: "karta.pmtiles", b: probnaKarta(1)}), 0o600); err != nil {
		t.Fatal(err)
	}
	for opis, c := range map[string]struct{ put, zeli string }{
		"nije ZIP":         {nijeZip, "nije .cop paket"},
		"bez karte":        {bezKarte, "nema karte"},
		"bez opisa":        {bezOpisa, "nema opisa karte"},
		"paket podataka":   {izmijenjenPaket(t, put, func(m *KartaManifest) { m.Vrsta = "" }), "nije paket karte"},
		"noviji program":   {izmijenjenPaket(t, put, func(m *KartaManifest) { m.Inacica = 9 }), "noviji program"},
		"bez potpisa":      {izmijenjenPaket(t, put, func(m *KartaManifest) { m.Potpis = nil }), "nije potpisan"},
		"pokvaren ključ":   {izmijenjenPaket(t, put, func(m *KartaManifest) { m.Potpis.Kljuc = "x" }), "ključ izdavača"},
		"izmijenjen naziv": {izmijenjenPaket(t, put, func(m *KartaManifest) { m.Karta.Naziv = "Podmetnuta" }), "potpis ne odgovara"},
		"drugi otisak":     {izmijenjenPaket(t, put, func(m *KartaManifest) { m.Karta.Bajtova++ }), "potpis ne odgovara"},
	} {
		mapaB := t.TempDir()
		if _, err := UveziKartu(ctxRub, s, c.put, mapaB); err == nil || !strings.Contains(err.Error(), c.zeli) {
			t.Errorf("%s: %v, želi %q", opis, err, c.zeli)
		}
		if f, err := os.ReadDir(mapaB); err != nil || len(f) != 0 {
			t.Errorf("%s: odbijeni paket ostavio u mapi %v (%v)", opis, f, err)
		}
	}

	// karta koja se ne da spremiti: mapa u koju se ne smije pisati i karta
	// veća od najveće
	samoCitanje := filepath.Join(t.TempDir(), "samo-citanje")
	if err := os.Mkdir(samoCitanje, 0o500); err != nil {
		t.Fatal(err)
	}
	if _, err := SpremiKartu(bytes.NewReader(probnaKarta(1)), samoCitanje, "X", ""); err == nil {
		t.Error("spremanje u mapu u koju se ne smije pisati")
	}
	stara := NajvecaKarta
	NajvecaKarta = 100
	defer func() { NajvecaKarta = stara }()
	if _, err := SpremiKartu(bytes.NewReader(probnaKarta(1)), mapa, "X", ""); err == nil || !strings.Contains(err.Error(), "prevelika") {
		t.Errorf("prevelika karta: %v", err)
	}
}
