package arhiva

// Popis nizova koje je program sam ispraznio (nalaz pregleda #1113, Odluke
// (19. 12. 2026.)). Kad iz niza ode zadnji redak (MakniRetke), datoteka
// nestane iz stabla. Niz bez datoteke gradnja inače ne miče (Sirotan), jer
// to radi čovjek, pa je obrisana vrijednost ostajala u arhivi, u spoju i u
// paketu. Za niz s ovog popisa gradnja zna da ga je ispraznio program, pa ga
// makne iz arhive i stavi na popis maknutih, da micanje stigne i u pakete.
// Popis stoji u korijenu stabla, kao popis kvarova programa, i ne putuje.

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gocop/internal/trajno"
)

// datotekaIspraznjenih je ime popisa u korijenu stabla.
const datotekaIspraznjenih = "ispraznjeni-nizovi.csv"

// glavaIspraznjenih je prvi redak popisa.
const glavaIspraznjenih = "letva;izvor;velicina;vrsta;ispraznjeno_utc"

// ispraznjen je niz s popisa ispražnjenih.
type ispraznjen struct{ letva, izvor, velicina, vrsta string }

// citajIspraznjene čita popis ispražnjenih nizova i kad je koji ispražnjen;
// bez datoteke je prazan. Popis koji se ne da pročitati je greška.
func citajIspraznjene(koren string) (map[ispraznjen]time.Time, error) {
	b, err := os.ReadFile(filepath.Join(koren, datotekaIspraznjenih))
	if errors.Is(err, fs.ErrNotExist) {
		return map[ispraznjen]time.Time{}, nil
	}
	if err != nil {
		return nil, err
	}
	redci := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "\n")
	if redci[0] != glavaIspraznjenih {
		return nil, fmt.Errorf("%s: glava je %q", datotekaIspraznjenih, redci[0])
	}
	out := map[ispraznjen]time.Time{}
	for i, r := range redci[1:] {
		n, kad, err := redakIspraznjenog(r)
		if err != nil {
			return nil, fmt.Errorf("%s, redak %d: %w", datotekaIspraznjenih, i+2, err)
		}
		out[n] = kad
	}
	return out, nil
}

// redakIspraznjenog čita redak „letva;izvor;veličina;vrsta;vrijeme”.
func redakIspraznjenog(r string) (ispraznjen, time.Time, error) {
	d := strings.Split(r, ";")
	if len(d) != 5 || slices.Contains(d[:4], "") {
		return ispraznjen{}, time.Time{}, fmt.Errorf("%q nije letva, izvor, veličina, vrsta i vrijeme", r)
	}
	kad, err := time.Parse(time.RFC3339, d[4])
	return ispraznjen{d[0], d[1], d[2], d[3]}, kad, err
}

// zabiljeziIspraznjen upiše u popis da je program ispraznio niz u trenutku
// kad. Kad se popis ne da pročitati ili napisati, niz se ne smije isprazniti.
func zabiljeziIspraznjen(koren string, n ispraznjen, kad time.Time) error {
	popis, err := citajIspraznjene(koren)
	if err != nil {
		return err
	}
	popis[n] = kad.UTC()
	redci := make([]string, 0, len(popis))
	for k, t := range popis {
		redci = append(redci, strings.Join([]string{k.letva, k.izvor, k.velicina, k.vrsta, t.Format(time.RFC3339)}, ";"))
	}
	slices.Sort(redci)
	sadrzaj := glavaIspraznjenih + "\n" + strings.Join(redci, "\n") + "\n"
	return trajno.Zapisi(filepath.Join(koren, datotekaIspraznjenih), []byte(sadrzaj), 0o644)
}

// makniIspraznjene makne iz arhive nizove koje je program ispraznio, a
// datoteke u stablu nemaju: niz s očitanjima ide, a skupina na popis
// maknutih (makniNiz). Niz koji je gradnja izgradila poslije pražnjenja
// (datoteka je opet nastala, pa nestala drugim putem) ostaje, i miče ga
// čovjek. Gradnja jedne letve gleda samo nju. Javlja koliko je nizova
// maknuto.
func makniIspraznjene(db *sql.DB, koren string, nizovi map[string]*niz, samo string, preskocene map[string]bool, zapisi io.Writer) (int, error) {
	popis, err := citajIspraznjene(koren)
	if err != nil {
		return 0, err
	}
	for _, n := range nizovi {
		delete(popis, ispraznjen{n.letva, n.izvor, n.velicina, n.vrsta})
	}
	maknuto := 0
	for _, n := range poredaniIspraznjeni(popis, samo, preskocene) {
		makni, err := izgradjenPrije(db, n, popis[n])
		if err != nil {
			return maknuto, err
		}
		if !makni {
			continue
		}
		if err := makniNiz(db, Sirotan{Letva: n.letva, Izvor: n.izvor, Velicina: n.velicina, Vrsta: n.vrsta}, "ispražnjenog niza"); err != nil {
			return maknuto, err
		}
		redak := fmt.Sprintf("%-8s %-16s %-22s %-12s %-10s maknut — program je iz njega maknuo zadnju vrijednost\n",
			"", n.letva, n.izvor, n.velicina, n.vrsta)
		_, _ = io.WriteString(zapisi, redak) // ispis gradnje nije bitan za ishod
		maknuto++
	}
	return maknuto, nil
}

// poredaniIspraznjeni su nizovi s popisa poredani, samo letve samo kad je
// zadana i bez letvi u skupu preskocene.
func poredaniIspraznjeni(popis map[ispraznjen]time.Time, samo string, preskocene map[string]bool) []ispraznjen {
	var out []ispraznjen
	for n := range popis {
		if !preskociLetvu(samo, n.letva, preskocene) {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b ispraznjen) int {
		return strings.Compare(strings.Join([]string{a.letva, a.izvor, a.velicina, a.vrsta}, "|"),
			strings.Join([]string{b.letva, b.izvor, b.velicina, b.vrsta}, "|"))
	})
	return out
}

// izgradjenPrije javlja drži li arhiva niz izgrađen prije pražnjenja; niza
// kojeg arhiva nema nema ni što maknuti.
func izgradjenPrije(db *sql.DB, n ispraznjen, kad time.Time) (bool, error) {
	var osvjezeno string
	err := db.QueryRow(`SELECT COALESCE(osvjezeno, '') FROM nizovi WHERE letva=? AND izvor=? AND velicina=? AND vrsta=?`,
		n.letva, n.izvor, n.velicina, n.vrsta).Scan(&osvjezeno)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	t, err := time.Parse(time.RFC3339, osvjezeno)
	return err != nil || !t.After(kad), nil
}
