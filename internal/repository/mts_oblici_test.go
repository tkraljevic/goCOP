package repository

import (
	"reflect"
	"slices"
	"testing"

	"gocop/internal/models"
)

// oblikSvugdje su oblici u kojima čitanja stanja vraćaju vrstu: skladište,
// teren, teren po obranama, dolasci na teren i put
func oblikSvugdje(t *testing.T, r *MtsRepository, vrstaID string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	dodaj := func(gdje, vrsta, oblik string) {
		if vrsta == vrstaID && !slices.Contains(out[gdje], oblik) {
			out[gdje] = append(out[gdje], oblik)
		}
	}
	skladiste, err := r.Stanje(ctxRaz, "", "", nil)
	nuzno(t, err)
	for _, s := range skladiste {
		dodaj("skladište", s.VrstaID, s.Oblik)
	}
	teren, err := r.StanjeNaTerenu(ctxRaz, "", "")
	nuzno(t, err)
	for _, s := range teren {
		dodaj("teren", s.VrstaID, s.Oblik)
	}
	obrane, err := r.StanjeNaTerenuPoObranama(ctxRaz, "")
	nuzno(t, err)
	for _, s := range obrane {
		dodaj("obrane", s.VrstaID, s.Oblik)
	}
	dolasci, err := r.DolasciNaTeren(ctxRaz, "", "")
	nuzno(t, err)
	for _, d := range dolasci {
		dodaj("dolasci", d.VrstaID, d.Oblik)
	}
	posiljke, err := r.ListPosiljke(ctxRaz, FiltarPosiljki{})
	nuzno(t, err)
	for _, p := range posiljke {
		dodaj("put", p.Slanje.VrstaID, p.Slanje.Oblik)
	}
	return out
}

// Oblik retka prometa čita se jednako u stanju, na terenu i na putu, po
// istom pravilu kao models.VrstaSredstva.VodiKao. Vrsta koje nema u katalogu
// ostaje kakva je zapisana.
func TestOblikPrometaCitaSeKakoSeVrstaVodi(t *testing.T) {
	for _, sl := range []struct {
		ime    string
		oblici string // kako stoji u tablici vrsta; prazno ime je vrsta bez retka
		vrsta  *models.VrstaSredstva
	}{
		{"zajedno", `null`, &models.VrstaSredstva{}},
		{"zajedno, prazan popis", `[]`, &models.VrstaSredstva{}},
		{"zajedno, stari zapis", ``, &models.VrstaSredstva{}},
		{"prazno i napunjeno", `["PRAZNO","PUNJENO"]`, &models.VrstaSredstva{Oblici: []string{models.OblikPrazno, models.OblikPunjeno}}},
		{"nije u katalogu", ``, nil},
	} {
		for _, zapisano := range []string{models.OblikOsnovni, models.OblikPrazno, models.OblikPunjeno, models.OblikNeispravno} {
			t.Run(sl.ime+" "+zapisano, func(t *testing.T) {
				n := noviCvor(t, "ured")
				repo := NewMtsRepository(n.db, n.rec)
				ocekivano := zapisano
				if sl.vrsta != nil {
					nuzno(t, repo.SaveVrsta(ctxRaz, &models.VrstaSredstva{ID: "probne-vrece", Grupa: models.GrupaMaterijal, Naziv: "Probne vreće", Jedinica: "kom", Aktivna: true}))
					_, err := n.db.Exec(`UPDATE mts_vrste SET oblici = ?`, sl.oblici)
					nuzno(t, err)
					ocekivano = sl.vrsta.VodiKao(zapisano)
				}
				sk := &models.Skladiste{Sektor: "B", AreaID: 16, Naziv: "Skladište Ribnjak", Aktivno: true}
				nuzno(t, repo.SaveSkladiste(ctxRaz, sk))
				redak := models.Promet{Datum: danMts(2026, 3, 1), VrstaID: "probne-vrece", Oblik: zapisano, Kolicina: 20, Vrsta: models.PrometPocetno, Sektor: "B"}
				uSkladistu, naTerenu, naPutu := redak, redak, redak
				uSkladistu.SkladisteID = sk.ID
				naTerenu.AreaID = 16
				naPutu.SkladisteID, naPutu.Kolicina, naPutu.VezaID, naPutu.PremaAreaID = sk.ID, -5, "put", 16
				nuzno(t, repo.SavePromet(ctxRaz, []models.Promet{uSkladistu, naTerenu, naPutu}))

				o := []string{ocekivano}
				zeljeno := map[string][]string{"skladište": o, "teren": o, "obrane": o, "dolasci": o, "put": o}
				if ima := oblikSvugdje(t, repo, "probne-vrece"); !reflect.DeepEqual(ima, zeljeno) {
					t.Errorf("zapisano %q čita se %q, očekivano svugdje %q", zapisano, ima, ocekivano)
				}
			})
		}
	}
}

// Vrsta i njezin promet mijenjaju se zajedno: kad se promet ne da upisati,
// ni vrsta se ne počne voditi prazno i napunjeno. Isto vrijedi i kad oblike
// dopunjuje pokretanje programa.
func TestSaveVrstaPrevodiPrometSveIliNista(t *testing.T) {
	katalog := func(r *MtsRepository) error {
		v, err := r.GetVrsta(ctxRaz, "box-barijera-1x1x1")
		nuzno(t, err)
		v.Oblici = []string{models.OblikPrazno, models.OblikPunjeno}
		return r.SaveVrsta(ctxRaz, v)
	}
	pokretanje := func(r *MtsRepository) error { return r.OsigurajKatalog(ctxRaz) }
	pukni := func(kad string) string {
		return `CREATE TRIGGER pukni BEFORE ` + kad + ` BEGIN SELECT RAISE(ABORT, 'pukni'); END`
	}
	for _, sl := range []struct {
		ime   string
		kvar  string
		upisi func(r *MtsRepository) error
	}{
		{"katalog, vrsta", pukni(`UPDATE ON mts_vrste`), katalog},
		{"katalog, vrsta u knjizi", pukni(`INSERT ON record_versions WHEN NEW.entity = 'mts_vrste'`), katalog},
		{"katalog, čitanje prometa", `ALTER TABLE mts_promet RENAME COLUMN napomena TO napomena_drugo`, katalog},
		{"katalog, redak prometa", pukni(`UPDATE ON mts_promet WHEN NEW.kolicina = 5`), katalog},
		{"pokretanje, redak prometa", pukni(`UPDATE ON mts_promet WHEN NEW.kolicina = 5`), pokretanje},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			n := noviCvor(t, "ured")
			repo := NewMtsRepository(n.db, n.rec)
			nuzno(t, repo.SaveVrsta(ctxRaz, &models.VrstaSredstva{ID: "box-barijera-1x1x1", Grupa: models.GrupaMaterijal, Naziv: "Box barijere 1x1x1", Jedinica: "m'", Aktivna: true}))
			_, err := n.db.Exec(`UPDATE mts_vrste SET updated_at = ?`, obliciUvedeni.AddDate(0, 0, -1))
			nuzno(t, err)
			sk := &models.Skladiste{Sektor: "B", AreaID: 16, Naziv: "Skladište Ribnjak", Aktivno: true}
			nuzno(t, repo.SaveSkladiste(ctxRaz, sk))
			redak := func(k float64) models.Promet {
				return models.Promet{Datum: danMts(2026, 3, 1), VrstaID: "box-barijera-1x1x1", Kolicina: k, Vrsta: models.PrometPocetno, Sektor: "B", SkladisteID: sk.ID}
			}
			nuzno(t, repo.SavePromet(ctxRaz, []models.Promet{redak(20), redak(5)}))
			prije := verzijaUKnjizi(t, n)
			_, err = n.db.Exec(sl.kvar)
			nuzno(t, err)

			if err := sl.upisi(repo); err == nil {
				t.Fatal("upis je prošao, a promet se nije dao prevesti")
			}
			if v, err := repo.GetVrsta(ctxRaz, "box-barijera-1x1x1"); err != nil || v.ImaOblike() {
				t.Errorf("vrsta je ipak promijenjena: %+v, %v", v, err)
			}
			var prevedeno int
			nuzno(t, n.db.QueryRow(`SELECT count(*) FROM mts_promet WHERE oblik <> ''`).Scan(&prevedeno))
			if prevedeno != 0 {
				t.Errorf("prevedeno redaka prometa: %d", prevedeno)
			}
			if poslije := verzijaUKnjizi(t, n); poslije != prije {
				t.Errorf("knjiga: %d verzija prije, %d poslije", prije, poslije)
			}
		})
	}
}
