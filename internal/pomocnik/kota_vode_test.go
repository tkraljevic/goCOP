package pomocnik

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// jezerce je izmišljena akumulacija; bez nule vodi samo kotu
func (o *okolinaRegistara) jezerce(t *testing.T, sifra string, nula *float64) *models.Station {
	t.Helper()
	return o.postaja(t, repository.NewStationRepository(o.baza, o.knjiga), models.Station{Code: sifra, Name: "Jezerce " + sifra, Watercourse: "Brdska",
		AkumulacijaRetencija: true, ZeroDatum: nula})
}

// Poruka čuvara jezera ima kotu vode: alat je upiše kao kotu, a u prijedlogu
// pokaže vodostaj na letvi. Kriva jedinica se odbije, a isto očitanje poslano drugi
// put u centimetrima ne upisuje se ponovno.
func TestRecordManualReadingsKotaVode(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisRucnih(t, nil)
	k := upisniKorisnik(korisnik("admin", true))
	jutro := time.Now().Truncate(time.Minute).Add(-3 * time.Hour)
	sNulom := o.jezerce(t, "p-jezerce", new(210.0))
	bezNule := o.jezerce(t, "p-jezerce-2", nil)

	ulaz := func(sifra, vrijednost string) string {
		return fmt.Sprintf(`{"station":%q,"readings":[{"at":%q,%s}]}`, sifra, uVrijeme(jutro), vrijednost)
	}
	for _, x := range []struct {
		sifra, vrijednost string
		cm                int
	}{{"p-jezerce", `"elevation_m":216.38`, 638}, {"p-jezerce-2", `"elevation_m":216`, 21600}} {
		p, err := pozoviRucna[PrijedlogRucnihJa](t, s, k, ulaz(x.sifra, x.vrijednost))
		if err != nil || len(p.WillAdd) != 1 || p.WillAdd[0].ManualCm != x.cm || p.WillAdd[0].ElevationM == nil {
			t.Fatalf("%s: prijedlog %+v, %v", x.sifra, p, err)
		}
		if _, err := pozoviRucna[UpisRucnihJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := pozoviRucna[PrijedlogRucnihJa](t, s, k, ulaz("p-jezerce", `"cm":638`)); err != nil || p.Proposal != "" || len(p.Skipped) != 1 {
		t.Errorf("isto očitanje u cm: %+v, %v", p, err)
	}
	for _, x := range []struct{ sifra, vrijednost, poruka string }{
		{"p-jezerce", `"cm":21638`, "izgleda kao kota vode"},
		{"p-jezerce", `"elevation_m":638`, "je izvan raspona"},
		{"p-jezerce", `"elevation_m":216.385`, "): kota vode upisuje se s najviše dvije decimale, npr. 216,39. Ništa nije upisano."},
		{"p-jezerce", `"cm":638,"elevation_m":216.38`, "Očitanje 1 ima i cm i elevation_m; pošalji samo ono što piše u poruci. Ništa nije upisano."},
		{"p-jezerce", `"cm":3500`, "vodostaj 3500 cm"},
		{"p-jezerce-2", `"cm":638`, "vodostaj se upisuje kao kota"},
		{"p-ravnica", `"elevation_m":216.38`, "Kotu prima samo letva s uključenom kvačicom"},
	} {
		if _, err := pozoviRucna[PrijedlogRucnihJa](t, s, k, ulaz(x.sifra, x.vrijednost)); err == nil || !strings.Contains(err.Error(), x.poruka) {
			t.Errorf("%s %s: %v, želim „%s”", x.sifra, x.vrijednost, err, x.poruka)
		}
	}

	rds, err := o.ocitanja.List(context.Background(), repository.ReadingFilter{StationID: sNulom.ID.String()})
	if err != nil || len(rds) != 1 || *rds[0].LevelCm != 638 || *rds[0].ZaKnjigu().LevelCm != 21638 || rds[0].Jedinica != models.JedinicaM {
		t.Errorf("uz kotu nule mora ostati upisana kota: %+v, %v", rds, err)
	}
	rds, err = o.ocitanja.List(context.Background(), repository.ReadingFilter{StationID: bezNule.ID.String()})
	if err != nil || len(rds) != 1 {
		t.Fatal(rds, err)
	}
	if ja := (IzvoriOcitanja{Letve: o.letve, Ocitanja: o.ocitanja}).ocitanjeJa(bezNule, rds[0]); ja.ElevationM == nil || *ja.ElevationM != 216 {
		t.Errorf("očitanje mora imati kotu u metrima: %+v", ja)
	}
	if !osnovaLetve(*bezNule).LevelIsElevation {
		t.Error("letva bez kote nule vodi kotu")
	}
}
