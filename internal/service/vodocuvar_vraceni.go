package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// ErrOstaoNacrt stoji uz grešku predaje kad list nije predan, a upisano je
// ipak spremljeno kao nacrt
var ErrOstaoNacrt = errors.New("upisano je spremljeno kao nacrt")

// PonovljenaPredaja je greška predaje lista koji je isti vodočuvar već predao
// s istim sadržajem: osvježio je stranicu ili dvaput pritisnuo gumb. Ništa
// nije izgubljeno, pa mu se pokaže predani list.
type PonovljenaPredaja struct{ List *models.VodocuvarskiList }

func (p *PonovljenaPredaja) Error() string { return porukaPredanog(p.List) }

func porukaPredanog(l *models.VodocuvarskiList) string {
	return fmt.Sprintf("list od %s je predan i više se ne mijenja", l.Datum.In(models.Zagreb).Format("02.01.2006."))
}

// vecPredan je greška spremanja ili predaje lista koji je već predan
func vecPredan(l *models.VodocuvarskiList, unos UnosLista, predaj bool) error {
	if predaj && istiSadrzaj(l, unos) {
		return &PonovljenaPredaja{List: l}
	}
	return errors.New(porukaPredanog(l))
}

// istiSadrzaj javlja nosi li obrazac isto što i spremljeni list. Zadatak čiji
// je odgovor pri predaji zamijenjen onim iz evidencije nije isti.
func istiSadrzaj(l *models.VodocuvarskiList, unos UnosLista) bool {
	od, do, err := radnoVrijeme(unos)
	if err != nil || od != l.Od || do != l.Do {
		return false
	}
	upisano := [4]string{unos.Prilike, unos.Naredbe, unos.Opis, unos.Zapazanja}
	for i := range upisano {
		upisano[i] = strings.TrimSpace(upisano[i])
	}
	return upisano == [4]string{l.Prilike, l.Naredbe, l.Opis, l.Zapazanja} && istiZadaci(l.Zadaci, unos.Zadaci)
}

// istiZadaci javlja nose li zadaci lista stanja i odgovore s obrasca
func istiZadaci(zadaci []models.ZadatakNaListu, unos map[string]UnosZadatka) bool {
	naListu := map[string]UnosZadatka{}
	for _, z := range zadaci {
		naListu[z.ID] = UnosZadatka{Status: z.Status, Obavljeno: z.Obavljeno}
	}
	for id, un := range unos {
		if z, ima := naListu[id]; !ima || z.Status != un.Status || z.Obavljeno != strings.TrimSpace(un.Obavljeno) {
			return false
		}
	}
	return true
}

// radnoVrijeme je radno vrijeme s obrasca kao SS:MM, i kad je upisano „7:00”
func radnoVrijeme(unos UnosLista) (od, do string, err error) {
	var sati [2]string
	for i, v := range []string{unos.Od, unos.Do} {
		t, err := time.Parse("15:04", strings.TrimSpace(v))
		if err != nil {
			return "", "", fmt.Errorf("radno vrijeme upiši kao sate i minute, npr. 08:00")
		}
		sati[i] = t.Format("15:04")
	}
	return sati[0], sati[1], nil
}

// ListSUpisanim je list za obrazac koji se vraća vodočuvaru jer spremanje ili
// predaja nije uspjela: list kakav je u bazi, ili nov kad ga nema, a preko
// njega sve što je upisano, i ono što ne prolazi provjeru. Ništa ne sprema.
// Radi i kad se list za taj dan više ne može otvoriti, jer se upisano mora
// moći pročitati i prepisati.
func (s *VodocuvarService) ListSUpisanim(ctx context.Context, u *models.User, dan time.Time, unos UnosLista) *models.VodocuvarskiList {
	l := s.listZaVracanje(ctx, u, dan)
	l.Od, l.Do = unos.Od, unos.Do
	l.Prilike, l.Naredbe, l.Opis, l.Zapazanja = unos.Prilike, unos.Naredbe, unos.Opis, unos.Zapazanja
	if l.ID != "" || !samoStari(u) { // bez zaduženja i bez lista otvoreni zadaci se ne pokazuju
		if zadaci, err := s.zadaciNaListu(ctx, l.UserID, dan, l.Zadaci); err == nil {
			l.Zadaci = zadaci
		}
	}
	l.Zadaci = s.upisaniZadaci(ctx, l.UserID, l.Zadaci, unos.Zadaci)
	return l
}

// SpremljeniList je list osobe za dan kakav je u bazi; nil kad ga nema ili se
// ne da pročitati
func (s *VodocuvarService) SpremljeniList(ctx context.Context, u *models.User, dan time.Time) *models.VodocuvarskiList {
	l, _ := s.zaDanOsobe(ctx, u, dan) // bez njega stranica pokaže samo upisano
	return l
}

// listZaVracanje je list iz baze za taj dan, a kad ga nema nov list po
// terenskoj dužnosti. Osoba bez te dužnosti dobiva list samo sa svojim imenom
// i danom. Prognoza se za nov list ne dohvaća, jer su prilike s obrasca.
func (s *VodocuvarService) listZaVracanje(ctx context.Context, u *models.User, dan time.Time) *models.VodocuvarskiList {
	if l, err := s.zaDanOsobe(ctx, u, dan); err == nil && l != nil {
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
