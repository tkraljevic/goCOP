package repository

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// Upis kote vode čita letvu, jer o njezinoj nuli ovisi što stoji na površini.
// Kad se zapis letve ne da pročitati, upis se odbija i ništa ne ostaje.

// pokvariLetvu u zapis letve stavi vrijednost koja se ne da pročitati
func pokvariLetvu(t *testing.T, baza *sql.DB, id string) {
	t.Helper()
	_, err := baza.Exec(`UPDATE stations SET latitude = 'nije broj' WHERE id = ?`, id)
	nuzno(t, err)
}

// ostaloIsto izvede radnju i provjeri da je odbijena s očekivanom greškom, a
// da na površini i u knjizi nije ostalo ništa
func ostaloIsto(t *testing.T, opis string, baza *sql.DB, treba string, radnja func() error) {
	t.Helper()
	const povrsina = `SELECT COALESCE(GROUP_CONCAT(z, ';'), '') FROM (SELECT id || ' ' || station_id || ' ' || COALESCE(level_cm, '-') || ' ' || COALESCE(kota_cm, '-') AS z FROM readings ORDER BY id)`
	stanje := func() (redci string, verzija int) {
		nuzno(t, baza.QueryRow(povrsina).Scan(&redci))
		return redci, brojRedaka(t, baza, `SELECT COUNT(*) FROM record_versions`)
	}
	prije, verzijaPrije := stanje()
	if err := radnja(); err == nil || !strings.Contains(err.Error(), treba) {
		t.Errorf("%s: greška %v, a treba reći %q", opis, err, treba)
	}
	if poslije, verzija := stanje(); poslije != prije || verzija != verzijaPrije {
		t.Errorf("%s: odbijen upis ostavio je trag: %q umjesto %q, verzija %d umjesto %d", opis, poslije, prije, verzija, verzijaPrije)
	}
}

func TestKotaSeNeUpisujeBezLetve(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st, druga := jezerceNa(t, c), jezerceNa(t, c, func(s *models.Station) { s.Code, s.Name = "brestik", "Brestik" })
	hep := jezerceNa(t, c, func(s *models.Station) { s.Code, s.Name, s.KotaNM = "gvb-izmisljena", "Izmišljena", true })
	rd := ocitanjeJezerca(t, c, st.ID, 21638)
	naDrugoj := ocitanjeJezerca(t, c, druga.ID, 21640)
	for _, id := range []uuid.UUID{st.ID, hep.ID} {
		pokvariLetvu(t, c.db, id.String())
	}
	repo := NewReadingRepository(c.db, c.rec)
	novo := func(letva uuid.UUID, izvor string) models.Reading {
		return models.Reading{ID: uuid.New(), StationID: letva.String(), MeasuredAt: kadJezerce.Add(time.Hour), LevelCm: cmPreko(21645),
			Jedinica: models.JedinicaM, Source: izvor, Origin: "proba"}
	}
	uvezi := func(letva uuid.UUID) func() error {
		return func() error {
			_, err := repo.ImportBatch(ctxRaz, []models.Reading{novo(letva, models.ReadingSourceImport)})
			return err
		}
	}
	const citanje = "nije broj"
	for _, k := range []struct {
		opis, treba string
		radnja      func() error
	}{
		{"novo očitanje", "letva očitanja: ", func() error {
			n := novo(st.ID, models.ReadingSourceManual)
			return repo.Create(ctxRaz, &n)
		}},
		{"ispravak", "letva očitanja: ", func() error {
			n := novo(st.ID, models.ReadingSourceManual)
			n.ID = rd.ID
			return repo.Update(ctxRaz, &n)
		}},
		{"skupni unos", citanje, uvezi(st.ID)},
		{"skupni unos na letvu HEP-a", "letva očitanja: ", uvezi(hep.ID)},
		{"prijem s drugog računala", "letva očitanja: ", func() error {
			id := uuid.NewString()
			return primijeniUTx(t, c, ledger.Version{Entity: EntityReadings, EntityID: id,
				Payload: []byte(`{"id":"` + id + `","station_id":"` + st.ID.String() + `","measured_at":"` + time.Now().UTC().Format(time.RFC3339) + `","level_cm":21645,"jedinica":"m"}`)})
		}},
		{"premještanje na tu letvu", citanje, func() error {
			_, err := repo.PremjestiNaLetvu(ctxRaz, naDrugoj.StationID, st.ID.String())
			return err
		}},
	} {
		ostaloIsto(t, k.opis, c.db, k.treba, k.radnja)
	}
}

// Preko objekta kota ide na letvu: kad se ona ne da pročitati, ne upiše se ni
// očitanje objekta.
func TestKotaPrekoObjektaBezLetve(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	pokvariLetvu(t, o.db, o.gornja)
	rd := ocitanjeObjekta(o.ustava, cmPreko(21638), cmPreko(120))
	rd.Jedinica = models.JedinicaM
	ostaloIsto(t, "upis preko objekta", o.db, "letva očitanja: ", func() error { return o.repo.Create(ctxRaz, rd) })
}

// Ispravak ne prepisuje očitanje čiji se dosadašnji zapis ne da pročitati:
// ne zna se koju je kotu imalo.
func TestIspravakNecitljivogOcitanja(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	rd := ocitanjeJezerca(t, c, jezerceNa(t, c).ID, 21638)
	_, err := c.db.Exec(`UPDATE readings SET temp_c = 'nije broj' WHERE id = ?`, rd.ID.String())
	nuzno(t, err)
	repo := NewReadingRepository(c.db, c.rec)
	ostaloIsto(t, "ispravak", c.db, "nije broj", func() error {
		tx, err := c.db.BeginTx(ctxRaz, nil)
		nuzno(t, err)
		defer tx.Rollback()
		n := *rd
		n.LevelCm = cmPreko(21645)
		if _, err := repo.prepisi(ctxRaz, tx, &n); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// Ispravak preuzetog očitanja s kotom i njegovo vraćanje čitaju letvu: kad se
// ne da pročitati, sve ostaje kako je bilo.
func TestIspravakKoteBezLetve(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, c)
	rd := ocitanjeJezerca(t, c, st.ID, 21638, func(r *models.Reading) { r.Source, r.Origin = models.ReadingSourceImport, "proba" })
	repo := NewReadingRepository(c.db, c.rec)
	nova := 21640.0
	ispravi := func(stara float64, nova *float64) error {
		return repo.IspraviPreuzeta(ctxRaz, IspravakOcitanja{Radnja: RadnjaZamijeni, Uvjet: UvjetSve},
			[]StavkaIspravka{{ID: rd.ID.String(), Letva: st.Code, Kad: rd.MeasuredAt, Stara: stara, Nova: nova}}, "p-proba", time.Now())
	}
	nuzno(t, ispravi(21638, &nova))
	pokvariLetvu(t, c.db, st.ID.String())
	ostaloIsto(t, "ispravak", c.db, "letva očitanja: ", func() error { return ispravi(21640, &nova) })
	ostaloIsto(t, "vraćanje", c.db, "letva očitanja: ", func() error {
		_, _, err := repo.PlanVracanja(ctxRaz, []LetvaIspravka{{ID: st.ID.String(), Sifra: st.Code}}, kadJezerce.Add(-time.Hour), kadJezerce.Add(time.Hour), false, "")
		return err
	})
}

// Kota nule i preračunata očitanja upisuju se zajedno: kad preračun ne prođe,
// ni letva ne dobije nulu.
func TestNulaSeNeUpisujeBezPreracuna(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, c)
	rd := ocitanjeJezerca(t, c, st.ID, 21638)
	zabraniUpis(t, c, "UPDATE", "readings")
	repo := NewStationRepository(c.db, c.rec)
	s, err := repo.GetStationByID(ctxRaz, st.ID)
	nuzno(t, err)
	nulaTrst(kotaNule(210))(s)
	ostaloIsto(t, "upis nule", c.db, "preračun kote u vodostaj: ", func() error { return repo.UpdateStation(ctxRaz, s) })
	if s, err = repo.GetStationByID(ctxRaz, st.ID); err != nil || s.ZeroDatum != nil {
		t.Errorf("letva je ipak dobila nulu: %v, %v", s.ZeroDatum, err)
	}
	provjeriVodostaj(t, "bez nule", c, rd.ID, 21638, 21638, true)
}

// Letva stigla s drugog računala, a površina je ne prima.
func TestPrijemLetveKojuPovrsinaNePrima(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	zabraniUpis(t, c, "INSERT", "stations")
	id := uuid.NewString()
	ostaloIsto(t, "prijem letve", c.db, "površina ne prima", func() error {
		return primijeniUTx(t, c, ledger.Version{Entity: EntityStations, EntityID: id, Payload: []byte(`{"id":"` + id + `","name":"Jezerce"}`)})
	})
}

// Očitanje premješteno na letvu s drugom nulom računa se po njezinoj nuli, a
// u knjizi ostaje upisana kota.
func TestPremjestenaKotaPoNuliNoveLetve(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	stara := jezerceNa(t, c, nulaTrst(kotaNule(210)))
	nova := jezerceNa(t, c, nulaTrst(kotaNule(212)), func(s *models.Station) { s.Code, s.Name = "brestik", "Brestik" })
	kota := ocitanjeJezerca(t, c, stara.ID, 21638)
	uCm := ocitanjeJezerca(t, c, stara.ID, 640, func(r *models.Reading) {
		r.MeasuredAt, r.Jedinica = kadJezerce.Add(24*time.Hour), models.JedinicaCm
	})
	provjeriVodostaj(t, "prije", c, kota.ID, 638, 21638, true)
	n, err := NewReadingRepository(c.db, c.rec).PremjestiNaLetvu(ctxRaz, stara.ID.String(), nova.ID.String())
	if err != nil || n != 2 {
		t.Fatalf("premješteno %d, %v", n, err)
	}
	provjeriVodostaj(t, "kota na novoj letvi", c, kota.ID, 438, 21638, true)
	provjeriVodostaj(t, "vodostaj u cm na novoj letvi", c, uCm.ID, 640, 640, true)
}

// Dok na letvi nitko nije birao jedinicu, nema ni zadnje.
func TestZadnjaJedinicaLetve(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, c, nulaTrst(kotaNule(210)))
	repo := NewReadingRepository(c.db, c.rec)
	provjeri := func(opis, treba string) {
		t.Helper()
		if j, err := repo.ZadnjaJedinica(ctxRaz, st.ID.String()); err != nil || j != treba {
			t.Errorf("%s: %q, %v; treba %q", opis, j, err, treba)
		}
	}
	upisi := func(poslije time.Duration, jedinica string) {
		ocitanjeJezerca(t, c, st.ID, 640, func(r *models.Reading) { r.MeasuredAt, r.Jedinica = kadJezerce.Add(poslije), jedinica })
	}
	provjeri("bez očitanja", "")
	upisi(0, "")
	provjeri("jedinica nije birana", "")
	upisi(time.Hour, models.JedinicaM)
	upisi(2*time.Hour, models.JedinicaCm)
	upisi(3*time.Hour, "")
	provjeri("zadnja birana", models.JedinicaCm)
	pokvareno := NewReadingRepository(c.db, c.rec)
	nuzno(t, c.db.Close())
	if j, err := pokvareno.ZadnjaJedinica(ctxRaz, st.ID.String()); err == nil || j != "" {
		t.Errorf("zatvorena baza: %q, %v", j, err)
	}
}

func TestJeJutarnjiCOP(t *testing.T) {
	for _, k := range []struct {
		izvor, vrsta string
		jutarnji     bool
	}{{"cop", "jutarnji", true}, {"cop", "srednjak", false}, {"dhmz", "jutarnji", false}, {"", "", false}} {
		if j := JeJutarnjiCOP(models.SpojenaVrijednost{Izvor: k.izvor, Vrsta: k.vrsta}); j != k.jutarnji {
			t.Errorf("izvor %q, vrsta %q: jutarnji %v, a treba %v", k.izvor, k.vrsta, j, k.jutarnji)
		}
	}
}
