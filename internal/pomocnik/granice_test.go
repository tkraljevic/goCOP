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

// Skupni upis koji istekne nakon roka vraća u poruci koliko je već upisano,
// da upis nije završio i da prije ponavljanja treba pogledati stranicu letve,
// a trag djelomičnog upisa ostaje u zapisu poziva. Kad se veza prekine usred
// upisa (otkazan kontekst), poziv se ipak zapiše u bazu s tragom upisanog.
func TestSkupniUpisPrekinutNaPola(t *testing.T) {
	o := novaOkolinaRegistara(t)
	k := upisniKorisnik(korisnik("admin", true))
	kad := time.Date(2026, 3, 10, 7, 0, 0, 0, time.UTC)

	upisniServis := func(izvedi Izvedba, najdulje time.Duration) *Servis {
		s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), NajduljiPoziv: najdulje,
			Alati: []Alat{{Ime: "record_manual_readings", Opis: "probni skupni upis",
				Modul: Uvijek, Upis: true, Ucinak: UpisSamoDodaje, Ulaz: json.RawMessage(`{"type":"object"}`), Izvedi: izvedi}}})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	// 1) Istek roka nakon 2 upisana očitanja (bez čekanja od 30 s)
	sRok := upisniServis(func(ctx context.Context, _ Korisnik, _ json.RawMessage) (any, error) {
		<-ctx.Done()
		out := &UpisRucnihJa{Station: "Brdo", Code: "p-brdo", Added: []RucnoJa{
			{At: kad, ManualCm: 120}, {At: kad.Add(time.Hour), ManualCm: 125},
		}}
		return out, ctx.Err()
	}, 20*time.Millisecond)

	_, err := sRok.Pozovi(context.Background(), k, "record_manual_readings", json.RawMessage(`{"proposal":"p-1","confirm":true}`), IzvorMCP)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("očekivan DeadlineExceeded, dobiveno %v", err)
	}
	for _, want := range []string{"upis nije završio", "2 očitanja", "Brdo", "stranicu letve"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("poruka isteka %q ne sadrži %q", err.Error(), want)
		}
	}
	var ulaz string
	if err := o.baza.QueryRow(`SELECT ulaz FROM pomocnik_pozivi ORDER BY id DESC LIMIT 1`).Scan(&ulaz); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ulaz, "record_manual_readings p-brdo: upisano 2") {
		t.Errorf("zapis poziva kod isteka nema trag upisanog: %q", ulaz)
	}

	// 2) Prekid veze usred upisa (otkazan roditeljski kontekst): poziv se ipak
	// zapisuje u bazu s tragom već upisanog.
	ctx, otkazi := context.WithCancel(context.Background())
	sPrekid := upisniServis(func(ctx context.Context, _ Korisnik, _ json.RawMessage) (any, error) {
		otkazi()
		<-ctx.Done()
		out := &UpisRucnihJa{Station: "Brdo", Code: "p-brdo", Added: []RucnoJa{{At: kad, ManualCm: 130}}}
		return out, upitaZbog(ctx.Err(), "Prekinuto nakon 1 očitanja.")
	}, time.Second)

	var prije int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM pomocnik_pozivi`).Scan(&prije); err != nil {
		t.Fatal(err)
	}
	if _, err := sPrekid.Pozovi(ctx, k, "record_manual_readings", json.RawMessage(`{"proposal":"p-2","confirm":true}`), IzvorMCP); !errors.Is(err, context.Canceled) {
		t.Fatalf("očekivan Canceled, dobiveno %v", err)
	}
	var poslije int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM pomocnik_pozivi`).Scan(&poslije); err != nil {
		t.Fatal(err)
	}
	if poslije != prije+1 {
		t.Fatalf("poziv kod prekida veze nije zapisan (prije=%d, poslije=%d)", prije, poslije)
	}
	if err := o.baza.QueryRow(`SELECT ulaz FROM pomocnik_pozivi ORDER BY id DESC LIMIT 1`).Scan(&ulaz); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ulaz, "record_manual_readings p-brdo: upisano 1") {
		t.Errorf("zapis poziva kod prekida veze nema trag upisanog: %q", ulaz)
	}

	// 3) Istek kod ispravka dnevnika i općenitog alata s tragom
	errDnevnik := greskaIsteka("correct_journal_entries", 30*time.Second, &UpisIspravkaJa{
		Journal: "Dnevnik COP-a, ožujak 2026.",
		Applied: []IspravakZapisaJa{{Entry: 1, Field: "text", Old: "a", New: "b"}},
	})
	if !strings.Contains(errDnevnik.Error(), "1 polje") || !strings.Contains(errDnevnik.Error(), "pogledaj dnevnik") {
		t.Errorf("poruka isteka za dnevnik: %v", errDnevnik)
	}
	errOpci := greskaIsteka("update_station", 30*time.Second, &UpisLetveJa{
		Station: "Brdo", Code: "p-brdo",
		Changes: []PromjenaJa{{Field: "stationing", Old: "", New: "rkm 1+000"}},
	})
	if !strings.Contains(errOpci.Error(), "upis nije završio") || !strings.Contains(errOpci.Error(), "update_station p-brdo") {
		t.Errorf("poruka isteka za opći upis: %v", errOpci)
	}
}
