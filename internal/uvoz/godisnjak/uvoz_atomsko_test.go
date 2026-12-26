package godisnjak

import (
	"path/filepath"
	"testing"

	"gocop/internal/trajno"
)

// Uvoz mora pisati u privremenu datoteku pa je preimenovati: stara datoteka
// niza ne smije se isprazniti prije nego što nova stane.
func TestUvozPiseTrajno(t *testing.T) {
	lazniPdftotext(t)
	koren := t.TempDir()
	p, prestani := trajno.Prati()
	defer prestani()
	if _, err := Uvezi(Zadatak{Godisnjaci: []string{godisnjakNaDisku(t, "2020.pdf", dvijePostaje(2020))},
		Postaje: map[string]string{"42010": "bezdan"}, Koren: koren, Sliv: "dunav"}); err != nil {
		t.Fatal(err)
	}
	if !p.ImaUMapi(filepath.Join(koren, "dunav", "bezdan")) {
		t.Error("uvoz ne piše trajno")
	}
}
