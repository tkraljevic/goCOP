package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// servisSAlatom je servis s jednim alatom koji vidi svatko
func servisSAlatom(t *testing.T, izvedi Izvedba, najdulje time.Duration) (*Servis, *lazniZapis) {
	t.Helper()
	z := &lazniZapis{}
	v := lazneVidljivosti{v: models.Visibility{}}
	s, err := Novi(Postavke{Moduli: v, Zapis: z, NajduljiPoziv: najdulje, Alati: []Alat{{Ime: "whoami", Opis: "probni alat",
		Modul: Uvijek, SamoCita: true, Ulaz: json.RawMessage(`{"type":"object"}`), Izvedi: izvedi}}})
	if err != nil {
		t.Fatal(err)
	}
	return s, z
}

// Rezultat veći od granice ne ide modelu; model dobije grešku s uputom da
// suzi upit, a rezultat malo ispod granice prolazi
func TestMCPPrevelikRezultat(t *testing.T) {
	duljina := NajviseRezultata
	s, _ := servisSAlatom(t, func(context.Context, Korisnik, json.RawMessage) (any, error) {
		return strings.Repeat("a", duljina), nil
	}, 0)
	m := NoviMCP(s, nil, "")
	k := izmisljeni("aanic", vodocuvar())
	if r := m.pozovi(context.Background(), k, "whoami", nil); !r.IsError || !strings.Contains(tekst(t, r), "Suzi upit") ||
		!strings.Contains(tekst(t, r), "\ncurrent_time: ") {
		t.Errorf("prevelik rezultat: greška %v, %.80s", r.IsError, tekst(t, r))
	}
	duljina = NajviseRezultata - 2 // navodnici JSON niza
	if r := m.pozovi(context.Background(), k, "whoami", nil); r.IsError || len(tekst(t, r)) != NajviseRezultata {
		t.Errorf("rezultat na granici: greška %v, %d bajtova", r.IsError, len(tekst(t, r)))
	}
}

// Alat koji radi dulje od granice prekine istek; poziv je zapisan s
// greškom koja kaže koliko je alat smio trajati
func TestPozivDuljiOdGranice(t *testing.T) {
	s, z := servisSAlatom(t, func(ctx context.Context, _ Korisnik, _ json.RawMessage) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, 20*time.Millisecond)
	_, err := s.Pozovi(context.Background(), izmisljeni("aanic", vodocuvar()), "whoami", nil, IzvorMCP)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "nije završio u 20ms") {
		t.Errorf("predug poziv: %v", err)
	}
	if len(z.pozivi) != 1 {
		t.Errorf("zapisano %d poziva", len(z.pozivi))
	}

	// greška alata koja nije istek ide kao greška računala, bez roka
	s, _ = servisSAlatom(t, func(context.Context, Korisnik, json.RawMessage) (any, error) {
		return nil, errIzmisljena
	}, time.Minute)
	_, err = s.Pozovi(context.Background(), izmisljeni("aanic", vodocuvar()), "whoami", nil, IzvorMCP)
	var gr *greskaRacunala
	if !errors.Is(err, errIzmisljena) || !errors.As(err, &gr) || strings.Contains(err.Error(), "nije završio") {
		t.Errorf("greška alata: %v", err)
	}
}

// Niz poruka u jednom zahtjevu se odbija prije izvedbe, kao i tijelo veće od
// granice; tijelo koje se ne da pročitati je 400
func TestJednaPoruka(t *testing.T) {
	for _, c := range []struct {
		ime    string
		tijelo string
		status int
	}{
		{"niz", `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, http.StatusBadRequest},
		{"niz s razmakom", "\r\n [ ]", http.StatusBadRequest},
		{"prevelik", `{"x":"` + strings.Repeat("a", najviseBajtovaZahtjeva) + `"}`, http.StatusRequestEntityTooLarge},
	} {
		w := httptest.NewRecorder()
		if jednaPoruka(w, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(c.tijelo))) || w.Code != c.status {
			t.Errorf("%s: %d", c.ime, w.Code)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/mcp", pokvarenoTijelo{})
	if jednaPoruka(w, r) || w.Code != http.StatusBadRequest {
		t.Errorf("pokvareno tijelo: %d", w.Code)
	}
	r = httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(` {"jsonrpc":"2.0","id":1,"method":"ping"}`))
	if !jednaPoruka(httptest.NewRecorder(), r) {
		t.Fatal("jedna poruka odbijena")
	}
	if b, err := io.ReadAll(r.Body); err != nil || !strings.Contains(string(b), `"ping"`) {
		t.Errorf("tijelo nakon provjere: %q %v", b, err)
	}
	if !jednaPoruka(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/mcp", nil)) {
		t.Error("GET bez tijela odbijen")
	}
}

// pokvarenoTijelo se ne da pročitati
type pokvarenoTijelo struct{}

func (pokvarenoTijelo) Read([]byte) (int, error) { return 0, errIzmisljena }
