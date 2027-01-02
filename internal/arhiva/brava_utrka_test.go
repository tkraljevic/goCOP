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

// Kad prvi posao tek stvori praznu datoteku brave i još nije upisao svoje
// stanje, drugi posao koji u tom trenutku pokuša uzeti bravu ne smije je
// obrisati kao pokvarenu nego dobiva Zauzeto. Stara prazna brava (ostala od
// prekinutog posla) i dalje se miče, a obična brava bez utrke radi kao prije.
func TestSvjezaPraznaBravaNeBriseSe(t *testing.T) {
	uz := filepath.Join(t.TempDir(), "vodostaji.db")
	put := uz + ImeBrave

	// Prazna upravo stvorena datoteka brave simulira prozor između stvoriBravu i zapisiBravu.
	if err := os.WriteFile(put, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Uzmi(uz, "drugi posao", "cvor-b"); !JeZauzeta(err) {
		t.Fatalf("drugi posao je uzeo svježu praznu bravu: %v", err)
	}
	if _, err := os.Stat(put); err != nil {
		t.Fatalf("svježa prazna brava je obrisana: %v", err)
	}

	// Prazna brava starija od roka pisanja ostala je od prekinutog posla i preuzima se.
	staro := time.Now().Add(-10 * time.Second)
	if err := os.Chtimes(put, staro, staro); err != nil {
		t.Fatal(err)
	}
	b, err := Uzmi(uz, "gradnja letve vodograd", "cvor-a")
	if err != nil {
		t.Fatalf("stara prazna brava nije preuzeta: %v", err)
	}
	b.Pusti()

	// Bez utrke: uzimanje i puštanje brave ostaje nepromijenjeno.
	c, err := Uzmi(uz, "gradnja letve mirnovod", "cvor-a")
	if err != nil {
		t.Fatalf("obična brava bez utrke: %v", err)
	}
	// Ako prvi posao dovrši upis baš između čitanja prazne brave i provjere,
	// stanjePrazneBrave vraća njegovo Zauzeto.
	if err := stanjePrazneBrave(put); !JeZauzeta(err) || !strings.Contains(err.Error(), "mirnovod") {
		t.Errorf("nakon dovršenog upisa: %v", err)
	}
	c.Pusti()

	// Kad brava u međuvremenu nestane ili u njoj stoji mrtav proces, ne blokira.
	if err := stanjePrazneBrave(put); err != nil {
		t.Errorf("za nestalu bravu: %v", err)
	}
	if err := os.WriteFile(put, []byte(`{"sto":"stari","pid":999999}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := stanjePrazneBrave(put); err != nil {
		t.Errorf("za mrtvu bravu nakon upisa: %v", err)
	}
}
