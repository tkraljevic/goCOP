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
	zaliha, err := s.zalihaVrste(ctx, cur)
	if err != nil {
		return err
	}
	gdje := zaliha.gdje(func(string) bool { return true })
	if len(gdje) == 0 {
		return nil
	}
	return fmt.Errorf("Vrsta „%s” nije ugašena jer je još ima: %s. Prvo otpiši što je ostalo ili to prenesi u drugu vrstu, pa je onda ugasi.",
		cur.Naziv, nabroji(gdje))
}

// zalihaVrste je sve što jedne vrste ima: po skladištima, na terenu i na putu
type zalihaVrste struct {
	vrsta                *models.VrstaSredstva
	skladista            []models.Skladiste
	uSkladistu, naTerenu []models.Stanje
	naPutu               []models.Posiljka
}

// zalihaVrste čita gdje vrste ima; ono čega nema ostaje prazno
func (s *MtsService) zalihaVrste(ctx context.Context, v *models.VrstaSredstva) (*zalihaVrste, error) {
	stanja, errStanje := s.repo.Stanje(ctx, "", "", nil)
	skladista, errSkladista := s.repo.ListSkladista(ctx, "", 0, true)
	teren, errTeren := s.repo.StanjeNaTerenu(ctx, "", "")
	posiljke, errPosiljke := s.repo.ListPosiljke(ctx, repository.FiltarPosiljki{})
	if err := errors.Join(errStanje, errSkladista, errTeren, errPosiljke); err != nil {
		return nil, err
	}
	druga := func(st models.Stanje) bool { return st.VrstaID != v.ID }
	return &zalihaVrste{vrsta: v, skladista: skladista, uSkladistu: slices.DeleteFunc(stanja, druga), naTerenu: slices.DeleteFunc(teren, druga),
		naPutu: slices.DeleteFunc(posiljke, func(p models.Posiljka) bool { return p.Slanje.VrstaID != v.ID })}, nil
}

// kolicina je količina s jedinicom vrste, za poruku
func (z *zalihaVrste) kolicina(k float64) string { return kolicinaTekst(k) + " " + z.vrsta.Jedinica }

// gdje nabraja mjesta na kojima vrste još ima, s količinom: svako skladište
// posebno, teren i put zajedno. Broje se samo oblici koje broji propušta.
func (z *zalihaVrste) gdje(broji func(oblik string) bool) []string {
	poSkladistu := map[string]float64{}
	for _, st := range z.uSkladistu {
		if broji(st.Oblik) {
			poSkladistu[st.SkladisteID] += st.Kolicina
		}
	}
	var naTerenu, naPutu float64
	for _, st := range z.naTerenu {
		if broji(st.Oblik) {
			naTerenu += st.Kolicina
		}
	}
	for _, p := range z.naPutu {
		if broji(p.Slanje.Oblik) {
			naPutu += p.NaPutu()
		}
	}
	gdje := uSkladistima(poSkladistu, z.skladista, z.kolicina)
	if math.Abs(naTerenu) > 1e-9 {
		gdje = append(gdje, "na terenu "+z.kolicina(naTerenu))
	}
	if math.Abs(naPutu) > 1e-9 {
		gdje = append(gdje, "na putu "+z.kolicina(naPutu))
	}
	return gdje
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
