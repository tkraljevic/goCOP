package service_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Akt nabraja označene dijelove dionice, svaki u svom retku s crticom kad
// dionica ima više dijelova; dionica s jednim dijelom ima jedan redak bez
// crtice, a dionica bez dijelova opis kao dosad (Odluke (14. 12. 2026.)).
// Dionice, vode i letve su izmišljene.
func TestAktNabrajaDijeloveDionice(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	rec := ledger.New(o.baza, "test")
	vode := repository.NewWatercourseRepository(o.baza, rec)
	o.akti.SetVode(vode)
	for _, w := range []models.Watercourse{
		{Code: "PROBNIK", OfficialName: "kanal Probnik", Name: "Probnik", Kind: "kanal"},
		{Code: "PRIMJERICA", OfficialName: "potok Primjerica (Probno)", Name: "Primjerica (Probno)", Kind: "potok"},
		{Code: "VELIKA", OfficialName: "rijeka Velika Voda", Name: "Velika Voda", Kind: "rijeka"},
	} {
		w.Origin = models.WatercourseOriginDecree
		if err := vode.CreateWatercourse(ctx, &w); err != nil {
			t.Fatal(err)
		}
	}
	km := func(v float64) *float64 { return &v }
	letva := o.letva.ID.String()
	dijelovi := func(sifra string, p []models.SectionPart) {
		t.Helper()
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := o.baza.Exec(`UPDATE sections SET parts = ? WHERE code = ?`, string(b), sifra); err != nil {
			t.Fatal(err)
		}
	}
	tri := []models.SectionPart{
		{Seq: 1, WatercourseCode: "PROBNIK", StationingKind: "kkm", KmFrom: km(0), KmTo: km(2.971), Extent: "Ušće u p. Primjericu - državna granica", LengthKm: km(2.971),
			Description: "k. Probnik; kod; Probnog Sela"},
		{Seq: 2, WatercourseCode: "PRIMJERICA", StationingKind: "pkm", KmFrom: km(0), KmTo: km(10.578), Extent: "ušće kod Probnog Sela - drž. granica", StationIDs: []string{letva}},
		{Seq: 3, WatercourseCode: "VELIKA", StationingKind: "rkm", KmFrom: km(1433.06), KmTo: km(1421.77), Bank: "D", Extent: "VS Probnovo - Zeleni otok", StationIDs: []string{letva}},
	}
	dijelovi("P.1.1", tri)
	// treća dionica letve ima samo jedan dio
	if _, err := o.baza.Exec(`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.3', 1, 'P', 'potok Primjerica', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'P.1.3', ?, ?)`, uuid.NewString(), letva, time.Now()); err != nil {
		t.Fatal(err)
	}
	dijelovi("P.1.3", []models.SectionPart{{Seq: 1, WatercourseCode: "PRIMJERICA", StationingKind: "pkm", KmFrom: km(10.578), KmTo: km(14), Bank: "L", Extent: "državna granica - Probno Selo"}})

	const (
		probnik    = "k. Probnik, km 0+000 – 2+971, (ušće u p. Primjericu – državna granica)"
		primjerica = "p. Primjerica, km 0+000 – 10+578, (ušće kod Probnog Sela – drž. granica)"
		velika     = "d.o. r. Velika Voda, rkm 1433+060 – 1421+770, (VS Probnovo – Zeleni otok)"
		jedan      = "l.o. p. Primjerica, km 10+578 – 14+000, (državna granica – Probno Selo)"
	)
	opisi := func(izbor map[string][]int) (map[string]string, error) {
		t.Helper()
		z := zahtjevUspostave(o.letva)
		z.Dijelovi = izbor
		a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z)
		if err != nil {
			return nil, err
		}
		out := map[string]string{}
		for _, d := range a.Dionice {
			out[d.Code] = d.Opis
		}
		return out, nil
	}
	provjeri := func(ime string, izbor map[string][]int, ocek map[string]string) {
		t.Helper()
		got, err := opisi(izbor)
		if err != nil {
			t.Fatalf("%s: %v", ime, err)
		}
		for k, v := range ocek {
			if got[k] != v {
				t.Errorf("%s, %s:\n%q\nočekivano\n%q", ime, k, got[k], v)
			}
		}
	}

	// bez izbora: dijelovi kojima je letva mjerodavna; dionica bez dijelova
	// ima opis kao dosad, dionica s jednim dijelom redak bez crtice
	provjeri("zadano", nil, map[string]string{"P.1.1": "– " + primjerica + "\n– " + velika, "P.1.2": "kanal Probni", "P.1.3": jedan})
	provjeri("jedan dio", map[string][]int{"P.1.1": {1}}, map[string]string{"P.1.1": "– " + probnik, "P.1.3": jedan})
	provjeri("dva dijela", map[string][]int{"P.1.1": {2, 1}}, map[string]string{"P.1.1": "– " + probnik + "\n– " + primjerica})
	provjeri("svi dijelovi", map[string][]int{"P.1.1": {1, 2, 3}}, map[string]string{"P.1.1": "– " + probnik + "\n– " + primjerica + "\n– " + velika})

	if _, err := opisi(map[string][]int{"P.1.3": {1}}); err == nil || !strings.Contains(err.Error(), "za dionicu P.1.1 označi barem jedan dio") {
		t.Errorf("dionica bez označenog dijela: %v", err)
	}
	if _, err := opisi(map[string][]int{"P.1.1": {9}}); err == nil || !strings.Contains(err.Error(), "nema dio 9") {
		t.Errorf("nepostojeći dio: %v", err)
	}

	// obrazac nudi iste retke, a zadani su dijelovi letve
	dionice := o.akti.DioniceLetve(ctx, o.letva)
	var p11 *models.Section
	for i := range dionice {
		if dionice[i].Code == "P.1.1" {
			p11 = &dionice[i]
		}
	}
	if p11 == nil {
		t.Fatal("letva nema dionicu P.1.1")
	}
	if d := o.akti.DijeloviDionice(ctx, o.letva, *p11); len(d) != 3 || d[0].Zadan || !d[1].Zadan || !d[2].Zadan || d[0].Redak != probnik || d[2].Redak != velika {
		t.Errorf("dijelovi za obrazac: %+v", d)
	}

	// letva nije ni u jednom dijelu: zadani su svi
	for i := range tri {
		tri[i].StationIDs = nil
	}
	dijelovi("P.1.1", tri)
	provjeri("letva bez dijela", nil, map[string]string{"P.1.1": "– " + probnik + "\n– " + primjerica + "\n– " + velika})
}
