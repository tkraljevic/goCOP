package svjeza

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gocop/internal/arhiva"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// Popis kvarova programa osvježi se i bez ulaganja: nova ručna oznaka
// odmah dobije retke, a letva kojoj se popis promijenio se vrati. Isto
// stanje ne mijenja ništa.
func TestOsvjeziKvarove(t *testing.T) {
	u, koren := letvaSDvaIzvora(t)
	if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
		t.Fatal(err)
	}
	izdana(t, u)
	if _, err := u.Baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, created_at, updated_at)
		VALUES ('o-1', 'proba', ?, 'uređaj stoji', datetime('now'), datetime('now'))`, zg(2026, 11, 20, 9).UTC()); err != nil {
		t.Fatal(err)
	}
	if letve, err := u.OsvjeziKvarove(zg(2026, 11, 22, 1)); err != nil || !slices.Equal(letve, []string{"proba"}) {
		t.Fatalf("osvježavanje: %v %v", letve, err)
	}
	if popis := popisPrograma(t, koren); len(popis) != 3 || popis[0].Razlog != arhiva.RazlogOznaka {
		t.Errorf("popis nakon osvježavanja: %+v", popis)
	}
	if letve, err := u.OsvjeziKvarove(zg(2026, 11, 22, 2)); err != nil || len(letve) != 0 {
		t.Errorf("isto stanje: %v %v", letve, err)
	}
	// popis upisanih ručnih koji se ne da pročitati javlja se, a popis
	// kvarova je ipak napisan
	if err := os.Mkdir(filepath.Join(koren, datotekaRucnih), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := u.OsvjeziKvarove(zg(2026, 11, 22, 3)); !errors.Is(err, errPopisRucnih) || errors.Is(err, ErrPopisNijeNapisan) {
		t.Errorf("popis ručnih se ne da pročitati: %v", err)
	}
}

// Kad popis kvarova programa nije napisan, greška je ErrPopisNijeNapisan;
// redak koji program ne zna popis ne zaustavlja.
func TestPopisNijeNapisan(t *testing.T) {
	u, koren := letvaSDvaIzvora(t)
	put := filepath.Join(koren, "kvarovi-programa.csv")
	if err := os.WriteFile(put, []byte("glava\nproba;hv-uzivo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := u.OsvjeziKvarove(zg(2026, 11, 21, 5)); !errors.Is(err, ErrPopisNijeNapisan) {
		t.Errorf("pokvaren popis: %v", err)
	}
	if err := os.Remove(put); err != nil {
		t.Fatal(err)
	}
	if err := arhiva.PisiKvarovePrograma(koren, []arhiva.KvarPrograma{{Letva: "proba", Izvor: "cop", Velicina: "vodostaj",
		Od: zg(2026, 11, 20, 9), Razlog: "buduci"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := u.OsvjeziKvarove(zg(2026, 11, 21, 5)); err == nil || errors.Is(err, ErrPopisNijeNapisan) {
		t.Errorf("redak s nepoznatim razlogom: %v", err)
	}
	if _, err := u.Baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	if _, err := u.OsvjeziKvarove(zg(2026, 11, 21, 6)); !errors.Is(err, ErrPopisNijeNapisan) {
		t.Errorf("bez tablice oznaka: %v", err)
	}

	do := zg(2026, 11, 20, 2)
	redak := []arhiva.KvarPrograma{{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 20, 1), Do: &do}}
	evidencija := fmt.Sprintf(`INSERT INTO svjeza_arhiva VALUES ('proba', 0, 0, %d)`, zg(2026, 11, 21, 5).Unix())
	for ime, ul := range map[string]*Ulagac{
		"bez evidencije": {Baza: praznaBaza(t), Koren: t.TempDir()},
		"bez čekanja": {Baza: praznaBaza(t, `CREATE TABLE svjeza_arhiva (kljuc TEXT, izdano INTEGER)`,
			fmt.Sprintf(`INSERT INTO svjeza_arhiva VALUES ('proba', %d)`, zg(2026, 11, 21, 5).Unix())), Koren: filepath.Join(t.TempDir(), "nema")},
		"bez stabla": {Baza: praznaBaza(t, `CREATE TABLE svjeza_arhiva (kljuc TEXT, ceka INTEGER, velika INTEGER, izdano INTEGER)`, evidencija),
			Koren: filepath.Join(t.TempDir(), "nema")},
	} {
		if err := ul.zamijeniPopis(nil, redak, &Ishod{}); !errors.Is(err, ErrPopisNijeNapisan) {
			t.Errorf("%s: %v", ime, err)
		}
	}
}
