package models

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	// NajviseAgregata je najveći broj agregata stanice, pa i najviše agregata
	// kojima obrazac očitanja prima sate rada
	NajviseAgregata = 20
	// agregataUPoljima je koliko prvih agregata u očitanju ima svoje polje
	// (AgHours1 do AgHours3); sati ostalih stoje u AgHoursDalje
	agregataUPoljima = 3
	// agregataBezBroja je koliko agregata obrazac nudi kad se broj crpki na
	// stanici ne zna
	agregataBezBroja = 3
)

// SatiAgregata su sati rada agregata redom, od prvog: prva tri uvijek, a
// dalje do zadnjeg upisanog
func (r Reading) SatiAgregata() []*int {
	return append([]*int{r.AgHours1, r.AgHours2, r.AgHours3}, r.AgHoursDalje...)
}

// PostaviSateAgregata upisuje sate rada agregata redom, od prvog; nil je
// agregat bez upisa. Prazna mjesta na kraju se ne pamte.
func (r *Reading) PostaviSateAgregata(sati []*int) {
	var prvi [agregataUPoljima]*int
	n := copy(prvi[:], sati)
	r.AgHours1, r.AgHours2, r.AgHours3 = prvi[0], prvi[1], prvi[2]
	r.AgHoursDalje = BezPraznihAgregata(sati[n:])
}

// BezPraznihAgregata su sati rada bez praznih mjesta na kraju, a nil kad
// nijedan agregat nema upis. Isti sati tako uvijek daju isti zapis.
func BezPraznihAgregata(sati []*int) []*int {
	n := len(sati)
	for n > 0 && sati[n-1] == nil {
		n--
	}
	if n == 0 {
		return nil
	}
	return slices.Clone(sati[:n])
}

// OpisSatiAgregata su sati rada za povijest očitanja, npr. „12/—/4”;
// agregati bez upisa na kraju se izostavljaju
func (r Reading) OpisSatiAgregata() string {
	sati := BezPraznihAgregata(r.SatiAgregata())
	dijelovi := make([]string, len(sati))
	for i, v := range sati {
		dijelovi[i] = "—"
		if v != nil {
			dijelovi[i] = strconv.Itoa(*v)
		}
	}
	return strings.Join(dijelovi, "/")
}

// AgregataZaOcitanje je koliko agregata obrazac očitanja nudi: onoliko
// koliko stanica ima crpki, a kad se broj ne zna, prva tri. Agregat kojem su
// sati već upisani ostaje u obrascu, da se pri izmjeni ne izgube.
func (s Structure) AgregataZaOcitanje(r Reading) int {
	n := s.BrojCrpki()
	if n == 0 {
		n = agregataBezBroja
	}
	for i, v := range r.SatiAgregata() {
		if v != nil && i >= n {
			n = i + 1
		}
	}
	return min(n, NajviseAgregata)
}

// BrojCrpki je koliko crpki stanica ima: upisani broj agregata, a bez
// njega broj crpki iz kapaciteta; 0 kad se ne zna
func (s Structure) BrojCrpki() int {
	if s.BrojAgregata > 0 {
		return s.BrojAgregata
	}
	return len(s.Crpke())
}

// ProvjeriBrojAgregata odbija broj agregata izvan razumnih granica
func (s Structure) ProvjeriBrojAgregata() error {
	if s.BrojAgregata < 0 || s.BrojAgregata > NajviseAgregata {
		return fmt.Errorf("broj agregata mora biti cijeli broj od 1 do %d; prazno polje znači da se broj čita iz kapaciteta", NajviseAgregata)
	}
	return nil
}
