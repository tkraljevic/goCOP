package strogijson

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"
)

type zapis struct {
	Ime  string    `json:"ime"`
	Broj []float64 `json:"broj"`
}

func TestProcitaj(t *testing.T) {
	var z zapis
	if err := Procitaj(strings.NewReader(`{"ime":"proba","broj":[1,2.5]}`), &z); err != nil {
		t.Fatal(err)
	}
	if z.Ime != "proba" || len(z.Broj) != 2 || z.Broj[1] != 2.5 {
		t.Fatalf("pročitano %+v", z)
	}
}

func TestProcitajNePopusta(t *testing.T) {
	for ime, x := range map[string]struct{ sadrzaj, poruka string }{
		"nepoznato polje":     {`{"ime":"a","boja":1}`, "boja"},
		"prazna vrijednost":   {"{\"ime\":\"a\",\n\"broj\":[1,\nnull]}", "u 3. retku stoji prazna vrijednost"},
		"višak na kraju":      {`{"ime":"a"} {"ime":"b"}`, "stoji još nešto"},
		"prekinuta datoteka":  {`{"ime":"a"`, "neispravan JSON"},
		"zarez viška":         {`{"ime":,"broj":[1]}`, "neispravan JSON"},
		"broj umjesto teksta": {`{"ime":5}`, "neispravan JSON"},
		"prazna datoteka":     {"  \n\t ", "neispravan JSON"},
		"samo null":           {"null", "prazna vrijednost"},
		"broj na kraju":       {`{"ime":"a"} 123`, "stoji još nešto"},
		"zagrada viška":       {`{"ime":"a"}}`, ""},
		"prevelik broj":       {`{"broj":[1e999]}`, "neispravan JSON"},
		"nije broj":           {`{"broj":[NaN]}`, "neispravan JSON"},
	} {
		t.Run(ime, func(t *testing.T) {
			err := Procitaj(strings.NewReader(x.sadrzaj), &zapis{})
			if err == nil || !strings.Contains(err.Error(), x.poruka) {
				t.Fatalf("greška je %v, a treba spomenuti %q", err, x.poruka)
			}
		})
	}
}

func TestProcitajJavljaGreskuCitanja(t *testing.T) {
	disk := errors.New("disk ne odgovara")
	if err := Procitaj(iotest.ErrReader(disk), &zapis{}); !errors.Is(err, disk) {
		t.Fatalf("greška je %v", err)
	}
}
