package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Ugašena vrsta ne nudi se u obrascima prometa, pa se roba koje još ima ne
// bi dala ni izdati ni otpisati. Zato se vrsta gasi tek kad je nigdje nema,
// a ugašena vrsta kojoj je ipak ostalo robe (iz doba prije te provjere)
// ostaje u stanju.

// provjeriGasenje odbija gašenje aktivne vrste dok je ima u skladištima, na
// terenu ili na putu. Izmjena već ugašene vrste nije gašenje.
func (s *MtsService) provjeriGasenje(ctx context.Context, v *models.VrstaSredstva) error {
	if v.ID == "" || v.Aktivna {
		return nil
	}
	cur, err := s.repo.GetVrsta(ctx, v.ID)
	if err != nil || cur == nil || !cur.Aktivna {
		return err
	}
	gdje, err := s.gdjeJeVrste(ctx, cur, func(string) bool { return true })
	if err != nil || len(gdje) == 0 {
		return err
	}
	return fmt.Errorf("Vrsta „%s” nije ugašena jer je još ima: %s. Prvo otpiši što je ostalo ili to prenesi u drugu vrstu, pa je onda ugasi.",
		cur.Naziv, nabroji(gdje))
}

// gdjeJeVrste nabraja mjesta na kojima vrste još ima, s količinom: svako
// skladište posebno, teren i put zajedno. Broje se samo oblici koje broji
// propušta.
func (s *MtsService) gdjeJeVrste(ctx context.Context, v *models.VrstaSredstva, broji func(oblik string) bool) ([]string, error) {
	stanja, errStanje := s.repo.Stanje(ctx, "", "", nil)
	skladista, errSkladista := s.repo.ListSkladista(ctx, "", 0, true)
	teren, errTeren := s.repo.StanjeNaTerenu(ctx, "", "")
	posiljke, errPosiljke := s.repo.ListPosiljke(ctx, repository.FiltarPosiljki{})
	if err := errors.Join(errStanje, errSkladista, errTeren, errPosiljke); err != nil {
		return nil, err
	}
	drugiOblik := func(st models.Stanje) bool { return !broji(st.Oblik) }
	stanja, teren = slices.DeleteFunc(stanja, drugiOblik), slices.DeleteFunc(teren, drugiOblik)
	posiljke = slices.DeleteFunc(posiljke, func(p models.Posiljka) bool { return !broji(p.Slanje.Oblik) })
	kolicina := func(k float64) string { return kolicinaTekst(k) + " " + v.Jedinica }
	gdje := uSkladistima(zbrojPoSkladistu(stanja)[v.ID], skladista, kolicina)
	return append(gdje, izvanSkladista(v.ID, teren, posiljke, kolicina)...), nil
}

// uSkladistima nabraja skladišta u kojima vrste ima, abecedno
func uSkladistima(po map[string]float64, skladista []models.Skladiste, kolicina func(float64) string) []string {
	var gdje []string
	for _, sk := range skladista {
		if k := po[sk.ID]; math.Abs(k) > 1e-9 {
			gdje = append(gdje, "u skladištu „"+sk.Naziv+"” "+kolicina(k))
		}
	}
	sort.Strings(gdje)
	return gdje
}

// izvanSkladista zbraja koliko je vrste na terenu i koliko na putu
func izvanSkladista(vrstaID string, teren []models.Stanje, posiljke []models.Posiljka, kolicina func(float64) string) []string {
	var naTerenu, naPutu float64
	for _, st := range teren {
		if st.VrstaID == vrstaID {
			naTerenu += st.Kolicina
		}
	}
	for _, p := range posiljke {
		if p.Slanje.VrstaID == vrstaID {
			naPutu += p.NaPutu()
		}
	}
	var gdje []string
	if math.Abs(naTerenu) > 1e-9 {
		gdje = append(gdje, "na terenu "+kolicina(naTerenu))
	}
	if math.Abs(naPutu) > 1e-9 {
		gdje = append(gdje, "na putu "+kolicina(naPutu))
	}
	return gdje
}

// nabroji spaja dijelove zarezom, a zadnji s „i”
func nabroji(dijelovi []string) string {
	if len(dijelovi) < 2 {
		return strings.Join(dijelovi, "")
	}
	return strings.Join(dijelovi[:len(dijelovi)-1], ", ") + " i " + dijelovi[len(dijelovi)-1]
}

// bezPraznihUgasenih miče iz stanja ugašene vrste kojih nigdje nema; ugašena
// vrsta kojoj je ostalo robe ostaje, da roba ne nestane iz programa
func bezPraznihUgasenih(stanje []models.StanjeVrste) []models.StanjeVrste {
	out := stanje[:0]
	for _, sv := range stanje {
		if sv.Vrsta.Aktivna || imaIcega(sv) {
			out = append(out, sv)
		}
	}
	return out
}

// imaIcega javlja stoji li išta od vrste u bilo kojem obliku
func imaIcega(sv models.StanjeVrste) bool {
	for _, k := range sv.PoOblicima {
		if math.Abs(k) > 1e-9 {
			return true
		}
	}
	return false
}
