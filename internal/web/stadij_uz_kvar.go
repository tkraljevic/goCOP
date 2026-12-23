package web

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Stadij letve uz kvar mjernog uređaja na zaslonima (Odluke (23. 12. 2026.),
// „Stadij obrane kad je mjerni uređaj u kvaru”): u slučaju A stadij je iz
// zadnjeg dobrog očitanja, u B iza stadija piše „nije potvrđeno”, a u C
// „nije provjereno”. Slučaj daje service.ReadingService.UzKvar, isto
// kao dokumentima.

// ZnackaStadija je značka stadija letve.
type ZnackaStadija struct {
	Tekst  string
	Razred string
}

// SetProvjeraKvara daje popisu i stranici letve provjeru kvara za stadij;
// bez nje stadij je kakav je bio.
func (h *ReadingsHandler) SetProvjeraKvara(f func() *service.ProvjeraKvara) { h.provjera = f }

func (h *ReadingsHandler) provjeraKvara() *service.ProvjeraKvara {
	if h.provjera == nil {
		return nil
	}
	return h.provjera()
}

// satDobrog je kad je izmjereno zadnje dobro očitanje: „u 04:00” danas,
// inače „22. 12. u 06:00”.
func satDobrog(t, sad time.Time) string {
	t, sad = t.In(models.Zagreb), sad.In(models.Zagreb)
	if t.Year() == sad.Year() && t.YearDay() == sad.YearDay() {
		return "u " + t.Format("15:04")
	}
	return models.DanSat(t)
}

// dodatakStadija je što stoji iza naziva stadija: u A odakle je stadij
// („ (iz očitanja u 04:00, 398 cm)”), u B i C „ · nije potvrđeno” ili
// „ · nije provjereno”; prazno bez kvara.
func dodatakStadija(k *models.StadijUzKvar, sad time.Time) string {
	switch {
	case k == nil:
		return ""
	case k.Oznacen:
		var s string
		if k.Dobro != nil && k.Dobro.LevelCm != nil {
			s = fmt.Sprintf(" (iz očitanja %s, %d cm)", satDobrog(k.Dobro.MeasuredAt, sad), *k.Dobro.LevelCm)
		}
		if k.Dodatak != "" {
			// kvar se nije dao provjeriti, pa ni to da je očitanje dobro
			s += " · " + k.Dodatak
		}
		return s
	case k.Dodatak != "":
		return " · " + k.Dodatak
	}
	return ""
}

// znackaPopisa je značka stadija u retku popisa Očitanja; nil kad letva
// nije iznad praga.
func znackaPopisa(g models.GaugeSummary, sad time.Time) *ZnackaStadija {
	f := g.FazaUzKvar()
	if g.Latest == nil || !f.InForce() {
		return nil
	}
	return &ZnackaStadija{Tekst: f.Label() + dodatakStadija(g.Kvar, sad), Razred: f.BadgeClass()}
}

// bezProvjereKvara je rečenica ispod popisa kad se za letve na njemu iznad
// praga kvar mjernog uređaja ne provjerava: na računalu bez provjere jedna
// rečenica, a inače koliko je takvih izuzetih letava (elektrane,
// akumulacije) i koje. Bez letava iznad praga rečenice nema, pa je popis
// bez obrane isti kao bez provjere kvara. Uz stadij izuzete letve zato
// nikad ne piše „nije provjereno”.
func (h *ReadingsHandler) bezProvjereKvara(ctx context.Context, letve []models.GaugeSummary) string {
	p := h.provjeraKvara()
	if p == nil {
		return ""
	}
	var izuzete []string
	for _, g := range letve {
		if g.StructureID != "" || g.Sifra == "" || g.Latest == nil || !g.FazaUzKvar().InForce() {
			continue
		}
		switch p.BezProvjere(ctx, g.Sifra) {
		case service.RazlogRacunaloBezProvjere:
			return "Ovo računalo ne provjerava kvar mjernog uređaja."
		case service.RazlogIzuzeteLetve:
			izuzete = append(izuzete, g.Name)
		}
	}
	return recenicaIzuzetih(izuzete)
}

// najviseImenaIzuzetih je koliko se izuzetih letava nabraja po imenu.
const najviseImenaIzuzetih = 5

// recenicaIzuzetih je rečenica o izuzetim letvama na popisu; prazno bez njih.
func recenicaIzuzetih(imena []string) string {
	n := len(imena)
	if n == 0 {
		return ""
	}
	popis := strings.Join(imena[:min(n, najviseImenaIzuzetih)], ", ")
	if n > najviseImenaIzuzetih {
		popis += fmt.Sprintf(" i još %d", n-najviseImenaIzuzetih)
	}
	return fmt.Sprintf("Kvar mjernog uređaja ne provjerava se za %d %s na ovom popisu (elektrane i akumulacije): %s.",
		n, models.UzBrojHR(n, "letvu", "letve", "letava"), popis)
}
