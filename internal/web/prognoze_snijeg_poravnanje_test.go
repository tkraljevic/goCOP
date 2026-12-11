package web

import (
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Prekidač „Poravnaj zalihu prema SNOWGRID-u” ide iz obrasca u nacrt, a
// nacrt s poravnanjem pokazuje uključen prekidač; opis postavki ga navodi.
func TestPoravnanjeSnowgridaUObrascu(t *testing.T) {
	h, u := rukovateljSnijega(t, nil)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	if html := stranicaPostavki(t, h, admin); !strings.Contains(html, `id="snijeg_poravnaj" name="poravnaj" value="1">`) {
		t.Error("bez nacrta prekidač poravnanja mora biti isključen")
	}
	f := url.Values{"radnja": {"spremi"}, "ukljucen": {"1"}, "topljenje": {"3"}, "prag": {"0"}}
	posaljiSnijeg(h, f, admin)
	f.Set("poravnaj", "1")
	posaljiSnijeg(h, f, admin)
	if len(u.postavke) != 2 || u.postavke[0].PoravnajSnowgrid || !u.postavke[1].PoravnajSnowgrid {
		t.Fatalf("postavke iz obrasca: %+v", u.postavke)
	}

	nacrt := &prognoza.NacrtSnijega{Postavke: prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoravnajSnowgrid: true}}
	h, _ = rukovateljSnijega(t, nacrt)
	if html := stranicaPostavki(t, h, admin); !strings.Contains(html, `id="snijeg_poravnaj" name="poravnaj" value="1" checked`) {
		t.Error("nacrt s poravnanjem mora pokazati uključen prekidač")
	}
	if o := opisPostavkiSnijega(nacrt.Postavke); !strings.HasSuffix(o, "; zaliha se ravna prema SNOWGRID-u") {
		t.Errorf("opis %q", o)
	}
}
