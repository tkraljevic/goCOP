package pomocnik

// Rezultat alata kako ga čita model (4. 12. 2026.): na ispitu alata mali
// model je vrijeme očitanja ili izračuna prognoze uzimao kao sadašnje
// („sada je 3. 12. u 15:58”), a „sutra” brojio od izdanja prognoze. Zato
// rezultat na vrhu nosi asked_at, a uz svako vrijeme (at, …_at) od jučer do
// prekosutra stoji i dan riječima (day, …_day). Polja i njihov redoslijed
// inače ostaju isti.

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"gocop/internal/models"
)

// JSONRezultata je rezultat alata kao JSON za model, s asked_at i danima
func (s *Servis) JSONRezultata(rez any) ([]byte, error) {
	b, err := json.Marshal(rez)
	if err != nil {
		return nil, err
	}
	return uzDane(b, s.sat()), nil
}

// GreskaRezultata je greška alata za model, s asked_at u zadnjem retku:
// model i uz grešku zna koji je sada trenutak
func (s *Servis) GreskaRezultata(poruka string) string {
	return poruka + "\nasked_at: " + pitanoU(s.sat())
}

func pitanoU(sad time.Time) string {
	return sad.In(models.Zagreb).Format(time.RFC3339)
}

// uzDane dodaje asked_at na vrh objekta i dan uz vremena; JSON koji nije
// objekt ili se ne da pročitati ostaje kakav jest. Svi današnji alati
// vraćaju objekt.
func uzDane(b []byte, sad time.Time) []byte {
	if len(b) == 0 || b[0] != '{' {
		return b
	}
	p := pisacDana{dec: json.NewDecoder(bytes.NewReader(b)), sad: sad}
	p.dec.UseNumber()
	if !imaPitano(b) {
		p.pitano = pitanoU(sad)
	}
	if err := p.sljedeci(); err != nil {
		return b
	}
	return p.out.Bytes()
}

// imaPitano javlja ima li objekt na vrhu svoj asked_at (get_latest_readings,
// get_defense_status); asked_at dublje u objektu se ne broji
func imaPitano(b []byte) bool {
	var vrh map[string]json.RawMessage
	if json.Unmarshal(b, &vrh) != nil {
		return false
	}
	_, ima := vrh["asked_at"]
	return ima
}

// pisacDana prepisuje JSON znak po znak i dodaje dane
type pisacDana struct {
	dec    *json.Decoder
	out    bytes.Buffer
	sad    time.Time
	pitano string // asked_at za vrh objekta; prazno kad ga već ima
	// uOcitanjima: unutar niza readings dan u tjednu se ne piše
	uOcitanjima int
}

func (p *pisacDana) sljedeci() error {
	t, err := p.dec.Token()
	if err != nil {
		return err
	}
	return p.od(t)
}

func (p *pisacDana) od(t json.Token) error {
	switch t {
	case json.Delim('{'):
		return p.objekt()
	case json.Delim('['):
		return p.niz()
	}
	return p.skalar(t)
}

func (p *pisacDana) niz() error {
	p.out.WriteByte('[')
	for i := 0; p.dec.More(); i++ {
		if i > 0 {
			p.out.WriteByte(',')
		}
		if err := p.sljedeci(); err != nil {
			return err
		}
	}
	p.out.WriteByte(']')
	_, err := p.dec.Token()
	return err
}

func (p *pisacDana) objekt() error {
	p.out.WriteByte('{')
	i := 0
	if p.pitano != "" {
		p.polje(&i, "asked_at", p.pitano)
		p.pitano = ""
	}
	for p.dec.More() {
		k, err := p.dec.Token()
		if err != nil {
			return err
		}
		kljuc, _ := k.(string)
		p.zarez(&i)
		p.tekst(kljuc)
		p.out.WriteByte(':')
		t, err := p.dec.Token()
		if err != nil {
			return err
		}
		if err := p.vrijednost(kljuc, t); err != nil {
			return err
		}
		if s, ok := t.(string); ok {
			p.dan(&i, kljuc, s)
		}
	}
	p.out.WriteByte('}')
	_, err := p.dec.Token()
	return err
}

func (p *pisacDana) zarez(i *int) {
	if *i > 0 {
		p.out.WriteByte(',')
	}
	*i++
}

// polje piše ključ i tekst
func (p *pisacDana) polje(i *int, kljuc, vrijednost string) {
	p.zarez(i)
	p.tekst(kljuc)
	p.out.WriteByte(':')
	p.tekst(vrijednost)
}

// tekst piše JSON tekst
func (p *pisacDana) tekst(s string) {
	b, _ := json.Marshal(s) // tekst se uvijek da zapisati kao JSON
	p.out.Write(b)
}

func (p *pisacDana) skalar(t json.Token) error {
	b, err := json.Marshal(t)
	p.out.Write(b)
	return err
}

// dan dodaje uz vrijeme (at, issued_at …) dan riječima kad je od jučer do
// prekosutra
func (p *pisacDana) dan(i *int, kljuc, vrijednost string) {
	ime, t, ok := vrijemeZaDan(kljuc, vrijednost)
	if !ok {
		return
	}
	if d := oznakaUzVrijeme(t, p.sad, p.uOcitanjima == 0); d != "" {
		p.polje(i, ime, d)
	}
}

// imeDana: uz at je day, uz issued_at issued_day; uz day_ends_at
// (porast letve) ends_day, kao uz ends_at dnevnog modela
func imeDana(kljuc string) string {
	if kljuc == "at" {
		return "day"
	}
	return strings.TrimPrefix(strings.TrimSuffix(kljuc, "_at"), "day_") + "_day"
}

// oznakaDana je jučer, danas, sutra ili prekosutra po kalendaru u našem
// vremenu; drugi dani nemaju oznaku
func oznakaDana(t, sad time.Time) string {
	dan := func(x time.Time) time.Time {
		y, m, d := x.In(models.Zagreb).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	switch int(dan(t).Sub(dan(sad)).Hours() / 24) {
	case -1:
		return "jučer"
	case 0:
		return "danas"
	case 1:
		return "sutra"
	case 2:
		return "prekosutra"
	}
	return ""
}
