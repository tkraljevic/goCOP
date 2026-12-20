package analiza

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// provjeriMapu odbija mapu u koju se paket ne smije pisati: praznu ili
// relativnu stazu, mapu podataka ili mapu u njoj (popis kvarova bi se
// prepisao prije čitanja) i mapu u kojoj već nešto ima. Mape smije i ne
// biti; nastaje na kraju slaganja.
func provjeriMapu(mapa, stablo string) error {
	if mapa == "" || !filepath.IsAbs(mapa) {
		return fmt.Errorf("mapa paketa %q nije puna staza", mapa)
	}
	if stablo != "" && uMapi(stvarnaStaza(stablo), stvarnaStaza(mapa)) {
		return fmt.Errorf("mapa paketa %s je u mapi podataka", mapa)
	}
	return praznaIliNema(mapa)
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

// uMapi javlja je li staza sama mapa ili u njoj.
func uMapi(mapa, staza string) bool {
	rel, err := filepath.Rel(mapa, staza)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// stvarnaStaza je staza bez simboličkih poveznica. Za mapu koje još nema
// razrješava se mapa iznad nje.
func stvarnaStaza(put string) string {
	put = filepath.Clean(put)
	if s, err := filepath.EvalSymlinks(put); err == nil {
		return s
	}
	if s, err := filepath.EvalSymlinks(filepath.Dir(put)); err == nil {
		return filepath.Join(s, filepath.Base(put))
	}
	return put
}

// preimenuj stavlja složenu privremenu mapu na mjesto mape paketa. Prazna
// mapa koja tamo stoji (provjerena prije slaganja) se miče.
func preimenuj(privremena, mapa string) error {
	if err := os.Remove(mapa); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(privremena, mapa)
}
