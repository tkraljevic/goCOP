package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Kad dva ili više računala prije razmjene upišu ili promijene dionicu iste
// šifre, uprava na popisu dionica i na kartici dionice vidi upozorenje (s
// ranijim upisom), dok osoba bez prava upravljanja registrom tog područja ne
// vidi upozorenje. Kad se dionica spremi, poruka nestaje s oba mjesta.
// Kad se knjiga verzija ne da pročitati, uprava vidi kratku poruku.
func TestSukobDvijeNoveDioniceIsteSifre(t *testing.T) {
	o := novaOkolinaDionica(t)
	ctx := context.Background()

	// Nova dionica E.3.9 na površini i njezina druga, novija prva verzija s čvora cop-primjerovo
	sec := &models.Section{
		Code: "E.3.9", SectorID: "E", AreaID: 3,
		Description: "Desni nasip Jug", DescriptionCustom: true,
		Parts: []models.SectionPart{{Seq: 1, Description: "Desni nasip Jug"}},
	}
	if _, err := o.h.sectionService.SaveSection(ctx, o.peroOvl, sec, true); err != nil {
		t.Fatalf("SaveSection: %v", err)
	}
	// Prije toga, bez sukoba: nema upozorenja ni na popisu ni na kartici
	wBezPopisa := o.zovi(o.h.ShowSections, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections", nil), nil)
	if strings.Contains(wBezPopisa.Body.String(), "prije razmjene") {
		t.Error("popis bez sukoba ne smije pokazivati upozorenje")
	}
	wBezKartice := o.zovi(o.h.ShowSection, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections/E.3.9", nil), map[string]string{"code": "E.3.9"})
	if strings.Contains(wBezKartice.Body.String(), "prije razmjene") {
		t.Error("kartica bez sukoba ne smije pokazivati upozorenje")
	}

	// Stigla je starija prva verzija (supersedes='') s drugog računala za istu šifru E.3.9
	if err := o.exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		VALUES ('01900000-0000-7000-8000-000000000001', 'sections', 'E.3.9', 'laptop-jug', '', 0,
		'{"code":"E.3.9","area_id":3,"sector_id":"E","description":"Lijevi nasip Sjever","description_custom":true}',
		'2026-10-15T08:30:00Z')`); err != nil {
		t.Fatal(err)
	}

	uprava3 := &models.UserPermissions{User: o.anaOvl.User, AllowedAreas: map[int]bool{3: true}, RegistarPodrucja: map[int]bool{3: true}}

	// Globalni administrator i uprava područja 3 vide upozorenje za dva računala na popisu i kartici
	for _, par := range []struct {
		ime string
		ovl *models.UserPermissions
	}{{"admin", o.peroOvl}, {"uprava područja 3", uprava3}} {
		wPop := o.zovi(o.h.ShowSections, par.ovl, httptest.NewRequest(http.MethodGet, "/sections", nil), nil)
		if wPop.Code != http.StatusOK {
			t.Fatalf("%s popis: HTTP %d", par.ime, wPop.Code)
		}
		ocekPop := `Dionicu <a href="/sections/E.3.9">E.3.9</a> upisala su ili mijenjala dva računala prije razmjene. Otvori je i provjeri.`
		if !strings.Contains(wPop.Body.String(), ocekPop) {
			t.Errorf("%s popis nema %q", par.ime, ocekPop)
		}

		wKar := o.zovi(o.h.ShowSection, par.ovl, httptest.NewRequest(http.MethodGet, "/sections/E.3.9", nil), map[string]string{"code": "E.3.9"})
		if wKar.Code != http.StatusOK {
			t.Fatalf("%s kartica: HTTP %d", par.ime, wKar.Code)
		}
		for _, want := range []string{
			"Ovu su dionicu prije razmjene upisala ili mijenjala dva računala, pa je ostao samo noviji upis.",
			"Raniji:",
			"laptop-jug",
			"Lijevi nasip Sjever",
			"Provjeri podatke i spremi dionicu; poruka tada nestaje.",
			"Ako su to dvije različite dionice, raniju upiši pod drugim brojem.",
		} {
			if !strings.Contains(wKar.Body.String(), want) {
				t.Errorf("%s kartica nema %q", par.ime, want)
			}
		}
	}

	// Uprava drugog područja (Ana, područje 2) i osoba bez prava (Marko) ne vide upozorenje za područje 3
	for _, par := range []struct {
		ime string
		ovl *models.UserPermissions
	}{{"uprava drugog područja", o.anaOvl}, {"bez prava", o.markOvl}} {
		wPop := o.zovi(o.h.ShowSections, par.ovl, httptest.NewRequest(http.MethodGet, "/sections", nil), nil)
		if strings.Contains(wPop.Body.String(), "prije razmjene") {
			t.Errorf("%s ne smije vidjeti upozorenje za tuđe područje na popisu", par.ime)
		}
		wKar := o.zovi(o.h.ShowSection, par.ovl, httptest.NewRequest(http.MethodGet, "/sections/E.3.9", nil), map[string]string{"code": "E.3.9"})
		if strings.Contains(wKar.Body.String(), "prije razmjene") {
			t.Errorf("%s ne smije vidjeti upozorenje za tuđe područje na kartici", par.ime)
		}
	}

	// Treće računalo na istoj dionici -> tekst prilagođen za „više računala”
	if err := o.exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		VALUES ('01900000-0000-7000-8000-000000000000', 'sections', 'E.3.9', 'laptop-zapad', '', 0,
		'{"code":"E.3.9","area_id":3,"sector_id":"E","description":"Srednji nasip","description_custom":true}',
		'2026-10-15T08:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	wVisePop := o.zovi(o.h.ShowSections, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections", nil), nil)
	if !strings.Contains(wVisePop.Body.String(), `Dionicu <a href="/sections/E.3.9">E.3.9</a> upisalo je ili mijenjalo više računala prije razmjene. Otvori je i provjeri.`) {
		t.Error("popis za 3 računala nema prilagođeni tekst za više računala")
	}
	wViseKar := o.zovi(o.h.ShowSection, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections/E.3.9", nil), map[string]string{"code": "E.3.9"})
	for _, want := range []string{
		"Ovu je dionicu prije razmjene upisalo ili mijenjalo više računala, pa je ostao samo noviji upis.",
		"laptop-zapad",
		"laptop-jug",
		"Ako su to različite dionice, ranije upiši pod drugim brojevima.",
	} {
		if !strings.Contains(wViseKar.Body.String(), want) {
			t.Errorf("kartica za 3 računala nema %q", want)
		}
	}

	// Druga sukobljena dionica -> popis pokazuje obje
	sec2 := &models.Section{
		Code: "E.3.10", SectorID: "E", AreaID: 3,
		Description: "Kanal Istok", DescriptionCustom: true,
		Parts: []models.SectionPart{{Seq: 1, Description: "Kanal Istok"}},
	}
	if _, err := o.h.sectionService.SaveSection(ctx, o.peroOvl, sec2, true); err != nil {
		t.Fatalf("SaveSection 2: %v", err)
	}
	if err := o.exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		VALUES ('01900000-0000-7000-8000-000000000002', 'sections', 'E.3.10', 'laptop-istok', '', 0,
		'{"code":"E.3.10","area_id":3,"sector_id":"E","description":"Kanal Zapad","description_custom":true}',
		'2026-10-15T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	wDva := o.zovi(o.h.ShowSections, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections", nil), nil)
	for _, want := range []string{
		"Ove su dionice prije razmjene upisala ili mijenjala dva ili više računala:",
		`href="/sections/E.3.9"`,
		`href="/sections/E.3.10"`,
		"Otvori ih i provjeri.",
	} {
		if !strings.Contains(wDva.Body.String(), want) {
			t.Errorf("popis s dva sukoba nema %q", want)
		}
	}

	// Spremanje dionice E.3.9 uklanja poruku s njezine stranice i s popisa (ostaje samo E.3.10)
	if _, err := o.h.sectionService.SaveSection(ctx, o.peroOvl, sec, false); err != nil {
		t.Fatalf("SaveSection rješavanje: %v", err)
	}
	wRijKar := o.zovi(o.h.ShowSection, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections/E.3.9", nil), map[string]string{"code": "E.3.9"})
	if strings.Contains(wRijKar.Body.String(), "prije razmjene") {
		t.Error("kartica E.3.9 i dalje pokazuje upozorenje nakon spremanja")
	}
	wRijPop := o.zovi(o.h.ShowSections, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections", nil), nil)
	if !strings.Contains(wRijPop.Body.String(), `Dionicu <a href="/sections/E.3.10">E.3.10</a> upisala su ili mijenjala dva računala prije razmjene. Otvori je i provjeri.`) {
		t.Error("popis nakon rješavanja E.3.9 mora pokazivati samo E.3.10")
	}

	// Greška čitanja knjige verzija: stranica i dalje radi, ali javlja kratku poruku bez teksta baze
	dnevnik := hvatajDnevnik(t)
	if err := o.exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	wErrPop := o.zovi(o.h.ShowSections, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections", nil), nil)
	if wErrPop.Code != http.StatusOK || !strings.Contains(wErrPop.Body.String(), "nije mogao provjeriti") || strings.Contains(wErrPop.Body.String(), "no such table") {
		t.Errorf("greška na popisu: HTTP %d, sadrži poruku=%v", wErrPop.Code, strings.Contains(wErrPop.Body.String(), "nije mogao provjeriti"))
	}
	wErrKar := o.zovi(o.h.ShowSection, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections/E.3.9", nil), map[string]string{"code": "E.3.9"})
	if wErrKar.Code != http.StatusOK || !strings.Contains(wErrKar.Body.String(), "nije mogao provjeriti") || strings.Contains(wErrKar.Body.String(), "no such table") {
		t.Errorf("greška na kartici: HTTP %d, sadrži poruku=%v", wErrKar.Code, strings.Contains(wErrKar.Body.String(), "nije mogao provjeriti"))
	}
	if !strings.Contains(dnevnik.String(), "no such table") {
		t.Errorf("greška čitanja nije upisana u dnevnik programa: %q", dnevnik.String())
	}
}
