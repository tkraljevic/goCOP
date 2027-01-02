package repository

import (
	"context"
	"math"
	"strconv"
	"strings"
	"testing"

	"gocop/internal/models"
)

const (
	najmanjiIzvedeniBroj = 100_000_000
	najveciIzvedeniBroj  = math.MaxInt32
)

func provjeriRasponBroja(t *testing.T, sto string, id int) {
	t.Helper()
	if id < najmanjiIzvedeniBroj || id > najveciIzvedeniBroj {
		t.Fatalf("%s ima broj %d izvan raspona [%d, %d]", sto, id, najmanjiIzvedeniBroj, najveciIzvedeniBroj)
	}
}

// Dva računala prije razmjene dodaju različita naselja, općine i županije:
// svako dobije svoj broj pa poslije dvosmjerne razmjene ostanu oba.
func TestDvaRacunalaRazliciteTeritorijalneJedinice(t *testing.T) {
	sNedovrsenima(t)
	a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
	terA := NewTerritoryRepository(a.db, a.rec)
	terB := NewTerritoryRepository(b.db, b.rec)

	// Različita naselja u istoj općini
	sA := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Selo Sjever"}
	sB := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Selo Jug"}
	nuzno(t, terA.CreateSettlement(ctxRaz, &sA))
	nuzno(t, terB.CreateSettlement(ctxRaz, &sB))
	provjeriRasponBroja(t, "naselje A", sA.ID)
	provjeriRasponBroja(t, "naselje B", sB.ID)
	if sA.ID == sB.ID {
		t.Fatalf("različita naselja dobila su isti broj %d", sA.ID)
	}

	// Različite općine u istoj županiji
	mA := models.Municipality{CountyID: osnovaZupanija, Name: "Donja Dolina", Type: "OPCINA"}
	mB := models.Municipality{CountyID: osnovaZupanija, Name: "Gornja Dolina", Type: "GRAD"}
	nuzno(t, terA.CreateMunicipality(ctxRaz, &mA))
	nuzno(t, terB.CreateMunicipality(ctxRaz, &mB))
	provjeriRasponBroja(t, "općina A", mA.ID)
	provjeriRasponBroja(t, "općina B", mB.ID)
	if mA.ID == mB.ID {
		t.Fatalf("različite općine dobile su isti broj %d", mA.ID)
	}

	// Različite županije
	cA := models.County{Code: "SZ", Name: "Sjeverna županija", Seat: "Sjevergrad"}
	cB := models.County{Code: "JZ", Name: "Južna županija", Seat: "Jugograd"}
	nuzno(t, terA.CreateCounty(ctxRaz, &cA))
	nuzno(t, terB.CreateCounty(ctxRaz, &cB))
	provjeriRasponBroja(t, "županija A", cA.ID)
	provjeriRasponBroja(t, "županija B", cB.ID)
	if cA.ID == cB.ID {
		t.Fatalf("različite županije dobile su isti broj %d", cA.ID)
	}

	// Razmjena u oba smjera
	razmijeni(t, a, b)
	razmijeni(t, b, a)

	for _, c := range []*cvor{a, b} {
		ter := NewTerritoryRepository(c.db, c.rec)
		naselja, err := ter.ListSettlements(ctxRaz, osnovaOpcina, 0, "")
		nuzno(t, err)
		if len(naselja) != 2 {
			t.Errorf("%s: očekivana 2 naselja, dobiveno %d (%+v)", c.ime, len(naselja), naselja)
		}
		opcine, err := ter.ListMunicipalities(ctxRaz, osnovaZupanija, "", "")
		nuzno(t, err)
		if len(opcine) != 3 {
			t.Errorf("%s: očekivane 3 općine, dobiveno %d (%+v)", c.ime, len(opcine), opcine)
		}
		zupanije, err := ter.ListCounties(ctxRaz)
		nuzno(t, err)
		if len(zupanije) != 3 {
			t.Errorf("%s: očekivane 3 županije, dobiveno %d (%+v)", c.ime, len(zupanije), zupanije)
		}
	}
}

// Dva računala upišu isto naselje, općinu ili županiju (i s različitim
// velikim slovima ili razmacima): dobiju isti broj i poslije razmjene ostane jedno.
func TestDvaRacunalaIsteTeritorijalneJedinice(t *testing.T) {
	sNedovrsenima(t)
	a, b := noviCvor(t, "ured"), noviCvor(t, "teren")
	terA := NewTerritoryRepository(a.db, a.rec)
	terB := NewTerritoryRepository(b.db, b.rec)

	sA := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Bistro Polje"}
	sB := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "  bistro   polje "}
	nuzno(t, terA.CreateSettlement(ctxRaz, &sA))
	nuzno(t, terB.CreateSettlement(ctxRaz, &sB))
	provjeriRasponBroja(t, "naselje", sA.ID)
	if sA.ID != sB.ID {
		t.Fatalf("isto naselje dobilo je različite brojeve: %d i %d", sA.ID, sB.ID)
	}

	mA := models.Municipality{CountyID: osnovaZupanija, Name: "Ravni Dol", Type: "OPCINA"}
	mB := models.Municipality{CountyID: osnovaZupanija, Name: "  RAVNI   dol ", Type: "OPCINA"}
	nuzno(t, terA.CreateMunicipality(ctxRaz, &mA))
	nuzno(t, terB.CreateMunicipality(ctxRaz, &mB))
	if mA.ID != mB.ID {
		t.Fatalf("ista općina dobila je različite brojeve: %d i %d", mA.ID, mB.ID)
	}

	cA := models.County{Code: "IZ", Name: "Istočna županija", Seat: "Istok"}
	cB := models.County{Code: "IZ", Name: " istočna   županija ", Seat: "Istok"}
	nuzno(t, terA.CreateCounty(ctxRaz, &cA))
	nuzno(t, terB.CreateCounty(ctxRaz, &cB))
	if cA.ID != cB.ID {
		t.Fatalf("ista županija dobila je različite brojeve: %d i %d", cA.ID, cB.ID)
	}

	razmijeni(t, a, b)
	razmijeni(t, b, a)

	for _, c := range []*cvor{a, b} {
		ter := NewTerritoryRepository(c.db, c.rec)
		naselja, err := ter.ListSettlements(ctxRaz, osnovaOpcina, 0, "")
		nuzno(t, err)
		if len(naselja) != 1 {
			t.Errorf("%s: očekivano 1 naselje, dobiveno %d", c.ime, len(naselja))
		}
		opcine, err := ter.ListMunicipalities(ctxRaz, osnovaZupanija, "", "")
		nuzno(t, err)
		if len(opcine) != 2 {
			t.Errorf("%s: očekivane 2 općine, dobiveno %d", c.ime, len(opcine))
		}
		zupanije, err := ter.ListCounties(ctxRaz)
		nuzno(t, err)
		if len(zupanije) != 2 {
			t.Errorf("%s: očekivane 2 županije, dobiveno %d", c.ime, len(zupanije))
		}
	}
}

// Kad se obriše zadnje dodano naselje, općina ili županija, novo ne smije
// dobiti broj obrisanog.
func TestBrisanjePaDodavanjeNePonavljaBroj(t *testing.T) {
	c := noviCvor(t, "ured")
	ter := NewTerritoryRepository(c.db, c.rec)
	ctx := context.Background()

	s1 := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Staro Naselje"}
	nuzno(t, ter.CreateSettlement(ctx, &s1))
	nuzno(t, ter.DeleteSettlement(ctx, s1.ID))

	s2 := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Novo Naselje"}
	nuzno(t, ter.CreateSettlement(ctx, &s2))
	if s2.ID == s1.ID {
		t.Fatalf("novo naselje dobilo je broj obrisanog: %d", s2.ID)
	}

	m1 := models.Municipality{CountyID: osnovaZupanija, Name: "Stara Općina", Type: "OPCINA"}
	nuzno(t, ter.CreateMunicipality(ctx, &m1))
	nuzno(t, ter.DeleteMunicipality(ctx, m1.ID))

	m2 := models.Municipality{CountyID: osnovaZupanija, Name: "Nova Općina", Type: "OPCINA"}
	nuzno(t, ter.CreateMunicipality(ctx, &m2))
	if m2.ID == m1.ID {
		t.Fatalf("nova općina dobila je broj obrisane: %d", m2.ID)
	}

	c1 := models.County{Code: "STZ", Name: "Stara županija", Seat: "Stari Grad"}
	nuzno(t, ter.CreateCounty(ctx, &c1))
	nuzno(t, ter.DeleteCounty(ctx, c1.ID))

	c2 := models.County{Code: "NVZ", Name: "Nova županija", Seat: "Novi Grad"}
	nuzno(t, ter.CreateCounty(ctx, &c2))
	if c2.ID == c1.ID {
		t.Fatalf("nova županija dobila je broj obrisane: %d", c2.ID)
	}
}

// Kad je osnovni broj zauzet drugim zapisom na površini ili u povijesti
// (uključujući obrisani zapis, drugi roditelj ili nečitljiv spomenik), uzima
// se sljedeći redni pokušaj; ponovno dodavanje istog obrisanog zapisa smije
// vratiti njegov broj.
func TestSudarBrojaTeritorijaISljedeciPokusaj(t *testing.T) {
	ctx := context.Background()

	t.Run("zauzet na površini drugim nazivom", func(t *testing.T) {
		c := noviCvor(t, "ured")
		ter := NewTerritoryRepository(c.db, c.rec)
		id0 := brojTeritorija(EntitySettlements, osnovaOpcina, "Zeleno Polje", 0)
		id1 := brojTeritorija(EntitySettlements, osnovaOpcina, "Zeleno Polje", 1)
		if _, err := c.db.Exec(`INSERT INTO settlements (id, municipality_id, county_id, name) VALUES (?, ?, ?, 'Drugo Ime')`,
			id0, osnovaOpcina, osnovaZupanija); err != nil {
			t.Fatal(err)
		}
		s := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Zeleno Polje"}
		nuzno(t, ter.CreateSettlement(ctx, &s))
		if s.ID != id1 {
			t.Fatalf("dobiven broj %d, očekivan drugi pokušaj %d", s.ID, id1)
		}
	})

	t.Run("zauzet u povijesti obrisanim zapisom drugog naziva", func(t *testing.T) {
		c := noviCvor(t, "ured")
		ter := NewTerritoryRepository(c.db, c.rec)
		id0 := brojTeritorija(EntitySettlements, osnovaOpcina, "Plavo Polje", 0)
		id1 := brojTeritorija(EntitySettlements, osnovaOpcina, "Plavo Polje", 1)
		if _, err := c.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at)
			VALUES ('01a00000-0000-7000-8000-000000000001', 'settlements', ?, 'ured', 1, ?, '2026-06-01T00:00:00Z')`,
			strconv.Itoa(id0), `{"id":`+strconv.Itoa(id0)+`,"municipality_id":801,"county_id":901,"name":"Bivše Selo"}`); err != nil {
			t.Fatal(err)
		}
		s := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Plavo Polje"}
		nuzno(t, ter.CreateSettlement(ctx, &s))
		if s.ID != id1 {
			t.Fatalf("dobiven broj %d, očekivan drugi pokušaj %d", s.ID, id1)
		}
	})

	t.Run("zauzet u povijesti drugim roditeljem za općinu i naselje", func(t *testing.T) {
		c := noviCvor(t, "ured")
		ter := NewTerritoryRepository(c.db, c.rec)

		// Općina istog naziva, ali u drugoj županiji
		mID0 := brojTeritorija(EntityMunicipalities, osnovaZupanija, "Bijeli Breg", 0)
		mID1 := brojTeritorija(EntityMunicipalities, osnovaZupanija, "Bijeli Breg", 1)
		if _, err := c.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at)
			VALUES ('01a00000-0000-7000-8000-000000000002', 'municipalities', ?, 'ured', 1, ?, '2026-06-01T00:00:00Z')`,
			strconv.Itoa(mID0), `{"id":`+strconv.Itoa(mID0)+`,"county_id":999,"name":"Bijeli Breg"}`); err != nil {
			t.Fatal(err)
		}
		m := models.Municipality{CountyID: osnovaZupanija, Name: "Bijeli Breg", Type: "OPCINA"}
		nuzno(t, ter.CreateMunicipality(ctx, &m))
		if m.ID != mID1 {
			t.Fatalf("općina dobila %d, očekivan %d", m.ID, mID1)
		}

		// Naselje istog naziva, ali u drugoj općini
		sID0 := brojTeritorija(EntitySettlements, osnovaOpcina, "Crveni Breg", 0)
		sID1 := brojTeritorija(EntitySettlements, osnovaOpcina, "Crveni Breg", 1)
		if _, err := c.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at)
			VALUES ('01a00000-0000-7000-8000-000000000003', 'settlements', ?, 'ured', 1, ?, '2026-06-01T00:00:00Z')`,
			strconv.Itoa(sID0), `{"id":`+strconv.Itoa(sID0)+`,"municipality_id":888,"county_id":901,"name":"Crveni Breg"}`); err != nil {
			t.Fatal(err)
		}
		s := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Crveni Breg"}
		nuzno(t, ter.CreateSettlement(ctx, &s))
		if s.ID != sID1 {
			t.Fatalf("naselje dobilo %d, očekivan %d", s.ID, sID1)
		}
	})

	t.Run("prazan ili nečitljiv spomenik bez ranijeg naziva drži broj zauzetim", func(t *testing.T) {
		c := noviCvor(t, "ured")
		ter := NewTerritoryRepository(c.db, c.rec)
		cID0 := brojTeritorija(EntityCounties, 0, "Maglovita županija", 0)
		cID1 := brojTeritorija(EntityCounties, 0, "Maglovita županija", 1)
		if _, err := c.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at)
			VALUES ('01a00000-0000-7000-8000-000000000004', 'counties', ?, 'ured', 1, '{}', '2026-06-01T00:00:00Z')`,
			strconv.Itoa(cID0)); err != nil {
			t.Fatal(err)
		}
		z := models.County{Code: "MG", Name: "Maglovita županija", Seat: "Maglovac"}
		nuzno(t, ter.CreateCounty(ctx, &z))
		if z.ID != cID1 {
			t.Fatalf("županija dobila %d, očekivan %d", z.ID, cID1)
		}
	})

	t.Run("ponovni upis istog obrisanog zapisa vraća njegov broj i uz prazan spomenik", func(t *testing.T) {
		c := noviCvor(t, "ured")
		ter := NewTerritoryRepository(c.db, c.rec)
		z := models.County{Code: "VZ", Name: "Vraćena županija", Seat: "Povratak"}
		nuzno(t, ter.CreateCounty(ctx, &z))
		prviID := z.ID
		nuzno(t, ter.DeleteCounty(ctx, prviID))
		// Dodaj i prazan spomenik povrh brisanja, da provjeri čitanje prethodne verzije
		if _, err := c.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at)
			VALUES ('01ff0000-0000-7000-8000-000000000005', 'counties', ?, 'ured', 1, 'null', '2026-06-02T00:00:00Z')`,
			strconv.Itoa(prviID)); err != nil {
			t.Fatal(err)
		}
		z2 := models.County{Code: "VZ", Name: "  VRAĆENA  županija ", Seat: "Povratak"}
		nuzno(t, ter.CreateCounty(ctx, &z2))
		if z2.ID != prviID {
			t.Fatalf("vraćena županija dobila %d, očekivan %d", z2.ID, prviID)
		}
	})
}

// Isto naselje ili općina koja već postoji na površini ponaša se jednako kao
// dosad (bez novog sukoba primarnog ključa), a županija s istom šifrom i
// dalje odbija upis.
func TestPostojeceNaseljeIZupanijaKaoDosad(t *testing.T) {
	c := noviCvor(t, "ured")
	ter := NewTerritoryRepository(c.db, c.rec)
	ctx := context.Background()

	s1 := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Isti Zasjelak"}
	s2 := models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Isti Zasjelak"}
	nuzno(t, ter.CreateSettlement(ctx, &s1))
	nuzno(t, ter.CreateSettlement(ctx, &s2))
	if s1.ID == s2.ID {
		t.Fatalf("ponovljeni upis dobio je isti broj %d", s1.ID)
	}

	z1 := models.County{Code: "DUP", Name: "Dupla županija", Seat: "Sjedište"}
	z2 := models.County{Code: "DUP", Name: "Dupla županija", Seat: "Sjedište"}
	nuzno(t, ter.CreateCounty(ctx, &z1))
	if err := ter.CreateCounty(ctx, &z2); err == nil || !strings.Contains(err.Error(), "greška pri dodavanju županije") {
		t.Fatalf("županija s istom šifrom mora i dalje javiti grešku, dobio: %v", err)
	}
}

// Kvarovi baze i knjige verzija pri dodavanju uredno vraćaju grešku i ne
// ostavljaju polovičan upis, a upit nad poviješću ide kroz indeks.
func TestDodavanjeTeritorijaGreskeIIndeks(t *testing.T) {
	ctx := context.Background()

	// EXPLAIN QUERY PLAN nad record_versions mora koristiti idx_versions_entity
	c := noviCvor(t, "ured")
	var plan strings.Builder
	rows, err := c.db.QueryContext(ctx, `EXPLAIN QUERY PLAN SELECT payload FROM record_versions
		WHERE entity = 'settlements' AND entity_id = '123456789' ORDER BY version_id DESC`)
	nuzno(t, err)
	defer rows.Close()
	for rows.Next() {
		var id, parent, notused int
		var detail string
		nuzno(t, rows.Scan(&id, &parent, &notused, &detail))
		plan.WriteString(detail)
		plan.WriteByte('\n')
	}
	if !strings.Contains(plan.String(), "idx_versions_entity") {
		t.Fatalf("upit nad poviješću ne koristi idx_versions_entity:\n%s", plan.String())
	}

	// Nedostupna knjiga verzija vraća grešku u sve tri Create funkcije
	cKvar := noviCvor(t, "ured")
	terKvar := NewTerritoryRepository(cKvar.db, cKvar.rec)
	if _, err := cKvar.db.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if err := terKvar.CreateCounty(ctx, &models.County{Code: "KV", Name: "Kvarna županija", Seat: "Kvar"}); err == nil {
		t.Error("CreateCounty bez record_versions nije javio grešku")
	}
	if err := terKvar.CreateMunicipality(ctx, &models.Municipality{CountyID: osnovaZupanija, Name: "Kvarna općina", Type: "OPCINA"}); err == nil {
		t.Error("CreateMunicipality bez record_versions nije javio grešku")
	}
	if err := terKvar.CreateSettlement(ctx, &models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Kvarno selo"}); err == nil {
		t.Error("CreateSettlement bez record_versions nije javio grešku")
	}

	// Neispravan strani ključ (INSERT error) u općini i naselju
	terOk := NewTerritoryRepository(c.db, c.rec)
	if err := terOk.CreateMunicipality(ctx, &models.Municipality{CountyID: 999999, Name: "Bez županije", Type: "OPCINA"}); err == nil {
		t.Error("CreateMunicipality s nepostojećom županijom nije javio grešku")
	}
	if err := terOk.CreateSettlement(ctx, &models.Settlement{MunicipalityID: 999999, CountyID: osnovaZupanija, Name: "Bez općine"}); err == nil {
		t.Error("CreateSettlement s nepostojećom općinom nije javio grešku")
	}

	// Zatvorena baza (BeginTx error)
	terZatv := NewTerritoryRepository(zatvorenaBaza(t), c.rec)
	if err := terZatv.CreateCounty(ctx, &models.County{Code: "ZT", Name: "Zatvorena", Seat: "S"}); err == nil {
		t.Error("CreateCounty na zatvorenoj bazi nije javio grešku")
	}
	if err := terZatv.CreateMunicipality(ctx, &models.Municipality{CountyID: osnovaZupanija, Name: "Zatvorena", Type: "OPCINA"}); err == nil {
		t.Error("CreateMunicipality na zatvorenoj bazi nije javio grešku")
	}
	if err := terZatv.CreateSettlement(ctx, &models.Settlement{MunicipalityID: osnovaOpcina, CountyID: osnovaZupanija, Name: "Zatvorena"}); err == nil {
		t.Error("CreateSettlement na zatvorenoj bazi nije javio grešku")
	}
}
