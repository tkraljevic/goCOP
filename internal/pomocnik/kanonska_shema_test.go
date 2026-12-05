package pomocnik

import (
	"context"
	"encoding/json"
	"testing"
)

// Shema napisana izvan reda, s razmacima, znakom < i decimalnim brojem
// dolazi modelu i u otisak abecedno, bez razmaka, bez HTML zamjena, a broj
// ostaje kako je napisan. Neispravna shema ostaje kakva jest.
func TestKanonskaShema(t *testing.T) {
	ulaz := json.RawMessage(`{ "type": "object", "properties": { "zadnji": {"type":"string", "description":"vrijeme <= sada"},
		"limit": {"type": "integer", "maximum": 1.0e3, "minimum": 1} }, "required": ["zadnji"] }`)
	want := `{"properties":{"limit":{"maximum":1.0e3,"minimum":1,"type":"integer"},` +
		`"zadnji":{"description":"vrijeme <= sada","type":"string"}},"required":["zadnji"],"type":"object"}`
	if got := string(kanonskaShema(ulaz)); got != want {
		t.Errorf("kanonska shema\n%s\nočekivano\n%s", got, want)
	}
	if got := string(kanonskaShema(json.RawMessage(`{"a":`))); got != `{"a":` {
		t.Errorf("neispravna shema promijenjena: %s", got)
	}

	// isti bajtovi idu modelu i u otisak
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{}, Zapis: &lazniZapis{}, Alati: []Alat{
		{Ime: "get_proba", Opis: "probni alat", Modul: Uvijek, SamoCita: true, Ulaz: ulaz,
			Izvedi: func(context.Context, Korisnik, json.RawMessage) (any, error) { return nil, nil }}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(s.ZaOtisak().Tools[0].Function.Parameters); got != want {
		t.Errorf("otisak dobiva shemu %s", got)
	}
	if got := string(opisiAlata([]Alat{{Ime: "get_proba", Ulaz: ulaz}})[0].Function.Parameters); got != want {
		t.Errorf("model dobiva shemu %s", got)
	}
}
