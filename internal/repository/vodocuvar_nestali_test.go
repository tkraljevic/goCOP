package repository

import (
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// povijestIve upisuje u knjigu verzije Ivina lista za 14. 10.: bilješku koje
// u kasnijima nema, zadnju verziju s laptopa-b kojem je sat naprijed i
// ispravak s laptopa-a. List kakav vrijedi zato nije nijedna od verzija.
// Vraća oznaku ispravka.
func povijestIve(t *testing.T, c *cvor, naprijed time.Duration, brisanje bool, ispravak string) string {
	t.Helper()
	id, sad := models.IDListaVodocuvara(ivoIvic, danIve), time.Now().Add(-time.Hour)
	upisi := func(kad time.Time, n int, cvor, prije string, arhivirana bool, opis string, upisi ...models.UpisRukovoditelja) string {
		l := listIve(opis)
		l.ID, l.Upisi = id, upisi
		if opis != "" {
			l.NapisanoAt = &kad
		}
		sadrzaj, err := json.Marshal(l)
		nuzno(t, err)
		v := ledger.Version{VersionID: oznakaU(kad, n), Entity: EntityVodocuvarski, EntityID: id, NodeID: cvor, Supersedes: prije,
			Archived: arhivirana, Payload: sadrzaj, CreatedAt: sad.UTC(), SchemaVersion: 1, Channel: listChannel(l)}
		nuzno(t, primiPaket(t, c, v))
		return v.VersionID
	}
	upisi(sad.Add(-time.Minute), 1, "laptop-a", "", false, "", upisAne("pregledati nasip", sad))
	zadnja := upisi(sad.Add(naprijed), 2, "laptop-b", "", false, "obilazak")
	return upisi(sad.Add(time.Second), 3, "laptop-a", zadnja, brisanje, ispravak)
}

// sazmi sažima cijelu knjigu, kao s rokom iza kojeg su sve verzije
func sazmi(t *testing.T, c *cvor) {
	t.Helper()
	ostariVerzije(t, c)
	_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().AddDate(0, 0, -90))
	nuzno(t, err)
}

// Ispravak lista koji se ne vidi ostaje u knjizi i na popisu kroz svako
// sažimanje. Tek kad je pregledan, list se upiše kakav vrijedi i sažme.
func TestSazimanjeCuvaNepregledanIspravakLista(t *testing.T) {
	for ime, brisanje := range map[string]bool{"brisanje": true, "drugi opis": false} {
		c := noviCvor(t, "posluzitelj")
		ispravak := povijestIve(t, c, 2*time.Hour, brisanje, "obilazak i košnja")
		for noc := 1; noc <= 2; noc++ {
			sazmi(t, c)
			if n := verzijeListaIve(t, c); n != 3 {
				t.Errorf("%s: nakon %d. sažimanja %d verzija, očekivane 3", ime, noc, n)
			}
			if p := nestaliNa(t, c); len(p) != 1 || p[0].Ispravak.VersionID != ispravak {
				t.Errorf("%s: popis nakon %d. sažimanja: %+v", ime, noc, p)
			}
		}
		nuzno(t, c.rec.OznaciPregledanim(ctxRaz, ispravak, "Ana Anić"))
		sazmi(t, c)
		_, err := ReplaySurface(ctxRaz, c.db, c.rec)
		nuzno(t, err)
		if l := jedanListIve(t, c); l.Opis != "obilazak" || !imaUpis(l, "pregledati nasip") {
			t.Errorf("%s: list nakon pregleda: %+v", ime, l)
		}
		if p := nestaliNa(t, c); len(p) != 0 {
			t.Errorf("%s: popis nakon pregleda: %+v", ime, p)
		}
	}
}

// Dva računala sažmu isti list, svako za sebe, pa razmijene verzije: ni na
// jednom više nema što upisati, koliko god se puta ponovilo
func TestSazimanjeListaNaDvaRacunalaStane(t *testing.T) {
	a, b := noviCvor(t, "laptop"), noviCvor(t, "posluzitelj")
	predajIvu(t, a, "obilazak nasipa")
	nacrtSUpisom(t, b, "pojačati ophodnju", time.Date(2026, time.October, 14, 22, 0, 0, 0, models.Zagreb))
	isteKnjige(t, a, b)
	for _, c := range []*cvor{a, b} {
		if n, err := NewVodocuvarRepository(c.db, c.rec).UpisiSlozeneListove(ctxRaz); err != nil || n != 1 {
			t.Fatalf("%s: prvi upis %d %v", c.ime, n, err)
		}
	}
	isteKnjige(t, a, b)
	verzija := verzijeListaIve(t, a)
	for range 3 {
		for _, c := range []*cvor{a, b} {
			if n, err := NewVodocuvarRepository(c.db, c.rec).UpisiSlozeneListove(ctxRaz); err != nil || n != 0 {
				t.Errorf("%s: ponovni upis %d %v", c.ime, n, err)
			}
		}
		if l := isteKnjige(t, a, b); !l.Predan() || !imaUpis(l, "pojačati ophodnju") {
			t.Errorf("list: %+v", l)
		}
	}
	if n := verzijeListaIve(t, b); n != verzija || n != 4 {
		t.Errorf("verzija lista: %d i %d, očekivane 4", verzija, n)
	}
}

// Nova verzija lista staje iza verzije do dana ispred sata, pa se upiše
// jednom. Iza one iz daljeg vremena ne bi bila zadnja: list se ne upisuje i
// ostaje cijeli.
func TestSazimanjeListaSVerzijomIspredSata(t *testing.T) {
	for _, p := range []struct {
		naprijed time.Duration
		upisano  int
	}{{4 * time.Hour, 1}, {40 * time.Hour, 0}} {
		c := noviCvor(t, "posluzitelj")
		nuzno(t, c.rec.OznaciPregledanim(ctxRaz, povijestIve(t, c, p.naprijed, false, "obilazak i košnja"), "Ana Anić"))
		repo := NewVodocuvarRepository(c.db, c.rec)
		for noc, ocekivano := range []int{p.upisano, 0, 0} {
			if n, err := repo.UpisiSlozeneListove(ctxRaz); err != nil || n != ocekivano {
				t.Errorf("%s ispred sata, %d. put: upisano %d, očekivano %d, %v", p.naprijed, noc+1, n, ocekivano, err)
			}
		}
		zadnja, err := c.rec.Latest(ctxRaz, EntityVodocuvarski, models.IDListaVodocuvara(ivoIvic, danIve))
		nuzno(t, err)
		if nova := zadnja.NodeID == "posluzitelj"; nova != (p.upisano == 1) {
			t.Errorf("%s ispred sata: zadnja verzija je s čvora %s", p.naprijed, zadnja.NodeID)
		}
		sazmi(t, c)
		if l := jedanListIve(t, c); l.Opis != "obilazak" || !imaUpis(l, "pregledati nasip") {
			t.Errorf("%s ispred sata: list %+v", p.naprijed, l)
		}
		if p.upisano == 0 && verzijeListaIve(t, c) != 3 {
			t.Errorf("list s verzijom iz dalekog vremena je sažet na %d verzija", verzijeListaIve(t, c))
		}
	}
}

// Koji ispravak lista je izgubljen, a koji je u listu kakav vrijedi
func TestNestaloSLista(t *testing.T) {
	kad := time.Now()
	nacrt, predan := *listIve("obilazak"), *listIve("obilazak nasipa")
	predan.PredanoAt = &kad
	sBiljeskom := nacrt
	sBiljeskom.Upisi = []models.UpisRukovoditelja{upisAne("pregledati nasip", kad)}
	drugi := *listIve("košnja")
	for _, p := range []struct {
		opis     string
		ispravak models.VodocuvarskiList
		brisanje bool
		slozen   *models.VodocuvarskiList
		nestalo  bool
	}{
		{"drugi opis", drugi, false, &nacrt, true},
		{"samo bilješka", sBiljeskom, false, &nacrt, false},
		{"brisanje nacrta", nacrt, true, &nacrt, true},
		{"brisanje nacrta uz predan list", nacrt, true, &predan, false},
		{"nacrt uz predan list", drugi, false, &predan, false},
		{"predan list drugog potpisa", predan, false, &nacrt, false},
		{"upis u obrisan list", nacrt, false, nil, true},
		{"brisanje obrisanog lista", nacrt, true, nil, false},
	} {
		sadrzaj, err := json.Marshal(p.ispravak)
		nuzno(t, err)
		if n, err := nestaloSLista(ledger.Version{Payload: sadrzaj, Archived: p.brisanje}, p.slozen); err != nil || n != p.nestalo {
			t.Errorf("%s: %v %v", p.opis, n, err)
		}
	}
	c := noviCvor(t, "posluzitelj")
	parVerzija{entitet: EntityVodocuvarskiIzvornici, zapis: models.IDListaVodocuvara(ivoIvic, danIve), vidi: `{}`, pisalo: `{"x":1}`}.upisi(t, c, 1)
	if n, err := nepregledaniListova(ctxRaz, c.rec); err != nil || len(n) != 0 {
		t.Errorf("izvornik lista vodi se kao list: %v %v", n, err)
	}
	losa := []ledger.Version{{Payload: []byte(`"nije list"`)}}
	if _, err := jeLiNestaloSLista(losa, &nacrt); err == nil {
		t.Error("nečitljiva verzija: bez greške")
	}
}
