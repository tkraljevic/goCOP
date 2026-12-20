package analiza

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrNemaStabla javlja da paket nema mapu podataka. Bez nje nema popisa
// kvarova, pa bi u paket ušli i sati u kvaru.
var ErrNemaStabla = errors.New("paket za analizu traži mapu podataka, jer su u njoj popisi kvarova")

// pripremiMape provjeri arhivu, mapu podataka i mapu paketa, počisti
// ostatke slaganja koje je puklo i napravi privremenu mapu pokraj mape
// paketa. Vraća ulaz s punom stazom mape podataka i čistu stazu paketa.
func pripremiMape(u Ulaz, mapa string) (Ulaz, string, string, error) {
	if u.Arhiva == nil {
		return u, "", "", ErrNemaArhive
	}
	stablo, err := punoStablo(u.Stablo)
	if err != nil {
		return u, "", "", err
	}
	u.Stablo, mapa = stablo, filepath.Clean(mapa)
	if err := provjeriMapu(mapa, stablo); err != nil {
		return u, "", "", err
	}
	if err := pocistiZaostale(mapa); err != nil {
		return u, "", "", err
	}
	privremena, err := os.MkdirTemp(filepath.Dir(mapa), "."+filepath.Base(mapa)+"-")
	return u, mapa, privremena, err
}

// punoStablo je puna staza mape podataka koja postoji.
func punoStablo(stablo string) (string, error) {
	if stablo == "" {
		return "", ErrNemaStabla
	}
	puno, err := filepath.Abs(stablo)
	var fi os.FileInfo
	if err == nil {
		fi, err = os.Stat(puno)
	}
	switch {
	case err != nil:
		return "", fmt.Errorf("mapa podataka: %w", err)
	case !fi.IsDir():
		return "", fmt.Errorf("mapa podataka %s nije mapa", puno)
	}
	return puno, nil
}

// provjeriMapu odbija mapu u koju se paket ne smije pisati: relativnu
// stazu, mapu podataka ili mapu u njoj (popis kvarova bi se prepisao prije
// čitanja) i mapu u kojoj već nešto ima. Mape smije i ne biti; nastaje na
// kraju slaganja.
func provjeriMapu(mapa, stablo string) error {
	if !filepath.IsAbs(mapa) {
		return fmt.Errorf("mapa paketa %q nije puna staza", mapa)
	}
	if uMapi(stablo, mapa) {
		return fmt.Errorf("mapa paketa %s je u mapi podataka", mapa)
	}
	return praznaIliNema(mapa)
}

// uMapi javlja je li staza sama mapa ili u njoj: staza bez poveznica ili
// neki njezin predak ista je mapa na disku. Usporedba po mapi na disku ne
// ovisi o velikim i malim slovima ni drugom putu do istog diska.
func uMapi(mapa, staza string) bool {
	fm, err := os.Stat(mapa)
	if err != nil {
		return false
	}
	for p := bezPoveznica(staza); ; p = filepath.Dir(p) {
		if fi, err := os.Stat(p); err == nil && os.SameFile(fi, fm) {
			return true
		}
		if p == filepath.Dir(p) {
			return false
		}
	}
}

// bezPoveznica je staza bez poveznica: najdublji predak koji postoji
// razriješi se, a ostatak staze doda. Kad ne postoji ni jedan predak osim
// korijena, staza ostaje kakva jest.
func bezPoveznica(staza string) string {
	p, ostatak := staza, ""
	for p != filepath.Dir(p) {
		if s, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(s, ostatak)
		}
		p, ostatak = filepath.Dir(p), filepath.Join(filepath.Base(p), ostatak)
	}
	return staza
}

// praznaIliNema: mape nema ili je prazna.
func praznaIliNema(mapa string) error {
	ulazi, err := os.ReadDir(mapa)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case len(ulazi) > 0:
		return fmt.Errorf("mapa paketa %s nije prazna", mapa)
	}
	return nil
}

// pocistiZaostale briše privremene mape koje je ostavilo slaganje koje je
// puklo prije kraja. Ime im daje os.MkdirTemp (točka, ime paketa, crtica i
// broj), pa mapa s drugim imenom ostaje. Slaganje ide jedno po jedno, pa
// nijedna takva mapa nije u radu.
func pocistiZaostale(mapa string) error {
	iznad := filepath.Dir(mapa)
	ulazi, err := os.ReadDir(iznad)
	if err != nil {
		return err
	}
	var greske []error
	for _, u := range ulazi {
		if u.IsDir() && zaostala(u.Name(), filepath.Base(mapa)) {
			greske = append(greske, os.RemoveAll(filepath.Join(iznad, u.Name())))
		}
	}
	return errors.Join(greske...)
}

// zaostala javlja je li ime privremena mapa paketa.
func zaostala(ime, paket string) bool {
	broj, ima := strings.CutPrefix(ime, "."+paket+"-")
	return ima && broj != "" && strings.Trim(broj, "0123456789") == ""
}

// predaj stavlja složenu privremenu mapu na mjesto mape paketa i zapisuje
// obje mape na disk. Kad zadnji zapis ne uspije, paket je na mjestu, ali
// nije sigurno da je preimenovanje zapisano.
func predaj(privremena, mapa string) error {
	if err := sinkroniziraj(privremena); err != nil {
		return err
	}
	if err := preimenuj(privremena, mapa); err != nil {
		return err
	}
	return sinkroniziraj(filepath.Dir(mapa))
}

// preimenuj stavlja privremenu mapu na mjesto mape paketa. Prazna mapa
// koja tamo stoji (provjerena prije slaganja) se miče.
func preimenuj(privremena, mapa string) error {
	if err := os.Remove(mapa); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(privremena, mapa)
}

// sinkroniziraj zapisuje popis datoteka mape na disk.
func sinkroniziraj(mapa string) error {
	f, err := os.Open(mapa)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
