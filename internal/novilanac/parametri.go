// Package novilanac pušta novi lanac prognoze (paket odziv) uz postojeći:
// učita naučene parametre, skupi mjerenja i kišu, popuni letve koje šute i
// izračuna prognozu. Ništa ne objavljuje.
package novilanac

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gocop/internal/odziv"
	"gocop/internal/zamjena"
)

// ImeMape je mapa naučenih parametara, uz bazu programa. U njoj su dvije
// datoteke: lanac-<otisak>.json.gz i zamjena-<otisak>.json.gz.
const ImeMape = "prognoza-parametri"

// najkraciOtisak je koliko znakova otiska SHA-256 ime datoteke mora imati.
const najkraciOtisak = 12

// najvecaRaspakirana je koliko bajtova datoteka parametara smije imati raspakirana,
// oko pet puta više nego što ima sadašnja.
const najvecaRaspakirana = 128 << 20

// Parametri su učitane datoteke i popis svega što račun po njima čita.
type Parametri struct {
	Lanac   *odziv.Model
	Zamjena *zamjena.Adapter

	OtisakLanca, OtisakZamjene string

	nizovi  []niz
	letve   map[string]bool // letva → treba li joj protok
	slivovi []string
}

// niz je vodostaj ili protok jedne letve pod imenom kojim ga parametri zovu.
type niz struct {
	ime, letva string
	protok     bool
}

const predmetakKise = "kisa_"

// Datoteke čitaju parametre iz mape i pamte ih dok se datoteke ne promijene.
type Datoteke struct {
	Mapa string

	lanac     datoteka[*odziv.Model]
	zamjena   datoteka[*zamjena.Adapter]
	parametri *Parametri
}

type datoteka[T any] struct {
	put, stanje, otisak string
	sadrzaj             T
}

// ima javlja stoji li u mapi ijedna datoteka parametara. I mapa koja se ne da
// pročitati znači da treba računati, da se greška javi, a ne prešuti.
func (d *Datoteke) ima() bool {
	for _, vrsta := range []string{"lanac", "zamjena"} {
		if putovi, err := popis(d.Mapa, vrsta); err != nil || len(putovi) > 0 {
			return true
		}
	}
	return false
}

// popis su datoteke te vrste u mapi. Mape ne mora biti.
func popis(mapa, vrsta string) ([]string, error) {
	zapisi, err := os.ReadDir(mapa)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var o []string
	for _, z := range zapisi {
		if strings.HasPrefix(z.Name(), vrsta+"-") && strings.HasSuffix(z.Name(), ".json.gz") {
			o = append(o, filepath.Join(mapa, z.Name()))
		}
	}
	return o, err
}

// Ucitaj vraća parametre, a nil kad u mapi nema nijedne datoteke: tada se novi
// lanac ne računa.
func (d *Datoteke) Ucitaj() (*Parametri, error) {
	noviLanac, err := osvjezi(&d.lanac, d.Mapa, "lanac", odziv.Ucitaj)
	if err != nil {
		return nil, err
	}
	noveZamjene, err := osvjezi(&d.zamjena, d.Mapa, "zamjena", zamjena.Ucitaj)
	if err != nil {
		return nil, err
	}
	if noviLanac || noveZamjene {
		d.parametri = nil
	}
	if d.lanac.put == "" && d.zamjena.put == "" {
		return nil, nil
	}
	if d.lanac.put == "" || d.zamjena.put == "" {
		return nil, fmt.Errorf("u mapi %s treba i datoteka lanca i datoteka zamjena", d.Mapa)
	}
	if d.parametri == nil {
		d.parametri, err = d.spoji()
	}
	return d.parametri, err
}

func (d *Datoteke) spoji() (*Parametri, error) {
	p := &Parametri{Lanac: d.lanac.sadrzaj, Zamjena: d.zamjena.sadrzaj, OtisakLanca: d.lanac.otisak, OtisakZamjene: d.zamjena.otisak}
	if err := p.razvrstaj(p.Lanac.Nizovi(), p.Zamjena.Nizovi()); err != nil {
		return nil, err
	}
	log.Printf("novi lanac (proba): učitani su parametri %s i %s", filepath.Base(d.lanac.put), filepath.Base(d.zamjena.put))
	return p, nil
}

// osvjezi pročita datoteku te vrste ako je nova ili promijenjena.
func osvjezi[T any](d *datoteka[T], mapa, vrsta string, procitaj func(io.Reader) (T, error)) (novo bool, err error) {
	putovi, err := popis(mapa, vrsta)
	if err != nil {
		return false, fmt.Errorf("mapa parametara: %w", err)
	}
	switch len(putovi) {
	case 0:
		*d = datoteka[T]{}
		return false, nil
	case 1:
	default:
		return false, fmt.Errorf("u mapi %s ima više datoteka %s, a treba ostati samo jedna", mapa, vrsta)
	}
	f, err := os.Stat(putovi[0])
	if err != nil {
		return false, err
	}
	n := datoteka[T]{put: putovi[0], stanje: fmt.Sprint(f.Size(), f.ModTime().UnixNano())}
	if n.put == d.put && n.stanje == d.stanje {
		return false, nil
	}
	if n.sadrzaj, n.otisak, err = raspakiraj(n.put, vrsta, procitaj); err != nil {
		return false, fmt.Errorf("%s: %w", filepath.Base(n.put), err)
	}
	*d = n
	return true, nil
}

// raspakiraj pročita datoteku i provjeri da joj otisak odgovara imenu, da se
// prekinut ili zamijenjen prijenos odmah vidi.
func raspakiraj[T any](put, vrsta string, procitaj func(io.Reader) (T, error)) (sadrzaj T, otisak string, err error) {
	b, err := os.ReadFile(put)
	if err != nil {
		return sadrzaj, "", err
	}
	zbroj := sha256.Sum256(b)
	otisak = hex.EncodeToString(zbroj[:])
	uImenu := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(put), vrsta+"-"), ".json.gz")
	if len(uImenu) < najkraciOtisak || !strings.HasPrefix(otisak, uImenu) {
		return sadrzaj, "", errors.New("sadržaj ne odgovara otisku u imenu datoteke")
	}
	sadrzaj, err = procitajSazeto(b, najvecaRaspakirana, procitaj)
	return sadrzaj, otisak, err
}

// procitajSazeto čita sažeti zapis, a stane čim raspakiran prijeđe toliko bajtova:
// malena neispravna datoteka inače može zauzeti svu memoriju.
func procitajSazeto[T any](b []byte, najvise int64, procitaj func(io.Reader) (T, error)) (sadrzaj T, err error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return sadrzaj, err
	}
	ogranicen := &io.LimitedReader{R: z, N: najvise + 1}
	sadrzaj, err = procitaj(ogranicen)
	if ogranicen.N == 0 {
		return sadrzaj, fmt.Errorf("raspakirana je veća od dopuštenih %d bajtova", najvise)
	}
	return sadrzaj, err
}

// razvrstaj iz imena nizova složi popis letava i slivova. Ime je šifra letve, a
// iza dvotočke može stajati mjera. Kad je nema, mjeru kaže model.
func (p *Parametri) razvrstaj(lanac []odziv.NizUlaza, zamjena []string) error {
	p.letve = map[string]bool{}
	mjere := map[string]string{}
	for _, n := range lanac {
		mjere[n.Ime] = n.Mjera
	}
	imena := zamjena
	for _, n := range lanac {
		if n.Mjera == odziv.MjeraKisa {
			sliv, ima := strings.CutPrefix(n.Ime, predmetakKise)
			if !ima {
				return fmt.Errorf("niz kiše %s ne kaže za koji je sliv", n.Ime)
			}
			p.slivovi = append(p.slivovi, sliv)
			continue
		}
		imena = append(imena[:len(imena):len(imena)], n.Ime)
	}
	slices.Sort(imena)
	for _, ime := range slices.Compact(imena) {
		letva, mjera, _ := strings.Cut(ime, ":")
		if mjera == "" {
			mjera = mjere[ime]
		}
		n := niz{ime: ime, letva: letva}
		switch mjera {
		case odziv.MjeraVodostaj:
		case odziv.MjeraProtok, "m3s":
			n.protok = true
		default:
			return fmt.Errorf("za niz %s se ne zna je li vodostaj ili protok", ime)
		}
		p.nizovi = append(p.nizovi, n)
		p.letve[letva] = p.letve[letva] || n.protok
	}
	return nil
}
