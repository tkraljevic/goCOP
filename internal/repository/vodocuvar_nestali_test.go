package repository

import (
	"encoding/json"
	"slices"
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

// Vodočuvar i rukovoditeljica pišu isti dan svatko na svojem računalu. Kad
// oba teksta stoje na listu, na popisu nema ništa i list se sažme. Isto je i
// kad je prvom računalu sat bio naprijed; tada uz zadnju verziju ostaje i
// zadnja koju druga računala već primaju, dok zadnja ne dođe na red.
func TestTekstKojiJeNaListuNijeNaPopisu(t *testing.T) {
	for ime, naprijed := range map[string]time.Duration{"točan sat": 0, "sat naprijed": 2 * time.Hour} {
		a, b := noviCvor(t, "laptop"), noviCvor(t, "posluzitelj")
		nacrtIve(t, a, "obilazak nasipa", time.Now())
		kasnijiList(t, a, a.ime, time.Now())
		if naprijed == 0 {
			nacrtSUpisom(t, b, "pojačati ophodnju", time.Now())
		} else {
			prodjeVrijeme(t, a, -naprijed)
			primiIzBuducnosti(t, a, b)
			l := jedanListIve(t, b)
			l.Upisi = append(l.Upisi, upisAne("pojačati ophodnju", time.Now()))
			sadrzaj, err := json.Marshal(l)
			nuzno(t, err)
			zadnja, err := b.rec.Latest(ctxRaz, EntityVodocuvarski, l.ID)
			nuzno(t, err)
			nuzno(t, primiPaket(t, b, ledger.Version{VersionID: oznakaU(time.Now().Add(-time.Minute), 1), Entity: EntityVodocuvarski, EntityID: l.ID,
				NodeID: "ured", Supersedes: zadnja.VersionID, Payload: sadrzaj, CreatedAt: time.Now().UTC(), SchemaVersion: 1, Channel: listChannel(&l)}))
			if n, err := b.rec.NepregledaniIspravci(ctxRaz); err != nil || len(n) != 1 {
				t.Fatalf("%s: ispravak nije u poretku ispred: %v %v", ime, n, err)
			}
			kasnijiList(t, b, "ured", time.Now())
		}
		for _, n := range []*cvor{a, b} {
			posalji(t, a, b)
			posalji(t, b, a)
			if l := jedanListIve(t, n); l.Opis != "obilazak nasipa" || !imaUpis(l, "pojačati ophodnju") {
				t.Errorf("%s, %s: list %+v", ime, n.ime, l)
			}
			if p := nestaliNa(t, n); len(p) != 0 {
				t.Errorf("%s, %s: na popisu je %+v", ime, n.ime, p)
			}
		}
		// sazetList sažme knjigu: ostaju zadnja verzija lista (prije sažimanja
		// upiše se složen list, pa je nova) i uz nju samo verzije uz
		sazetList := func(kad string, uz ...string) {
			t.Helper()
			prije := oznakeListaIve(t, b)
			sazmi(t, b)
			zadnja, err := b.rec.Latest(ctxRaz, EntityVodocuvarski, models.IDListaVodocuvara(ivoIvic, danIve))
			nuzno(t, err)
			if zadnja.VersionID < prije[len(prije)-1] {
				t.Errorf("%s, %s: zadnja verzija %s je starija od one prije sažimanja", ime, kad, zadnja.VersionID)
			}
			if o, zeli := oznakeListaIve(t, b), append(uz, zadnja.VersionID); !slices.Equal(o, zeli) {
				t.Errorf("%s, %s: ostale su verzije %v, a trebaju %v", ime, kad, o, zeli)
			}
			if p := nestaliNa(t, b); len(p) != 0 {
				t.Errorf("%s, %s: na popisu je %+v", ime, kad, p)
			}
			if l := jedanListIve(t, b); l.Opis != "obilazak nasipa" || !imaUpis(l, "pojačati ophodnju") {
				t.Errorf("%s, %s: list %+v", ime, kad, l)
			}
		}
		if naprijed == 0 {
			sazetList("sažimanje")
			continue
		}
		// zadnju druga računala danas ne primaju, pa uz nju ostaje i zadnja
		// koju primaju
		prije := oznakeListaIve(t, b)
		primljiva := zadnjaDoDanas(t, prije)
		if primljiva == "" || primljiva == prije[len(prije)-1] {
			t.Fatalf("%s: zadnja verzija nije iz budućnosti: %v", ime, prije)
		}
		sazetList("sažimanje", primljiva)
		// kad zadnja dođe na red, dovoljna je sama
		prodjeVrijeme(t, b, naprijed+time.Hour)
		sazetList("sažimanje nakon što zadnja dođe na red")
	}
}

// oznakeListaIve su oznake verzija lista Ive za 14. 10. u knjizi, redom
func oznakeListaIve(t *testing.T, c *cvor) []string {
	t.Helper()
	h, err := c.rec.History(ctxRaz, EntityVodocuvarski, models.IDListaVodocuvara(ivoIvic, danIve))
	nuzno(t, err)
	var out []string
	for _, v := range h {
		out = append(out, v.VersionID)
	}
	slices.Sort(out)
	return out
}

// zadnjaDoDanas je zadnja od poredanih oznaka koju razmjena danas prima
func zadnjaDoDanas(t *testing.T, oznake []string) string {
	t.Helper()
	zadnja := ""
	for _, o := range oznake {
		if kad, ok := ledger.VrijemeOznake(o); ok && !kad.After(time.Now().Add(ledger.NajviseUnaprijed)) {
			zadnja = o
		}
	}
	return zadnja
}

// kasnijiList upisuje u knjigu list za idući dan koji je računalo napisalo
// kasnije: sažimanje čuva zadnju verziju svakog računala u kanalu, pa Ivin
// list za 14. 10. ne smije biti ona
func kasnijiList(t *testing.T, c *cvor, racunalo string, kad time.Time) {
	t.Helper()
	l := listIve("sutradan")
	l.Datum = danIve.AddDate(0, 0, 1)
	l.ID = models.IDListaVodocuvara(ivoIvic, l.Datum)
	sadrzaj, err := json.Marshal(l)
	nuzno(t, err)
	nuzno(t, primiPaket(t, c, ledger.Version{VersionID: oznakaU(kad.Add(time.Second), 9), Entity: EntityVodocuvarski, EntityID: l.ID,
		NodeID: racunalo, Payload: sadrzaj, CreatedAt: kad.UTC(), SchemaVersion: 1, Channel: listChannel(l)}))
}

// primiIzBuducnosti prenosi verzije mimo ograde razmjene, koja verziju više
// od 5 min ispred sata prima tek kad joj dođe vrijeme
func primiIzBuducnosti(t *testing.T, a, b *cvor) {
	t.Helper()
	verzije, err := a.rec.SinceByNode(ctxRaz, a.ime, listChannel(listIve("")), "", 0)
	nuzno(t, err)
	nuzno(t, primiPaket(t, b, verzije...))
}

// Tekst koji je vodočuvar sam promijenio ili izbrisao nije izgubljen, ni kad
// ga je prije toga mijenjao na drugom računalu
func TestVlastitaIzmjenaListaNijeNaPopisu(t *testing.T) {
	for ime, prije := range map[string]func(t *testing.T, c *cvor){
		"točan sat":          func(t *testing.T, c *cvor) { nacrtIve(t, c, "obilazak", time.Now().Add(-time.Hour)) },
		"izgubljen ispravak": func(t *testing.T, c *cvor) { povijestIve(t, c, 2*time.Hour, false, "obilazak i košnja") },
	} {
		c := noviCvor(t, "posluzitelj")
		repo := NewVodocuvarRepository(c.db, c.rec)
		prije(t, c)
		l := jedanListIve(t, c)
		napisano := time.Now().Add(3 * time.Hour)
		l.Opis, l.NapisanoAt = "samo košnja", &napisano
		nuzno(t, repo.Save(ctxRaz, &l))
		if p := nestaliNa(t, c); len(p) != 0 || jedanListIve(t, c).Opis != "samo košnja" {
			t.Errorf("%s: nakon izmjene na popisu %+v, list %+v", ime, p, jedanListIve(t, c))
		}
		l = jedanListIve(t, c)
		napisano = napisano.Add(time.Minute)
		l.Opis, l.NapisanoAt = "", &napisano
		nuzno(t, repo.Save(ctxRaz, &l))
		if p := nestaliNa(t, c); len(p) != 0 || jedanListIve(t, c).Opis != "" {
			t.Errorf("%s: nakon brisanja teksta na popisu %+v, list %+v", ime, p, jedanListIve(t, c))
		}
		nuzno(t, repo.Delete(ctxRaz, l.ID))
		if p := nestaliNa(t, c); len(p) != 0 || len(listoviIve(t, c)) != 0 {
			t.Errorf("%s: nakon brisanja lista na popisu %+v, listova %d", ime, p, len(listoviIve(t, c)))
		}
	}
}

// Ispravak koji nitko nije pregledao zadrži samo svoj list; ostali se
// listovi iste noći sažmu
func TestNepregledanIspravakZadrzavaSamoSvojList(t *testing.T) {
	c := noviCvor(t, "posluzitelj")
	povijestIve(t, c, 2*time.Hour, false, "obilazak i košnja")
	repo := NewVodocuvarRepository(c.db, c.rec)
	drugi := listIve("prvi tekst")
	drugi.Datum = danIve.AddDate(0, 0, 1)
	for _, opis := range []string{"prvi tekst", "drugi tekst", "treći tekst"} {
		drugi.Opis = opis
		nuzno(t, repo.Save(ctxRaz, drugi))
	}
	sazmi(t, c)
	var drugih int
	nuzno(t, c.db.QueryRow(`SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityVodocuvarski, drugi.ID).Scan(&drugih))
	if n := verzijeListaIve(t, c); n != 3 || drugih != 1 {
		t.Errorf("list s ispravkom ima %d verzija, očekivane 3; drugi list %d, očekivana 1", n, drugih)
	}
}

// Pregledan ispravak sljedeća noć makne iz knjige. Na popis se ne vraća ni
// nakon ponovnog pokretanja ni kad ga pošalje računalo na kojem ga još nitko
// nije pregledao.
func TestPregledanIspravakListaNeVracaSe(t *testing.T) {
	a, b := noviCvor(t, "posluzitelj"), noviCvor(t, "ured")
	ispravak := povijestIve(t, a, time.Minute, false, "obilazak i košnja")
	kasnijiList(t, a, "laptop-a", time.Now())
	kasnijiList(t, a, "laptop-b", time.Now().Add(time.Millisecond))
	posalji(t, a, b)
	if na, nb := nestaliNa(t, a), nestaliNa(t, b); len(na) != 1 || len(nb) != 1 {
		t.Fatalf("prije pregleda na popisu %d i %d", len(na), len(nb))
	}
	nuzno(t, a.rec.OznaciPregledanim(ctxRaz, ispravak, "Ana Anić"))
	if n := nestaliNa(t, b); len(n) != 1 {
		t.Errorf("oznaka vrijedi i na drugom računalu: %+v", n)
	}
	sazmi(t, a)
	if n := verzijeListaIve(t, a); n != 1 {
		t.Errorf("nakon pregleda list ima %d verzija, očekivana 1", n)
	}
	provjeri := func(kad string) {
		t.Helper()
		if p := nestaliNa(t, a); len(p) != 0 {
			t.Errorf("%s: na popisu je %+v", kad, p)
		}
		if l := jedanListIve(t, a); l.Opis != "obilazak" || !imaUpis(l, "pregledati nasip") {
			t.Errorf("%s: list %+v", kad, l)
		}
	}
	provjeri("nakon sažimanja")
	a.rec = ledger.New(a.db, a.ime)
	_, err := ReplaySurface(ctxRaz, a.db, a.rec)
	nuzno(t, err)
	provjeri("nakon ponovnog pokretanja")
	posalji(t, b, a)
	provjeri("nakon razmjene")
	sazmi(t, a)
	provjeri("nakon druge noći")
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
	if n, err := nepregledaniListova(ctxRaz, c.db, c.rec); err != nil || len(n) != 0 {
		t.Errorf("izvornik lista vodi se kao list: %v %v", n, err)
	}
	losa := []ledger.Version{{Payload: []byte(`"nije list"`)}}
	if _, err := jeLiNestaloSLista(losa, &nacrt); err == nil {
		t.Error("nečitljiva verzija: bez greške")
	}
}
