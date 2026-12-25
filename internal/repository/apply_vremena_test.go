package repository

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// nemoguceVrijeme je u zapisu godina 9999., a u UTC-u već godina 10000.: u
// JSON stane, a iz baze se više ne da pročitati
const nemoguceVrijeme = "9999-12-31T23:30:00-05:00"

// sNemogucimVremenima je sadržaj u kojem su sva vremena zamijenjena
// nemogućim; javlja i koliko ih je
func sNemogucimVremenima(t *testing.T, sadrzaj []byte) (json.RawMessage, int) {
	t.Helper()
	var x any
	d := json.NewDecoder(bytes.NewReader(sadrzaj))
	d.UseNumber()
	nuzno(t, d.Decode(&x))
	n := 0
	var zamijeni func(any) any
	zamijeni = func(x any) any {
		switch x := x.(type) {
		case map[string]any:
			for k, e := range x {
				x[k] = zamijeni(e)
			}
		case []any:
			for i, e := range x {
				x[i] = zamijeni(e)
			}
		case string:
			if _, err := time.Parse(time.RFC3339Nano, x); err == nil {
				n++
				return nemoguceVrijeme
			}
		}
		return x
	}
	b, err := json.Marshal(zamijeni(x))
	nuzno(t, err)
	return b, n
}

// kljucReda je oznaka zapisa u obliku u kojem je na površini
func kljucReda(t *testing.T, s slucajRazmjene, id string) any {
	t.Helper()
	if !s.broj {
		return id
	}
	n, err := strconv.Atoi(id)
	nuzno(t, err)
	return n
}

// Na površini stoji zadnja ispravna verzija zapisa, kojim god redom stigle
// ispravna i ona s nemogućim vremenom u sadržaju, i nakon obnove površine iz
// knjige. Nova ispravna verzija zatim ide na površinu, a brisanje vrijedi i s
// nemogućim vremenom u sadržaju. Spomenik s nemogućim vremenom nastanka ne
// miče ništa. Za račune i dužnosti vrijedi drugo pravilo
// (TestNecitljivoVrijemePrava).
//
// Predan dnevni list iznimka je kod brisanja: miče ga samo brisanje koje nosi
// isti potpis predaje (pokriva), a uz nemoguće vrijeme predaje to nije.
func TestNemoguceVrijemeNeIdeNaPovrsinu(t *testing.T) {
	zaSlucajeveRazmjene(t)
	sVremenom := 0
	for _, s := range slucajeviRazmjene() {
		if nosiPrava(s.entitet) {
			continue
		}
		t.Run(s.entitet, func(t *testing.T) {
			a := noviCvor(t, "ured")
			s.napravi(t, a)
			id := jedinoIzKnjige(t, a, s.entitet)
			arg := kljucReda(t, s, id)
			ispravne, err := a.rec.Since(ctxRaz, "", 0)
			nuzno(t, err)
			top, err := a.rec.Latest(ctxRaz, s.entitet, id)
			nuzno(t, err)
			izvedena := func(p json.RawMessage) ledger.Version {
				v := *top
				v.VersionID, v.NodeID, v.Payload = noviVid(t), "laptop", p
				return v
			}
			los, n := sNemogucimVremenima(t, top.Payload)
			if n == 0 {
				t.Skip("zapis nema vremena")
			}
			kriva := izvedena(los)
			if s.entitet == EntitySections {
				// dionica vremena nosi i čita kao tekst, pa se svako da pročitati
				b := noviCvor(t, "server")
				primi(t, b, append([]ledger.Version{kriva}, ispravne...))
				if x, err := s.procitaj(t, b, id, los); err != nil || prazno(x) {
					t.Errorf("dionica s nemogućim vremenom ne da se pročitati: %v %v", x, err)
				}
				return
			}
			sVremenom++
			for ime, paketi := range map[string][][]ledger.Version{
				"ispravna pa neispravna": {ispravne, {kriva}},
				"neispravna pa ispravna": {{kriva}, ispravne},
				"zajedno":                {append([]ledger.Version{kriva}, ispravne...)},
			} {
				t.Run(ime, func(t *testing.T) {
					b, uzor := noviCvor(t, "server"), noviCvor(t, "server")
					primi(t, uzor, ispravne)
					treba := redak(t, uzor, s, arg)
					stoji := func(kad string) {
						t.Helper()
						if ima := redak(t, b, s, arg); ima == nil || !reflect.DeepEqual(ima, treba) {
							t.Errorf("%s: na površini %v\ntreba %v", kad, ima, treba)
						}
					}
					for _, p := range paketi {
						primi(t, b, p)
					}
					stoji("nakon primanja")
					_, err := ReplaySurface(ctxRaz, b.db, b.rec)
					nuzno(t, err)
					_, err = ObnoviPovrsinu(ctxRaz, b.db, b.rec)
					nuzno(t, err)
					stoji("nakon obnove")

					spomenik := izvedena(top.Payload)
					spomenik.Archived = true
					spomenik.CreatedAt, err = time.Parse(time.RFC3339, nemoguceVrijeme)
					nuzno(t, err)
					izravnoUKnjigu(t, b.db, spomenik)
					nuzno(t, ApplyVersions(ctxRaz, b.db, b.rec, []ledger.Version{spomenik}))
					_, err = ReplaySurface(ctxRaz, b.db, b.rec)
					nuzno(t, err)
					_, err = ObnoviPovrsinu(ctxRaz, b.db, b.rec)
					nuzno(t, err)
					stoji("nakon spomenika s nemogućim vremenom nastanka")

					nova := izvedena(top.Payload)
					primi(t, b, []ledger.Version{nova})
					stoji("nakon nove ispravne")
					if v, ide, err := verzijaZaPovrsinu(ctxRaz, b.rec, nova); err != nil || !ide || v.VersionID != nova.VersionID {
						t.Errorf("na površinu ide %s (%v, %v), a nova ispravna je %s", v.VersionID, ide, err, nova.VersionID)
					}

					brisanje := izvedena(los)
					brisanje.Archived = true
					primi(t, b, []ledger.Version{brisanje})
					ostaje := s.bezArhiviranja != "" || s.entitet == EntityVodocuvarski
					if ima := redak(t, b, s, arg); (ima != nil) != ostaje {
						t.Errorf("nakon brisanja s nemogućim vremenom u sadržaju: %v", ima)
					}
				})
			}
		})
	}
	if sVremenom < 48 {
		t.Errorf("vremena ima samo %d entiteta", sVremenom)
	}
}

// vremenaIspravna gleda sva vremena koja se zapisuju, u ugniježđenim
// zapisima, popisima, mapama i iza pokazivača, a rubovi godina 1. i 9999.
// prolaze.
func TestVremenaIspravnaUgnijezdena(t *testing.T) {
	los, err := time.Parse(time.RFC3339, nemoguceVrijeme)
	nuzno(t, err)
	type unutra struct{ Kad *time.Time }
	type zapis struct {
		Popis   []unutra
		Polje   [2]unutra
		Mapa    map[string]unutra
		Bilo    any
		Bajtovi []byte
		skriven time.Time
	}
	u := unutra{Kad: &los}
	for ime, z := range map[string]zapis{
		"popis": {Popis: []unutra{{}, u}}, "polje": {Polje: [2]unutra{{}, u}}, "mapa": {Mapa: map[string]unutra{"a": u}}, "bilo što": {Bilo: u},
	} {
		if vremenaIspravna(&z) {
			t.Errorf("%s: nemoguće vrijeme nije nađeno", ime)
		}
	}
	prva, zadnja := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	dobar := zapis{Popis: []unutra{{Kad: &prva}, {}}, Mapa: map[string]unutra{"a": {Kad: &zadnja}}, Bilo: 1, Bajtovi: []byte("x"), skriven: los}
	if !vremenaIspravna(&dobar) || !vremenaIspravna((*zapis)(nil)) {
		t.Error("ispravna vremena nisu prošla")
	}
}

// Ovjeren akt ostaje kakav jest kad stigne kasnija ovjera istog akta s
// nemogućim vremenom.
func TestAktOstajeUzOvjeruSNemogucimVremenom(t *testing.T) {
	pravi, _ := ovjerenAktIDrugaOznaka(t)
	a := *teret[models.Akt](t, pravi.Payload)
	a.Potpis = "potpis druge ovjere"
	kriva := verzijaZa(t, EntityAkti, a.ID, noviVid(t), a)
	kriva.Payload = bytes.Replace(kriva.Payload, []byte("2026-10-06T03:00:00+02:00"), []byte(nemoguceVrijeme), 1)
	if !bytes.Contains(kriva.Payload, []byte(nemoguceVrijeme)) {
		t.Fatalf("sadržaj: %s", kriva.Payload)
	}
	baza, repo := bazaAkata(t)
	for _, v := range []ledger.Version{pravi, kriva} {
		_, err := repo.rec.Apply(ctxRaz, []ledger.Version{v})
		nuzno(t, err)
		nuzno(t, ApplyVersions(ctxRaz, baza, repo.rec, []ledger.Version{v}))
	}
	ostajeOvjeren(t, repo, "nakon neispravne ovjere")
	if x, err := repo.GetAkt(ctxRaz, a.ID); err != nil || x.Potpis != "potpis B-1/2026" {
		t.Errorf("akt %+v %v", x, err)
	}
}

// Nacrt dnevnog lista briše i brisanje s nemogućim vremenom u sadržaju.
func TestNacrtListaBriseSeUzNemoguceVrijeme(t *testing.T) {
	for _, vrijeme := range []string{nemoguceVrijeme, "0000-06-01T00:00:00Z"} {
		c := noviCvor(t, "b")
		napisano := time.Date(2026, 3, 14, 9, 0, 0, 0, time.UTC)
		datum := time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)
		l := models.VodocuvarskiList{ID: models.IDListaVodocuvara("osoba-1", datum), UserID: "osoba-1", Datum: datum, Opis: "obilazak", NapisanoAt: &napisano}
		primi(t, c, []ledger.Version{verzijaZa(t, EntityVodocuvarski, l.ID, noviVid(t), l)})
		if !imaRedak(t, c, "vodocuvarski_listovi", l.ID) {
			t.Fatal("nacrt nije na površini")
		}
		brisanje := verzijaZa(t, EntityVodocuvarski, l.ID, noviVid(t), l)
		brisanje.Archived = true
		brisanje.Payload, _ = sNemogucimVremenima(t, brisanje.Payload)
		brisanje.Payload = bytes.ReplaceAll(brisanje.Payload, []byte(nemoguceVrijeme), []byte(vrijeme))
		primi(t, c, []ledger.Version{brisanje})
		if imaRedak(t, c, "vodocuvarski_listovi", l.ID) {
			t.Errorf("%s: nacrt je ostao na površini", vrijeme)
		}
	}
}

// Verziju s nemogućim vremenom nastanka ili s takvim vremenom veze u zapisu
// računala površina ne prima ni kad joj dođe mimo knjige.
func TestIstaOznakaGledaVremena(t *testing.T) {
	ispravna := verzijaZa(t, "peers", "laptop", noviVid(t), map[string]string{"node_id": "laptop"})
	for ime, v := range map[string]ledger.Version{
		"nastanak":  sNemogucimNastankom(t, ispravna),
		"spomenik":  sNemogucimNastankom(t, spomenikOd(ispravna)),
		"last_seen": verzijaZa(t, "peers", "laptop", noviVid(t), map[string]string{"node_id": "laptop", "last_seen": nemoguceVrijeme}),
		"last_sync": verzijaZa(t, "peers", "laptop", noviVid(t), map[string]string{"node_id": "laptop", "last_sync": nemoguceVrijeme}),
	} {
		if istaOznaka(v) {
			t.Errorf("%s: verzija bi otišla na površinu", ime)
		}
	}
	if !istaOznaka(ispravna) {
		t.Error("ispravna verzija ne bi otišla na površinu")
	}
}

// Dnevni list kojem je nemoguće samo vrijeme pisanja, a datum ispravan, nosi
// pravu oznaku, ali na površinu ne ide.
func TestListSNemogucimVremenomPisanja(t *testing.T) {
	c := noviCvor(t, "ured")
	datum := time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)
	l := models.VodocuvarskiList{ID: models.IDListaVodocuvara("osoba-1", datum), UserID: "osoba-1", Datum: datum, Opis: "ispravan"}
	kriv := l
	kad, err := time.Parse(time.RFC3339, nemoguceVrijeme)
	nuzno(t, err)
	kriv.NapisanoAt, kriv.Opis = &kad, "neispravan"
	primi(t, c, []ledger.Version{verzijaZa(t, EntityVodocuvarski, l.ID, noviVid(t), l), verzijaZa(t, EntityVodocuvarski, l.ID, noviVid(t), kriv)})
	var opis string
	nuzno(t, c.db.QueryRow(`SELECT opis FROM vodocuvarski_listovi WHERE id = ?`, l.ID).Scan(&opis))
	if opis != "ispravan" {
		t.Errorf("na površini je list: %q", opis)
	}
}
