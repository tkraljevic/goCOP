package models

import (
	"errors"
	"strings"
	"time"
)

// Ručna oznaka kvara mjernog uređaja (Odluke (18. 12. 2026.)): osim
// automatskog prepoznavanja kvara (paket plato) operater smije označiti da je
// mjerni uređaj letve u kvaru. Oznaka je zaseban zapis u zajedničkom kanalu
// (entitet kvarovi_uredjaja): letva, od kada, do kada, razlog, tko ju je
// stavio i tko zatvorio. Zatvaranje („Uređaj opet radi”) je nova verzija s
// upisanim krajem, a brisanje znači „pogrešno označeno” i ostavlja spomenik.
// Oznaka sama ne istječe. Prognoza sate pod oznakom ne uzima, kao kvar koji
// potvrđuje susjedna letva. Stavljaju, zatvaraju i brišu je oni koji smiju
// uređivati letvu i oni koji smiju ručno pokrenuti prognozu.

// KvarUredjaja je oznaka da je mjerni uređaj letve u kvaru.
type KvarUredjaja struct {
	ID    string    `json:"id"`
	Letva string    `json:"letva"` // šifra letve
	Od    time.Time `json:"od"`
	// Do je kad je uređaj opet proradio; nil dok je u kvaru.
	Do         *time.Time `json:"do,omitempty"`
	Razlog     string     `json:"razlog"`
	Oznacio    string     `json:"oznacio"`
	OznacioID  string     `json:"oznacio_id"`
	Zatvorio   string     `json:"zatvorio,omitempty"`
	ZatvorioID string     `json:"zatvorio_id,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// NajduziRazlogKvara je najviše znakova razloga oznake kvara.
const NajduziRazlogKvara = 500

// Greške provjere oznake kvara
var (
	ErrLetvaKvara      = errors.New("nije zadano na kojoj je letvi mjerni uređaj")
	ErrPocetakKvara    = errors.New("upiši od kada je mjerni uređaj u kvaru")
	ErrKvarUBuducnosti = errors.New("kvar ne može početi u budućnosti; upiši vrijeme do sada")
	ErrKrajKvara       = errors.New("uređaj ne može proraditi prije nego što se pokvario")
	ErrDugRazlogKvara  = errors.New("razlog je predug; najviše 500 znakova")
	ErrKvarVecOznacen  = errors.New("mjerni uređaj ove letve već je označen kao pokvaren")
)

// Aktivan javlja je li uređaj još u kvaru.
func (k *KvarUredjaja) Aktivan() bool { return k.Do == nil }

// PokrivaOcitanje javlja vrijedi li oznaka za očitanje uređaja izmjereno u
// t (RazdobljeKvara.PokrivaOcitanje).
func (k *KvarUredjaja) PokrivaOcitanje(t time.Time) bool {
	r := RazdobljeKvara{Od: k.Od}
	if k.Do != nil {
		r.Do = *k.Do
	}
	return r.PokrivaOcitanje(t)
}

// Provjeri ispravlja razmake u razlogu i javlja što ne valja; sada je
// trenutak upisa, pa kvar ne smije početi poslije njega.
func (k *KvarUredjaja) Provjeri(sada time.Time) error {
	k.Letva = strings.TrimSpace(k.Letva)
	k.Razlog = strings.TrimSpace(k.Razlog)
	switch {
	case k.Letva == "":
		return ErrLetvaKvara
	case k.Od.IsZero():
		return ErrPocetakKvara
	case k.Od.After(sada):
		return ErrKvarUBuducnosti
	case k.Do != nil && k.Do.Before(k.Od):
		return ErrKrajKvara
	case len([]rune(k.Razlog)) > NajduziRazlogKvara:
		return ErrDugRazlogKvara
	}
	return nil
}
