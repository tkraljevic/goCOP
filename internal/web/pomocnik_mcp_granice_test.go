package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// posaljiTijelo šalje sirov MCP upit sa zadanim tijelom, bez zaglavlja
// inačice protokola, i vraća odgovor i njegovo tijelo
func (o *okolinaMCP) posaljiTijelo(t *testing.T, kljuc, tijelo string) (*http.Response, string) {
	t.Helper()
	r, err := http.NewRequest(http.MethodPost, o.url, strings.NewReader(tijelo))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Authorization", "Bearer "+kljuc)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(b)
}

// pozivAlata je jedna JSON-RPC poruka koja zove alat
func pozivAlata(id int, alat string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, id, alat)
}

// Niz poziva u jednom zahtjevu (JSON-RPC batch) se odbija i nijedan alat
// iz njega se ne izvede: inače bi jedan zahtjev izveo koliko god alata, a
// granica upita brojala bi ga kao jedan.
func TestMCPNizPozivaOdbijen(t *testing.T) {
	o := novaOkolinaMCP(t)
	_, kljuc := o.osoba(t, "admin", true, nil)
	poruke := make([]string, 0, 20)
	for i := range 20 {
		poruke = append(poruke, pozivAlata(i+1, "get_node_status"))
	}
	for _, tijelo := range []string{"[" + strings.Join(poruke, ",") + "]", " \n\t[" + poruke[0] + "]"} {
		res, odgovor := o.posaljiTijelo(t, kljuc, tijelo)
		if res.StatusCode != http.StatusBadRequest || !strings.Contains(odgovor, "jedan po jedan") {
			t.Errorf("niz poziva: %d %q", res.StatusCode, odgovor)
		}
	}
	if o.izvedeno != 0 {
		t.Errorf("iz niza je izvedeno %d alata", o.izvedeno)
	}

	// jedan poziv i dalje prolazi
	if res, odgovor := o.posaljiTijelo(t, kljuc, pozivAlata(1, "get_node_status")); res.StatusCode != http.StatusOK || o.izvedeno != 1 {
		t.Errorf("jedan poziv: %d %q, izvedeno %d", res.StatusCode, odgovor, o.izvedeno)
	}
}

// Granica upita je po korisniku: dva ključa iste osobe dijele je, a druga
// osoba ima svoju
func TestMCPGranicaPoKorisniku(t *testing.T) {
	o := novaOkolinaMCP(t)
	ivo, prvi := o.osoba(t, "ivo", true, nil)
	drugi, _, err := o.kljucevi.Izradi(context.Background(), ivo.ID.String(), "drugo računalo")
	if err != nil {
		t.Fatal(err)
	}
	_, anin := o.osoba(t, "ana", true, nil)
	o.server.ogranicenjeMCP = novoOgranicenjeUpita(2, 100, time.Minute)
	for i, k := range []string{prvi, drugi} {
		if res := o.posalji(t, k, nil); res.StatusCode != http.StatusOK {
			t.Fatalf("upit %d: %d", i+1, res.StatusCode)
		}
	}
	if res := o.posalji(t, drugi, nil); res.StatusCode != http.StatusTooManyRequests {
		t.Errorf("treći upit iste osobe drugim ključem: %d", res.StatusCode)
	}
	if res := o.posalji(t, anin, nil); res.StatusCode != http.StatusOK {
		t.Errorf("druga osoba: %d", res.StatusCode)
	}
}

// Odbijeni ključevi se broje po adresi: nakon granice krivi ključ s te
// adrese minutu dobiva 429 umjesto 401, a onda opet 401. Ispravan ključ s
// iste adrese prolazi i tada, jer se ključ provjerava prije adrese.
func TestMCPKriviKljuceviSIsteAdrese(t *testing.T) {
	o := novaOkolinaMCP(t)
	_, kljuc := o.osoba(t, "ivo", true, nil)
	sad := time.Date(2026, 3, 10, 7, 30, 0, 0, time.UTC)
	o.server.odbijeniMCP.sat = func() time.Time { return sad }
	for i := range krivihKljucevaPoAdresi {
		if res := o.posalji(t, "gocop_krivi", nil); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("krivi ključ %d: %d", i+1, res.StatusCode)
		}
	}
	for i := range 2 {
		if res := o.posalji(t, "gocop_krivi", nil); res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" {
			t.Errorf("krivi ključ %d. nakon granice: %d, Retry-After %q", i+1, res.StatusCode, res.Header.Get("Retry-After"))
		}
	}
	if res := o.posalji(t, kljuc, nil); res.StatusCode != http.StatusOK {
		t.Errorf("ispravan ključ s iste adrese nakon granice: %d", res.StatusCode)
	}
	sad = sad.Add(time.Minute)
	if res := o.posalji(t, "gocop_krivi", nil); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("krivi ključ nakon minute: %d", res.StatusCode)
	}
}
