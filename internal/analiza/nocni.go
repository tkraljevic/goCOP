package analiza

import (
	"archive/zip"
	"bytes"
	"cmp"
	"compress/flate"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gocop/internal/arhiva"
)

// MapaNocnog je ime mape složenog noćnog paketa, unutar mape iz postavke
// računala.
const MapaNocnog = "paket"

// DanaSvjezih je broj dana koje nosi svježi ZIP noćnog paketa.
const DanaSvjezih = 30

// KljucDijelova je ključ sažetka noćnog paketa s brojem ZIP dijelova, bez
// svježeg ZIP-a.
const KljucDijelova = "dijelova"

// granicaDijela je veličina dijela noćnog paketa u bajtovima. Datoteka veća
// od nje ide sama u svoj dio. Testovi je smanjuju.
var granicaDijela int64 = 90_000_000

// rezervaProcitaj je mjesto koje se u prvom dijelu čuva za procitaj_me.txt:
// on nastaje tek kad su dijelovi raspoređeni.
const rezervaProcitaj = 64 << 10

// razinaZipa je razina sažimanja kojom archive/zip sažima stavku, pa
// izmjerena veličina odgovara onoj u ZIP-u.
const razinaZipa = 5

// radnaNocnog je ime radne mape noćnog slaganja (uz točku i broj).
const radnaNocnog = "slaganje"

// slozi slaže paket od kojeg nastaje noćni; testovi ga zamjenjuju.
var slozi = Slozi

// Nocni su podaci noćnog paketa koje slaganje ne zna samo.
type Nocni struct {
	// Sada je trenutak slaganja: dan paketa u imenima dijelova i kraj
	// svježeg prozora (ponoć tog dana po našem vremenu).
	Sada     time.Time
	Verzija  string // verzija programa, za procitaj_me.txt
	RSkripte string // mapa s R skriptama (datoteke .R); prazno: paket ih nema
}

// SloziNocni u mapi MapaNocnog unutar mape slaže noćni paket za analizu:
// paket samo letava s ulogom, bez otisaka (Slozi), u samostalnim ZIP
// dijelovima do oko 90 MB, uz svježi ZIP zadnjih DanaSvjezih dana i kazalo
// SHA-256 (kazalo.sha256). Izdane prognoze idu po mjesecu izdanja. U prvom
// dijelu su procitaj_me.txt, dnevnik slaganja i R skripte. Sve nastaje u
// radnoj mapi, a stari paket se zamijeni tek kad je novi cijeli; čuva se
// samo zadnji. Mapa mora biti puna staza izvan mape podataka; nastaje kad
// je nema.
func SloziNocni(ctx context.Context, u Ulaz, mapa string, n Nocni) (Sazetak, error) {
	mapa = filepath.Clean(mapa)
	radna, err := pripremiNocnu(u.Stablo, mapa)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(radna) //nolint:errcheck // radna mapa ne treba ni kad slaganje pukne; zaostalu briše iduće slaganje
	s := &nocni{ctx: ctx, n: n, radna: radna, sirovo: filepath.Join(radna, "sirovo"),
		novi: filepath.Join(radna, MapaNocnog), zapis: &bytes.Buffer{}, kazalo: map[string]string{}}
	s.od, s.do = prozorSvjezih(n.Sada)
	s.dnevnik = uDnevnik(u.Dnevnik, s.zapis)
	u.Dnevnik, u.SamoSUlogom, u.BezOtisaka = s.dnevnik, true, true
	sazetak, err := slozi(ctx, u, s.sirovo)
	if err != nil {
		return nil, err
	}
	dijelova, err := s.posloziPaket()
	if err == nil {
		err = zamijeni(s.novi, filepath.Join(mapa, MapaNocnog), radna)
	}
	if err != nil {
		return nil, err
	}
	sazetak[KljucDijelova] = dijelova
	return sazetak, nil
}

// ProvjeriMapuNocnog odbija mapu noćnog paketa koja nije puna staza ili je
// u mapi podataka (stablo): paket ne smije završiti u stablu koje čita.
func ProvjeriMapuNocnog(stablo, mapa string) error {
	switch {
	case !filepath.IsAbs(mapa):
		return fmt.Errorf("mapa noćnog paketa %q nije puna staza", mapa)
	case uMapi(stablo, mapa):
		return fmt.Errorf("mapa noćnog paketa %s je u mapi podataka", mapa)
	}
	return nil
}

// pripremiNocnu odbija mapu koju ne prođe ProvjeriMapuNocnog, napravi je
// ako je nema, počisti radne mape slaganja koje je puklo i napravi novu
// radnu mapu.
func pripremiNocnu(stablo, mapa string) (string, error) {
	if err := ProvjeriMapuNocnog(stablo, mapa); err != nil {
		return "", err
	}
	if err := os.MkdirAll(mapa, 0o700); err != nil {
		return "", err
	}
	if err := pocistiZaostale(filepath.Join(mapa, radnaNocnog)); err != nil {
		return "", err
	}
	return os.MkdirTemp(mapa, "."+radnaNocnog+"-")
}

// prozorSvjezih je prozor svježeg ZIP-a: DanaSvjezih dana do ponoći dana
// slaganja po našem vremenu.
func prozorSvjezih(sada time.Time) (od, do time.Time) {
	l := sada.In(arhiva.Zagreb)
	do = time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, arhiva.Zagreb)
	return do.AddDate(0, 0, -DanaSvjezih), do
}

// uDnevnik je pisač koji redak dnevnika piše i u zapis za
// dnevnik_slaganja.txt.
func uDnevnik(w io.Writer, zapis *bytes.Buffer) io.Writer {
	if w == nil {
		return zapis
	}
	return io.MultiWriter(w, zapis)
}

// nocni je jedno noćno slaganje.
type nocni struct {
	ctx                 context.Context
	n                   Nocni
	radna, sirovo, novi string            // radna mapa, paket iz Slozi u njoj i novi noćni paket
	od, do              time.Time         // prozor svježeg ZIP-a
	dnevnik             io.Writer         // dnevnik slaganja: Ulaz.Dnevnik i zapis
	zapis               *bytes.Buffer     // sve što je slaganje zapisalo, za dnevnik_slaganja.txt
	kazalo              map[string]string // SHA-256 po imenu ZIP-a
}

// posloziPaket od paketa iz Slozi slaže noćni paket: svježi ZIP, izdane po
// mjesecima, dijelovi i kazalo.
func (s *nocni) posloziPaket() (int, error) {
	var dijelovi [][]stavka
	err := redom(
		func() error { return os.Mkdir(s.novi, 0o700) },
		s.svjezi,
		func() error { return podijeliIzdane(s.ctx, s.sirovo) },
		func() (err error) { dijelovi, err = s.rasporedi(); return err },
		func() error { return s.zapisiDijelove(dijelovi) },
		s.zapisiKazalo,
	)
	return len(dijelovi), err
}

// redom izvodi korake jedan za drugim i staje na prvoj grešci.
func redom(koraci ...func() error) error {
	for _, k := range koraci {
		if err := k(); err != nil {
			return err
		}
	}
	return nil
}

// svjezi piše svježi ZIP: satni i dnevni niz zadnjih DanaSvjezih dana do
// ponoći, istih letava i stupaca kao paket, uz popis kvarova i prozor.
func (s *nocni) svjezi() error {
	mapa := filepath.Join(s.radna, "svjeze")
	od, do := utc(s.od.Unix()), utc(s.do.Unix())
	datumOd, datumDo := s.od.Format(time.DateOnly), s.do.Format(time.DateOnly)
	err := redom(
		func() error { return os.Mkdir(mapa, 0o700) },
		func() error {
			return izdvoji(s.ctx, filepath.Join(s.sirovo, "satni.csv.gz"), mapa, "satni_svjeze.csv.gz", "vrijeme_utc", od, do)
		},
		func() error {
			return izdvoji(s.ctx, filepath.Join(s.sirovo, "dnevni.csv.gz"), mapa, "dnevni_svjeze.csv.gz", "datum", datumOd, datumDo)
		},
		func() error { return zapisiProzor(mapa, od, do, datumOd, datumDo) },
	)
	if err != nil {
		return err
	}
	return s.zip(imeSvjezeg(s.n.Sada), []stavka{
		{ime: "satni_svjeze.csv.gz", put: filepath.Join(mapa, "satni_svjeze.csv.gz")},
		{ime: "dnevni_svjeze.csv.gz", put: filepath.Join(mapa, "dnevni_svjeze.csv.gz")},
		{ime: "kvarovi.csv", put: filepath.Join(s.sirovo, "kvarovi.csv")},
		{ime: "prozor.csv", put: filepath.Join(mapa, "prozor.csv")},
	})
}

// zapisiProzor piše prozor.csv svježeg ZIP-a.
func zapisiProzor(mapa string, prozor ...string) error {
	p, err := noviPisac(mapa, "prozor.csv", "od_utc", "do_utc", "datum_od", "datum_do")
	if err != nil {
		return err
	}
	p.red(prozor...)
	_, err = p.zatvori()
	return err
}

// izdvoji u mapu prepiše retke sažete datoteke iz kojima je vrijednost
// stupca u [od, do). Vremena i datumi su istog oblika, pa se uspoređuju kao
// tekst.
func izdvoji(ctx context.Context, iz, mapa, ime, stupac, od, do string) error {
	r, zatvori, err := citajGz(ctx, iz)
	if err != nil {
		return err
	}
	defer zatvori()
	glava, i, err := glavaSa(r, iz, stupac)
	if err != nil {
		return err
	}
	p, err := noviPisac(mapa, ime, glava...)
	if err != nil {
		return err
	}
	err = prepisi(r, func(red []string) (*pisac, error) {
		return map[bool]*pisac{true: p}[red[i] >= od && red[i] < do], nil
	})
	_, errZ := p.zatvori()
	return errors.Join(err, errZ)
}

// citacSPrekidom je čitač koji staje kad se ctx prekine.
type citacSPrekidom struct {
	ctx context.Context
	r   io.Reader
}

func (c citacSPrekidom) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(b)
}

// citajGz otvara sažetu CSV datoteku za čitanje; čitanje staje kad se ctx
// prekine. Vraća i funkciju koja datoteku zatvara.
func citajGz(ctx context.Context, put string) (*csv.Reader, func(), error) {
	f, err := os.Open(put)
	if err != nil {
		return nil, nil, err
	}
	zatvori := func() { _ = f.Close() } //nolint:errcheck // datoteka je samo čitana
	gz, err := gzip.NewReader(f)
	if err != nil {
		zatvori()
		return nil, nil, fmt.Errorf("%s: %w", filepath.Base(put), err)
	}
	r := csv.NewReader(citacSPrekidom{ctx: ctx, r: gz})
	r.ReuseRecord = true
	return r, zatvori, nil
}

// glavaSa pročita zaglavlje i vrati ga uz redni broj stupca.
func glavaSa(r *csv.Reader, put, stupac string) ([]string, int, error) {
	glava, err := r.Read()
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", filepath.Base(put), err)
	}
	i := slices.Index(glava, stupac)
	if i < 0 {
		return nil, 0, fmt.Errorf("%s nema stupca %s", filepath.Base(put), stupac)
	}
	return slices.Clone(glava), i, nil
}

// prepisi prepiše svaki redak u pisač koji za njega odabere kamo; nil
// pisač preskače redak.
func prepisi(r *csv.Reader, kamo func(red []string) (*pisac, error)) error {
	for {
		red, err := r.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		var p *pisac
		if err == nil {
			p, err = kamo(red)
		}
		if err != nil {
			return err
		}
		if p != nil {
			p.red(red...)
		}
	}
}

// podijeliIzdane dijeli izdane.csv.gz po mjesecu izdanja (UTC) u
// izdane_GGGG-MM.csv.gz s istim stupcima. Paket bez prognoza izdanih nema.
func podijeliIzdane(ctx context.Context, sirovo string) error {
	put := filepath.Join(sirovo, "izdane.csv.gz")
	r, zatvori, err := citajGz(ctx, put)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	pisci := map[string]*pisac{}
	glava, i, err := glavaSa(r, put, "izdano_utc")
	if err == nil {
		err = prepisi(r, func(red []string) (*pisac, error) { return pisacMjeseca(pisci, sirovo, glava, red[i]) })
	}
	err = errors.Join(err, zatvoriSve(pisci))
	zatvori()
	if err != nil {
		return err
	}
	return os.Remove(put)
}

// pisacMjeseca je pisač izdanih iz mjeseca izdanja; prvi redak mjeseca ga
// otvara.
func pisacMjeseca(pisci map[string]*pisac, mapa string, glava []string, izdano string) (*pisac, error) {
	t, err := time.Parse(time.RFC3339, izdano)
	if err != nil {
		return nil, fmt.Errorf("izdane.csv.gz: vrijeme izdanja %q: %w", izdano, err)
	}
	mjesec := t.UTC().Format("2006-01")
	if p := pisci[mjesec]; p != nil {
		return p, nil
	}
	p, err := noviPisac(mapa, "izdane_"+mjesec+".csv.gz", glava...)
	if err != nil {
		return nil, err
	}
	pisci[mjesec] = p
	return p, nil
}

// zatvoriSve zatvara pisače i vraća sve greške.
func zatvoriSve(pisci map[string]*pisac) error {
	var greske []error
	for _, p := range pisci {
		_, err := p.zatvori()
		greske = append(greske, err)
	}
	return errors.Join(greske...)
}

// stavka je datoteka koja ide u ZIP.
type stavka struct {
	ime      string // ime u ZIP-u
	put      string // datoteka na disku
	velicina int64  // bajtova u ZIP-u
}

// rasporedi raspoređuje datoteke u dijelove i javlja u dnevnik datoteke veće
// od granice dijela.
func (s *nocni) rasporedi() ([][]stavka, error) {
	ostale, err := stavkeMape(s.sirovo, "", func(fs.DirEntry) bool { return true })
	if err != nil {
		return nil, err
	}
	for _, st := range ostale {
		if st.velicina > granicaDijela {
			_, _ = fmt.Fprintf(s.dnevnik, "%s (%d MB) veća je od dijela, pa ide sama u svoj dio\n", st.ime, st.velicina/1_000_000) // dnevnik je samo obavijest
		}
	}
	prve := []stavka{
		{ime: "procitaj_me.txt", put: filepath.Join(s.radna, "procitaj_me.txt"), velicina: rezervaProcitaj},
		{ime: "dnevnik_slaganja.txt", put: filepath.Join(s.radna, "dnevnik_slaganja.txt"), velicina: int64(s.zapis.Len())},
	}
	return rasporedi(append(prve, rSkripte(s.n.RSkripte, s.dnevnik)...), ostale, granicaDijela), nil
}

// rasporedi stavke u dijelove: prve idu u prvi dio, a ostale, od najveće
// prema manjoj, u prvi dio u koji stanu do granice. Stavka veća od granice
// ide sama u svoj dio.
func rasporedi(prve, ostale []stavka, granica int64) [][]stavka {
	ostale = slices.Clone(ostale)
	slices.SortStableFunc(ostale, func(a, b stavka) int {
		return cmp.Or(cmp.Compare(b.velicina, a.velicina), strings.Compare(a.ime, b.ime))
	})
	dijelovi := [][]stavka{slices.Clone(prve)}
	zbroj := []int64{0}
	for _, st := range prve {
		zbroj[0] += st.velicina
	}
	for _, st := range ostale {
		i := slices.IndexFunc(zbroj, func(z int64) bool { return z+st.velicina <= granica })
		if i < 0 {
			dijelovi, zbroj, i = append(dijelovi, nil), append(zbroj, 0), len(zbroj)
		}
		dijelovi[i] = append(dijelovi[i], st)
		zbroj[i] += st.velicina
	}
	return dijelovi
}

// rSkripte su R skripte iz mape, pod R/ u ZIP-u. Kad se mapa ne da
// pročitati, paket ide bez njih, a dnevnik to kaže.
func rSkripte(mapa string, dnevnik io.Writer) []stavka {
	if mapa == "" {
		return nil
	}
	skripte, err := stavkeMape(mapa, "R/", func(u fs.DirEntry) bool { return strings.HasSuffix(u.Name(), ".R") })
	if err != nil {
		_, _ = fmt.Fprintf(dnevnik, "R skripte se ne daju pročitati, pa ih paket nema: %v\n", err) // dnevnik je samo obavijest
		return nil
	}
	return skripte
}

// stavkeMape su datoteke mape koje uzmi prihvati, poredane po imenu, s
// prefiksom imena u ZIP-u i veličinom u ZIP-u.
func stavkeMape(mapa, prefiks string, uzmi func(fs.DirEntry) bool) ([]stavka, error) {
	ulazi, err := os.ReadDir(mapa)
	if err != nil {
		return nil, err
	}
	var stavke []stavka
	for _, u := range ulazi {
		if !u.Type().IsRegular() || !uzmi(u) {
			continue
		}
		put := filepath.Join(mapa, u.Name())
		v, err := velicinaUZipu(u.Name(), put)
		if err != nil {
			return nil, err
		}
		stavke = append(stavke, stavka{ime: prefiks + u.Name(), put: put, velicina: v})
	}
	return stavke, nil
}

// sazeto javlja ide li datoteka u ZIP nesažeta, jer je već sažeta gzipom.
func sazeto(ime string) bool { return strings.HasSuffix(ime, ".gz") }

// brojac broji upisane bajtove.
type brojac int64

func (b *brojac) Write(p []byte) (int, error) {
	*b += brojac(len(p))
	return len(p), nil
}

// velicinaUZipu je broj bajtova datoteke u ZIP-u: sažeta gzipom ide kakva
// jest, a ostale se sažimaju kao u ZIP-u.
func velicinaUZipu(ime, put string) (int64, error) {
	f, err := os.Open(put)
	if err != nil {
		return 0, err
	}
	defer f.Close() //nolint:errcheck // datoteka je samo čitana
	if sazeto(ime) {
		return f.Seek(0, io.SeekEnd)
	}
	var n brojac
	w, _ := flate.NewWriter(&n, razinaZipa) // greška je samo za krivu razinu
	_, err = io.Copy(w, f)
	return int64(n), errors.Join(err, w.Close())
}

// zapisiDijelove piše dnevnik slaganja, procitaj_me.txt i ZIP dijelove.
func (s *nocni) zapisiDijelove(dijelovi [][]stavka) error {
	koraci := []func() error{
		func() error { return zapisiDatoteku(filepath.Join(s.radna, "dnevnik_slaganja.txt"), s.zapis.Bytes()) },
		func() error { return zapisiDatoteku(filepath.Join(s.radna, "procitaj_me.txt"), s.procitajMe(dijelovi)) },
	}
	for i, d := range dijelovi {
		koraci = append(koraci, func() error { return s.zip(imeDijela(s.n.Sada, i), d) })
	}
	return redom(koraci...)
}

// imeDijela je ime i-tog ZIP dijela (od nule) paketa složenog u trenutku sada.
func imeDijela(sada time.Time, i int) string {
	return fmt.Sprintf("analiza_%s_%02d.zip", sada.In(arhiva.Zagreb).Format(time.DateOnly), i+1)
}

// imeSvjezeg je ime svježeg ZIP-a paketa složenog u trenutku sada.
func imeSvjezeg(sada time.Time) string {
	return "svjeze_" + sada.In(arhiva.Zagreb).Format(time.DateOnly) + ".zip"
}

// zip piše ZIP u novi paket i pamti mu SHA-256 za kazalo.
func (s *nocni) zip(ime string, stavke []stavka) error {
	h, err := zapisiZip(s.ctx, filepath.Join(s.novi, ime), stavke, s.n.Sada)
	s.kazalo[ime] = h
	return err
}

// zapisiZip piše ZIP sa stavkama i vraća njegov SHA-256. Datoteke sažete
// gzipom idu nesažete, a ostale sažete.
func zapisiZip(ctx context.Context, put string, stavke []stavka, vrijeme time.Time) (string, error) {
	f, err := os.OpenFile(put, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	z := zip.NewWriter(io.MultiWriter(f, h))
	err = dodajUZip(ctx, z, stavke, vrijeme)
	err = errors.Join(err, z.Close(), f.Sync(), f.Close())
	return hex.EncodeToString(h.Sum(nil)), err
}

func dodajUZip(ctx context.Context, z *zip.Writer, stavke []stavka, vrijeme time.Time) error {
	for _, st := range stavke {
		if err := dodajStavku(ctx, z, st, vrijeme); err != nil {
			return err
		}
	}
	return nil
}

// dodajStavku dodaje datoteku u ZIP; prekid ctx-a prekida i prepisivanje.
func dodajStavku(ctx context.Context, z *zip.Writer, st stavka, vrijeme time.Time) error {
	src, err := os.Open(st.put)
	if err != nil {
		return err
	}
	defer src.Close() //nolint:errcheck // datoteka je samo čitana
	fh := &zip.FileHeader{Name: st.ime, Method: map[bool]uint16{false: zip.Deflate, true: zip.Store}[sazeto(st.ime)], Modified: vrijeme}
	fh.SetMode(0o600)
	w, err := z.CreateHeader(fh)
	if err == nil {
		_, err = io.Copy(w, citacSPrekidom{ctx: ctx, r: src})
	}
	return err
}

// zapisiDatoteku piše novu datoteku (0600) i spušta je na disk.
func zapisiDatoteku(put string, b []byte) error {
	f, err := os.OpenFile(put, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Sync(), f.Close())
}

// zapisiKazalo piše kazalo.sha256 u obliku koji čita sha256sum -c.
func (s *nocni) zapisiKazalo() error {
	var b strings.Builder
	for _, ime := range slices.Sorted(maps.Keys(s.kazalo)) {
		fmt.Fprintf(&b, "%s  %s\n", s.kazalo[ime], ime)
	}
	return zapisiDatoteku(filepath.Join(s.novi, "kazalo.sha256"), []byte(b.String()))
}

// zamijeni stavlja novi paket na mjesto starog. Stari se prvo makne u
// radnu mapu, a kad novi ne sjedne na mjesto, vrati se.
func zamijeni(novi, cilj, radna string) error {
	staro := filepath.Join(radna, "staro")
	if err := os.Rename(cilj, staro); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(novi, cilj); err != nil {
		_ = os.Rename(staro, cilj) // vraća stari paket; kad ga nije bilo, nema se što vratiti
		return err
	}
	return errors.Join(sinkroniziraj(cilj), sinkroniziraj(filepath.Dir(cilj)))
}

// procitajMe je procitaj_me.txt noćnog paketa: što je u kojem dijelu, kako
// ga raspakirati i provjeriti, svježi ZIP, oblik, približnosti i uvjeti.
func (s *nocni) procitajMe(dijelovi [][]stavka) []byte {
	var b strings.Builder
	sada := s.n.Sada.In(arhiva.Zagreb)
	fmt.Fprintf(&b, tekstPocetka, sada.Format("2. 1. 2006."), sada.Format("15:04"), s.n.Verzija)
	for i, d := range dijelovi {
		fmt.Fprintf(&b, "\n%s\n", imeDijela(s.n.Sada, i))
		for _, st := range d {
			fmt.Fprintf(&b, "  %s\n", st.ime)
		}
	}
	fmt.Fprintf(&b, tekstSvjezih, imeSvjezeg(s.n.Sada), DanaSvjezih, utc(s.od.Unix()), utc(s.do.Unix()),
		s.od.Format("2. 1."), s.do.AddDate(0, 0, -1).Format("2. 1. 2006."))
	b.WriteString(tekstOblika)
	b.WriteString(tekstR[slices.ContainsFunc(dijelovi[0], func(st stavka) bool { return strings.HasPrefix(st.ime, "R/") })])
	b.WriteString(tekstPriblizno)
	b.WriteString(tekstUvjeta)
	return []byte(b.String())
}

const tekstPocetka = `PAKET PODATAKA ZA ANALIZU MODELA PROGNOZE
=========================================

Složen %s u %s (naše vrijeme), program goCOP %s.
Računalo ga slaže svaku noć, a novi paket zamijeni stari.

DIJELOVI
--------
Paket je u ZIP dijelovima do oko 90 MB. Svaki dio je samostalan ZIP:
raspakiraj sve dijelove u istu mapu. Prije toga provjeri dijelove i
svježi ZIP kazalom kazalo.sha256, u mapi u kojoj su:
  macOS:   shasum -a 256 -c kazalo.sha256
  Linux:   sha256sum -c kazalo.sha256
  Windows: Get-FileHash -Algorithm SHA256 <ime ZIP-a>, pa usporedi s kazalom
`

const tekstSvjezih = `
SVJEŽI PODACI
-------------
%s je mali ZIP sa zadnjih %d dana: od %s do %s
(UTC, kraj nije uključen), to jest od %s do %s po našem vremenu.
U njemu su:
  satni_svjeze.csv.gz   isti stupci kao satni.csv.gz
  dnevni_svjeze.csv.gz  isti stupci kao dnevni.csv.gz, dani od datum_od
                        do datum_do (kraj nije uključen)
  kvarovi.csv           popis kvarova kakav je bio pri slaganju
  prozor.csv            od_utc, do_utc, datum_od, datum_do
Letve su iste kao u paketu. Svježim ZIP-om zamijeni taj prozor u
podacima koje već imaš. Redak popisa kvarova stariji od prozora svježi
ZIP ne ispravlja; za to uzmi cijeli paket.
`

const tekstOblika = `
OBLIK
-----
CSV, UTF-8 bez BOM-a, razdjelnik zarez, decimalna točka, prazno polje je
NA, a prvi redak su imena stupaca. Vremena su u UTC-u, u obliku
2026-12-18T13:00:00Z; datum je u obliku GGGG-MM-DD. Datoteke .csv.gz
sažete su gzipom: data.table::fread ih čita izravno uz paket R.utils, a
bez njega fread(cmd = "gzip -dc satni.csv.gz").

Stupci i značenje datoteka isti su kao u izvozu za rad o modelu (njegov
procitaj_me.txt opisuje svaku datoteku), osim ovoga:
- Izdane satne prognoze su po mjesecu izdanja (UTC), u datotekama
  izdane_GGGG-MM.csv.gz sa stupcima izdane.csv.gz. Spoji ih redom.
- kvarovi.csv ima stupac popis: rucni je ručni popis kvarova, a program
  popis koji vodi program.
- otisci.csv nije u noćnom paketu: otisak paketa letve računa se iz cijele
  povijesti letve, pa ga program noću ne računa.
- dnevnik_slaganja.txt su retci koje je slaganje zapisalo: koje zapise
  modela model ne uzima i zašto, i što paket nije mogao provjeriti kao
  model.

ŠTO JE U PAKETU
---------------
Samo letve kojima model daje ulogu (letve.csv, stupac uloge). Ostale
letve registra nisu u paketu.
Sati i dani koje pokriva redak popisa kvarova (kvarovi.csv) nisu u
satnom ni u dnevnom nizu. Izmjereni dan 0 dnevnih izdanja i pala kiša
izdanja prazni su kad njihov prozor dira redak popisa kvarova.
`

// tekstR je rečenica o R skriptama, po tome ima li ih u paketu.
var tekstR = map[bool]string{
	true:  "R skripte su u mapi R/ prvog dijela, kakve su bile u mapi podataka\nračunala koje slaže paket.\n",
	false: "R skripti nema: u mapi podataka računala koje slaže paket nema\ndatoteka .R.\n",
}

const tekstPriblizno = `
GDJE JE PAKET PRIBLIŽAN MODELU
------------------------------
- Sektor letve dolazi iz registra. Kad ga program nije mogao pitati,
  dnevnik slaganja to kaže, a uloge iz zapisa modela tada ne gledaju
  sektor.
- Letve zadnjeg izdanja su približne: letve koje glavni račun nije
  izračunao baza prognoza ne pamti.
- Zapise modela koje model ne uzima dnevnik slaganja navodi sa šifrom
  letve i razlogom.
- Pomak prenesenih letava djeluje i na dane 1–6 i na satne vrijednosti
  izdanja, a paket briše samo izmjereni dan 0.
- Paket provjerava arhivu, a model je čitao očitanja iz baze programa.
  Paket ne oponaša izbacivanje skokova ni zaglavljenih očitanja; gdje se
  ne zna je li model sat popunio, paket briše više.
- Model može izbaciti sat s početka prozora i premostiti ga satom prije
  prozora; paket taj sat smatra vlastitim. To je rijetko.
`

const tekstUvjeta = `
UVJETI
------
Podaci su dani samo osobi koja za Hrvatske vode radi analizu vodnih
valova na Dravi i Dunavu, i to samo za tu analizu, u svrsi u kojoj su
nizovi od izvora traženi. Ne smiju se davati dalje ni objavljivati. Za
svaku drugu upotrebu, na primjer za objavu rada, prije treba dobiti
pisanu dozvolu svih čiji su podaci.
Uvjeti po izvoru su u stupcu licenca datoteke izvori.csv. Preračuni nose
uvjete niza iz kojeg su izvedeni, a vrijednosti „izmjereno” u izdanim
prognozama uvjete izvora te letve.
`
