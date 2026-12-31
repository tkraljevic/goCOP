package arhiva

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Izdavanje mora uzeti i bravu same arhive: dok gradnja ili ugradnja drži
// bravu baze, Izdaj odmah javlja zauzeto i ne čita polovičnu arhivu, a bravu
// mape paketa pritom uredno pušta. Kad nema gradnje, izdavanje daje isti ishod.
func TestIzdajUzimaBravuArhive(t *testing.T) {
	put := filepath.Join(t.TempDir(), "arhiva.db")
	db := napraviArhivu(t, put)
	defer db.Close()
	dodajNiz(t, db, "primjer")
	mapa := t.TempDir()

	// Simulira gradnju koja upravo drži bravu arhive.
	gradnja, err := Uzmi(put, "gradnja letve primjer", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Izdaj(db, mapa, "cvor-proba", "", false, nil, io.Discard)
	if !JeZauzeta(err) {
		gradnja.Pusti()
		t.Fatalf("izdavanje dok gradnja drži bravu arhive mora javiti zauzeto, dobiveno: %v", err)
	}
	// Brava mape paketa mora biti puštena nakon neuspjelog uzimanja brave baze.
	bMape, err := Uzmi(mapa, "provjera brave mape", "")
	if err != nil {
		gradnja.Pusti()
		t.Fatalf("brava mape paketa ostala je zaključana: %v", err)
	}
	bMape.Pusti()
	gradnja.Pusti()

	// Brava prekinute gradnje na bazi preuzima se i bilježi u zapisnik.
	mrtva, err := json.Marshal(stanjeBrave{Sto: "gradnja letve primjer", PID: 999999,
		Od: time.Date(2026, 1, 1, 7, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	zapisiDatoteku(t, putBrave(put), string(mrtva))
	var zapisi strings.Builder
	iz, err := Izdaj(db, mapa, "cvor-proba", "", false, nil, &zapisi)
	if err != nil {
		t.Fatalf("izdavanje nakon oslobođene brave: %v", err)
	}
	if iz.Promijenjenih != 1 {
		t.Errorf("promijenjenih %d, očekivano 1", iz.Promijenjenih)
	}
	if !strings.Contains(zapisi.String(), "preuzeta brava prekinutog posla: gradnja letve primjer") {
		t.Errorf("preuzimanje mrtve brave baze nije zapisano:\n%s", zapisi.String())
	}

	// Baza u memoriji nema datoteku na disku, pa izdavanje radi samo s bravom mape.
	mem, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	if err := PripremiPraznu(mem); err != nil {
		t.Fatal(err)
	}
	dodajNiz(t, mem, "primjer")
	if izMem, err := Izdaj(mem, t.TempDir(), "cvor-proba", "", false, nil, io.Discard); err != nil || izMem.Promijenjenih != 1 {
		t.Errorf("izdavanje iz baze u memoriji: %+v (%v)", izMem, err)
	}
}

// kukaUpita pokreće funkciju jednom, odmah nakon što se izvrši upit koji sadrži
// zadani podniz — simulira istodobni upis iz druge veze usred Izvezi.
type kukaUpita struct {
	unutra driver.Driver
	put    string
	uzorak string
	nakon  func()
	uradio bool
}

func (k *kukaUpita) Connect(context.Context) (driver.Conn, error) {
	c, err := k.unutra.Open(k.put)
	if err != nil {
		return nil, err
	}
	return &kukaVeza{Conn: c, k: k}, nil
}

func (k *kukaUpita) Driver() driver.Driver { return k.unutra }

type kukaVeza struct {
	driver.Conn
	k *kukaUpita
}

func (v *kukaVeza) QueryContext(ctx context.Context, upit string, args []driver.NamedValue) (driver.Rows, error) {
	q, ok := v.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	rows, err := q.QueryContext(ctx, upit, args)
	if err == nil && !v.k.uradio && strings.Contains(upit, v.k.uzorak) {
		v.k.uradio = true
		v.k.nakon()
	}
	return rows, err
}

// Izvezi mora pročitati sve dijelove paketa u jednoj transakciji: upis koji
// druga veza potvrdi nakon čitanja nizova ne smije ući u dodatke istog paketa.
func TestIzveziCitaUJednojTransakciji(t *testing.T) {
	put := filepath.Join(t.TempDir(), "arhiva.db")
	db := napraviArhivu(t, put)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		t.Fatal(err)
	}
	dodajNiz(t, db, "primjer")

	obicna, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	drv := obicna.Driver()
	_ = obicna.Close()

	k := &kukaUpita{
		unutra: drv,
		put:    put,
		uzorak: upitNizovaLetve,
		nakon: func() {
			if _, err := db.Exec(`INSERT INTO promjene_kote (letva, datum, pomak_cm, izvor)
				VALUES ('primjer', '1955-01-01', 25, 'naknadno')`); err != nil {
				t.Errorf("naknadni upis promjene kote: %v", err)
			}
		},
	}
	citac := sql.OpenDB(k)
	defer citac.Close()
	defer db.Close()

	var buf bytes.Buffer
	if _, err := Izvezi(citac, "primjer", 1, "cvor-proba", &buf); err != nil {
		t.Fatal(err)
	}
	s, err := Procitaj(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.promjene) != 0 {
		t.Fatalf("paket je pokupio naknadni upis iz druge transakcije (%d promjena kote), očekivano 0", len(s.promjene))
	}

	// Zatvorena veza mora vratiti grešku pri otvaranju transakcije i praznu
	// stazu baze.
	zatvorena, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := zatvorena.Close(); err != nil {
		t.Fatal(err)
	}
	if got := putBaze(zatvorena); got != "" {
		t.Errorf("zatvorena veza vratila put %q", got)
	}
	if _, err := Izvezi(zatvorena, "primjer", 1, "cvor-proba", io.Discard); err == nil {
		t.Error("Izvezi na zatvorenoj vezi mora vratiti grešku")
	}
}
