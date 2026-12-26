package service_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/razmjena"
	"gocop/internal/service"
)

// Napomena nacrta uz vodostaj (VodostajNapomena) ne mijenja već ovjerene
// akte: zapis bez nje ostaje bajt za bajt isti, a ni uz nju se ne mijenjaju
// tekst akta, kod ovjere ni potpis. Akt je izmišljen.
func TestNapomenaVodostajaNeMijenjaOvjereneAkte(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cm := 412
	kad := time.Date(2026, 12, 20, 6, 0, 0, 0, models.Zagreb)
	ovjereno := kad.Add(2 * time.Hour)
	a := models.Akt{ID: "akt-1", Sektor: "P", AreaID: 1, Broj: 3, Godina: 2026, Radnja: models.AktUspostava, Stupanj: models.PhaseRegular,
		StationID: "letva-1", StationName: "Primjerovo", Watercourse: "r. Primjerica", VodostajCm: &cm, VodostajKad: kad,
		Tendencija: models.TendencijaPorast, Vrijedi: kad.Add(time.Hour), Potpisnik: "Rukovoditelj", Status: models.AktOvjeren,
		Ovjerio: "Pero Perić", OvjerioID: "osoba-1", OvjerenoAt: &ovjereno, KljucCvora: razmjena.PublicKeyString(pub)}
	a.Potpis = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, a.PorukaPotpisa()))

	staro, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(staro, []byte("vodostaj_napomena")) {
		t.Fatalf("akt bez napomene nosi polje napomene: %s", staro)
	}
	var procitan models.Akt
	if err := json.Unmarshal(staro, &procitan); err != nil {
		t.Fatal(err)
	}
	if opet, err := json.Marshal(procitan); err != nil || !bytes.Equal(opet, staro) {
		t.Errorf("stari akt se promijenio pri čitanju i spremanju (%v):\n%s\n%s", err, staro, opet)
	}
	if service.ProvjeriPotpis(&procitan) != service.PotpisVrijedi {
		t.Error("potpis starog akta više ne vrijedi")
	}

	s := a
	s.VodostajNapomena = "Vodostaj u aktu nije potvrđen: mjerni uređaj je vjerojatno u kvaru."
	if s.Sazetak() != a.Sazetak() || s.Osnova() != a.Osnova() || !bytes.Equal(s.PorukaPotpisa(), a.PorukaPotpisa()) {
		t.Error("napomena je ušla u tekst akta, kod ovjere ili potpis")
	}
	if service.ProvjeriPotpis(&s) != service.PotpisVrijedi {
		t.Error("uz napomenu potpis ne vrijedi")
	}
}
