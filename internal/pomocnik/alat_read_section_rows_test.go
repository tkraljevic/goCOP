package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
)

func TestReadSectionRows(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())
	out := pozovi[RetciDioniceJa](t, s, k, "read_section_rows", `{"section":"p.91.1"}`)

	if out.Code != "P.91.1" || out.Area != 91 || len(out.Version) != 12 || len(out.Parts) != 1 || out.Note != "" {
		t.Fatalf("dionica %+v", out)
	}
	p := out.Parts[0]
	if p.Row != "p1" || p.Watercourse == nil || p.Watercourse.Code != "p-ravna" || p.StationingKind != "rkm" || p.Bank != "L" ||
		*p.KmFrom != 10 || p.ProtectedText != "Selo" {
		t.Errorf("poddionica %+v", p)
	}
	if len(p.Objects) != 2 || p.Objects[0].Row != "p1.o1" || p.Objects[0].Structure == nil || p.Objects[0].Structure.ID != o.ustava.ID.String() ||
		p.Objects[1].Row != "p1.o2" || p.Objects[1].Structure != nil || p.Objects[1].Name != "most na cesti" {
		t.Errorf("objekti %+v", p.Objects)
	}
	if len(p.Embankments) != 1 || p.Embankments[0].Row != "p1.n1" || p.Embankments[0].Name != "Nasip Ravnica" {
		t.Errorf("nasipi %+v", p.Embankments)
	}
	if len(p.Settlements) != 2 || p.Settlements[0].Row != "p1.t1" || p.Settlements[1].Row != "p1.t2" || p.Settlements[0].Name == "" {
		t.Errorf("naselja %+v", p.Settlements)
	}
	if len(p.Stations) != 1 || p.Stations[0].Code != "p-ravnica" || p.Stations[0].Row != "p1.l1" {
		t.Errorf("letve %+v", p.Stations)
	}
	if len(p.Gauges) != 1 || p.Gauges[0].Row != "p1.v1" || p.Gauges[0].Regular != "+400" {
		t.Errorf("vodomjeri %+v", p.Gauges)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "Pero Perić") || strings.Contains(string(b), "personnel") {
		t.Error("u retcima su djelatnici")
	}

	// prazna obala i vrsta stacionaže ostaju prazne, ne izostaju
	prazna := pozovi[RetciDioniceJa](t, s, k, "read_section_rows", `{"section":"P.91.2"}`)
	b, err = json.Marshal(prazna.Parts[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"bank":""`) || !strings.Contains(string(b), `"stationing_kind":""`) || !strings.Contains(string(b), `"km_from":null`) {
		t.Errorf("prazna poddionica %s", b)
	}

	// izmjena dionice mijenja verziju
	odjeli := repository.NewSectionRepository(o.baza, o.knjiga)
	sec, err := o.dionice.GetSectionWithDetails("P.91.1")
	if err != nil {
		t.Fatal(err)
	}
	sec.Parts[0].Bank = "D"
	sec.Notes = "izmišljena napomena uz dionicu"
	if err := odjeli.SaveSection(context.Background(), sec); err != nil {
		t.Fatal(err)
	}
	if nova := pozovi[RetciDioniceJa](t, s, k, "read_section_rows", `{"section":"P.91.1"}`); nova.Version == out.Version ||
		nova.Notes != sec.Notes {
		t.Errorf("izmijenjena dionica: verzija %s → %s, napomene %q", out.Version, nova.Version, nova.Notes)
	}
	if _, err := s.Pozovi(context.Background(), k, "read_section_rows", json.RawMessage(`{"section":"P.91.1","part":3}`), "test"); err == nil ||
		!strings.Contains(err.Error(), "nema poddionicu 3") {
		t.Errorf("nepostojeća poddionica: %v", err)
	}
}

// Velika dionica: što ne stane, čita se po poddionicama
func TestReadSectionRowsVelika(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())
	sec := models.Section{Code: "P.91.9", AreaID: 91}
	for p := 1; p <= 3; p++ {
		dio := models.SectionPart{Seq: p, WatercourseCode: "p-ravna"}
		for i := range 120 {
			dio.Objects = append(dio.Objects, models.PartObject{Name: fmt.Sprintf("propust broj %d kroz izmišljeni nasip", i),
				StationingText: fmt.Sprintf("rkm %d+000", i)})
		}
		sec.Parts = append(sec.Parts, dio)
	}
	if err := repository.NewSectionRepository(o.baza, o.knjiga).SaveSection(context.Background(), &sec); err != nil {
		t.Fatal(err)
	}
	out := pozovi[RetciDioniceJa](t, s, k, "read_section_rows", `{"section":"P.91.9"}`)
	if len(out.Parts) == 0 || len(out.Omitted) == 0 || !strings.Contains(out.Note, "part") {
		t.Fatalf("velika dionica: %d poddionica, izostavljene %v, %q", len(out.Parts), out.Omitted, out.Note)
	}
	treca := pozovi[RetciDioniceJa](t, s, k, "read_section_rows", `{"section":"P.91.9","part":3}`)
	if len(treca.Parts) != 1 || treca.Parts[0].Row != "p3" || treca.Parts[0].Objects[119].Row != "p3.o120" {
		t.Errorf("treća poddionica %+v", treca.Omitted)
	}
	for ulaz, poruka := range map[string]string{`{"section":"P.99.9"}`: "nema", `{"section":7}`: "", `{}`: "section"} {
		if _, err := s.Pozovi(context.Background(), k, "read_section_rows", json.RawMessage(ulaz), "test"); err == nil ||
			!strings.Contains(err.Error(), poruka) {
			t.Errorf("%s: %v", ulaz, err)
		}
	}
	if r := retciNaselja("p1", []models.PartTerritory{{CountyID: 999, MunicipalityID: 9999}}, nil); len(r) != 1 ||
		!strings.HasPrefix(r[0].Name, "nije u registru teritorija") {
		t.Errorf("naselje izvan registra %+v", r)
	}
	if brojeviTekstom([]int{2}) != "2" || brojeviTekstom([]int{2, 3, 5}) != "2, 3 i 5" {
		t.Error("brojevi tekstom")
	}
}
