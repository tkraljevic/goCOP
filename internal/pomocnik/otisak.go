package pomocnik

// Otisak modela (adaptera) (plan „Letvica: demo izdanje”, PR 4). Adapter
// uči na razgovorima s točno ovom uputom i ovim alatima. Kad se uputa ili
// popis alata promijeni, adapter učen za staro izdanje odgovara lošije.
// Zato uz postavke modela stoji otisak upute i alata za koje je učen, a
// čvor ga pri pokretanju usporedi s otiskom svog izdanja. Letvica radi u
// svakom slučaju; razliku vidi samo administrator.
//
// Otisak ne ovisi o korisniku: računa se nad cijelim popisom alata i
// uputom bez retka s vremenom.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

// UputaIAlati je ono što model dobije prije pitanja: uputa (system) i
// alati, kako ih šalje razgovor
type UputaIAlati struct {
	System string      `json:"system"`
	Tools  []OpisAlata `json:"tools"`
}

// ZaOtisak su uputa bez retka s vremenom i svi alati: ono nad čim se
// računa otisak
func (s *Servis) ZaOtisak() UputaIAlati {
	return UputaIAlati{System: strings.TrimSpace(uputaLetviceTekst), Tools: opisiAlata(s.alati)}
}

// ZaKorisnika je točno ono što razgovor šalje modelu za korisnika k u
// trenutku sad: alati koje k vidi i uputa s retkom vremena
func (s *Servis) ZaKorisnika(ctx context.Context, k Korisnik, sad time.Time) (UputaIAlati, error) {
	alati, err := s.Alati(ctx, k)
	if err != nil {
		return UputaIAlati{}, err
	}
	return UputaIAlati{System: uputaLetvice(sad), Tools: opisiAlata(alati)}, nil
}

// Otisak je "sha256:" i heksadecimalni SHA-256 JSON-a bez razmaka i bez
// HTML zamjena (sheme alata sažete)
func (u UputaIAlati) Otisak() string {
	b, _ := JSONBezRazmaka(u) // samo stringovi i valjani JSON shema: ne pada
	h := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(h[:])
}

// JSONBezRazmaka kodira v bez razmaka, bez HTML zamjena i bez novog
// retka na kraju
func JSONBezRazmaka(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// kanonskaShema je shema ulaza alata s ključevima abecedno na svim
// razinama, bez razmaka i bez HTML zamjena, a brojevi ostaju kako su
// napisani. Sakupljač razgovora za učenje i ispit slažu shemu isto, pa model
// u programu i u učenju vidi isti tekst alata, a otisak sakupljača jednak je
// otisku izdanja (dogovor s AI TRENINGOM, 5. 12. 2026.). Shema koja se ne da
// pročitati ostaje kakva jest.
func kanonskaShema(ulaz json.RawMessage) json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(ulaz))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return ulaz
	}
	b, err := JSONBezRazmaka(v)
	if err != nil {
		return ulaz
	}
	return b
}

// StanjeOtiska kaže je li model učen za ovo izdanje
type StanjeOtiska int

// Stanja otiska
const (
	// OtisakIsti: model je učen uz istu uputu i alate
	OtisakIsti StanjeOtiska = iota
	// OtisakDrugi: model je učen uz drukčiju uputu ili alate
	OtisakDrugi
	// OtisakNepoznat: uz model nije upisan otisak
	OtisakNepoznat
)

// UsporediOtisak uspoređuje otisak upisan uz model s otiskom izdanja
func UsporediOtisak(modela, izdanja string) StanjeOtiska {
	switch strings.TrimSpace(modela) {
	case "":
		return OtisakNepoznat
	case izdanja:
		return OtisakIsti
	default:
		return OtisakDrugi
	}
}

// Otisak upisan uz model, ili prazno
func (m *ModelAPI) Otisak() string { return m.p.Otisak }

// Verzija modela (adaptera) upisana uz model, ili prazno
func (m *ModelAPI) Verzija() string { return strings.TrimSpace(m.p.Verzija) }

// OpisVerzije je verzija modela (adaptera) za korisnika: „model (adapter)
// 0.1”, a bez nje „model (adapter) bez oznake verzije”
func OpisVerzije(verzija string) string {
	if v := strings.TrimSpace(verzija); v != "" {
		return "model (adapter) " + v
	}
	return "model (adapter) bez oznake verzije"
}
