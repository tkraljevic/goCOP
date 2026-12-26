package web

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Roba na putu na Naslovnoj (Odluke 16. 11. 2026., Na putu, 4): odredište u
// kartici Čeka tebe vidi koliko mu pošiljaka stiže, a sektor i dežurni
// COP-a pošiljke koje nitko ne zaprima dulje od dana.

// NaPutuDuljeOd je koliko pošiljka smije biti na putu prije nego je COP vidi
// na Naslovnoj; mjeri se od upisa slanja
const NaPutuDuljeOd = 24 * time.Hour

// posiljke čita robu na putu po filtru; nil bez izvora, a greška kad čitanje ne uspije
func (h *DashboardHandler) posiljke(ctx context.Context, f repository.FiltarPosiljki) ([]models.Posiljka, error) {
	if h.izvori.Posiljke == nil {
		return nil, nil
	}
	return h.izvori.Posiljke(ctx, f)
}

// brojPosiljaka: „3 pošiljke”
func brojPosiljaka(n int) string {
	return fmt.Sprintf("%d %s", n, models.UzBrojHR(n, "pošiljka", "pošiljke", "pošiljaka"))
}

// stizeSkladistima: skladište kojem nešto stiže dobije redak „Stiže”
func (h *DashboardHandler) stizeSkladistima(ctx context.Context, skladista []models.Skladiste) ([]RedakKartice, error) {
	var out []RedakKartice
	var err error
	for _, s := range skladista {
		p, e := h.posiljke(ctx, repository.FiltarPosiljki{PremaSkladisteID: s.ID})
		if e != nil {
			err = errors.Join(err, e)
			continue
		}
		if n := len(p); n > 0 {
			out = append(out, RedakKartice{Ikona: "package", Glavno: "Stiže: " + brojPosiljaka(n), Sporedno: s.Naziv + " · zaprimi kad roba stigne",
				URL: "/sredstva/skladista/" + s.ID})
		}
	}
	return out, err
}

// stizeNaTeren: redak „Stiže na teren” za branjeno područje
func (h *DashboardHandler) stizeNaTeren(ctx context.Context, sektor string, area int) ([]RedakKartice, error) {
	p, err := h.posiljke(ctx, repository.FiltarPosiljki{PremaAreaID: area})
	if err != nil || len(p) == 0 {
		return nil, err
	}
	return []RedakKartice{{Ikona: "package", Glavno: "Stiže na teren: " + brojPosiljaka(len(p)), Sporedno: "zaprimi kad roba stigne",
		URL: "/sredstva/na-terenu?sektor=" + sektor}}, nil
}

// dugoNaPutu: pošiljke sektora koje su na putu dulje od dana, svaka u svom
// retku, s poveznicom na zaprimanje koje dežurni smije upisati umjesto
// odredišta
func (h *DashboardHandler) dugoNaPutu(ctx context.Context, sektor string, sad time.Time) ([]RedakKartice, error) {
	if sektor == "" {
		return nil, nil
	}
	posiljke, err := h.posiljke(ctx, repository.FiltarPosiljki{Sektor: sektor})
	if err != nil {
		return nil, err
	}
	vrste := h.vrsteSredstava(ctx)
	var out []RedakKartice
	for _, p := range posiljke {
		if sad.Sub(p.Slanje.CreatedAt) < NaPutuDuljeOd {
			continue
		}
		pp := PosiljkaNaPutu{Posiljka: p}
		out = append(out, RedakKartice{Ikona: "package", Glavno: "Na putu dulje od 24 h: " + kolicinaSredstva(p.NaPutu(), vrste[p.Slanje.VrstaID], p.Slanje.VrstaID),
			Sporedno: pp.Odakle() + " → " + pp.Kamo() + " · poslano " + danNaslovne(p.Slanje.Datum, sad), URL: "/sredstva/na-putu/" + p.Slanje.VezaID})
	}
	return out, nil
}
