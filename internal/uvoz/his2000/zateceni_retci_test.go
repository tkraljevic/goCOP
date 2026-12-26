package his2000

import (
	"os"
	"path/filepath"
	"testing"
)

// Zatečeni redak s vremenom bez sekundi čita se kao i u gradnji. Prije se
// preskočio, pa je novi izvoz bez tog sata prepisao niz kao da ništa ne gubi.
func TestPosaoNizCitaVrijemeBezSekundi(t *testing.T) {
	cilj := t.TempDir()
	put := filepath.Join(cilj, "uzorak_his2000_vodostaj_srednjak_1962-1962.csv")
	zateceno := "datum;vodostaj_cm\n1962-01-01;183\n1962-01-05 07:00;150\n"
	if err := os.WriteFile(put, []byte(zateceno), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &Posao{Cilj: cilj, Letva: "uzorak", Izvor: "his2000", Zamijeni: true}
	if err := p.Niz(dnevniNiz(1962, "183", "191")); err != nil {
		t.Fatal(err)
	}
	if p.Ostavljeno != 1 || p.Zapisano != 0 {
		t.Errorf("ostavljeno %d, zapisano %d", p.Ostavljeno, p.Zapisano)
	}
	if got := procitajDatoteku(t, put); got != zateceno {
		t.Errorf("niz je prepisan:\n%s", got)
	}
}
