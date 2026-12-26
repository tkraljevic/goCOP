package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// mjerilaPada su mjerila popisa koja znaju i nagle padove.
type mjerilaPada struct {
	*mjerilaPopisa
	padovi []plato.Pad
	greska error
}

func (m *mjerilaPada) PadoviStadija(context.Context, string, time.Time, time.Time) ([]plato.Pad, error) {
	return m.padovi, m.greska
}

// Nagli pad je slučaj B dok ga ručno očitanje ne potvrdi: poslije toga
// vrijednosti uređaja opet vrijede. Kad se pad ne da provjeriti, slučaj je C.
func TestNagliPadJeNepotvrden(t *testing.T) {
	ctx := context.Background()
	podne := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	m := &mjerilaPada{mjerilaPopisa: &mjerilaPopisa{naucenost: plato.Naucena}}
	p := NovaProvjeraKvara(m, nil, nil)
	p.sada = func() time.Time { return podne.Add(6 * time.Hour) }
	st := &models.Station{Code: "mala-voda"}
	uSatu := func(h int) StanjeOcitanja {
		return p.Trenutno(ctx, st, podne).Za(ocitanjeU(podne.Add(time.Duration(h)*time.Hour), 20, models.ReadingSourceImport))
	}
	nepotvrdeno := StanjeOcitanja{Slucaj: KvarNepotvrden, Razlog: RazlogNaglogPada}

	m.padovi = []plato.Pad{{Od: podne, Do: podne.Add(5 * time.Hour), Prije: 412, Cm: 20, Traje: true}}
	if uSatu(-1) != (StanjeOcitanja{}) || uSatu(0) != nepotvrdeno || uSatu(6) != nepotvrdeno {
		t.Errorf("pad koji traje: %+v, %+v, %+v", uSatu(-1), uSatu(0), uSatu(6))
	}
	if u := p.uredjajSada(ctx, st.Code, func(UredjajLetve) {}); !u.nepotvrden() {
		t.Errorf("popis pada ne vidi: %+v", u)
	}
	m.padovi[0].Do, m.padovi[0].Traje = podne.Add(2*time.Hour), false
	if uSatu(2) != nepotvrdeno || uSatu(3) != (StanjeOcitanja{}) {
		t.Errorf("potvrđen pad: %+v, %+v", uSatu(2), uSatu(3))
	}
	m.padovi, m.greska = nil, errors.New("baza zaključana")
	if s := uSatu(0); s.Slucaj != KvarNeprovjeren {
		t.Errorf("pad se ne da provjeriti: %+v", s)
	}
}
