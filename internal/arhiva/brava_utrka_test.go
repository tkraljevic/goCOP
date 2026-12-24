package arhiva

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// izmedjuKoraka namjesti da pri prvom stvaranju brava već postoji, a zatim je
// drugi posao pusti ili preuzme: sto se poziva prije svakog stvaranja, s
// rednim brojem pokušaja od nule
func izmedjuKoraka(t *testing.T, sto func(pokusaj int, put string)) {
	t.Helper()
	prava, pokusaj := stvoriBravu, -1
	t.Cleanup(func() { stvoriBravu = prava })
	stvoriBravu = func(put string) (*os.File, error) {
		pokusaj++
		if sto(pokusaj, put); pokusaj == 0 {
			return nil, os.ErrExist // brava je bila tu, a prije čitanja je više nema
		}
		return prava(put)
	}
}

// Svježa arhiva gradi letvu po letvu i između letvi pušta bravu. Posao koji
// naiđe baš na puštanje uzme je; ako ju je prije njega uzeo drugi, arhiva je
// zauzeta. Prije se javljala greška brisanja, pa je primljeni paket ostao
// odbijen do ponovnog pokretanja programa.
func TestBravaPustenaDokJeDrugiUzima(t *testing.T) {
	uz := filepath.Join(t.TempDir(), "vodostaji.db")
	izmedjuKoraka(t, func(int, string) {})
	b, err := Uzmi(uz, "ugradnja paketa", "")
	if err != nil {
		t.Fatalf("brava koju je drugi posao upravo pustio: %v", err)
	}
	if bila, cija := b.Preuzeta(); bila {
		t.Errorf("puštena brava javlja se kao preuzeta: %s", cija)
	}
	b.Pusti()

	for ime, c := range map[string]struct{ brava, poruka string }{
		"drugi ju je uzeo":      {`{"sto":"gradnja letve tvrdja"}`, "arhiva je zauzeta: gradnja letve tvrdja ("},
		"drugi je još zapisuje": {``, "arhiva je zauzeta: drugi je posao upravo počeo"},
	} {
		izmedjuKoraka(t, func(pokusaj int, put string) {
			if pokusaj == 1 {
				if err := os.WriteFile(put, []byte(c.brava), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		})
		if _, err := Uzmi(uz, "ugradnja paketa", ""); !JeZauzeta(err) || !strings.HasPrefix(err.Error(), c.poruka) {
			t.Errorf("%s: %v, želim da je arhiva zauzeta", ime, err)
		}
		if err := os.Remove(uz + ImeBrave); err != nil {
			t.Fatal(err)
		}
	}
}

// Dva posla koji istu bravu stalno uzimaju i puštaju: onaj koji je ne dobije
// uvijek čuje da je arhiva zauzeta, pa nijedan paket ne ostaje odbijen.
func TestUtrkaZaBravuJavljaSamoZauzeto(t *testing.T) {
	uz := filepath.Join(t.TempDir(), "vodostaji.db")
	kraj := time.Now().Add(time.Second)
	var uzeto [2]int
	var wg sync.WaitGroup
	for posao := range uzeto {
		wg.Go(func() {
			for time.Now().Before(kraj) {
				b, err := Uzmi(uz, "posao", "")
				if err != nil {
					if !JeZauzeta(err) {
						t.Errorf("greška koja nije zauzetost: %v", err)
						return
					}
					continue
				}
				uzeto[posao]++
				time.Sleep(100 * time.Microsecond)
				b.Pusti()
				time.Sleep(20 * time.Microsecond)
			}
		})
	}
	wg.Wait()
	if uzeto[0] == 0 || uzeto[1] == 0 {
		t.Errorf("bravu su uzeli %d i %d puta", uzeto[0], uzeto[1])
	}
}
