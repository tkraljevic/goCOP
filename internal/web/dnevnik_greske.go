package web

import (
	"log"
	"sync"
	"time"
)

// razmakIsteGreske je koliko najmanje prođe prije nego se ista greška opet
// zapiše u dnevnik programa.
const razmakIsteGreske = 10 * time.Minute

// dnevnikGresaka piše greške čitanja u dnevnik programa, istu najviše jednom
// u razmakIsteGreske. Dok kvar traje, stranice se i dalje otvaraju, a neka se
// čitanja ponavljaju za svaku letvu, pa bi ista poruka zatrpala dnevnik.
// Prazan je spreman za rad.
type dnevnikGresaka struct {
	mu       sync.Mutex
	zapisano map[string]time.Time // vrsta greške → kad je zadnji put zapisana
}

// zapisi piše poruku u dnevnik programa ako greška te vrste u zadnjih
// razmakIsteGreske već nije zapisana.
func (d *dnevnikGresaka) zapisi(sada time.Time, vrsta, oblik string, a ...any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if zadnji, ima := d.zapisano[vrsta]; ima && sada.Sub(zadnji) < razmakIsteGreske {
		return
	}
	if d.zapisano == nil {
		d.zapisano = map[string]time.Time{}
	}
	d.zapisano[vrsta] = sada
	log.Printf(oblik, a...)
}
