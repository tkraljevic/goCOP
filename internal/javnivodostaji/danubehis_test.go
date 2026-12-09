package javnivodostaji

import (
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const danubeHISUzorak = `<tbody>
          <tr class="odd first">
                  <td class="views-field views-field-time" >
            2026-09-30 08:00          </td>
                  <td class="views-field views-field-value views-align-right" >
            -37          </td>
                  <td class="views-field views-field-unit" >
            cm          </td>
                  <td class="views-field views-field-description" >
            Current water level          </td>
              </tr>
          <tr class="even">
                  <td class="views-field views-field-time" >
            2026-09-30 07:00          </td>
                  <td class="views-field views-field-value views-align-right" >
            -36          </td>
                  <td class="views-field views-field-unit" >
            cm          </td>
                  <td class="views-field views-field-description" >
            Current water level          </td>
              </tr>
          <tr class="odd">
                  <td class="views-field views-field-time" >
            2026-09-30 07:00          </td>
                  <td class="views-field views-field-value views-align-right" >
            590          </td>
                  <td class="views-field views-field-unit" >
            m³/s          </td>
                  <td class="views-field views-field-description" >
            Current river discharge          </td>
              </tr>
</tbody>`

func TestCitajDanubeHIS(t *testing.T) {
	redci, err := CitajDanubeHIS(danubeHISUzorak)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 2 {
		t.Fatalf("očekivana 2 vodostaja (protok se preskače), dobiveno %d", len(redci))
	}
	// 8 h po bečkom (ljetnom) vremenu je 6 h UTC; najstarije prvo
	if want := time.Date(2026, 9, 30, 5, 0, 0, 0, time.UTC); !redci[0].Kad.Equal(want) || *redci[0].LevelCm != -36 {
		t.Fatalf("prvi redak %v %d", redci[0].Kad, *redci[0].LevelCm)
	}
	if want := time.Date(2026, 9, 30, 6, 0, 0, 0, time.UTC); !redci[1].Kad.Equal(want) || *redci[1].LevelCm != -37 {
		t.Fatalf("drugi redak %v %d", redci[1].Kad, *redci[1].LevelCm)
	}
}

func TestPostajaDanubeHISIzAdrese(t *testing.T) {
	if g := PostajaDanubeHISIzAdrese("https://www.danubehis.org/results/HU442522_HYDRO/h"); g != "HU442522_HYDRO" {
		t.Fatalf("dobiveno %q", g)
	}
	if PostajaDanubeHISIzAdrese("https://www.vizugy.hu/?AllomasVOA=x") != "" {
		t.Fatal("vizugy nije DanubeHIS")
	}
	if AdresaDanubeHIS("hu442522_hydro") != "https://www.danubehis.org/results/HU442522_HYDRO/h" {
		t.Fatal(AdresaDanubeHIS("hu442522_hydro"))
	}
}

// Redci stranice protoka u obliku kakav danubehis.org daje uz upit
// ?symbol[Q]=Q (12. 2026.), s izmišljenim brojevima i datumom
const danubeHISProtokUzorak = `<tbody>
          <tr class="odd first">
                  <td class="views-field views-field-time" >
            2026-09-30 08:00          </td>
                  <td class="views-field views-field-value views-align-right" >
            612.4          </td>
                  <td class="views-field views-field-unit" >
            m³/s          </td>
                  <td class="views-field views-field-description" >
            Current river discharge          </td>
              </tr>
          <tr class="even">
                  <td class="views-field views-field-time" >
            2026-09-30 07:00          </td>
                  <td class="views-field views-field-value views-align-right" >
            598.1          </td>
                  <td class="views-field views-field-unit" >
            m³/s          </td>
                  <td class="views-field views-field-description" >
            Current river discharge          </td>
              </tr>
</tbody>`

// Protok se čita s iste stranice uz upit ?symbol[Q]=Q i upisuje uz vodostaj
// istog sata. Kad stranica protoka ne odgovori ili nema tablice, vodostaji
// i dalje stižu, a dnevnik to javi jednom po postaji.
func TestDanubeHISVodostajIProtok(t *testing.T) {
	stranica := danubeHISProtokUzorak
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/results/SK1234_HYDRO/h":
			_, _ = w.Write([]byte(danubeHISUzorak))
		case r.URL.Path == "/results/SK1234_HYDRO" && r.URL.Query().Get("symbol[Q]") == "Q" && stranica != "":
			_, _ = w.Write([]byte(stranica))
		default:
			http.Error(w, "nema", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	var dnevnik strings.Builder
	log.SetOutput(&dnevnik)
	defer log.SetOutput(os.Stderr)
	bezProtoka.Delete("SK1234_HYDRO")

	d := DanubeHIS{Client: &Client{HTTP: srv.Client()}, Base: srv.URL}
	adresa := "https://www.danubehis.org/results/SK1234_HYDRO"
	redci, err := d.Ocitanja(context.Background(), adresa)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 2 || *redci[0].FlowM3s != 598.1 || *redci[1].FlowM3s != 612.4 ||
		redci[1].FlowMetoda != "KRIVULJA" || !strings.Contains(redci[1].FlowBiljeska, "danubehis.org") {
		t.Fatalf("redci %+v", redci)
	}
	if dnevnik.Len() != 0 {
		t.Errorf("s protokom dnevnik šuti: %q", dnevnik.String())
	}

	stranica = "<tbody></tbody>"
	for range 2 {
		if redci, err = d.Ocitanja(context.Background(), adresa); err != nil || len(redci) != 2 || redci[1].FlowM3s != nil {
			t.Fatalf("bez protoka: %+v (%v)", redci, err)
		}
	}
	if n := strings.Count(dnevnik.String(), "SK1234_HYDRO: vodostaj preuzet bez protoka"); n != 1 {
		t.Errorf("dnevnik jednom, a ne %d puta: %q", n, dnevnik.String())
	}
	bezProtoka.Delete("SK1234_HYDRO")
	stranica = ""
	if redci, err = d.Ocitanja(context.Background(), adresa); err != nil || len(redci) != 2 || redci[1].FlowM3s != nil {
		t.Fatalf("stranica protoka pada: %+v (%v)", redci, err)
	}
	if !strings.Contains(dnevnik.String(), "stranica protoka se ne javlja") {
		t.Errorf("dnevnik %q", dnevnik.String())
	}
	if AdresaDanubeHISProtok("sk1234_hydro") != "https://www.danubehis.org/results/SK1234_HYDRO?symbol%5BQ%5D=Q" {
		t.Fatal(AdresaDanubeHISProtok("sk1234_hydro"))
	}
}

// Protok iznad 1.000 m³/s s razdjelnikom tisućica (zarez ili razmak) čita
// se cijeli (izmišljeni brojevi).
func TestDanubeHISProtokIznadTisucu(t *testing.T) {
	html := strings.NewReplacer("612.4", "1,612.4", "598.1", "12"+"\u00a0"+"598").Replace(danubeHISProtokUzorak)
	q := CitajDanubeHISProtok(html)
	if len(q) != 2 {
		t.Fatalf("protoci %v", q)
	}
	for _, v := range q {
		if v != 1612.4 && v != 12598 {
			t.Errorf("protok %v", v)
		}
	}
}
