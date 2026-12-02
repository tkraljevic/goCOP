package javnivodostaji

import (
	"context"
	"runtime/pprof"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/potrosnja"
)

// izvorKojiGledaOznake pamti oznake s kojima ga je krug zvao
type izvorKojiGledaOznake struct{ posao, korak, izvor string }

func (*izvorKojiGledaOznake) Naziv() string          { return "izmišljeni izvor" }
func (*izvorKojiGledaOznake) Prepoznaje(string) bool { return true }
func (i *izvorKojiGledaOznake) Ocitanja(ctx context.Context, _ string) ([]Redak, error) {
	i.posao, _ = pprof.Label(ctx, potrosnja.KljucPosla)
	i.korak, _ = pprof.Label(ctx, potrosnja.KljucKoraka)
	i.izvor, _ = pprof.Label(ctx, potrosnja.KljucIzvora)
	return nil, nil
}

// Jedan krug iz rasporeda bilježi se kao jedno pokretanje satnog kruga, a
// izvor se čita pod oznakom koraka i svojim imenom.
func TestKrugIzRasporedaBiljeziPotrosnju(t *testing.T) {
	iz := &izvorKojiGledaOznake{}
	sp := &probnoSpremiste{letve: []models.Station{{ID: uuid.New(), Name: "Izmišljena letva", JavniUvoz: true,
		JavniURL: "https://izvor.example/letva"}}}
	uv := NoviUvoznik(sp, nil)
	uv.Izvori = []Izvor{iz}
	prije, _ := potrosnja.Posao(potrosnja.SatniKrug)

	uv.krugPoRasporedu(context.Background())

	poslije, ok := potrosnja.Posao(potrosnja.SatniKrug)
	if !ok || poslije.Pokretanja != prije.Pokretanja+1 || poslije.RadiSada != 0 {
		t.Fatalf("satni krug: prije %+v, poslije %+v", prije, poslije)
	}
	if iz.posao != potrosnja.SatniKrug || iz.korak != potrosnja.KorakUvozVodostaja || iz.izvor != "izmišljeni izvor" {
		t.Fatalf("oznake pri čitanju izvora: %+v", iz)
	}
}
