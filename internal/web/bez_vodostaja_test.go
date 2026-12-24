package web

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Upis bez vodostaja (samo temperatura vode ili led) ne mijenja stadij
// letve. Letve i brojevi su izmišljeni.

var novijiUpisRe = regexp.MustCompile(`data-noviji-upis>([^<]*)<`)

// upisiBezVodostaja upisuje ručno očitanje Primjerske Luke od prije 5
// minuta bez vodostaja; dopuni mu daje ono što je upisano.
func (p *postavaStadija) upisiBezVodostaja(t *testing.T, dopuni func(*models.Reading)) models.Reading {
	t.Helper()
	o := models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sad.Add(-5 * time.Minute),
		Source: models.ReadingSourceManual, Observer: "Ivo Ivić"}
	dopuni(&o)
	if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{o}); err != nil {
		t.Fatal(err)
	}
	return o
}

func temperatura(o *models.Reading) { t := 4.5; o.TempC = &t }
func ledostaj(o *models.Reading)    { o.Led = models.LedLedostaj }

// Letva je u izvanrednoj obrani (412 cm), a operater upiše samo temperaturu
// vode ili samo led: stadij i vodostaj ostaju na naslovnoj, popisu i vrhu
// stranice letve, a uz njih piše i noviji upis.
func TestUpisBezVodostajaNeMiceStadij(t *testing.T) {
	for _, tc := range []struct {
		ime    string
		dopuni func(*models.Reading)
		uz     string
	}{
		{"temperatura vode", temperatura, "bez vodostaja: temperatura vode 4,5 °C"},
		{"led", ledostaj, "bez vodostaja: ledostaj"},
	} {
		t.Run(tc.ime, func(t *testing.T) {
			p := novaPostavaStadija(t, &kvaroviZadani{})
			o := p.upisiBezVodostaja(t, tc.dopuni)
			v := p.prikaz(t)
			for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
				if r == nil || r.Vrijednost != "412 cm" || r.Oznaka == nil || r.Oznaka.Tekst != "Izvanredna obrana" {
					t.Errorf("%s: %+v", ime, r)
				}
			}
			if v.popis != "Izvanredna obrana" || v.vrh != "Izvanredna obrana" || !strings.Contains(vrhStraniceRe.FindString(v.stranica), "412 cm") {
				t.Errorf("popis %q, vrh %q", v.popis, v.vrh)
			}
			uz := "noviji upis " + kadOcitano(o.MeasuredAt, time.Now()) + " " + tc.uz
			if redak := redakLetveUPopisu(zoviKao(t, p.mux, "/readings"), "Primjerska Luka"); !strings.Contains(redak, " · "+uz) || !strings.Contains(redak, ">412 cm<") {
				t.Errorf("redak popisa bez %q: %s", uz, strings.Join(strings.Fields(redak), " "))
			}
			if z := novijiUpisRe.FindStringSubmatch(v.stranica); z == nil || z[1] != velikoSlovo(uz)+"." {
				t.Errorf("stranica letve: %q; treba %q", z, velikoSlovo(uz)+".")
			}
		})
	}
}

// Isto kad je uređaj u kvaru: zadnje dobro je 398 cm, uređaj javlja 120 cm i
// čeka ručno očitanje, a operater upiše samo temperaturu. Stadij ostaje iz
// zadnjeg dobrog, „nije potvrđeno”.
func TestUpisBezVodostajaUzKvar(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	p.spustena(t)
	p.cekaRucno(kv)
	p.upisiBezVodostaja(t, temperatura)
	v := p.prikaz(t)
	want := "Redovna obrana (iz očitanja " + satDobrog(p.sat.Add(-3*time.Hour), time.Now()) + ", 398 cm) · nije potvrđeno"
	if v.naslovna == nil || v.naslovna.Oznaka == nil || v.naslovna.Oznaka.Tekst != want || v.naslovna.Vrijednost != "120 cm" {
		t.Errorf("naslovna: %+v", v.naslovna)
	}
	if v.popis != want || v.vrh != want {
		t.Errorf("popis %q, vrh %q; treba %q", v.popis, v.vrh, want)
	}
}

// Letva koja u 14 dana prije upisa nije bila iznad praga ostaje kakva je
// bila: „nije očitan”, bez stadija i bez rečenice o novijem upisu.
func TestUpisBezVodostajaIzvanObrane(t *testing.T) {
	for ime, ocitanja := range map[string]func(p *postavaStadija) []models.Reading{
		"ispod praga": func(p *postavaStadija) []models.Reading {
			return []models.Reading{p.uredjajU(p.sat.Add(-time.Hour), 120)}
		},
		"iznad praga prije 15 dana": func(p *postavaStadija) []models.Reading {
			return []models.Reading{p.uredjajU(p.sat.Add(-15*24*time.Hour), 412)}
		},
	} {
		t.Run(ime, func(t *testing.T) {
			p := novaPostavaStadija(t, &kvaroviZadani{})
			p.zamijeniOcitanja(t, ocitanja(p))
			p.upisiBezVodostaja(t, temperatura)
			v := p.prikaz(t)
			if v.naslovna != nil || v.popis != "" || v.vrh != "" || strings.Contains(v.stranica, "data-noviji-upis") ||
				!strings.Contains(vrhStraniceRe.FindString(v.stranica), "nije očitan") {
				t.Errorf("naslovna %+v, popis %q, vrh %q", v.naslovna, v.popis, v.vrh)
			}
			if redak := redakLetveUPopisu(zoviKao(t, p.mux, "/readings"), "Primjerska Luka"); !strings.Contains(redak, ">nije očitan<") || strings.Contains(redak, "noviji upis") {
				t.Errorf("redak popisa: %s", strings.Join(strings.Fields(redak), " "))
			}
		})
	}
}

// Rečenica o novijem upisu nabraja sve što je upisano, a upis bez ijedne
// veličine kaže samo da vodostaja nema.
func TestNovijiUpis(t *testing.T) {
	sad := time.Date(2026, 3, 10, 14, 0, 0, 0, models.Zagreb)
	temp, q := 4.5, 1234.0
	o := models.Reading{MeasuredAt: sad.Add(-2 * time.Hour)}
	if got := novijiUpis(&o, sad); got != "noviji upis 12:00 bez vodostaja" {
		t.Errorf("prazan upis: %q", got)
	}
	o.TempC, o.FlowM3s, o.Led = &temp, &q, models.LedLedostaj
	if got := novijiUpis(&o, sad); got != "noviji upis 12:00 bez vodostaja: temperatura vode 4,5 °C, protok 1.234 m³/s, ledostaj" {
		t.Errorf("puni upis: %q", got)
	}
	if got := novijiUpis(nil, sad); got != "" {
		t.Errorf("bez upisa: %q", got)
	}
}
