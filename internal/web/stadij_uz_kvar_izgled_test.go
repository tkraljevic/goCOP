package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/service"
)

// Okvir ručne oznake na stranici letve vidi svatko, i gost, pa mu se
// rečenica „Mjerni uređaj je u kvaru.” ne ponavlja. Tko okvira nema (na
// računalu koje kvar ne traži), njemu rečenica ostaje.
func TestRecenicaUzOkvirOznakeZaGosta(t *testing.T) {
	for _, okvir := range []bool{true, false} {
		t.Run(fmt.Sprintf("okvir %v", okvir), func(t *testing.T) {
			kv := &kvaroviZadani{}
			p := novaPostavaStadija(t, kv)
			p.oznaci(t)
			if okvir {
				od := p.sat.Add(-3 * time.Hour)
				kv.stanje = map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: od, Traje: true, Oznaka: &plato.Oznaka{ID: "o1", Od: od}}}
			} else {
				p.h.SetKvaroviMjerila(func() KvaroviMjerila { return nil })
			}
			gost := kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+p.luka.ID.String(), nil, false).Body.String()
			if strings.Contains(gost, "data-oznaka-kvara") != okvir {
				t.Errorf("gost: okvir oznake %v", !okvir)
			}
			var recenica string
			if z := vrhKvaraRe.FindStringSubmatch(gost); z != nil {
				recenica = z[1]
			}
			if want := map[bool]string{true: "", false: "Mjerni uređaj je u kvaru."}[okvir]; recenica != want {
				t.Errorf("gost: rečenica %q; treba %q", recenica, want)
			}
		})
	}
}

// Uređaj je označen u kvaru, dobrog očitanja nema, a provjera kvara ne
// radi: popis i vrh stranice letve pišu isto, „nije provjereno” i razlog.
func TestBezDobrogNeprovjerenoIsto(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{greska: errors.New("baza je zaključana")})
	p.oznaciOd(t, p.sat.Add(-6*time.Hour))
	redak := redakLetveUPopisu(zoviKao(t, p.mux, "/readings"), "Primjerska Luka")
	if !strings.Contains(redak, "data-bez-dobrog>nije provjereno</span>") || !strings.Contains(redak, "Kvar mjernog uređaja nije provjeren.") {
		t.Errorf("popis: %s", strings.Join(strings.Fields(redak), " "))
	}
	v := p.prikaz(t)
	if vrh := vrhStraniceRe.FindString(v.stranica); !strings.Contains(vrh, `badge-inactive">nije provjereno</span>`) || !strings.Contains(v.vrhKvara, "Kvar mjernog uređaja nije provjeren.") {
		t.Errorf("letva: rečenica %q, vrh %s", v.vrhKvara, strings.Join(strings.Fields(vrh), " "))
	}
}

// U A redak popisa je cijeli iz zadnjeg dobrog očitanja: i točno vrijeme u
// opisu i siva boja starog očitanja (dobro je od prije dva dana, a uređaj u
// kvaru javlja se svaki sat).
func TestRedakPopisaUAStarostDobrog(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	dobro := p.sat.Add(-50 * time.Hour)
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(dobro, 398), p.uredjajU(p.sat.Add(-time.Hour), 412)})
	p.oznaci(t)
	redak := redakLetveUPopisu(zoviKao(t, p.mux, "/readings"), "Primjerska Luka")
	if !strings.Contains(redak, "reading-stale") || !strings.Contains(redak, `title="`+dobro.In(models.Zagreb).Format("02.01.2006 15:04")+`"`) {
		t.Errorf("redak: %s", strings.Join(strings.Fields(redak), " "))
	}
}

// Excel letve uz vrijednost uređaja koja nije potvrđena ili provjerena u
// stupcu Napomena piše zašto. Word izvješće ostaje bez toga. Ispod praga
// razlog stoji samo u B, jer „nije provjereno” govori o stadiju.
func TestNapomenaExcelaUzBiC(t *testing.T) {
	b := service.StanjeOcitanja{Slucaj: service.KvarNepotvrden, Razlog: service.RazlogCekanjaRucnog}
	c := service.StanjeOcitanja{Slucaj: service.KvarNeprovjeren, Razlog: service.RazlogProvjeraNeRadi}
	a := service.StanjeOcitanja{Slucaj: service.KvarOznacen, Razlog: service.RazlogKvaraOperatera}
	for _, s := range []struct {
		ime         string
		stanje      service.StanjeOcitanja
		faza        models.DefensePhase
		biljeska    string
		excel, word string
	}{
		{"B u obrani", b, models.PhaseRegular, "", "mjerni uređaj čeka ručno očitanje", ""},
		{"B ispod praga, s bilješkom", b, models.PhaseNormal, "led uz letvu", "mjerni uređaj čeka ručno očitanje · led uz letvu", "led uz letvu"},
		{"C u obrani", c, models.PhaseRegular, "", "kvar mjernog uređaja nije provjeren", ""},
		{"C ispod praga", c, models.PhaseNormal, "led uz letvu", "led uz letvu", "led uz letvu"},
		{"A", a, models.PhaseUnknown, "", "mjerni uređaj je u kvaru", "mjerni uređaj je u kvaru"},
		{"A s bilješkom", a, models.PhaseUnknown, "led uz letvu", "mjerni uređaj je u kvaru · led uz letvu", "mjerni uređaj je u kvaru · led uz letvu"},
		{"bez kvara", service.StanjeOcitanja{}, models.PhaseRegular, "led uz letvu", "led uz letvu", "led uz letvu"},
	} {
		cm := 380
		o := models.Reading{ID: uuid.New(), MeasuredAt: time.Date(2026, 3, 10, 12, 0, 0, 0, models.Zagreb), LevelCm: &cm, Phase: s.faza,
			Note: s.biljeska, Source: models.ReadingSourceImport}
		iz := IzvjesceLetve{Station: models.Station{ID: uuid.New(), Code: "primjer", Name: "Primjerska Luka"}, Dio: izvjesceOcitanja, Ocitanja: []models.Reading{o}}
		if s.stanje.Slucaj != service.BezKvara {
			iz.KvarOcitanja = map[uuid.UUID]service.StanjeOcitanja{o.ID: s.stanje}
		}
		if got := iz.napomenaOcitanja(o); got != s.word {
			t.Errorf("%s, Word: %q; treba %q", s.ime, got, s.word)
		}
		redci := KnjigaLetve(iz, ZaglavljeIzvoza{}).Listovi[0].Redci
		var got string
		for i, redak := range redci {
			if n := len(redak); n > 0 && redak[n-1].Tekst == "Napomena" {
				got = redci[i+1][len(redci[i+1])-1].Tekst
			}
		}
		if got != s.excel {
			t.Errorf("%s, Excel: %q; treba %q", s.ime, got, s.excel)
		}
	}
}
