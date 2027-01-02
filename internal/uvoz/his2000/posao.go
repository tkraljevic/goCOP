package his2000

import (
	"bytes"
	"encoding/csv"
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
	// KotaStara i KotaNova su kote nule letve (TRST i HVRS71) za prepoznavanje
	// visinskog sustava snimki korita.
	KotaStara, KotaNova float64
	Dnevnik             io.Writer

	Zapisano, Ostavljeno, Sporno int
	// Napomene su rečenice uz završnu poruku: što je posao odlučio umjesto
	// osobe, npr. iz kojeg je od dva izvoza uzeta krivulja
	Napomene []string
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
	var krivulje []*krivuljaIzvoz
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
			krivulje = append(krivulje, noviIzvozKrivulja(s, sirovo))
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

	razlozi, err := p.upisiNizove(nizovi)
	preskoceno = append(preskoceno, razlozi...)
	if err != nil {
		return preskoceno, err
	}
	razlozi, err = p.krivulje(krivulje)
	preskoceno = append(preskoceno, razlozi...)
	if err != nil {
		return preskoceno, err
	}
	razlozi, err = p.upisiProfile(profili)
	preskoceno = append(preskoceno, razlozi...)
	if err != nil {
		return preskoceno, err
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

// upisiNizove spaja izvoze istih nizova i zapisuje ih. Datoteke koje se ne
// upisuju vraća s razlogom.
func (p *Posao) upisiNizove(nizovi []*Sadrzaj) ([]string, error) {
	spojeni, preskoceno, err := p.spojiIzvoze(nizovi)
	if err != nil {
		return preskoceno, err
	}
	for _, s := range spojeni {
		if err := p.Niz(s); err != nil {
			return preskoceno, err
		}
	}
	return preskoceno, nil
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

	makni, nastavi, err := p.provjeriZatecene(s, filepath.Base(put))
	if err != nil || !nastavi {
		return err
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
	if err := makniDatoteke(p.Cilj, makni); err != nil {
		return err
	}
	p.Zapisano++
	return nil
}

// provjeriZatecene uspoređuje novi izvoz sa svim zatečenim datotekama istog
// niza. Kad ijedna ima sukob bez Zamijeni ili vrijednosti kojih u izvozu nema,
// vraća nastavi=false i ništa se ne mijenja; inače vraća imena datoteka koje
// treba ukloniti nakon upisa.
func (p *Posao) provjeriZatecene(s *Sadrzaj, novoIme string) (makni []string, nastavi bool, err error) {
	imena, err := zateceni(p.Cilj, p.Letva, p.Izvor, s.Vrsta)
	if err != nil {
		return nil, true, nil
	}
	for _, zat := range imena {
		ok, err := p.usporediZateceni(zat, s)
		if err != nil || !ok {
			return nil, false, err
		}
	}
	for _, zat := range imena {
		// naziv nosi godine, pa se pri proširenju niza datoteka zove drugačije
		// i staru treba maknuti, inače bi arhiva čitala obje
		if zat != novoIme {
			p.pisi("              zatečeno %s zamjenjujem novim rasponom\n", zat)
			makni = append(makni, zat)
		}
	}
	return makni, true, nil
}

// usporediZateceni čita jednu zatečenu datoteku niza i provjerava smije li je
// novi izvoz zamijeniti.
func (p *Posao) usporediZateceni(zat string, s *Sadrzaj) (bool, error) {
	stari, err := ucitaj(filepath.Join(p.Cilj, zat))
	if err != nil {
		return false, fmt.Errorf("%s: %w", zat, err)
	}
	suk, samoStari, nepostojeci := Usporedi(stari, s.Niz)
	if suk > 0 && !p.Zamijeni {
		p.pisi("              zatečeno %s: %d vrijednosti se razlikuje — ostavljam kako jest, -zamijeni ako treba drugačije\n", zat, suk)
		p.Sporno++
		return false, nil
	}
	if samoStari > 0 {
		p.pisi("              zatečeno %s ima %d vrijednosti kojih u novom izvozu nema — ostavljam kako jest\n", zat, samoStari)
		p.Ostavljeno++
		return false, nil
	}
	if nepostojeci > 0 {
		p.pisi("              zatečeno %s ima %d sati kojih u lokalnom vremenu nema — ne računaju se kao gubitak\n", zat, nepostojeci)
	}
	return true, nil
}

// makniDatoteke uklanja stare datoteke niza zamijenjene novim rasponom.
func makniDatoteke(cilj string, imena []string) error {
	if len(imena) == 0 {
		return nil
	}
	for _, ime := range imena {
		if err := os.Remove(filepath.Join(cilj, ime)); err != nil {
			return err
		}
	}
	trajno.SpustiMapu(cilj)
	return nil
}

// Krivulje spaja krivulje jednog izvoza sa zatečenom datotekom letve i čuva
// izvornik. Proba samo kaže što bi se promijenilo.
func (p *Posao) Krivulje(s *Sadrzaj, izvornik []byte) error {
	_, err := p.krivulje([]*krivuljaIzvoz{noviIzvozKrivulja(s, izvornik)})
	return err
}

// krivulje spaja sve izvoze krivulja protoka, od starijeg prema novijem, u
// jednu datoteku i zapiše je jednom. Kad se dva izvoza razlikuju, a ne vidi se
// koji vrijedi, ne upisuje ništa i vraća razlog za svaku datoteku.
func (p *Posao) krivulje(izvozi []*krivuljaIzvoz) ([]string, error) {
	if razlozi := p.izaberiKrivulje(izvozi); len(razlozi) > 0 || len(izvozi) == 0 {
		return razlozi, nil
	}
	ime := fmt.Sprintf("hq/%s_hq_krivulje.csv", p.Letva)
	put := filepath.Join(p.Cilj, ime)
	csv, err := p.spojiKrivulje(put, ime, izvozi)
	if err != nil {
		return nil, err
	}
	if p.Probno {
		p.Zapisano++
		return nil, nil
	}
	if err := zapisiKrivuljeIzvoze(put, csv, izvozi); err != nil {
		return nil, err
	}
	p.Zapisano++
	return nil, nil
}

// spojiKrivulje spaja izvoze redom s datotekom na putu i vraća što bi se
// upisalo.
func (p *Posao) spojiKrivulje(put, ime string, izvozi []*krivuljaIzvoz) ([]byte, error) {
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
			return nil, err
		}
		p.pisiSpajanje(sp)
		csv = sp.CSV
	}
	return csv, nil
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
func zapisiKrivuljeIzvoze(put string, csv []byte, izvozi []*krivuljaIzvoz) error {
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

// upisiProfile zapisuje snimke korita iz izvoza i vraća razloge za preskočene.
func (p *Posao) upisiProfile(profili []*Sadrzaj) ([]string, error) {
	var preskoceno []string
	for _, s := range profili {
		razlog, err := p.upisiProfil(s)
		if err != nil {
			return preskoceno, err
		}
		if razlog != "" {
			preskoceno = append(preskoceno, razlog)
		}
	}
	return preskoceno, nil
}

// upisiProfil zapisuje jednu snimku korita pod datumom mjerenja, ili vraća
// razlog zašto je preskočena. Postojeću snimku ne mijenja.
func (p *Posao) upisiProfil(s *Sadrzaj) (string, error) {
	ime := filepath.Join("profil", ImeProfila(p.Letva, s.Profil))
	zaUpis, razlog := p.pripremiProfil(s, ime)
	if razlog != "" {
		return razlog, nil
	}
	p.pisi("%-12s %-9s %7d  %s, vodostaj %d cm (%s)\n              → %s\n",
		"profil", "korito", len(zaUpis.Tocke), zaUpis.Datum.Format("2006-01-02"), zaUpis.Vodostaj, zaUpis.Sustav, ime)
	if p.Probno {
		p.Zapisano++
		return "", nil
	}
	if err := os.MkdirAll(filepath.Join(p.Cilj, "profil"), 0o755); err != nil {
		return "", err
	}
	if err := trajno.Zapisi(filepath.Join(p.Cilj, ime), ProfilCSV(&zaUpis), 0o644); err != nil {
		return "", err
	}
	p.Zapisano++
	return "", nil
}

// pripremiProfil provjerava postoji li već snimka istog dana i prepoznaje
// visinski sustav po kotama letve, vraćajući profil za upis ili razlog preskoka.
func (p *Posao) pripremiProfil(s *Sadrzaj, ime string) (Profil, string) {
	pr := *s.Profil
	naziv := imeSnimke(s, ime)
	if postojiDatoteka(filepath.Join(p.Cilj, ime)) {
		return pr, fmt.Sprintf("%s — snimka korita od %s već postoji; možeš je zamijeniti na stranici Unos u arhivu → Snimke poprečnog profila korita",
			naziv, pr.Datum.Format("2006-01-02"))
	}
	if pr.Sustav == "" {
		pr.Sustav = PrepoznajSustav(pr.KotaNule, p.KotaStara, p.KotaNova)
	}
	if pr.Sustav == "" {
		return pr, razlogSustava(naziv, pr.KotaNule)
	}
	return pr, ""
}

// postojiDatoteka javlja stoji li na putu postojeća datoteka, a ne mapa.
func postojiDatoteka(put string) bool {
	info, err := os.Stat(put)
	return err == nil && !info.IsDir()
}

// imeSnimke vraća naziv datoteke snimke za ispis u izvještaju uvoza.
func imeSnimke(s *Sadrzaj, ime string) string {
	if s.Ime != "" {
		return s.Ime
	}
	return filepath.Base(ime)
}

// razlogSustava objašnjava da se visinski sustav snimke nije dao prepoznati i
// upućuje na stranicu gdje se može odabrati.
func razlogSustava(ime, kota string) string {
	if k := strings.TrimSpace(kota); k != "" {
		return fmt.Sprintf("%s — visinski sustav snimke korita (kota nule %s) ne da se prepoznati; uvezi je na stranici Unos u arhivu → Snimke poprečnog profila korita", ime, k)
	}
	return fmt.Sprintf("%s — visinski sustav snimke korita ne da se prepoznati; uvezi je na stranici Unos u arhivu → Snimke poprečnog profila korita", ime)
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
	put := filepath.Join(cilj, imeMjerenja(letva, sva))
	if err := trajno.Zapisi(put, mjerenjaCSV(sva), 0o644); err != nil {
		return err
	}
	return makniStaraMjerenja(cilj, letva, put)
}

// mjerenjaCSV je sadržaj datoteke vodomjerenja. Metoda je komentar mjeritelja,
// pa točka-zarez ili navodnik u njoj ide pod navodnike.
func mjerenjaCSV(sva []Mjerenje) []byte {
	redci := [][]string{{"datum", "vodostaj_cm", "srednja_brzina_ms", "protok_m3s", "metoda"}}
	for _, v := range sva {
		redci = append(redci, []string{v.Datum.Format("2006-01-02"), v.Vodostaj, v.Brzina, v.Protok, v.Metoda})
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Comma = ';'
	_ = w.WriteAll(redci) // pisanje u bytes.Buffer ne pada
	return b.Bytes()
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
		// metoda je zadnji stupac, pa je sve iza četvrte točke-zareza njezino
		d := strings.SplitN(r, ";", 5)
		if len(d) < 5 {
			return nil, fmt.Errorf("redak %d nije vodomjerenje", i+1)
		}
		datum, err := time.Parse("2006-01-02", strings.TrimSpace(d[0]))
		if err != nil {
			return nil, fmt.Errorf("redak %d nije vodomjerenje", i+1)
		}
		out = append(out, Mjerenje{Datum: datum, Vodostaj: d[1], Brzina: d[2], Protok: d[3], Metoda: procitajMetodu(d[4])})
	}
	return out, nil
}

// procitajMetodu čita metodu iz retka datoteke. Pod navodnicima je zapisana
// kako jest. Bez njih je iz starije datoteke, koja je komentar prepisivala
// onako kako ga nosi SYLK, s udvojenom točkom-zarezom.
func procitajMetodu(s string) string {
	if n := len(s); n >= 2 && s[0] == '"' && s[n-1] == '"' {
		return strings.ReplaceAll(s[1:n-1], `""`, `"`)
	}
	return bezUdvojenih(s)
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

// Sazetak je završna poruka: jedan redak o cijelom poslu, pa napomene.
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
	return strings.Join(append([]string{s}, p.Napomene...), "\n")
}

// zateceni traži sve datoteke iste letve, izvora, veličine i gustoće, bez
// obzira na godine u nazivu.
func zateceni(cilj, letva, izvor string, v Vrsta) ([]string, error) {
	predmetak := fmt.Sprintf("%s_%s_%s_%s_", letva, izvor, v.Velicina, v.Gustoca)
	stavke, err := os.ReadDir(cilj)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range stavke {
		if strings.HasPrefix(s.Name(), predmetak) {
			out = append(out, s.Name())
		}
	}
	return out, nil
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
