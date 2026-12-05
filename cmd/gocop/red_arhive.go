package main

import (
	"io"
	"sync"

	"gocop/internal/arhiva"
)

// redArhive pušta poslove ovog programa nad arhivom jedan za drugim: svježu
// arhivu, ulaganje kišomjera i snijeg na tlu. Prvi krug dana pokreće ih
// zajedno, pa je posao koji je naišao na bravu drugoga odgodio gradnju za
// idući krug, sat kasnije (5. 12. 2026. svježa arhiva 97 letvi zbog gradnje
// jedne letve kišomjera). U redu posao pričeka da drugi završi letvu koju
// gradi ili izdaje, pa nastavi. Brava arhive i dalje javlja zauzeto za
// poslove izvan reda: gumb na stranici, ugradnju paketa i naredbeni redak.
type redArhive struct {
	arh arhivaKisomjera
	mu  *sync.Mutex
}

// uRedArhive stavlja gradnju i izdavanje u red zajednički svima kojima se
// preda isti mu; bez reda (mu nil) arhiva ostaje kakva jest
func uRedArhive(arh arhivaKisomjera, mu *sync.Mutex) arhivaKisomjera {
	if mu == nil {
		return arh
	}
	return redArhive{arh: arh, mu: mu}
}

// IzgradiLetvu gradi letvu kad nijedan drugi posao iz reda ne radi s arhivom
func (r redArhive) IzgradiLetvu(letva string, zapisi io.Writer) (arhiva.Izvjestaj, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.arh.IzgradiLetvu(letva, zapisi)
}

// IzdajArhivu izdaje paket kad nijedan drugi posao iz reda ne radi s arhivom
func (r redArhive) IzdajArhivu(letva string, probno bool, zapisi io.Writer) (arhiva.IzvjestajIzdanja, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.arh.IzdajArhivu(letva, probno, zapisi)
}
