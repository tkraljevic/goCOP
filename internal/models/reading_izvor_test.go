package models

import "testing"

// Natpis izvora očitanja: poznati izvori imaju riječ, domaći upis nijednu,
// a nepoznati izvor ostaje kakav je
func TestOriginLabel(t *testing.T) {
	for izvor, natpis := range map[string]string{
		ReadingOriginBP16:     "evidencija VGI Baranja",
		ReadingOriginArchive:  "arhiva",
		ReadingOriginPomocnik: "pomoćnik preko MCP-a",
		ReadingOriginGoCOP:    "",
		"":                    "",
		"IZMISLJENI_IZVOR":    "IZMISLJENI_IZVOR",
	} {
		if got := (Reading{Origin: izvor}).OriginLabel(); got != natpis {
			t.Errorf("%q: %q, treba %q", izvor, got, natpis)
		}
	}
}
