package bp16

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gocop/internal/models"
	"gocop/internal/slike"
)

// Fotografije i skenovi uz uvoz iz mape stoje u podmapi assets, svaka
// datoteka pod svojom oznakom iz Directusa, s nastavkom ili bez njega. Uvoz
// prije prvog upisa provjeri jesu li sve ondje: kad se BP16 ugasi,
// fotografiju koja nedostaje više nema odakle uzeti.

const mapaDatoteka = "assets"

// reOznaka je oznaka datoteke iz Directusa; ništa drugo ne smije u put
var reOznaka = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]*$`)

// nadjiDatoteku je put do datoteke zadane oznake u podmapi assets. Datoteka
// kopirana s poslužitelja Directusa ima i nastavak, npr. oznaka.jpg.
func (s DirSource) nadjiDatoteku(id string) (string, error) {
	if !reOznaka.MatchString(id) {
		return "", fmt.Errorf("oznaka datoteke %q nije valjana", id)
	}
	mapa := filepath.Join(s.Dir, mapaDatoteka)
	put := filepath.Join(mapa, id)
	if _, err := os.Stat(put); err == nil {
		return put, nil
	}
	nastavci, err := fs.Glob(os.DirFS(mapa), id+".*")
	if err != nil || len(nastavci) == 0 {
		return "", errors.New("nema datoteke " + put)
	}
	return filepath.Join(mapa, nastavci[0]), nil
}

// Asset čita datoteku iz podmape assets. Upit su Directusove pretvorbe; u
// mapi stoji samo izvorna datoteka, a smanji je sam uvoz.
func (s DirSource) Asset(_ context.Context, id, _ string) ([]byte, error) {
	put, err := s.nadjiDatoteku(id)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(put)
}

// ProvjeriFotografiju javlja zašto fotografije zadane oznake nema ili se ne
// može prenijeti. Pročita je i smanji kao pri upisu, jer se datoteka kojoj
// nedostaje kraj po početku ne razlikuje od ispravne.
func (s DirSource) ProvjeriFotografiju(id string) error {
	put, err := s.nadjiDatoteku(id)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(put)
	if err != nil {
		return err
	}
	if _, _, _, err := slike.Smanji(b); err != nil {
		return fmt.Errorf("datoteka %s: %w", put, err)
	}
	return nil
}

// Fotografije je što je provjera našla u mapi; prazna kad se fotografije
// preuzimaju iz Directusa, jer se ondje ne provjeravaju unaprijed
type Fotografije struct {
	provjerene bool
	dobre      map[string]bool // oznake fotografija koje se mogu prenijeti
	Nedostaju  []string        // zapis, oznaka i razlog
	prekid     error           // provjera je prekinuta prije kraja
}

// fotografijaZapisa je fotografija koju zapis evidencije navodi
type fotografijaZapisa struct{ zapis, id string }

// provjeriFotografije provjeri sve fotografije koje zapisi navode, jednu po
// jednu, da u memoriji nikad nije više od jedne. Provjera može trajati
// minutama, pa stane čim se uvoz prekine.
func provjeriFotografije(ctx context.Context, provjera func(id string) error, navedene []fotografijaZapisa, logf func(string, ...any)) Fotografije {
	f := Fotografije{provjerene: provjera != nil, dobre: map[string]bool{}}
	if provjera == nil {
		return f
	}
	if len(navedene) > 0 {
		logf("Uvoz BP16: provjera fotografija u podmapi %s, ukupno %d. Za tisuću fotografija treba nekoliko minuta.", mapaDatoteka, len(navedene))
	}
	for _, n := range navedene {
		if f.prekid = ctx.Err(); f.prekid != nil {
			return f
		}
		if f.dobre[n.id] {
			continue
		}
		if err := provjera(n.id); err != nil {
			f.Nedostaju = append(f.Nedostaju, n.zapis+", fotografija "+n.id+": "+err.Error())
			continue
		}
		f.dobre[n.id] = true
	}
	return f
}

// zapreka zaustavlja uvoz kad nedostaje i jedna fotografija; pregled i uvoz
// kojem je izričito dopušteno idu dalje. Prekinuta provjera zaustavlja svaki.
func (f Fotografije) zapreka(dopusteno bool) error {
	if f.prekid != nil {
		return fmt.Errorf("provjera fotografija: %w", f.prekid)
	}
	n := len(f.Nedostaju)
	if n == 0 || dopusteno {
		return nil
	}
	return fmt.Errorf("fotografija koje nedostaju: %d od %d; popis daje ista naredba bez -upisi. "+
		"Stavi ih u podmapu %s, a ako ih više nema odakle uzeti, dodaj zastavicu -bp16-bez-fotografija", n, n+len(f.dobre), mapaDatoteka)
}

// zaPrijenos su navedene fotografije koje će se prenijeti: iz mape one koje
// su prošle provjeru, a iz Directusa sve
func (f Fotografije) zaPrijenos(navedene []string) []string {
	if !f.provjerene {
		return navedene
	}
	return slices.DeleteFunc(slices.Clone(navedene), func(id string) bool { return !f.dobre[id] })
}

// broj je koliko će se od navedenih fotografija prenijeti
func (f Fotografije) broj(navedene []string) int { return len(f.zaPrijenos(navedene)) }

// brojFotografija je „2 fotografije”
func brojFotografija(n int) string {
	return fmt.Sprintf("%d %s", n, models.UzBrojHR(n, "fotografija", "fotografije", "fotografija"))
}

// ispis je dio pregleda o fotografijama
func (f Fotografije) ispis(b *strings.Builder) {
	if !f.provjerene {
		return
	}
	fmt.Fprintf(b, "Fotografije u podmapi %s: nađeno %d, nedostaje %d\n", mapaDatoteka, len(f.dobre), len(f.Nedostaju))
	popis(b, "Nedostaje", prvih(f.Nedostaju))
}

// navedene su oznake koje nisu prazne
func navedene(oznake ...string) []string {
	var out []string
	for _, id := range oznake {
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}
