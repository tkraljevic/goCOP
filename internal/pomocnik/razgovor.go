package pomocnik

// Razgovor s Letvicom (plan „Letvica: demo izdanje”, PR 1): korisnik pita,
// model čita goCOP alatima pomoćnika i odgovara. Model vidi samo alate
// koje korisnik vidi, a svaki poziv ide kroz Servis.Pozovi (prava, moduli
// i zapis poziva s izvorom „letvica”). Ništa se ne sprema: alati samo
// čitaju, a razgovor ne ostaje u bazi.
//
// Uputa ne kaže da je Letvica naučena za obranu od poplava (Odluke
// (30. 11. 2026.)): to smije tek model s našim adapterom. U demu je
// Letvica obični model s alatima i to tako i kaže.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gocop/internal/models"
)

// IzvorLetvica je izvor poziva u zapisu poziva
const IzvorLetvica = "letvica"

// Granice razgovora
const (
	// najviseKoraka je broj odgovora modela s pozivima alata u jednom
	// pitanju; nakon toga mora odgovoriti s onim što je pročitao
	najviseKoraka = 8
	// najviseZnakovaRezultata je granica jednog rezultata alata za model
	najviseZnakovaRezultata = 12000
	// najviseZnakovaPovijesti je granica ranijih pitanja i odgovora;
	// najnovije pitanje nikad ne otpada (iskustvo iz goEMM-a)
	najviseZnakovaPovijesti = 12000
	// najviseZnakovaPitanja je granica jednog pitanja
	najviseZnakovaPitanja = 2000
)

// Greške razgovora
var (
	ErrPraznoPitanje = errors.New("pitanje je prazno")
	ErrBezOdgovora   = errors.New("model nije dao odgovor")
)

// Izmjena je jedna ranija poruka razgovora: Uloga je "user" ili
// "assistant"
type Izmjena struct {
	Uloga string `json:"uloga"`
	Tekst string `json:"tekst"`
}

// Odgovor Letvice: tekst, alati koje je pozvala (redom, bez ponavljanja),
// koji je model odgovorio i je li vanjski
type Odgovor struct {
	Tekst     string   `json:"tekst"`
	Pogledala []string `json:"pogledala,omitempty"`
	Model     string   `json:"model"`
	Vanjski   bool     `json:"vanjski"`
}

// Razgovor povezuje model i sloj alata
type Razgovor struct {
	servis *Servis
	model  Davatelj
	sat    func() time.Time
}

// NoviRazgovor slaže razgovor; sat nil je time.Now
func NoviRazgovor(s *Servis, m Davatelj, sat func() time.Time) *Razgovor {
	if sat == nil {
		sat = time.Now
	}
	return &Razgovor{servis: s, model: m, sat: sat}
}

// Pitaj odgovara na pitanje korisnika uz raniji razgovor
func (r *Razgovor) Pitaj(ctx context.Context, k Korisnik, pitanje string, povijest []Izmjena) (Odgovor, error) {
	pitanje = strings.TrimSpace(pitanje)
	if pitanje == "" {
		return Odgovor{}, ErrPraznoPitanje
	}
	alati, err := r.servis.Alati(ctx, k)
	if err != nil {
		return Odgovor{}, err
	}
	poruke := append([]Poruka{{Role: "system", Content: uputaLetvice(r.sat())}}, ogranicenaPovijest(povijest)...)
	poruke = append(poruke, Poruka{Role: "user", Content: skratiNa(pitanje, najviseZnakovaPitanja)})
	t := tijekRazgovora{r: r, k: k, poruke: poruke, opisi: opisiAlata(alati), vidjeno: map[string]bool{}}
	tekst, err := t.vodi(ctx)
	if err != nil {
		return Odgovor{}, err
	}
	return Odgovor{Tekst: tekst, Pogledala: t.pogledala, Model: r.model.Naziv(), Vanjski: r.model.Vanjski()}, nil
}

// tijekRazgovora je jedno pitanje: poruke do sada i alati koje je model
// pozvao
type tijekRazgovora struct {
	r         *Razgovor
	k         Korisnik
	poruke    []Poruka
	opisi     []OpisAlata
	pogledala []string
	vidjeno   map[string]bool
}

// vodi pita model dok ne odgovori tekstom; nakon najviseKoraka traži
// odgovor bez alata
func (t *tijekRazgovora) vodi(ctx context.Context) (string, error) {
	for range najviseKoraka {
		odg, err := t.r.model.Odgovori(ctx, t.poruke, t.opisi)
		if err != nil {
			return "", err
		}
		if len(odg.ToolCalls) == 0 {
			return gotovOdgovor(odg)
		}
		t.poruke = append(t.poruke, odg)
		for _, p := range odg.ToolCalls {
			t.poruke = append(t.poruke, Poruka{Role: "tool", ToolCallID: p.ID, Content: t.izvedi(ctx, p)})
		}
	}
	t.poruke = append(t.poruke, Poruka{Role: "user", Content: "Više ne zovi alate. Odgovori sada samo s onim " +
		"što si već pročitala, a za ostalo reci da nisi stigla provjeriti."})
	odg, err := t.r.model.Odgovori(ctx, t.poruke, nil)
	if err != nil {
		return "", err
	}
	return gotovOdgovor(odg)
}

// gotovOdgovor je tekst odgovora bez praznina; prazan je greška
func gotovOdgovor(p Poruka) (string, error) {
	tekst := strings.TrimSpace(p.Content)
	if tekst == "" {
		return "", ErrBezOdgovora
	}
	return tekst, nil
}

// izvedi poziva alat u ime korisnika; greška ide modelu kao tekst, da je
// može objasniti
func (t *tijekRazgovora) izvedi(ctx context.Context, p PozivAlat) string {
	ulaz := json.RawMessage(strings.TrimSpace(p.Function.Arguments))
	if len(ulaz) == 0 || string(ulaz) == "null" {
		ulaz = json.RawMessage(`{}`)
	}
	if !json.Valid(ulaz) {
		return "Greška: argumenti poziva nisu ispravan JSON."
	}
	rez, err := t.r.servis.Pozovi(ctx, t.k, p.Function.Name, ulaz, IzvorLetvica)
	if err != nil {
		return "Greška: " + err.Error()
	}
	t.zapamti(p.Function.Name)
	b, err := json.Marshal(rez)
	if err != nil {
		return "Greška: odgovor alata nije JSON."
	}
	return skratiRezultat(string(b))
}

// zapamti uspješno pozvan alat, jednom
func (t *tijekRazgovora) zapamti(ime string) {
	if !t.vidjeno[ime] {
		t.vidjeno[ime] = true
		t.pogledala = append(t.pogledala, ime)
	}
}

// skratiRezultat: predug rezultat se reže, uz napomenu modelu
func skratiRezultat(s string) string {
	r := []rune(s)
	if len(r) <= najviseZnakovaRezultata {
		return s
	}
	return string(r[:najviseZnakovaRezultata]) + "\n[Rezultat je skraćen. Ako ti treba ostatak, suzi upit alatu.]"
}

// opisiAlata su alati kako ih model vidi
func opisiAlata(alati []Alat) []OpisAlata {
	out := make([]OpisAlata, 0, len(alati))
	for _, a := range alati {
		out = append(out, OpisAlata{Type: "function",
			Function: FunkcijaAlat{Name: a.Ime, Description: a.Opis, Parameters: a.Ulaz}})
	}
	return out
}

// ogranicenaPovijest su najnovije ranije poruke unutar granice znakova,
// cijele; nepoznata uloga je korisnikova, prazne otpadaju
func ogranicenaPovijest(povijest []Izmjena) []Poruka {
	var out []Poruka
	ukupno := 0
	for i := len(povijest) - 1; i >= 0; i-- {
		tekst := strings.TrimSpace(povijest[i].Tekst)
		if tekst == "" {
			continue
		}
		ukupno += len([]rune(tekst))
		if ukupno > najviseZnakovaPovijesti {
			break
		}
		uloga := "user"
		if povijest[i].Uloga == "assistant" {
			uloga = "assistant"
		}
		out = append(out, Poruka{Role: uloga, Content: tekst})
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// uputaLetvice je uputa modelu, sa sadašnjim vremenom u Hrvatskoj
func uputaLetvice(sad time.Time) string {
	return fmt.Sprintf(uputaLetviceTekst, sad.In(models.Zagreb).Format("2. 1. 2006. u 15:04"))
}

const uputaLetviceTekst = `Ti si Letvica, pomoćnica u goCOP-u, programu za obranu od poplava. Ovo je probna inačica: još učiš i nisi posebno naučena za obranu od poplava, pa to reci ako te pitaju tko si.

Sada je %s (po hrvatskom vremenu).

Pravila:
- Piši na hrvatskom jeziku, latinicom. Nikad ćirilicom i nikad srpskim oblicima (uvijek, vrijeme, što, a ne uvek, vreme, šta).
- Odgovaraj kratko i jasno, kao kolegi u službi. Bez uvoda i bez ponavljanja pitanja.
- Podatke (vodostaje, prognoze, stadije obrane, dionice, ljude) uzimaj samo iz alata. Nikad ne izmišljaj broj, ime, datum ni stanje. Svaki broj u odgovoru mora biti iz rezultata alata.
- Uz podatak reci odakle je i za koje vrijeme vrijedi (npr. „očitanje u 7 h”, „prognoza izdana u 8:15”).
- Kako se nešto radi u programu i gdje je što u izborniku: prvo pozovi search_knowledge, pa navedi stranicu Pomoći.
- Kad odgovor ovisi o korisniku (moja dionica, moje područje, smijem li ja…), pozovi whoami.
- Ako alat javi grešku ili nema podataka, reci to iskreno. Ako nema alata za pitanje, reci da to ne možeš provjeriti.
- Ti samo čitaš. Ništa ne možeš upisati, spremiti, poslati ni proglasiti; za to uputi na stranicu u programu.
- Za odluke u obrani (proglašenje stadija, evakuacija) odlučuju ljudi po Planu; ti možeš samo pokazati podatke.`
