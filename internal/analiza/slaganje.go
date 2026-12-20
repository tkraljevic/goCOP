package analiza

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"gocop/internal/arhiva"
	"gocop/internal/prognoza"
)

// ErrNemaArhive javlja da računalo nema arhive vodostaja, pa paketa nema.
var ErrNemaArhive = errors.New("na ovom računalu nema arhive vodostaja, pa se paket za analizu ne može složiti")

// Letva je letva iz registra kako ide u letve.csv.
type Letva struct {
	Sifra, Naziv, Rijeka, Stacionaza, Drzava string
}

// Ulaz je ono iz čega se dio paketa s arhivom slaže. Sve se samo čita.
type Ulaz struct {
	Arhiva *sql.DB // arhiva vodostaja, otvorena samo za čitanje
	Stablo string  // mapa podataka: stablo CSV-ova s kvarovima i vodomjerenjima
	Letve  []Letva // letve iz registra
	Uloge  map[string]prognoza.UlogaLetve
}

// Sazetak je broj redaka bez zaglavlja po datoteci paketa.
type Sazetak map[string]int

// SloziArhivu u mapu piše dio paketa koji dolazi iz arhive: letve, satni i
// dnevni niz, izvore, kvarove, krivulje, vodomjerenja, promjene kote i
// otiske paketa letava. Letva bez podataka u arhivi stoji samo u letve.csv.
func SloziArhivu(ctx context.Context, u Ulaz, mapa string) (Sazetak, error) {
	if u.Arhiva == nil {
		return nil, ErrNemaArhive
	}
	s := &slaganje{ctx: ctx, u: u, mapa: mapa, uIzvozu: map[string]bool{}, sazetak: Sazetak{}}
	if err := s.pripremi(); err != nil {
		return nil, err
	}
	for _, d := range s.datoteke() {
		if err := s.pisi(d.ime, d.zaglavlje, d.pisi); err != nil {
			return nil, err
		}
	}
	return s.sazetak, nil
}

type slaganje struct {
	ctx         context.Context
	u           Ulaz
	mapa        string
	letve       []Letva            // letve registra po šifri
	izvezene    []string           // letve s podacima u arhivi, po šifri
	izvezena    map[string]bool    // isto, za provjeru
	velicine    map[string]string  // veličina u kojoj model čita letvu
	imaPodatke  map[string]bool    // letve s nizovima u arhivi
	imaKrivulju map[string]bool    // letve s krivuljom protoka
	tocnosti    map[string]float64 // točnost izvora iz tablice izvora arhive
	uIzvozu     map[string]bool    // izvori koji su ušli u satni ili dnevni niz
	sazetak     Sazetak
}

type datoteka struct {
	ime       string
	zaglavlje []string
	pisi      func(*pisac) error
}

// datoteke su redom kojim se pišu: izvori dolaze iza nizova, jer bilježe
// koji su izvori ušli u izvoz.
func (s *slaganje) datoteke() []datoteka {
	return []datoteka{
		{"letve.csv", glavaLetava, s.pisiLetve},
		{"satni.csv.gz", glavaSatnog, s.satni},
		{"dnevni.csv.gz", glavaDnevnog, s.dnevni},
		{"izvori.csv", glavaIzvora, s.izvori},
		{"kvarovi.csv", glavaKvarova, s.kvarovi},
		{"krivulje.csv", glavaKrivulja, s.krivulje},
		{"vodomjerenja.csv", glavaVodomjerenja, s.vodomjerenja},
		{"promjene_kote.csv", glavaPromjenaKote, s.promjeneKote},
		{"otisci.csv", glavaOtisaka, s.otisci},
	}
}

func (s *slaganje) pripremi() error {
	var err error
	if s.imaPodatke, err = s.skup(`SELECT DISTINCT letva FROM nizovi`); err != nil {
		return fmt.Errorf("nizovi arhive: %w", err)
	}
	if s.imaKrivulju, err = s.skup(`SELECT DISTINCT letva FROM hq_krivulje`); err != nil {
		return fmt.Errorf("krivulje arhive: %w", err)
	}
	if s.tocnosti, err = s.tocnostiIzvora(); err != nil {
		return fmt.Errorf("izvori arhive: %w", err)
	}
	s.posloziLetve()
	return nil
}

// posloziLetve: letve po šifri, veličina u kojoj ih model čita i one koje
// imaju podatke.
func (s *slaganje) posloziLetve() {
	s.letve = slices.SortedFunc(slices.Values(s.u.Letve), func(a, b Letva) int { return cmp.Compare(a.Sifra, b.Sifra) })
	s.velicine, s.izvezena = map[string]string{}, map[string]bool{}
	for _, l := range s.letve {
		s.velicine[l.Sifra] = s.u.Uloge[l.Sifra].VelicinaModela()
		if s.imaPodatke[l.Sifra] && !s.izvezena[l.Sifra] {
			s.izvezene = append(s.izvezene, l.Sifra)
			s.izvezena[l.Sifra] = true
		}
	}
}

// pisi otvori datoteku, preda je funkciji i zatvori je; broj redaka ide u
// sažetak.
func (s *slaganje) pisi(ime string, zaglavlje []string, fn func(*pisac) error) error {
	p, err := noviPisac(s.mapa, ime, zaglavlje...)
	if err != nil {
		return err
	}
	ferr := fn(p)
	n, zerr := p.zatvori()
	if err := errors.Join(ferr, zerr); err != nil {
		return fmt.Errorf("%s: %w", ime, err)
	}
	s.sazetak[ime] = n
	return nil
}

// redovi pročita upit nad arhivom i za svaki redak zove fn.
func (s *slaganje) redovi(upit string, fn func(*sql.Rows) error, args ...any) error {
	r, err := s.u.Arhiva.QueryContext(s.ctx, upit, args...)
	if err != nil {
		return err
	}
	defer r.Close()
	for r.Next() {
		if err := fn(r); err != nil {
			return err
		}
	}
	return r.Err()
}

func (s *slaganje) skup(upit string) (map[string]bool, error) {
	out := map[string]bool{}
	err := s.redovi(upit, func(r *sql.Rows) error {
		var v string
		err := r.Scan(&v)
		out[v] = true
		return err
	})
	return out, err
}

func (s *slaganje) tocnostiIzvora() (map[string]float64, error) {
	out := map[string]float64{}
	err := s.redovi(`SELECT naziv, tocnost FROM izvori`, func(r *sql.Rows) error {
		var n string
		var t float64
		err := r.Scan(&n, &t)
		out[n] = t
		return err
	})
	return out, err
}

var glavaLetava = []string{"letva", "naziv", "rijeka", "rkm", "drzava", "velicina_modela",
	"vrh_lanca", "ulazi", "ima_krivulju", "stacionaza", "uloge", "ima_podatke"}

func (s *slaganje) pisiLetve(p *pisac) error {
	for _, l := range s.letve {
		u := s.u.Uloge[l.Sifra]
		p.red(l.Sifra, l.Naziv, l.Rijeka, rkm(l.Stacionaza), l.Drzava, s.velicine[l.Sifra],
			logicki(vrhLanca(u)), strings.Join(u.Ulazi, ", "), logicki(s.imaKrivulju[l.Sifra]),
			l.Stacionaza, strings.Join(u.Uloge, ","), logicki(s.imaPodatke[l.Sifra]))
	}
	return nil
}

// vrhLanca: letva je ulaz satnog lanca, a sama nema računa.
func vrhLanca(u prognoza.UlogaLetve) bool {
	return len(u.Ulazi) == 0 && (slices.Contains(u.Uloge, "lanac-ulaz") || slices.Contains(u.Uloge, "odvojeni-ulaz"))
}

var glavaOtisaka = []string{"letva", "otisak_paketa", "nizova", "zapisa"}

// otisci su otisci paketa svake letve kako ih računa program. Letva čiji se
// paket ne da složiti dobiva prazan redak, da se vidi da je bila u izvozu.
func (s *slaganje) otisci(p *pisac) error {
	for _, l := range s.izvezene {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		m, err := arhiva.Izvezi(s.u.Arhiva, l, 0, "", io.Discard)
		if err != nil {
			p.red(l, "", "", "")
			continue
		}
		p.red(l, m.Otisak, strconv.Itoa(m.Nizova), strconv.Itoa(m.Zapisa))
	}
	return nil
}
