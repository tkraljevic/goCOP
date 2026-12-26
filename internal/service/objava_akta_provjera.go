package service

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// NeobjavljenAkt je ovjeren i neponišten akt sektora koji u otvorenom
// dnevniku COP-a (ili prijašnjem u lancu, za dan prije otvaranja) nema
// obavijest. Polja služe prikazu upozorenja i predpopuni obrasca zapisa.
type NeobjavljenAkt struct {
	AktID  string
	Oznaka string
	AreaID int
	Tekst  string
	Javio  string
	Dan    string
	Sat    string
}

// NeobjavljeniAktiCOP nalazi ovjerene i neponištene akte sektora kojima u
// otvorenom dnevniku COP-a j nedostaje obavijest (prepoznaje se po polju
// „Javio”, izvorAkta). Akt čiji dan vrijedi prije otvaranja dnevnika
// uspoređuje se i s prijašnjim dnevnicima u lancu aktivne obrane: ako je
// obavijest ondje, upozorenja nema. Ne upisuje ništa.
func (s *JournalService) NeobjavljeniAktiCOP(
	ctx context.Context,
	j *models.Journal,
	zapisi []models.JournalEntry,
	citajAkte func(ctx context.Context, sektor string) ([]models.Akt, error),
	sada time.Time,
) ([]NeobjavljenAkt, error) {
	if s == nil || !jeOtvorenDnevnikCOP(j) || citajAkte == nil {
		return nil, nil
	}
	akti, err := citajAkte(ctx, j.CentarSektor)
	if err != nil {
		return nil, err
	}
	dnevnici, err := s.repo.ListCOPJournals(ctx, j.CentarSektor)
	if err != nil {
		return nil, err
	}
	prethodni := lanacPrethodnihDnevnika(dnevnici, j)
	ovdje := oznakeObavijestiAkata(zapisi)
	nedostaju, ranije := podijeliNeobjavljeneAkte(akti, j, donjaGranicaLanca(j, prethodni), ovdje)
	nedostaju, err = s.dodajRanijeNeobjavljene(ctx, nedostaju, ranije, prethodni)
	if err != nil {
		return nil, err
	}
	return sloziNeobjavljeneAkte(nedostaju, j, sada), nil
}

func (s *JournalService) dodajRanijeNeobjavljene(ctx context.Context, out, ranije []models.Akt, prethodni []models.Journal) ([]models.Akt, error) {
	if len(ranije) == 0 {
		return out, nil
	}
	prije, err := s.oznakeUPrethodnima(ctx, prethodni)
	if err != nil {
		return nil, err
	}
	return dodajBezObavijesti(out, ranije, prije), nil
}

func jeOtvorenDnevnikCOP(j *models.Journal) bool {
	return j != nil && j.CentarSektor != "" && j.NosiAktivnuObranu()
}

func oznakeObavijestiAkata(zapisi []models.JournalEntry) map[string]bool {
	ima := map[string]bool{}
	for _, e := range zapisi {
		if e.Voided || !strings.HasPrefix(e.ReportedBy, izvorAkta) {
			continue
		}
		if oznaka := strings.TrimSpace(strings.TrimPrefix(e.ReportedBy, izvorAkta)); oznaka != "" {
			ima[oznaka] = true
		}
	}
	return ima
}

func lanacPrethodnihDnevnika(dnevnici []models.Journal, j *models.Journal) []models.Journal {
	if j == nil || j.StartedAt == nil {
		return nil
	}
	var out []models.Journal
	vidjeni := map[string]bool{j.ID: true}
	for cur := j; cur != nil; {
		out, cur = dodajPrethodneDnevnike(dnevnici, cur, vidjeni, out)
	}
	return out
}

func dodajPrethodneDnevnike(dnevnici []models.Journal, cur *models.Journal, vidjeni map[string]bool, out []models.Journal) ([]models.Journal, *models.Journal) {
	var najraniji *models.Journal
	for i := range dnevnici {
		d := &dnevnici[i]
		if vidjeni[d.ID] || !nadovezujeSeNa(*d, *cur) {
			continue
		}
		vidjeni[d.ID] = true
		out = append(out, *d)
		if najraniji == nil || d.StartedAt.Before(*najraniji.StartedAt) {
			najraniji = d
		}
	}
	return out, najraniji
}

func donjaGranicaLanca(j *models.Journal, prethodni []models.Journal) *time.Time {
	if j == nil || j.StartedAt == nil {
		return nil
	}
	min := pocetakDana(j.StartedAt.In(models.Zagreb))
	for _, d := range prethodni {
		if p := pocetakDana(d.StartedAt.In(models.Zagreb)); p.Before(min) {
			min = p
		}
	}
	return &min
}

func podijeliNeobjavljeneAkte(akti []models.Akt, j *models.Journal, donja *time.Time, ovdje map[string]bool) (unutar, ranije []models.Akt) {
	var pocetak *time.Time
	if j.StartedAt != nil {
		p := pocetakDana(j.StartedAt.In(models.Zagreb))
		pocetak = &p
	}
	for _, a := range akti {
		if !aktZaProvjeruObavijesti(a, donja, ovdje) {
			continue
		}
		if pocetak != nil && pocetakDana(a.Vrijedi.In(models.Zagreb)).Before(*pocetak) {
			ranije = append(ranije, a)
		} else {
			unutar = append(unutar, a)
		}
	}
	return unutar, ranije
}

func aktZaProvjeruObavijesti(a models.Akt, donja *time.Time, ovdje map[string]bool) bool {
	if !a.Ovjeren() || a.Storniran() || ovdje[a.Oznaka()] {
		return false
	}
	return donja == nil || !pocetakDana(a.Vrijedi.In(models.Zagreb)).Before(*donja)
}

func (s *JournalService) oznakeUPrethodnima(ctx context.Context, prethodni []models.Journal) (map[string]bool, error) {
	ima := map[string]bool{}
	for _, d := range prethodni {
		zapisi, err := s.repo.EntriesForJournal(ctx, d.ID)
		if err != nil {
			return nil, err
		}
		for o := range oznakeObavijestiAkata(zapisi) {
			ima[o] = true
		}
	}
	return ima, nil
}

func dodajBezObavijesti(out, kandidati []models.Akt, ima map[string]bool) []models.Akt {
	for _, a := range kandidati {
		if !ima[a.Oznaka()] {
			out = append(out, a)
		}
	}
	return out
}

func sloziNeobjavljeneAkte(akti []models.Akt, j *models.Journal, sada time.Time) []NeobjavljenAkt {
	slices.SortFunc(akti, func(a, b models.Akt) int {
		if c := a.Vrijedi.Compare(b.Vrijedi); c != 0 {
			return c
		}
		return cmp.Compare(a.Oznaka(), b.Oznaka())
	})
	out := make([]NeobjavljenAkt, 0, len(akti))
	for i := range akti {
		a := &akti[i]
		dan, sat := danZaObrazacAkta(*a, j, sada)
		out = append(out, NeobjavljenAkt{
			AktID:  a.ID,
			Oznaka: a.Oznaka(),
			AreaID: a.AreaID,
			Tekst:  TekstObjave(a),
			Javio:  izvorAkta + a.Oznaka(),
			Dan:    dan,
			Sat:    sat,
		})
	}
	return out
}

func danZaObrazacAkta(a models.Akt, j *models.Journal, sada time.Time) (string, string) {
	v := a.Vrijedi.In(models.Zagreb)
	danAkta := pocetakDana(v)
	dan := danAkta
	if j != nil && j.StartedAt != nil {
		if poc := pocetakDana(j.StartedAt.In(models.Zagreb)); dan.Before(poc) {
			dan = poc
		}
	}
	if danas := pocetakDana(sada.In(models.Zagreb)); dan.After(danas) {
		dan = danas
	}
	if dan.Equal(danAkta) {
		return dan.Format("2006-01-02"), v.Format("15:04")
	}
	return dan.Format("2006-01-02"), sada.In(models.Zagreb).Format("15:04")
}
