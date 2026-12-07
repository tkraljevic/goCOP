package pomocnik

// Rezultat alata kako ga čita model (4. i 5. 12. 2026.): na ispitu alata
// mali model je vrijeme očitanja ili izračuna prognoze uzimao kao sadašnje
// („sada je 3. 12. u 15:58”), a „sutra” brojio od izdanja prognoze. Zato
// rezultat na vrhu nosi current_time i current_day, a uz svako vrijeme (at,
// …_at) od jučer do prekosutra stoji i dan riječima (day, …_day). Polja i
// njihov redoslijed inače ostaju isti. Ime nije asked_at ni now: asked_at je
// Qwen na ispitu čitao kao vrijeme podatka, a now u get_history je
// sadašnja vrijednost letve.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gocop/internal/models"
)

// JSONRezultata je rezultat alata kao JSON za model, sa sadašnjim
// trenutkom i danima
func (s *Servis) JSONRezultata(rez any) ([]byte, error) {
	b, err := json.Marshal(rez)
	if err != nil {
		return nil, err
	}
	return uzDane(b, s.sat()), nil
}

// GreskaRezultata je greška alata za model, s current_time u zadnjem
// retku: model i uz grešku zna koji je sada trenutak
func (s *Servis) GreskaRezultata(poruka string) string {
	return poruka + "\ncurrent_time: " + sadaU(s.sat())
}

// sadaU je trenutak za current_time: RFC 3339 u našem vremenu
func sadaU(sad time.Time) string {
	return sad.In(models.Zagreb).Format(time.RFC3339)
}

var daniTjedna = [...]string{"nedjelja", "ponedjeljak", "utorak", "srijeda", "četvrtak", "petak", "subota"}

// danRijecima je dan za current_day: „petak, 4. 12. 2026.” u našem vremenu
func danRijecima(t time.Time) string {
	z := t.In(models.Zagreb)
	return fmt.Sprintf("%s, %d. %d. %d.", daniTjedna[z.Weekday()], z.Day(), int(z.Month()), z.Year())
}

// uzDane dodaje current_time i current_day na vrh objekta i dan uz
// vremena; JSON koji nije objekt ili se ne da pročitati ostaje kakav jest.
// Svi današnji alati vraćaju objekt.
func uzDane(b []byte, sad time.Time) []byte {
	if len(b) == 0 || b[0] != '{' {
		return b
	}
	p := pisacDana{dec: json.NewDecoder(bytes.NewReader(b)), sad: sad}
	p.dec.UseNumber()
	if !imaSada(b) {
		p.sada = sadaU(sad)
		p.danas = danRijecima(sad)
	}
	if err := p.sljedeci(); err != nil {
		return b
	}
	return p.out.Bytes()
}

// imaSada javlja ima li objekt na vrhu svoj current_time (get_latest_readings
// i get_defense_status ga nose sami, s current_day); dublje se ne broji
func imaSada(b []byte) bool {
	var vrh map[string]json.RawMessage
	if json.Unmarshal(b, &vrh) != nil {
		return false
	}
	_, ima := vrh["current_time"]
	return ima
}

// pisacDana prepisuje JSON znak po znak i dodaje dane
type pisacDana struct {
	dec   *json.Decoder
	out   bytes.Buffer
	sad   time.Time
	sada  string // current_time za vrh objekta; prazno kad ga već ima
	danas string // current_day uz njega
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
	if p.sada != "" {
		p.polje(&i, "current_time", p.sada)
		p.polje(&i, "current_day", p.danas)
		p.sada = ""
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
