package vektorskakarta

// Karta u znanju granice: računalo drugima javlja stanje svoje karte bez
// interneta, samo za stupac na Stanju razmjene (Odluke (18. 11. 2026.),
// Administracija 8). Ne mijenja razgovor, pa ne treba oznaku; stariji
// program polje ne šalje. Razmjena polje ne tumači: goCOP ga prijavi kao
// polje znanja aplikacije (peers.PrijaviPoljeZnanja), a razmjena ga pamti
// u peer_sync.karta, jer shema ima taj stupac.

import (
	"encoding/json"
	"errors"

	"gocop/internal/models"
)

// ImePoljaZnanja je ključ karte u znanju granice
const ImePoljaZnanja = "karta"

// ZnanjeKarte je karta bez interneta kod pošiljatelja: otisak datoteke,
// je li složena i koliko dijelova ima od koliko. Prazan otisak znači da
// pošiljatelj karte nema.
type ZnanjeKarte struct {
	Otisak   string `json:"otisak"`
	Slozena  bool   `json:"slozena,omitempty"`
	Dijelova int    `json:"dijelova,omitempty"`
	Svih     int    `json:"svih,omitempty"`
}

// ocisceneKarta je znanje o karti uz otisak od 64 heksadekadna znaka
// (malim slovima) i brojeve unutar granica; ostalo otpada (nil)
func ocisceneKarta(k *ZnanjeKarte) *ZnanjeKarte {
	if k == nil {
		return nil
	}
	if k.Otisak != "" && !otisakKarte(k.Otisak) {
		return nil
	}
	svih := min(max(k.Svih, 0), models.NajviseDijelovaKarte)
	return &ZnanjeKarte{Otisak: k.Otisak, Slozena: k.Slozena && k.Otisak != "", Dijelova: min(max(k.Dijelova, 0), svih), Svih: svih}
}

// otisakKarte: 64 heksadekadna znaka malim slovima
func otisakKarte(o string) bool {
	if len(o) != 64 {
		return false
	}
	for _, c := range o {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ocistiZnanjeKarte je Ocisti polja karta: znanje koje druga strana javi
// kakvo se smije spremiti, a nil kad ga ne treba (null ili kriv otisak).
// Polje krivog tipa čita se kao prije, dok je karta bila polje razmjene:
// ono što se dalo pročitati ostane, ostalo je prazno, pa "karta":"x" daje
// kartu s praznim otiskom.
func ocistiZnanjeKarte(v json.RawMessage) (json.RawMessage, error) {
	var k *ZnanjeKarte
	if err := json.Unmarshal(v, &k); err != nil && !errors.As(err, new(*json.UnmarshalTypeError)) {
		return nil, err
	}
	if k = ocisceneKarta(k); k == nil {
		return nil, nil
	}
	return json.Marshal(k)
}

// dajZnanje je Daj polja karta: ono što o svojoj karti zna prijenos
// (Znanje), a nil bez prijenosa
func (p *Prijenos) dajZnanje() json.RawMessage {
	k := p.Znanje()
	if k == nil {
		return nil
	}
	b, _ := json.Marshal(k) // tekst, istina i brojevi uvijek se daju zapisati
	return b
}
