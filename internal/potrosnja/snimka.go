package potrosnja

// Snimka po poslovima: 30 sekundi snimke procesora (pprof), a odmah zatim
// snimka memorije i zadataka. Odjednom teče samo jedna. Snimke se spremaju
// u mapu potrosnja uz bazu i ne putuju nikamo: analiza vrijedi samo za to
// računalo (Odluke (2. 12. 2026.), 2). Obične se brišu same iznad 50 snimki
// ili 500 MB; sačuvane ostaju dok ih administrator ne obriše.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime/pprof"
	"slices"
	"strings"
	"sync"
	"time"
)

// Granice mape snimki
const (
	NajviseObicnih   = 50
	NajviseBajtova   = 500 << 20
	TrajanjeSnimke   = 30 * time.Second
	PosaoSnimke      = "snimka potrošnje"
	oblikImenaSnimke = "2006-01-02-150405"
	prefiksOpisa     = "opis-"
	nastavakOpisa    = ".json"
)

// ErrSnimkaTece je odgovor kad snimka već traje (i kad je snimku procesora
// pokrenulo nešto drugo u programu).
var ErrSnimkaTece = errors.New("snimka već traje")

// ErrNemaSnimke je odgovor za ime koje nije snimka u mapi.
var ErrNemaSnimke = errors.New("nema te snimke")

// imeSnimke je oblik imena: datum i vrijeme početka, uz broj ako ih je u
// istoj sekundi više. Ime iz adrese provjerava se ovim uzorkom, pa ne može
// voditi izvan mape.
var imeSnimke = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-\d{6}(-\d{1,3})?$`)

// Vrste datoteka jedne snimke
const (
	DatotekaProcesor = "cpu"
	DatotekaMemorija = "heap"
	DatotekaZadaci   = "gorutine"
)

// Snimka je opis jedne snimke (opis-….json).
type Snimka struct {
	Ime       string        `json:"ime"`
	Racunalo  string        `json:"racunalo"`
	Izdanje   string        `json:"izdanje"`
	Pocetak   time.Time     `json:"pocetak"`
	Trajanje  time.Duration `json:"trajanje"`
	Procesor  time.Duration `json:"procesor"` // procesorsko vrijeme procesa za vrijeme snimke
	Prekinuta bool          `json:"prekinuta"`
	Obrana    bool          `json:"obrana"`
	Sacuvana  bool          `json:"sacuvana"`
	Razlog    string        `json:"razlog,omitempty"`
	Bajtova   int64         `json:"-"` // zbroj datoteka, računa se pri čitanju
}

// StanjeSnimanja je snimka koja upravo teče.
type StanjeSnimanja struct {
	Tece    bool
	Ime     string
	Pocetak time.Time
	Kraj    time.Time // predviđeni kraj
}

// tekuca je snimka u tijeku
type tekuca struct {
	stanje   StanjeSnimanja
	obrana   bool
	prekini  chan struct{}
	gotovo   chan struct{}
	procesor time.Duration
	cpu      bytes.Buffer
}

// Snimac snima i drži mapu snimki jednog računala.
type Snimac struct {
	mapa     string
	trajanje time.Duration
	sad      func() time.Time
	racunalo func() string
	izdanje  string
	proces   func() Proces
	// granice mape; polja da ih test smanji
	najviseObicnih int
	najviseBajtova int64

	mu   sync.Mutex
	tece *tekuca
}

// NoviSnimac sprema snimke u mapu (obično <mapa baze>/potrosnja).
func NoviSnimac(mapa string, racunalo func() string, izdanje string) *Snimac {
	return &Snimac{mapa: mapa, trajanje: TrajanjeSnimke, sad: time.Now, racunalo: racunalo, izdanje: izdanje, proces: ProcesSada,
		najviseObicnih: NajviseObicnih, najviseBajtova: NajviseBajtova}
}

// Mapa je mapa snimki.
func (s *Snimac) Mapa() string { return s.mapa }

// Stanje kaže teče li snimka.
func (s *Snimac) Stanje() StanjeSnimanja {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tece == nil {
		return StanjeSnimanja{}
	}
	return s.tece.stanje
}

// Pocni pokreće snimku u pozadini; zatvaranje stranice je ne prekida.
// obrana se upisuje u opis snimke.
func (s *Snimac) Pocni(obrana bool) (StanjeSnimanja, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tece != nil {
		return StanjeSnimanja{}, ErrSnimkaTece
	}
	if err := os.MkdirAll(s.mapa, 0o700); err != nil {
		return StanjeSnimanja{}, fmt.Errorf("mapa snimki: %w", err)
	}
	pocetak := s.sad()
	t := &tekuca{obrana: obrana, prekini: make(chan struct{}), gotovo: make(chan struct{})}
	if err := pprof.StartCPUProfile(&t.cpu); err != nil {
		return StanjeSnimanja{}, ErrSnimkaTece
	}
	t.procesor = s.proces().Procesor
	t.stanje = StanjeSnimanja{Tece: true, Ime: s.slobodnoIme(pocetak), Pocetak: pocetak, Kraj: pocetak.Add(s.trajanje)}
	s.tece = t
	go Stalno(context.Background(), PosaoSnimke, func(context.Context) { s.snimaj(t) })
	return t.stanje, nil
}

// slobodnoIme je ime po vremenu početka koje u mapi još ne postoji
func (s *Snimac) slobodnoIme(pocetak time.Time) string {
	osnova := pocetak.Format(oblikImenaSnimke)
	ime := osnova
	for i := 2; i < 1000; i++ {
		if _, err := os.Stat(s.put(prefiksOpisa, ime, nastavakOpisa)); errors.Is(err, os.ErrNotExist) {
			break
		}
		ime = fmt.Sprintf("%s-%d", osnova, i)
	}
	return ime
}

// snimaj čeka kraj snimke ili prekid, pa sprema sve datoteke
func (s *Snimac) snimaj(t *tekuca) {
	sat := time.NewTimer(s.trajanje)
	prekinuta := false
	select {
	case <-sat.C:
	case <-t.prekini:
		sat.Stop()
		prekinuta = true
	}
	pprof.StopCPUProfile()
	kraj := s.sad()
	opis := Snimka{
		Ime: t.stanje.Ime, Racunalo: s.racunalo(), Izdanje: s.izdanje, Pocetak: t.stanje.Pocetak,
		Trajanje: kraj.Sub(t.stanje.Pocetak), Prekinuta: prekinuta, Obrana: t.obrana,
	}
	if p := s.proces(); p.ZnaProcesor && p.Procesor >= t.procesor {
		opis.Procesor = p.Procesor - t.procesor
	}
	if err := s.spremi(opis, t.cpu.Bytes()); err != nil {
		log.Printf("potrošnja resursa: snimka %s nije spremljena: %v", opis.Ime, err)
	}
	if err := s.pospremi(); err != nil {
		log.Printf("potrošnja resursa: pospremanje mape snimki: %v", err)
	}
	s.mu.Lock()
	s.tece = nil
	s.mu.Unlock()
	close(t.gotovo)
}

// spremi piše snimke procesora, memorije i zadataka, a opis zadnji: snimka
// bez opisa se ne vidi
func (s *Snimac) spremi(opis Snimka, cpu []byte) error {
	if err := os.WriteFile(s.put(DatotekaProcesor+"-", opis.Ime, ".pb.gz"), cpu, 0o600); err != nil {
		return err
	}
	for _, d := range []struct{ vrsta, profil string }{{DatotekaMemorija, "heap"}, {DatotekaZadaci, "goroutine"}} {
		var b bytes.Buffer
		err := pprof.Lookup(d.profil).WriteTo(&b, 0)
		if err == nil {
			err = os.WriteFile(s.put(d.vrsta+"-", opis.Ime, ".pb.gz"), b.Bytes(), 0o600)
		}
		if err != nil {
			return err
		}
	}
	return s.upisiOpis(opis)
}

func (s *Snimac) upisiOpis(opis Snimka) error {
	b, err := json.MarshalIndent(opis, "", "  ")
	if err == nil {
		err = os.WriteFile(s.put(prefiksOpisa, opis.Ime, nastavakOpisa), b, 0o600)
	}
	return err
}

// put je staza datoteke snimke
func (s *Snimac) put(prefiks, ime, nastavak string) string {
	return filepath.Join(s.mapa, prefiks+ime+nastavak)
}

// datotekeSnimke su sve datoteke jedne snimke, opis prvi
func (s *Snimac) datotekeSnimke(ime string) []string {
	return []string{
		s.put(prefiksOpisa, ime, nastavakOpisa), s.put(DatotekaProcesor+"-", ime, ".pb.gz"),
		s.put(DatotekaMemorija+"-", ime, ".pb.gz"), s.put(DatotekaZadaci+"-", ime, ".pb.gz"),
	}
}

// Prekini zaustavlja snimku u tijeku; snimljeno se sprema s oznakom
// „prekinuta”. Vraća false kad ništa ne teče.
func (s *Snimac) Prekini() bool {
	s.mu.Lock()
	t := s.tece
	s.mu.Unlock()
	if t == nil {
		return false
	}
	select {
	case <-t.prekini:
	default:
		close(t.prekini)
	}
	return true
}

// Zaustavi prekida snimku u tijeku i čeka da se spremi (pri gašenju
// programa).
func (s *Snimac) Zaustavi() {
	s.mu.Lock()
	t := s.tece
	s.mu.Unlock()
	if t == nil {
		return
	}
	s.Prekini()
	<-t.gotovo
}

// Snimke vraća sve snimke u mapi, najnovije prve.
func (s *Snimac) Snimke() ([]Snimka, error) {
	stavke, err := os.ReadDir(s.mapa)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Snimka
	for _, e := range stavke {
		ime, ok := strings.CutPrefix(e.Name(), prefiksOpisa)
		if !ok {
			continue
		}
		if ime, ok = strings.CutSuffix(ime, nastavakOpisa); !ok || !imeSnimke.MatchString(ime) {
			continue
		}
		if sn, err := s.procitaj(ime); err == nil {
			out = append(out, sn)
		}
	}
	slices.SortFunc(out, func(a, b Snimka) int {
		return cmp.Or(b.Pocetak.Compare(a.Pocetak), strings.Compare(b.Ime, a.Ime))
	})
	return out, nil
}

// procitaj čita opis i zbraja veličinu datoteka snimke
func (s *Snimac) procitaj(ime string) (Snimka, error) {
	b, err := os.ReadFile(s.put(prefiksOpisa, ime, nastavakOpisa))
	if err != nil {
		return Snimka{}, err
	}
	var sn Snimka
	if err := json.Unmarshal(b, &sn); err != nil {
		return Snimka{}, err
	}
	sn.Ime = ime
	for _, put := range s.datotekeSnimke(ime) {
		if fi, err := os.Stat(put); err == nil {
			sn.Bajtova += fi.Size()
		}
	}
	return sn, nil
}

// Snimka vraća jednu snimku po imenu.
func (s *Snimac) Snimka(ime string) (Snimka, error) {
	if !imeSnimke.MatchString(ime) {
		return Snimka{}, ErrNemaSnimke
	}
	sn, err := s.procitaj(ime)
	if errors.Is(err, os.ErrNotExist) {
		return Snimka{}, ErrNemaSnimke
	}
	return sn, err
}

// Datoteka vraća stazu datoteke snimke (DatotekaProcesor, DatotekaMemorija
// ili DatotekaZadaci).
func (s *Snimac) Datoteka(ime, vrsta string) (string, error) {
	if _, err := s.Snimka(ime); err != nil {
		return "", err
	}
	switch vrsta {
	case DatotekaProcesor, DatotekaMemorija, DatotekaZadaci:
	default:
		return "", ErrNemaSnimke
	}
	put := s.put(vrsta+"-", ime, ".pb.gz")
	if _, err := os.Stat(put); err != nil {
		return "", ErrNemaSnimke
	}
	return put, nil
}

// Sacuvaj izuzima snimku iz samostalnog brisanja (ili je vraća u obične).
func (s *Snimac) Sacuvaj(ime string, sacuvana bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sn, err := s.Snimka(ime)
	if err != nil {
		return err
	}
	sn.Sacuvana = sacuvana
	if err := s.upisiOpis(sn); err != nil {
		return err
	}
	if !sacuvana {
		return s.pospremiPodBravom()
	}
	return nil
}

// Obrisi briše snimku; opis prvi, pa se nedovršeno brisanje ne vidi.
func (s *Snimac) Obrisi(ime string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.Snimka(ime); err != nil {
		return err
	}
	return s.obrisi(ime)
}

func (s *Snimac) obrisi(ime string) error {
	// opis je prvi u popisu, pa se nedovršeno brisanje ne vidi
	for _, put := range s.datotekeSnimke(ime) {
		if err := os.Remove(put); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Zauzece je koliko snimki ima u mapi i koliko zauzimaju.
type Zauzece struct {
	Snimki, Sacuvanih  int
	Bajtova, Sacuvanog int64
}

// ZauzeceSnimki zbraja mapu snimki.
func ZauzeceSnimki(snimke []Snimka) Zauzece {
	var z Zauzece
	for _, sn := range snimke {
		z.Snimki++
		z.Bajtova += sn.Bajtova
		if sn.Sacuvana {
			z.Sacuvanih++
			z.Sacuvanog += sn.Bajtova
		}
	}
	return z
}

// pospremi briše najstarije obične snimke dok ih je više od 50 ili mapa
// zauzima više od 500 MB; sačuvane se ne diraju
func (s *Snimac) pospremi() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pospremiPodBravom()
}

func (s *Snimac) pospremiPodBravom() error {
	snimke, err := s.Snimke()
	if err != nil {
		return err
	}
	z := ZauzeceSnimki(snimke)
	obicnih := z.Snimki - z.Sacuvanih
	// od najstarije
	for i := len(snimke) - 1; i >= 0 && (obicnih > s.najviseObicnih || z.Bajtova > s.najviseBajtova); i-- {
		sn := snimke[i]
		if sn.Sacuvana {
			continue
		}
		if err := s.obrisi(sn.Ime); err != nil {
			return err
		}
		obicnih--
		z.Bajtova -= sn.Bajtova
	}
	return nil
}
