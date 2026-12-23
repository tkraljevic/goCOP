package service

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"gocop/internal/models"
)

// ErrOstaoNacrt stoji uz grešku predaje kad list nije predan, a upisano je
// ipak spremljeno kao nacrt
var ErrOstaoNacrt = errors.New("upisano je spremljeno kao nacrt")

// ListSUpisanim je list za obrazac koji se vraća vodočuvaru jer spremanje ili
// predaja nije uspjela: list kakav je u bazi, ili nov kad ga nema, a preko
// njega sve što je upisano, i ono što ne prolazi provjeru. Ništa ne sprema.
// Radi i kad se list za taj dan više ne može otvoriti, jer se upisano mora
// moći pročitati i prepisati.
func (s *VodocuvarService) ListSUpisanim(ctx context.Context, u *models.User, dan time.Time, unos UnosLista) *models.VodocuvarskiList {
	l := s.listZaVracanje(ctx, u, dan)
	l.Od, l.Do = unos.Od, unos.Do
	l.Prilike, l.Naredbe, l.Opis, l.Zapazanja = unos.Prilike, unos.Naredbe, unos.Opis, unos.Zapazanja
	if zadaci, err := s.zadaciNaListu(ctx, l.UserID, dan, l.Zadaci); err == nil {
		l.Zadaci = zadaci
	}
	l.Zadaci = s.upisaniZadaci(ctx, l.UserID, l.Zadaci, unos.Zadaci)
	return l
}

// listZaVracanje je list iz baze za taj dan, a kad ga nema nov list po
// terenskoj dužnosti. Osoba bez te dužnosti dobiva list samo sa svojim imenom
// i danom. Prognoza se za nov list ne dohvaća, jer su prilike s obrasca.
func (s *VodocuvarService) listZaVracanje(ctx context.Context, u *models.User, dan time.Time) *models.VodocuvarskiList {
	if l, err := s.repo.ZaDan(ctx, u.ID.String(), dan); err == nil && l != nil {
		s.osvjeziOcitanja(ctx, l)
		return l
	}
	if d := terenskaDuznost(u); d != nil {
		if l, err := s.noviListBezPrilika(ctx, u, d, dan); err == nil {
			return l
		}
	}
	return &models.VodocuvarskiList{UserID: u.ID.String(), Ime: u.FullName, Datum: dan}
}

// upisaniZadaci stavlja na zadatke stanje i odgovor s obrasca. Zadatak koji je
// bio na obrascu, a na listu ga više nema (u međuvremenu ga je zaključio drugi
// list), dodaje se na kraj, da se ni taj odgovor ne izgubi.
func (s *VodocuvarService) upisaniZadaci(ctx context.Context, userID string, zadaci []models.ZadatakNaListu, unos map[string]UnosZadatka) []models.ZadatakNaListu {
	naListu := map[string]bool{}
	for i := range zadaci {
		z := &zadaci[i]
		naListu[z.ID] = true
		if un, ok := unos[z.ID]; ok {
			z.Status, z.Obavljeno = un.Status, un.Obavljeno
		}
	}
	for _, id := range slices.Sorted(maps.Keys(unos)) {
		if naListu[id] {
			continue
		}
		if z, err := s.repo.GetZadatak(ctx, id); err == nil && z != nil && z.UserID == userID {
			zadaci = append(zadaci, models.ZadatakNaListu{ID: id, Tekst: z.Tekst, Zadao: z.Zadao, ZadanoAt: z.ZadanoAt, Status: unos[id].Status, Obavljeno: unos[id].Obavljeno})
		}
	}
	return zadaci
}
