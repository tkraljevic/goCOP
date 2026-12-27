package pomocnik

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gocop/internal/models"
)

// mcpOkolina je MCP poslužitelj nad pravim znanjem i zapisom poziva, s
// korisnikom kojeg test zada (nil: bez korisnika)
type mcpOkolina struct {
	o        *okolina
	korisnik *Korisnik
	url      string
	izvedeno int // izvedbe alata get_node_status (modul Administracija)
}

func novaMCPOkolina(t *testing.T, moduli Vidljivost, upute Upute) *mcpOkolina {
	t.Helper()
	m := &mcpOkolina{o: novaOkolina(t)}
	if upute == nil {
		upute = m.o.znanje
	}
	alati := append(OsnovniAlati(Izvori{Ustroj: m.o.ustroj, Moduli: moduli, Znanje: m.o.znanje}),
		alatModula("get_node_status", models.ModuleAdmin, &m.izvedeno),
		Alat{Ime: "list_stations", Opis: "probni alat bez JSON odgovora", Modul: models.ModuleReadings, SamoCita: true,
			Ulaz:   []byte(`{"type":"object"}`),
			Izvedi: func(context.Context, Korisnik, json.RawMessage) (any, error) { return make(chan int), nil }})
	s, err := Novi(Postavke{Alati: alati, Moduli: moduli, Zapis: NoviZapisPoziva(m.o.baza)})
	if err != nil {
		t.Fatal(err)
	}
	h := NoviMCP(s, upute, "0.0.0-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.korisnik != nil {
			r = r.WithContext(SKorisnikom(r.Context(), *m.korisnik))
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	m.url = srv.URL
	return m
}

// spoji otvara MCP klijenta iz iste biblioteke
func (m *mcpOkolina) spoji(t *testing.T) (*mcp.ClientSession, error) {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "proba", Version: "1"}, nil)
	return c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: m.url, MaxRetries: -1}, nil)
}

// tekst je prvi tekst odgovora alata
func tekst(t *testing.T, r *mcp.CallToolResult) string {
	t.Helper()
	if len(r.Content) != 1 {
		t.Fatalf("odgovor alata: %+v", r.Content)
	}
	return r.Content[0].(*mcp.TextContent).Text
}

// MCP nudi alate koje korisnik vidi i sjemenke kao prompts. Alat modula
// koji korisnik nema ne vidi se i ne izvodi, a poziv ostaje u zapisu.
func TestMCPAlatiIPrompts(t *testing.T) {
	m := novaMCPOkolina(t, lazneVidljivosti{v: models.Visibility{models.ModuleReadings: true}}, nil)
	k := izmisljeni("aanic", vodocuvar())
	m.korisnik = &k
	if err := m.o.znanje.SpremiSjemenkuAdministratora(context.Background(), Sjemenka{Ime: "spajanje-preko-mcp-a",
		Naslov: "Pravila područja", Kada: "uvijek", Tekst: "Pravilo područja P."}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cs, err := m.spoji(t)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	if upute := cs.InitializeResult().Instructions; !strings.Contains(upute, "whoami") {
		t.Errorf("upute poslužitelja: %q", upute)
	}
	alati, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var imena []string
	for _, a := range alati.Tools {
		imena = append(imena, a.Name)
		if a.Annotations == nil || !a.Annotations.ReadOnlyHint {
			t.Errorf("alat %s nije označen kao samo čitanje", a.Name)
		}
	}
	if !slices.Equal(imena, []string{"calculate", "list_stations", "read_help", "search_knowledge", "whoami"}) {
		t.Errorf("alati: %v", imena)
	}

	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "whoami"})
	if err != nil || r.IsError {
		t.Fatalf("whoami: %+v, %v", r, err)
	}
	var ja Ja
	if err := json.Unmarshal([]byte(tekst(t, r)), &ja); err != nil || ja.Username != "aanic" {
		t.Errorf("whoami: %+v, %v", ja, err)
	}
	r, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "search_knowledge", Arguments: map[string]any{"query": "stadij obrane"}})
	if err != nil || r.IsError || !strings.Contains(tekst(t, r), "results") {
		t.Errorf("search_knowledge: %+v, %v", r, err)
	}
	// alat koji ne vrati JSON: greška modelu, ne pad
	r, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_stations"})
	if err != nil || !r.IsError || !strings.Contains(tekst(t, r), "nije JSON") || !strings.Contains(tekst(t, r), "\ncurrent_time: ") {
		t.Errorf("list_stations: %+v, %v", r, err)
	}
	// skriven i nepoznat alat
	for _, ime := range []string{"get_node_status", "nema_ga"} {
		r, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: ime})
		if err != nil || !r.IsError || !strings.Contains(tekst(t, r), "\ncurrent_time: ") {
			t.Errorf("%s: %+v, %v", ime, r, err)
		}
	}
	if m.izvedeno != 0 {
		t.Errorf("alat modula Administracija izveden %d puta", m.izvedeno)
	}
	pozivi := map[string]string{}
	rows, err := m.o.baza.Query(`SELECT alat, ishod FROM pomocnik_pozivi WHERE izvor = ?`, IzvorMCP)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var alat, ish string
		if err := rows.Scan(&alat, &ish); err != nil {
			t.Fatal(err)
		}
		pozivi[alat] = ish
	}
	rows.Close()
	want := map[string]string{"whoami": IshodUspjeh, "search_knowledge": IshodUspjeh, "list_stations": IshodUspjeh,
		"get_node_status": IshodOdbijen, "nema_ga": IshodNepoznat}
	for alat, ish := range want {
		if pozivi[alat] != ish {
			t.Errorf("zapis poziva %s: %q, želim %q (%v)", alat, pozivi[alat], ish, pozivi)
		}
	}

	prompts, err := cs.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var promptImena []string
	for _, p := range prompts.Prompts {
		promptImena = append(promptImena, p.Name)
	}
	if !slices.Contains(promptImena, "kako-raditi-s-gocopom") || !slices.Contains(promptImena, "lokalno-spajanje-preko-mcp-a") ||
		!slices.Contains(promptImena, "spajanje-preko-mcp-a") {
		t.Errorf("prompts: %v", promptImena)
	}
	p, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "kako-raditi-s-gocopom"})
	if err != nil || len(p.Messages) != 1 || p.Description == "" {
		t.Fatalf("prompt: %+v, %v", p, err)
	}
	if txt := p.Messages[0].Content.(*mcp.TextContent).Text; !strings.HasPrefix(txt, "# Kako raditi s goCOP-om") || !strings.Contains(txt, "`whoami`") {
		t.Errorf("tekst prompta: %q", txt)
	}
}

// lazneUpute javljaju grešku
type lazneUpute struct{}

func (lazneUpute) Sjemenke(context.Context) ([]ZapisSjemenke, error) { return nil, errIzmisljena }

// Bez korisnika 401; kad se alati ili sjemenke ne mogu pročitati, 500
func TestMCPBezKorisnikaIGreske(t *testing.T) {
	m := novaMCPOkolina(t, lazneVidljivosti{v: models.Visibility{}}, nil)
	odgovor := func() int {
		t.Helper()
		r, err := http.Post(m.url, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	if c := odgovor(); c != http.StatusUnauthorized {
		t.Errorf("bez korisnika: %d", c)
	}
	if _, err := m.spoji(t); err == nil {
		t.Error("klijent bez korisnika spojen")
	}
	// isključen račun: Alati javlja grešku
	k := izmisljeni("iskljucen")
	k.User.IsActive = false
	m.korisnik = &k
	if c := odgovor(); c != http.StatusInternalServerError {
		t.Errorf("isključen račun: %d", c)
	}

	m = novaMCPOkolina(t, lazneVidljivosti{v: models.Visibility{}}, lazneUpute{})
	k = izmisljeni("aanic", vodocuvar())
	m.korisnik = &k
	if c := odgovor(); c != http.StatusInternalServerError {
		t.Errorf("bez sjemenki: %d", c)
	}
}

// Prazan ulaz alata je prazan objekt
func TestMCPPrazanUlaz(t *testing.T) {
	o := novaOkolina(t)
	v := lazneVidljivosti{v: models.Visibility{}}
	s, err := Novi(Postavke{Alati: OsnovniAlati(Izvori{Ustroj: o.ustroj, Moduli: v, Znanje: o.znanje}), Moduli: v, Zapis: &lazniZapis{}})
	if err != nil {
		t.Fatal(err)
	}
	m := NoviMCP(s, o.znanje, "")
	for _, ulaz := range []json.RawMessage{nil, json.RawMessage(`null`)} {
		if r := m.pozovi(context.Background(), izmisljeni("aanic", vodocuvar()), "whoami", ulaz); r.IsError {
			t.Errorf("ulaz %q: %s", ulaz, tekst(t, r))
		}
	}
}

// Sjemenke iz baze: ugrađene pa administratorove; greška baze se vraća
func TestZnanjeSjemenke(t *testing.T) {
	o := novaOkolina(t)
	ctx := context.Background()
	if err := o.znanje.SpremiSjemenkuAdministratora(ctx, Sjemenka{Ime: "aaa-lokalna", Naslov: "Lokalna", Alati: []string{"whoami"},
		Kada: "uvijek", Tekst: "Tekst."}); err != nil {
		t.Fatal(err)
	}
	s, err := o.znanje.Sjemenke(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ugradjene, err := UgradjeneSjemenke()
	if err != nil {
		t.Fatal(err)
	}
	if len(s) != len(ugradjene)+1 {
		t.Fatalf("sjemenki %d", len(s))
	}
	zadnja := s[len(s)-1]
	if zadnja.Vrsta != VrstaAdministrator || zadnja.Ime != "aaa-lokalna" || !slices.Equal(zadnja.Alati, []string{"whoami"}) {
		t.Errorf("administratorova nije zadnja: %+v", zadnja)
	}
	if s[0].Vrsta != VrstaUgradjena {
		t.Errorf("prva: %+v", s[0])
	}
	// redak koji se ne da pročitati (naslov bez vrijednosti)
	for _, q := range []string{`ALTER TABLE sjemenke RENAME TO sjemenke_stare`,
		`CREATE TABLE sjemenke (vrsta TEXT, ime TEXT, naslov TEXT, alati TEXT, kada TEXT, tekst TEXT)`,
		`INSERT INTO sjemenke VALUES ('ugradjena', 'bez-naslova', NULL, '', '', '')`} {
		if _, err := o.znanje.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := o.znanje.Sjemenke(ctx); err == nil {
		t.Error("redak bez naslova pročitan")
	}
	if err := o.znanje.Zatvori(); err != nil {
		t.Fatal(err)
	}
	if _, err := o.znanje.Sjemenke(ctx); err == nil {
		t.Error("Sjemenke bez baze")
	}
}

// Alati koji brišu ili zamjenjuju postojeće podatke imaju DestructiveHint=true,
// a alat koji samo dodaje nove zapise ima false; alat čiji ponovljen isti
// poziv opet mijenja tekst ima IdempotentHint=false.
func TestMCPAlatiUpisaOznake(t *testing.T) {
	zelim := map[string]struct {
		brise      bool
		idempotent bool
	}{
		"update_station":           {brise: true, idempotent: true},
		"set_watercourse_line":     {brise: true, idempotent: true},
		"correct_journal_entries":  {brise: true, idempotent: false},
		"record_manual_readings":   {brise: false, idempotent: true},
		"correct_station_readings": {brise: true, idempotent: true},
	}
	alati := AlatiUpisa(IzvoriUpisa{})
	if len(alati) != len(zelim) {
		t.Fatalf("broj alata za upis %d, u provjeri %d", len(alati), len(zelim))
	}
	for _, a := range alati {
		o, ima := zelim[a.Ime]
		if !ima {
			t.Fatalf("novi alat za upis %q nije naveden u provjeri oznaka", a.Ime)
		}
		mt := alatMCP(a)
		if mt.Annotations == nil || mt.Annotations.DestructiveHint == nil {
			t.Fatalf("alat %s nema MCP oznake", a.Ime)
		}
		if mt.Annotations.ReadOnlyHint {
			t.Errorf("alat za upis %s ima ReadOnlyHint=true", a.Ime)
		}
		if *mt.Annotations.DestructiveHint != o.brise {
			t.Errorf("alat %s: DestructiveHint=%v, želim %v", a.Ime, *mt.Annotations.DestructiveHint, o.brise)
		}
		if mt.Annotations.IdempotentHint != o.idempotent {
			t.Errorf("alat %s: IdempotentHint=%v, želim %v", a.Ime, mt.Annotations.IdempotentHint, o.idempotent)
		}
	}
	// Alat za upis bez zadanog učinka ne smije proći registraciju servisa.
	izvedba := func(context.Context, Korisnik, json.RawMessage) (any, error) { return nil, nil }
	bezUcinka := Alat{Ime: "novi_upis", Opis: "probni", Modul: Uvijek, Upis: true, Ulaz: json.RawMessage(`{}`), Izvedi: izvedba}
	if _, err := Novi(Postavke{Alati: []Alat{bezUcinka}, Moduli: lazneVidljivosti{}, Zapis: &lazniZapis{}}); err == nil {
		t.Error("novi alat za upis bez Ucinak prošao je Novi")
	}
	// Alat koji samo čita i SamoMCP ostaje ne-destruktivan i idempotentan.
	cita := Alat{Ime: "get_proba", Opis: "probni", Modul: Uvijek, SamoCita: true, SamoMCP: true, Ulaz: json.RawMessage(`{}`), Izvedi: izvedba}
	mc := alatMCP(cita)
	if !mc.Annotations.ReadOnlyHint || *mc.Annotations.DestructiveHint || !mc.Annotations.IdempotentHint || mc.Meta[OznakaSamoMCP] != true {
		t.Errorf("alat koji samo čita: %+v %+v", mc.Annotations, mc.Meta)
	}
}
