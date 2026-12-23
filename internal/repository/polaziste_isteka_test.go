package repository

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Kad računalo s ključem prvi put potpisuje postojeća prava, istek koji je
// dužnosti upisao popravak ne potpisuje se: ostala računala dobivaju zadnju
// dužnost s čitljivim istekom, a na računalu s ključem ona ostaje istekla dok
// administrator ne odluči. Bez takve ranije verzije ne potpisuje se ništa.
// Isto vrijedi kad je neispravna verzija u međuvremenu obrisana iz knjige.
func TestPocetnoStanjeBezIstekaIzPopravka(t *testing.T) {
	for _, s := range []struct{ imaRaniju, obrisana bool }{{true, false}, {false, false}, {true, true}, {false, true}} {
		imaRaniju := s.imaRaniju
		t.Run(fmt.Sprintf("ranija verzija %v, neispravna obrisana %v", imaRaniju, s.obrisana), func(t *testing.T) {
			m := novaMrezaBezPrijelaza(t, laptopMreze)
			k, b := m.kljucem, m.ostala[0]
			racuni := NewUserRepository(k.db, k.rec)
			u := noviRacun("iva")
			nuzno(t, racuni.CreateUser(&u, nil))
			rok := time.Now().AddDate(1, 0, 0).UTC().Truncate(time.Second)
			d := models.Duty{ID: uuid.New(), UserID: u.ID, Title: "Zamjena", Role: models.RoleNationalDeputy, ScopeType: models.ScopeAll,
				IsTemporary: true, ExpiresAt: &rok, Rok: &rok}
			nuzno(t, racuni.AddDuty(&d))
			if !imaRaniju {
				_, err := k.db.Exec(`DELETE FROM record_versions WHERE entity_id = ?`, d.ID.String())
				nuzno(t, err)
			}
			v := verzijaZa(t, EntityDuties, d.ID.String(), noviVid(t), d)
			var polja map[string]any
			nuzno(t, json.Unmarshal(v.Payload, &polja))
			polja["expires_at"] = nemoguceVrijeme
			sadrzaj, err := json.Marshal(polja)
			nuzno(t, err)
			v.Payload, v.CreatedAt = sadrzaj, time.Now()
			izravnoUKnjigu(t, k.db, v)
			_, err = k.db.Exec(`UPDATE duties SET expires_at = ? WHERE id = ?`, godina10000, d.ID.String())
			nuzno(t, err)

			popravi(t, k)
			if s.obrisana {
				_, err = k.db.Exec(`UPDATE record_versions SET created_at = ? WHERE version_id = ?`, godina10000, v.VersionID)
				nuzno(t, err)
				n, err := k.rec.ObrisiNeispravne(ctxRaz, time.Now())
				if err != nil || n != 1 {
					t.Fatalf("obrisano %d (%v)", n, err)
				}
			}
			_, err = PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis)
			nuzno(t, err)
			obnovi(t, k)
			if vrijediDuznost(t, k, u.ID) {
				t.Error("na računalu s ključem dužnost opet vrijedi")
			}
			potvrde := potvrdeUKnjizi(t, k, d.ID.String())
			if (len(potvrde) == 1) != imaRaniju {
				t.Errorf("potpisano je %d stanja dužnosti", len(potvrde))
			}
			posalji(t, k, b)
			obnovi(t, b)
			if vrijediDuznost(t, b, u.ID) != imaRaniju {
				t.Errorf("na drugom računalu dužnost vrijedi %v", !imaRaniju)
			}
			// razlika među računalima negdje se vidi: čeka odluku, a kad
			// neispravne verzije više nema, piše na Održavanju baze
			popis, err := PopravljenaVremena(ctxRaz, k.db)
			nuzno(t, err)
			ceka := imaRaniju && !s.obrisana
			if len(popis) != 1 || popis[0].Drugdje != (imaRaniju && s.obrisana) || (popis[0].Stanje == PopravljenoCeka) != ceka || (len(cekaju(t, k)) == 1) != ceka {
				t.Errorf("Održavanje baze: %+v, čeka %d", popis, len(cekaju(t, k)))
			}
			if !imaRaniju || !s.obrisana {
				return
			}
			jucer := time.Now().AddDate(0, 0, -1)
			d.ExpiresAt, d.Rok, d.IsActive = &jucer, &jucer, true
			nuzno(t, m.racuni(k).UpdateDuty(&d))
			posalji(t, k, b)
			popis, err = PopravljenaVremena(ctxRaz, k.db)
			nuzno(t, err)
			if vrijediDuznost(t, b, u.ID) || len(popis) != 1 || popis[0].Drugdje {
				t.Errorf("nakon novog roka: drugdje vrijedi %v, popis %+v", vrijediDuznost(t, b, u.ID), popis)
			}
		})
	}
}

// Obrisana dužnost i ona novija od popravljene nisu stanje prije isteka
func TestStanjePrijeIstekaPreskace(t *testing.T) {
	prva, druga, trag, poslije := noviVid(t), noviVid(t), noviVid(t), noviVid(t)
	d := models.Duty{ID: uuid.New(), Role: models.RoleNationalDeputy, IsActive: true}
	verzije := []ledger.Version{verzijaZa(t, EntityDuties, "x", prva, d), verzijaZa(t, EntityDuties, "x", druga, d), verzijaZa(t, EntityDuties, "x", poslije, d)}
	verzije[1].Archived = true
	v, prava := polazistePrijeIsteka(verzije, trag)
	if v == nil || v.VersionID != prva || prava != pravaDuznosti(d) {
		t.Errorf("stanje prije isteka: %+v %s", v, prava)
	}
	if v, prava := polazistePrijeIsteka(verzije[1:], trag); v != nil || prava != "" {
		t.Errorf("nema stanja, a dobiveno je %+v", v)
	}
}

// Oznaka bez vremena ili s vremenom iz budućnosti ne daje dužnosti rok koji
// još traje
func TestIstekPoOznaciBezVremena(t *testing.T) {
	buduca := uuid.Must(uuid.NewV7())
	copy(buduca[:6], []byte{0xf0, 0, 0, 0, 0, 0})
	for _, id := range []string{"", "nije-oznaka", buduca.String()} {
		if kad := istekPoOznaci(id); kad.After(bezVremena) {
			t.Errorf("%q: istek %v", id, kad)
		}
	}
	id := noviVid(t)
	kad, _ := ledger.VrijemeOznake(id)
	if istek := istekPoOznaci(id); !istek.Before(time.Now()) || !istek.Equal(kad.Add(-ledger.NajviseUnaprijed-time.Minute)) {
		t.Errorf("istek %v za oznaku od %v", istek, kad)
	}
}

// Greška baze usred popravka javlja se i ništa od te tablice ne ostaje
// napola popravljeno
func TestPopravakVremenaJavljaGreskeBaze(t *testing.T) {
	for opis, s := range map[string]struct{ kvar, tablica, stupac string }{
		"list se ne da složiti": {`CREATE TRIGGER kvar BEFORE UPDATE ON vodocuvarski_listovi WHEN old.created_at LIKE '10000%' BEGIN SELECT RAISE(ABORT, 'kvar'); END`, EntityVodocuvarski, "created_at"},
		"zapis o listu ostaje":  {`CREATE TRIGGER kvar BEFORE DELETE ON popravljena_vremena BEGIN SELECT RAISE(ABORT, 'kvar'); END`, EntityVodocuvarski, "created_at"},
		"knjiga bez sadržaja":   {`ALTER TABLE record_versions RENAME COLUMN payload TO x`, EntityDuties, "expires_at"},
		"trag se ne da upisati": {`DROP TABLE istek_popravkom`, EntityDuties, "expires_at"},
	} {
		t.Run(opis, func(t *testing.T) {
			c := noviCvor(t, "ured")
			var id string
			if s.tablica == EntityDuties {
				_, id = racunIDuznost(t, c, vrijemePunila)
				v := verzijaZa(t, EntityDuties, id, noviVid(t), map[string]any{"id": id, "is_active": true, "expires_at": nemoguceVrijeme})
				izravnoUKnjigu(t, c.db, v)
			} else {
				l := models.VodocuvarskiList{UserID: osnovaKorisnik.String(), Sektor: "B", AreaID: 16, Datum: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)}
				nuzno(t, NewVodocuvarRepository(c.db, c.rec).Save(ctxRaz, &l))
				id = l.ID
			}
			pokvariVremena(t, c, praviloZa(t, s.tablica), id, godina10000, s.stupac)
			_, err := c.db.Exec(s.kvar)
			nuzno(t, err)
			if _, err := PopraviNecitljivaVremena(ctxRaz, c.db); err == nil {
				t.Fatal("greška nije javljena")
			}
			if redak := tekstRetka(t, c, s.tablica, "id", id); redak == nil || redak[s.stupac] != godina10000.String() {
				t.Errorf("redak nakon greške: %v", redak)
			}
		})
	}
}

// Vrijeme izmjene upisano u račun i vrijeme nastanka verzije zamjenjuju se
// kao i ostala
func TestZamjenaVremenaIzmjeneRacuna(t *testing.T) {
	id := noviVid(t)
	kad, _ := ledger.VrijemeOznake(id)
	uv := userVersion{User: models.User{CreatedAt: vrijemePunila, UpdatedAt: vrijemePunila}, Izmjena: &models.IzmjenaZapisa{Kad: godina10000}}
	if !popraviVremenaRacuna(&uv, id) || !uv.Izmjena.Kad.Equal(kad) || !uv.CreatedAt.Equal(vrijemePunila) {
		t.Errorf("račun nakon zamjene: %v, nastao %v", uv.Izmjena.Kad, uv.CreatedAt)
	}
	v, err := sIspravnimVremenima(ledger.Version{Entity: EntityUsers, VersionID: id, CreatedAt: godina10000, Archived: true})
	if err != nil || !v.CreatedAt.Equal(kad) {
		t.Errorf("verzija nakon zamjene: %v (%v)", v.CreatedAt, err)
	}
}

// Dužnost s tragom popravka i sadržajem koji nije zapis ostaje kakva jest, a
// greške čitanja se javljaju
func TestTragIstekaGreske(t *testing.T) {
	c := noviCvor(t, "ured")
	_, id := racunIDuznost(t, c, vrijemePunila)
	trag := noviVid(t)
	popravi(t, c)
	nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
		nuzno(t, zapamtiIstekPopravkom(ctxRaz, tx, id, trag))
		v := ledger.Version{Entity: EntityDuties, EntityID: id, Payload: json.RawMessage(`[]`)}
		if ima, err := uzIstekPopravkom(ctxRaz, tx, v, ""); err != nil || string(ima.Payload) != "[]" {
			t.Errorf("sadržaj %s (%v)", ima.Payload, err)
		}
		_, err := tx.Exec(`DROP TABLE istek_popravkom`)
		nuzno(t, err)
		if _, _, err := polaziste(ctxRaz, tx, ogradePrava[EntityDuties], EntityDuties, id, "", stanjePrava{}); err == nil {
			t.Error("greška čitanja traga nije javljena")
		}
		return nil
	}))
	izravnoUKnjigu(t, c.db, verzijaZa(t, EntityDuties, id, trag, map[string]any{"id": id}))
	_, err := c.db.Exec(`UPDATE record_versions SET created_at = 'nije vrijeme' WHERE version_id = ?`, trag)
	nuzno(t, err)
	nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
		if _, err := verzijeZapisaTx(ctxRaz, tx, EntityDuties, id); err == nil || !strings.Contains(err.Error(), trag) {
			t.Errorf("greška %v", err)
		}
		return nil
	}))
	nuzno(t, c.db.Close())
	if _, err := popraviTablicu(ctxRaz, c.db, praviloZa(t, EntityDuties), time.Now()); err == nil {
		t.Error("popravak nad zatvorenom bazom bez greške")
	}
	if _, err := pravaKaoUKnjizi(ctxRaz, c.db, id); err == nil {
		t.Error("usporedba nad zatvorenom bazom bez greške")
	}
	if _, err := ReplaySurface(ctxRaz, c.db, c.rec); err == nil {
		t.Error("obnova nad zatvorenom bazom bez greške")
	}
}

// Račun koji ranije nije prošao, a knjiga o njemu ima samo verziju s
// nečitljivim vremenom, dolazi na površinu sa sljedećom primjenom
func TestNedovrsenRacunUzNecitljivoVrijeme(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "ured")
	u := noviRacun("iva")
	izravnoUKnjigu(t, c.db, verzijaZa(t, EntityUsers, u.ID.String(), noviVid(t), userVersion{User: u}))
	bezIspravneVerzije(t, c, EntityUsers, u.ID.String())
	nedovrseni.Lock()
	nedovrseni.kljucevi[EntityUsers+"|"+u.ID.String()] = true
	nedovrseni.Unlock()
	nuzno(t, ApplyVersions(ctxRaz, c.db, c.rec, nil))
	if stupacRacuna(t, c, u.ID, "username") != "iva" || nedovrsen(EntityUsers+"|"+u.ID.String()) {
		t.Error("račun i dalje čeka")
	}
}
