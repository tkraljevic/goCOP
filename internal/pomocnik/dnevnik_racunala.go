package pomocnik

import (
	"bytes"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"gocop/internal/models"
)

// Dnevnik čvora čita se samo s kraja: datoteka naraste do 10 MB prije nego
// što se zamijeni novom, a zadnja 24 sata stanu u zadnja dva.
const (
	citajKrajDnevnika  = 2 << 20
	najviseRedakaDnev  = 20
	razdobljeDnevnika  = 24 * time.Hour
	oblikVremenaDnev   = "2006/01/02 15:04:05"
	bezDnevnika        = "Dnevnik programa nije na ovom računalu (program nije pokrenut iz Postave), pa grešaka iz njega nema."
	dnevnikSeNeCita    = "Dnevnik programa se ne da pročitati, pa grešaka iz njega nema."
	vrstaGreskeDnev    = "greška"
	vrstaUpozorenjaDnv = "upozorenje"
)

// Program ne piše razinu uz redak, pa se greška i upozorenje prepoznaju po
// riječima u retku
var (
	rijeciGreske     = regexp.MustCompile(`(?i)greška|grešk|nije uspi|nije uspje|neuspje|ne može|ne mogu|panic|fatal|error|failed`)
	rijeciUpozorenja = regexp.MustCompile(`(?i)upozoren|warn|kasni|preskač|preskoč|zastar|nedostaj|ponovno pokuš`)
)

// DnevnikJa su greške i upozorenja iz dnevnika programa u zadnja 24 sata
type DnevnikJa struct {
	Errors   int               `json:"errors_24h"`
	Warnings int               `json:"warnings_24h"`
	Lines    []RedakDnevnikaJa `json:"last_lines"`
	Note     string            `json:"note,omitempty"`
}

// RedakDnevnikaJa je jedan redak dnevnika, bez ključeva, tokena i lozinki
type RedakDnevnikaJa struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
	Text string    `json:"text"`
}

// citajDnevnik čita kraj dnevnika i broji greške i upozorenja od sad-24 h
func citajDnevnik(staza string, sad time.Time) *DnevnikJa {
	out := &DnevnikJa{Lines: []RedakDnevnikaJa{}}
	if staza == "" {
		out.Note = bezDnevnika
		return out
	}
	kraj, err := krajDatoteke(staza, citajKrajDnevnika)
	switch {
	case os.IsNotExist(err):
		out.Note = bezDnevnika
		return out
	case err != nil:
		out.Note = dnevnikSeNeCita
		return out
	}
	for _, redak := range strings.Split(string(kraj), "\n") {
		out.dodaj(redak, sad)
	}
	if n := len(out.Lines); n > najviseRedakaDnev {
		out.Lines = out.Lines[n-najviseRedakaDnev:]
	}
	return out
}

// dodaj broji redak zadnja 24 sata koji je greška ili upozorenje
func (d *DnevnikJa) dodaj(redak string, sad time.Time) {
	if len(redak) < len(oblikVremenaDnev) {
		return
	}
	kad, err := time.ParseInLocation(oblikVremenaDnev, redak[:len(oblikVremenaDnev)], time.Local)
	if err != nil || sad.Sub(kad) > razdobljeDnevnika {
		return
	}
	tekst := strings.TrimSpace(redak[len(oblikVremenaDnev):])
	vrsta := vrstaRetka(tekst)
	switch vrsta {
	case vrstaGreskeDnev:
		d.Errors++
	case vrstaUpozorenjaDnv:
		d.Warnings++
	default:
		return
	}
	d.Lines = append(d.Lines, RedakDnevnikaJa{At: kad.In(models.Zagreb), Kind: vrsta, Text: bezAdresa(models.OcistiRedak(tekst))})
}

// vrstaRetka: greška ima prednost pred upozorenjem; ostalo je prazno
func vrstaRetka(tekst string) string {
	switch {
	case rijeciGreske.MatchString(tekst):
		return vrstaGreskeDnev
	case rijeciUpozorenja.MatchString(tekst):
		return vrstaUpozorenjaDnv
	}
	return ""
}

// krajDatoteke je zadnjih najvise bajtova datoteke, od prvog cijelog retka
func krajDatoteke(staza string, najvise int64) ([]byte, error) {
	f, err := os.Open(staza)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // datoteka se samo čita
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	od := max(0, info.Size()-najvise)
	b, err := io.ReadAll(io.NewSectionReader(f, od, info.Size()-od))
	if err != nil {
		return nil, err
	}
	if od > 0 {
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	return b, nil
}
