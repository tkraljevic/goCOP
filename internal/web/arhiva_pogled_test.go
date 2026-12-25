package web

import (
	"context"
	"slices"
	"testing"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// U stupcu Odakle uz ispravljeni vodostaj piše da je ispravljen, a ne samo
// da je operativan; ostali izvori i dalje pokazuju svoju skupinu.
func TestSkupinaIspravljenogVodostaja(t *testing.T) {
	arh := arhivaBrojki(t, nil, `INSERT OR REPLACE INTO izvori (naziv, red) VALUES ('hv-uzivo', 21), ('hv-uzivo-ispravljeno', 21), ('his2000', 1)`)
	vals := []models.SpojenaVrijednost{{Izvor: "his2000"}, {Izvor: "hv-uzivo"}, {Izvor: arhiva.Ispravljeni("hv-uzivo")}, {Izvor: "nov-izvor"}}
	popuniSkupine(context.Background(), arh, vals)
	var skupine []string
	for _, v := range vals {
		skupine = append(skupine, v.Skupina)
	}
	if zelim := []string{"ovjereno", "operativno", "ispravljeno po ručnom očitanju", "operativno"}; !slices.Equal(skupine, zelim) {
		t.Errorf("skupine %q, želim %q", skupine, zelim)
	}
	popuniSkupine(context.Background(), nil, vals) // bez arhive ostaju kakve jesu
	if vals[0].Skupina != "ovjereno" {
		t.Errorf("bez arhive skupina %q", vals[0].Skupina)
	}
}
