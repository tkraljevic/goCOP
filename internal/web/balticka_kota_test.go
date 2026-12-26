package web

import (
	"gocop/internal/models"
	"strings"
	"testing"
)

func TestBaltickaKotaObrazacIHistorijat(t *testing.T) {
	f := stationForm{ZeroDatum: "86,055", ZeroDatumBaltic: "85,380", ZeroDatumBalticSystem: "mBf", ZeroDatumBalticSource: "vizugy.hu"}
	s := models.Station{}
	f.primijeni(&s)
	if s.ZeroDatumBaltic == nil || *s.ZeroDatumBaltic != 85.380 || s.ZeroDatum == nil || *s.ZeroDatum != 86.055 {
		t.Fatal("obrazac miješa sustave")
	}
	(stationForm{Obrazac: obrazacHistorijat}).primijeni(&s)
	if s.ZeroDatumBaltic == nil || *s.ZeroDatumBaltic != 85.380 {
		t.Fatal("historijat briše baltičku kotu")
	}
	html := iscrtaj(t, "station_form.html", StationPageData{CurrentUser: &models.User{FullName: "Test"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true}, Station: s, IsEdit: true})
	for _, value := range []string{`name="zero_datum_baltic"`, `value="85,380"`, `value="mBf"`, `value="vizugy.hu"`} {
		if !strings.Contains(html, value) {
			t.Errorf("nedostaje %s", value)
		}
	}
}

// Na obrascu letve natpis uz kotu nule mora prikazati stvarni visinski sustav
// letve kad nije Trst (a za prazan ili TRST i dalje „Trst”).
func TestObrazacLetvePrikazujeStvarniVisinskiSustav(t *testing.T) {
	crtaj := func(st models.Station) string {
		t.Helper()
		return iscrtaj(t, "station_form.html", StationPageData{
			CurrentUser: &models.User{FullName: "Pero Perić"},
			Permissions: &models.UserPermissions{IsGlobalAdmin: true},
			Station:     st,
			IsEdit:      true,
		})
	}

	// Zadani i TRST -> „Trst” i „HVRS71”
	for _, sys := range []string{"", models.ZeroDatumSystemOld} {
		html := crtaj(models.Station{Name: "Proba", ZeroDatumSystem: sys})
		if !strings.Contains(html, `for="zero_datum">Kota „0“ — Trst (m)</label>`) {
			t.Errorf("sustav %q mora pisati Trst", sys)
		}
		if !strings.Contains(html, `for="zero_datum_new">Kota „0“ — HVRS71 (m)</label>`) {
			t.Errorf("sustav %q mora pisati HVRS71", sys)
		}
	}

	// Druga oznaka sustava -> prikazuje se stvarna oznaka letve
	html := crtaj(models.Station{Name: "Proba", ZeroDatumSystem: "Jadran", ZeroDatumNewSystem: "EVRF"})
	if !strings.Contains(html, `for="zero_datum">Kota „0“ — Jadran (m)</label>`) ||
		strings.Contains(html, `for="zero_datum">Kota „0“ — Trst (m)</label>`) {
		t.Error("natpis uz staru kotu ne prikazuje stvarni sustav Jadran")
	}
	if !strings.Contains(html, `for="zero_datum_new">Kota „0“ — EVRF (m)</label>`) {
		t.Error("natpis uz novu kotu ne prikazuje stvarni sustav EVRF")
	}
}

// Kad zapis uz kotu nule ima drugu nepraznu oznaku visinskog sustava (ni TRST
// ni HVRS71), sve stranice i obrasci ispisuju nju umjesto stalnog natpisa, a
// obrasci nude izbor jednog od dva sustava uz kratku uputu. Zapis s TRST,
// HVRS71 ili bez oznake izgleda točno kao dosad.
func TestVisinskiSustavZatecenaOznakaNaStranicama(t *testing.T) {
	korisnik := &models.User{FullName: "Pero Perić"}
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	kotaStara, kotaNova := 81.5, 81.25

	// 1. station_form.html: druga oznaka nudi izbornik i kratku uputu; TRST/HVRS71/prazno bez izbornika.
	sfDruga := iscrtaj(t, "station_form.html", StationPageData{
		CurrentUser: korisnik, Permissions: admin, IsEdit: true,
		Station: models.Station{Name: "Proba", ZeroDatum: &kotaStara, ZeroDatumSystem: "Jadran", ZeroDatumNew: &kotaNova, ZeroDatumNewSystem: "EVRF"},
	})
	for _, want := range []string{
		`<select id="zero_datum_system" name="zero_datum_system"`,
		`<option value="Jadran" selected>Jadran</option>`,
		`<select id="zero_datum_new_system" name="zero_datum_new_system"`,
		`<option value="EVRF" selected>EVRF</option>`,
		"izborom jednog od dva sustava",
	} {
		if !strings.Contains(sfDruga, want) {
			t.Errorf("station_form.html (druga oznaka) nema %q", want)
		}
	}
	if strings.Contains(sfDruga, `type="hidden" name="zero_datum_system"`) || strings.Contains(sfDruga, `type="hidden" name="zero_datum_new_system"`) {
		t.Errorf("station_form.html (druga oznaka) ne smije imati skriveno polje uz izbornik")
	}
	for _, par := range [][2]string{{"", ""}, {"TRST", "HVRS71"}} {
		sfStd := iscrtaj(t, "station_form.html", StationPageData{
			CurrentUser: korisnik, Permissions: admin, IsEdit: true,
			Station: models.Station{Name: "Proba", ZeroDatumSystem: par[0], ZeroDatumNewSystem: par[1]},
		})
		if strings.Contains(sfStd, `<select id="zero_datum_system"`) || strings.Contains(sfStd, `<select id="zero_datum_new_system"`) || strings.Contains(sfStd, "izborom jednog od dva sustava") {
			t.Errorf("station_form.html (%q/%q) ne smije prikazivati izbornik ni uputu", par[0], par[1])
		}
	}

	// 2. structure_form.html: druga oznaka u natpisu + izbornik + uputa; TRST/prazno kao dosad.
	objDruga := iscrtaj(t, "structure_form.html", StructurePageData{
		CurrentUser: korisnik, Permissions: admin, IsEdit: true,
		Structure: &models.Structure{Name: "Ustava Proba", Kind: models.StructureKindSluice, ZeroDatum: &kotaStara, ZeroDatumSystem: "Jadran"},
	})
	for _, want := range []string{
		`Kota „0“ letve (m n. m., Jadran)`,
		`<select id="zero_datum_system" name="zero_datum_system"`,
		`<option value="Jadran" selected>Jadran</option>`,
		"izborom jednog od dva sustava",
	} {
		if !strings.Contains(objDruga, want) {
			t.Errorf("structure_form.html (druga oznaka) nema %q", want)
		}
	}
	if strings.Contains(objDruga, `type="hidden" name="zero_datum_system"`) {
		t.Errorf("structure_form.html (druga oznaka) ne smije imati skriveno polje uz izbornik")
	}
	for _, sys := range []string{"", "TRST", "HVRS71"} {
		objStd := iscrtaj(t, "structure_form.html", StructurePageData{
			CurrentUser: korisnik, Permissions: admin, IsEdit: true,
			Structure: &models.Structure{Name: "Ustava Proba", Kind: models.StructureKindSluice, ZeroDatum: &kotaStara, ZeroDatumSystem: sys},
		})
		if strings.Contains(objStd, `<select id="zero_datum_system"`) || strings.Contains(objStd, "izborom jednog od dva sustava") {
			t.Errorf("structure_form.html (%q) ne smije imati izbornik ni uputu", sys)
		}
		if (sys == "" || sys == "TRST") && !strings.Contains(objStd, `Kota „0“ letve (m n. m., Trst)`) {
			t.Errorf("structure_form.html (%q) mora pisati Trst", sys)
		}
		if sys == "HVRS71" && !strings.Contains(objStd, `Kota „0“ letve (m n. m., HVRS71)`) {
			t.Errorf("structure_form.html (HVRS71) mora pisati HVRS71")
		}
	}

	// 3. stations.html: popis letava pokazuje zatečenu oznaku umjesto „Trst”.
	popis := iscrtaj(t, "stations.html", StationsPageData{
		CurrentUser: korisnik, Permissions: admin,
		Stations: []models.Station{
			{Name: "Letva Jadran", ZeroDatum: &kotaStara, ZeroDatumSystem: "Jadran"},
			{Name: "Letva Trst", ZeroDatum: &kotaStara, ZeroDatumSystem: "TRST"},
			{Name: "Letva Prazna", ZeroDatum: &kotaStara},
		},
	})
	if !strings.Contains(popis, `<span class="dl-sitno">Jadran</span>`) {
		t.Error("stations.html ne prikazuje zatečenu oznaku Jadran")
	}
	if strings.Count(popis, `<span class="dl-sitno">Trst</span>`) != 2 {
		t.Errorf("stations.html mora pisati Trst za TRST i praznu oznaku")
	}

	// 4. letva_blokovi.html (preko station_detail.html): druga oznaka umjesto stalnih natpisa.
	detDruga := iscrtaj(t, "station_detail.html", StationPageData{
		CurrentUser: korisnik, Permissions: admin,
		Station: models.Station{Name: "Proba", ZeroDatum: &kotaStara, ZeroDatumSystem: "Jadran", ZeroDatumNew: &kotaNova, ZeroDatumNewSystem: "EVRF"},
	})
	for _, want := range []string{"<dt>EVRF</dt>", "<dt>Jadran</dt>"} {
		if !strings.Contains(detDruga, want) {
			t.Errorf("letva_blokovi.html (druga oznaka) nema %q", want)
		}
	}
	if strings.Contains(detDruga, "Trst (stari sustav)") || strings.Contains(detDruga, "HVRS71 (novi sustav)") {
		t.Error("letva_blokovi.html (druga oznaka) još prikazuje stalne natpise")
	}
	detStd := iscrtaj(t, "station_detail.html", StationPageData{
		CurrentUser: korisnik, Permissions: admin,
		Station: models.Station{Name: "Proba", ZeroDatum: &kotaStara, ZeroDatumSystem: "TRST", ZeroDatumNew: &kotaNova, ZeroDatumNewSystem: "HVRS71"},
	})
	for _, want := range []string{"<dt>HVRS71 (novi sustav)</dt>", "<dt>Trst (stari sustav)</dt>"} {
		if !strings.Contains(detStd, want) {
			t.Errorf("letva_blokovi.html (TRST/HVRS71) nema %q", want)
		}
	}

	// 5. station_history_form.html: redak „Sada:” pokazuje zatečenu oznaku, a druga oznaka u povijesti daje uputu.
	hisDruga := iscrtaj(t, "station_history_form.html", StationPageData{
		CurrentUser: korisnik, Permissions: admin, IsEdit: true,
		Station: models.Station{
			Name: "Proba", ZeroDatum: &kotaStara, ZeroDatumSystem: "Jadran",
			ZeroDatumNew: &kotaNova, ZeroDatumNewSystem: "EVRF",
			ZeroDatumHistory: []models.ZeroDatumChange{{ValidFrom: "1995-01-01", Datum: &kotaStara, System: "Jadran"}},
		},
	})
	for _, want := range []string{"Sada: EVRF 81,250 m · Jadran 81,500 m", "izborom jednog od dva sustava"} {
		if !strings.Contains(hisDruga, want) {
			t.Errorf("station_history_form.html (druga oznaka) nema %q", want)
		}
	}
	hisStd := iscrtaj(t, "station_history_form.html", StationPageData{
		CurrentUser: korisnik, Permissions: admin, IsEdit: true,
		Station: models.Station{
			Name: "Proba", ZeroDatum: &kotaStara, ZeroDatumSystem: "TRST",
			ZeroDatumNew: &kotaNova, ZeroDatumNewSystem: "HVRS71",
			ZeroDatumHistory: []models.ZeroDatumChange{{ValidFrom: "1995-01-01", Datum: &kotaStara, System: "TRST"}},
		},
	})
	if !strings.Contains(hisStd, "Sada: HVRS71 81,250 m · Trst 81,500 m") || strings.Contains(hisStd, "izborom jednog od dva sustava") {
		t.Error("station_history_form.html (TRST/HVRS71) ne izgleda kao dosad")
	}
}
