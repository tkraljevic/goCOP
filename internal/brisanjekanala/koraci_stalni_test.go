package brisanjekanala

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
)

// Zaključava upite kojima brisanje kanala briše i broji retke površine, za
// svaku vrstu kanala: točan tekst svakog upita koji ode u SQLite (brojanje
// za pregled, DELETE i brojanje vlastitih poslije brisanja), imenovane
// parametre kojim ih redom razmjena šalje (godina ide kao tekst) i upit
// obnove s imenima tablica dnevnih listova. Svaki upit se i izvede na
// praznoj goCOP-ovoj bazi. Da razmjena bazi šalje upravo KorakBrisanja.Upiti,
// i tim redom, čuva TestIzvediSaljeUpiteKoraka u peers. Očekivano je u
// testdata/koraci-brisanja.txt, prepisano iz ispisa koda prije N05; u N05
// koraci su iz peers preselili ovamo i zapis je ostao isti. Jedina izmjena
// poslije: zadnja verzija zadatka bira se samo među verzijama s mogućim
// vremenom nastanka (ledger.UvjetVremena).
func TestKoraciBrisanjaStalni(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := baza.Close(); err != nil {
			t.Error(err)
		}
	})

	var b strings.Builder
	for _, kanal := range []string{
		"ocitanja/16/2024", "dnevnici/16/2024", "vodocuvarski/16/2024", "prijave/16/2024",
		"arhiva/16/2024", "nepoznata/16/2024",
	} {
		vrsta, _, _ := ledger.SplitChannel(kanal)
		fmt.Fprintf(&b, "== %s (vrsta %s)\n", kanal, vrsta)
		args := peers.KoraciKanala{Argumenti: argumentiKanala(kanal)}.ArgumentiZa(kanal, "cvor-a")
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
			u := k.Upiti()
			fmt.Fprintf(&b, "obrisi=false: %s\nobrisi=true: %s\nobrisi=true: %s\n", u.Pregled, u.Brisanje, u.Ostaje)
			izvediUpite(t, ctx, baza, u, args)
		}
	}
	p := Prijava()
	fmt.Fprintf(&b, "== zaObnovu\n%s\n", p.UpitObnove())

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

// izvediUpite izvede sva tri upita koraka u transakciji koja se odbaci, da
// test padne na upitu koji SQLite ne prima (kriva tablica ili stupac)
func izvediUpite(t *testing.T, ctx context.Context, baza *sql.DB, u peers.UpitiKoraka, args []any) {
	t.Helper()
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }() // samo provjera upita, ništa se ne sprema
	rows, err := tx.QueryContext(ctx, u.Pregled, args...)
	if err != nil {
		t.Fatalf("pregled: %v", err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, u.Brisanje, args...); err != nil {
		t.Fatalf("brisanje: %v", err)
	}
	var ostaje int
	if err := tx.QueryRowContext(ctx, u.Ostaje, args...).Scan(&ostaje); err != nil {
		t.Fatalf("ostaje: %v", err)
	}
}
