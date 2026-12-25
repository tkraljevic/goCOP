package his2000

import (
	"os"
	"path/filepath"
	"testing"
)

// Kad novi izvoz ima drugo razdoblje, a upis nove datoteke ne uspije, stara
// datoteka mora ostati: prije se brisala prije upisa, pa bi letva ostala bez
// ijednog niza.
func TestNizStaraOstajeKadUpisNeUspije(t *testing.T) {
	cilj := t.TempDir()
	staro := filepath.Join(cilj, "uzorak_his2000_vodostaj_srednjak_1962-1962.csv")
	if err := os.WriteFile(staro, []byte("datum;vodostaj_cm\n1962-01-01;183\n1962-01-02;191\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Na mjestu novog raspona stoji mapa, pa se nova datoteka ne može napisati.
	if err := os.MkdirAll(filepath.Join(cilj, "uzorak_his2000_vodostaj_srednjak_1962-1963.csv"), 0o755); err != nil {
		t.Fatal(err)
	}
	prosireno := dnevniNiz(1962, "183", "191")
	prosireno.Niz = append(prosireno.Niz, Vrijednost{Kad: dan(1963, 1, 1), Dan: true, V: "190"})
	p := &Posao{Cilj: cilj, Letva: "uzorak", Izvor: "his2000"}
	if err := p.Niz(prosireno); err == nil {
		t.Fatal("upis preko mape je prošao")
	}
	if _, err := os.Stat(staro); err != nil {
		t.Errorf("stara datoteka je nestala: %v", err)
	}
}
