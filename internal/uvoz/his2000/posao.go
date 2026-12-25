package his2000

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/trajno"
)

// Datoteka je jedna datoteka izvoza, kako je stigla: s diska ili kroz
// preglednik.
type Datoteka struct {
	Ime     string
	Sadrzaj []byte
}

// Posao zapisuje pročitano u stablo i broji što je učinio. Dnevnik prima isti
// ispis koji je naredba davala na zaslon, pa ga aplikacija pokaže uz posao.
type Posao struct {
	Cilj, Letva, Izvor string
	Probno, Zamijeni   bool
	Dnevnik            io.Writer

	Zapisano, Ostavljeno, Sporno int
}

func (p *Posao) pisi(format string, a ...any) {
	if p.Dnevnik != nil {
		fmt.Fprintf(p.Dnevnik, format, a...)
	}
}

// Uvezi razvrsta datoteke izvoza jedne postaje i zapiše ih: nizove,
// krivulje, snimke korita i vodomjerenja. HIS ne daje isti naziv datoteke
// dvaput — ime bira onaj tko izvozi — pa se svaka prepoznaje po zaglavlju.
// Vraća opise preskočenih datoteka; greška znači da zapis nije uspio.
func (p *Posao) Uvezi(datoteke []Datoteka) ([]string, error) {
	var nizovi []*Sadrzaj
	var krivulje []krivuljaIzvoz
	var profili []*Sadrzaj
	var preskoceno []string
	var mjerenja []Mjerenje
	vidjeniProfili := map[time.Time]int{} // snimka istog dana zna doći dvaput; broj je mjesto u popisu

	dat := make([]Datoteka, 0, len(datoteke))
	for _, d := range datoteke {
		nastavak := strings.ToLower(filepath.Ext(d.Ime))
		if nastavak == ".csv" || nastavak == ".xls" || nastavak == ".txt" {
			dat = append(dat, d)
		}
	}
	sort.SliceStable(dat, func(i, j int) bool { return dat[i].Ime < dat[j].Ime })

	for _, d := range dat {
		ime, sirovo := d.Ime, d.Sadrzaj
		if JeSylk(sirovo) {
			m, err := ProcitajMjerenja(sirovo)
			if err != nil {
				preskoceno = append(preskoceno, fmt.Sprintf("%s — %v", ime, err))
				continue
			}
			mjerenja = append(mjerenja, m...)
			continue
		}
		s, err := Procitaj(ime, sirovo)
		if err != nil {
			preskoceno = append(preskoceno, fmt.Sprintf("%s — %v", ime, err))
			continue
		}
		switch {
		case s.Profil != nil:
			// Dvije snimke istog dana nisu nužno ista snimka: Botovo je
			// 15.03.2016. imalo jednu s 211 i jednu sa 153 točke. Zadržava se
			// bogatija, a ne prva po redu — inače ishod ovisi o tome kojim je
			// redoslijedom izvoz složen.
			if j, ima := vidjeniProfili[s.Profil.Datum]; ima {
				if len(s.Profil.Tocke) <= len(profili[j].Profil.Tocke) {
					preskoceno = append(preskoceno, fmt.Sprintf(
						"%s (%d %s) — ista snimka korita kao %s, koja ih ima %d",
						ime, len(s.Profil.Tocke), models.UzBrojHR(len(s.Profil.Tocke), "točka", "točke", "točaka"),
						profili[j].Ime, len(profili[j].Profil.Tocke)))
					continue
				}
				preskoceno = append(preskoceno, fmt.Sprintf(
					"%s (%d %s) — ista snimka korita kao %s, koja ih ima %d",
					profili[j].Ime, len(profili[j].Profil.Tocke), models.UzBrojHR(len(profili[j].Profil.Tocke), "točka", "točke", "točaka"),
					ime, len(s.Profil.Tocke)))
				profili[j] = s
				continue
			}
			vidjeniProfili[s.Profil.Datum] = len(profili)
			profili = append(profili, s)
		case s.Krivulje != nil:
			krivulje = append(krivulje, krivuljaIzvoz{s: s, izvornik: sirovo})
		case len(s.Niz) > 0:
			nizovi = append(nizovi, s)
		default:
			raspon := ""
			if s.OdGodine > 0 {
				raspon = fmt.Sprintf(" za %d.-%d.", s.OdGodine, s.DoGodine)
			}
			preskoceno = append(preskoceno, fmt.Sprintf("%s — izvoz je prošao%s, ali mjerenja nema nijednog", ime, raspon))
		}
	}

	spojeni, preskoceniNizovi := spojiIzvoze(nizovi)
	preskoceno = append(preskoceno, preskoceniNizovi...)
	for _, s := range spojeni {
		if err := p.Niz(s); err != nil {
			return preskoceno, err
		}
	}
	if len(krivulje) > 0 {
		if err := p.krivulje(krivulje); err != nil {
			return preskoceno, err
		}
	}
	for _, s := range profili {
		if err := p.Profil(s); err != nil {
			return preskoceno, err
		}
	}
	if len(mjerenja) > 0 {
		if err := p.Mjerenja(mjerenja); err != nil {
			return preskoceno, err
		}
	}
	for _, r := range preskoceno {
		p.pisi("  preskočeno: %s\n", r)
	}
	p.pisi("\n%s\n", p.Sazetak())
	return preskoceno, nil
}

// spojiIzvoze spaja izvoze iste veličine i gustoće u jedan niz po vremenu.
// Izvoz koji se ne da spojiti jer se u istom trenutku vrijednosti razlikuju
// vraća se među preskočenima s brojem razlika.
func spojiIzvoze(nizovi []*Sadrzaj) ([]*Sadrzaj, []string) {
	type grupa struct{ spoj *Sadrzaj }
	redom := []*grupa{}
	po := map[Vrsta]*grupa{}
	var preskoceno []string
	for _, s := range nizovi {
		g, ima := po[s.Vrsta]
		if !ima {
			g = &grupa{spoj: s}
			po[s.Vrsta] = g
			redom = append(redom, g)
			continue
		}
		spoj, razlike := spojiDvaNiza(g.spoj, s)
		if razlike > 0 {
			preskoceno = append(preskoceno, fmt.Sprintf("%s — u istom trenutku %d %s %s, pa se izvoz ne spaja", s.Ime, razlike,
				models.UzBrojHR(razlike, "vrijednost", "vrijednosti", "vrijednosti"),
				models.UzBrojHR(razlike, "se razlikuje", "se razlikuju", "se razlikuje")))
			continue
		}
		g.spoj = spoj
	}
	out := make([]*Sadrzaj, 0, len(redom))
	for _, g := range redom {
		out = append(out, g.spoj)
	}
	return out, preskoceno
}

// spojiDvaNiza spaja dva izvoza iste veličine i gustoće u jedan niz po
// vremenu. Vraća spojeni niz i broj trenutaka u kojima se vrijednosti
// razlikuju; kad je broj veći od nula, nizovi se ne spajaju.
func spojiDvaNiza(a, b *Sadrzaj) (*Sadrzaj, int) {
	po := map[time.Time]string{}
	razlike := 0
	dodaj := func(s *Sadrzaj) {
		for _, v := range s.Niz {
			stari, ima := po[v.Kad]
			if ima {
				if !istiBroj(stari, v.V) {
					razlike++
				}
				continue
			}
			po[v.Kad] = v.V
		}
	}
	dodaj(a)
	dodaj(b)
	if razlike > 0 {
		return nil, razlike
	}
	niz := make([]Vrijednost, 0, len(po))
	for k, v := range po {
		niz = append(niz, Vrijednost{Kad: k, V: v, Dan: a.Niz[0].Dan})
	}
	sort.Slice(niz, func(i, j int) bool { return niz[i].Kad.Before(niz[j].Kad) })
	return &Sadrzaj{Vrsta: a.Vrsta, Niz: niz, Preskoceno: a.Preskoceno + b.Preskoceno}, 0
}

// Niz zapisuje jedan vremenski niz pod dogovorenim nazivom. Zatečeni niz se
// ne gazi: kad novi izvoz ima manje od onoga što već imamo, to se javi i
// datoteka ostaje; kad se vrijednosti razlikuju, ostaje dok nije Zamijeni.
func (p *Posao) Niz(s *Sadrzaj) error {
	od, do_ := s.Niz[0].Kad.Year(), s.Niz[len(s.Niz)-1].Kad.Year()
	ime := fmt.Sprintf("%s_%s_%s_%s_%d-%d.csv", p.Letva, p.Izvor, s.Vrsta.Velicina, s.Vrsta.Gustoca, od, do_)
	put := filepath.Join(p.Cilj, ime)
	opis := fmt.Sprintf("%-12s %-9s %7d  %s .. %s", s.Vrsta.Velicina, s.Vrsta.Gustoca,
		len(s.Niz), s.Niz[0].Kad.Format("2006-01-02"), s.Niz[len(s.Niz)-1].Kad.Format("2006-01-02"))
	if s.Preskoceno > 0 {
		opis += fmt.Sprintf("  (preskočeno %d sati kojih u lokalnom vremenu nema)", s.Preskoceno)
	}
	p.pisi("%s\n              → %s\n", opis, ime)

	var makni string
	if zat, err := zatecen(p.Cilj, p.Letva, p.Izvor, s.Vrsta); err == nil && zat != "" {
		stari, err := ucitaj(filepath.Join(p.Cilj, zat))
		if err != nil {
			return fmt.Errorf("%s: %w", zat, err)
		}
		suk, samoStari, nepostojeci := Usporedi(stari, s.Niz)
		if suk > 0 && !p.Zamijeni {
			p.pisi("              zatečeno %s: %d vrijednosti se razlikuje — ostavljam kako jest, -zamijeni ako treba drugačije\n", zat, suk)
			p.Sporno++
			return nil
		}
		if samoStari > 0 {
			p.pisi("              zatečeno %s ima %d vrijednosti kojih u novom izvozu nema — ostavljam kako jest\n", zat, samoStari)
			p.Ostavljeno++
			return nil
		}
		if nepostojeci > 0 {
			p.pisi("              zatečeno %s ima %d sati kojih u lokalnom vremenu nema — ne računaju se kao gubitak\n", zat, nepostojeci)
		}
		// naziv nosi godine, pa se pri proširenju niza datoteka zove drugačije
		// i staru treba maknuti, inače bi arhiva čitala obje
		if zat != filepath.Base(put) {
			p.pisi("              zatečeno %s zamjenjujem novim rasponom\n", zat)
			makni = zat
		}
	}
	if p.Probno {
		p.Zapisano++
		return nil
	}
	if err := os.MkdirAll(p.Cilj, 0o755); err != nil {
		return err
	}
	var b strings.Builder
	stupacVremena := "vrijeme_utc"
	if s.Niz[0].Dan {
		stupacVremena = "datum"
	}
	fmt.Fprintf(&b, "%s;%s\n", stupacVremena, s.Vrsta.Stupac)
	for _, v := range s.Niz {
		if v.Dan {
			fmt.Fprintf(&b, "%s;%s\n", v.Kad.Format("2006-01-02"), v.V)
		} else {
			fmt.Fprintf(&b, "%s;%s\n", v.Kad.Format("2006-01-02 15:04:05"), v.V)
		}
	}
	if err := trajno.Zapisi(put, []byte(b.String()), 0o644); err != nil {
		return err
	}
	if makni != "" {
		if err := os.Remove(filepath.Join(p.Cilj, makni)); err != nil {
			return err
		}
		trajno.SpustiMapu(p.Cilj)
	}
	p.Zapisano++
	return nil
}

// Krivulje spaja krivulje jednog izvoza sa zatečenom datotekom letve i čuva
// izvornik. Proba samo kaže što bi se promijenilo.
func (p *Posao) Krivulje(s *Sadrzaj, izvornik []byte) error {
	return p.krivulje([]krivuljaIzvoz{{s: s, izvornik: izvornik}})
}

// krivuljaIzvoz je jedan izvoz krivulja protoka sa svojim izvornikom.
type krivuljaIzvoz struct {
	s        *Sadrzaj
	izvornik []byte
}

// krivulje spaja sve izvoze krivulja protoka, redom po početku, u jednu
// datoteku i zapiše je jednom.
func (p *Posao) krivulje(izvozi []krivuljaIzvoz) error {
	sort.SliceStable(izvozi, func(i, j int) bool {
		return pocetakKrivulja(izvozi[i].s).Before(pocetakKrivulja(izvozi[j].s))
	})
	ime := fmt.Sprintf("hq/%s_hq_krivulje.csv", p.Letva)
	put := filepath.Join(p.Cilj, ime)
	var csv []byte
	for i, iz := range izvozi {
		p.pisiKrivulje(iz.s, ime)
		var sp SpojeneKrivulje
		var err error
		if i == 0 {
			sp, err = SpojiSDatotekom(put, iz.s)
		} else {
			sp, err = SpojiKrivulje(csv, iz.s)
		}
		if err != nil {
			return err
		}
		p.pisiSpajanje(sp)
		csv = sp.CSV
	}
	if p.Probno {
		p.Zapisano++
		return nil
	}
	if err := zapisiKrivuljeIzvoze(put, csv, izvozi); err != nil {
		return err
	}
	p.Zapisano++
	return nil
}

// pisiKrivulje kaže u dnevniku što jedan izvoz krivulja nosi.
func (p *Posao) pisiKrivulje(s *Sadrzaj, ime string) {
	p.pisi("%-12s %-9s %7d  %s .. %s\n              → %s\n", "krivulje", "protok", BrojOdsjecaka(s),
		s.Krivulje[0].Od.Format("2006"), s.Krivulje[len(s.Krivulje)-1].Do.Format("2006"), ime)
	if s.Postaja.KotaNule != "" {
		p.pisi("              uz krivulje stoji kota nule %s m i koordinate %s / %s\n",
			s.Postaja.KotaNule, s.Postaja.Sirina, s.Postaja.Duzina)
	}
}

// pocetakKrivulja je početak izvoza krivulja; izvoz je složen kronološki.
func pocetakKrivulja(s *Sadrzaj) time.Time {
	return s.Krivulje[0].Od
}

// zapisiKrivuljeIzvoze sprema izvornike svih izvoza i spojenu datoteku.
func zapisiKrivuljeIzvoze(put string, csv []byte, izvozi []krivuljaIzvoz) error {
	mapa := filepath.Join(filepath.Dir(put), "izvornik")
	if err := os.MkdirAll(mapa, 0o755); err != nil {
		return err
	}
	for _, iz := range izvozi {
		ime, err := imeIzvornika(mapa, iz.s.Ime, iz.s.Postaja.Sifra, iz.izvornik)
		if err != nil {
			return fmt.Errorf("izvornik se nije spremio: %w", err)
		}
		if err := trajno.Zapisi(filepath.Join(mapa, ime), iz.izvornik, 0o644); err != nil {
			return fmt.Errorf("izvornik se nije spremio: %w", err)
		}
	}
	if err := trajno.Zapisi(put, csv, 0o644); err != nil {
		return fmt.Errorf("upis nije uspio: %w", err)
	}
	return nil
}

// pisiSpajanje kaže u dnevniku što izvoz mijenja u zatečenoj datoteci.
func (p *Posao) pisiSpajanje(sp SpojeneKrivulje) {
	if sp.Zatecenih == 0 {
		return
	}
	for _, od := range sp.Razlikuju {
		p.pisi("              razlikuje se: %s, upisuje se krivulja iz izvoza\n", od)
	}
	for _, od := range sp.Usred {
		p.pisi("              počinje usred krivulje iz izvoza: %s, od tog dana vrijedi zatečena krivulja\n", od)
	}
	if n := len(sp.Ostaju); n > 0 {
		p.pisi("              ostaje iz zatečene datoteke: %d %s\n", n,
			models.UzBrojHR(n, "krivulja koje u izvozu nema", "krivulje kojih u izvozu nema", "krivulja kojih u izvozu nema"))
	}
	p.pisi("              nakon spajanja: %d %s\n", sp.Krivulja, models.UzBrojHR(sp.Krivulja, "krivulja", "krivulje", "krivulja"))
}

// Profil zapisuje jednu snimku korita pod datumom mjerenja.
func (p *Posao) Profil(s *Sadrzaj) error {
	pr := s.Profil
	ime := fmt.Sprintf("profil/%s_profil_%s.csv", p.Letva, pr.Datum.Format("2006-01-02"))
	p.pisi("%-12s %-9s %7d  %s, vodostaj %d cm\n              → %s\n",
		"profil", "korito", len(pr.Tocke), pr.Datum.Format("2006-01-02"), pr.Vodostaj, ime)
	if p.Probno {
		p.Zapisano++
		return nil
	}
	if err := os.MkdirAll(filepath.Join(p.Cilj, "profil"), 0o755); err != nil {
		return err
	}
	if err := trajno.Zapisi(filepath.Join(p.Cilj, ime), ProfilCSV(pr), 0o644); err != nil {
		return err
	}
	p.Zapisano++
	return nil
}

// Mjerenja zapisuje vodomjerenja uz krivulje, jer im ondje i služe. Nova se
// spajaju sa zatečenima iste letve: isto mjerenje ide jednom, a mjerenje koje
// postoji samo u staroj datoteci ostaje.
func (p *Posao) Mjerenja(m []Mjerenje) error {
	stare, err := procitajStaraMjerenja(p.Cilj, p.Letva)
	if err != nil {
		return err
	}
	sva, razlika := spojiMjerenja(stare, m)
	p.pisiMjerenja(sva, razlika)
	if p.Probno {
		p.Zapisano++
		return nil
	}
	if err := zapisiMjerenja(p.Cilj, p.Letva, sva); err != nil {
		return err
	}
	p.Zapisano++
	return nil
}

// pisiMjerenja kaže u dnevniku koliko je mjerenja i koja se istog dana
// razlikuju.
func (p *Posao) pisiMjerenja(sva []Mjerenje, razlika int) {
	ime := imeMjerenja(p.Letva, sva)
	p.pisi("%-12s %-9s %7d  %s .. %s\n              → %s\n", "vodomjerenja", "protok", len(sva),
		sva[0].Datum.Format("2006-01-02"), sva[len(sva)-1].Datum.Format("2006-01-02"), ime)
	if razlika > 0 {
		p.pisi("              istog dana ima %d %s s drugim vrijednostima; sva mjerenja ostaju\n", razlika,
			models.UzBrojHR(razlika, "mjerenje", "mjerenja", "mjerenja"))
	}
}

// imeMjerenja je ime datoteke vodomjerenja za spojeni raspon godina.
func imeMjerenja(letva string, sva []Mjerenje) string {
	return fmt.Sprintf("hq/%s_vodomjerenja_%d-%d.csv", letva, sva[0].Datum.Year(), sva[len(sva)-1].Datum.Year())
}

// zapisiMjerenja zapisuje spojena mjerenja i miče stare datoteke drugog
// raspona tek kad nova stoji.
func zapisiMjerenja(cilj, letva string, sva []Mjerenje) error {
	if err := os.MkdirAll(filepath.Join(cilj, "hq"), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintln(&b, "datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda")
	for _, v := range sva {
		fmt.Fprintf(&b, "%s;%s;%s;%s;%s\n", v.Datum.Format("2006-01-02"), v.Vodostaj, v.Brzina, v.Protok, v.Metoda)
	}
	put := filepath.Join(cilj, imeMjerenja(letva, sva))
	if err := trajno.Zapisi(put, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return makniStaraMjerenja(cilj, letva, put)
}

// makniStaraMjerenja miče datoteke vodomjerenja pod drugim rasponom u nazivu.
func makniStaraMjerenja(cilj, letva, put string) error {
	stare, err := filepath.Glob(filepath.Join(cilj, "hq", letva+"_vodomjerenja_*.csv"))
	if err != nil {
		return err
	}
	for _, s := range stare {
		if filepath.Base(s) == filepath.Base(put) {
			continue
		}
		if err := os.Remove(s); err != nil {
			return err
		}
	}
	trajno.SpustiMapu(filepath.Join(cilj, "hq"))
	return nil
}

// procitajStaraMjerenja čita sve datoteke vodomjerenja letve.
func procitajStaraMjerenja(cilj, letva string) ([]Mjerenje, error) {
	var out []Mjerenje
	putevi, err := filepath.Glob(filepath.Join(cilj, "hq", letva+"_vodomjerenja_*.csv"))
	if err != nil {
		return nil, err
	}
	for _, put := range putevi {
		m, err := procitajMjerenja(put)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(put), err)
		}
		out = append(out, m...)
	}
	return out, nil
}

// procitajMjerenja čita jednu datoteku vodomjerenja. Redak koji nije
// vodomjerenje zaustavlja čitanje, da se rukom dopisan redak ne izgubi tiho;
// prazni redci se preskaču.
func procitajMjerenja(put string) ([]Mjerenje, error) {
	b, err := os.ReadFile(put)
	if err != nil {
		return nil, err
	}
	var out []Mjerenje
	for i, r := range strings.Split(string(b), "\n") {
		r = strings.TrimSpace(r)
		if i == 0 || r == "" {
			continue
		}
		d := strings.Split(r, ";")
		if len(d) < 5 {
			return nil, fmt.Errorf("redak %d nije vodomjerenje", i+1)
		}
		datum, err := time.Parse("2006-01-02", strings.TrimSpace(d[0]))
		if err != nil {
			return nil, fmt.Errorf("redak %d nije vodomjerenje", i+1)
		}
		out = append(out, Mjerenje{Datum: datum, Vodostaj: d[1], Brzina: d[2], Protok: d[3], Metoda: d[4]})
	}
	return out, nil
}

// spojiMjerenja slaže stara i nova mjerenja po datumu, isto mjerenje zapisuje
// jednom, a vraća i koliko mjerenja istog dana nosi druge vrijednosti (ona
// sva ostaju).
func spojiMjerenja(stara, nova []Mjerenje) ([]Mjerenje, int) {
	sva := append(append([]Mjerenje(nil), stara...), nova...)
	sort.SliceStable(sva, func(i, j int) bool { return sva[i].Datum.Before(sva[j].Datum) })
	vidjeni := map[Mjerenje]bool{}
	out := make([]Mjerenje, 0, len(sva))
	for _, m := range sva {
		if vidjeni[m] {
			continue
		}
		vidjeni[m] = true
		out = append(out, m)
	}
	poDatumu := map[time.Time]int{}
	for _, m := range out {
		poDatumu[m.Datum]++
	}
	razlika := 0
	for _, n := range poDatumu {
		if n > 1 {
			razlika += n - 1
		}
	}
	return out, razlika
}

// Sazetak je jedan redak o cijelom poslu.
func (p *Posao) Sazetak() string {
	rijec := "zapisano"
	if p.Probno {
		rijec = "zapisalo bi se"
	}
	s := fmt.Sprintf("%s %d datoteka", rijec, p.Zapisano)
	if p.Ostavljeno > 0 {
		s += fmt.Sprintf(", ostavljeno zatečeno %d", p.Ostavljeno)
	}
	if p.Sporno > 0 {
		s += fmt.Sprintf(", sporno %d", p.Sporno)
	}
	return s
}

// zatecen traži datoteku iste letve, izvora, veličine i gustoće, bez obzira
// na godine u nazivu.
func zatecen(cilj, letva, izvor string, v Vrsta) (string, error) {
	predmetak := fmt.Sprintf("%s_%s_%s_%s_", letva, izvor, v.Velicina, v.Gustoca)
	stavke, err := os.ReadDir(cilj)
	if err != nil {
		return "", err
	}
	for _, s := range stavke {
		if strings.HasPrefix(s.Name(), predmetak) {
			return s.Name(), nil
		}
	}
	return "", nil
}

func ucitaj(put string) (map[time.Time]string, error) {
	b, err := os.ReadFile(put)
	if err != nil {
		return nil, err
	}
	out := map[time.Time]string{}
	for i, r := range strings.Split(string(b), "\n") {
		r = strings.TrimSpace(r)
		if i == 0 || r == "" {
			continue
		}
		d := strings.SplitN(r, ";", 2)
		if len(d) != 2 {
			continue
		}
		kad, err := vrijemeZatecenog(strings.TrimSpace(d[0]))
		if err != nil {
			continue // ni gradnja takav redak ne čita
		}
		out[kad] = d[1]
	}
	return out, nil
}

// vrijemeZatecenog čita vrijeme u oblicima koje čita i gradnja: sa sekundama,
// bez njih i sam datum. Dok se vrijeme bez sekundi preskakalo, redak je
// izgledao kao da ga nema, pa ga je novi izvoz obrisao.
func vrijemeZatecenog(s string) (time.Time, error) {
	for _, oblik := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if kad, err := time.Parse(oblik, s); err == nil {
			return kad, nil
		}
	}
	return time.Parse("2006-01-02", s)
}
