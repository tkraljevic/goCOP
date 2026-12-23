package service

import (
	"context"
	"fmt"
	"strings"

	"gocop/internal/models"
)

// Vrsta se vodi zajedno ili odvojeno kao prazno i napunjeno, a to se mijenja
// u katalogu. Uključiti se smije uvijek: što je dotad upisano bez oblika od
// tada se čita kao prazno (VrstaSredstva.VodiKao), a sam zapis se ne mijenja.
// Isključiti se smije tek kad vrste nigdje nema, jer se poslije ne zna koliko
// je čega bilo prazno, a koliko napunjeno.

// obliciZalihe su oblici u kojima roba može stajati, redom za poruku
var obliciZalihe = []string{models.OblikPrazno, models.OblikPunjeno, models.OblikPostavljeno, models.OblikNeispravno}

// provjeriIskljucivanje odbija da se vrsta koja se vodi prazno i napunjeno
// počne voditi zajedno dok je ima u skladištima, na terenu ili na putu
func (s *MtsService) provjeriIskljucivanje(ctx context.Context, v *models.VrstaSredstva) error {
	if v.ImaOblike() {
		return nil
	}
	cur, err := s.repo.GetVrsta(ctx, v.ID)
	if err != nil || cur == nil || !cur.ImaOblike() {
		return err
	}
	var ima []string
	for _, oblik := range obliciZalihe {
		gdje, err := s.gdjeJeVrste(ctx, cur, func(o string) bool { return o == oblik })
		if err != nil {
			return err
		}
		if len(gdje) > 0 {
			ima = append(ima, models.OblikNaziv(oblik)+" "+nabroji(gdje))
		}
	}
	if len(ima) == 0 {
		return nil
	}
	return fmt.Errorf("Izmjena nije spremljena. Vrsta „%s” mora se i dalje voditi prazno i napunjeno jer je još ima: %s. "+
		"Prvo zaprimi što je na putu, vrati što je na terenu i otpiši što je u skladištu. "+
		"Zatim isključi „Vodi se prazno i napunjeno” i istu količinu upiši kao primku.", cur.Naziv, strings.Join(ima, "; "))
}

// vrstePoOznaci vraća cijeli katalog, i ugašene vrste, po oznaci
func (s *MtsService) vrstePoOznaci(ctx context.Context) (map[string]models.VrstaSredstva, error) {
	vrste, err := s.repo.ListVrste(ctx, true)
	if err != nil {
		return nil, err
	}
	po := make(map[string]models.VrstaSredstva, len(vrste))
	for _, v := range vrste {
		po[v.ID] = v
	}
	return po, nil
}

// sloziStavke slaže stavke inventure koja nije zaključena po oblicima u kojima
// se vrste sada vode, i vraća katalog i knjižno stanje na dan inventure
func (s *MtsService) sloziStavke(ctx context.Context, p *models.Popis) (vrste map[string]models.VrstaSredstva, knjizno map[string]float64, err error) {
	if vrste, err = s.vrstePoOznaci(ctx); err != nil {
		return nil, nil, err
	}
	p.Stavke = stavkePoOblicima(p.Stavke, vrste)
	knjizno, err = s.knjiznoNaDan(ctx, p)
	return vrste, knjizno, err
}

// stavkePoOblicima slaže stavke inventure koja nije zaključena po oblicima u
// kojima se vrste sada vode. Katalog se može promijeniti dok inventura traje,
// ovdje ili na drugom računalu. Prebrojano bez oblika tada je prazno, uz redak
// napunjenog s nulom, a prebrojano po oblicima zbraja se u jedan redak. Bez
// toga bi zaključenje istu robu upisalo još jednom.
func stavkePoOblicima(stavke []models.PopisnaStavka, vrste map[string]models.VrstaSredstva) []models.PopisnaStavka {
	out := make([]models.PopisnaStavka, 0, len(stavke))
	mjesto := map[string]int{}
	dodaj := func(st models.PopisnaStavka) {
		kljuc := st.VrstaID + "|" + st.Oblik
		if i, ima := mjesto[kljuc]; ima {
			out[i] = zbrojiStavke(out[i], st)
			return
		}
		mjesto[kljuc] = len(out)
		out = append(out, st)
	}
	for _, st := range stavke {
		v, uKatalogu := vrste[st.VrstaID]
		if !uKatalogu || v.VodiKao(st.Oblik) == st.Oblik {
			dodaj(st)
			continue
		}
		st.Oblik = v.VodiKao(st.Oblik)
		dodaj(st)
		for _, o := range v.Oblici {
			dodaj(models.PopisnaStavka{VrstaID: v.ID, Oblik: o})
		}
	}
	return out
}

// zbrojiStavke spaja dvije stavke iste vrste u jednu; napomene ostaju obje
func zbrojiStavke(a, b models.PopisnaStavka) models.PopisnaStavka {
	a.Utvrdjeno += b.Utvrdjeno
	a.Knjizno += b.Knjizno
	a.Potrebno += b.Potrebno
	if a.Napomena != "" && b.Napomena != "" && a.Napomena != b.Napomena {
		a.Napomena += "; " + b.Napomena
	} else if a.Napomena == "" {
		a.Napomena = b.Napomena
	}
	return a
}
