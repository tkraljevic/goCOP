package web

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/service"
)

// Rubni slučajevi stadija uz kvar mjernog uređaja na naslovnoj, popisu i
// stranici letve. Pragovi Primjerske Luke su 300, 350 i 400 cm; letva i
// brojke su izmišljene.

// uBSvuda provjerava da naslovna, kartica područja, popis i vrh stranice
// letve pokazuju isti stadij.
func uBSvuda(t *testing.T, p *postavaStadija, want string) {
	t.Helper()
	v := p.prikaz(t)
	for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
		if r == nil || r.Oznaka == nil || r.Oznaka.Tekst != want || !r.Hitno {
			t.Errorf("%s: %+v; treba %q", ime, r, want)
		}
	}
	if v.popis != want || v.vrh != want {
		t.Errorf("popis %q, vrh %q; treba %q", v.popis, v.vrh, want)
	}
}

// Letva je bila samo u pripremnom stanju (345 cm), a uređaj je stao na 120
// cm: pripremno stanje ostaje.
func TestUBSamoPripremnoStanje(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	dobro := p.sat.Add(-9 * time.Hour)
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(dobro, 345), p.uredjajU(p.sat.Add(-2*time.Hour), 120), p.uredjajU(p.sat.Add(-time.Hour), 120)})
	kv.stanje = p.zaglavljena()
	uBSvuda(t, p, "Pripremno stanje (iz očitanja "+satDobrog(dobro, time.Now())+", 345 cm) · nije potvrđeno")
}

// Kad su zadnje i zadnje dobro očitanje u istom stadiju, stadij je iz
// zadnjeg, bez „iz očitanja”.
func TestUBIstiStadijIzZadnjeg(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(p.sat.Add(-9*time.Hour), 398), p.uredjajU(p.sat.Add(-2*time.Hour), 396), p.uredjajU(p.sat.Add(-time.Hour), 396)})
	kv.stanje = p.zaglavljena()
	uBSvuda(t, p, "Redovna obrana · nije potvrđeno")
}

// Kad je uređaj u B, a letva u 14 dana nije bila iznad praga, stadija nema.
func TestUBIspodPragaBezStadija(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(p.sat.Add(-9*time.Hour), 210), p.uredjajU(p.sat.Add(-2*time.Hour), 120), p.uredjajU(p.sat.Add(-time.Hour), 120)})
	kv.stanje = p.zaglavljena()
	if v := p.prikaz(t); v.naslovna != nil || v.popis != "" || v.vrh != "" {
		t.Errorf("naslovna %+v, popis %q, vrh %q", v.naslovna, v.popis, v.vrh)
	}
}

// Letva čeka ručno očitanje poslije ispada, a prije ispada je uređaj bio u
// kvaru na 412 cm. Zadnje dobro je ono prije kvara (355 cm), a ne vrijednost
// iz kvara.
func TestCekaRucnoPoslijeRanijegKvara(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	dobro := p.sat.Add(-30 * time.Hour)
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(dobro, 355), p.uredjajU(p.sat.Add(-20*time.Hour), 412), p.uredjajU(p.sat.Add(-time.Hour), 120)})
	kv.prestali = map[string][]plato.Kvar{p.luka.Code: {{Vrsta: plato.Zaglavljen, Od: p.sat.Add(-21 * time.Hour), Do: p.sat.Add(-19 * time.Hour), Cm: 412}}}
	p.cekaRucno(kv)
	uBSvuda(t, p, "Redovna obrana (iz očitanja "+satDobrog(dobro, time.Now())+", 355 cm) · nije potvrđeno")
}

// U A redak popisa nema ni strelicu kretanja ni protok, jer su oboje od
// uređaja u kvaru, i kad zadnjeg dobrog nema.
func TestRedakUABezTrendaIProtoka(t *testing.T) {
	sad := time.Date(2026, 3, 10, 12, 0, 0, 0, models.Zagreb)
	ocitanje := func(prije time.Duration, cm int) *models.Reading {
		return &models.Reading{ID: uuid.New(), MeasuredAt: sad.Add(-prije), LevelCm: &cm, Source: models.ReadingSourceImport}
	}
	g := models.GaugeSummary{StationID: "l1", Sifra: "primjer", Name: "Primjerska Luka", Phase: models.PhaseEmergency,
		Latest: ocitanje(time.Hour, 415), Previous: ocitanje(2*time.Hour, 380)}
	protok := ProtokLetve{Q: "1.234"}
	if r := redakOcitanja(g, protok, ZnakLetve{}, sad); r.Trend == "" || !strings.Contains(r.Opis, "1.234 m³/s") {
		t.Fatalf("bez kvara redak ima strelicu i protok: %q, %q", r.Trend, r.Opis)
	}
	g.Kvar = &models.StadijUzKvar{Oznacen: true, Razlog: service.RazlogKvaraOperatera, Faza: models.PhaseRegular, Dobro: ocitanje(5*time.Hour, 398)}
	if r := redakOcitanja(g, protok, ZnakLetve{}, sad); r.Trend != "" || strings.Contains(r.Opis, "m³/s") || r.Vrijed != "398 cm" || r.Kad != "07:00" {
		t.Errorf("A sa zadnjim dobrim: %+v", r)
	}
	g.Kvar = &models.StadijUzKvar{Oznacen: true, Razlog: service.RazlogKvaraOperatera, Faza: models.PhaseUnknown}
	if r := redakOcitanja(g, protok, ZnakLetve{}, sad); strings.Contains(r.Opis, "m³/s") || r.Vrijed != "—" || r.BezDobrog == "" {
		t.Errorf("A bez dobrog: %+v", r)
	}
}

// Kad najnoviji upis nema vodostaj, na vrhu stranice ostaje zadnji vodostaj
// koji diže stadij; procjena poslije njega se preskače.
func TestUpisBezVodostajaPreskaceProcjenu(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	procjena := p.rucnoU(p.sat.Add(-time.Hour), 340)
	procjena.VrstaBiljeske = models.BiljeskaProcjena
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(p.sat.Add(-3*time.Hour), 412), procjena})
	p.upisiBezVodostaja(t, temperatura)
	v := p.prikaz(t)
	if v.vrh != "Izvanredna obrana" || v.popis != "Izvanredna obrana" || !strings.Contains(vrhStraniceRe.FindString(v.stranica), "412 cm") {
		t.Errorf("popis %q, vrh %q: %s", v.popis, v.vrh, vrhStraniceRe.FindString(v.stranica))
	}
}
