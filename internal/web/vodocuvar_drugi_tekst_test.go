package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Obrazac otvoren prije nego što je na listu spremljen drugi tekst, na drugom
// računalu ili u drugoj kartici, ne prepiše taj tekst: vrati se s upisanim i
// pokaže što je na listu. Iduće spremanje vrijedi.
func TestStariObrazacNePrepisujeNoviTekst(t *testing.T) {
	for ime, radnja := range map[string]string{"spremi": "spremi", "predaj": "predaj"} {
		t.Run(ime, func(t *testing.T) {
			o := novaOkolinaDnevnika(t)
			dan := time.Date(2025, 6, 11, 0, 0, 0, 0, models.Zagreb)
			o.vod.SetSat(func() time.Time { return dan.Add(16 * time.Hour) })
			posalji := func(f url.Values) (string, url.Values, string) {
				w := o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", f)
				return ishodSpremanja(w), obrazacLista(w.Body.String()), w.Body.String()
			}
			naListu := func(zeli string) {
				t.Helper()
				if l, err := o.repo.ZaDan(t.Context(), o.vodocuvar.ID.String(), dan); err != nil || l == nil || l.Opis != zeli {
					t.Fatalf("na listu: %+v %v, želim %q", l, err, zeli)
				}
			}
			adresa := "/vodocuvar/dan?datum=" + dan.Format("2006-01-02")
			prva := obrazacLista(o.zovi(t, o.vodocuvar, http.MethodGet, adresa, nil).Body.String())
			if v, ima := prva["napisano"]; !ima || v[0] != "" {
				t.Fatalf("nov list: napisano %q", v)
			}
			druga := url.Values{}
			for k, v := range prva {
				druga[k] = v
			}
			druga.Set("opis", "obilazak rampe")
			for range 2 { // gumb pritisnut dvaput nije sukob
				if s, _, _ := posalji(druga); !strings.Contains(s, "List je spremljen") {
					t.Fatalf("prvo spremanje: %s", s)
				}
			}

			prva.Set("opis", "košnja nasipa")
			prva.Set("radnja", radnja)
			prva.Set("od", "sedam") // greška unosa ne smije zagubiti s čime je obrazac otvoren
			s, vraceno, _ := posalji(prva)
			if !strings.Contains(s, "radno vrijeme upiši") || vraceno.Get("napisano") != "" {
				t.Fatalf("krivi sat: %s, napisano %q", s, vraceno.Get("napisano"))
			}
			vraceno.Set("od", "07:00")
			vraceno.Set("radnja", radnja)
			s, vraceno, stranica := posalji(vraceno)
			if !strings.Contains(s, map[string]string{"spremi": "List nije spremljen jer", "predaj": "List nije predan ni spremljen jer"}[radnja]) || !strings.Contains(s, "ponovno "+radnja+". Što") || vraceno.Get("opis") != "košnja nasipa" {
				t.Fatalf("stari obrazac: %s, vraćeno %q", s, vraceno.Get("opis"))
			}
			pokazuje := func(sto, stranica string) {
				t.Helper()
				if !strings.Contains(stranica, "Tekst koji je sada na listu") || !strings.Contains(stranica, "obilazak rampe") {
					t.Errorf("%s: stranica ne pokazuje što je na listu", sto)
				}
			}
			pokazuje("sukob", stranica)
			vraceno.Set("od", "sedam")
			vraceno.Set("radnja", radnja)
			_, vraceno, stranica = posalji(vraceno)
			pokazuje("greška poslije sukoba", stranica)
			vraceno.Set("od", "07:00")
			naListu("obilazak rampe")

			vraceno.Set("opis", "obilazak rampe i košnja nasipa")
			vraceno.Set("radnja", radnja)
			if s, _, _ = posalji(vraceno); !strings.Contains(s, "success") {
				t.Fatalf("ponovljeno spremanje: %s", s)
			}
			naListu("obilazak rampe i košnja nasipa")
		})
	}
}
