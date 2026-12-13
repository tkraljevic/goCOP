package pomocnik

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Model dobije razgovor, alate i ključ na /chat/completions i vrati
// pozive alata ili tekst.
func TestModelAPIOdgovori(t *testing.T) {
	var upit upitModelu
	var kljuc string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		kljuc = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&upit); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":null,"tool_calls":[{"id":"c1","type":"function",
			"function":{"name":"whoami","arguments":"{}"}}]}}]}`))
	}))
	defer srv.Close()
	m, err := NoviModelAPI(PostavkeModela{Adresa: srv.URL + "/v1/", Model: "probni", Kljuc: "tajna"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	odg, err := m.Odgovori(context.Background(), []Poruka{{Role: "user", Content: "tko sam"}},
		[]OpisAlata{{Type: "function", Function: FunkcijaAlat{Name: "whoami", Parameters: json.RawMessage(`{"type":"object"}`)}}}, AlatObavezan)
	if err != nil {
		t.Fatal(err)
	}
	if kljuc != "Bearer tajna" || upit.Model != "probni" || len(upit.Tools) != 1 || upit.Stream || upit.MaxTokens == 0 ||
		upit.ToolChoice != AlatObavezan {
		t.Errorf("upit %+v, ključ %q", upit, kljuc)
	}
	if len(odg.ToolCalls) != 1 || odg.ToolCalls[0].Function.Name != "whoami" || odg.Content != "" {
		t.Errorf("odgovor %+v", odg)
	}
	if m.Naziv() != "probni" || m.Vanjski() {
		t.Errorf("naziv %q, vanjski %v", m.Naziv(), m.Vanjski())
	}
}

// Odbijen upit, odgovor koji nije JSON i odgovor bez choices su greške
// bez ključa u tekstu.
func TestModelAPIGreske(t *testing.T) {
	for ime, c := range map[string]struct {
		status int
		tijelo string
		ima    string
	}{
		"odbijen":   {http.StatusUnauthorized, `{"error":{"message":"krivi ključ"}}`, "odbio upit: krivi ključ"},
		"nije JSON": {http.StatusBadGateway, `<html>`, "502, a odgovor nije JSON"},
		"prazno":    {http.StatusOK, `{"choices":[]}`, "bez choices"},
		"status":    {http.StatusTooManyRequests, `{}`, "odgovorio 429"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.tijelo))
		}))
		m, err := NoviModelAPI(PostavkeModela{Adresa: srv.URL, Model: "m", Kljuc: "tajna-vrijednost"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = m.Odgovori(context.Background(), nil, nil, AlatObavezan)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), c.ima) || strings.Contains(err.Error(), "tajna-vrijednost") {
			t.Errorf("%s: %v", ime, err)
		}
	}
}

// Adresa mora biti http(s) i ime modela upisano; javna adresa je vanjska.
func TestNoviModelAPI(t *testing.T) {
	for _, p := range []PostavkeModela{{Adresa: "ftp://x", Model: "m"}, {Adresa: "http://", Model: "m"},
		{Adresa: "http://127.0.0.1:8000/v1", Model: " "}} {
		if _, err := NoviModelAPI(p, nil); err == nil {
			t.Errorf("%+v prošlo", p)
		}
	}
	for adresa, vanjski := range map[string]bool{
		"https://model.primjer.hr/v1": true, "http://localhost:11434/v1": false, "http://192.168.1.20:8000/v1": false,
		"http://100.64.12.34:8000/v1": false, "http://8.8.8.8/v1": true,
	} {
		m, err := NoviModelAPI(PostavkeModela{Adresa: adresa, Model: "m", Naziv: "Gemma s adapterom"}, nil)
		if err != nil || m.Vanjski() != vanjski || m.Naziv() != "Gemma s adapterom" {
			t.Errorf("%s: %v, vanjski %v", adresa, err, m.Vanjski())
		}
	}
}

// Postavke uz bazu: bez datoteke nema modela; ključ u svojoj datoteci s
// pravima 0600, ne u JSON-u; ključ koji vide drugi se ne koristi.
func TestPostavkeModela(t *testing.T) {
	mapa := t.TempDir()
	if _, ok, err := UcitajPostavkeModela(mapa); ok || err != nil {
		t.Fatalf("bez datoteke: %v, %v", ok, err)
	}
	if ModelCvora(mapa) != nil {
		t.Error("model bez postavki")
	}
	p := PostavkeModela{Adresa: "https://model.primjer.hr/v1", Model: "gemma-4-e4b", Naziv: "Gemma s adapterom", Kljuc: " tajna "}
	if err := ZapisiPostavkeModela(mapa, p); err != nil {
		t.Fatal(err)
	}
	zapisano, err := os.ReadFile(filepath.Join(mapa, DatotekaModela))
	if err != nil || strings.Contains(string(zapisano), "tajna") {
		t.Errorf("ključ u JSON-u: %s, %v", zapisano, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(mapa, DatotekaKljucaModela))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("prava ključa %v, %v", info, err)
		}
	}
	got, ok, err := UcitajPostavkeModela(mapa)
	if err != nil || !ok || got.Kljuc != "tajna" || got.Model != "gemma-4-e4b" || got.Naziv != "Gemma s adapterom" {
		t.Fatalf("učitano %+v, %v, %v", got, ok, err)
	}
	if m := ModelCvora(mapa); m == nil || m.Naziv() != "Gemma s adapterom" || !m.Vanjski() {
		t.Errorf("model čvora %v", m)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(mapa, DatotekaKljucaModela), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := UcitajPostavkeModela(mapa); err == nil {
			t.Error("ključ koji vide drugi prošao")
		}
	}
	p.Kljuc = ""
	if err := ZapisiPostavkeModela(mapa, p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(mapa, DatotekaKljucaModela)); !os.IsNotExist(err) {
		t.Errorf("prazan ključ nije obrisao datoteku: %v", err)
	}
	if err := ZapisiPostavkeModela(mapa, PostavkeModela{Adresa: "x"}); err == nil {
		t.Error("neispravne postavke zapisane")
	}
	if err := os.WriteFile(filepath.Join(mapa, DatotekaModela), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := UcitajPostavkeModela(mapa); err == nil {
		t.Error("neispravan JSON prošao")
	}
}

// Model koji se ne javlja je greška s adresom, bez ključa.
func TestModelAPINeJavljaSe(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	adresa := srv.URL
	srv.Close()
	m, err := NoviModelAPI(PostavkeModela{Adresa: adresa, Model: "m", Kljuc: "tajna-vrijednost"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Odgovori(context.Background(), nil, nil, AlatObavezan); err == nil || !strings.Contains(err.Error(), "ne javlja") ||
		strings.Contains(err.Error(), "tajna-vrijednost") {
		t.Errorf("%v", err)
	}
}

// Neispravne postavke ili ključ: čvor radi bez Letvice; upis u mapu koje
// nema ili preko mape na mjestu ključa javlja grešku.
func TestPostavkeModelaGreske(t *testing.T) {
	mapa := t.TempDir()
	pisi := func(ime, sadrzaj string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(mapa, ime), []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pisi(DatotekaModela, "{")
	if ModelCvora(mapa) != nil {
		t.Error("neispravan JSON dao model")
	}
	pisi(DatotekaModela, `{"adresa":"ftp://x","model":"m"}`)
	if ModelCvora(mapa) != nil {
		t.Error("neispravna adresa dala model")
	}
	pisi(DatotekaModela, `{"adresa":"http://127.0.0.1:8000/v1","model":"m"}`)
	kljuc := filepath.Join(mapa, DatotekaKljucaModela)
	if err := os.MkdirAll(filepath.Join(kljuc, "unutra"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := UcitajPostavkeModela(mapa); err == nil {
		t.Error("mapa na mjestu ključa pročitana")
	}
	p := PostavkeModela{Adresa: "http://127.0.0.1:8000/v1", Model: "m"}
	if err := ZapisiPostavkeModela(mapa, p); err == nil {
		t.Error("prazan ključ obrisao punu mapu")
	}
	p.Kljuc = "k"
	if err := ZapisiPostavkeModela(mapa, p); err == nil {
		t.Error("ključ upisan preko mape")
	}
	if err := ZapisiPostavkeModela(filepath.Join(mapa, "nema"), p); err == nil {
		t.Error("upis u mapu koje nema")
	}
}
