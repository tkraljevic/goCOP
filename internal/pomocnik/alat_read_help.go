package pomocnik

import (
	"context"
	"encoding/json"
	"strings"
)

// Koliko znakova teksta read_help daje bez zadanog broja, najmanje i
// najviše
const (
	zadanoZnakovaPomoci   = 8000
	najmanjeZnakovaPomoci = 1000
	najviseZnakovaPomoci  = 30000
)

func alatReadHelp(iz Izvori) Alat {
	return Alat{
		Ime: "read_help",
		Opis: "Poglavlje ili podnaslov Pomoći po sidru iz poveznice koju vrati search_knowledge. Čita i uputu po " +
			"poveznici uputa:ime#odjeljak (bez # cijelu uputu). Dugo poglavlje se reže; odlomci koji ne stanu navode se " +
			"sa sidrom.",
		Modul: Uvijek, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"anchor":{"type":"string","description":"poveznica ili sidro iz search_knowledge, npr. /pomoc#prognoze ili uputa:prognoza"},` +
			`"max_chars":{"type":"integer","minimum":1000,"maximum":30000,"description":"najviše znakova (zadano 8000)"}},` +
			`"required":["anchor"],"additionalProperties":false}`),
		Izvedi: iz.readHelp,
	}
}

// upitPomoci je ulaz alata read_help
type upitPomoci struct {
	Anchor   string `json:"anchor"`
	MaxChars int    `json:"max_chars"`
}

// granica je broj znakova teksta: od najmanjeZnakovaPomoci do
// najviseZnakovaPomoci, zadano zadanoZnakovaPomoci
func (u upitPomoci) granica() int {
	if u.MaxChars <= 0 {
		return zadanoZnakovaPomoci
	}
	return min(max(u.MaxChars, najmanjeZnakovaPomoci), najviseZnakovaPomoci)
}

// OdgovorPomoci je odgovor alata read_help
type OdgovorPomoci struct {
	Anchor    string     `json:"anchor"`
	Chapter   string     `json:"chapter_anchor"`
	Title     string     `json:"title"`
	Link      string     `json:"link"`
	Text      string     `json:"text"`
	Truncated bool       `json:"truncated"`
	NotShown  []DioPomJa `json:"not_shown,omitempty"`
}

// DioPomJa je odlomak koji nije stao u tekst
type DioPomJa struct {
	Anchor string `json:"anchor"`
	Title  string `json:"title"`
}

// readHelp: poglavlje Pomoći ili uputa kao tekst s naslovima odlomaka, do
// granice
func (iz Izvori) readHelp(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitPomoci
	if err := procitajUlaz("read_help", ulaz, &u); err != nil {
		return nil, err
	}
	p, link, err := citajPomocIliUputu(ctx, iz.Znanje, u.Anchor)
	if err != nil {
		return nil, err
	}
	out := OdgovorPomoci{Anchor: p.Sidro, Chapter: p.Poglavlje, Title: p.Naslov, Link: link}
	out.Text, out.NotShown = tekstPoglavlja(p.Dijelovi, u.granica())
	out.Truncated = len(out.NotShown) > 0
	return out, nil
}

// citajPomocIliUputu: poveznica uputa:… je uputa, sve ostalo sidro Pomoći;
// vraća i poveznicu za odgovor
func citajPomocIliUputu(ctx context.Context, z Trazilica, sidro string) (PoglavljePomoci, string, error) {
	if strings.HasPrefix(strings.TrimSpace(sidro), PrefiksUpute) {
		p, err := z.Uputa(ctx, sidro)
		return p, p.Sidro, err
	}
	p, err := z.Poglavlje(ctx, sidro)
	return p, "/pomoc#" + p.Sidro, err
}

// tekstPoglavlja slaže odlomke s naslovima dok stanu u granicu. Prvi koji
// ne stane se reže, a on i ostali navode se kao nepokazani.
func tekstPoglavlja(dijelovi []DioPomoci, granica int) (string, []DioPomJa) {
	var b strings.Builder
	var izvan []DioPomJa
	for _, d := range dijelovi {
		dio := "## " + d.Naslov + "\n\n" + d.Tekst + "\n\n"
		ostalo := granica - len([]rune(b.String()))
		switch {
		case len(izvan) > 0:
		case len([]rune(dio)) <= ostalo:
			b.WriteString(dio)
			continue
		case ostalo > 0:
			b.WriteString(skratiNa(dio, ostalo))
		}
		izvan = append(izvan, DioPomJa{Anchor: d.Sidro, Title: d.Naslov})
	}
	return strings.TrimSpace(b.String()), izvan
}
