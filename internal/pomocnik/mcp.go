package pomocnik

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP poslužitelj (plan „Pomoćnik i MCP”, PR 2): isti sloj alata izlazi
// kao MCP preko Streamable HTTP-a, da ga može koristiti bilo koji program s
// modelom. Poslužitelj je bez stanja: za svaki zahtjev slaže se iznova s
// alatima koje korisnik ključa vidi u tom trenutku, pa ovlasti uvijek
// vrijede kakve su sada. Svaki poziv alata ide kroz Servis.Pozovi (prava,
// moduli i zapis poziva s izvorom „mcp”), i poziv alata koji korisnik ne
// vidi: takav se ne izvodi, a u zapisu ostaje kao odbijen. Sjemenke su i
// MCP prompts, da ih vanjski program učita kao skill.
//
// Tko je korisnik, odlučuje web (osobni ključ, samo lokalna mreža,
// ograničenje upita) i stavlja ga u kontekst sa SKorisnikom.

// IzvorMCP je izvor poziva u zapisu poziva
const IzvorMCP = "mcp"

// predmetakLokalne stoji ispred imena administratorove sjemenke u popisu
// MCP prompts, da se ne sudari s ugrađenom istog imena
const predmetakLokalne = "lokalno-"

// najviseBajtovaZahtjeva: upit alatu je kratak JSON
const najviseBajtovaZahtjeva = 1 << 20

// uputaPosluzitelja ide programu s modelom pri spajanju
const uputaPosluzitelja = "goCOP je program za obranu od poplava. Radiš u ime korisnika čiji je ključ i samo s " +
	"njegovim pravima; sve samo čitaš. Kad odgovor ovisi o korisniku (moja dionica, smijem li ja…), pozovi " +
	"whoami. Kako se nešto radi u programu traži alatom " +
	"search_knowledge ili učitaj prompt kako-raditi-s-gocopom. Podatke uvijek čitaj alatima i navedi izvor. " +
	"Vremena u alatima su naše vrijeme (Europe/Zagreb)."

// uputaUpisa ide uz uputu poslužitelja kad ključ smije upisivati
const uputaUpisa = " Ovaj ključ smije i upisivati, samo alatima za upis. Alat za upis prvo vraća prijedlog i ništa " +
	"ne mijenja. Pokaži korisniku prijedlog i pitaj ga; tek kad izričito potvrdi, pozovi isti alat s oznakom " +
	"prijedloga i confirm=true. Nikad ne potvrđuj sam i ne upisuj ništa što korisnik nije tražio."

// uputaZa je uputa poslužitelja za korisnika
func uputaZa(k Korisnik) string {
	if k.Upis {
		return strings.Replace(uputaPosluzitelja, "; sve samo čitaš.", ".", 1) + uputaUpisa
	}
	return uputaPosluzitelja
}

// Upute su sjemenke koje MCP nudi kao prompts (Znanje)
type Upute interface {
	Sjemenke(ctx context.Context) ([]ZapisSjemenke, error)
}

// MCP je http.Handler za /mcp
type MCP struct {
	servis  *Servis
	upute   Upute
	izdanje string
	h       *mcp.StreamableHTTPHandler
}

type kljucKorisnikaMCP struct{}

type kljucPosluziteljaMCP struct{}

// SKorisnikom stavlja u kontekst korisnika u čije ime MCP radi
func SKorisnikom(ctx context.Context, k Korisnik) context.Context {
	return context.WithValue(ctx, kljucKorisnikaMCP{}, k)
}

// NoviMCP slaže MCP poslužitelj nad servisom i sjemenkama; izdanje je
// inačica programa
func NoviMCP(s *Servis, upute Upute, izdanje string) *MCP {
	m := &MCP{servis: s, upute: upute, izdanje: izdanje}
	m.h = mcp.NewStreamableHTTPHandler(posluziteljZahtjeva, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: najviseBajtovaZahtjeva})
	return m
}

// posluziteljZahtjeva je poslužitelj koji je ServeHTTP složio za zahtjev
func posluziteljZahtjeva(r *http.Request) *mcp.Server {
	srv, _ := r.Context().Value(kljucPosluziteljaMCP{}).(*mcp.Server)
	return srv
}

// ServeHTTP složi poslužitelj za korisnika iz konteksta i preda mu zahtjev
func (m *MCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	k, ok := r.Context().Value(kljucKorisnikaMCP{}).(Korisnik)
	if !ok {
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
		return
	}
	if !jednaPoruka(w, r) {
		return
	}
	srv, err := m.posluzitelj(r.Context(), k)
	if err != nil {
		log.Printf("pomoćnik: MCP za %s nije složen: %v", k.User.Username, err)
		http.Error(w, "Pomoćnik trenutno ne radi. Pokušaj ponovno za koji trenutak.", http.StatusInternalServerError)
		return
	}
	m.h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), kljucPosluziteljaMCP{}, srv)))
}

// PorukaNizaPoziva je odgovor na zahtjev s nizom poruka
const PorukaNizaPoziva = "Niz poziva u jednom zahtjevu nije dopušten. Pošalji pozive jedan po jedan."

// jednaPoruka propušta zahtjev s jednom JSON-RPC porukom. Niz poruka
// (JSON-RPC batch) odbija s 400 prije nego što se ijedna izvede: biblioteka
// ga prima od klijenta starije inačice protokola, a granica upita broji
// zahtjeve, pa bi jedan zahtjev izveo koliko god alata. Inačica protokola
// 2025-06-18 niz je ionako izbacila, a nijedan poznati klijent ga ne šalje.
// Tijelo veće od najviseBajtovaZahtjeva odbija s 413.
func jednaPoruka(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost || r.Body == nil {
		return true
	}
	tijelo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, najviseBajtovaZahtjeva))
	if err != nil {
		var prevelik *http.MaxBytesError
		if errors.As(err, &prevelik) {
			http.Error(w, "Upit je prevelik.", http.StatusRequestEntityTooLarge)
			return false
		}
		http.Error(w, "Upit se ne da pročitati.", http.StatusBadRequest)
		return false
	}
	if t := bytes.TrimLeft(tijelo, " \t\r\n"); len(t) > 0 && t[0] == '[' {
		http.Error(w, PorukaNizaPoziva, http.StatusBadRequest)
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(tijelo))
	return true
}

// posluzitelj su alati koje korisnik sada vidi i sve sjemenke
func (m *MCP) posluzitelj(ctx context.Context, k Korisnik) (*mcp.Server, error) {
	alati, err := m.servis.Alati(ctx, k)
	if err != nil {
		return nil, err
	}
	sjemenke, err := m.upute.Sjemenke(ctx)
	if err != nil {
		return nil, err
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "goCOP", Version: m.izdanje},
		&mcp.ServerOptions{Instructions: uputaZa(k)})
	vidljivi := map[string]bool{}
	for _, a := range alati {
		vidljivi[a.Ime] = true
		srv.AddTool(alatMCP(a), m.izvedba(k, a.Ime))
	}
	for _, s := range sjemenke {
		srv.AddPrompt(promptSjemenke(s), tekstSjemenke(s))
	}
	srv.AddReceivingMiddleware(m.skriveniAlati(k, vidljivi))
	return srv, nil
}

// alatMCP je alat kako ga vidi program s modelom. DestructiveHint prati briše
// li ili zamjenjuje alat postojeće podatke (Alat.Ucinak), a IdempotentHint je
// isključen kad ponovljen isti poziv može još jednom promijeniti stanje.
func alatMCP(a Alat) *mcp.Tool {
	brise := a.Upis && a.Ucinak == UpisMijenja
	t := &mcp.Tool{Name: a.Ime, Description: a.Opis, InputSchema: a.Ulaz,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: a.SamoCita, IdempotentHint: !a.Neidempotentan, DestructiveHint: &brise}}
	if a.SamoMCP {
		t.Meta = mcp.Meta{OznakaSamoMCP: true}
	}
	return t
}

// OznakaSamoMCP je ključ u _meta alata na /mcp koji Letvica ne dobiva
// (Alat.SamoMCP); po njemu ga drugi programi (npr. sakupljač za trening)
// izostavljaju bez popisa napamet
const OznakaSamoMCP = "gocop/samo-mcp"

// izvedba alata za korisnika
func (m *MCP) izvedba(k Korisnik, ime string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return m.pozovi(ctx, k, ime, req.Params.Arguments), nil
	}
}

// skriveniAlati: poziv alata koji korisnik ne vidi (ili ga nema) ide
// kroz Pozovi kao i ostali, pa se ne izvodi, a ostaje u zapisu
func (m *MCP) skriveniAlati(k Korisnik, vidljivi map[string]bool) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, metoda string, req mcp.Request) (mcp.Result, error) {
			if poziv, ok := req.(*mcp.CallToolRequest); ok && !vidljivi[poziv.Params.Name] {
				return m.pozovi(ctx, k, poziv.Params.Name, poziv.Params.Arguments), nil
			}
			return next(ctx, metoda, req)
		}
	}
}

// pozovi izvodi alat kroz servis; greška alata ide modelu kao tekst
func (m *MCP) pozovi(ctx context.Context, k Korisnik, ime string, ulaz json.RawMessage) *mcp.CallToolResult {
	if len(ulaz) == 0 || string(ulaz) == "null" {
		ulaz = json.RawMessage(`{}`)
	}
	rez, err := m.servis.Pozovi(ctx, k, ime, ulaz, IzvorMCP)
	if err != nil {
		return rezultatAlata(m.servis.GreskaRezultata(err.Error()), true)
	}
	b, err := m.servis.JSONRezultata(rez)
	if err != nil {
		return rezultatAlata(m.servis.GreskaRezultata("odgovor alata nije JSON: "+err.Error()), true)
	}
	if len(b) > NajviseRezultata {
		return rezultatAlata(m.servis.GreskaRezultata(fmt.Sprintf("Rezultat alata %s je prevelik (%d bajtova, najviše %d). Suzi upit: %s.",
			ime, len(b), NajviseRezultata, savjetSuzenja(ime))), true)
	}
	return rezultatAlata(string(b), false)
}

// savjetSuzenja kaže čime se suzi upit alata kojemu je rezultat prevelik
func savjetSuzenja(ime string) string {
	switch ime {
	case "get_readings":
		return "kraće razdoblje (from/to) ili manji limit"
	case "list_events":
		return "manji limit, filtar ili kraće razdoblje (from/to)"
	case "list_bug_reports":
		return "manji limit, stanje (state), vrsta (kind) ili since"
	}
	return "upit, voda, područje ili kraće razdoblje"
}

// NajviseRezultata je najveći rezultat jednog alata na /mcp, u bajtovima
// JSON-a. To je zadnja obrana za sve alate: čuva model i računalo od
// rezultata bez kraja. Alat čiji popis uredan upit može napuhati preko nje
// skrati se sam (get_readings, list_events i list_bug_reports, staneNajvise).
const NajviseRezultata = 64 << 10

// rezultatAlata je odgovor alata kao jedan tekst
func rezultatAlata(tekst string, greska bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: tekst}}, IsError: greska}
}

// imePrompta: ugrađena sjemenka pod svojim imenom, administratorova s
// predmetkom
func imePrompta(s ZapisSjemenke) string {
	if s.Vrsta == VrstaAdministrator {
		return predmetakLokalne + s.Ime
	}
	return s.Ime
}

// promptSjemenke je sjemenka u popisu prompts: ime, naslov i kad se koristi
func promptSjemenke(s ZapisSjemenke) *mcp.Prompt {
	return &mcp.Prompt{Name: imePrompta(s), Title: s.Naslov, Description: s.Kada}
}

// tekstSjemenke vraća uputu kao jednu poruku
func tekstSjemenke(s ZapisSjemenke) mcp.PromptHandler {
	tekst := "# " + s.Naslov + "\n\nKad se koristi: " + s.Kada + "\n\n" + s.Tekst
	return func(context.Context, *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return &mcp.GetPromptResult{Description: s.Kada,
			Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: tekst}}}}, nil
	}
}
