package pomocnik

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Letva se nalazi i bez države u zagradi i bez dijakritika, a kad imenu
// odgovara više letava, greška ih nabraja sa šiframa.
func TestLetvaPoImenu(t *testing.T) {
	letva := func(sifra, ime string) models.Station {
		return models.Station{ID: uuid.New(), Code: sifra, Name: ime}
	}
	iz := IzvoriOcitanja{Letve: lazneLetve{postaje: []models.Station{
		letva("p-gornja", "Gornja Ravnica (Mađarska)"),
		letva("p-cesma", "Česma"),
		letva("p-dvoje-1", "Brod"),
		letva("p-dvoje-2", "Brod (Ugarska)"),
		letva("p-djurdj", "Đurđevac"),
	}}}
	for ime, sifra := range map[string]string{
		"Gornja Ravnica (Mađarska)":  "p-gornja",
		"gornja ravnica":             "p-gornja",
		"Gornja  Ravnica (Madarska)": "p-gornja",
		"Cesma":                      "p-cesma",
		"ČESMA":                      "p-cesma",
		"Durdevac":                   "p-djurdj",
		"Brod":                       "p-dvoje-1", // točno ime ima prednost
	} {
		st, err := iz.letvaPoImenu(context.Background(), ime)
		if err != nil || st.Code != sifra {
			t.Errorf("%q: %+v, %v; želi %s", ime, st, err, sifra)
		}
	}
	if _, err := iz.letvaPoImenu(context.Background(), "brod (ugarska) "); err != nil {
		t.Errorf("točno ime bez obzira na slova: %v", err)
	}
	_, err := iz.letvaPoImenu(context.Background(), "Bród")
	if err == nil || !strings.Contains(err.Error(), "Brod (šifra p-dvoje-1)") || !strings.Contains(err.Error(), "p-dvoje-2") {
		t.Errorf("više letava: %v", err)
	}
	for _, ime := range []string{"Ravnica", "Mađarska", "()"} {
		if _, err := iz.letvaPoImenu(context.Background(), ime); !errors.Is(err, ErrNemaLetve) {
			t.Errorf("%q: %v", ime, err)
		}
	}
}

func TestKljucImena(t *testing.T) {
	for ime, want := range map[string]string{
		"Mohács":          "mohacs",
		"Bezdan (Srbija)": "bezdan",
		" Đakovo  Grad ":  "dakovo grad",
		"(Srbija)":        "(srbija)",
		"Dunaföldvár":     "dunafoldvar",
	} {
		if got := kljucImena(ime); got != want {
			t.Errorf("kljucImena(%q) = %q; želi %q", ime, got, want)
		}
	}
}
