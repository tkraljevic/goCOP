package web

import (
	"reflect"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Obrazac dionice više ne dopisuje vrstu stacionaže objektu ni nasipu koji
// je nemaju. Poddionica spremljena tako mora se prikazati, izvesti, spojiti s
// nasipom i staviti na kartu isto kao ista poddionica spremljena prije, kad
// je obrazac dopisivao vrstu poddionice („rkm”) i stavljao je ispred zapisa.
func TestPraznaVrstaStacionazeKaoVrstaPoddionice(t *testing.T) {
	poddionica := func(vrstaObjekta, vrstaNasipa, zapis string) models.SectionPart {
		return models.SectionPart{
			WatercourseCode: "rijeka-primjerica", StationingKind: "rkm", Bank: "L",
			Embankments: []models.PartEmbankment{
				{Name: "Nasip Primjerovo", StructureID: "n1", WaterKind: vrstaNasipa, WaterFrom: km(10), WaterTo: km(20)},
				{Name: "Nasip uz kanal", StructureID: "n2", WaterKind: "kkm", WaterFrom: km(0), WaterTo: km(30)},
			},
			Objects: []models.PartObject{
				{Name: "ustava Gornja", StructureID: "u1", StationingKind: vrstaObjekta, StationingText: zapis},
				{Name: "most", StructureID: "m1", StationingKind: vrstaObjekta, Stationing: km(15)},
				{Name: "crpna stanica", StructureID: "c1", StationingKind: "", StationingText: "kkm 5+000"},
				{Name: "propust", StructureID: "p1", StationingKind: "nkm", StationingText: "km 0+300", OnEmbankment: "Nasip Primjerovo"},
			},
		}
	}
	stara := poddionica("rkm", "rkm", "rkm 12+450")
	nova := poddionica("", "", "12+450")

	prikaz := func(p models.SectionPart) [][]string {
		var out [][]string
		for _, r := range embankmentRows(p) {
			var red []string
			if r.Embankment != nil {
				for _, d := range r.Embankment.RangeDijelovi() {
					red = append(red, d, models.OsStacionaze(d))
				}
			}
			for _, o := range r.Objects {
				red = append(red, o.Name, o.StationingLabel(), models.OsStacionaze(o.StationingLabel()))
			}
			out = append(out, red)
		}
		return out
	}
	if s, n := prikaz(stara), prikaz(nova); !reflect.DeepEqual(s, n) {
		t.Errorf("prikaz bez vrste se razlikuje:\nprije %q\nsad   %q", s, n)
	}
	if got := prikaz(nova)[0]; !reflect.DeepEqual(got[:4], []string{"rkm 10+000 - 20+000", "voda", "ustava Gornja", "rkm 12+450"}) {
		t.Errorf("prvi nasip: %q", got)
	}

	karta := func(p models.SectionPart) map[string][]mjestoUDionici {
		return mjestaIzDionica([]models.Section{{Code: "P.1.1", Parts: []models.SectionPart{p}}})
	}
	if s, n := karta(stara), karta(nova); !reflect.DeepEqual(s, n) {
		t.Errorf("karta bez vrste se razlikuje:\nprije %+v\nsad   %+v", s, n)
	}

	if nova.Objects[0].StationingKind != "" || nova.Objects[0].StationingText != "12+450" || nova.Embankments[0].WaterKind != "" {
		t.Errorf("prikaz je promijenio spremljenu poddionicu: %+v", nova)
	}
}

// Spremanje obrasca dionice: objekt i nasip bez vrste stacionaže ne dobivaju
// vrstu poddionice, a zatečena vrsta ostaje (zatečeni „kkm” se ne briše).
// Skripta se ne izvodi, pa se provjerava njezin tekst.
func TestObrazacDioniceNeDopisujeVrstu(t *testing.T) {
	html := iscrtaj(t, "section_form.html", SectionPageData{
		CurrentUser: &models.User{FullName: "Provjera"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Section:     models.Section{Code: "B.34.1", AreaID: 34, SectorID: "B"},
		IsEdit:      true,
		Banks:       models.Banks,
	})
	sklopi := izmedju(html, "function collectParts(", "function areaChanged")
	if strings.Contains(sklopi, "|| p.stationing_kind") || strings.Contains(sklopi, ": p.stationing_kind") {
		t.Error("spremanje objektu ili nasipu bez vrste upisuje vrstu poddionice")
	}
	if strings.Count(sklopi, "zatecenaVrsta(row, p)") != 2 {
		t.Error("spremanje ne čuva zatečenu vrstu objekta i nasipa")
	}
	for _, want := range []string{
		"row.dataset.kind = o.stationing_kind || ''; row.dataset.partKind = partKind;",
		"row.dataset.waterKind = e.water_kind || ''; row.dataset.partKind = el.querySelector('[data-field=stationing_kind]').value;",
		"return k && k === row.dataset.partKind ? p.stationing_kind : (k || '');",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("obrazac nema %q", want)
		}
	}
}
