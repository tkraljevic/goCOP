package pomocnik

// Veza s jezičnim modelom za razgovor s Letvicom (plan „Letvica: demo
// izdanje”, PR 1). Model se zove preko API-ja u obliku OpenAI
// (/chat/completions, tools, tool_calls), kakav daju lokalni poslužitelji
// modela (llama-server, mlx_lm.server, oMLX). Bez SDK-a, samo net/http.
// Davatelj nije ugrađen: adresa, model i ključ su samo u datoteci uz bazu
// (Odluke (3. 12. 2026.): demo radi na lokalnom modelu s adapterom).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Poruka je jedna poruka razgovora s modelom
type Poruka struct {
	Role             string      `json:"role"`
	Content          string      `json:"content"`
	ReasoningContent string      `json:"reasoning_content,omitempty"`
	ToolCalls        []PozivAlat `json:"tool_calls,omitempty"`
	ToolCallID       string      `json:"tool_call_id,omitempty"`
}

// PozivAlat je poziv alata koji je model zatražio; argumenti su JSON kao
// tekst, kako ih model pošalje
type PozivAlat struct {
	ID       string        `json:"id"`
	Type     string        `json:"type"`
	Function FunkcijaPoziv `json:"function"`
}

// FunkcijaPoziv je ime alata i argumenti poziva
type FunkcijaPoziv struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// OpisAlata je alat kako ga model vidi
type OpisAlata struct {
	Type     string       `json:"type"`
	Function FunkcijaAlat `json:"function"`
}

// FunkcijaAlat je ime, opis i shema ulaza alata
type FunkcijaAlat struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
}

// IzborAlata kaže modelu mora li pozvati alat (tool_choice)
type IzborAlata string

// Izbori alata: obavezan poziv ili po volji modela
const (
	AlatObavezan IzborAlata = "required"
	AlatPoIzboru IzborAlata = "auto"
)

// Davatelj je model koji odgovara na razgovor: tekstom ili pozivima alata
type Davatelj interface {
	Odgovori(ctx context.Context, poruke []Poruka, alati []OpisAlata, izbor IzborAlata) (Poruka, error)
	// Naziv je ime modela za korisnika
	Naziv() string
	// Vanjski: pitanje ide s ovog računala i iz lokalne mreže
	Vanjski() bool
}

// PostavkeModela su adresa API-ja, ime modela i ključ (prazan za lokalni
// poslužitelj bez ključa); Naziv je ime za korisnika, prazno je ime
// modela. Ključ se ne piše u datoteku postavki nego u svoju (postavke_modela.go).
type PostavkeModela struct {
	Adresa string `json:"adresa"`
	Model  string `json:"model"`
	Naziv  string `json:"naziv,omitempty"`
	// Otisak upute i alata uz koje je model (adapter) učen (otisak.go)
	Otisak string `json:"otisak,omitempty"`
	// Verzija modela (adaptera), npr. "0.1": dodjeljuje je učenje,
	// zasebno od izdanja programa; program je samo pokazuje
	Verzija string `json:"verzija,omitempty"`
	Kljuc   string `json:"-"`

	// Razmisljanje uključuje razmišljanje modela prije odgovora. Kad ga
	// nema, upit izričito traži odgovor bez razmišljanja: Qwenov predložak
	// inače razmišlja sam od sebe, tri do četiri puta sporije (odluka
	// glavnog agenta, 5. 12. 2026.)
	Razmisljanje bool `json:"razmisljanje,omitempty"`
}

// RokOdgovoraModela je krajnja granica jednog upita modelu. Lokalni model
// na sporom računalu zna raditi minutama (iskustvo iz goEMM-a: svaki kraći
// rok jednom je prekinuo odgovor koji bi stigao), a pravi prekid dolazi
// kontekstom zahtjeva.
const RokOdgovoraModela = 10 * time.Minute

// Ton odgovora: nisko, da odgovor bude stalan, i granica duljine; uz
// razmišljanje veća, jer i ono troši izlaz (ispit AI TRENINGA, 5. 12. 2026.:
// razmišljanje do 1536 tokena ne reže nijedno pitanje)
const (
	temperaturaModela                   = 0.3
	najviseTokenaOdgovora               = 1500
	najviseTokenaOdgovoraUzRazmisljanje = 2048
)

// najviseBajtovaOdgovora je granica odgovora modela
const najviseBajtovaOdgovora = 4 << 20

// ModelAPI je model na adresi API-ja u obliku OpenAI
type ModelAPI struct {
	p       PostavkeModela
	host    string
	klijent *http.Client
}

// NoviModelAPI provjerava postavke i slaže model; klijent nil je obični
// klijent s rokom RokOdgovoraModela
func NoviModelAPI(p PostavkeModela, klijent *http.Client) (*ModelAPI, error) {
	u, err := url.Parse(p.Adresa)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("adresa modela %q nije http(s) adresa", p.Adresa)
	}
	if strings.TrimSpace(p.Model) == "" {
		return nil, errors.New("nije upisano ime modela")
	}
	if klijent == nil {
		klijent = &http.Client{Timeout: RokOdgovoraModela}
	}
	return &ModelAPI{p: p, host: u.Hostname(), klijent: klijent}, nil
}

// Naziv je upisani naziv ili ime modela
func (m *ModelAPI) Naziv() string {
	if n := strings.TrimSpace(m.p.Naziv); n != "" {
		return n
	}
	return m.p.Model
}

// Vanjski: adresa nije ovo računalo ni privatna mreža (ni Tailscale)
func (m *ModelAPI) Vanjski() bool {
	return !lokalnaAdresa(m.host)
}

// mrezaTailscale su adrese Tailscalea (CGNAT, 100.64.0.0/10)
var mrezaTailscale = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// lokalnaAdresa: localhost, petlja, privatne i Tailscale adrese (CGNAT)
func lokalnaAdresa(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || mrezaTailscale.Contains(ip)
}

type upitModelu struct {
	Model       string      `json:"model"`
	Messages    []Poruka    `json:"messages"`
	Tools       []OpisAlata `json:"tools,omitempty"`
	ToolChoice  IzborAlata  `json:"tool_choice,omitempty"`
	Stream      bool        `json:"stream"`
	Temperature float64     `json:"temperature"`
	MaxTokens   int         `json:"max_tokens"`
	// ChatTemplateKwargs ide predlošku razgovora na poslužitelju modela
	// (llama-server s --jinja); enable_thinking se šalje uvijek
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs"`
}

type odgovorModela struct {
	Choices []struct {
		Message struct {
			Content          *string     `json:"content"`
			ReasoningContent string      `json:"reasoning_content"`
			ToolCalls        []PozivAlat `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// upit je tijelo upita modelu; bez alata tool_choice ne ide u upit
func (m *ModelAPI) upit(poruke []Poruka, alati []OpisAlata, izbor IzborAlata) upitModelu {
	tokena := najviseTokenaOdgovora
	if m.p.Razmisljanje {
		tokena = najviseTokenaOdgovoraUzRazmisljanje
	}
	if len(alati) == 0 {
		izbor = ""
	}
	return upitModelu{Model: m.p.Model, Messages: poruke, Tools: alati, ToolChoice: izbor,
		Temperature: temperaturaModela, MaxTokens: tokena,
		ChatTemplateKwargs: map[string]any{"enable_thinking": m.p.Razmisljanje}}
}

// Odgovori šalje razgovor i alate i vraća poruku modela
func (m *ModelAPI) Odgovori(ctx context.Context, poruke []Poruka, alati []OpisAlata, izbor IzborAlata) (Poruka, error) {
	tijelo, err := json.Marshal(m.upit(poruke, alati, izbor))
	if err != nil {
		return Poruka{}, err
	}
	b, status, err := m.posalji(ctx, tijelo)
	if err != nil {
		return Poruka{}, err
	}
	var o odgovorModela
	if err := json.Unmarshal(b, &o); err != nil {
		return Poruka{}, fmt.Errorf("model je odgovorio %d, a odgovor nije JSON: %s", status, skrati(string(b)))
	}
	if o.Error != nil && o.Error.Message != "" {
		return Poruka{}, fmt.Errorf("model je odbio upit: %s", skrati(o.Error.Message))
	}
	if status != http.StatusOK {
		return Poruka{}, fmt.Errorf("model je odgovorio %d: %s", status, skrati(string(b)))
	}
	if len(o.Choices) == 0 {
		return Poruka{}, errors.New("model: odgovor bez choices")
	}
	msg := o.Choices[0].Message
	p := Poruka{Role: "assistant", ReasoningContent: msg.ReasoningContent, ToolCalls: msg.ToolCalls}
	if msg.Content != nil {
		p.Content = *msg.Content
	}
	return p, nil
}

// posalji šalje upit na /chat/completions i vraća tijelo i status
// odgovora; ključ ne ide u grešku
func (m *ModelAPI) posalji(ctx context.Context, tijelo []byte) ([]byte, int, error) {
	adresa := strings.TrimRight(m.p.Adresa, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, adresa, bytes.NewReader(tijelo))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if m.p.Kljuc != "" {
		req.Header.Set("Authorization", "Bearer "+m.p.Kljuc)
	}
	res, err := m.klijent.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("model se ne javlja: %w", err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, najviseBajtovaOdgovora))
	if err != nil {
		return nil, 0, fmt.Errorf("odgovor modela se ne čita: %w", err)
	}
	return b, res.StatusCode, nil
}
