package pomocnik

import (
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"
)

// Zajednički put alata za upis (Odluke (8. 12. 2026.), „Alati umjesto
// skripti”): alat za upis postoji samo na /mcp, za ključ s uključenim
// upisom. Prvi poziv ništa ne mijenja, nego vraća prijedlog „staro → novo”
// s oznakom koja vrijedi 10 minuta. Tek drugi poziv s tom oznakom i
// confirm=true upisuje, kroz isti servis i s istim pravima kao obrazac.
// Prijedlog se pamti samo u memoriji čvora, vezan uz korisnika i ključ,
// i vrijedi jednom.

// TrajanjePrijedloga je koliko prijedlog čeka potvrdu
const TrajanjePrijedloga = 10 * time.Minute

// najvisePrijedloga je granica prijedloga koji jedan korisnik drži
// otvorenima; najstariji ispada
const najvisePrijedloga = 20

// ErrPrijedlog: prijedloga nema, istekao je, tuđ je ili je za drugi alat
var ErrPrijedlog = errors.New("prijedlog ne vrijedi")

// TragUpisa je rezultat upisa: u zapis poziva ide Trag (što je upisano),
// jer bi ulaz potvrde bio samo oznaka prijedloga. Prazan Trag (ništa nije
// upisano) ostavlja ulaz.
type TragUpisa interface {
	Trag() string
}

// PotvrdaUpisa su polja potvrde koja ima svaki alat za upis
type PotvrdaUpisa struct {
	Proposal string `json:"proposal"`
	Confirm  bool   `json:"confirm"`
}

// SvojstvaPotvrde su svojstva proposal i confirm za shemu ulaza alata
const SvojstvaPotvrde = `"proposal":{"type":"string","description":"Oznaka prijedloga iz prvog poziva. Šalje se tek kad korisnik potvrdi prijedlog."},` +
	`"confirm":{"type":"boolean","description":"true uz proposal: upiši prijedlog. Bez proposal alat samo slaže prijedlog i ništa ne upisuje."}`

// Potvrda javlja je li ulaz potvrda prijedloga; greška kad je potvrda
// napola poslana
func (p PotvrdaUpisa) Potvrda() (bool, error) {
	oznaka := strings.TrimSpace(p.Proposal)
	switch {
	case oznaka == "" && p.Confirm:
		return false, upitaZbog(ErrPrijedlog, "confirm=true bez proposal ništa ne upisuje. Prvo pozovi alat bez "+
			"proposal, pokaži korisniku prijedlog, pa ga potvrdi oznakom prijedloga.")
	case oznaka != "" && !p.Confirm:
		return false, upitaZbog(ErrPrijedlog, "Uz proposal pošalji confirm=true, i to tek kad korisnik potvrdi prijedlog.")
	}
	return oznaka != "", nil
}

// Prijedlozi su prijedlozi koji čekaju potvrdu, u memoriji čvora
type Prijedlozi struct {
	mu  sync.Mutex
	sat func() time.Time
	m   map[string]prijedlog
}

type prijedlog struct {
	korisnik, kljuc, alat string
	podaci                any
	istjece               time.Time
}

// NoviPrijedlozi su prazni prijedlozi; sat nil je time.Now
func NoviPrijedlozi(sat func() time.Time) *Prijedlozi {
	if sat == nil {
		sat = time.Now
	}
	return &Prijedlozi{sat: sat, m: map[string]prijedlog{}}
}

// Spremi pamti prijedlog alata za korisnika i ključ i vraća oznaku i kad
// istječe
func (p *Prijedlozi) Spremi(k Korisnik, alat string, podaci any) (string, time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	sad := p.sat()
	p.pocisti(sad, korisnikID(k))
	oznaka := "p-" + strings.ToLower(rand.Text()[:8])
	istjece := sad.Add(TrajanjePrijedloga)
	p.m[oznaka] = prijedlog{korisnik: korisnikID(k), kljuc: k.KljucID, alat: alat, podaci: podaci, istjece: istjece}
	return oznaka, istjece
}

// pocisti miče istekle prijedloge i najstariji prijedlog korisnika kad ih
// drži previše
func (p *Prijedlozi) pocisti(sad time.Time, korisnik string) {
	var najstariji string
	var n int
	for oznaka, pr := range p.m {
		if !sad.Before(pr.istjece) {
			delete(p.m, oznaka)
			continue
		}
		if pr.korisnik != korisnik {
			continue
		}
		n++
		if najstariji == "" || pr.istjece.Before(p.m[najstariji].istjece) {
			najstariji = oznaka
		}
	}
	if n >= najvisePrijedloga {
		delete(p.m, najstariji)
	}
}

// Uzmi vraća podatke prijedloga i briše ga: prijedlog vrijedi jednom, samo
// za isti alat, istog korisnika i isti ključ, i samo dok ne istekne
func (p *Prijedlozi) Uzmi(k Korisnik, alat, oznaka string) (any, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pr, ok := p.m[oznaka]
	if ok && pr.korisnik == korisnikID(k) && pr.kljuc == k.KljucID && pr.alat == alat {
		delete(p.m, oznaka)
		if p.sat().Before(pr.istjece) {
			return pr.podaci, nil
		}
	}
	return nil, upitaZbog(ErrPrijedlog, "Prijedlog %s ne vrijedi: istekao je (vrijedi %d minuta), već je upisan ili nije "+
		"tvoj. Ništa nije upisano. Napravi novi prijedlog i pokaži ga korisniku.", oznaka, int(TrajanjePrijedloga.Minutes()))
}

// korisnikID je račun korisnika ili prazno
func korisnikID(k Korisnik) string {
	if k.User == nil {
		return ""
	}
	return k.User.ID.String()
}
