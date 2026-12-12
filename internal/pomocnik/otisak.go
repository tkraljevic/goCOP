package pomocnik

// Otisak modela (adaptera) (plan „Letvica u master”, 12. 12. 2026.). Adapter
// uči na razgovorima s točno ovom uputom i ovim alatima. Kad se uputa ili
// popis alata promijeni, adapter učen za staro izdanje odgovara lošije.
// Zato uz postavke modela stoji otisak upute i alata za koje je učen, a
// naredba gocop -otisak-letvice ispisuje otisak ovog izdanja.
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
)

// UputaIAlati je ono što model dobije prije pitanja: uputa (system) i
// alati, kako ih šalje razgovor
type UputaIAlati struct {
	System string      `json:"system"`
	Tools  []OpisAlata `json:"tools"`
}

// ZaOtisak su uputa i svi alati koje Letvica smije imati: ono nad čim se
// računa otisak
func (s *Servis) ZaOtisak() UputaIAlati {
	var alati []Alat
	for _, a := range s.alati {
		if zaLetvicu(a) {
			alati = append(alati, a)
		}
	}
	return UputaIAlati{System: strings.TrimSpace(uputaLetviceTekst), Tools: opisiAlata(alati)}
}

// zaLetvicu: Letvica samo čita i ne dobiva alate koji rade samo preko
// /mcp; Pozovi ih za nju ionako ne bi izveo
func zaLetvicu(a Alat) bool { return !a.Upis && !a.SamoMCP }

// ZaKorisnika je točno ono što razgovor šalje modelu za korisnika k na
// početku svakog upita: uputa i alati koje k vidi. Ne ovisi o trenutku,
// pa poslužitelj modela iz predmemorije ponovno koristi već pročitan
// početak; sat ide na početak pitanja (pitanjeSaSatom).
func (s *Servis) ZaKorisnika(ctx context.Context, k Korisnik) (UputaIAlati, error) {
	k.Upis, k.bezMCP = false, true // kao u Pozovi za izvor letvica
	alati, err := s.Alati(ctx, k)
	if err != nil {
		return UputaIAlati{}, err
	}
	return UputaIAlati{System: strings.TrimSpace(uputaLetviceTekst), Tools: opisiAlata(alati)}, nil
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
