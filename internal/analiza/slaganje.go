package analiza

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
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
	// Prognoze je baza prognoza, otvorena samo za čitanje: izdane prognoze,
	// naučeni satni lanac i zapisi modela, iz kojih su i uloge letava. Bez
	// nje paketa nema, osim kad je BezPrognoza: tada paket nema prognoza,
	// uloge letava su iz programa, a sažetak to kaže (KljucBezPrognoza).
	Prognoze    *sql.DB
	BezPrognoza bool
	// Tocke su kišomjeri iz registra, a Snijeg postavke modela snijega s
	// kojima prognoza računa (PostavkeSnijegaURadu); bez njih paketa nema.
	// Iz njih je kiša međusliva kakva je pala i kakva ulazi u model.
	Tocke  []models.Kisomjer
	Snijeg *prognoza.PostavkeSnijega
	// ImaSektor kaže ima li letva sektor u registru (prognoza.LetvaImaSektor),
	// kao što ga model gleda pri provjeri zapisa. Bez njega sektor se ne
	// provjerava, a sažetak to kaže (KljucBezSektora).
	ImaSektor func(letva string) bool
	// Dnevnik prima retke o slaganju: koje retke modela model ne uzima i
	// zašto, i što paket nije mogao provjeriti kao model. Može biti nil.
	Dnevnik io.Writer
	// SamoSUlogom: u paket idu samo letve registra kojima model daje ulogu,
	// po programu i po zapisima modela (noćni paket, sliv Drave i Dunava).
	// Koliko je ostalih, kaže sažetak (KljucBezUloge).
	SamoSUlogom bool
	// BezOtisaka: paket nema otisci.csv. Otisak paketa letve računa se iz
	// cijele povijesti letve, pa ga noćni paket ne računa.
	BezOtisaka bool
}

// ErrNemaPrognoza javlja da paket nema baze prognoza, a nije zatražen paket
// bez prognoza.
var ErrNemaPrognoza = errors.New("paket za analizu treba bazu prognoza; paket bez prognoza treba izričito zatražiti")

// ErrBezPrognozaSBazom javlja da je zatražen paket bez prognoza, a baza
// prognoza je zadana: nije jasno što je htio onaj tko ga slaže.
var ErrBezPrognozaSBazom = errors.New("zatražen je paket bez prognoza, a zadana je baza prognoza; zadaj jedno od toga")

// ErrNemaSnijega javlja da paket nema postavki modela snijega, pa ne zna
// koliko kiše ulazi u model.
var ErrNemaSnijega = errors.New("paket za analizu treba postavke modela snijega s kojima prognoza računa")

// Sazetak je broj redaka bez zaglavlja po datoteci paketa, uz broj letava
// koje arhiva ima, a registar nema (KljucIzvanRegistra).
type Sazetak map[string]int

// KljucIzvanRegistra je ključ sažetka s brojem letava koje imaju podatke u
// arhivi, a nema ih u registru, pa ne idu u paket.
const KljucIzvanRegistra = "letve_izvan_registra"

// KljucBezPrognoza je ključ sažetka paketa složenog bez baze prognoza, kad je
// to zatraženo (Ulaz.BezPrognoza).
const KljucBezPrognoza = "bez_prognoza"

// KljucOdbijeniZapisi je ključ sažetka s brojem redaka modela (model_letve)
// koje model ne uzima, pa letvama ne daju ni uloge. Šifre i razlozi su u
// dnevniku slaganja.
const KljucOdbijeniZapisi = "zapisi_modela_odbijeni"

// KljucBezSektora je ključ sažetka paketa složenog bez sektora letava
// (Ulaz.ImaSektor): uloge iz zapisa tada ne gledaju sektor, a model ga
// gleda.
const KljucBezSektora = "bez_sektora"

// KljucBezUloge je ključ sažetka s brojem letava registra kojima model ne
// daje ulogu, pa ne idu u paket koji traži samo letve s ulogom
// (Ulaz.SamoSUlogom).
const KljucBezUloge = "letve_bez_uloge"

// Slozi u mapu piše paket za analizu. Iz arhive idu letve, satni i dnevni
// niz, izvori, kvarovi, krivulje, vodomjerenja, promjene kote, otisci paketa
// letava te dnevna oborina točaka i kiša međuslivova, a iz baze prognoza
// izdane prognoze, kiša izdanja, promašaji i naučeni satni lanac. Otisaka
// nema uz BezOtisaka, a uz SamoSUlogom idu samo letve s ulogom. Letva bez
// podataka u arhivi stoji samo u letve.csv. Mapa podataka (Stablo) je
// obavezna, jer su u njoj popisi kvarova. Mapa paketa mora biti puna staza
// izvan mape podataka, prazna ili je ne smije biti. Datoteke nastaju u
// privremenoj mapi koja tek na kraju dobiva ime mape, pa polovičnog paketa
// nema.
func Slozi(ctx context.Context, u Ulaz, mapa string) (Sazetak, error) {
	if err := provjeriUlaz(u); err != nil {
		return nil, err
	}
	u, mapa, privremena, err := pripremiMape(u, mapa)
	if err != nil {
		return nil, err
	}
	s := &slaganje{ctx: ctx, u: u, mapa: privremena, uIzvozu: map[string]bool{}, sazetak: Sazetak{},
		poNizu: map[kljucNiza][]arhiva.KvarPrograma{}, kvarniDani: map[danNiza]bool{}, satiKvara: map[satNiza]bool{},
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

// greskaPrognoza je greška ulaza bez baze prognoza (false) i ulaza koji uz
// bazu traži paket bez prognoza (true), po Ulaz.BezPrognoza.
var greskaPrognoza = map[bool]error{false: ErrNemaPrognoza, true: ErrBezPrognozaSBazom}

// provjeriUlaz traži arhivu, bazu prognoza (osim kad je zatražen paket bez
// nje, a tada je baza greška) i postavke modela snijega.
func provjeriUlaz(u Ulaz) error {
	if u.Arhiva == nil {
		return ErrNemaArhive
	}
	if (u.Prognoze != nil) == u.BezPrognoza {
		return greskaPrognoza[u.BezPrognoza]
	}
	if u.Snijeg == nil {
		return ErrNemaSnijega
	}
	return nil
}

// slozi piše datoteke iz jedne snimke arhive, a otiske iza nje, jer paket
// letve arhivu čita svojom vezom.
func (s *slaganje) slozi() error {
	if err := s.izSnimke(); err != nil {
		return err
	}
	return s.pisiOtiske()
}

// pisiOtiske piše otisci.csv, osim u paketu bez otisaka (Ulaz.BezOtisaka).
func (s *slaganje) pisiOtiske() error {
	if s.u.BezOtisaka {
		return nil
	}
	return s.pisi("otisci.csv", glavaOtisaka, s.otisci)
}

// izSnimke čita arhivu i bazu prognoza, svaku u jednoj transakciji samo za
// čitanje, pa gradnja ili izdanje koje u međuvremenu završi ne miješa staro
// i novo u istom paketu. Obje su otvorene cijelo vrijeme: uloge letava i
// prognoze su iz iste snimke baze prognoza, a izmjereno uz prognozu iz iste
// arhive kao satni niz.
func (s *slaganje) izSnimke() error {
	tx, err := s.u.Arhiva.BeginTx(s.ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback() // snimka samo čita, nema što poništiti
	s.q = tx
	if !s.u.BezPrognoza {
		ptx, err := s.u.Prognoze.BeginTx(s.ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return fmt.Errorf("baza prognoza: %w", err)
		}
		defer ptx.Rollback() // snimka samo čita, nema što poništiti
		s.pq, s.satSnimke = ptx, trenutak().Unix()/3600
	}
	if err := s.pripremi(); err != nil {
		return err
	}
	return s.pisiSve(s.datoteke())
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
	pq          *sql.Tx                        // snimka baze prognoza; nil u paketu bez prognoza
	satSnimke   int64                          // puni sat otvaranja snimke prognoza, u unix satima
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
	satiKvara       map[satNiza]bool                    // izostavljeni sati
	slivoviKise     map[string][]string                 // šifre točaka i kišomjera po slivu kiše izdanja
	vanOpsega       map[string]bool                     // letve registra koje paket izostavlja (uOpsegu)

	ob             *oborineTocaka           // točke i kiša međuslivova
	izmjereni      map[kljucNiza]*izmjereno // pročitani satni nizovi, uz prognoze
	izmjerenoOd    *int64                   // prva sekunda izmjerenog uz prognoze (pocetakIzmjerenog)
	greskaMjerenog error                    // prva greška čitanja niza pri provjeri dana 0
}

type datoteka struct {
	ime       string
	zaglavlje []string
	pisi      func(*pisac) error
}

// datoteke iz snimke, redom kojim se pišu: dnevni dolazi iza satnog, jer
// pazi na dane s izostavljenim satom, kiša međuslivova i točke iza dnevne
// oborine točaka, jer se iz nje računaju, a izvori iza nizova, jer bilježe
// koji su izvori ušli u izvoz. Prognoze idu na kraj, kad ih ima.
func (s *slaganje) datoteke() []datoteka {
	return slices.Concat(s.datotekeArhive(), datotekePrognoza(s))
}

func (s *slaganje) datotekeArhive() []datoteka {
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
	if err := s.ucitajPopise(); err != nil {
		return err
	}
	s.ob.pripremi(s.u.Tocke, s.imaPodatke)
	s.slivoviKise = slivoviKise(s.u.Tocke)
	s.posloziLetve()
	if len(s.izvezene) == 0 {
		return ErrPrazanPaket
	}
	return nil
}

// ucitajPopise čita popise kvarova iz stabla i uloge letava.
func (s *slaganje) ucitajPopise() error {
	if err := s.ucitajKvarove(); err != nil {
		return err
	}
	return s.ucitajUloge()
}

// posloziLetve: letve po šifri, svaka jednom (ostaje prva iz registra),
// veličina u kojoj ih model čita i one koje imaju podatke. Sažetak broji
// letve koje arhiva ima, a registar nema.
func (s *slaganje) posloziLetve() {
	s.letve = slices.Clone(s.u.Letve)
	slices.SortStableFunc(s.letve, func(a, b Letva) int { return cmp.Compare(a.Sifra, b.Sifra) })
	s.letve = slices.CompactFunc(s.letve, func(a, b Letva) bool { return a.Sifra == b.Sifra })
	s.letve = s.uOpsegu(s.letve)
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

// izvanRegistra je broj letava s podacima u arhivi koje registar nema.
// Točke kiše iz registra nisu letve, pa se ne broje, a niz točke koje
// registar nema broji se kao i letva izvan registra.
func (s *slaganje) izvanRegistra() int {
	n := 0
	for l := range s.imaPodatke {
		if !s.uRegistru(l) {
			n++
		}
	}
	return n
}

// uRegistru javlja zna li registar letvu s podacima u arhivi: letva paketa,
// točka kiše ili letva koju paket namjerno izostavlja (uOpsegu).
func (s *slaganje) uRegistru(l string) bool {
	return s.izvezena[l] || s.ob.letve[l] || s.vanOpsega[l]
}

// uOpsegu su letve koje idu u paket: sve, a uz Ulaz.SamoSUlogom samo one
// kojima model daje ulogu. Izostavljene se pamte, a broj im ide u sažetak.
func (s *slaganje) uOpsegu(letve []Letva) []Letva {
	s.vanOpsega = map[string]bool{}
	if !s.u.SamoSUlogom {
		return letve
	}
	var out []Letva
	for _, l := range letve {
		if len(s.uloge[l.Sifra].Uloge) == 0 {
			s.vanOpsega[l.Sifra] = true
			continue
		}
		out = append(out, l)
	}
	s.sazetak[KljucBezUloge] = len(s.vanOpsega)
	return out
}

// ucitajUloge: uloge letava kako ih model računa uz retke modela iz snimke
// baze prognoza, istim funkcijama i s istim okvirom kao model: promašaji i
// letve zadnjeg izdanja prije snimke su iz iste snimke, satni protok letve
// iz snimke arhive, a sektor iz registra (Ulaz.ImaSektor). Broj redaka koje
// model ne uzima ide u sažetak, a šifre i razlozi u dnevnik. Paket bez
// prognoza ima uloge iz programa.
func (s *slaganje) ucitajUloge() error {
	if s.pq == nil {
		s.uloge, s.sazetak[KljucBezPrognoza] = prognoza.UlogeLetava(), 1
		return nil
	}
	s.zapisiOkvir()
	uloge, odbijeni, err := prognoza.UlogeSaZapisima(s.pq, prognoza.OkvirModela{ImaSektor: s.u.ImaSektor,
		ImaSatniProtok: func(letva string) bool { return prognoza.ImaSatniProtokIz(s.ctx, s.q, letva) }}, s.satSnimke)
	if err != nil {
		return fmt.Errorf("zapisi modela: %w", err)
	}
	s.zapisiOdbijene(odbijeni)
	s.uloge, s.sazetak[KljucOdbijeniZapisi] = uloge, len(odbijeni)
	return nil
}

// zapisiOkvir bilježi u dnevnik slaganja ono što okvir modela uz uloge zna
// samo približno, a bez sektora i u sažetak.
func (s *slaganje) zapisiOkvir() {
	if s.u.ImaSektor == nil {
		s.sazetak[KljucBezSektora] = 1
		s.zapisi("sektor letava nije zadan, pa uloge iz zapisa modela ne gledaju sektor")
	}
	s.zapisi("letve koje izdanje računa glavnim računom složene su iz zadnjeg izdanja prije snimke; " +
		"letve koje glavni račun nije izračunao baza ne pamti")
}

// zapisiOdbijene piše u dnevnik slaganja šifru i razlog svakog zapisa modela
// koji model ne uzima.
func (s *slaganje) zapisiOdbijene(odbijeni map[string]error) {
	for _, l := range slices.Sorted(maps.Keys(odbijeni)) {
		s.zapisi(fmt.Sprintf("model ne uzima zapis letve %s: %v", l, odbijeni[l]))
	}
}

// zapisi piše redak u dnevnik slaganja, ako ga ima.
func (s *slaganje) zapisi(redak string) {
	if s.u.Dnevnik != nil {
		_, _ = fmt.Fprintln(s.u.Dnevnik, redak) // dnevnik je samo obavijest; paket ne ovisi o njemu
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
