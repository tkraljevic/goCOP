package godisnjak

import (
	"path/filepath"
	"testing"

	"gocop/internal/trajno"
)

// zapisiNiz mora pisati u privremenu datoteku pa je preimenovati: stara
// datoteka istog imena ne smije se isprazniti prije nego što nova stane.
func TestZapisiNizPiseTrajno(t *testing.T) {
	mapa := t.TempDir()
	put := filepath.Join(mapa, "bezdan_hidmet_vodostaj_srednjak_2020-2020.csv")
	p, prestani := trajno.Prati()
	defer prestani()
	dan := Dan2{2020, 1, 1}
	if err := zapisiNiz(put, []Dan2{dan}, map[Dan2]int{dan: 111}); err != nil {
		t.Fatal(err)
	}
	if !p.ImaUMapi(mapa) {
		t.Error("zapisiNiz ne piše preko trajno.Zapisi")
	}
}
