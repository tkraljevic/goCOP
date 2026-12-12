package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gocop/internal/models"
)

// Greška upita kaže što je krivo i koji je sljedeći korak. Model je nakon
// takvih grešaka ponavljao isti poziv, pa svaka poruka nosi uputu.
func TestPorukeGresakaUpita(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())
	for _, sl := range []struct{ alat, ulaz, dio string }{
		{"get_station", `"p-ravnica"`, `nije valjan JSON objekt. Pošalji parametre kao objekt, npr. {"station": "…"}`},
		{"get_station", `[1]`, "nije valjan JSON objekt"},
		{"get_station", `{}`, "Nedostaje obavezni parametar station ("}, // s opisom parametra u zagradi
		{"get_station", `{"station":null}`, "Nedostaje obavezni parametar station"},
		{"get_station", `{"station":"  "}`, "Nedostaje obavezni parametar station"},
		{"get_station", `{"station":5}`, "Parametar station mora biti tekst, a ne broj. Pozovi ponovno"},
		{"list_stations", `{"only_with_readings":"da"}`, "Parametar only_with_readings mora biti true ili false, a ne tekst"},
		{"get_station", `{"station":"Miholjac"}`, "Nađi je alatom list_stations (query: dio imena)"},
		{"get_readings", `{"station":"p-ravnica","from":"2026-03-10","to":"2026-03-01"}`, "Pozovi ponovno s from prije to."},
		{"get_readings", `{"station":"p-ravnica","from":"jučer"}`, "Pozovi ponovno s vremenom u tom obliku."},
		{"get_readings", `{"station":"p-ravnica","from":"2026-01-01","to":"2026-03-01"}`, "Podijeli ga u više poziva"},
		{"nema_ga", `{}`, "nema_ga"},
	} {
		_, err := s.Pozovi(context.Background(), k, sl.alat, json.RawMessage(sl.ulaz), "test")
		var u *GreskaUpita
		if !errors.As(err, &u) || !strings.Contains(err.Error(), sl.dio) {
			t.Errorf("%s %s: %v; želim grešku upita s %q", sl.alat, sl.ulaz, err, sl.dio)
		}
	}
	// sentineli ostaju za errors.Is
	if _, err := s.Pozovi(context.Background(), k, "get_station", json.RawMessage(`{"station":"Miholjac"}`), "test"); !errors.Is(err, ErrNemaLetve) {
		t.Errorf("nepoznata letva: %v", err)
	}
	if _, err := s.Pozovi(context.Background(), k, "nema_ga", nil, "test"); !errors.Is(err, ErrNepoznatAlat) {
		t.Errorf("nepoznat alat: %v", err)
	}
}

// Greška koja nije do upita kaže da poziv ne treba ponavljati. Izvorna
// greška ne ide modelu, ali ostaje za errors.Is i u zapisu poziva.
func TestGreskaRacunala(t *testing.T) {
	err := porukaGreske("get_x", errIzmisljena)
	if !errors.Is(err, errIzmisljena) || !strings.Contains(err.Error(), "Alat get_x nije uspio") ||
		!strings.Contains(err.Error(), "ne ponavljaj poziv") || strings.Contains(err.Error(), errIzmisljena.Error()) {
		t.Errorf("greška računala: %v", err)
	}
	if z := tekstZapisa(err); !strings.HasPrefix(z, err.Error()) || !strings.HasSuffix(z, " Uzrok: "+errIzmisljena.Error()) {
		t.Errorf("zapis greške računala: %q", z)
	}
	if z := tekstZapisa(ErrNemaLetve); z != ErrNemaLetve.Error() {
		t.Errorf("zapis ostale greške: %q", z)
	}
	upit := upitaZbog(ErrNemaLetve, "Letve nema.")
	if porukaGreske("get_x", upit) != upit || porukaGreske("get_x", nil) != nil {
		t.Error("greška upita i nil prolaze kakvi jesu")
	}
	if !errors.Is(upit, ErrNemaLetve) || upita("a %d", 1).Error() != "a 1" {
		t.Errorf("greška upita: %v", upit)
	}
}

// Kad podatka nema, model dobiva razlog kakav jest, a pravi kvar i dalje
// ide kao greška računala bez izvorne greške
func TestNemaPodatakaNijeKvar(t *testing.T) {
	nema := NemaPodataka("Profila nema: treba barem %d letve.", 2)
	if porukaGreske("get_x", nema) != nema {
		t.Fatalf("nema podataka promijenjeno u %v", porukaGreske("get_x", nema))
	}
	if g := nema.Error(); !strings.HasPrefix(g, "Profila nema: treba barem 2 letve.") ||
		!strings.Contains(g, "Ne ponavljaj poziv") || strings.Contains(g, "greške na ovom računalu") {
		t.Errorf("poruka: %q", g)
	}
	kvar := porukaGreske("get_x", errIzmisljena)
	if !strings.Contains(kvar.Error(), "greške na ovom računalu") || strings.Contains(kvar.Error(), errIzmisljena.Error()) {
		t.Errorf("kvar: %v", kvar)
	}
}

// Vrste vrijednosti riječima, za poruku o krivom parametru
func TestVrstePorukeUlaza(t *testing.T) {
	var p *string
	for v, ocekivano := range map[reflect.Type]string{
		reflect.TypeOf(""): "tekst", reflect.TypeOf(p): "tekst", reflect.TypeOf(1.5): "broj", reflect.TypeOf(true): "true ili false",
		reflect.TypeOf([]string{}): "popis", reflect.TypeOf(struct{}{}): "objekt", nil: "druge vrste",
	} {
		if r := vrstaVrijednosti(v); r != ocekivano {
			t.Errorf("%v: %q, želim %q", v, r, ocekivano)
		}
	}
	for v, ocekivano := range map[string]string{"string": "tekst", "number": "broj", "number 1.5": "broj",
		"bool": "true ili false", "array": "popis", "object": "objekt"} {
		if r := vrstaJSON(v); r != ocekivano {
			t.Errorf("%s: %q, želim %q", v, r, ocekivano)
		}
	}
	if err := porukaUlaza("get_x", errIzmisljena); !strings.Contains(err.Error(), "Ulaz alata get_x nije valjan JSON objekt") {
		t.Errorf("poruka ulaza: %v", err)
	}
	if p := primjerUlaza(shemaUlaza{}); p != "{}" {
		t.Errorf("primjer bez obaveznih: %s", p)
	}
	broj := shemaUlaza{Properties: map[string]parametar{"value": {Type: "number"}}, Required: []string{"value"}}
	if p := primjerUlaza(broj); p != `{"value": …}` {
		t.Errorf("primjer s brojem: %s", p)
	}
	for v, prazan := range map[string]bool{``: true, `null`: true, `"  "`: true, `""`: true, `0`: false, `"a"`: false, `false`: false} {
		if prazanParametar(json.RawMessage(v)) != prazan {
			t.Errorf("%q: prazan %v", v, !prazan)
		}
	}
}

// Prazan popis nije greška: ima napomenu da se isti upit ne ponavlja, a
// popis s pogocima je nema
func TestNapomenaPraznogPopisa(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())
	prazan := pozovi[OdgovorLetava](t, s, k, "list_stations", `{"query":"nema-takve-letve"}`)
	if prazan.Total != 0 || !strings.HasPrefix(prazan.Note, "Nema pogodaka za ovaj upit. Isti upit ne ponavljaj; skrati ime") {
		t.Errorf("prazan popis: %d, %q", prazan.Total, prazan.Note)
	}
	if puni := pozovi[OdgovorLetava](t, s, k, "list_stations", `{"query":"ravnica"}`); puni.Total == 0 || puni.Note != "" {
		t.Errorf("popis s pogocima: %d, %q", puni.Total, puni.Note)
	}
	if n := napomenaPraznog(0, "probaj drugo"); n != "Nema pogodaka za ovaj upit. Isti upit ne ponavljaj; probaj drugo ili reci korisniku da nema podataka." {
		t.Errorf("napomena: %q", n)
	}
}

// Vanjski MCP klijent dobiva isti tekst greške kao Letvica, uz IsError
func TestMCPPorukaGreske(t *testing.T) {
	m := novaMCPOkolina(t, lazneVidljivosti{v: models.Visibility{}}, nil)
	k := izmisljeni("aanic", vodocuvar())
	m.korisnik = &k
	cs, err := m.spoji(t)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	for alat, sl := range map[string]struct {
		ulaz   map[string]any
		poruka string
	}{
		"calculate":        {map[string]any{"expression": 1}, "Parametar expression mora biti tekst, a ne broj. Pozovi ponovno s ispravnim parametrom."},
		"search_knowledge": {map[string]any{}, "Nedostaje obavezni parametar query"},
	} {
		r, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: alat, Arguments: sl.ulaz})
		if err != nil || !r.IsError || !strings.HasPrefix(tekst(t, r), sl.poruka) {
			t.Errorf("%s: %+v, %v", alat, r, err)
		}
	}
}
