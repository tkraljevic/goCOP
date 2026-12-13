package pomocnik

// Razgovor s Letvicom (plan „Letvica: demo izdanje”, PR 1): korisnik pita,
// model čita goCOP alatima pomoćnika i odgovara. Model vidi samo alate
// koje korisnik vidi, a svaki poziv ide kroz Servis.Pozovi (prava, moduli
// i zapis poziva s izvorom „letvica”). Alati samo čitaju, a razgovor ne
// ostaje u bazi; za učenje ga anonimno sprema zapisivač, kad je
// uključen (tijek_razgovora.go).
//
// Uputa je ista kao u razgovorima na kojima adapter uči
// (uputa_letvice.md). Odlomak „Tko si” kaže da je Letvica prilagođena za
// obranu od poplava; to smije tek model s našim adapterom (Odluke
// (30. 11. 2026.)), a demo ide samo s njim (Odluke (3. 12. 2026.)).

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	// najvisePozivaPoKoraku je broj poziva alata koji se izvode iz jednog
	// odgovora modela; ostali se ne izvode i ne bilježe
	najvisePozivaPoKoraku = 8
	// najviseZnakovaRezultata je granica jednog rezultata alata za model
	najviseZnakovaRezultata = 12000
	// najviseZnakovaRezultataUkupno je granica svih rezultata alata u
	// jednom pitanju: lokalni model (Qwen s adapterom) uči na
	// razgovorima do oko 16 000 tokena, a uputa i alati već uzmu oko 7000
	najviseZnakovaRezultataUkupno = 24000
	// najviseZnakovaPovijesti je granica ranijih pitanja i odgovora;
	// najnovije pitanje nikad ne otpada (iskustvo iz goEMM-a)
	najviseZnakovaPovijesti = 6000
	// najviseZnakovaPitanja je granica jednog pitanja
	najviseZnakovaPitanja = 2000
)

// Greške razgovora
var (
	ErrPraznoPitanje = errors.New("pitanje je prazno")
	ErrBezOdgovora   = errors.New("model nije dao odgovor")
	// ErrModel: model se nije javio ili je odbio upit; omata grešku modela
	ErrModel = errors.New("model")
)

// Izmjena je jedna ranija poruka razgovora: Uloga je "user" ili
// "assistant"
type Izmjena struct {
	Uloga string `json:"uloga"`
	Tekst string `json:"tekst"`
}

// Odgovor Letvice: tekst, alati koje je pozvala (redom, bez ponavljanja),
// koji je model odgovorio, je li vanjski i oznaka razgovora
type Odgovor struct {
	Tekst     string   `json:"tekst"`
	Pogledala []string `json:"pogledala,omitempty"`
	Model     string   `json:"model"`
	Vanjski   bool     `json:"vanjski"`
	Razgovor  string   `json:"razgovor,omitempty"`
}

// Upit je pitanje s ranijim razgovorom, oznakom razgovora, rednim brojem
// pitanja i stranicom s koje je pitano; oznaka, redni broj i stranica idu
// samo u zapis za učenje, model ih ne dobiva
type Upit struct {
	Pitanje  string
	Povijest []Izmjena
	Razgovor string
	// Redni broj pitanja u razgovoru prema pregledniku; povijest je
	// skraćena, pa iz nje broj u dugom razgovoru zastane
	Redni    int
	Stranica string
}

// Razgovor povezuje model i sloj alata
type Razgovor struct {
	servis    *Servis
	model     Davatelj
	sat       func() time.Time
	zapisivac Zapisivac
}

// PostaviZapisivac uključuje spremanje razgovora za učenje
func (r *Razgovor) PostaviZapisivac(z Zapisivac) { r.zapisivac = z }

// NoviRazgovor slaže razgovor; sat nil je time.Now
func NoviRazgovor(s *Servis, m Davatelj, sat func() time.Time) *Razgovor {
	if sat == nil {
		sat = time.Now
	}
	return &Razgovor{servis: s, model: m, sat: sat}
}

// Pitaj odgovara na pitanje korisnika uz raniji razgovor
func (r *Razgovor) Pitaj(ctx context.Context, k Korisnik, pitanje string, povijest []Izmjena) (Odgovor, error) {
	return r.PitajUpit(ctx, k, Upit{Pitanje: pitanje, Povijest: povijest})
}

// PitajUpit odgovara na upit; kad je uključen zapisivač, pitanje se
// spremi za učenje i kad odgovora nema
func (r *Razgovor) PitajUpit(ctx context.Context, k Korisnik, u Upit) (Odgovor, error) {
	pitanje := strings.TrimSpace(u.Pitanje)
	if pitanje == "" {
		return Odgovor{}, ErrPraznoPitanje
	}
	sad := r.sat()
	uvod, err := r.servis.ZaKorisnika(ctx, k)
	if err != nil {
		return Odgovor{}, err
	}
	povijest := ogranicenaPovijest(u.Povijest)
	poruke := append([]Poruka{{Role: "system", Content: uvod.System}}, povijest...)
	poruke = append(poruke, Poruka{Role: "user", Content: pitanjeSaSatom(skratiNa(pitanje, najviseZnakovaPitanja), sad)})
	t := tijekRazgovora{r: r, k: k, poruke: poruke, opisi: uvod.Tools, vidjeno: map[string]bool{}}
	tekst, err := t.vodi(ctx)
	razgovor := ""
	if r.zapisivac != nil {
		razgovor = OznakaRazgovora(u.Razgovor, sad)
		r.zapisivac.ZapisiTijek(context.WithoutCancel(ctx), Tijek{Korisnik: k, Razgovor: razgovor,
			Redni: rednoPitanje(u), Stranica: u.Stranica, Poruke: t.poruke, Alati: t.opisi,
			Kontekst: len(povijest), Prekid: cmp.Or(prekidPitanja(err), t.prekid), Vrijeme: sad})
	}
	if err != nil {
		// oznaka i uz grešku, da sljedeće pitanje ostane u istom razgovoru
		return Odgovor{Razgovor: razgovor}, err
	}
	return Odgovor{Tekst: tekst, Pogledala: t.pogledala, Model: r.model.Naziv(), Vanjski: r.model.Vanjski(),
		Razgovor: razgovor}, nil
}

// najviseRednih je granica rednog broja iz preglednika
const najviseRednih = 100000

// rednoPitanje je redni broj novog pitanja: ranija pitanja u povijesti i
// jedan, ili broj iz preglednika kad je veći
func rednoPitanje(u Upit) int {
	n := 1
	for _, i := range u.Povijest {
		if i.Uloga != "assistant" && strings.TrimSpace(i.Tekst) != "" {
			n++
		}
	}
	if u.Redni > n && u.Redni < najviseRednih {
		return u.Redni
	}
	return n
}

// prekidPitanja je razlog zbog kojeg odgovora nema, za zapis
func prekidPitanja(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return PrekidRok
	case errors.Is(err, ErrBezOdgovora):
		return PrekidPrazno
	}
	return PrekidModel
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
	procitano int    // znakova rezultata alata i grešaka do sada
	prekid    string // razlog za zapis kad korisnik dobije zamjenski odgovor
	pozvala   bool   // model je pozvao barem jedan alat, i s greškom
	podsjecen bool   // model je jednom podsjećen da prvo pozove alat
}

// vodi pita model dok ne odgovori tekstom; nakon najviseKoraka traži
// odgovor bez alata. Dok model nije pozvao nijedan alat, mora ga pozvati
// (Odluke 13. 12. 2026.: Letvica prvo čita alatom).
func (t *tijekRazgovora) vodi(ctx context.Context) (string, error) {
	for range najviseKoraka {
		odg, err := t.r.model.Odgovori(ctx, t.poruke, t.opisi, t.izbor())
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrModel, err)
		}
		if len(odg.ToolCalls) > 0 {
			t.korak(ctx, odg)
			continue
		}
		if !t.podsjeti() {
			return t.zavrsi(odg)
		}
	}
	t.poruke = append(t.poruke, Poruka{Role: "user", Content: "Više ne zovi alate. Odgovori sada samo s onim " +
		"što si već pročitala, a za ostalo reci da nisi stigla provjeriti."})
	// alati ostaju u upitu: predložak ih crta na početku, pa bi upit bez
	// njih poslužitelj modela čitao iznova. Pozivi u ovom odgovoru se ne
	// izvode i brišu se; sakupljač radi isto, da zapis ne nosi pozive bez
	// rezultata.
	odg, err := t.r.model.Odgovori(ctx, t.poruke, t.opisi, AlatPoIzboru)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrModel, err)
	}
	odg.ToolCalls = nil
	tekst, err := t.zavrsi(odg)
	if errors.Is(err, ErrBezOdgovora) {
		// model je u zadnjem krugu dao samo pozive: korisnik dobije
		// objašnjenje, a zapis za učenje prazan odgovor kakav je bio
		t.prekid = PrekidPrazno
		return odgovorBezSlaganja, nil
	}
	return tekst, err
}

// izbor: dok nijedan alat nije pozvan, poziv je obavezan
func (t *tijekRazgovora) izbor() IzborAlata {
	if t.pozvala {
		return AlatPoIzboru
	}
	return AlatObavezan
}

// podsjeti: kad model odgovori tekstom, a nije pozvao nijedan alat, jednom
// dobije podsjetnik i pita se ponovno. Njegov tekst ne ide u razgovor.
func (t *tijekRazgovora) podsjeti() bool {
	if t.pozvala || t.podsjecen {
		return false
	}
	t.podsjecen = true
	t.poruke = append(t.poruke, Poruka{Role: "user", Content: podsjetnikNaAlat})
	return true
}

// zavrsi je završni odgovor; kad nijedan alat nije ništa vratio, korisnik
// ne dobije modelov tekst nego zamjenski, a zapis za učenje prekid
func (t *tijekRazgovora) zavrsi(odg Poruka) (string, error) {
	tekst, err := t.gotov(odg)
	if err != nil || len(t.pogledala) > 0 {
		return tekst, err
	}
	t.prekid = PrekidBezAlata
	if t.pozvala {
		return odgovorAlatiNisuUspjeli, nil
	}
	return odgovorBezAlata, nil
}

// Zamjenski odgovori i podsjetnik kad model ne pročita nijedan podatak
const (
	podsjetnikNaAlat = "Nisi pročitala nijedan podatak. Prvo pozovi alat koji to čita, pa tek onda odgovori."
	odgovorBezAlata  = "Nisam našla podatak u programu, pa ne mogu odgovoriti. " +
		"Pitaj drukčije ili otvori stranicu na kojoj to piše."
	odgovorAlatiNisuUspjeli = "Nisam uspjela pročitati podatak u programu: alati koje sam pozvala javili su grešku. " +
		"Pokušaj malo kasnije ili otvori stranicu na kojoj to piše."
)

// odgovorBezSlaganja dobije korisnik kad Letvica ni u zadnjem krugu ne
// napiše odgovor, nego samo traži još alata
const odgovorBezSlaganja = "Nisam stigla složiti odgovor iz onoga što sam pročitala. " +
	"Pitaj me nešto uže, na primjer samo za jednu letvu ili jednu dionicu."

// gotov: završni odgovor modela ostaje u porukama, s razmišljanjem, da ga
// zapis za učenje ima kao i sakupljač
func (t *tijekRazgovora) gotov(odg Poruka) (string, error) {
	odg.Role = "assistant"
	t.poruke = append(t.poruke, odg)
	return gotovOdgovor(odg)
}

// korak izvodi pozive alata iz jednog odgovora modela, najviše
// najvisePozivaPoKoraku. Višak se ne izvodi, ne ide kroz Servis.Pozovi i
// ne ostaje u razgovoru; model uz zadnji rezultat dobije jednu kratku
// grešku. Svi rezultati, i greške, ulaze u granicu pročitanog.
func (t *tijekRazgovora) korak(ctx context.Context, odg Poruka) {
	oznaciPozive(odg.ToolCalls, len(t.poruke))
	t.pozvala = true
	visak := len(odg.ToolCalls) - najvisePozivaPoKoraku
	if visak > 0 {
		odg.ToolCalls = odg.ToolCalls[:najvisePozivaPoKoraku]
	}
	t.poruke = append(t.poruke, odg)
	for i, p := range odg.ToolCalls {
		out := t.izvedi(ctx, p)
		if visak > 0 && i == len(odg.ToolCalls)-1 {
			out += fmt.Sprintf("\nGreška: u jednom koraku izvodi se najviše %d poziva alata; ostalih %d nije izvedeno.",
				najvisePozivaPoKoraku, visak)
		}
		t.procitano += len([]rune(out))
		t.poruke = append(t.poruke, Poruka{Role: "tool", ToolCallID: p.ID, Content: out})
	}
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
// može objasniti. Rezultat je isti kao na /mcp (JSONRezultata: na vrhu
// current_time i current_day, uz vremena dan riječima), samo skraćen na
// granice razgovora.
func (t *tijekRazgovora) izvedi(ctx context.Context, p PozivAlat) string {
	ulaz := json.RawMessage(strings.TrimSpace(p.Function.Arguments))
	if len(ulaz) == 0 || string(ulaz) == "null" {
		ulaz = json.RawMessage(`{}`)
	}
	if !json.Valid(ulaz) {
		return t.greska("argumenti poziva nisu ispravan JSON.")
	}
	ostalo := najviseZnakovaRezultataUkupno - t.procitano
	if ostalo <= 0 {
		return t.greska("za ovo pitanje pročitano je dovoljno podataka. Ne zovi više alate, odgovori s onim što imaš.")
	}
	rez, err := t.r.servis.Pozovi(ctx, t.k, p.Function.Name, ulaz, IzvorLetvica)
	if err != nil {
		return t.greska(err.Error())
	}
	t.zapamti(p.Function.Name)
	b, err := t.r.servis.JSONRezultata(rez)
	if err != nil {
		return t.greska("odgovor alata nije JSON: " + err.Error())
	}
	return skratiRezultat(string(b), min(najviseZnakovaRezultata, ostalo))
}

// greska je greška alata za model: isti tekst kao na /mcp
// (GreskaRezultata, s current_time u zadnjem retku), uz „Greška: ” na
// početku, kako je zapisuje i sakupljač razgovora za učenje
func (t *tijekRazgovora) greska(poruka string) string {
	return "Greška: " + t.r.servis.GreskaRezultata(poruka)
}

// zapamti uspješno pozvan alat, jednom
func (t *tijekRazgovora) zapamti(ime string) {
	if !t.vidjeno[ime] {
		t.vidjeno[ime] = true
		t.pogledala = append(t.pogledala, ime)
	}
}

// skratiRezultat: rezultat dulji od granice se reže, uz napomenu modelu
func skratiRezultat(s string, granica int) string {
	r := []rune(s)
	if len(r) <= granica {
		return s
	}
	return string(r[:granica]) + "\n[Rezultat je skraćen. Ako ti treba ostatak, suzi upit alatu.]"
}

// opisiAlata su alati kako ih model vidi, abecedno po imenu: tako ih
// slaže i opencode u razgovorima na kojima adapter uči, pa model vidi isti
// uvod kao u učenju. Shema ulaza je kanonska (kanonskaShema).
func opisiAlata(alati []Alat) []OpisAlata {
	out := make([]OpisAlata, 0, len(alati))
	for _, a := range alati {
		out = append(out, OpisAlata{Type: "function",
			Function: FunkcijaAlat{Name: a.Ime, Description: a.Opis, Parameters: kanonskaShema(a.Ulaz)}})
	}
	slices.SortFunc(out, func(a, b OpisAlata) int { return strings.Compare(a.Function.Name, b.Function.Name) })
	return out
}

// ogranicenaPovijest su najnovije ranije poruke unutar granice znakova,
// cijele, počevši od pitanja; nepoznata uloga je korisnikova, prazne
// otpadaju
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
	// odrezana povijest ne počinje odgovorom: razgovor za model ide
	// pitanje pa odgovor, kao u razgovorima za učenje
	for len(out) > 0 && out[0].Role == "assistant" {
		out = out[1:]
	}
	return out
}

// uputaLetviceTekst je uputa modelu, zajednička s agentom letvica na
// kojem adapter uči (Odluke (3. 12. 2026.): jedan tekst za oboje)
//
//go:embed uputa_letvice.md
var uputaLetviceTekst string

// pitanjeSaSatom je pitanje korisnika s retkom sadašnjeg vremena u
// Hrvatskoj na početku. Sat je u pitanju, a ne u uputi, da uputa i alati
// ostanu isti bajt po bajt od pitanja do pitanja i poslužitelj modela ih
// ne čita iznova.
func pitanjeSaSatom(pitanje string, sad time.Time) string {
	return "Sada je " + sad.In(models.Zagreb).Format("2. 1. 2006. u 15:04") + " (po hrvatskom vremenu).\n\n" + pitanje
}
