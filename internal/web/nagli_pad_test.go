package web

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/pomocnik"
	"gocop/internal/service"
)

// padLuke je Primjerska Luka u izvanrednoj obrani (412 cm) čiji uređaj prije
// 4 sata padne na 20 cm, običnu nisku vodu, i dalje šalje 20 cm.
func padLuke(t *testing.T) (*postavaStadija, *kvaroviZadani) {
	t.Helper()
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	rds := []models.Reading{p.uredjajU(p.sat.Add(-6*time.Hour), 410), p.uredjajU(p.sat.Add(-5*time.Hour), 412)}
	for h := 4; h >= 0; h-- {
		rds = append(rds, p.uredjajU(p.sat.Add(-time.Duration(h)*time.Hour), 20))
	}
	p.zamijeniOcitanja(t, rds)
	p.zadnje = rds[len(rds)-1]
	kv.padovi = map[string][]plato.Pad{p.luka.Code: {{Od: p.sat.Add(-4 * time.Hour), Do: p.sat, Prije: 412, Cm: 20, Traje: true}}}
	return p, kv
}

// nepotvrdenaIzvanredna: značka stadija iz zadnjeg očitanja prije pada.
func nepotvrdenaIzvanredna(znacka string) bool {
	return strings.HasPrefix(znacka, "Izvanredna obrana (iz očitanja ") && strings.HasSuffix(znacka, ", 412 cm) · nije potvrđeno")
}

// Nagli pad koji ništa ne potvrđuje ne skida stadij: letva ostaje na
// Naslovnoj i na vrhu popisa u izvanrednoj obrani, s razlogom, a stranica
// letve, dokumenti i pomoćnik kažu isto. Prije je s Naslovne nestala.
func TestNagliPadNeSkidaStadij(t *testing.T) {
	p, _ := padLuke(t)
	v := p.prikaz(t)
	for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
		if r == nil || r.Oznaka == nil || !nepotvrdenaIzvanredna(r.Oznaka.Tekst) ||
			r.Vrijednost != "20 cm" || !strings.HasSuffix(r.Sporedno, " · "+service.RazlogNaglogPada) {
			t.Errorf("%s: %+v", ime, r)
		}
	}
	if !nepotvrdenaIzvanredna(v.popis) {
		t.Errorf("popis %q", v.popis)
	}
	if !strings.HasPrefix(v.vrh, "Izvanredna obrana") || !strings.Contains(v.vrhKvara, "nagli pad vodostaja") {
		t.Errorf("stranica letve: vrh %q, rečenica %q", v.vrh, v.vrhKvara)
	}
	if v.dokument != (service.StanjeOcitanja{Slucaj: service.KvarNepotvrden, Razlog: service.RazlogNaglogPada}) {
		t.Errorf("dokumenti %+v", v.dokument)
	}
	var st pomocnik.LetvaJa
	zoviAlat(t, p.izvoriAlata(p.prov), "get_station", `{"station":"primjerska-luka"}`, &st)
	if st.VsThresholds == nil || !strings.Contains(st.VsThresholds.ThresholdNote, "nagli pad") {
		t.Errorf("get_station %+v", st.VsThresholds)
	}
}

// Kad operater uređaj označi u kvaru, vrijedi zadnje dobro bez „nije
// potvrđeno”; kad ručno očitanje potvrdi nisku vodu, letva nije u obrani.
func TestNagliPadOznakaIRucno(t *testing.T) {
	p, _ := padLuke(t)
	p.oznaciOd(t, p.sat.Add(-4*time.Hour))
	if r := p.prikaz(t).naslovna; r == nil || r.Vrijednost != "412 cm" || r.Oznaka == nil || r.Oznaka.Tekst != "Izvanredna obrana" {
		t.Errorf("uz oznaku kvara %+v", r)
	}
	p, kv := padLuke(t)
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(p.sat.Add(-5*time.Hour), 412), p.uredjajU(p.sat.Add(-4*time.Hour), 20),
		p.rucnoU(p.sat.Add(-2*time.Hour), 22), p.uredjajU(p.sat, 20)})
	kv.padovi[p.luka.Code][0].Traje, kv.padovi[p.luka.Code][0].Do = false, p.sat.Add(-3*time.Hour)
	if v := p.prikaz(t); v.naslovna != nil || v.popis != "" || v.dokument.Slucaj != service.BezKvara {
		t.Errorf("ručno potvrdilo pad: %+v, popis %q, dokument %+v", v.naslovna, v.popis, v.dokument)
	}
}
