package repository

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"gocop/internal/models"
)

// Promjena županije općini u istoj transakciji prebacuje sva njezina naselja
// (osim onih koja su već u novoj županiji) i njihove veze s dionicama, a
// verzije primijenjene na drugom čvoru u oba redoslijeda daju isti ishod.
func TestUpdateMunicipalityPremjestaNaseljaIVezeDionica(t *testing.T) {
	sNedovrsenima(t)
	ured := noviCvor(t, "ured")
	ter := NewTerritoryRepository(ured.db, ured.rec)
	secRepo := NewSectionRepository(ured.db, ured.rec)

	staraZ := models.County{Code: "PRV", Name: "Prva probna županija", Seat: "Prvograd"}
	novaZ := models.County{Code: "DRG", Name: "Druga probna županija", Seat: "Drugograd"}
	nuzno(t, ter.CreateCounty(ctxRaz, &staraZ))
	nuzno(t, ter.CreateCounty(ctxRaz, &novaZ))

	opcina := models.Municipality{CountyID: staraZ.ID, Name: "Probna Općina Sjever", Type: "OPĆINA"}
	drugaOpc := models.Municipality{CountyID: staraZ.ID, Name: "Probna Općina Jug", Type: "OPĆINA"}
	nuzno(t, ter.CreateMunicipality(ctxRaz, &opcina))
	nuzno(t, ter.CreateMunicipality(ctxRaz, &drugaOpc))

	n1 := models.Settlement{MunicipalityID: opcina.ID, CountyID: staraZ.ID, Name: "Selo Prvo"}
	n2 := models.Settlement{MunicipalityID: opcina.ID, CountyID: staraZ.ID, Name: "Selo Drugo"}
	nVec := models.Settlement{MunicipalityID: opcina.ID, CountyID: novaZ.ID, Name: "Selo Već Prebačeno"}
	nDruga := models.Settlement{MunicipalityID: drugaOpc.ID, CountyID: staraZ.ID, Name: "Selo Južno"}
	for _, s := range []*models.Settlement{&n1, &n2, &nVec, &nDruga} {
		nuzno(t, ter.CreateSettlement(ctxRaz, s))
	}

	dionica := models.Section{
		Code: "B.16.8", AreaID: 16, SectorID: "B", Description: "probna za županiju", DescriptionCustom: true,
		Parts: []models.SectionPart{{
			Territories: []models.PartTerritory{
				{CountyID: staraZ.ID, MunicipalityID: opcina.ID},
				{CountyID: staraZ.ID, MunicipalityID: opcina.ID, SettlementID: &n1.ID},
				{CountyID: novaZ.ID, MunicipalityID: opcina.ID, SettlementID: &nVec.ID},
				{CountyID: staraZ.ID, MunicipalityID: drugaOpc.ID, SettlementID: &nDruga.ID},
			},
		}},
	}
	nuzno(t, secRepo.SaveSection(ctxRaz, &dionica))

	// Prije promjene sinkroniziraj na dva primatelja (za oba redoslijeda)
	terenNaprijed := noviCvor(t, "teren-naprijed")
	terenObrnuto := noviCvor(t, "teren-obrnuto")
	posalji(t, ured, terenNaprijed)
	posalji(t, ured, terenObrnuto)

	prijeVerzija, err := ured.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	verzijaVecPrije := brojRedaka(t, ured.db, `SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`, EntitySettlements, strconv.Itoa(nVec.ID))

	// Promjena županije općini
	opcina.CountyID = novaZ.ID
	opcina.HeadName = "Ivan Ivić"
	nuzno(t, ter.UpdateMunicipality(ctxRaz, &opcina))

	// 1. Naselja n1 i n2 u novoj su županiji, nVec nije dobilo novu verziju, nDruga ostalo u staroj
	for _, prov := range []struct {
		id, zupanija int
	}{{n1.ID, novaZ.ID}, {n2.ID, novaZ.ID}, {nVec.ID, novaZ.ID}, {nDruga.ID, staraZ.ID}} {
		st, err := getSettlementTx(ctxRaz, ured.db, prov.id)
		nuzno(t, err)
		if st.CountyID != prov.zupanija {
			t.Errorf("naselje %d: county_id = %d, želim %d", prov.id, st.CountyID, prov.zupanija)
		}
	}
	if poslije := brojRedaka(t, ured.db, `SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`, EntitySettlements, strconv.Itoa(nVec.ID)); poslije != verzijaVecPrije {
		t.Errorf("naselje već u novoj županiji dobilo je novu verziju: prije %d, poslije %d", verzijaVecPrije, poslije)
	}

	// 2. Veze dionice s općinom i njezinim naseljima su u novoj županiji; druga općina ostaje u staroj
	veze, err := ter.GetSectionTerritories(ctxRaz, dionica.Code)
	nuzno(t, err)
	if len(veze) != 4 {
		t.Fatalf("očekivano 4 veze dionice, dobiveno %d", len(veze))
	}
	for _, v := range veze {
		want := novaZ.ID
		if v.MunicipalityID == drugaOpc.ID {
			want = staraZ.ID
		}
		if v.CountyID != want {
			t.Errorf("veza %+v: county_id = %d, želim %d", v, v.CountyID, want)
		}
	}

	// 3. Primjena nastalih verzija na drugom čvoru u oba redoslijeda daje isti ishod
	sveVerzije, err := ured.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	nove := sveVerzije[len(prijeVerzija):]
	if len(nove) != 4 { // općina + n1 + n2 + dionica
		t.Fatalf("očekivano 4 nove verzije (općina, 2 naselja, dionica), dobiveno %d", len(nove))
	}
	obrnuto := slices.Clone(nove)
	slices.Reverse(obrnuto)

	primi(t, terenNaprijed, nove)
	primi(t, terenObrnuto, obrnuto)
	slozni(t, ured, terenNaprijed, terenObrnuto)
}

// Ako ijedan upis u transakciji UpdateMunicipality ne uspije (naselje, veza
// s dionicom ili knjiga verzija), ne mijenja se ništa.
func TestUpdateMunicipalityRollbackNaKvar(t *testing.T) {
	ctx := context.Background()

	slucajevi := []struct {
		ime    string
		okidac string
		direkt bool // izravan redak u section_territories bez Parts
		zupID  int  // 0 = 2
	}{
		{
			ime:   "nepostojeca zupanija na opcini",
			zupID: 99999,
		},
		{
			ime:    "kvar verzije opcine",
			okidac: `CREATE TRIGGER kvar_v_opcine BEFORE INSERT ON record_versions WHEN NEW.entity = 'municipalities' BEGIN SELECT RAISE(ABORT, 'kvar v opcine'); END`,
		},
		{
			ime:    "kvar upisa naselja",
			okidac: `CREATE TRIGGER kvar_naselja BEFORE UPDATE ON settlements BEGIN SELECT RAISE(ABORT, 'kvar naselja'); END`,
		},
		{
			ime:    "kvar verzije naselja",
			okidac: `CREATE TRIGGER kvar_v_naselja BEFORE INSERT ON record_versions WHEN NEW.entity = 'settlements' BEGIN SELECT RAISE(ABORT, 'kvar v naselja'); END`,
		},
		{
			ime:    "kvar upisa dionice",
			okidac: `CREATE TRIGGER kvar_dionice BEFORE UPDATE ON sections BEGIN SELECT RAISE(ABORT, 'kvar dionice'); END`,
		},
		{
			ime:    "kvar verzije dionice",
			okidac: `CREATE TRIGGER kvar_v_dionice BEFORE INSERT ON record_versions WHEN NEW.entity = 'sections' BEGIN SELECT RAISE(ABORT, 'kvar v dionice'); END`,
		},
		{
			ime:    "kvar izravnog azuriranja section_territories",
			okidac: `CREATE TRIGGER kvar_st BEFORE UPDATE ON section_territories BEGIN SELECT RAISE(ABORT, 'kvar st'); END`,
			direkt: true,
		},
	}

	for _, sc := range slucajevi {
		t.Run(sc.ime, func(t *testing.T) {
			baza, repo, pt := teritorijProbe(t)
			if sc.direkt {
				vezaDionice(t, baza, "v-dir", "B.34.1", pt.z1, pt.o1, pt.n1)
			} else {
				s1 := pt.n1
				sec := models.Section{
					Code: "B.34.1", AreaID: 34, SectorID: "B", Description: "prva", DescriptionCustom: true,
					Parts: []models.SectionPart{{Territories: []models.PartTerritory{{CountyID: pt.z1, MunicipalityID: pt.o1, SettlementID: &s1}}}},
				}
				nuzno(t, NewSectionRepository(baza, repo.rec).SaveSection(ctx, &sec))
			}

			verzijaPrije := brojRedaka(t, baza, `SELECT count(*) FROM record_versions`)
			if sc.okidac != "" {
				if _, err := baza.Exec(sc.okidac); err != nil {
					t.Fatal(err)
				}
			}

			zup := sc.zupID
			if zup == 0 {
				zup = pt.z2
			}
			m := &models.Municipality{ID: pt.o1, CountyID: zup, Name: "Bilje", Type: "OPĆINA"}
			if err := repo.UpdateMunicipality(ctx, m); err == nil {
				t.Fatalf("%s: očekivana greška, dobiven nil", sc.ime)
			}

			// Ništa se nije promijenilo
			gotM, err := getMunicipalityTx(ctx, baza, pt.o1)
			nuzno(t, err)
			if gotM.CountyID != pt.z1 {
				t.Errorf("općina promijenjena nakon kvara: county_id=%d", gotM.CountyID)
			}
			for _, sid := range []int{pt.n1, pt.n2} {
				gotS, err := getSettlementTx(ctx, baza, sid)
				nuzno(t, err)
				if gotS.CountyID != pt.z1 {
					t.Errorf("naselje %d promijenjeno nakon kvara: county_id=%d", sid, gotS.CountyID)
				}
			}
			if n := brojRedaka(t, baza, `SELECT count(*) FROM section_territories WHERE municipality_id = ? AND county_id != ?`, pt.o1, pt.z1); n != 0 {
				t.Errorf("section_territories promijenjen nakon kvara: %d redaka", n)
			}
			if v := brojRedaka(t, baza, `SELECT count(*) FROM record_versions`); v != verzijaPrije {
				t.Errorf("knjiga verzija promijenjena nakon kvara: prije %d, poslije %d", verzijaPrije, v)
			}
		})
	}
}

// Izravno upisana veza u section_territories (bez Parts u dionici) također se
// ažurira kad se općini promijeni županija, a zatvorena baza vraća grešku.
func TestUpdateMunicipalityIzravnaVezaIZatvorenaBaza(t *testing.T) {
	ctx := context.Background()
	baza, repo, pt := teritorijProbe(t)
	vezaDionice(t, baza, "v-dir", "B.34.1", pt.z1, pt.o1, pt.n1)

	m := &models.Municipality{ID: pt.o1, CountyID: pt.z2, Name: "Bilje", Type: "OPĆINA"}
	nuzno(t, repo.UpdateMunicipality(ctx, m))
	if n := brojRedaka(t, baza, `SELECT count(*) FROM section_territories WHERE municipality_id = ? AND county_id = ?`, pt.o1, pt.z2); n != 1 {
		t.Errorf("izravna veza nije prebačena u novu županiju: n=%d", n)
	}

	baza.Close()
	if err := repo.UpdateMunicipality(ctx, m); err == nil {
		t.Error("zatvorena baza mora vratiti grešku")
	}

	// Kvar čitanja settlements i section_territories vraća grešku i poništava transakciju
	for _, tablica := range []string{"section_territories", "settlements"} {
		b2, r2, pt2 := teritorijProbe(t)
		if tablica == "settlements" {
			if _, err := b2.Exec(`DROP TABLE section_territories`); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := b2.Exec(`DROP TABLE ` + tablica); err != nil {
			t.Fatal(err)
		}
		if err := r2.UpdateMunicipality(ctx, &models.Municipality{ID: pt2.o1, CountyID: pt2.z2, Name: "Bilje", Type: "OPĆINA"}); err == nil {
			t.Errorf("bez tablice %s mora vratiti grešku", tablica)
		}
		gotM, err := getMunicipalityTx(ctx, b2, pt2.o1)
		nuzno(t, err)
		if gotM.CountyID != pt2.z1 {
			t.Errorf("nakon kvara na %s općina mora ostati u županiji %d, dobiveno %d", tablica, pt2.z1, gotM.CountyID)
		}
	}
}
