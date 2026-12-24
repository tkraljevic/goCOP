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

// zapisaniPromet su retci prometa kako stoje u tablici i sve njihove verzije
func zapisaniPromet(t *testing.T, n *cvor) (redci []models.Promet, verzija int) {
	t.Helper()
	redci, err := NewMtsRepository(n.db, n.rec).ListPromet(ctxRaz, FiltarPrometa{})
	nuzno(t, err)
	nuzno(t, n.db.QueryRow(`SELECT count(*) FROM record_versions WHERE entity = ?`, EntityMtsPromet).Scan(&verzija))
	return redci, verzija
}

// Promijeni li se u katalogu kako se vrsta vodi, upisani promet ostaje
// netaknut, i kad oblike dopuni pokretanje programa. Nova verzija retka bila
// bi novija od brisanja s drugog računala i vratila bi obrisano. U stanju se
// stari promet ipak čita po novom.
func TestSaveVrstaIPokretanjeNeDirajuPromet(t *testing.T) {
	const barijera = "box-barijera-1x1x1"
	podjela := func(v *models.VrstaSredstva) { v.Oblici = []string{models.OblikPrazno, models.OblikPunjeno} }
	napomena := func(v *models.VrstaSredstva) { v.Napomena = "nova napomena" }
	izmjene := func(redom ...func(v *models.VrstaSredstva)) func(r *MtsRepository) error {
		return func(r *MtsRepository) error {
			for _, promijeni := range redom {
				v, err := r.GetVrsta(ctxRaz, barijera)
				nuzno(t, err)
				promijeni(v)
				nuzno(t, r.SaveVrsta(ctxRaz, v))
			}
			return nil
		}
	}
	for _, sl := range []struct {
		ime    string
		upisi  func(r *MtsRepository) error
		stanje string
	}{
		{"uključeno u katalogu", izmjene(podjela), models.OblikPrazno},
		{"uključeno, pa nova napomena", izmjene(podjela, napomena), models.OblikPrazno},
		{"samo napomena", izmjene(napomena), models.OblikOsnovni},
		{"pokretanje dopuni oblike", func(r *MtsRepository) error { return r.OsigurajKatalog(ctxRaz) }, models.OblikPrazno},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			n := noviCvor(t, "ured")
			repo := NewMtsRepository(n.db, n.rec)
			nuzno(t, repo.SaveVrsta(ctxRaz, &models.VrstaSredstva{ID: barijera, Grupa: models.GrupaMaterijal, Naziv: "Box barijere 1x1x1", Jedinica: "m'", Aktivna: true}))
			_, err := n.db.Exec(`UPDATE mts_vrste SET updated_at = ?`, obliciUvedeni.AddDate(0, 0, -1))
			nuzno(t, err)
			sk := &models.Skladiste{Sektor: "B", AreaID: 16, Naziv: "Skladište Ribnjak", Aktivno: true}
			nuzno(t, repo.SaveSkladiste(ctxRaz, sk))
			redak := models.Promet{Datum: danMts(2026, 3, 1), VrstaID: barijera, Kolicina: 20, Vrsta: models.PrometPocetno, Sektor: "B"}
			uSkladistu, naTerenu := redak, redak
			uSkladistu.SkladisteID, naTerenu.AreaID = sk.ID, 16
			nuzno(t, repo.SavePromet(ctxRaz, []models.Promet{uSkladistu, naTerenu}))
			prije, verzijaPrije := zapisaniPromet(t, n)

			nuzno(t, sl.upisi(repo))
			nuzno(t, repo.OsigurajKatalog(ctxRaz)) // i sljedeće pokretanje

			poslije, verzijaPoslije := zapisaniPromet(t, n)
			if verzijaPrije != 2 || verzijaPoslije != verzijaPrije {
				t.Errorf("verzija prometa u knjizi: %d prije, %d poslije", verzijaPrije, verzijaPoslije)
			}
			if !reflect.DeepEqual(prije, poslije) {
				t.Errorf("promet je promijenjen:\n%+v\n%+v", prije, poslije)
			}
			if ima := oblikSvugdje(t, repo, barijera); !reflect.DeepEqual(ima["skladište"], []string{sl.stanje}) || !reflect.DeepEqual(ima["teren"], []string{sl.stanje}) {
				t.Errorf("stanje se čita %v, očekivano %q", ima, sl.stanje)
			}
		})
	}
}
