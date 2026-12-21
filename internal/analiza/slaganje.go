package analiza

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// ErrNemaArhive javlja da računalo nema arhive vodostaja, pa paketa nema.
var ErrNemaArhive = errors.New("na ovom računalu nema arhive vodostaja, pa se paket za analizu ne može složiti")

// ErrPrazanPaket javlja da nijedna letva iz registra nema podataka u
// arhivi, pa paket ne bi imao što nositi.
var ErrPrazanPaket = errors.New("nijedna letva iz registra nema podataka u arhivi vodostaja, pa paket za analizu ne bi imao što nositi")

// Letva je letva iz registra kako ide u letve.csv.
type Letva struct {
	Sifra, Naziv, Rijeka, Stacionaza, Drzava string
}

// Ulaz je ono iz čega se paket slaže. Sve se samo čita.
type Ulaz struct {
	Arhiva *sql.DB // arhiva vodostaja, otvorena samo za čitanje
	Stablo string  // mapa podataka: stablo CSV-ova s kvarovima i vodomjerenjima
	Letve  []Letva // letve iz registra
	Uloge  map[string]prognoza.UlogaLetve
	// Prognoze je baza prognoza, otvorena samo za čitanje: izdane prognoze,
	// naučeni satni lanac i zapisi modela. Bez nje paket nema prognoza.
	Prognoze *sql.DB
	// Tocke su kišomjeri iz registra, a Snijeg postavke modela snijega s
	// kojima prognoza računa (PostavkeSnijegaURadu). Iz njih je kiša
	// međusliva kakva je pala i kakva ulazi u model.
	Tocke  []models.Kisomjer
	Snijeg prognoza.PostavkeSnijega
}

// Sazetak je broj redaka bez zaglavlja po datoteci paketa, uz broj letava
// koje arhiva ima, a registar nema (KljucIzvanRegistra).
type Sazetak map[string]int

// KljucIzvanRegistra je ključ sažetka s brojem letava koje imaju podatke u
// arhivi, a nema ih u registru, pa ne idu u paket.
const KljucIzvanRegistra = "letve_izvan_registra"

// Slozi u mapu piše paket za analizu. Iz arhive idu letve, satni i dnevni
// niz, izvori, kvarovi, krivulje, vodomjerenja, promjene kote, otisci paketa
// letava te dnevna oborina točaka i kiša međuslivova, a iz baze prognoza
// izdane prognoze, kiša izdanja, promašaji i naučeni satni lanac. Letva bez
// podataka u arhivi stoji samo u letve.csv. Mapa podataka (Stablo) je
// obavezna, jer su u njoj popisi kvarova. Mapa paketa mora biti puna staza
// izvan mape podataka, prazna ili je ne smije biti. Datoteke nastaju u
// privremenoj mapi koja tek na kraju dobiva ime mape, pa polovičnog paketa
// nema.
func Slozi(ctx context.Context, u Ulaz, mapa string) (Sazetak, error) {
	u, mapa, privremena, err := pripremiMape(u, mapa)
	if err != nil {
		return nil, err
	}
	s := &slaganje{ctx: ctx, u: u, mapa: privremena, uIzvozu: map[string]bool{}, sazetak: Sazetak{},
		poNizu: map[kljucNiza][]arhiva.KvarPrograma{}, kvarniDani: map[danNiza]bool{},
		ob: noveOborineTocaka()}
	err = s.slozi()
	if err == nil {
		err = predaj(privremena, mapa)
	}
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(privremena))
	}
	return s.sazetak, nil
}

// slozi piše datoteke iz jedne snimke arhive, a otiske iza nje, jer paket
// letve arhivu čita svojom vezom.
func (s *slaganje) slozi() error {
	if err := s.izSnimke(); err != nil {
		return err
	}
	return s.pisi("otisci.csv", glavaOtisaka, s.otisci)
}

// izSnimke čita arhivu u jednoj transakciji samo za čitanje, pa gradnja koja
// u međuvremenu završi ne miješa stare i nove nizove u istom paketu.
func (s *slaganje) izSnimke() error {
	tx, err := s.u.Arhiva.BeginTx(s.ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback() // snimka samo čita, nema što poništiti
	s.q = tx
	if err := s.pripremi(); err != nil {
		return err
	}
	if err := s.pisiSve(s.datoteke()); err != nil {
		return err
	}
	if s.u.Prognoze == nil {
		return nil
	}
	return s.izSnimkePrognoza()
}

// izSnimkePrognoza čita bazu prognoza u jednoj transakciji samo za čitanje,
// dok je snimka arhive još otvorena: izmjereno uz prognozu je iz iste
// arhive kao satni niz.
func (s *slaganje) izSnimkePrognoza() error {
	tx, err := s.u.Prognoze.BeginTx(s.ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback() // snimka samo čita, nema što poništiti
	s.pq = tx
	return s.pisiSve(datotekePrognoza(s))
}

func (s *slaganje) pisiSve(datoteke []datoteka) error {
	for _, d := range datoteke {
		if err := s.pisi(d.ime, d.zaglavlje, d.pisi); err != nil {
			return err
		}
	}
	return nil
}

type slaganje struct {
	ctx         context.Context
	u           Ulaz
	q           *sql.Tx                        // snimka arhive
	pq          *sql.Tx                        // snimka baze prognoza
	mapa        string                         // privremena mapa paketa
	uloge       map[string]prognoza.UlogaLetve // uloge iz programa i iz zapisa modela
	letve       []Letva                        // letve registra po šifri
	izvezene    []string                       // letve s podacima u arhivi, po šifri
	izvezena    map[string]bool                // isto, za provjeru
	velicine    map[string]string              // veličina u kojoj model čita letvu
	imaPodatke  map[string]bool                // letve s nizovima u arhivi
	imaKrivulju map[string]bool                // letve s krivuljom protoka
	uIzvozu     map[string]bool                // izvori koji su ušli u satni ili dnevni niz
	sazetak     Sazetak

	rucni, programa []arhiva.KvarPrograma               // popisi kvarova iz stabla
	poNizu          map[kljucNiza][]arhiva.KvarPrograma // isti retci po letvi i veličini
	kvarniDani      map[danNiza]bool                    // dani s izostavljenim satom

	ob *oborineTocaka // točke i kiša međuslivova
	mj *izmjereno     // zadnji pročitani satni niz, uz prognoze
}

type datoteka struct {
	ime       string
	zaglavlje []string
	pisi      func(*pisac) error
}

// datoteke iz snimke, redom kojim se pišu: dnevni dolazi iza satnog, jer
// pazi na dane s izostavljenim satom, kiša međuslivova i točke iza dnevne
// oborine točaka, jer se iz nje računaju, a izvori iza nizova, jer bilježe
// koji su izvori ušli u izvoz.
func (s *slaganje) datoteke() []datoteka {
	return []datoteka{
		{"letve.csv", glavaLetava, s.pisiLetve},
		{"satni.csv.gz", glavaSatnog, s.satni},
		{"dnevni.csv.gz", glavaDnevnog, s.dnevni},
		{"oborina_tocke_dnevno.csv.gz", glavaOborineTocaka, s.oborinaTocaka},
		{"oborina_slivovi_dnevno.csv", glavaKiseSlivova, s.kisaSlivova},
		{"tocke.csv", glavaTocaka, s.pisiTocke},
		{"izvori.csv", glavaIzvora, s.izvori},
		{"kvarovi.csv", glavaKvarova, s.kvarovi},
		{"krivulje.csv", glavaKrivulja, s.krivulje},
		{"vodomjerenja.csv", glavaVodomjerenja, s.vodomjerenja},
		{"promjene_kote.csv", glavaPromjenaKote, s.promjeneKote},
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
	if err := s.ucitajKvarove(); err != nil {
		return err
	}
	if err := s.ucitajUloge(); err != nil {
		return err
	}
	s.ob.pripremi(s.u.Tocke, s.imaPodatke)
	s.posloziLetve()
	if len(s.izvezene) == 0 {
		return ErrPrazanPaket
	}
	return nil
}

// posloziLetve: letve po šifri, svaka jednom (ostaje prva iz registra),
// veličina u kojoj ih model čita i one koje imaju podatke. Sažetak broji
// letve koje arhiva ima, a registar nema.
func (s *slaganje) posloziLetve() {
	s.letve = slices.Clone(s.u.Letve)
	slices.SortStableFunc(s.letve, func(a, b Letva) int { return cmp.Compare(a.Sifra, b.Sifra) })
	s.letve = slices.CompactFunc(s.letve, func(a, b Letva) bool { return a.Sifra == b.Sifra })
	s.velicine, s.izvezena = map[string]string{}, map[string]bool{}
	for _, l := range s.letve {
		s.velicine[l.Sifra] = s.uloge[l.Sifra].VelicinaModela()
		if s.imaPodatke[l.Sifra] {
			s.izvezene = append(s.izvezene, l.Sifra)
			s.izvezena[l.Sifra] = true
		}
	}
	s.sazetak[KljucIzvanRegistra] = s.izvanRegistra()
}

// izvanRegistra je broj letava s podacima u arhivi koje registar nema;
// točke kiše nisu letve, pa se ne broje.
func (s *slaganje) izvanRegistra() int {
	n := 0
	for l := range s.imaPodatke {
		if !s.izvezena[l] && !s.ob.letve[l] {
			n++
		}
	}
	return n
}

// ucitajUloge dopuni uloge iz programa letvama koje model računa iz zapisa
// modela; bez baze prognoza ostaju uloge iz programa.
func (s *slaganje) ucitajUloge() error {
	s.uloge = s.u.Uloge
	if s.u.Prognoze == nil {
		return nil
	}
	zapisi, _, err := prognoza.ZapisiLetvi(s.u.Prognoze)
	if err != nil {
		return fmt.Errorf("zapisi modela: %w", err)
	}
	s.uloge = ulogeSaZapisima(s.u.Uloge, zapisi)
	return nil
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

// redovi pročita upit nad snimkom arhive i za svaki redak zove fn.
func (s *slaganje) redovi(upit string, fn func(*sql.Rows) error, args ...any) error {
	return s.redoviIz(s.q, upit, fn, args...)
}

// redoviIz pročita upit nad snimkom q i za svaki redak zove fn.
func (s *slaganje) redoviIz(q *sql.Tx, upit string, fn func(*sql.Rows) error, args ...any) error {
	r, err := q.QueryContext(s.ctx, upit, args...)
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

var glavaLetava = []string{"letva", "naziv", "rijeka", "rkm", "drzava", "velicina_modela",
	"vrh_lanca", "ulazi", "ima_krivulju", "stacionaza", "uloge", "ima_podatke"}

func (s *slaganje) pisiLetve(p *pisac) error {
	for _, l := range s.letve {
		u := s.uloge[l.Sifra]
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

// otisci su otisci paketa svake letve kako ih računa program. Svaka letva
// u paketu ima nizove, pa je svaka greška paketa letve greška slaganja.
func (s *slaganje) otisci(p *pisac) error {
	for _, l := range s.izvezene {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		m, err := arhiva.Izvezi(s.u.Arhiva, l, 0, "", io.Discard)
		if err != nil {
			return fmt.Errorf("%s: %w", l, err)
		}
		p.red(l, m.Otisak, strconv.Itoa(m.Nizova), strconv.Itoa(m.Zapisa))
	}
	return nil
}
