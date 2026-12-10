package models

import "fmt"

// Ledene pojave uz očitanje letve (plan prognoze leda, faza 2): upisuje ih
// vodočuvar ili dežurni, kao i vodostaj. Riječi su iz Državnog plana
// (kašasti led, ploveći led, ledostaj). Očitanje smije imati samo ledenu
// pojavu, bez vodostaja, kad je letva pod ledom ili nedostupna.
const (
	LedNema     = "nema"
	LedFrazil   = "frazil"
	LedObalni   = "obalni"
	LedLedohod  = "ledohod"
	LedLedostaj = "ledostaj"
	// LedNeodredjen je led bez vrste: CSV uvoz vodostaja s „led” u ćeliji.
	// Obrazac ga ne nudi, a pokazuje ga dok se ne promijeni.
	LedNeodredjen = "led"
)

// LedenePojave su pojave koje obrazac nudi, redom.
var LedenePojave = []string{LedNema, LedFrazil, LedObalni, LedLedohod, LedLedostaj}

var naziviLeda = map[string]string{
	LedNema: "nema leda", LedFrazil: "frazil i sante", LedObalni: "obalni led",
	LedLedohod: "ledohod", LedLedostaj: "ledostaj", LedNeodredjen: "led (vrsta nije upisana)",
}

// NazivLeda je naziv ledene pojave za prikaz; prazno kad je nema.
func NazivLeda(led string) string { return naziviLeda[led] }

// OpisLeda je ledena pojava očitanja riječima, s postotkom površine uz
// ledohod: „ledohod, 25 % površine”. Prazno kad led nije upisan.
func (r Reading) OpisLeda() string {
	if r.Led == "" {
		return ""
	}
	n := NazivLeda(r.Led)
	if n == "" {
		n = r.Led // vrijednost novijeg programa
	}
	if r.LedPosto != nil {
		n += fmt.Sprintf(", %d %% površine", *r.LedPosto)
	}
	return n
}

// ProvjeriLed javlja je li ledena pojava ispravna: poznata vrsta, a postotak
// površine samo uz ledohod, od 0 do 100.
func (r Reading) ProvjeriLed() error {
	if r.Led != "" && naziviLeda[r.Led] == "" {
		return fmt.Errorf("nepoznata ledena pojava %q", r.Led)
	}
	if r.LedPosto == nil {
		return nil
	}
	if r.Led != LedLedohod {
		return fmt.Errorf("postotak površine upisuje se samo uz ledohod")
	}
	if *r.LedPosto < 0 || *r.LedPosto > 100 {
		return fmt.Errorf("postotak površine pod ledom mora biti od 0 do 100")
	}
	return nil
}

// ImaLed javlja je li uz očitanje upisana ledena pojava (i „nema leda”).
func (r Reading) ImaLed() bool { return r.Led != "" }

// LedohodZaObranu je najmanji postotak vodne površine pod plovećim ledom uz
// ledohod zbog kojega se nudi akt o pripremnom stanju obrane od leda (zadani
// okidač pripremnog stanja, ZadaniOkidacLeda).
const LedohodZaObranu = 25

// StupanjLeda je stupanj obrane od leda koji nudi ledena pojava očitanja:
// ledostaj redovnu obranu, a ledohod s plovećim ledom na 25 % površine ili
// više pripremno stanje (zadani okidači, ZadaniOkidacLeda). Prazno je kad
// pojava akt ne nudi.
func (r Reading) StupanjLeda() DefensePhase {
	switch {
	case r.Led == LedLedostaj:
		return PhaseRegular
	case r.Led == LedLedohod && r.LedPosto != nil && *r.LedPosto >= LedohodZaObranu:
		return PhasePrep
	}
	return ""
}
