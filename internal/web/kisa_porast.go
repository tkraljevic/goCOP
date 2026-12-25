package web

import (
	"context"
	"log"
	"time"

	"gocop/internal/prognoza"
)

// izvorPorasta je ono iz čega se računa porast letava uz kišu, sve iz istog
// izdanja: nizovi kakve pokazuje stranica Prognoze, dnevna prognoza za letve
// kojih u nizovima nema i vodostaji u satu izdanja.
type izvorPorasta struct {
	izdano    time.Time
	nizovi    map[string]nizPrikaza
	dnevne    map[string][]prognoza.DnevnaIzdana
	polazista map[string]float64
}

// letva je najveći porast letve. Vrh se traži u nizu sa stranice Prognoze:
// sama dnevna prognoza na početku vala kasni, pa je kartica za istu letvu
// pokazivala metar manje od te stranice.
func (i izvorPorasta) letva(kod, naziv string) PorastLetve {
	pl := PorastLetve{Letva: kod, Naziv: naziv}
	polaziste, imaPolaziste := i.polazista[kod]
	pl.Cm, pl.Dan, pl.Ima = najveciPorast(i.dnevne[kod], polaziste, imaPolaziste)
	pl.Od = polazistePorasta(i.dnevne[kod], polaziste, imaPolaziste)
	pl.Kad = krajDana(i.dnevne[kod], pl.Dan)
	niz := i.nizovi[kod].Cm
	if !imaPolaziste && !pl.Ima {
		pl.Od = prvaUNizu(niz)
	}
	if vrh, sat, ima := vrhNiza(niz, pl.Od); ima {
		// oba se zaokruže prije oduzimanja, da zbroj da vrh sa stranice
		pl.Od = cijeliCm(pl.Od)
		pl.Cm, pl.Dan, pl.Ima, pl.Kad = cijeliCm(vrh)-pl.Od, (sat+23)/24, true, time.Time{}
		if sat > 0 {
			pl.Kad = i.izdano.Add(time.Duration(sat) * time.Hour)
		}
	}
	return pl
}

// vrhNiza je najviši vodostaj niza poslije sata izdanja i sat od izdanja u
// kojem je. Niz koji ne prijeđe vodostaj od daje njega u satu 0; niz bez
// vrijednosti nema vrha (ima je false).
func vrhNiza(niz []tockaPrikaza, od float64) (vrh float64, sat int, ima bool) {
	vrh = od
	for h, t := range niz {
		if h == 0 || !t.Ima {
			continue
		}
		ima = true
		if t.Vrijednost > vrh {
			vrh, sat = t.Vrijednost, h
		}
	}
	return vrh, sat, ima
}

// prvaUNizu je prva vrijednost niza; 0 kad ih nema
func prvaUNizu(niz []tockaPrikaza) float64 {
	for _, t := range niz {
		if t.Ima {
			return t.Vrijednost
		}
	}
	return 0
}

// nizoviZaslona su nizovi letava izdanja kakve pokazuje stranica Prognoze, i
// uz isto zadnje mjerenje (sadaIzdanja): o njemu na Dravi ovisi od kojeg dana
// vrijedi dnevna prognoza. Bez čitača ili izdanja ih nema.
func (h *PrognozeHandler) nizoviZaslona(ctx context.Context, izdano time.Time) map[string]nizPrikaza {
	if h == nil || izdano.IsZero() {
		return nil
	}
	c := h.citacBaze()
	if c == nil {
		return nil
	}
	c = c.Na(izdano.Unix() / 3600)
	_, letve, err := c.Pregled()
	if err != nil {
		log.Printf("porast letava uz kišu: izdanje nije pročitano: %v", err)
		return nil
	}
	postaje := h.postaje(ctx)
	h.sadaIzdanja(ctx, postaje, letve, c, izdano)
	return h.nizoviIzdanja(ctx, c, izdano, letve, postaje).nizovi
}
