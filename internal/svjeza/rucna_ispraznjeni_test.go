package svjeza

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
)

// Brojevi u ovim provjerama su izmišljeni.

// izgradiProbu izgradi letvu proba iz stabla u arhivu na putu baza i vrati
// izvještaj gradnje.
func izgradiProbu(t *testing.T, koren, baza string) arhiva.Izvjestaj {
	t.Helper()
	nula, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = nula // gradnja piše napredak na izlaz
	iz, err := arhiva.Izgradi(koren, baza, "proba", io.Discard)
	os.Stdout = stdout
	_ = nula.Close() // prazan izlaz, ništa se ne gubi
	if err != nil {
		t.Fatal(err)
	}
	return iz
}

// rucnaUArhivi su ručna očitanja letve proba u arhivi, po trenutku.
func rucnaUArhivi(t *testing.T, a *sql.DB) map[int64]float64 {
	t.Helper()
	r, err := a.Query(`SELECT o.vrijeme, o.vrijednost FROM ocitanja o JOIN nizovi n ON n.id = o.niz
		WHERE n.letva = 'proba' AND n.izvor = ?`, IzvorRucnog)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out := map[int64]float64{}
	for r.Next() {
		var kad int64
		var v float64
		if err := r.Scan(&kad, &v); err != nil {
			t.Fatal(err)
		}
		out[kad] = v
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Nalaz pregleda #1113: operater obriše jedino ručno očitanje letve. Svježa
// ga makne iz stabla, gradnja iz arhive, i ne ostaje kao niz bez datoteke.
// Iduće ručno opet se uloži i izgradi. Isto vrijedi za letvu koja ima samo
// ručna očitanja.
func TestObrisanoJedinoRucnoIzlaziIzArhive(t *testing.T) {
	for _, samoRucna := range []bool{false, true} {
		ime := "uz živi izvor"
		if samoRucna {
			ime = "samo ručna"
		}
		t.Run(ime, func(t *testing.T) {
			u, koren := cvor(t)
			if !samoRucna {
				upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
			}
			rucno(t, u, "jedino", zg(2026, 11, 24, 7), 555, "", "")
			if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
				t.Fatal(err)
			}
			baza := filepath.Join(t.TempDir(), "vodostaji.db")
			izgradiProbu(t, koren, baza)
			a, err := sql.Open("sqlite", baza)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = a.Close() }) // arhiva samo za čitanje u testu
			u.Arhiva = a
			if r := rucnaUArhivi(t, a); len(r) != 1 || r[zg(2026, 11, 24, 7).Unix()] != 555 {
				t.Fatalf("ručno nije u arhivi: %v", r)
			}

			if _, err := u.Baza.Exec(`DELETE FROM readings WHERE id = 'jedino'`); err != nil {
				t.Fatal(err)
			}
			if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
				t.Fatal(err)
			}
			if r := redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"); len(r) != 0 {
				t.Fatalf("obrisano ručno ostalo je u stablu: %+v", r)
			}
			iz := izgradiProbu(t, koren, baza)
			if r := rucnaUArhivi(t, a); len(r) != 0 {
				t.Errorf("obrisano ručno ostalo je u arhivi: %v", r)
			}
			if slices.ContainsFunc(iz.Sirotani, func(o arhiva.Sirotan) bool { return o.Izvor == IzvorRucnog }) {
				t.Errorf("ručni niz ostao je bez datoteke: %+v", iz.Sirotani)
			}

			rucno(t, u, "novo", zg(2026, 11, 26, 7), 212, "", "")
			treca, err := u.Ulozi(zg(2026, 11, 27, 1), true, false)
			if err != nil || len(treca.Zateceni) != 0 {
				t.Fatalf("iduće ručno: zatečeni %v (%v)", treca.Zateceni, err)
			}
			izgradiProbu(t, koren, baza)
			if r := rucnaUArhivi(t, a); len(r) != 1 || r[zg(2026, 11, 26, 7).Unix()] != 212 {
				t.Errorf("iduće ručno nije u arhivi: %v", r)
			}
		})
	}

}
