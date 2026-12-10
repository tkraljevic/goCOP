package peers

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
)

// Zaključava upite kojima brisanje kanala briše i broji retke površine, za
// svaku vrstu kanala: točan tekst svakog upita koji ode u SQLite (DELETE,
// brojanje vlastitih poslije brisanja i brojanje za pregled), imenovane
// parametre iz argumentiKoraka (godina ide kao tekst) i upit upitZaObnovu s
// imenima tablica dnevnih listova. Upiti se hvataju na vezi s bazom,
// pa test čuva i slaganje upita u izvedi i prebroji, ne samo popis koraka.
// Očekivano je u testdata/koraci-brisanja.txt, prepisano iz ispisa koda
// prije N05; koraci brisanja u N05 sele u goCOP-ov paket i ovaj zapis mora
// ostati isti.
func TestKoraciBrisanjaStalni(t *testing.T) {
	ctx := context.Background()
	put := filepath.Join(t.TempDir(), "gocop.db")
	baza, err := db.BazaIzPredloska(put)
	if err != nil {
		t.Fatal(err)
	}
	baza.Close()
	snimljeno := &snimacUpita{}
	sqlite, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	upravljac := sqlite.Driver()
	sqlite.Close()
	snimljena := sql.OpenDB(konektorSnimaca{upravljac: upravljac, adresa: db.Adresa(put), snimac: snimljeno})
	defer snimljena.Close()

	var b strings.Builder
	for _, kanal := range []string{
		"ocitanja/16/2024", "dnevnici/16/2024", "vodocuvarski/16/2024", "prijave/16/2024",
		"arhiva/16/2024", "nepoznata/16/2024",
	} {
		vrsta, _, _ := ledger.SplitChannel(kanal)
		fmt.Fprintf(&b, "== %s (vrsta %s)\n", kanal, vrsta)
		args := argumentiKoraka(kanal, argumentiPodrucja(kanal), "cvor-a")
		for _, a := range args {
			n := a.(sql.NamedArg)
			fmt.Fprintf(&b, "@%s = %T %q\n", n.Name, n.Value, fmt.Sprint(n.Value))
		}
		koraci := koraciBrisanja(vrsta)
		if koraci == nil {
			b.WriteString("koraci: nil\n")
		}
		for _, k := range koraci {
			fmt.Fprintf(&b, "-- tablica %s\n", k.Tablica)
			for _, obrisi := range []bool{false, true} {
				tx, err := snimljena.BeginTx(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				snimljeno.pocni()
				_, _, err = k.izvedi(ctx, tx, args, obrisi)
				upiti := snimljeno.zavrsi()
				tx.Rollback()
				if err != nil {
					t.Fatalf("%s, %s, obrisi=%v: %v", kanal, k.Tablica, obrisi, err)
				}
				for _, u := range upiti {
					fmt.Fprintf(&b, "obrisi=%v: %s\n", obrisi, u)
				}
			}
		}
	}
	fmt.Fprintf(&b, "== zaObnovu\n%s\n", upitZaObnovu(ugradjenoBrisanje.UvijekObnovi))

	ocekivano, err := os.ReadFile(filepath.Join("testdata", "koraci-brisanja.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(ocekivano) {
		dobiveno := strings.Split(b.String(), "\n")
		treba := strings.Split(string(ocekivano), "\n")
		for i := 0; i < len(dobiveno) || i < len(treba); i++ {
			var d, o string
			if i < len(dobiveno) {
				d = dobiveno[i]
			}
			if i < len(treba) {
				o = treba[i]
			}
			if d != o {
				t.Fatalf("koraci brisanja nisu isti, redak %d:\n  dobiveno %q\n  treba    %q", i+1, d, o)
			}
		}
	}
}

// snimacUpita pamti tekst svakog upita koji veza pošalje SQLiteu dok je
// snimanje uključeno
type snimacUpita struct {
	mu     sync.Mutex
	ukljuc bool
	upiti  []string
}

func (s *snimacUpita) pocni() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ukljuc, s.upiti = true, nil
}

func (s *snimacUpita) zavrsi() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ukljuc = false
	return s.upiti
}

func (s *snimacUpita) zapisi(upit string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ukljuc {
		s.upiti = append(s.upiti, upit)
	}
}

// konektorSnimaca otvara veze SQLitea kroz vezaSnimaca
type konektorSnimaca struct {
	upravljac driver.Driver
	adresa    string
	snimac    *snimacUpita
}

func (k konektorSnimaca) Connect(ctx context.Context) (driver.Conn, error) {
	c, err := k.upravljac.Open(k.adresa)
	if err != nil {
		return nil, err
	}
	return vezaSnimaca{c, k.snimac}, nil
}

func (k konektorSnimaca) Driver() driver.Driver { return k.upravljac }

// vezaSnimaca prosljeđuje sve vezi SQLitea, a tekst upita prije toga zapiše
type vezaSnimaca struct {
	driver.Conn
	snimac *snimacUpita
}

func (v vezaSnimaca) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return v.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (v vezaSnimaca) ExecContext(ctx context.Context, upit string, args []driver.NamedValue) (driver.Result, error) {
	v.snimac.zapisi(upit)
	return v.Conn.(driver.ExecerContext).ExecContext(ctx, upit, args)
}

func (v vezaSnimaca) QueryContext(ctx context.Context, upit string, args []driver.NamedValue) (driver.Rows, error) {
	v.snimac.zapisi(upit)
	return v.Conn.(driver.QueryerContext).QueryContext(ctx, upit, args)
}
